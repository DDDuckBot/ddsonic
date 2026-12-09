package model

// ddsonic (Omakase V §16, #318): Settings → Appearance → Keyboard Hints and
// Theme, the controls H and the theme operation already have, in Settings.
//
// Keyboard Hints steps Full, Minimal, Off as H does and applies at once.
// It saves the root hide_help_bar when Off is entered or left, as H does,
// but saves first: a failed save keeps the hints as they are. Minimal
// saves nothing and lasts for the session (key_hints.go).
//
// Theme lists Default and every theme on disk now, A–Z, the one in effect
// marked. Enter on one saves the root theme (its own name, "" for
// Default), applies it at once and goes back to Appearance. The row shows
// the theme in effect, so a --start-theme override shows until a theme is
// chosen here, which saves it as the theme operation would.

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/theme"
)

// themeChoicePrefix starts the setting of a row of the Theme list; the
// theme's name follows.
const themeChoicePrefix = library.SettingTheme + "="

// libStepKeyHints steps Keyboard Hints to the next level, saving
// hide_help_bar first when Off is entered or left.
func (m *Model) libStepKeyHints() {
	next := (m.keyHints + 1) % 3
	if off := next == keyHintsOff; off != m.hintsOff() && m.configSaver != nil {
		if err := m.configSaver.Save("hide_help_bar", fmt.Sprintf("%v", off)); err != nil {
			m.status.Errorf(statusTTLDefault, "Keyboard Hints not changed: %s", err)
			return
		}
	}
	m.setKeyHints(next)
	m.libShowSettingValues()
	if next == keyHintsMinimal {
		m.status.Showf(statusTTLMedium, "Keyboard Hints: %s for this session", next)
		return
	}
	m.status.Showf(statusTTLMedium, "Keyboard Hints: %s", next)
}

// themeChoiceName is the theme a Theme list row's setting chooses, and
// whether setting is such a row.
func themeChoiceName(setting string) (string, bool) {
	return strings.CutPrefix(setting, themeChoicePrefix)
}

// libThemeChoiceValue marks the row of the theme in effect.
func (m Model) libThemeChoiceValue(name string) string {
	if strings.EqualFold(name, m.ThemeName()) {
		return "Selected"
	}
	return ""
}

// libThemeLevel is the Theme list: Default, then every theme on disk now.
// The theme in effect stays as it is until one is chosen.
func (m Model) libThemeLevel() library.Level {
	entries := []library.Entry{themeRow(theme.DefaultName)}
	for _, t := range theme.LoadAll() {
		entries = append(entries, themeRow(t.Name))
	}
	return library.Menu("Theme", entries...)
}

// themeRow is the Theme list's row choosing name.
func themeRow(name string) library.Entry {
	setting := themeChoicePrefix + name
	return library.Entry{ID: "setting:" + setting, Title: name, Intent: library.IntentSetting, Setting: setting}
}

// libChooseTheme saves name as the theme, applies it and goes back to
// Appearance. A theme no longer on disk, or a failed save, keeps the theme
// in effect, and the list, and says why.
func (m *Model) libChooseTheme(name string) tea.Cmd {
	themes := theme.LoadAll()
	saved := ""
	if !theme.IsDefaultName(name) {
		i := slices.IndexFunc(themes, func(t theme.Theme) bool { return strings.EqualFold(t.Name, name) })
		if i < 0 {
			m.status.Errorf(statusTTLDefault, "Theme not changed: %s not found", name)
			return nil
		}
		saved = themes[i].Name
	}
	if m.configSaver != nil {
		if err := m.configSaver.Save("theme", fmt.Sprintf("%q", saved)); err != nil {
			m.status.Errorf(statusTTLDefault, "Theme not changed: %s", err)
			return nil
		}
	}
	m.themes = themes
	m.SetTheme(name)
	m.refreshChrome()
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Theme: %s", m.ThemeName())
	return m.libraryPop()
}
