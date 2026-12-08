package main

// ddsonic: the public individual EQ-band controls and visstream were retired
// from the command line (owner, #274/#302). The equalizer and visualizers,
// "eq <preset>", --eq, "vis" and the IPC operations behind them stay.

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/ui/model"
)

// liveEQDaemon is a headless daemon serving the control socket at the test's
// config directory. state stops it and returns its EQ, so a read never races
// the daemon's own goroutine; dispatched counts the requests that reached it.
type liveEQDaemon struct {
	dispatched atomic.Int32
	state      func() ([10]float64, string)
}

func startLiveEQDaemon(t *testing.T, bands [10]float64) *liveEQDaemon {
	t.Helper()
	shortConfigDir(t)
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	d, engine := newDaemonV2TestDaemon()
	engine.eq = bands
	d.control = make(chan any, 8)
	live := &liveEQDaemon{}
	dispatcher := newDaemonV2Dispatcher(d, srv.JobStore())
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(ctx context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		live.dispatched.Add(1)
		return dispatcher.DispatchV2(ctx, req)
	}))
	srv.SetOperationRegistry(ddsonicOperations())
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case m := <-d.control:
				d.handleMessage(m)
			case <-stop:
				return
			}
		}
	}()
	var stopped atomic.Bool
	live.state = func() ([10]float64, string) {
		if stopped.CompareAndSwap(false, true) {
			close(stop)
		}
		<-done
		return engine.eq, d.eqPreset
	}
	t.Cleanup(func() { live.state() })
	return live
}

// The preset path is unchanged: "eq Rock" sets the running player's EQ to
// the Rock preset.
func TestEQPresetStillSetsThePlayersEQ(t *testing.T) {
	live := startLiveEQDaemon(t, [10]float64{})
	if err := ddsonicApp().Run(context.Background(), []string{appdir.Name, "eq", "Rock"}); err != nil {
		t.Fatalf("eq Rock = %v", err)
	}
	rock, ok := model.EQPresetByName("Rock")
	if !ok {
		t.Fatal("no Rock preset")
	}
	bands, preset := live.state()
	if bands != rock.Bands || preset != "Rock" {
		t.Errorf("after eq Rock the player has %v (%q), want %v (Rock)", bands, preset, rock.Bands)
	}
}

// No command line sets one EQ band any more. Each of these is refused before
// anything reaches the running player, and its EQ is left as it was. A blank
// preset name used to reach the player as "set band 0 to 0 dB". The bare
// "eq" reads the preset (#274, Omakase III), and changes nothing.
func TestEQBandControlsAreRetired(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"eq", "--band", "0", "6"}, "flag provided but not defined: -band"},
		{[]string{"eq", "-band", "3", "-2"}, "flag provided but not defined: -band"},
		{[]string{"eq", "--band=9", "1.5"}, "flag provided but not defined: -band"},
		{[]string{"eq", ""}, `no EQ preset is called ""`},
		{[]string{"eq", "  "}, `no EQ preset is called "  "`},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			before := [10]float64{4, 3, 2, 1, 0, -1, -2, -3, -4, -5}
			live := startLiveEQDaemon(t, before)
			err := ddsonicApp().Run(context.Background(), append([]string{appdir.Name}, tt.args...))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
			if n := live.dispatched.Load(); n != 0 {
				t.Errorf("%d requests reached the player, want none", n)
			}
			if bands, _ := live.state(); bands != before {
				t.Errorf("the player's EQ changed to %v", bands)
			}
		})
	}
}

func TestBareEQReadsWithoutChanging(t *testing.T) {
	before := [10]float64{4, 3, 2, 1, 0, -1, -2, -3, -4, -5}
	live := startLiveEQDaemon(t, before)
	app := ddsonicApp()
	var out strings.Builder
	app.Writer = &out
	if err := app.Run(context.Background(), []string{appdir.Name, "eq"}); err != nil {
		t.Fatalf("eq = %v", err)
	}
	if !strings.HasPrefix(out.String(), "EQ: ") {
		t.Errorf("printed %q", out.String())
	}
	if n := live.dispatched.Load(); n != 1 {
		t.Errorf("%d requests reached the player, want the one read", n)
	}
	if bands, _ := live.state(); bands != before {
		t.Errorf("the player's EQ changed to %v", bands)
	}
}

// eq's help offers presets only, and the shell completion offers no
// visstream; the kept eq and vis commands are still offered. Run through the
// executable, as a shell runs it, offline and with no config.toml.
func TestHelpAndCompletionOfferNoBandOrVisstream(t *testing.T) {
	bin := builtDdsonic(t)
	configDir := shortConfigDir(t)
	help, stderr, exit := runDdsonic(t, bin, configDir, "eq", "--help")
	if exit != 0 || strings.Contains(help, "band") || !strings.Contains(help, "preset") {
		t.Errorf("eq --help, exit %d:\n%s%s", exit, help, stderr)
	}

	completion, stderr, exit := runDdsonic(t, bin, configDir, "--generate-shell-completion")
	if exit != 0 {
		t.Fatalf("completion exit %d: %s", exit, stderr)
	}
	offered := map[string]bool{}
	for _, line := range strings.Split(completion, "\n") {
		name, _, _ := strings.Cut(line, ":")
		offered[name] = true
	}
	if offered["visstream"] {
		t.Errorf("completion offers visstream:\n%s", completion)
	}
	for _, keep := range []string{"eq", "vis"} {
		if !offered[keep] {
			t.Errorf("completion lost %q:\n%s", keep, completion)
		}
	}
	eqFlags, _, _ := runDdsonic(t, bin, configDir, "eq", "--", "--generate-shell-completion")
	if strings.Contains(eqFlags, "band") {
		t.Errorf("eq's completion offers --band:\n%s", eqFlags)
	}
}
