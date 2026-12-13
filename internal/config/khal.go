package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RenderKhal reads an existing khal config only to preserve its unrelated content.
// It never imports khal settings or calendars into the application configuration.
func RenderKhal(path string, cfg *Config) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read khal config: %w", err)
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	if len(data) == 0 {
		lines = nil
	}
	sections, err := khalSections(lines)
	if err != nil {
		return nil, fmt.Errorf("malformed khal config: %w", err)
	}
	wanted := khalCalendars(cfg.Sources)
	if len(wanted) == 0 {
		return nil, errors.New("no calendars available for khal config")
	}
	used := make(map[int]bool)
	for i := range wanted {
		for index, section := range sections {
			if used[index] || section.parent != "calendars" || section.level != 2 {
				continue
			}
			values := khalValues(lines[section.start+1 : section.end])
			if strings.TrimSpace(unquoteKhal(values["path"])) == wanted[i].path && khalRole(values["type"]) == wanted[i].role {
				wanted[i].section = index + 1
				used[index] = true
				break
			}
		}
	}
	var out []string
	if len(sections) > 0 {
		out = append(out, lines[:sections[0].start]...)
	}
	hasCalendars := false
	for index, section := range sections {
		if section.level == 1 && section.name == "go-khal" {
			continue
		}
		if section.level == 1 && section.name == "calendars" {
			hasCalendars = true
		}
		start := section.start
		end := section.end
		if index+1 < len(sections) && sections[index+1].start < end {
			end = sections[index+1].start
		}
		if section.parent == "calendars" && section.level == 2 {
			for _, entry := range wanted {
				if entry.section == index+1 {
					out = append(out, updateKhalCalendar(lines[start:end], entry)...)
					start = end
					break
				}
			}
		}
		if start < end {
			out = append(out, lines[start:end]...)
		}
		if section.level == 1 && section.name == "calendars" {
			for _, entry := range wanted {
				if entry.section == 0 {
					out = append(out, newKhalCalendar(entry)...)
				}
			}
		}
	}
	if len(sections) == 0 {
		out = append(out, lines...)
	}
	if !hasCalendars {
		if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
			out = append(out, "")
		}
		out = append(out, "[calendars]")
		for _, entry := range wanted {
			out = append(out, newKhalCalendar(entry)...)
		}
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}

func WriteKhal(path string, data []byte) error { return writeFileAtomic(path, data) }

type khalCalendar struct {
	path, role, name, color string
	addresses               []string
	readonly                bool
	section                 int
}

func khalCalendars(sources []Source) []khalCalendar {
	var out []khalCalendar
	for _, src := range sources {
		name := src.DisplayName
		if name == "" {
			name = src.Name
		}
		if name == "" {
			name = filepath.Base(src.Path)
		}
		entry := khalCalendar{path: src.Path, name: name, color: src.Color, readonly: src.ReadOnly,
			addresses: src.Addresses}
		if len(entry.addresses) == 0 && src.Email != "" {
			entry.addresses = []string{src.Email}
		}
		if src.Supports("events") || src.Supports("tasks") {
			entry.role = "calendar"
			out = append(out, entry)
		}
		if src.Supports("contacts") {
			entry.role = "birthdays"
			entry.name = name + " birthdays"
			entry.readonly = true
			out = append(out, entry)
		}
	}
	return out
}

func newKhalCalendar(entry khalCalendar) []string {
	return append([]string{"[[" + entry.name + "]]"}, khalCalendarFields(entry)...)
}

func khalCalendarFields(entry khalCalendar) []string {
	lines := []string{"path = " + strconv.Quote(entry.path), "type = " + entry.role}
	if entry.color != "" {
		lines = append(lines, "color = "+strconv.Quote(entry.color))
	}
	if entry.readonly {
		lines = append(lines, "readonly = true")
	}
	if len(entry.addresses) > 0 {
		lines = append(lines, "addresses = "+strings.Join(entry.addresses, ", "))
	}
	return lines
}

func updateKhalCalendar(lines []string, entry khalCalendar) []string {
	fields := khalCalendarFields(entry)
	for _, field := range fields {
		key, _, _ := strings.Cut(field, " = ")
		found := false
		for index, line := range lines[1:] {
			actual, _, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok && strings.TrimSpace(actual) == key {
				found = true
				// Preserve comments and manually configured values in matching calendars.
				_ = index
				break
			}
		}
		if !found {
			lines = append(lines, field)
		}
	}
	return lines
}

type khalSection struct {
	level        int
	name, parent string
	start, end   int
}

func khalSections(lines []string) ([]khalSection, error) {
	var sections []khalSection
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if comment := strings.Index(trimmed, " #"); comment >= 0 {
				trimmed = strings.TrimSpace(trimmed[:comment])
			}
		}
		if strings.HasPrefix(trimmed, "[") {
			level := 1
			if strings.HasPrefix(trimmed, "[[") {
				level = 2
			}
			closing := strings.Repeat("]", level)
			if !strings.HasSuffix(trimmed, closing) || len(trimmed) <= 2*level || strings.HasPrefix(trimmed, "[[[") {
				return nil, fmt.Errorf("line %d: invalid section header", index+1)
			}
			name := strings.TrimSpace(trimmed[level : len(trimmed)-level])
			if strings.ContainsAny(name, "[]") || name == "" {
				return nil, fmt.Errorf("line %d: invalid section header", index+1)
			}
			parent := ""
			if level == 2 {
				for j := len(sections) - 1; j >= 0; j-- {
					if sections[j].level == 1 {
						parent = sections[j].name
						break
					}
				}
				if parent != "calendars" {
					return nil, fmt.Errorf("line %d: calendar outside [calendars]", index+1)
				}
			}
			if len(sections) > 0 {
				sections[len(sections)-1].end = index
			}
			sections = append(sections, khalSection{level: level, name: name, parent: parent, start: index, end: len(lines)})
			continue
		}
		if len(sections) == 0 {
			return nil, fmt.Errorf("line %d: key outside a section", index+1)
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("line %d: invalid key", index+1)
		}
		if strings.TrimSpace(key) == "path" && sections[len(sections)-1].parent == "calendars" {
			value = strings.TrimSpace(value)
			if value == "" || (strings.HasPrefix(value, `"`) && !strings.HasSuffix(value, `"`)) ||
				(strings.HasPrefix(value, "'") && !strings.HasSuffix(value, "'")) {
				return nil, fmt.Errorf("line %d: invalid calendar path", index+1)
			}
		}
	}
	for _, section := range sections {
		if section.parent == "calendars" && khalValues(lines[section.start+1 : section.end])["path"] == "" {
			return nil, fmt.Errorf("calendar %q has no path", section.name)
		}
	}
	return sections, nil
}

func khalValues(lines []string) map[string]string {
	values := make(map[string]string)
	for _, line := range lines {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(strings.SplitN(value, " #", 2)[0])
		}
	}
	return values
}

func unquoteKhal(value string) string {
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	if unquoted, err := strconv.Unquote(value); err == nil {
		return unquoted
	}
	return value
}

func khalRole(value string) string {
	value = unquoteKhal(strings.TrimSpace(value))
	if value == "" || value == "calendar" {
		return "calendar"
	}
	return value
}
