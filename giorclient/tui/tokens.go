package tui

import (
	"fmt"
	"strconv"
	"strings"
)

type tokens struct {
	accent, secondary, muted, subtle, surface, positive, negative, warning string
}

func color(hex string, background bool) string {
	if len(hex) != 7 || hex[0] != '#' {
		return ""
	}
	rgb, err := strconv.ParseUint(hex[1:], 16, 24)
	if err != nil {
		return ""
	}
	mode := 38
	if background {
		mode = 48
	}
	return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", mode, rgb>>16, rgb>>8&255, rgb&255)
}

func resolveTokens(values map[string]any) tokens {
	get := func(name, fallback string) string {
		hex, _ := values[name].(string)
		if s := color(hex, name == "surface"); s != "" {
			return s
		}
		return fallback
	}
	return tokens{
		accent:    get("accent", color(presets[0].value, false)),
		secondary: get("secondary", color("#C0C0C0", false)),
		muted:     get("muted", color("#7D7D7D", false)),
		subtle:    get("subtle", color("#404040", false)),
		surface:   get("surface", color("#202020", true)),
		positive:  get("positive", "\x1b[32m"),
		negative:  get("negative", "\x1b[31m"),
		warning:   get("warning", "\x1b[33m"),
	}
}

var defaults = resolveTokens(nil)

func (m *ui) palette() tokens {
	if t := m.saved.Load(); t != nil {
		return *t
	}
	return defaults
}

var presets = []choice{
	{"Lavender", "#C4B5FD"},
	{"Blue", "#93C5FD"},
	{"Cyan", "#67E8F9"},
	{"Mint", "#6EE7B7"},
	{"Amber", "#FCD34D"},
	{"Peach", "#FDBA74"},
	{"Rose", "#FDA4AF"},
	{"Pink", "#F9A8D4"},
	{"Silver", "#D4D4D8"},
	{"Custom…", "custom"},
}

func (m *ui) pickAccent() {
	m.choose("Accent", "accent", presets)
	m.pick.index = len(presets) - 1
	for i, v := range presets {
		if color(v.value, false) == m.palette().accent {
			m.pick.index = i
			break
		}
	}
}

func accentLabel(v choice, saved string) string {
	s := color(v.value, false)
	if s == "" {
		return v.label
	}
	label := s + v.label + reset + strings.Repeat(" ", 12-len(v.label)) + v.value
	if s == saved {
		label += "  ✓"
	}
	return label
}
