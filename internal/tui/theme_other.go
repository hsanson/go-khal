//go:build !linux

package tui

import (
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
)

type themeMonitor struct{}

func newThemeMonitor() (*themeMonitor, themeStyles, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, defaultInteractiveTheme(), err
	}
	if err := installThemeTemplate(home); err != nil {
		return nil, defaultInteractiveTheme(), err
	}
	generated := filepath.Join(home, ".local", "state", "omarchy", "current", "theme", "go-khal.toml")
	override := filepath.Join(home, ".config", "go-khal", "theme.toml")
	theme, _, err := initialTheme(generated, override)
	return nil, theme, err
}

func (m *themeMonitor) wait() tea.Cmd { return nil }

func (m *themeMonitor) close() {}
