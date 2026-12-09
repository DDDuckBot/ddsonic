package library

// ddsonic (#329): which levels / narrows in place. A navigation menu (the
// root, a source's menu, Settings' menus, a short fixed menu) is a way to
// somewhere, not a list to look through: / there keeps opening Search. A
// long list of fixed rows to choose from (Theme, Home Country) is a List,
// which narrows like any other list.

import "context"

// menuLevel is a navigation menu: Menu's, and the menus whose rows depend
// on what is imported or pinned (navMenu).
type menuLevel struct{ funcLevel }

// navMenu is a navigation menu whose rows come from load.
func navMenu(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &menuLevel{funcLevel{title, load}}
}

// List returns a Level with fixed rows that is a list to choose from, not
// a navigation menu: the inline filter narrows it.
func List(title string, entries ...Entry) Level {
	return NewLevel(title, func(context.Context) ([]Entry, error) { return entries, nil })
}

// IsMenu reports whether l is a navigation menu, seen through the
// wrappers that add a note or a source to one.
func IsMenu(l Level) bool {
	switch l := l.(type) {
	case *menuLevel:
		return true
	case *notedMenu:
		return IsMenu(l.Level)
	case *sourceMenu:
		return IsMenu(l.Level)
	}
	return false
}
