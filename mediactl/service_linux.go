//go:build linux

package mediactl

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/playback"
)

func Run(prog *tea.Program, svc *Service) (tea.Model, error) {
	return prog.Run()
}

type Service struct {
	conn  *dbus.Conn
	props *prop.Properties
	send  func(tea.Msg)
	mu    sync.Mutex

	queueMu   sync.Mutex
	queue     []tea.Msg     // messages that wait for forwardMessages
	wake      chan struct{} // tells forwardMessages that queue has messages
	done      chan struct{} // closed by Close to stop forwardMessages
	closeOnce sync.Once

	lastStatus playback.Status
	lastTrack  playback.Track
	lastVol    float64
	// ddsonic (Homeward §8, R1): the Volume a client's write sets once the
	// model applies it, as Float64bits; noWrite when none waits. Update
	// republishes it when its state reaches it, never from a state before.
	written atomic.Uint64
	// metadata holds the map[string]dbus.Variant of Metadata. Service
	// keeps Metadata out of the godbus properties: godbus stores a new
	// map into the old one, so a key of the old track stays, and a Get
	// reply that godbus encodes after it unlocks reads the map while the
	// store writes it. A stored map never changes, so the D-Bus handlers
	// read it without mu. (Upstream c88f6c2b, #107.)
	metadata    atomic.Value
	lastCanSeek bool
	trackSeq    int64           // bumped on each track change
	trackID     dbus.ObjectPath // current track's MPRIS object path
}

const introspectXML = `
<node>
  <interface name="org.mpris.MediaPlayer2">
    <method name="Raise"/>
    <method name="Quit"/>
    <property name="Identity" type="s" access="read"/>
    <property name="DesktopEntry" type="s" access="read"/>
    <property name="CanQuit" type="b" access="read"/>
    <property name="CanRaise" type="b" access="read"/>
    <property name="HasTrackList" type="b" access="read"/>
    <property name="SupportedUriSchemes" type="as" access="read"/>
    <property name="SupportedMimeTypes" type="as" access="read"/>
  </interface>
  <interface name="org.mpris.MediaPlayer2.Player">
    <method name="Next"/>
    <method name="Previous"/>
    <method name="Pause"/>
    <method name="PlayPause"/>
    <method name="Stop"/>
    <method name="Play"/>
    <method name="Seek"><arg direction="in" type="x"/></method>
    <method name="SetPosition"><arg direction="in" type="o"/><arg direction="in" type="x"/></method>
    <signal name="Seeked"><arg type="x"/></signal>
    <property name="PlaybackStatus" type="s" access="read"/>
    <property name="Rate" type="d" access="read"/>
    <property name="Metadata" type="a{sv}" access="read"/>
    <property name="Volume" type="d" access="readwrite"/>
    <property name="Position" type="x" access="read"/>
    <property name="MinimumRate" type="d" access="read"/>
    <property name="MaximumRate" type="d" access="read"/>
    <property name="CanGoNext" type="b" access="read"/>
    <property name="CanGoPrevious" type="b" access="read"/>
    <property name="CanPlay" type="b" access="read"/>
    <property name="CanPause" type="b" access="read"/>
    <property name="CanSeek" type="b" access="read"/>
    <property name="CanControl" type="b" access="read"/>
  </interface>
` + introspect.IntrospectDataString + `</node>`

type root struct{ svc *Service }

func (r root) Raise() *dbus.Error { return nil }
func (r root) Quit() *dbus.Error {
	r.svc.dispatch(playback.QuitMsg{})
	return nil
}

// objectPath and playerInterface name the MPRIS object and its Player
// interface.
const (
	objectPath      = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	playerInterface = "org.mpris.MediaPlayer2.Player"
)

type playerIface struct{ svc *Service }

func (p playerIface) Next() *dbus.Error {
	p.svc.dispatch(playback.NextMsg{})
	return nil
}

func (p playerIface) Previous() *dbus.Error {
	p.svc.dispatch(playback.PrevMsg{})
	return nil
}

