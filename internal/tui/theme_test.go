package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestParseOmarchyPalette(t *testing.T) {
	palette, err := parseOmarchyPalette([]byte(testOmarchyPalette("#123456")))
	if err != nil {
		t.Fatalf("parse valid palette: %v", err)
	}
	if palette["accent"] != "#123456" {
		t.Fatalf("accent = %q, want #123456", palette["accent"])
	}
	theme := stylesFromOmarchyPalette(palette)
	if got := styleForeground(theme.styles.Accent); got != "#123456" {
		t.Fatalf("accent style = %q, want #123456", got)
	}
	if got := styleForeground(styleForColor(theme.styles.Event, "")); got != "#d6e2ee" {
		t.Fatalf("uncolored event = %q, want theme foreground", got)
	}
	if got := styleForeground(styleForColor(theme.styles.Event, "#fedcba")); got != "#fedcba" {
		t.Fatalf("calendar-colored event = %q, want #fedcba", got)
	}

	missing := strings.Replace(testOmarchyPalette("#123456"), "accent = \"#123456\"\n", "", 1)
	if _, err := parseOmarchyPalette([]byte(missing)); err == nil {
		t.Fatal("palette without accent was accepted")
	}
	invalid := strings.Replace(testOmarchyPalette("#123456"), "accent = \"#123456\"", "accent = \"blue\"", 1)
	if _, err := parseOmarchyPalette([]byte(invalid)); err == nil {
		t.Fatal("palette with non-hex accent was accepted")
	}
}

func TestActionButtonsUseSharedStates(t *testing.T) {
	palette, err := parseOmarchyPalette([]byte(testOmarchyPalette("#123456")))
	if err != nil {
		t.Fatal(err)
	}
	theme := stylesFromOmarchyPalette(palette)
	tests := []struct {
		name                   string
		style                  lipgloss.Style
		foreground, background string
	}{
		{"themed primary", theme.styles.PrimaryButton, "#d6e2ee", "#1b2d40"},
		{"themed secondary", theme.styles.SecondaryButton, "#d6e2ee", "#1b2d40"},
		{"themed focused", theme.styles.FocusedButton, "#0b1216", "#6fb8e3"},
		{"themed danger", theme.styles.DangerButton, "#73a6cb", "#1b2d40"},
		{"themed focused danger", theme.styles.FocusedDanger, "#0b1216", "#73a6cb"},
		{"themed form blurred", theme.formTheme.Focused.BlurredButton, "#d6e2ee", "#1b2d40"},
		{"themed form focused", theme.formTheme.Focused.FocusedButton, "#0b1216", "#6fb8e3"},
		{"fallback primary", DefaultStyles().PrimaryButton, "230", "238"},
		{"fallback secondary", DefaultStyles().SecondaryButton, "230", "238"},
		{"fallback focused", DefaultStyles().FocusedButton, "230", "117"},
		{"fallback danger", DefaultStyles().DangerButton, "196", "238"},
		{"fallback focused danger", DefaultStyles().FocusedDanger, "233", "196"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := styleForeground(tt.style); got != tt.foreground {
				t.Errorf("foreground = %q, want %q", got, tt.foreground)
			}
			if got := styleBackground(tt.style); got != tt.background {
				t.Errorf("background = %q, want %q", got, tt.background)
			}
		})
	}
}

func TestPaneBordersUseFocusColors(t *testing.T) {
	palette, err := parseOmarchyPalette([]byte(testOmarchyPalette("#123456")))
	if err != nil {
		t.Fatal(err)
	}
	theme := stylesFromOmarchyPalette(palette)
	for _, test := range []struct {
		name  string
		style lipgloss.Style
		want  string
	}{
		{"themed inactive", theme.styles.MainPanel, "#304860"},
		{"themed focused", theme.styles.FocusedPanel, "#123456"},
		{"themed overlay", theme.styles.Overlay, "#f2fcff"},
		{"themed form", theme.formTheme.Focused.Base, "#f2fcff"},
		{"fallback inactive", DefaultStyles().MainPanel, "240"},
		{"fallback focused", DefaultStyles().FocusedPanel, "117"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := styleBorderForeground(test.style); got != test.want {
				t.Fatalf("border color = %q, want %q", got, test.want)
			}
		})
	}
}

func TestOmarchySurfacesUseTerminalDefaultBackground(t *testing.T) {
	palette, err := parseOmarchyPalette([]byte(testOmarchyPalette("#123456")))
	if err != nil {
		t.Fatal(err)
	}
	theme := stylesFromOmarchyPalette(palette)
	for name, style := range map[string]lipgloss.Style{
		"container": theme.styles.Container,
		"sidebar":   theme.styles.Sidebar,
		"main":      theme.styles.MainPanel,
		"focused":   theme.styles.FocusedPanel,
		"overlay":   theme.styles.Overlay,
		"help":      theme.styles.HelpOverlay,
	} {
		if _, transparent := style.GetBackground().(lipgloss.NoColor); !transparent {
			t.Errorf("%s surface sets an explicit background", name)
		}
	}
	if _, transparent := theme.formTheme.Form.Base.GetBackground().(lipgloss.NoColor); !transparent {
		t.Error("form surface sets an explicit background")
	}
}

