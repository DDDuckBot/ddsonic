// Package cmd implements interactive subcommands invoked from the CLI.
// setup.go contains the provider onboarding wizard reachable via
// `cliamp setup`. ddsonic: it offers Spotify and the Local music folder
// (setup_ddsonic.go); upstream's server and streaming entries were
// retired with their providers or unlinked from ddsonic (#302,
// docs/ddsonic/retired-providers.md).
//
// The UI is a small standalone Bubbletea+Lipgloss program — separate from
// the main player Model — because setup runs to completion and exits.
package cmd

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// Setup launches the interactive wizard. Returns nil on clean exit.
func Setup() error {
	prog := tea.NewProgram(newDdsonicSetupModel()) // ddsonic: setup_ddsonic.go
	_, err := prog.Run()
	return err
}

// ----- Provider specs -----------------------------------------------------

type fieldSpec struct {
	key      string
	label    string
	help     string // shown faintly under the field
	required bool
	secret   bool
	defaultV string
	// onlyIf, when non-nil, hides the field unless the predicate returns true
	// against the current values map. Used by Jellyfin for token-vs-password.
	onlyIf func(map[string]string) bool
}

type providerSpec struct {
	key     string
	name    string
	section string
	intro   []string // pre-form blurb (with help URLs)
	picker  *pickerSpec
	fields  []fieldSpec
	// validate runs a probe against the live server. Nil skips validation.
	validate func(map[string]string) error
	// body returns the TOML block body (no header).
	body func(map[string]string) string
	// extraValidate runs after the form before validate, e.g. to enforce
	// "token OR (user+password)" for Jellyfin.
	extraValidate func(map[string]string) error
	// save, when set, writes the values itself and returns the result line
	// (ddsonic: setup_ddsonic.go).
	save func(map[string]string) (string, error)
	// strict, when set, makes a failed validate final: no "save anyway"
	// (ddsonic: the Local folder must be readable).
	strict bool
}

// pickerSpec is an optional radio choice shown before the fields. The
// selected option's key is stored in values[key]. fieldSpec.onlyIf can
// reference this to show different fields per choice.
type pickerSpec struct {
	key     string
	label   string
	options []pickerOption
}

type pickerOption struct {
	value string
	label string
}

// Picker keys are stored in the values map alongside real field keys; the
// leading underscore distinguishes them from TOML field names.
const (
	keySpotifyMode = "_spotify_mode"
)

func providers() []providerSpec {
	return []providerSpec{
		{
			key:     "spotify",
			name:    "Spotify (Premium)",
			section: "spotify",
			intro: []string{
				"Requires a Spotify Premium account.",
				"",
				"Recommended: register your own Spotify Developer app at",
				"developer.spotify.com/dashboard (redirect URI",
				"http://127.0.0.1:19872/login). Your own client_id gives you a",
				"private Web API rate-limit quota for library, playlists, and search.",
				"Playback is authorized separately, so first use completes two",
				"steps in one browser tab. Development Mode caps /v1/search at",
				"10 results per request; cliamp pages automatically with offset.",
				"",
				"Alternative: cliamp ships a built-in client_id (the librespot",
				"keymaster) if you do not want to register an app. It's shared with",
				"every librespot- and spotify-player-based client, so you may see",
				"occasional 429 errors when the pool is busy.",
			},
			picker: &pickerSpec{
				key:   keySpotifyMode,
				label: "Client ID",
				options: []pickerOption{
					{value: "custom", label: "Use my own Spotify Developer app client_id"},
					{value: "default", label: "Use built-in shared client_id"},
				},
			},
			fields: []fieldSpec{
				{key: "client_id", label: "Client ID", required: true,
					help:   "from developer.spotify.com/dashboard; redirect URI http://127.0.0.1:19872/login",
					onlyIf: func(v map[string]string) bool { return v[keySpotifyMode] == "custom" }},
				{key: "bitrate", label: "Bitrate", help: "96, 160, or 320 kbps", defaultV: "320"},
			},
			extraValidate: func(v map[string]string) error {
				if v["bitrate"] == "" {
					return nil
				}
				if _, err := strconv.Atoi(v["bitrate"]); err != nil {
					return fmt.Errorf("bitrate must be a number")
				}
				return nil
			},
			body: func(v map[string]string) string {
				br := v["bitrate"]
				if br == "" {
					br = "320"
				}
				lines := []string{}
				if v[keySpotifyMode] == "custom" && v["client_id"] != "" {
					lines = append(lines, fmt.Sprintf("client_id = %q", v["client_id"]))
				}
				lines = append(lines, fmt.Sprintf("bitrate   = %s", br))
				return strings.Join(lines, "\n")
			},
		},
	}
}