func (p playerIface) Pause() *dbus.Error {
	p.svc.dispatch(playback.PauseMsg{})
	return nil
}

func (p playerIface) PlayPause() *dbus.Error {
	p.svc.dispatch(playback.PlayPauseMsg{})
	return nil
}

func (p playerIface) Stop() *dbus.Error {
	p.svc.dispatch(playback.StopMsg{})
	return nil
}

func (p playerIface) Play() *dbus.Error {
	p.svc.dispatch(playback.PlayMsg{})
	return nil
}

func (p playerIface) DoSeek(offset int64) *dbus.Error {
	p.svc.dispatch(playback.SeekMsg{Offset: time.Duration(offset) * time.Microsecond})
	return nil
}

func (p playerIface) SetPosition(trackID dbus.ObjectPath, position int64) *dbus.Error {
	// Ignore a seek aimed at a track that is no longer current (the MPRIS
	// spec treats a mismatched TrackId as stale).
	p.svc.mu.Lock()
	cur := p.svc.trackID
	p.svc.mu.Unlock()
	if trackID != cur {
		return nil
	}
	p.svc.dispatch(playback.SetPositionMsg{Position: time.Duration(position) * time.Microsecond})
	return nil
}

func New(send func(tea.Msg)) (*Service, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("mpris: session bus: %w", err)
	}

	reply, err := conn.RequestName("org.mpris.MediaPlayer2."+appmeta.ClientName(), // ddsonic: coexist with cliamp
		dbus.NameFlagDoNotQueue)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("mpris: request name: %w", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		conn.Close()
		return nil, fmt.Errorf("mpris: name already taken")
	}

	svc, err := newService(conn, send)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return svc, nil
}