func TestTemplateInstallationPreservesUserFiles(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "omarchy", "themed", "go-khal.toml.tpl")
	if err := installThemeTemplate(home); err != nil {
		t.Fatal(err)
	}
	initial, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(initial, managedThemeTemplate) {
		t.Fatalf("installed template differs from embedded source: %v", err)
	}
	for _, content := range []string{"# go-khal managed template v0\noutdated", "# personal template\ncustom"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := installThemeTemplate(home); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(content, managedTemplateMarker) != bytes.Equal(got, managedThemeTemplate) {
			t.Fatalf("installer mishandled %q: %q", content, got)
		}
	}
	target := filepath.Join(home, "personal")
	if err := os.WriteFile(target, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := installThemeTemplate(home); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "untouched" {
		t.Fatalf("installer followed user symlink: %q, %v", got, err)
	}
}

func TestThemeSourcePrecedenceAndInvalidOverride(t *testing.T) {
	dir := t.TempDir()
	generated := filepath.Join(dir, "generated.toml")
	override := filepath.Join(dir, "override.toml")
	theme, selected, err := initialTheme(generated, override)
	if err != nil || selected || styleForeground(theme.styles.Accent) != "117" {
		t.Fatalf("missing sources: selected=%v, err=%v", selected, err)
	}
	if err := os.WriteFile(generated, []byte("# generated from an older template\n"+testOmarchyPalette("#123456")), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, selected, err = initialTheme(generated, override)
	if err != nil || selected || styleForeground(theme.styles.Accent) != "#123456" {
		t.Fatalf("generated source: selected=%v, err=%v", selected, err)
	}
	if err := os.WriteFile(override, []byte(testOmarchyPalette("#654321")), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, selected, err = initialTheme(generated, override)
	if err != nil || !selected || styleForeground(theme.styles.Accent) != "#654321" {
		t.Fatalf("override source: selected=%v, err=%v", selected, err)
	}
	if err := os.WriteFile(override, []byte("[colors]\naccent = \"bad\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := initialTheme(generated, override); err == nil || !strings.Contains(err.Error(), override) {
		t.Fatalf("malformed override did not identify its path: %v", err)
	}
	if err := os.Remove(override); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(generated, []byte("not a theme"), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, selected, err = initialTheme(generated, override)
	if err != nil || selected || styleForeground(theme.styles.Accent) != "117" {
		t.Fatalf("invalid generated theme did not fall back: selected=%v, err=%v", selected, err)
	}
}

func TestGeneratedThemeAppliesInterfaceRoles(t *testing.T) {
	p, err := parseOmarchyPalette([]byte(testOmarchyPalette("#123456")))
	if err != nil {
		t.Fatal(err)
	}
	theme := stylesFromOmarchyPalette(p)
	for name, role := range map[string]struct{ got, want string }{
		"event":            {styleForeground(theme.styles.Event), p["foreground"]},
		"accent":           {styleForeground(theme.styles.Accent), p["accent"]},
		"subtle":           {styleForeground(theme.styles.Subtle), p["muted"]},
		"border":           {styleBorderForeground(theme.styles.Sidebar), p["muted"]},
		"focus background": {styleBackground(theme.styles.Focus), p["accent"]},
		"form title":       {styleForeground(theme.formTheme.Focused.Title), p["accent"]},
		"form selected":    {styleForeground(theme.formTheme.Focused.SelectedOption), p["green"]},
		"form cursor":      {styleForeground(theme.formTheme.Focused.TextInput.Cursor), p["bright_yellow"]},
	} {
		if role.got != role.want {
			t.Errorf("%s = %q, want %q", name, role.got, role.want)
		}
	}
}

func styleForeground(style lipgloss.Style) string {
	color, _ := style.GetForeground().(lipgloss.Color)
	return string(color)
}

func styleBackground(style lipgloss.Style) string {
	color, _ := style.GetBackground().(lipgloss.Color)
	return string(color)
}

func styleBorderForeground(style lipgloss.Style) string {
	color, _ := style.GetBorderTopForeground().(lipgloss.Color)
	return string(color)
}

func testOmarchyPalette(accent string) string {
	return `[colors]
accent = "` + accent + `"
selection = "#243d56"
muted = "#304860"
background = "#16242d"
dark_background = "#101b21"
darker_background = "#0b1216"
lighter_background = "#1b2d40"
foreground = "#d6e2ee"
dark_foreground = "#4d86b0"
light_foreground = "#d6e2ee"
bright_foreground = "#f2fcff"
active_border_color = "#f2fcff"
active_tab_background = "#6fb8e3"
red = "#4d86b0"
yellow = "#6fa4c9"
orange = "#8bc9eb"
green = "#5e95bc"
cyan = "#b4e4f6"
blue = "#6fb8e3"
magenta = "#8bc9eb"
brown = "#456475"
bright_red = "#73a6cb"
bright_yellow = "#9dcae5"
bright_green = "#86b7d8"
bright_cyan = "#d1eef8"
bright_blue = "#f2fcff"
bright_magenta = "#b1d8ee"
`
}
