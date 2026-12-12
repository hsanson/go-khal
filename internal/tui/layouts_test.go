package tui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/hsanson/go-khal/internal/calendar"
	"github.com/muesli/termenv"
)

func TestDeathAnniversaryAgendaShowsOnlyIconAndTitle(t *testing.T) {
	day := time.Date(2026, time.June, 7, 0, 0, 0, 0, time.Local)
	ev := calendar.Event{Summary: "Ada 1980--2025", Kind: calendar.EventKindDeathAnniversary, Start: day, End: day.AddDate(0, 0, 1), AllDay: true, Recurring: true}
	items := []AgendaListItem{{Day: day, Start: day, End: ev.End, Event: &ev}}
	line := agendaEventLine(renderAgendaFromItems(items, 60, 6, "15:04", DefaultStyles(), 0, 0, false).Text)
	if line != "   Ada 1980--2025" || strings.Contains(ev.Summary, "") {
		t.Fatalf("death anniversary agenda = %q, summary = %q", line, ev.Summary)
	}
}

func TestInteractiveAgendaTruncatesByDisplayWidth(t *testing.T) {
	day := time.Date(2026, time.October, 5, 0, 0, 0, 0, time.Local)
	event := calendar.Event{
		Summary: "Roadmap 你好",
		Start:   day.Add(11*time.Hour + 30*time.Minute),
		End:     day.Add(12*time.Hour + 30*time.Minute),
	}
	items := []AgendaListItem{{Day: day, Start: event.Start, End: event.End, Event: &event}}
	fullLine := "  " + iconForEvent(event) + " 11:30-12:30  " + event.Summary
	fullWidth := lipgloss.Width(fullLine)

	rendered := renderAgendaFromItems(items, fullWidth, 6, "15:04", DefaultStyles(), 0, 0, false)
	line := agendaEventLine(rendered.Text)
	if line != fullLine {
		t.Fatalf("fitting agenda line = %q, want %q", line, fullLine)
	}

	rendered = renderAgendaFromItems(items, fullWidth-4, 6, "15:04", DefaultStyles(), 0, 0, false)
	line = agendaEventLine(rendered.Text)
	if !utf8.ValidString(line) || !strings.HasSuffix(line, "…") {
		t.Fatalf("truncated agenda line = %q, want valid Unicode ending in ellipsis", line)
	}
	if got := lipgloss.Width(line); got != fullWidth-4 {
		t.Fatalf("truncated agenda width = %d, want %d", got, fullWidth-4)
	}
}

func TestMonthDayUsesFirstEventOnEachOccupiedDay(t *testing.T) {
	useTrueColor(t)
	week := time.Date(2026, time.October, 4, 0, 0, 0, 0, time.Local)
	events := []calendar.Event{
		{Start: week.AddDate(0, 0, 1).Add(9 * time.Hour), End: week.AddDate(0, 0, 1).Add(10 * time.Hour), Color: "#445566"},
		{Start: week.Add(23 * time.Hour), End: week.AddDate(0, 0, 2), Color: "#112233"},
		{Start: week.AddDate(0, 0, 2).Add(8 * time.Hour), End: week.AddDate(0, 0, 2).Add(9 * time.Hour)},
		{Start: week.AddDate(0, 0, 2).Add(9 * time.Hour), End: week.AddDate(0, 0, 2).Add(10 * time.Hour), Color: "#445566"},
		{Start: week.AddDate(0, 0, 3).Add(8 * time.Hour), End: week.AddDate(0, 0, 3).Add(9 * time.Hour), Color: "#445566"},
		{Start: week.AddDate(0, 0, 3), End: week.AddDate(0, 0, 4), AllDay: true, Color: "#778899"},
	}
	styles := DefaultStyles()
	row := renderWeekRow(week, week.AddDate(0, 0, 1), events, 30, time.Sunday, styles)
	for _, want := range []string{
		styles.RangeEndpoint.Foreground(lipgloss.Color("#112233")).Render(" 5"),
		styles.Accent.Render(" 6"),
		styleForColor(styles.Accent, "#778899").Render(" 7"),
	} {
		if !strings.Contains(row, want) {
			t.Errorf("month row %q missing %q", row, want)
		}
	}
	if strings.Contains(row, styleForColor(styles.Accent, "#112233").Render(" 6")) ||
		strings.Contains(row, styleForColor(styles.Accent, "#778899").Render(" 8")) {
		t.Errorf("month row colors an event on its exclusive end date: %q", row)
	}
	uncolored := renderWeekRow(week, week.AddDate(0, 0, 2), events, 30, time.Sunday, styles)
	if !strings.Contains(uncolored, styles.RangeEndpoint.Render(" 6")) {
		t.Errorf("selected day without a calendar color lost its readable foreground: %q", uncolored)
	}
}

