package config

import (
	"fmt"
	"sort"
	"strings"
)

// Keys are Bubble Tea key names. Workspace bindings do not affect editors or dialogs.
var defaultKeys = map[string][]string{
	"quit":                    {"esc", "q", "ctrl+c"},
	"help":                    {"?"},
	"previous_pane":           {"h", "shift+tab"},
	"next_pane":               {"l", "tab"},
	"calendar_previous_day":   {"k", "left"},
	"calendar_next_day":       {"j", "right"},
	"calendar_previous_week":  {"ctrl+k", "up"},
	"calendar_next_week":      {"ctrl+j", "down"},
	"calendar_previous_month": {"["},
	"calendar_next_month":     {"]"},
	"calendar_previous_year":  {"{"},
	"calendar_next_year":      {"}"},
	"calendar_agenda":         {"enter"},
	"calendar_today":          {"t"},
	"calendar_new":            {"n"},
	"calendar_calendars":      {"c"},
	"agenda_previous_item":    {"k", "up"},
	"agenda_next_item":        {"j", "down"},
	"agenda_page_up":          {"ctrl+b"},
	"agenda_page_down":        {"ctrl+f"},
	"agenda_previous_week":    {"ctrl+k"},
	"agenda_next_week":        {"ctrl+j"},
	"agenda_previous_month":   {"["},
	"agenda_next_month":       {"]"},
	"agenda_previous_year":    {"{"},
	"agenda_next_year":        {"}"},
	"agenda_previous_arrow":   {"left"},
	"agenda_next_day":         {"right"},
	"agenda_new":              {"n"},
	"agenda_edit":             {"e"},
	"agenda_details":          {"enter"},
	"agenda_delete":           {"ctrl+d"},
	"agenda_toggle_all":       {"f"},
	"agenda_minimap":          {"g"},
	"agenda_toggle_done":      {" ", "x", "d"},
	"agenda_priority":         {"p"},
	"agenda_mode":             {"m"},
	"agenda_today":            {"t"},
	"agenda_open_url":         {"o"},
	"agenda_copy_url":         {"y"},
	"agenda_calendars":        {"c"},
	"details_back":            {"enter", " "},
	"details_edit":            {"e"},
	"details_new":             {"n"},
	"details_delete":          {"ctrl+d"},
	"details_scroll_down":     {"j", "down"},
	"details_scroll_up":       {"k", "up"},
	"details_open_url":        {"o"},
	"details_copy_url":        {"y"},
	"calendars_next":          {"j", "down"},
	"calendars_previous":      {"k", "up"},
	"calendars_toggle":        {" ", "enter"},
	"calendars_agenda":        {"c"},
}

type keysFile struct {
	Quit         []string            `toml:"quit"`
	Help         []string            `toml:"help"`
	PreviousPane []string            `toml:"previous_pane"`
	NextPane     []string            `toml:"next_pane"`
	Calendar     map[string][]string `toml:"calendar"`
	Agenda       map[string][]string `toml:"agenda"`
	Details      map[string][]string `toml:"details"`
	Calendars    map[string][]string `toml:"calendars"`
}

type keyTable struct {
	pane     string
	bindings map[string][]string
}

func (keys keysFile) tables() []keyTable {
	return []keyTable{
		{"calendar", keys.Calendar},
		{"agenda", keys.Agenda},
		{"details", keys.Details},
		{"calendars", keys.Calendars},
	}
}

func keySetting(action string) string {
	for _, pane := range []string{"calendar", "agenda", "details", "calendars"} {
		if rest, ok := strings.CutPrefix(action, pane+"_"); ok {
			return "keys." + pane + "." + rest
		}
	}
	return "keys." + action
}

func defaultKeyBindings() map[string][]string {
	keys := make(map[string][]string, len(defaultKeys))
	for action, bindings := range defaultKeys {
		keys[action] = append([]string(nil), bindings...)
	}
	return keys
}

func (c *Config) KeyBindings(action string) []string {
	if c != nil && c.Keys != nil {
		if bindings, ok := c.Keys[action]; ok {
			return bindings
		}
	}
	return defaultKeys[action]
}

func (c *Config) validateKeys() error {
	for action := range c.Keys {
		if _, ok := defaultKeys[action]; !ok {
			return fmt.Errorf("%s: unknown action", keySetting(action))
		}
	}
	for _, pane := range []string{"calendar", "agenda", "details", "calendars"} {
		seen := make(map[string]string)
		actions := make([]string, 0, len(defaultKeys))
		for action := range defaultKeys {
			if strings.HasPrefix(action, pane+"_") || action == "quit" || action == "help" || action == "previous_pane" || action == "next_pane" {
				actions = append(actions, action)
			}
		}
		sort.Strings(actions)
		for _, action := range actions {
			for _, key := range c.KeyBindings(action) {
				if key == "" || (key != " " && strings.TrimSpace(key) != key) {
					return fmt.Errorf("%s: empty or padded key", keySetting(action))
				}
				if previous, ok := seen[key]; ok {
					return fmt.Errorf("%s: %q conflicts with %s in %s pane", keySetting(action), key, keySetting(previous), pane)
				}
				seen[key] = action
			}
		}
	}
	return nil
}
