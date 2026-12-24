package tui

import (
	"fmt"
	"strings"
)

func displayKey(key string) string {
	if key == " " {
		return "spc"
	}
	return key
}

func (m Model) keyLabel(action, separator string) string {
	bindings := m.cfg.KeyBindings(action)
	labels := make([]string, len(bindings))
	for i, key := range bindings {
		labels[i] = displayKey(key)
	}
	return strings.Join(labels, separator)
}

func (m Model) firstKey(action string) string {
	bindings := m.cfg.KeyBindings(action)
	if len(bindings) == 0 {
		return "–"
	}
	return displayKey(bindings[0])
}

func (m Model) footerKey(action, label string) string {
	bindings := m.cfg.KeyBindings(action)
	if len(bindings) == 0 {
		return ""
	}
	if len(bindings) > 2 {
		bindings = bindings[:2]
	}
	labels := make([]string, len(bindings))
	for i, key := range bindings {
		labels[i] = displayKey(key)
	}
	return "[" + strings.Join(labels, "/") + "] " + label
}

func (m Model) footerPair(next, previous, label string) string {
	if len(m.cfg.KeyBindings(next)) == 0 || len(m.cfg.KeyBindings(previous)) == 0 {
		return ""
	}
	nextKey, previousKey := m.firstKey(next), m.firstKey(previous)
	if strings.ContainsAny(nextKey+previousKey, "[]{}") {
		return previousKey + " / " + nextKey + " " + label
	}
	return "[" + nextKey + "/" + previousKey + "] " + label
}

func joinHints(hints ...string) string {
	var nonempty []string
	for _, hint := range hints {
		if hint != "" {
			nonempty = append(nonempty, hint)
		}
	}
	return strings.Join(nonempty, "  ")
}

func (m Model) workspaceLegend() string {
	base := []string{m.footerKey("quit", "Exit"), m.footerPair("previous_pane", "next_pane", "Pane")}
	kind := "events"
	if m.showTasksMode {
		kind = "tasks"
	}
	canCreate := m.firstWritableCalendarKey(kind) != ""
	switch m.focusedPane {
	case paneCalendar:
		newAction := ""
		if canCreate {
			newAction = m.footerKey("calendar_new", "New")
		}
		return joinHints(append(base,
			m.footerPair("calendar_next_day", "calendar_previous_day", "Day"),
			m.footerPair("calendar_next_week", "calendar_previous_week", "Week"),
			m.footerPair("calendar_next_month", "calendar_previous_month", "Month"),
			m.footerPair("calendar_next_year", "calendar_previous_year", "Year"),
			m.footerKey("calendar_agenda", "Agenda"), newAction, m.footerKey("help", "Help"))...)
	case paneCalendars:
		return joinHints(append(base, m.footerPair("calendars_next", "calendars_previous", "Calendar"),
			m.footerKey("calendars_toggle", "Hide/Show"), m.footerKey("help", "Help"))...)
	case paneDetails:
		edit := ""
		if m.selectedItemEditable() {
			edit = m.footerKey("details_edit", "Edit")
		}
		newAction := ""
		if canCreate {
			newAction = m.footerKey("details_new", "New")
		}
		return joinHints(append(base, m.footerPair("details_scroll_down", "details_scroll_up", "Scroll"),
			edit, newAction, m.footerKey("help", "Help"))...)
	}
	edit := ""
	if m.selectedItemEditable() {
		edit = m.footerKey("agenda_edit", "Edit")
	}
	newAction := ""
	if canCreate {
		newAction = m.footerKey("agenda_new", "New")
	}
	item := "Event"
	if m.showTasksMode {
		item = "Task"
	}
	hints := append(base, m.footerPair("agenda_next_item", "agenda_previous_item", item),
		m.footerPair("agenda_next_week", "agenda_previous_week", "Week"),
		m.footerPair("agenda_next_month", "agenda_previous_month", "Month"),
		m.footerPair("agenda_next_year", "agenda_previous_year", "Year"),
		m.footerKey("agenda_details", "Details"), edit, newAction)
	if m.showTasksMode && m.selectedItemEditable() && len(m.cfg.KeyBindings("agenda_toggle_done")) > 0 {
		hints = append(hints, "["+m.firstKey("agenda_toggle_done")+"] Done/Undone")
	}
	return joinHints(append(hints, m.footerKey("help", "Help"))...)
}