func TestAgendaCalendarColorOnlyOnEventAndTaskIcons(t *testing.T) {
	useTrueColor(t)
	day := time.Date(2026, time.October, 5, 0, 0, 0, 0, time.Local)
	ev := calendar.Event{Summary: "Meeting", Start: day.Add(9 * time.Hour), End: day.Add(10 * time.Hour), Color: "#112233"}
	todo := calendar.Todo{Summary: "Done", Color: "#445566", Status: "COMPLETED"}
	styles := DefaultStyles()
	items := []AgendaListItem{
		{Day: day, Event: &ev},
		{Day: day, Todo: &todo},
	}
	rendered := renderAgendaFromItems(items, 40, 6, "15:04", styles, 0, 0, true).Text
	eventLine := styles.SelectedRow.Render("  ") +
		styles.SelectedRow.Foreground(lipgloss.Color(ev.Color)).Render(iconForEvent(ev)) +
		styles.SelectedRow.Render(" 09:00-10:00  Meeting")
	taskLine := styles.Subtle.Render("  ") +
		styleForColor(styles.Accent, todo.Color).Render("󰄱") +
		styles.Subtle.Render(" Done")
	if !strings.Contains(rendered, eventLine) || !strings.Contains(rendered, taskLine) {
		t.Errorf("agenda colors must stay on icons, including selected events and completed tasks: %q", rendered)
	}
	rendered = renderAgendaFromItems(items, 40, 6, "15:04", styles, 1, 0, true).Text
	selectedTask := styles.SelectedRow.Render("  ") +
		styles.SelectedRow.Foreground(lipgloss.Color(todo.Color)).Render("󰄱") +
		styles.SelectedRow.Render(" Done")
	if !strings.Contains(rendered, selectedTask) {
		t.Errorf("selected completed task lost its colored checkbox: %q", rendered)
	}
}

func TestCalendarListColorsOnlyCheckbox(t *testing.T) {
	useTrueColor(t)
	cal := calendar.Calendar{Source: "src", Name: "Work", Color: "#112233"}
	key := calendarKey(cal.Source, cal.Name)
	m := Model{
		data:               calendar.Dataset{Calendars: []calendar.Calendar{cal}},
		styles:             DefaultStyles(),
		calendarOrder:      []string{key},
		calendarVisibility: map[string]bool{key: true},
		mouse:              &mouseState{},
	}
	got := m.renderCalendarListPane(28, 5, 0, 0)
	want := styleForColor(m.styles.Accent, cal.Color).Render("") + " Work"
	if !strings.Contains(got, want) || strings.Contains(got, styleForColor(m.styles.Accent, cal.Color).Render("Work")) {
		t.Fatalf("calendar row colors more than its checkbox: %q", got)
	}
}

func useTrueColor(t *testing.T) {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
}

func agendaEventLine(rendered string) string {
	lines := strings.Split(ansi.Strip(rendered), "\n")
	if len(lines) < 2 {
		return ""
	}
	return strings.TrimRight(lines[1], " ")
}