// ----- Bubbletea model ----------------------------------------------------

type stage int

const (
	stageMenu stage = iota
	stagePicker
	stageForm
	stageValidating
	stageResult
)

type setupModel struct {
	provs []providerSpec
	w, h  int

	stage      stage
	menuCursor int

	// active provider (index into provs); -1 means none
	pidx int

	// picker state (within a provider)
	pickerCursor int

	// form state
	values  map[string]string
	visible []int // indices into provs[pidx].fields that are currently visible
	fcursor int

	// validating
	spinFrame int

	// result state
	resultErr     error
	resultWarning bool   // validation failed but config still valid
	resultText    string // overall message (e.g. "Saved [navidrome] section.")
	saveFailed    error  // io error writing config (rare; shown as error result)
	awaitingSave  bool   // true after a failed validate: waiting for y/n

	// cached so we don't hit os.UserHomeDir per-frame
	cfgPath string
}

func newSetupModel() *setupModel {
	cfgPath, _ := configFilePath()
	return &setupModel{
		provs:   providers(),
		stage:   stageMenu,
		pidx:    -1,
		values:  map[string]string{},
		cfgPath: cfgPath,
	}
}

func (m *setupModel) Init() tea.Cmd {
	return func() tea.Msg { return tea.RequestWindowSize() }
}

// ----- Messages -----------------------------------------------------------

type validateDoneMsg struct{ err error }

type spinTickMsg struct{}

func spinTickCmd() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return spinTickMsg{} })
}

func runValidateCmd(spec providerSpec, values map[string]string) tea.Cmd {
	return func() tea.Msg {
		if spec.validate == nil {
			return validateDoneMsg{}
		}
		return validateDoneMsg{err: spec.validate(values)}
	}
}

// ----- Update -------------------------------------------------------------

func (m *setupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case tea.PasteMsg:
		return m.handlePaste(msg.Content)

	case spinTickMsg:
		if m.stage == stageValidating {
			m.spinFrame++
			return m, spinTickCmd()
		}
		return m, nil

	case validateDoneMsg:
		return m.onValidateDone(msg.err)
	}
	return m, nil
}

// handlePaste appends bracketed-paste content into the active form field.
// Newlines and other control characters are stripped — the wizard's fields
// are all single-line, and pasted credentials often have a trailing newline
// from the source app.
func (m *setupModel) handlePaste(content string) (tea.Model, tea.Cmd) {
	if content == "" || m.stage != stageForm || len(m.visible) == 0 {
		return m, nil
	}
	clean := sanitizePaste(content)
	if clean == "" {
		return m, nil
	}
	field := m.provs[m.pidx].fields[m.visible[m.fcursor]]
	m.values[field.key] += clean
	return m, nil
}

func sanitizePaste(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		// Drop newlines and other ASCII control chars; keep spaces and tabs (tabs as space).
		switch {
		case r == '\n' || r == '\r':
			continue
		case r == '\t':
			b.WriteRune(' ')
		case r < 0x20:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (m *setupModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	switch m.stage {
	case stageMenu:
		return m.menuKey(msg)
	case stagePicker:
		return m.pickerKey(msg)
	case stageForm:
		return m.formKey(msg)
	case stageValidating:
		// Ignore input while probing.
		return m, nil
	case stageResult:
		return m.resultKey(msg)
	}
	return m, nil
}

func (m *setupModel) menuKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		return m, tea.Quit
	case "up", "k":
		if m.menuCursor > 0 {
			m.menuCursor--
		}
	case "down", "j":
		if m.menuCursor < len(m.provs)-1 {
			m.menuCursor++
		}
	case "enter":
		m.startProvider(m.menuCursor)
	}
	return m, nil
}

func (m *setupModel) startProvider(idx int) {
	m.pidx = idx
	m.values = map[string]string{}
	m.fcursor = 0
	m.pickerCursor = 0
	m.resultErr = nil
	m.resultText = ""
	m.resultWarning = false
	m.awaitingSave = false
	m.saveFailed = nil

	if m.provs[idx].picker != nil {
		m.stage = stagePicker
	} else {
		m.refreshVisibleFields()
		m.stage = stageForm
	}
}

