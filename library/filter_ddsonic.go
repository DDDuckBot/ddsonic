package library

// ddsonic (#329): which levels / narrows in place. A navigation menu (the
// root, a source's menu, Settings' menus, a short fixed menu) is a way to
// somewhere, not a list to look through: / there keeps opening Search. A
// long list of fixed rows to choose from (Theme, Home Country) is a List,
// which narrows like any other list.

import "context"

// The navigation menus are Menu's (menuLevel), the menus whose rows grow
// once the station directory is imported (gatedMenu, pins.go) and the root
// with its pins (navLevel).

// navLevel is a navigation menu whose rows come from load. Unlike a
// menuLevel or gatedMenu it offers pins no rows: none leads through it.
type navLevel struct{ funcLevel }

// navMenu is a navigation menu whose rows come from load.
func navMenu(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &navLevel{funcLevel{title, load}}
}

// List returns a Level with fixed rows that is a list to choose from, not
// a navigation menu: the inline filter narrows it.
func List(title string, entries ...Entry) Level {
	return NewLevel(title, func(context.Context) ([]Entry, error) { return entries, nil })
}

// IsMenu reports whether l is a navigation menu, seen through the
// wrapper that adds a source to one.
func IsMenu(l Level) bool {
	switch l := l.(type) {
	case *menuLevel, *navLevel, *gatedMenu:
		return true
	case *sourceMenu:
		return IsMenu(l.Level)
	}
	return false
}