func (m Model) workspaceHelpLines() []string {
	lines := []string{}
	add := func(action, description string) {
		if keys := m.keyLabel(action, ", "); keys != "" {
			if len(keys) >= 12 {
				lines = append(lines, keys+"  "+description)
			} else {
				lines = append(lines, fmt.Sprintf("%-12s%s", keys, description))
			}
		}
	}
	add("quit", "Exit")
	add("previous_pane", "Previous pane")
	add("next_pane", "Next pane")
	switch m.focusedPane {
	case paneCalendar:
		add("calendar_previous_day", "Previous day")
		add("calendar_next_day", "Next day")
		add("calendar_previous_week", "Previous week")
		add("calendar_next_week", "Next week")
		add("calendar_previous_month", "Previous month")
		add("calendar_next_month", "Next month")
		add("calendar_previous_year", "Previous year")
		add("calendar_next_year", "Next year")
		add("calendar_agenda", "Focus Agenda at date")
		add("calendar_today", "Jump to today")
		add("calendar_new", "New event/task (writable calendar required)")
		add("calendar_calendars", "Focus Calendars")
	case paneCalendars:
		add("calendars_next", "Next calendar")
		add("calendars_previous", "Previous calendar")
		add("calendars_toggle", "Hide/show calendar")
		add("calendars_agenda", "Focus Agenda")
	case paneDetails:
		add("details_scroll_down", "Scroll down")
		add("details_scroll_up", "Scroll up")
		add("details_back", "Back to Agenda")
		add("details_edit", "Edit selected item (writable items only)")
		add("details_new", "New item (writable calendar required)")
		add("details_delete", "Delete selected item (writable items only)")
		add("details_open_url", "Open selected event URL")
		add("details_copy_url", "Copy selected event URL")
	case paneAgenda:
		item := "event"
		if m.showTasksMode {
			item = "task"
		}
		add("agenda_next_item", "Next "+item)
		add("agenda_previous_item", "Previous "+item)
		add("agenda_page_down", "Page down")
		add("agenda_page_up", "Page up")
		add("agenda_previous_arrow", "Focus Calendar")
		add("agenda_next_day", "Next day")
		add("agenda_previous_week", "Previous week")
		add("agenda_next_week", "Next week")
		add("agenda_previous_month", "Previous month")
		add("agenda_next_month", "Next month")
		add("agenda_previous_year", "Previous year")
		add("agenda_next_year", "Next year")
		add("agenda_today", "Jump to today")
		add("agenda_details", "Focus Details")
		add("agenda_edit", "Edit selected "+item+" (writable items only)")
		add("agenda_new", "New "+item+" (writable calendar required)")
		add("agenda_delete", "Delete selected "+item+" (writable items only)")
		add("agenda_calendars", "Focus Calendars")
		toggleDescription := "Show/hide free and declined"
		if m.showTasksMode {
			toggleDescription = "Show/hide completed tasks"
		}
		add("agenda_toggle_all", toggleDescription)
		add("agenda_mode", "Switch events/tasks")
		if m.showTasksMode {
			add("agenda_toggle_done", "Toggle task done")
			add("agenda_priority", "Cycle task priority")
		} else {
			add("agenda_minimap", "Show/hide minimap")
		}
		add("agenda_open_url", "Open selected event URL")
		add("agenda_copy_url", "Copy selected event URL")
	}
	add("help", "Toggle help")
	return lines
}