func (m *setupModel) pickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.provs[m.pidx].picker
	switch msg.String() {
	case "esc":
		m.stage = stageMenu
		return m, nil
	case "up", "k":
		if m.pickerCursor > 0 {
			m.pickerCursor--
		}
	case "down", "j":
		if m.pickerCursor < len(p.options)-1 {
			m.pickerCursor++
		}
	case "enter":
		m.values[p.key] = p.options[m.pickerCursor].value
		// Pickers can short-circuit with no fields.
		m.refreshVisibleFields()
		if len(m.visible) == 0 {
			return m.submitForm()
		}
		m.stage = stageForm
	}
	return m, nil
}

func (m *setupModel) formKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if len(m.visible) == 0 {
		// Defensive: shouldn't happen; submit anyway.
		return m.submitForm()
	}
	field := m.provs[m.pidx].fields[m.visible[m.fcursor]]
	cur := m.values[field.key]

	switch msg.Code {
	case tea.KeyEscape:
		m.stage = stageMenu
		return m, nil
	case tea.KeyUp:
		if m.fcursor > 0 {
			m.fcursor--
		}
		return m, nil
	case tea.KeyTab, tea.KeyDown:
		// Shift+Tab arrives with ModShift; treat it as "previous field".
		if msg.Mod&tea.ModShift != 0 {
			if m.fcursor > 0 {
				m.fcursor--
			}
			return m, nil
		}
		if m.fcursor < len(m.visible)-1 {
			m.fcursor++
		}
		return m, nil
	case tea.KeyEnter:
		// Enter on the last field submits; otherwise advance.
		if m.fcursor < len(m.visible)-1 {
			m.fcursor++
			return m, nil
		}
		return m.submitForm()
	case tea.KeyBackspace:
		if cur != "" {
			m.values[field.key] = removeLastRune(cur)
		}
		return m, nil
	case tea.KeySpace:
		m.values[field.key] = cur + " "
		return m, nil
	}

	// Treat ctrl+s / ctrl+d as submit shortcuts.
	if s := msg.String(); s == "ctrl+s" || s == "ctrl+d" {
		return m.submitForm()
	}

	if len(msg.Text) > 0 {
		m.values[field.key] = cur + msg.Text
	}
	return m, nil
}

func (m *setupModel) submitForm() (tea.Model, tea.Cmd) {
	spec := m.provs[m.pidx]

	// Apply defaults for blank fields.
	for _, f := range spec.fields {
		if m.values[f.key] == "" && f.defaultV != "" {
			m.values[f.key] = f.defaultV
		}
	}

	// Required-field check (only for visible fields).
	for i, idx := range m.visible {
		f := spec.fields[idx]
		if f.required && strings.TrimSpace(m.values[f.key]) == "" {
			m.fcursor = i
			m.resultErr = fmt.Errorf("%s is required", f.label)
			m.resultText = ""
			m.stage = stageResult
			return m, nil
		}
	}

	if spec.extraValidate != nil {
		if err := spec.extraValidate(m.values); err != nil {
			m.resultErr = err
			m.stage = stageResult
			return m, nil
		}
	}

	// Light URL sanity check before any network call.
	if u, ok := m.values["url"]; ok && u != "" {
		clean := strings.TrimRight(u, "/")
		if !looksLikeHTTPURL(clean) {
			m.resultErr = fmt.Errorf("URL must start with http:// or https://")
			m.stage = stageResult
			return m, nil
		}
		m.values["url"] = clean
	}

	if spec.validate == nil {
		// No probe; save immediately.
		return m, m.persistAndDone(false)
	}

	m.stage = stageValidating
	m.spinFrame = 0
	return m, tea.Batch(spinTickCmd(), runValidateCmd(spec, m.values))
}

func (m *setupModel) onValidateDone(err error) (tea.Model, tea.Cmd) {
	if err == nil {
		return m, m.persistAndDone(false)
	}
	m.resultErr = err
	m.awaitingSave = !m.provs[m.pidx].strict // ddsonic
	m.stage = stageResult
	return m, nil
}

// persistAndDone writes the section and transitions to result. warn=true
// indicates the user opted to save despite a failed probe.
func (m *setupModel) persistAndDone(warn bool) tea.Cmd {
	spec := m.provs[m.pidx]
	text, err := m.persist(spec) // ddsonic: setup_ddsonic.go
	if err != nil {
		m.saveFailed = err
		m.stage = stageResult
		m.awaitingSave = false
		return nil
	}
	m.stage = stageResult
	m.awaitingSave = false
	m.resultErr = nil
	m.resultWarning = warn
	m.resultText = text // ddsonic
	return nil
}

