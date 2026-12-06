package ui

import "github.com/charmbracelet/x/ansi"

// amber is the 256-color palette index of the amber theme's single hue.
const amber = ansi.IndexedColor(214)

// builtinThemes returns the named palettes. "default" mirrors DefaultTheme().
// The monochrome themes (green/amber) use a single hue and rely on intensity
// (bold vs faint) plus the +/- diff prefixes to distinguish added from removed.
func builtinThemes() map[string]Theme {
	return map[string]Theme{
		"default": DefaultTheme(),
		// A high-intensity CGA-flavored palette. Magenta is reserved for the header
		// (bold, not reverse-video); the diff body uses cyan (added) and yellow
		// (removed) so it never echoes the header's magenta, while staying visibly
		// distinct from the default. Inspect padding shares the removed yellow (wasted
		// space reads like a removal). (Strict CGA mode-4 palette 1 is cyan/magenta/
		// white; yellow is a deliberate borrow for a clearer added/removed contrast.)
		"cga": {
			Header:  Style{fg: ansi.BrightMagenta, bold: true},
			Added:   Style{fg: ansi.BrightCyan},
			Removed: Style{fg: ansi.BrightYellow},
			Meta:    Style{fg: ansi.BrightBlack}, // gray
			Padding: Style{fg: ansi.BrightYellow},
			Label:   Style{fg: ansi.BrightWhite, bold: true},
		},
		"green": {
			Header:  Style{fg: ansi.Green, bold: true},
			Added:   Style{fg: ansi.Green, bold: true},  // distinguished by the "+" prefix
			Removed: Style{fg: ansi.Green, faint: true}, // distinguished by the "-" prefix
			Meta:    Style{fg: ansi.Green, faint: true},
			Padding: Style{fg: ansi.Green, faint: true},
			Label:   Style{fg: ansi.Green, bold: true},
		},
		"amber": {
			Header:  Style{fg: amber, bold: true},
			Added:   Style{fg: amber, bold: true},
			Removed: Style{fg: amber, faint: true},
			Meta:    Style{fg: amber, faint: true},
			Padding: Style{fg: amber, faint: true},
			Label:   Style{fg: amber, bold: true},
		},
	}
}

// ThemeByName returns a built-in theme and whether it was found.
func ThemeByName(name string) (Theme, bool) {
	th, ok := builtinThemes()[name]

	return th, ok
}