// newService exports the MPRIS objects and properties on conn. It starts
// the goroutine that forwards the queued messages to send.
func newService(conn *dbus.Conn, send func(tea.Msg)) (*Service, error) {
	svc := &Service{
		conn:     conn,
		send:     send,
		wake:     make(chan struct{}, 1),
		done:     make(chan struct{}),
		trackSeq: 1,
		trackID:  trackPath(1),
		lastVol:  1.0, // ddsonic: the property's initial Value, so a first 0 is published (Homeward §8)
	}
	svc.written.Store(noWrite)
	svc.metadata.Store(makeMetadata(playback.Track{}, svc.trackID))
	path := dbus.ObjectPath("/org/mpris/MediaPlayer2")

	if err := conn.Export(root{svc}, path, "org.mpris.MediaPlayer2"); err != nil {
		return nil, fmt.Errorf("mpris: export root: %w", err)
	}
	if err := conn.ExportWithMap(playerIface{svc}, map[string]string{
		"DoSeek": "Seek",
	}, path, "org.mpris.MediaPlayer2.Player"); err != nil {
		return nil, fmt.Errorf("mpris: export player: %w", err)
	}
	if err := conn.Export(introspect.Introspectable(introspectXML), path,
		"org.freedesktop.DBus.Introspectable"); err != nil {
		return nil, fmt.Errorf("mpris: export introspect: %w", err)
	}

	propsSpec := map[string]map[string]*prop.Prop{
		"org.mpris.MediaPlayer2": {
			"Identity":            {Value: appmeta.DisplayName(), Writable: false, Emit: prop.EmitTrue},  // ddsonic
			"DesktopEntry":        {Value: appmeta.DesktopEntry(), Writable: false, Emit: prop.EmitTrue}, // ddsonic: the launcher entry, for its icon
			"CanQuit":             {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanRaise":            {Value: false, Writable: false, Emit: prop.EmitTrue},
			"HasTrackList":        {Value: false, Writable: false, Emit: prop.EmitTrue},
			"SupportedUriSchemes": {Value: []string{}, Writable: false, Emit: prop.EmitTrue},
			"SupportedMimeTypes":  {Value: []string{}, Writable: false, Emit: prop.EmitTrue},
		},
		"org.mpris.MediaPlayer2.Player": {
			"PlaybackStatus": {Value: string(playback.StatusStopped), Writable: false, Emit: prop.EmitTrue},
			"Volume": {Value: 1.0, Writable: true, Emit: prop.EmitTrue, Callback: func(c *prop.Change) *dbus.Error {
				v, ok := c.Value.(float64)
				if !ok {
					return nil
				}
				msg, ok := volumeWrite(v) // ddsonic: 0 mutes, positive sets the level (Homeward §8)
				if !ok {
					return prop.ErrInvalidArg // NaN: refused, so it is never stored
				}
				// godbus stores the client's value as sent: 1.5, or 1e-9
				// below the floor. The Update whose state has the level it
				// sets publishes that level's own Volume, even when it is
				// the level from before.
				svc.written.Store(math.Float64bits(writtenVolume(msg)))
				// godbus holds the Properties lock while it runs this callback,
				// and Update needs that lock on the event loop. prog.Send blocks
				// until the event loop reads the message, so a direct send can
				// deadlock the TUI. dispatch only queues the message. The queue
				// is filled under the lock, so it keeps the order of the changes.
				svc.dispatch(msg)
				return nil
			}},
			"Position":      {Value: int64(0), Writable: false, Emit: prop.EmitFalse},
			"Rate":          {Value: 1.0, Writable: false, Emit: prop.EmitTrue},
			"MinimumRate":   {Value: 1.0, Writable: false, Emit: prop.EmitTrue},
			"MaximumRate":   {Value: 1.0, Writable: false, Emit: prop.EmitTrue},
			"CanControl":    {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanPlay":       {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanPause":      {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanGoNext":     {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanGoPrevious": {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanSeek":       {Value: true, Writable: false, Emit: prop.EmitTrue},
		},
	}

	props, err := prop.Export(conn, path, propsSpec)
	if err != nil {
		return nil, fmt.Errorf("mpris: export props: %w", err)
	}
	svc.props = props
	if err := conn.Export(propsHandler{props, svc}, path, "org.freedesktop.DBus.Properties"); err != nil {
		return nil, fmt.Errorf("mpris: export props handler: %w", err)
	}

	go svc.forwardMessages()
	return svc, nil
}

// dispatch queues msg for send and returns at once. D-Bus handlers use it
// so that no handler waits for the event loop.
func (s *Service) dispatch(msg tea.Msg) {
	s.queueMu.Lock()
	s.queue = append(s.queue, msg)
	s.queueMu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// forwardMessages calls send for each queued message on one goroutine, in
// the order that dispatch queued them.
func (s *Service) forwardMessages() {
	for {
		select {
		case <-s.done:
			return
		case <-s.wake:
		}
		s.queueMu.Lock()
		msgs := s.queue
		s.queue = nil
		s.queueMu.Unlock()
		for _, msg := range msgs {
			s.send(msg)
		}
	}
}

// publish sets a Player property. SetMust panics when the emit fails, for
// example after the bus connection drops. Update runs on the event loop, and
// a panic there ends the process and leaves the terminal in raw mode, so
// publish logs the failure. (Upstream 23c66b70.)
func (s *Service) publish(name string, v any) {
	defer func() {
		if r := recover(); r != nil {
			applog.Warn("mpris: publish %s: %v", name, r)
		}
	}()
	s.props.SetMust("org.mpris.MediaPlayer2.Player", name, v)
}

// publishMetadata replaces Metadata and emits PropertiesChanged with the new
// map. mu must be held. A failed emit is logged, as publish does.
// (Upstream c88f6c2b.)
func (s *Service) publishMetadata(m map[string]dbus.Variant) {
	s.metadata.Store(m)
	if err := s.conn.Emit(objectPath, "org.freedesktop.DBus.Properties.PropertiesChanged",
		playerInterface, map[string]dbus.Variant{"Metadata": dbus.MakeVariant(m)}, []string{}); err != nil {
		applog.Warn("mpris: publish Metadata: %v", err)
	}
}

// currentMetadata returns the published Metadata. The caller must not change
// the map.
func (s *Service) currentMetadata() map[string]dbus.Variant {
	return s.metadata.Load().(map[string]dbus.Variant)
}

func (s *Service) Update(state playback.State) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A dropped bus connection does not come back, so every emit would fail.
	if s.props == nil || (s.conn != nil && !s.conn.Connected()) {
		return
	}

	if state.Status != s.lastStatus {
		s.publish("PlaybackStatus", string(state.Status))
		s.lastStatus = state.Status
	}

	if state.Track != s.lastTrack {
		s.trackSeq++
		s.trackID = trackPath(s.trackSeq)
		s.publishMetadata(makeMetadata(state.Track, s.trackID))
		s.lastTrack = state.Track
	}

	vol := mprisVolume(state)
	// ddsonic (Homeward §8, R1): a change of the level, or the state a
	// client's write set. A state from before the write (a tick the event
	// loop sends ahead of it) matches neither, so the client's value stands.
	w := s.written.Load()
	if vol != s.lastVol || vol == math.Float64frombits(w) {
		// Clear before publishing (R2-1): a write with the same Volume that
		// lands after this either is overwritten by the publish, or stays
		// waiting for the next Update; a newer write still waits.
		s.written.CompareAndSwap(w, noWrite)
		s.publish("Volume", vol)
		s.lastVol = vol
	}

	s.publish("Position", state.Position.Microseconds())

	if state.Seekable != s.lastCanSeek {
		s.publish("CanSeek", state.Seekable)
		s.lastCanSeek = state.Seekable
	}
}

func (s *Service) Seeked(position time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return
	}
	s.conn.Emit(
		dbus.ObjectPath("/org/mpris/MediaPlayer2"),
		"org.mpris.MediaPlayer2.Player.Seeked",
		position.Microseconds(),
	)
}

func (s *Service) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() { close(s.done) })
	if s.conn != nil {
		s.conn.Close()
	}
}

// propsHandler replaces the exported Properties object so that a call on an
// interface ddsonic does not implement (TrackList, Playlists) fails with the
// standard UnknownInterface error and a message. godbus answers with an error
// that has no body, and some clients fail on such a reply. It also answers
// for Metadata, which svc keeps. Everything else is promoted from the
// embedded properties unchanged. (Upstream 47355beb and c88f6c2b, #107.)
type propsHandler struct {
	*prop.Properties
	svc *Service
}

// unknownInterface maps godbus's body-less InterfaceNotFound to UnknownInterface
// with a message. Other errors pass through.
func unknownInterface(err *dbus.Error, iface string) *dbus.Error {
	if err != nil && err.Name == prop.ErrIfaceNotFound.Name {
		return dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface",
			[]any{"no such interface: " + iface})
	}
	return err
}

// Get implements org.freedesktop.DBus.Properties.Get.
func (h propsHandler) Get(iface, property string) (dbus.Variant, *dbus.Error) {
	if iface == playerInterface && property == "Metadata" {
		return dbus.MakeVariant(h.svc.currentMetadata()), nil
	}
	v, err := h.Properties.Get(iface, property)
	return v, unknownInterface(err, iface)
}

// GetAll implements org.freedesktop.DBus.Properties.GetAll.
func (h propsHandler) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	m, err := h.Properties.GetAll(iface)
	if err == nil && iface == playerInterface {
		m["Metadata"] = dbus.MakeVariant(h.svc.currentMetadata())
	}
	return m, unknownInterface(err, iface)
}

// Set implements org.freedesktop.DBus.Properties.Set.
func (h propsHandler) Set(iface, property string, v dbus.Variant) *dbus.Error {
	if iface == playerInterface && property == "Metadata" {
		return prop.ErrReadOnly
	}
	return unknownInterface(h.Properties.Set(iface, property, v), iface)
}