func (m *setupModel) resultKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.awaitingSave {
		switch strings.ToLower(msg.String()) {
		case "q":
			return m, tea.Quit
		case "y":
			m.persistAndDone(true)
			return m, nil
		case "n", "esc":
			m.awaitingSave = false
			m.resultErr = nil
			m.stage = stageMenu
			return m, nil
		}
		return m, nil
	}

	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "enter", "esc", " ":
		m.stage = stageMenu
		return m, nil
	}
	return m, nil
}

// refreshVisibleFields recomputes the visible-field index list based on
// the current values map, then resets the cursor to a sensible position.
func (m *setupModel) refreshVisibleFields() {
	spec := m.provs[m.pidx]
	m.visible = m.visible[:0]
	for i, f := range spec.fields {
		if f.onlyIf == nil || f.onlyIf(m.values) {
			m.visible = append(m.visible, i)
		}
	}
	if m.fcursor >= len(m.visible) {
		m.fcursor = 0
	}
}

// ----- Rendering ----------------------------------------------------------

var (
	// Color choices match the existing player palette; ANSI numbers give
	// good contrast against any terminal theme.
	titleStyle  = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(10)).Bold(true)
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(7))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(8))
	accentStyle = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(11)).Bold(true)
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(9)).Bold(true)
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(10)).Bold(true)
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.ANSIColor(11)).Bold(true)
	cardStyle   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.ANSIColor(8)).
			Padding(1, 2)
	activeFieldStyle = lipgloss.NewStyle().
				Border(lipgloss.NormalBorder(), false, false, false, true).
				BorderForeground(lipgloss.ANSIColor(11)).
				PaddingLeft(1)
	inactiveFieldStyle = lipgloss.NewStyle().PaddingLeft(2)
)

const (
	maxCardWidth = 78
	logoLine1    = "  " + appdir.Name + " setup"    // ddsonic
	logoLine2    = "  configure your music sources" // ddsonic
)

func (m *setupModel) View() tea.View {
	header := titleStyle.Render(logoLine1) + "\n" +
		hintStyle.Render(logoLine2) + "\n"

	var body string
	switch m.stage {
	case stageMenu:
		body = m.viewMenu()
	case stagePicker:
		body = m.viewPicker()
	case stageForm:
		body = m.viewForm()
	case stageValidating:
		body = m.viewValidating()
	case stageResult:
		body = m.viewResult()
	}

	footer := "\n" + m.viewFooter()
	view := tea.NewView(header + "\n" + body + footer)
	view.AltScreen = true
	return view
}

// card wraps body in the standard rounded-border card sized to the terminal.
func (m *setupModel) card(body string) string {
	return cardStyle.Width(min(maxCardWidth, m.viewWidth())).Render(body)
}

