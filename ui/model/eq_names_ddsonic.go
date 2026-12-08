package model

// ddsonic (#274): the EQ names "ddsonic eq" takes and "eq list" shows.

// EQPresetNames are the built-in presets, in the order E steps through
// them, then Custom, the saved curve.
func EQPresetNames() []string {
	names := make([]string, 0, len(eqPresets)+1)
	for _, p := range eqPresets {
		names = append(names, p.Name)
	}
	return append(names, "Custom")
}