func (m *setupModel) viewMenu() string {
	var b strings.Builder
	b.WriteString(accentStyle.Render("Pick a provider to configure"))
	b.WriteString("\n\n")
	for i, p := range m.provs {
		marker := "  "
		nameRender := p.name
		if i == m.menuCursor {
			marker = accentStyle.Render("▸ ")
			nameRender = accentStyle.Render(p.name)
		}
		b.WriteString(marker)
		b.WriteString(nameRender)
		b.WriteString("\n")
		// Render the first intro line as a one-liner per item, faintly.
		if len(p.intro) > 0 {
			indent := "    "
			b.WriteString(indent)
			b.WriteString(hintStyle.Render(p.intro[0]))
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
	b.WriteString(dimStyle.Render("config: " + m.cfgPath))
	return m.card(b.String())
}

func (m *setupModel) viewPicker() string {
	spec := m.provs[m.pidx]
	p := spec.picker
	var b strings.Builder
	b.WriteString(accentStyle.Render(spec.name))
	b.WriteString("\n\n")
	for _, line := range spec.intro {
		b.WriteString(hintStyle.Render(line))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(accentStyle.Render(p.label))
	b.WriteString("\n\n")
	for i, opt := range p.options {
		marker := "  "
		text := opt.label
		if i == m.pickerCursor {
			marker = accentStyle.Render("▸ ")
			text = accentStyle.Render(opt.label)
		}
		b.WriteString(marker)
		b.WriteString(text)
		b.WriteString("\n")
	}
	return m.card(b.String())
}

func (m *setupModel) viewForm() string {
	spec := m.provs[m.pidx]
	var b strings.Builder
	b.WriteString(accentStyle.Render(spec.name))
	b.WriteString("\n\n")
	for _, line := range spec.intro {
		b.WriteString(hintStyle.Render(line))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	for i, idx := range m.visible {
		f := spec.fields[idx]
		val := m.values[f.key]
		display := val
		if f.secret {
			display = strings.Repeat("•", utf8.RuneCountInString(val))
		}
		labelLine := f.label
		if f.required {
			labelLine += accentStyle.Render(" *")
		}
		valueLine := display
		if i == m.fcursor {
			// Active: show cursor caret at end of value.
			valueLine = display + accentStyle.Render("▎")
			block := labelLine + "\n" + valueLine
			if f.help != "" {
				block += "\n" + dimStyle.Render(f.help)
			}
			b.WriteString(activeFieldStyle.Render(block))
		} else {
			if valueLine == "" {
				valueLine = dimStyle.Render("(empty)")
			}
			block := labelLine + "\n" + valueLine
			b.WriteString(inactiveFieldStyle.Render(block))
		}
		b.WriteString("\n\n")
	}
	return m.card(strings.TrimRight(b.String(), "\n"))
}

func (m *setupModel) viewValidating() string {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	frame := frames[m.spinFrame%len(frames)]
	body := accentStyle.Render(frame) + " " +
		"Verifying connection to " + m.provs[m.pidx].name + "…"
	return cardStyle.Width(min(maxCardWidth, m.viewWidth())).Render(body)
}

func (m *setupModel) viewResult() string {
	spec := m.provs[m.pidx]
	var b strings.Builder
	b.WriteString(accentStyle.Render(spec.name))
	b.WriteString("\n\n")

	if m.saveFailed != nil {
		b.WriteString(errStyle.Render("✗ Failed to write config"))
		b.WriteString("\n\n")
		b.WriteString(m.saveFailed.Error())
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("Press Enter or Esc to return to the menu, or q to quit."))
		return m.card(b.String())
	}

	if m.awaitingSave {
		b.WriteString(errStyle.Render("✗ Validation failed"))
		b.WriteString("\n\n")
		b.WriteString(m.resultErr.Error())
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("The config will still load on next launch — useful when the server is offline now."))
		b.WriteString("\n\n")
		b.WriteString(accentStyle.Render("Save anyway?  ") + "[y/N]  q quit")
		return m.card(b.String())
	}

	if m.resultErr != nil {
		b.WriteString(errStyle.Render("✗ "))
		b.WriteString(m.resultErr.Error())
		b.WriteString("\n\n")
		b.WriteString(hintStyle.Render("Press Enter or Esc to return to the menu, or q to quit."))
		return m.card(b.String())
	}

	if m.resultWarning {
		b.WriteString(warnStyle.Render("⚠ Saved without verification"))
	} else {
		b.WriteString(okStyle.Render("✓ " + m.resultText))
	}
	b.WriteString("\n\n")
	b.WriteString(dimStyle.Render(m.cfgPath))
	b.WriteString("\n\n")
	b.WriteString(hintStyle.Render("Press Enter or Esc to configure another provider, or q to quit."))
	return m.card(b.String())
}

func (m *setupModel) viewFooter() string {
	var keys string
	switch m.stage {
	case stageMenu:
		keys = "↑/↓ pick   enter select   q quit"
	case stagePicker:
		keys = "↑/↓ pick   enter confirm   esc back"
	case stageForm:
		keys = "↑/↓ field   enter submit   esc back"
	case stageValidating:
		keys = "ctrl+c cancel"
	case stageResult:
		if m.awaitingSave {
			keys = "y save anyway   n cancel  q quit"
		} else {
			keys = "enter/esc continue   q quit"
		}
	}
	return dimStyle.Render(keys)
}

func (m *setupModel) viewWidth() int {
	if m.w <= 4 {
		return maxCardWidth
	}
	return m.w - 2
}

// ----- Helpers ------------------------------------------------------------

func looksLikeHTTPURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func configFilePath() (string, error) {
	dir, err := appdir.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// removeLastRune trims the final UTF-8 rune from s.
func removeLastRune(s string) string {
	if len(s) > 0 {
		_, size := utf8.DecodeLastRuneInString(s)
		return s[:len(s)-size]
	}
	return s
}
