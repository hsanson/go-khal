package tui

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/hsanson/go-khal/internal/calendar"
	"github.com/hsanson/go-khal/internal/config"
)

func TestAttendeesInputPreservesOptionalRole(t *testing.T) {
	attendees := []calendar.Attendee{
		{Name: "Ada Lovelace", Email: "ada@example.test"},
		{Name: "Grace Hopper", Email: "grace@example.test", Role: "optional"},
	}
	raw := attendeesInput(attendees)
	if raw != "Ada Lovelace <ada@example.test>; Grace Hopper <grace@example.test> [optional]" {
		t.Fatalf("unexpected attendees input: %q", raw)
	}
	parsed := parseAttendeesInput(raw)
	if !reflect.DeepEqual(parsed, attendees) {
		t.Fatalf("parsed attendees mismatch:\n got: %#v\nwant: %#v", parsed, attendees)
	}
}

func TestEventResponseDisplaysAvoidDefaultLabel(t *testing.T) {
	if got := eventRSVPDisplayValue("needs-action"); got != "no response" {
		t.Fatalf("needs-action RSVP display = %q", got)
	}
	if got := eventRSVPDisplayValue(""); got != "-" {
		t.Fatalf("empty RSVP display = %q", got)
	}
	if got := eventAvailabilityDisplay(""); got != "calendar default" {
		t.Fatalf("empty availability display = %q", got)
	}
	if got := eventVisibilityDisplay(""); got != "calendar default" {
		t.Fatalf("empty visibility display = %q", got)
	}
}

func TestEventDetailsShowRSVP(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	ev := calendar.Event{Summary: "Test2", UserRSVP: "yes"}

	got := m.renderEventDetailsFor(ev, 80, 20)
	if !strings.Contains(got, "RSVP") || !strings.Contains(got, "yes") {
		t.Fatalf("event details do not show RSVP:\n%s", got)
	}
}

func TestEventDetailsShowReadOnlyFields(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	ev := calendar.Event{
		Summary:      "Planning",
		Description:  "private notes",
		DisplayName:  "Personal",
		Organizer:    "organizer@example.test",
		Availability: "free",
		Visibility:   "private",
		Timezone:     "Europe/Berlin",
		URL:          "https://meet.google.com/abc-defg-hij",
	}

	got := m.renderEventDetailsFor(ev, 100, 100)
	for _, value := range []string{
		"Calendar", "Personal", "Organizer", "organizer@example.test",
		"Availability", "Visibility", "Timezone", "Description", "private notes",
		googleMeetProvider, " Join", " Copy", "", "URL", " Open", ev.URL,
	} {
		if !strings.Contains(got, value) {
			t.Fatalf("event details do not contain %q:\n%s", value, got)
		}
	}
	if count := strings.Count(got, ev.URL); count != 1 {
		t.Fatalf("video-call URL rendered %d times, want once in URL section:\n%s", count, got)
	}
}

func TestDetailsDescriptionWrapsCompleteText(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	got := strings.Split(ansi.Strip(m.renderGroupedDetails(nil,
		"alpha beta gamma delta\n\n\nabcdefghijklmnopqrs\n界界界界界界界界界",
		20, 20,
	)), "\n")
	for i := range got {
		got[i] = strings.TrimRight(got[i], " ")
	}

	want := []string{
		"   alpha beta gamma",
		"   delta",
		"",
		"",
		"   abcdefghijklmnopq",
		"   rs",
		"   界界界界界界界界",
		"   界",
	}
	if !reflect.DeepEqual(got[1:1+len(want)], want) {
		t.Fatalf("description lines:\n got: %#v\nwant: %#v", got[1:1+len(want)], want)
	}
}

func TestEventDetailsPreserveDescriptionLinksAndOtherProviders(t *testing.T) {
	meet := "https://meet.google.com/abc-defg-hij"
	zoom := "https://acme.zoom.us/j/123456789"
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	got := m.renderEventDetailsFor(calendar.Event{
		URL:         zoom,
		Description: "Use this room when needed: " + meet,
	}, 100, 100)

	if count := strings.Count(got, meet); count != 1 {
		t.Fatalf("description Meet URL rendered %d times, want once:\n%s", count, got)
	}
	if !strings.Contains(got, zoom) {
		t.Fatalf("non-Google video URL was replaced:\n%s", got)
	}
	if !strings.Contains(got, " Join") || !strings.Contains(got, " Copy") {
		t.Fatalf("Google Meet controls missing:\n%s", got)
	}
}

func TestEventDetailsLocationActionsPreserveLocationAndVideoCall(t *testing.T) {
	const meet = "https://meet.google.com/abc-defg-hij"
	location := "Join online at " + meet
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)

	got := m.renderEventDetailsFor(calendar.Event{Location: location}, 100, 100)
	for _, value := range []string{location, " Open", googleMeetProvider, " Join"} {
		if !strings.Contains(got, value) {
			t.Fatalf("event details do not contain %q:\n%s", value, got)
		}
	}

	for _, location := range []string{"", "Room 4"} {
		got := m.renderEventDetailsFor(calendar.Event{Location: location}, 100, 100)
		if strings.Contains(got, " Open") {
			t.Fatalf("Location %q rendered actions without a web URL:\n%s", location, got)
		}
	}
}

func TestEventDetailsURLSectionLayoutAndVisibility(t *testing.T) {
	const value = "Primary https://example.test/one. Backup http://example.test/two"
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	got := ansi.Strip(m.renderEventDetailsFor(calendar.Event{Location: "Room 4", URL: value}, 100, 100))
	lines := strings.Split(got, "\n")
	locationLine, urlLine := -1, -1
	for i, line := range lines {
		if strings.Contains(line, "Location") {
			locationLine = i
		}
		if strings.Contains(line, "") && strings.Contains(line, "URL") {
			urlLine = i
		}
	}
	if locationLine < 0 || urlLine != locationLine+2 || strings.TrimSpace(lines[locationLine+1]) != "" {
		t.Fatalf("URL section is not blank-separated from Location:\n%s", got)
	}
	if !strings.Contains(lines[urlLine], value) || urlLine+1 >= len(lines) ||
		!strings.Contains(lines[urlLine+1], " Open") || !strings.Contains(lines[urlLine+1], " Copy") {
		t.Fatalf("URL content and controls are not on consecutive aligned rows:\n%s", got)
	}

	for _, value := range []string{"", "   "} {
		got := m.renderEventDetailsFor(calendar.Event{URL: value}, 100, 100)
		if strings.Contains(got, "") {
			t.Fatalf("blank URL %q rendered a URL section:\n%s", value, got)
		}
	}
	got = m.renderEventDetailsFor(calendar.Event{URL: "ftp://example.test/file"}, 100, 100)
	if !strings.Contains(got, "ftp://example.test/file") || strings.Contains(got, " Open") {
		t.Fatalf("non-web URL field did not render as content without actions:\n%s", got)
	}
}

func TestTodoDetailsShowReadOnlyFields(t *testing.T) {
	start := time.Date(2026, time.October, 23, 9, 0, 0, 0, time.UTC)
	due := start.Add(2 * time.Hour)
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	todo := calendar.Todo{
		Summary: "Prepare notes", Description: "Draft agenda", DisplayName: "Work",
		Status: "IN-PROCESS", Percent: 50, Priority: 1, Start: &start, Due: &due,
	}

	got := m.renderTodoDetailsFor(todo, "todo-range", 100, 100)
	for _, value := range []string{
		"Calendar", "Work", "Start", "Due", "Status", "Completed",
		"Progress", "50%", "Priority", "Description", "Draft agenda",
	} {
		if !strings.Contains(got, value) {
			t.Fatalf("task details do not contain %q:\n%s", value, got)
		}
	}
}

func TestKeyboardURLsDeduplicateActionableLinks(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "local", Name: "personal"}
	ev := calendar.Event{
		UID: "event", Source: cal.Source, Calendar: cal.Name, Start: now, End: now.Add(time.Hour),
		URL:      "Primary https://meet.google.com/abc-defg-hij. Backup https://example.test/ignored",
		Location: "Map https://maps.example.test/place, then https://example.test/ignored",
		Description: "Call https://meet.google.com/abc-defg-hij and https://zoom.us/j/123456789. " +
			"Plain https://example.test/not-clickable",
	}
	m := NewModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{ev}}, nil)
	want := []urlChoice{
		{label: "URL", url: "https://meet.google.com/abc-defg-hij"},
		{label: "Location", url: "https://maps.example.test/place"},
		{label: "Zoom", url: "https://zoom.us/j/123456789"},
	}
	if got := m.selectedURLs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("selected URLs = %#v, want %#v", got, want)
	}
}

func TestKeyboardURLSingleTargetInBothPanes(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "local", Name: "personal"}
	ev := calendar.Event{UID: "event", Source: cal.Source, Calendar: cal.Name, Start: now, End: now.Add(time.Hour),
		Location: "Map: https://maps.example.test/place. Backup https://example.test/ignored"}
	m := NewModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{ev}}, nil)
	for _, pane := range []workspacePane{paneAgenda, paneDetails} {
		for _, key := range []rune{'o', 'y'} {
			m.focusedPane = pane
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			next := updated.(Model)
			if cmd == nil || next.urlPicker != nil {
				t.Fatalf("%c in pane %d did not act directly on single URL", key, pane)
			}
			help := strings.Join(next.helpLines(), "\n")
			if !strings.Contains(help, "Open selected event URL") || !strings.Contains(help, "Copy selected event URL") ||
				strings.Contains(help, "Join video call") {
				t.Fatalf("pane %d URL help = %q", pane, help)
			}
			updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
			if cmd != nil || updated.(Model).urlPicker != nil {
				t.Fatalf("legacy v shortcut still acts in pane %d", pane)
			}
		}
	}
	if got := m.selectedURLs(); len(got) != 1 || got[0].url != "https://maps.example.test/place" {
		t.Fatalf("single actionable URL = %#v", got)
	}
}

func TestKeyboardURLPickerNavigationAndCancel(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "local", Name: "personal"}
	ev := calendar.Event{UID: "event", Source: cal.Source, Calendar: cal.Name, Start: now, End: now.Add(time.Hour),
		URL: "https://example.test/event", Location: "https://maps.example.test/place"}
	m := NewModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{ev}}, nil)
	m.width, m.height = 100, 40
	for _, pane := range []workspacePane{paneAgenda, paneDetails} {
		for _, key := range []rune{'o', 'y'} {
			m.focusedPane = pane
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			pickerModel := updated.(Model)
			if cmd != nil || pickerModel.urlPicker == nil || pickerModel.urlPicker.copy != (key == 'y') {
				t.Fatalf("%c in pane %d did not open the correct chooser", key, pane)
			}
			if view := ansi.Strip(pickerModel.View()); !strings.Contains(view, "https://example.test/event") ||
				!strings.Contains(view, "https://maps.example.test/place") ||
				!strings.Contains(view, "[enter] Select") {
				t.Fatalf("URL chooser missing choices or keyboard help:\n%s", view)
			}
			for _, step := range []struct {
				key  string
				want int
			}{{"j", 1}, {"k", 0}, {"up", 1}, {"down", 0}, {"j", 1}} {
				updated, cmd = pickerModel.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(step.key)})
				pickerModel = updated.(Model)
				if cmd != nil || pickerModel.urlPicker.cursor != step.want {
					t.Fatalf("%c picker key %s cursor = %d, want %d", key, step.key, pickerModel.urlPicker.cursor, step.want)
				}
			}
			updated, cmd = pickerModel.Update(tea.KeyMsg{Type: tea.KeyEnter})
			selected := updated.(Model)
			if cmd == nil || selected.urlPicker != nil || selected.focusedPane != pane {
				t.Fatalf("%c in pane %d did not select and close chooser", key, pane)
			}
			if key == 'y' && (selected.locationCopyStatusID != 1 || selected.urlFieldCopyStatusID != 0) {
				t.Fatalf("y in pane %d did not copy the selected Location URL", pane)
			}
			for _, cancel := range []string{"esc", "q"} {
				updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				pickerModel = updated.(Model)
				updated, cmd = pickerModel.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(cancel)})
				if cmd != nil || updated.(Model).urlPicker != nil {
					t.Fatalf("%c picker %s did not cancel", key, cancel)
				}
			}
		}
	}
}

func TestKeyboardURLNoTargetIsInert(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	for _, pane := range []workspacePane{paneAgenda, paneDetails} {
		for _, key := range []rune{'o', 'y'} {
			m.focusedPane = pane
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			next := updated.(Model)
			if cmd != nil || next.urlPicker != nil || next.actionErr != "" ||
				strings.Contains(ansi.Strip(next.View()), "No URLs") {
				t.Fatalf("%c in empty pane %d changed the view or started an action", key, pane)
			}
		}
	}
	now := time.Now()
	cal := calendar.Calendar{Source: "local", Name: "personal"}
	todo := calendar.Todo{UID: "task", Source: cal.Source, Calendar: cal.Name, Due: &now, Description: "https://example.test/task"}
	m = NewTaskModeModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: []calendar.Todo{todo}}, nil)
	if len(m.agendaItems()) == 0 {
		t.Fatal("task item missing")
	}
	if got := m.selectedURLs(); len(got) != 0 {
		t.Fatalf("task URLs should not be offered: %#v", got)
	}
	m = NewModel(&config.Config{}, calendar.Dataset{}, nil)
	m.showAllMode = true
	if items := m.agendaItems(); len(items) == 0 || !items[0].IsFree {
		t.Fatal("free-time item missing")
	}
	if got := m.selectedURLs(); len(got) != 0 {
		t.Fatalf("free-time URLs should not be offered: %#v", got)
	}
}

func TestKeyboardURLCopyFeedback(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "local", Name: "personal"}
	for _, tc := range []struct {
		name   string
		event  calendar.Event
		status func(Model, string, error) tea.Msg
	}{
		{
			name:  "URL field with prose",
			event: calendar.Event{URL: "Primary https://example.test/place"},
			status: func(m Model, url string, err error) tea.Msg {
				return urlFieldCopiedMsg{id: m.urlFieldCopyStatusID, value: url, err: err}
			},
		},
		{
			name:  "Location with prose",
			event: calendar.Event{Location: "Room https://maps.example.test/place"},
			status: func(m Model, url string, err error) tea.Msg {
				return locationCopiedMsg{id: m.locationCopyStatusID, value: url, err: err}
			},
		},
		{
			name:  "video call",
			event: calendar.Event{Description: "Join https://zoom.us/j/123456789"},
			status: func(m Model, url string, err error) tea.Msg {
				return videoCallCopiedMsg{id: m.videoCallCopyStatusID, url: url, err: err}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := tc.event
			ev.UID, ev.Source, ev.Calendar = "event", cal.Source, cal.Name
			ev.Start, ev.End = now, now.Add(time.Hour)
			m := NewModel(&config.Config{}, calendar.Dataset{
				Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{ev},
			}, nil)
			choice := m.selectedURLs()
			if len(choice) != 1 {
				t.Fatalf("URL choices = %#v, want one", choice)
			}
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
			next := updated.(Model)
			if cmd == nil {
				t.Fatal("keyboard copy did not start")
			}
			updated, tick := next.Update(tc.status(next, choice[0].url, nil))
			next = updated.(Model)
			rendered := next.renderEventDetailsFor(ev, 100, 100)
			if tick == nil || !strings.Contains(rendered, " Copied") || strings.Contains(next.View(), "Copied URL") {
				t.Fatalf("keyboard copy did not update only its button:\n%s", rendered)
			}
			updated, tick = next.Update(tc.status(next, choice[0].url, errors.New("clipboard unavailable")))
			next = updated.(Model)
			if tick != nil || !strings.Contains(next.renderEventDetailsFor(ev, 100, 100), " Copy Failed") {
				t.Fatal("keyboard copy failure did not update its button")
			}
		})
	}
}

func TestVideoCallLaunchFailureSetsActionError(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	updated, _ := m.Update(urlOpenedMsg{err: errors.New("launcher failed")})
	if got := updated.(Model).actionErr; got != "launcher failed" {
		t.Fatalf("action error = %q, want launcher failure", got)
	}
}

func TestVideoCallCopyFeedback(t *testing.T) {
	const callURL = "https://meet.google.com/abc-defg-hij"
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	m.videoCallCopyStatusID = 1

	updated, cmd := m.Update(videoCallCopiedMsg{id: 1, url: callURL})
	next := updated.(Model)
	if cmd == nil || !strings.Contains(next.renderEventDetailsFor(calendar.Event{URL: callURL}, 100, 100), " Copied") {
		t.Fatal("successful copy did not update the activated Copy button")
	}
	if strings.Contains(next.View(), "Copied Google Meet URL") {
		t.Fatal("successful copy still rendered feedback in the Agenda header")
	}

	updated, _ = next.Update(videoCallCopyStatusExpiredMsg{id: next.videoCallCopyStatusID})
	next = updated.(Model)
	if strings.Contains(next.renderEventDetailsFor(calendar.Event{URL: callURL}, 100, 100), " Copied") {
		t.Fatal("Copied button label remained visible after expiry")
	}

	next.videoCallCopyStatusID++
	updated, cmd = next.Update(videoCallCopiedMsg{
		id: next.videoCallCopyStatusID, url: callURL, err: errors.New("clipboard unavailable"),
	})
	next = updated.(Model)
	if cmd != nil || !strings.Contains(next.renderEventDetailsFor(calendar.Event{URL: callURL}, 100, 100), " Copy Failed") {
		t.Fatal("copy failure did not update the activated Copy button")
	}

	const otherURL = "https://meet.google.com/xyz-abcd-efg"
	updated, _ = next.Update(videoCallCopiedMsg{id: 1, url: otherURL})
	next = updated.(Model)
	if !strings.Contains(next.renderEventDetailsFor(calendar.Event{URL: callURL}, 100, 100), " Copy Failed") {
		t.Fatal("stale copy completion replaced newer failure feedback")
	}
	otherLines, _ := next.videoCallDetailLines(videoCall{provider: googleMeetProvider, url: otherURL}, 100, 0)
	if other := strings.Join(otherLines, "\n"); !strings.Contains(other, " Copy") || strings.Contains(other, "Copy Failed") {
		t.Fatalf("copy feedback leaked to another Google Meet row:\n%s", other)
	}

	updated, _ = next.Update(videoCallCopyStatusExpiredMsg{id: 1})
	next = updated.(Model)
	if !strings.Contains(next.renderEventDetailsFor(calendar.Event{URL: callURL}, 100, 100), " Copy Failed") {
		t.Fatal("stale success expiry cleared newer failure feedback")
	}
}

func TestLocationCopyFeedback(t *testing.T) {
	const location = "Room https://maps.example.test/place"
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	m.locationCopyStatusID = 1

	updated, cmd := m.Update(locationCopiedMsg{id: 1, value: location})
	next := updated.(Model)
	lines, _ := next.locationDetailLines(location, 100, 0)
	if cmd == nil || !strings.Contains(strings.Join(lines, "\n"), " Copied") {
		t.Fatal("successful Location copy did not update the activated Copy button")
	}

	updated, _ = next.Update(locationCopyStatusExpiredMsg{id: 1})
	next = updated.(Model)
	lines, _ = next.locationDetailLines(location, 100, 0)
	if strings.Contains(strings.Join(lines, "\n"), " Copied") {
		t.Fatal("Location Copied label remained visible after expiry")
	}

	next.locationCopyStatusID++
	updated, cmd = next.Update(locationCopiedMsg{
		id: next.locationCopyStatusID, value: location, err: errors.New("clipboard unavailable"),
	})
	next = updated.(Model)
	lines, _ = next.locationDetailLines(location, 100, 0)
	if cmd != nil || !strings.Contains(strings.Join(lines, "\n"), " Copy Failed") {
		t.Fatal("Location copy failure did not update the activated Copy button")
	}
}

func TestURLFieldCopyFeedback(t *testing.T) {
	const value = "Primary https://example.test/place"
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	m.urlFieldCopyStatusID = 1

	updated, cmd := m.Update(urlFieldCopiedMsg{id: 1, value: value})
	next := updated.(Model)
	lines, _ := next.urlDetailLines(value, 100, 0)
	if cmd == nil || !strings.Contains(strings.Join(lines, "\n"), " Copied") {
		t.Fatal("successful URL-field copy did not update the activated Copy button")
	}

	updated, _ = next.Update(urlFieldCopyStatusExpiredMsg{id: 1})
	next = updated.(Model)
	lines, _ = next.urlDetailLines(value, 100, 0)
	if strings.Contains(strings.Join(lines, "\n"), " Copied") {
		t.Fatal("URL-field Copied label remained visible after expiry")
	}

	next.urlFieldCopyStatusID++
	updated, cmd = next.Update(urlFieldCopiedMsg{
		id: next.urlFieldCopyStatusID, value: value, err: errors.New("clipboard unavailable"),
	})
	next = updated.(Model)
	lines, _ = next.urlDetailLines(value, 100, 0)
	if cmd != nil || !strings.Contains(strings.Join(lines, "\n"), " Copy Failed") {
		t.Fatal("URL-field copy failure did not update the activated Copy button")
	}
}

func TestRecurringDeleteUsesScopeThenConfirmation(t *testing.T) {
	m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
	state := &deleteConfirmState{kind: "event", recurring: true, stage: "scope", scope: string(calendar.DeleteRecurringOccurrence)}
	state.form = m.buildDeleteConfirmForm(state).WithKeyMap(deleteConfirmFormKeyMap(state))
	m.deleteConfirm = state
	_ = state.form.Init()

	if got := state.form.GetFocusedField().GetKey(); got != "scope" {
		t.Fatalf("first delete field = %q, want scope", got)
	}

	var model tea.Model = &m
	model = updateModelAndRunHuhNavigation(model, tea.KeyMsg{Type: tea.KeyEnter})
	m = *modelValue(t, model)
	state = m.deleteConfirm
	if state.stage != "confirm" {
		t.Fatalf("delete stage = %q, want confirm", state.stage)
	}
	if got := state.form.GetFocusedField().GetKey(); got != "confirm" {
		t.Fatalf("second delete field = %q, want confirm", got)
	}
}

func TestDeleteConfirmationShowsOnlySelectedActionAsFocused(t *testing.T) {
	styles := Styles{
		Title:           lipgloss.NewStyle(),
		SecondaryButton: lipgloss.NewStyle().Padding(0, 1),
		FocusedButton:   lipgloss.NewStyle().Padding(0, 2),
		DangerButton:    lipgloss.NewStyle().Padding(0, 3),
		FocusedDanger:   lipgloss.NewStyle().Padding(0, 4),
	}
	for _, test := range []struct {
		name    string
		confirm bool
		want    string
	}{
		{"No", false, styles.FocusedButton.Render("No") + "  " + styles.SecondaryButton.Render("Yes")},
		{"Yes", true, styles.SecondaryButton.Render("No") + "  " + styles.FocusedDanger.Render("Yes")},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, _ := deleteWorkflowView(&deleteConfirmState{kind: "event", confirm: test.confirm}, styles)
			buttons := strings.Split(got, "\n")[3]
			if buttons != test.want {
				t.Fatalf("buttons = %q, want %q", buttons, test.want)
			}
		})
	}
}

func TestEventRSVPUsesCalendarOwnerInsteadOfCombiningAttendees(t *testing.T) {
	ev := calendar.Event{
		UserRSVP: "no",
		Attendees: []calendar.Attendee{
			{Email: "user@example.test", Status: "no"},
			{Email: "other@example.test", Status: "yes"},
		},
	}

	if got := eventRSVPValue(ev); got != "no" {
		t.Fatalf("event RSVP = %q, want no", got)
	}
	if !eventRSVPIsNo(ev) {
		t.Fatal("event should be recognized as declined")
	}
}

func TestPreserveAttendeeRSVPKeepsExistingResponse(t *testing.T) {
	attendees := []calendar.Attendee{
		{Name: "Guest", Email: "guest@example.test"},
		{Name: "New", Email: "new@example.test"},
	}
	existing := []calendar.Attendee{
		{Name: "Guest", Email: "guest@example.test", Status: "yes", RSVP: true},
	}

	preserveAttendeeRSVP(attendees, existing)

	if attendees[0].Status != "yes" || !attendees[0].RSVP {
		t.Fatalf("expected existing attendee RSVP to be preserved, got %+v", attendees[0])
	}
	if attendees[1].Status != "" || attendees[1].RSVP {
		t.Fatalf("expected new attendee RSVP to remain unset, got %+v", attendees[1])
	}
}

func TestCalendarKeyRoundTripsAbsoluteSourcePath(t *testing.T) {
	key := calendarKey("/home/user/.calendars/personal", "personal")
	parts := splitCalendarKey(key)

	if parts.source != "/home/user/.calendars/personal" {
		t.Fatalf("source = %q", parts.source)
	}
	if parts.name != "personal" {
		t.Fatalf("name = %q", parts.name)
	}
}

func TestEventFormKeepsAbsolutePathCalendarKey(t *testing.T) {
	source := "/home/user/.calendars/personal"
	cal := calendar.Calendar{Source: source, Name: "personal"}
	ev := calendar.Event{
		UID:      "event",
		Summary:  "Event",
		Source:   source,
		Calendar: "personal",
		Start:    time.Date(2026, time.July, 7, 12, 0, 0, 0, time.Local),
		End:      time.Date(2026, time.July, 7, 13, 0, 0, 0, time.Local),
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{ev}}, nil)

	form := m.newEventFormState("edit", ev.UID, ev)
	parts := splitCalendarKey(form.calendarKey)

	if parts.source != source {
		t.Fatalf("source = %q", parts.source)
	}
	if parts.name != "personal" {
		t.Fatalf("name = %q", parts.name)
	}
}

func TestWeekViewportScrollsDown(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.height = 30
	initial := m.weekViewportStart
	initialSelected := m.selected
	model := tea.Model(m)
	for i := 0; i < 80; i++ {
		model, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	}

	updated := model.(Model)
	if !updated.selected.After(initialSelected) {
		t.Fatalf("expected selected day to move, initial=%v updated=%v", initialSelected, updated.selected)
	}
	if !updated.weekViewportStart.After(initial) {
		t.Fatalf("expected viewport start to move down, initial=%v updated=%v", initial, updated.weekViewportStart)
	}
}

func TestWeekViewportScrollsUp(t *testing.T) {
	now := time.Now()
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.height = 30
	m.selected = now.AddDate(0, 0, 140)
	m.weekViewportStart = now.AddDate(0, 0, 84)

	model := tea.Model(m)
	for i := 0; i < 20; i++ {
		model, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	}

	updated := model.(Model)
	if !updated.weekViewportStart.Before(m.weekViewportStart) {
		t.Fatalf("expected viewport start to move up, initial=%v updated=%v", m.weekViewportStart, updated.weekViewportStart)
	}
}

func TestAgendaCursorMovesBackwardPastWindowStart(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.selected = start
	m.agendaStart = start
	m.eventCursor = 0
	m.eventListOffset = 0

	m.moveEventCursor(-1)

	if !m.agendaStart.Equal(start.AddDate(0, 0, -1)) {
		t.Fatalf("expected agenda start to move back one day, got %v", m.agendaStart)
	}
	if !m.selected.Equal(start.AddDate(0, 0, -1)) {
		t.Fatalf("expected selected day to move back one day, got %v", m.selected)
	}
	if m.eventCursor != 0 {
		t.Fatalf("expected cursor to land on prepended first item, got %d", m.eventCursor)
	}
}

func TestAgendaCursorPageBackExtendsWindow(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.width = 120
	m.height = 40
	m.selected = start
	m.agendaStart = start
	m.eventCursor = 0
	m.eventListOffset = 0
	step := m.eventPageStep()

	m.moveEventCursor(-step)

	want := start.AddDate(0, 0, -step)
	if !m.agendaStart.Equal(want) {
		t.Fatalf("expected agenda start to move back %d days, got %v", step, m.agendaStart)
	}
	if !m.selected.Equal(want) {
		t.Fatalf("expected selected day to move back %d days, got %v", step, m.selected)
	}
	if m.eventCursor != 0 {
		t.Fatalf("expected cursor to land on prepended first page item, got %d", m.eventCursor)
	}
}

func TestMoveEventCursorResetsDetailScroll(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	events := []calendar.Event{
		{UID: "one", Summary: "One", Start: start.Add(9 * time.Hour), End: start.Add(10 * time.Hour)},
		{UID: "two", Summary: "Two", Start: start.Add(11 * time.Hour), End: start.Add(12 * time.Hour)},
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Events: events}, nil)
	m.selected = start
	m.agendaStart = start
	m.eventCursor = 0
	m.detailScroll = 4

	m.moveEventCursor(1)

	if m.detailScroll != 0 {
		t.Fatalf("expected detail scroll reset after changing event, got %d", m.detailScroll)
	}
}

func TestNewEventDefaultsToSelectedAgendaItemTime(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	events := []calendar.Event{
		{UID: "one", Summary: "One", Source: "src", Calendar: "cal", Start: start.Add(11 * time.Hour), End: start.Add(12 * time.Hour)},
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: events}, nil)
	m.selected = start
	m.agendaStart = start
	m.eventCursor = 0

	m.openEventFormNew()

	if m.eventForm.fromDate != "2026-07-03" || m.eventForm.fromTime != "11:00" {
		t.Fatalf("unexpected event start default: %s %s", m.eventForm.fromDate, m.eventForm.fromTime)
	}
	if m.eventForm.toDate != "2026-07-03" || m.eventForm.toTime != "12:00" {
		t.Fatalf("unexpected event end default: %s %s", m.eventForm.toDate, m.eventForm.toTime)
	}
}

func TestNewTaskDueDefaultsToSelectedTaskTime(t *testing.T) {
	due := time.Date(2026, time.July, 3, 11, 30, 0, 0, time.Local)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todo := calendar.Todo{UID: "selected", Source: cal.Source, Calendar: cal.Name, Due: &due}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: []calendar.Todo{todo}}, nil)

	m.openTodoFormNew()

	if m.todoForm.dueDate != "2026-07-03" || m.todoForm.dueTime != "11:30" {
		t.Fatalf("new task due = %s %s, want selected task time", m.todoForm.dueDate, m.todoForm.dueTime)
	}
	if m.todoForm.startDate != "" || m.todoForm.startTime != "" {
		t.Fatalf("new task start = %s %s, want unset", m.todoForm.startDate, m.todoForm.startTime)
	}
}

func TestAgendaShowsDeclinedEventsOnlyInShowAllMode(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	declined := calendar.Event{
		UID:      "declined",
		Summary:  "Declined",
		Source:   "src",
		Calendar: "cal",
		Start:    start.Add(11 * time.Hour),
		End:      start.Add(12 * time.Hour),
		Attendees: []calendar.Attendee{
			{Email: "user@example.test", Status: "no"},
		},
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{declined}}, nil)
	m.selected = start
	m.agendaStart = start

	for _, item := range m.agendaItems() {
		if item.Event != nil && item.Event.UID == "declined" {
			t.Fatal("declined event should be hidden by default")
		}
	}

	m.showAllMode = true
	found := false
	for _, item := range m.agendaItems() {
		if item.Event != nil && item.Event.UID == "declined" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("declined event should be visible in show-all mode")
	}
}

func TestAgendaModeDoesNotShowTasks(t *testing.T) {
	start := dayStart(time.Date(2026, time.July, 3, 10, 0, 0, 0, time.Local))
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todos := []calendar.Todo{
		{UID: "task", Summary: "Task", Source: "src", Calendar: "cal", Start: &start, Priority: 1},
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: todos}, nil)
	m.selected = start
	m.agendaStart = start

	for _, item := range m.agendaItems() {
		if item.Todo != nil {
			t.Fatalf("agenda mode should not show task %q", item.Todo.UID)
		}
	}

	m.showAllMode = true
	for _, item := range m.agendaItems() {
		if item.Todo != nil {
			t.Fatalf("agenda show-all should not show task %q", item.Todo.UID)
		}
	}
}

func TestTaskModeShowsPastDuePendingTasksAndClampsNavigation(t *testing.T) {
	now := dayStart(time.Now())
	past := now.AddDate(0, 0, -14)
	pastStart := now.AddDate(0, 0, 1)
	future := now.AddDate(0, 0, 2)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todos := []calendar.Todo{
		{UID: "future", Summary: "Future", Source: "src", Calendar: "cal", Start: &future, Priority: 5},
		{UID: "past", Summary: "Past due", Source: "src", Calendar: "cal", Start: &pastStart, Due: &past, Priority: 1},
	}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: todos}, nil)

	items := m.agendaItems()
	if len(items) != 2 {
		t.Fatalf("expected both pending tasks in task mode, got %d", len(items))
	}
	if items[0].Todo == nil || items[0].Todo.UID != "past" {
		t.Fatalf("expected past due task first, got %#v", items[0].Todo)
	}
	if !items[0].Day.Equal(dayStart(past)) {
		t.Fatalf("expected past due task to be anchored on due date %v, got %v", dayStart(past), items[0].Day)
	}
	if m.eventCursor != 0 {
		t.Fatalf("expected task cursor at top, got %d", m.eventCursor)
	}

	m.moveEventCursor(-1)
	if m.eventCursor != 0 {
		t.Fatalf("expected task cursor to clamp at top, got %d", m.eventCursor)
	}

	m.moveEventCursor(20)
	if m.eventCursor != len(items)-1 {
		t.Fatalf("expected task cursor to clamp at bottom, got %d", m.eventCursor)
	}
}

func TestAgendaDateNavigationClampsAndResetsList(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.selected = time.Date(2024, time.February, 29, 0, 0, 0, 0, time.Local)
	m.agendaStart = m.selected
	m.eventCursor = 7
	m.eventListOffset = 4

	for _, step := range []struct {
		key  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'{'}}, "2023-02-28"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'}'}}, "2024-02-28"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}, "2024-01-28"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}, "2024-02-28"},
		{tea.KeyMsg{Type: tea.KeyCtrlJ}, "2024-03-06"},
		{tea.KeyMsg{Type: tea.KeyCtrlK}, "2024-02-28"},
	} {
		updated, _ := m.Update(step.key)
		m = updated.(Model)
		if got := m.selected.Format("2006-01-02"); got != step.want {
			t.Fatalf("%s date = %s, want %s", step.key.String(), got, step.want)
		}
		if m.eventCursor != 0 || m.eventListOffset != 0 {
			t.Fatalf("%s list position = %d/%d, want 0/0", step.key.String(), m.eventCursor, m.eventListOffset)
		}
	}
}

func TestTaskDateNavigationPreservesListPosition(t *testing.T) {
	first := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.Local)
	second := first.AddDate(0, 0, 1)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{
		Calendars: []calendar.Calendar{cal},
		Todos: []calendar.Todo{
			{UID: "one", Summary: "One", Source: cal.Source, Calendar: cal.Name, Due: &first},
			{UID: "two", Summary: "Two", Source: cal.Source, Calendar: cal.Name, Due: &second},
		},
	}, nil)
	m.selected = time.Date(2025, time.January, 31, 0, 0, 0, 0, time.Local)
	m.agendaStart = m.selected
	m.eventCursor = 1

	for _, step := range []struct {
		key  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRight}, "2025-02-01"},
		{tea.KeyMsg{Type: tea.KeyRight}, "2025-02-02"},
		{tea.KeyMsg{Type: tea.KeyCtrlJ}, "2025-02-09"},
		{tea.KeyMsg{Type: tea.KeyCtrlK}, "2025-02-02"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}, "2025-03-02"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}, "2025-02-02"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'}'}}, "2026-02-02"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'{'}}, "2025-02-02"},
	} {
		updated, _ := m.Update(step.key)
		m = updated.(Model)
		if got := m.selected.Format("2006-01-02"); got != step.want {
			t.Fatalf("%s date = %s, want %s", step.key.String(), got, step.want)
		}
		if m.eventCursor != 1 {
			t.Fatalf("%s task cursor = %d, want 1", step.key.String(), m.eventCursor)
		}
	}
}

func TestTaskModeShowAllControlsCompletedTasks(t *testing.T) {
	now := dayStart(time.Now())
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todos := []calendar.Todo{
		{UID: "pending", Summary: "Pending", Source: "src", Calendar: "cal", Start: &now, Status: "NEEDS-ACTION"},
		{UID: "done", Summary: "Done", Source: "src", Calendar: "cal", Start: &now, Status: "COMPLETED"},
	}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: todos}, nil)

	if got := len(m.agendaItems()); got != 1 {
		t.Fatalf("expected only pending tasks by default, got %d", got)
	}
	m.showAllMode = true
	if got := len(m.agendaItems()); got != 2 {
		t.Fatalf("expected completed tasks in task show-all mode, got %d", got)
	}
}

func TestQAndEscQuitFromEveryWorkspacePane(t *testing.T) {
	for _, pane := range []struct {
		name  string
		value workspacePane
	}{
		{"Calendar", paneCalendar},
		{"Agenda", paneAgenda},
		{"Details", paneDetails},
		{"Calendars", paneCalendars},
	} {
		for _, key := range []struct {
			name string
			msg  tea.KeyMsg
		}{
			{"q", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}},
			{"esc", tea.KeyMsg{Type: tea.KeyEsc}},
		} {
			t.Run(pane.name+"/"+key.name, func(t *testing.T) {
				m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
				m.focusedPane = pane.value
				updated, cmd := m.Update(key.msg)
				if cmd == nil {
					t.Fatal("workspace quit key returned no command")
				}
				if _, ok := cmd().(tea.QuitMsg); !ok {
					t.Fatal("workspace quit key did not quit")
				}
				if next := updated.(Model); next.focusedPane != pane.value ||
					!strings.Contains(next.shortcutsLegend(), "[esc/q] Exit") ||
					!strings.Contains(strings.Join(next.helpLines(), "\n"), "esc, q, ctrl+c  Exit") {
					t.Fatal("workspace quit key changed pane focus or left stale help text")
				}
			})
		}
	}
}

func TestHelpQAndEscCloseWithoutQuitting(t *testing.T) {
	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune{'q'}},
		{Type: tea.KeyEsc},
	} {
		m := NewModel(&config.Config{}, calendar.Dataset{}, nil)
		m.showHelpOverlay = true
		updated, cmd := m.Update(key)
		if cmd != nil || updated.(Model).showHelpOverlay {
			t.Fatalf("%s should close help without quitting", key.String())
		}
	}
}
func TestEnterFocusesSelectedEventDetails(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	event := calendar.Event{UID: "event", Summary: "Event", Source: "src", Calendar: "cal", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{event}}, nil)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(Model)
	if next.focusedPane != paneDetails || next.eventForm != nil {
		t.Fatal("enter should focus event details without opening the editor")
	}
}

func TestEnterFocusesSelectedTaskDetails(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todo := calendar.Todo{UID: "task", Summary: "Task", Source: "src", Calendar: "cal", Due: &now}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: []calendar.Todo{todo}}, nil)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(Model)
	if next.focusedPane != paneDetails || next.todoForm != nil {
		t.Fatal("enter should focus task details without opening the editor")
	}
}

func TestCalendarsShortcutHReturnsToDetails(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)

	opened, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	closed, cmd := opened.(Model).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if cmd != nil {
		t.Fatal("h in Calendars should not quit")
	}
	if closed.(Model).focusedPane != paneDetails {
		t.Fatal("h should return focus to Details")
	}
}

func TestLegendRendersBelowMainView(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.width = 120
	m.height = 30
	view := m.View()
	legendAt := strings.Index(view, "[esc/q] Exit")
	agendaAt := strings.Index(view, "Agenda from")
	if legendAt < 0 || agendaAt < 0 || legendAt < agendaAt {
		t.Fatalf("legend should render below main view: agenda=%d legend=%d", agendaAt, legendAt)
	}
}

func TestAttendeeDialogShowsStateIconsAndFooterKeybindings(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.width = 140
	m.height = 40
	m.openEventFormNew()
	m.eventForm.attendees = attendeesInput([]calendar.Attendee{
		{Name: "Ada Lovelace", Email: "ada@example.test"},
		{Name: "Grace Hopper", Email: "grace@example.test", Role: "optional"},
	})
	setEventEditorCursor(t, &m, "attendees")
	m.openEventEditorForm()

	view := m.View()
	for _, label := range []string{"", "Required", "", "Optional", "", "Removed"} {
		if !strings.Contains(view, label) {
			t.Fatalf("attendee dialog is missing %q:\n%s", label, view)
		}
	}
	want := "[j/k] Move  [spc] State  [o] Optional  [x] Remove  [tab] Actions  [enter] Apply  [esc/q] Cancel"
	if got := m.shortcutsLegend(); got != want {
		t.Fatalf("attendee footer = %q, want %q", got, want)
	}
	if strings.Index(view, want) < strings.Index(view, "Ada Lovelace") {
		t.Fatal("attendee keybindings should render below the dialog")
	}
}
func TestNotificationDialogExplainsStateIcons(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.width = 120
	m.height = 40
	m.openEventFormNew()
	m.eventForm.alarms = "10m before; 1h before"
	setEventEditorCursor(t, &m, "alarms")
	m.openEventEditorForm()
	m.eventForm.notificationManager.cycle(1)

	view := m.View()
	for _, label := range []string{"", "Focused", "󰀠", "Active", "", "Removed"} {
		if !strings.Contains(view, label) {
			t.Fatalf("notification dialog is missing %q:\n%s", label, view)
		}
	}
	want := "[j/k] Move  [spc] Remove  [tab] Actions  [enter] Apply  [esc/q] Cancel"
	if got := m.shortcutsLegend(); got != want {
		t.Fatalf("notification footer = %q, want %q", got, want)
	}
}
func TestChoiceAndSearchDialogsExplainListMarkers(t *testing.T) {
	t.Run("choice", func(t *testing.T) {
		calendars := []calendar.Calendar{{Source: "src", Name: "one"}, {Source: "src", Name: "two"}}
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: calendars}, nil)
		m.width = 120
		m.height = 40
		m.openEventFormNew()
		setEventEditorCursor(t, &m, "calendar")
		m.openEventEditorForm()

		view := m.View()
		for _, label := range []string{" Focused", "(•) Selected", "( ) Not selected"} {
			if !strings.Contains(view, label) {
				t.Fatalf("choice dialog is missing %q:\n%s", label, view)
			}
		}
		want := "[j/k] Move  [spc] Select  [tab] Actions  [enter] Apply  [esc/q] Cancel"
		if got := m.shortcutsLegend(); got != want {
			t.Fatalf("choice footer = %q, want %q", got, want)
		}
	})

	t.Run("multi-choice", func(t *testing.T) {
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.width = 120
		m.height = 40
		m.openEventFormNew()
		m.eventForm.recur = true
		m.eventForm.recurFreq = "WEEKLY"
		m.eventForm.recurWeekdays = []string{"Mo"}
		setEventEditorCursor(t, &m, "recur-weekdays")
		m.openEventEditorForm()

		view := m.View()
		for _, label := range []string{" Focused", "[x] Selected", "[ ] Not selected"} {
			if !strings.Contains(view, label) {
				t.Fatalf("multi-choice dialog is missing %q:\n%s", label, view)
			}
		}
	})

	t.Run("search", func(t *testing.T) {
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.width = 120
		m.height = 40
		m.openEventFormNew()
		m.eventForm.activeKey = "attendees-add"
		m.eventForm.searchPicker = newSearchPicker("Contacts", []searchOption{{label: "Ada", value: "ada"}}, "")

		if view := m.View(); !strings.Contains(view, " Focused") {
			t.Fatalf("search dialog is missing its focus icon legend:\n%s", view)
		}
		want := "[type] Search  [↑/↓ ctrl-j/ctrl-k] Move  [tab] Actions  [enter] Apply  [esc] Cancel"
		if got := m.shortcutsLegend(); got != want {
			t.Fatalf("search footer = %q, want %q", got, want)
		}
	})
}
func TestTimeDialogKeybindingsRenderOnlyInFooter(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.width = 120
	m.height = 40
	m.openEventFormNew()
	setEventEditorCursor(t, &m, "time")
	m.openEventEditorForm()

	want := "[←/→] Digit  [↑/↓] Adjust  [tab] Actions  [enter] Apply  [esc/q] Cancel"
	if got := m.shortcutsLegend(); got != want {
		t.Fatalf("time footer = %q, want %q", got, want)
	}
	view := m.View()
	if count := strings.Count(view, "[←/→] Digit"); count != 1 {
		t.Fatalf("time keybindings rendered %d times, want footer only:\n%s", count, view)
	}
}

func TestEditDialogUsesFooterWithoutOpeningApplicationHelp(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.openEventFormNew()
	m.eventForm.cursor = nearestSelectableEditorCursor(m.eventEditorRows(), 0)
	m.openEventEditorForm()
	if m.eventForm.activeForm == nil {
		t.Fatal("expected active edit dialog")
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	updatedModel, ok := updated.(*Model)
	if !ok {
		t.Fatalf("updated model type = %T", updated)
	}
	if updatedModel.showHelpOverlay {
		t.Fatal("? should not open application help from edit dialog")
	}
	want := "[tab] Actions  [enter] Apply  [esc] Cancel"
	if got := updatedModel.shortcutsLegend(); got != want {
		t.Fatalf("edit dialog footer = %q, want %q", got, want)
	}
	view := updatedModel.View()
	if strings.Contains(strings.ToLower(view), "enter apply") {
		t.Fatalf("edit dialog still renders inline keybindings:\n%s", view)
	}
}
func TestSpecialFieldFormsUseContextualFooters(t *testing.T) {
	t.Run("event description", func(t *testing.T) {
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.openEventFormNew()
		setEventEditorCursor(t, &m, "description")
		m.openEventEditorForm()

		want := "[ctrl+enter] New line  [tab] Actions  [enter] Apply  [esc] Cancel"
		if got := m.shortcutsLegend(); got != want {
			t.Fatalf("event description footer = %q, want %q", got, want)
		}
	})

	t.Run("task description", func(t *testing.T) {
		m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.openTodoFormNew()
		setTodoEditorCursor(t, &m, "description")
		m.openTodoEditorForm()

		want := "[ctrl+enter] New line  [tab] Actions  [enter] Apply  [esc] Cancel"
		if got := m.shortcutsLegend(); got != want {
			t.Fatalf("task description footer = %q, want %q", got, want)
		}
	})

	t.Run("recurring edit scope", func(t *testing.T) {
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.openEventFormNew()
		m.eventForm.activeKey = "edit-scope"
		m.eventForm.activeForm = m.buildEventEditorForm("edit-scope")

		want := "[j/k] Move  [enter] Apply  [esc/q] Cancel"
		if got := m.shortcutsLegend(); got != want {
			t.Fatalf("edit scope footer = %q, want %q", got, want)
		}
	})
}

func TestDeleteDialogKeybindingsRenderInFooter(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.deleteConfirm = &deleteConfirmState{kind: "event", stage: "scope", scope: string(calendar.DeleteRecurringOccurrence)}

	scopeWant := "[j/k] Move  [enter] Continue  [esc/q] Cancel"
	if got := m.shortcutsLegend(); got != scopeWant {
		t.Fatalf("delete scope footer = %q, want %q", got, scopeWant)
	}

	m.deleteConfirm.stage = "confirm"
	confirmWant := "[h/l] Choose  [enter] Delete  [esc/q] Cancel"
	if got := m.shortcutsLegend(); got != confirmWant {
		t.Fatalf("delete confirmation footer = %q, want %q", got, confirmWant)
	}
}

func TestEmptyNotificationsOpenManager(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.openEventFormNew()
	rows := m.eventEditorRows()
	for i, row := range rows {
		if row.key == "alarms" {
			m.eventForm.cursor = i
			break
		}
	}

	m.openEventEditorForm()
	if m.eventForm.notificationManager == nil || m.eventForm.activeForm != nil {
		t.Fatal("empty notifications should open the notification manager")
	}
	view := m.renderEventFormMainPanel(100, 34)
	if !strings.Contains(view, "No notifications") || !strings.Contains(view, "Apply") {
		t.Fatalf("unexpected empty notification manager: %q", view)
	}
}

func TestPreferredFormKeyMapUsesJKAndCtrlEnter(t *testing.T) {
	keymap := NewPreferredFormKeyMap()
	if got := keymap.Select.Up.Help().Key; got != "k" {
		t.Fatalf("select up help key = %q", got)
	}
	if got := keymap.Select.Down.Help().Key; got != "j" {
		t.Fatalf("select down help key = %q", got)
	}
	if got := keymap.Text.NewLine.Help().Key; got != "ctrl+enter / ctrl+j" {
		t.Fatalf("text newline help key = %q", got)
	}
	for _, key := range keymap.Text.NewLine.Keys() {
		if key == "alt+enter" {
			t.Fatal("alt+enter should not be bound to text newline")
		}
	}
}

func TestMultiFieldFormKeyMapPrefersCtrlJK(t *testing.T) {
	keymap := NewPreferredMultiFieldFormKeyMap()
	if got := keymap.Input.Next.Help().Key; got != "ctrl+j" {
		t.Fatalf("input next help key = %q", got)
	}
	if got := keymap.Input.Prev.Help().Key; got != "ctrl+k" {
		t.Fatalf("input previous help key = %q", got)
	}
	if got := keymap.Text.NewLine.Help().Key; got != "ctrl+enter" {
		t.Fatalf("multi-field text newline help key = %q", got)
	}
	if containsString(keymap.Select.Down.Keys(), "ctrl+j") || containsString(keymap.Select.Up.Keys(), "ctrl+k") {
		t.Fatal("ctrl+j/ctrl+k should navigate fields instead of select options")
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func setTodoEditorCursor(t *testing.T, m *Model, key string) {
	t.Helper()
	for i, row := range m.todoEditorRows() {
		if row.key == key {
			m.todoForm.cursor = i
			return
		}
	}
	t.Fatalf("todo editor row %q not found", key)
}

func updateModelAndRunHuhNavigation(model tea.Model, msg tea.Msg) tea.Model {
	updated, cmd := model.Update(msg)
	return runHuhNavigationCommands(updated, cmd)
}

func runHuhNavigationCommands(model tea.Model, cmd tea.Cmd) tea.Model {
	if cmd == nil {
		return model
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, child := range batch {
			model = runHuhNavigationCommands(model, child)
		}
		return model
	}
	typeOf := reflect.TypeOf(msg)
	if typeOf == nil || typeOf.PkgPath() != "github.com/charmbracelet/huh" {
		return model
	}
	switch typeOf.Name() {
	case "nextFieldMsg", "prevFieldMsg", "nextGroupMsg", "prevGroupMsg":
		updated, next := model.Update(msg)
		return runHuhNavigationCommands(updated, next)
	default:
		return model
	}
}

func modelValue(t *testing.T, model tea.Model) *Model {
	t.Helper()
	switch value := model.(type) {
	case Model:
		return &value
	case *Model:
		return value
	default:
		t.Fatalf("model type = %T", model)
		return nil
	}
}

func TestTaskShortcutsToggleDoneAndCyclePriority(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	todo := calendar.Todo{UID: "task", Summary: "Task", Source: "src", Calendar: "cal", Due: &now, Status: "NEEDS-ACTION", Priority: 5}
	for _, key := range []rune{' ', 'x', 'd'} {
		m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: []calendar.Todo{todo}}, nil)
		doneModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
		done := doneModel.(Model)
		if !isTodoDone(done.data.Todos[0]) {
			t.Fatalf("%q should mark selected task done", key)
		}
	}

	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}, Todos: []calendar.Todo{todo}}, nil)
	priorityModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	if got := priorityModel.(Model).data.Todos[0].Priority; got != 9 {
		t.Fatalf("p should cycle mid priority to low, got %d", got)
	}
}

func TestWorkspacePaneNavigation(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	if m.focusedPane != paneAgenda {
		t.Fatalf("initial focus = %v, want Agenda", m.focusedPane)
	}

	for _, want := range []workspacePane{paneDetails, paneCalendars, paneCalendar, paneAgenda} {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m = updated.(Model)
		if m.focusedPane != want {
			t.Fatalf("tab focus = %v, want %v", m.focusedPane, want)
		}
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if got := updated.(Model).focusedPane; got != paneCalendar {
		t.Fatalf("shift-tab focus = %v, want Calendar", got)
	}
}

func TestWorkspaceHLCyclesAllPanes(t *testing.T) {
	m := NewModel(config.Default(), calendar.Dataset{}, nil)
	for _, want := range []workspacePane{paneDetails, paneCalendars, paneCalendar, paneAgenda} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		m = next.(Model)
		if m.focusedPane != want {
			t.Fatalf("l focus = %v, want %v", m.focusedPane, want)
		}
	}
	for _, want := range []workspacePane{paneCalendar, paneCalendars, paneDetails, paneAgenda} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		m = next.(Model)
		if m.focusedPane != want {
			t.Fatalf("h focus = %v, want %v", m.focusedPane, want)
		}
	}
	for _, want := range []workspacePane{paneCalendar, paneCalendars, paneDetails, paneAgenda} {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
		m = next.(Model)
		if m.focusedPane != want {
			t.Fatalf("shift-tab focus = %v, want %v", m.focusedPane, want)
		}
	}
}

func TestConfiguredWorkspaceKeysAndPaneHelp(t *testing.T) {
	root := t.TempDir()
	appPath := filepath.Join(root, "config.toml")
	if err := os.WriteFile(appPath, []byte("[keys]\nnext_pane = [\"z\"]\n[keys.calendar]\nnext_day = [\"u\"]\ntoday = [\"v\"]\nnew = []\n[keys.agenda]\nnext_item = [\"i\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(appPath, filepath.Join(root, "calendars.toml"))
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(cfg, calendar.Dataset{}, nil)
	m.focusedPane = paneCalendar
	m.selected = time.Date(2024, time.February, 29, 0, 0, 0, 0, time.Local)
	m.agendaStart = m.selected

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(Model)
	if m.focusedPane != paneCalendar {
		t.Fatal("replaced tab binding still changes focus")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.selected.Day() != 29 {
		t.Fatal("replaced calendar day binding still changes date")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	if got := m.selected.Format("2006-01-02"); got != "2024-03-01" {
		t.Fatalf("custom calendar day key selected %s", got)
	}
	if help := strings.Join(m.helpLines(), "\n"); !strings.Contains(help, "u           Next day") ||
		!strings.Contains(help, "z           Next pane") || strings.Contains(help, "i           Next event") ||
		strings.Contains(help, "New event/task") {
		t.Fatalf("calendar help not pane-aware: %s", help)
	}
	if !strings.Contains(m.shortcutsLegend(), "[u/k] Day") {
		t.Fatalf("calendar footer lacks custom day key: %s", m.shortcutsLegend())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = next.(Model)
	if got := m.selected.Format("2006-01-02"); got != "2024-03-01" {
		t.Fatalf("replaced today key changed date to %s", got)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	m = next.(Model)
	if got := dayStart(m.selected); !got.Equal(dayStart(time.Now())) ||
		!strings.Contains(strings.Join(m.helpLines(), "\n"), "v           Jump to today") {
		t.Fatalf("custom today key selected %v or missing from help: %v", got, m.helpLines())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = next.(Model)
	if m.focusedPane != paneAgenda || !strings.Contains(strings.Join(m.helpLines(), "\n"), "i           Next event") {
		t.Fatalf("custom pane focus or agenda help incorrect: pane=%v help=%v", m.focusedPane, m.helpLines())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = next.(Model)
	if !m.showHelpOverlay {
		t.Fatal("workspace help binding did not open help")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = next.(Model)
	if m.showHelpOverlay {
		t.Fatal("workspace help binding did not close help")
	}
}

func TestCalendarKeepsEmptyDatesAndDoesNotEdit(t *testing.T) {
	day := time.Date(2024, time.January, 30, 0, 0, 0, 0, time.Local)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	event := calendar.Event{UID: "future", Source: "src", Calendar: "cal", Start: day.AddDate(0, 0, 3), End: day.AddDate(0, 0, 3).Add(time.Hour)}
	m := NewModel(config.Default(), calendar.Dataset{Calendars: []calendar.Calendar{cal}, Events: []calendar.Event{event}}, nil)
	m.selected, m.agendaStart, m.focusedPane = day, day, paneCalendar
	for _, step := range []struct {
		key  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}, "2024-01-31"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}, "2024-02-29"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'}'}}, "2025-02-28"},
		{tea.KeyMsg{Type: tea.KeyCtrlJ}, "2025-03-07"},
		{tea.KeyMsg{Type: tea.KeyCtrlK}, "2025-02-28"},
	} {
		next, _ := m.Update(step.key)
		m = next.(Model)
		if got := m.selected.Format("2006-01-02"); got != step.want {
			t.Fatalf("%s selected %s, want %s", step.key.String(), got, step.want)
		}
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = next.(Model)
	if m.eventForm != nil || m.focusedPane != paneCalendar {
		t.Fatal("e in calendar pane must not edit the agenda event")
	}
}

func TestCalendarTodayMatchesAgendaAndTasks(t *testing.T) {
	today := dayStart(time.Now())
	yesterday := today.AddDate(0, 0, -1)
	tomorrow := today.AddDate(0, 0, 1)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	data := calendar.Dataset{
		Calendars: []calendar.Calendar{cal},
		Todos: []calendar.Todo{
			{UID: "yesterday", Source: cal.Source, Calendar: cal.Name, Due: &yesterday},
			{UID: "today", Source: cal.Source, Calendar: cal.Name, Due: &today},
			{UID: "tomorrow", Source: cal.Source, Calendar: cal.Name, Due: &tomorrow},
		},
	}
	for _, taskMode := range []bool{false, true} {
		for _, focus := range []workspacePane{paneCalendar, paneAgenda} {
			m := NewModel(config.Default(), data, nil)
			if taskMode {
				m.enterTaskMode()
			}
			past := today.AddDate(0, 0, -30)
			m.selected, m.agendaStart = past, past
			m.weekViewportStart = calendar.StartOfWeek(past, m.weekStart())
			m.focusedPane = focus
			m.temporaryFreeStart = past

			updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
			got := updated.(Model)
			if got.focusedPane != focus || !dayStart(got.selected).Equal(today) ||
				!got.agendaStart.Equal(today) ||
				!got.weekViewportStart.Equal(calendar.StartOfWeek(today, got.weekStart())) ||
				!got.temporaryFreeStart.IsZero() {
				t.Fatalf("taskMode=%v focus=%v: today navigation selected=%v agenda=%v viewport=%v focus=%v",
					taskMode, focus, got.selected, got.agendaStart, got.weekViewportStart, got.focusedPane)
			}
			if taskMode {
				item := got.agendaItems()[got.eventCursor]
				if item.Todo == nil || item.Todo.UID != "today" {
					t.Fatalf("taskMode=%v focus=%v: selected task = %#v, want today", taskMode, focus, item.Todo)
				}
			} else if got.eventCursor != 0 || got.eventListOffset != 0 {
				t.Fatalf("focus=%v: event cursor/offset = %d/%d, want 0/0", focus, got.eventCursor, got.eventListOffset)
			}
		}
	}
}

func TestCalendarsSpaceAndDetailsScrollStayPaneLocal(t *testing.T) {
	calendars := []calendar.Calendar{{Source: "src", Name: "one"}, {Source: "src", Name: "two"}}
	m := NewModel(config.Default(), calendar.Dataset{Calendars: calendars}, nil)
	m.focusedPane = paneCalendars
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.calendarCursor != 1 {
		t.Fatalf("j chose calendar %d", m.calendarCursor)
	}
	key := m.calendarOrder[m.calendarCursor]
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = next.(Model)
	if m.calendarVisibility[key] || m.focusedPane != paneCalendars {
		t.Fatal("space did not hide selected calendar")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = next.(Model)
	if m.focusedPane != paneDetails {
		t.Fatal("h did not enter Details")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.detailScroll != 1 || m.calendarCursor != 1 {
		t.Fatalf("details j scrolled %d or moved calendar %d", m.detailScroll, m.calendarCursor)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = next.(Model)
	if m.detailScroll != 0 {
		t.Fatalf("details k scrolled %d, want 0", m.detailScroll)
	}
}

func TestCalendarNavigationAndAgendaFocus(t *testing.T) {
	selected := time.Date(2026, time.October, 8, 0, 0, 0, 0, time.Local)
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.selected = selected
	m.agendaStart = selected
	m.focusedPane = paneCalendar

	for _, step := range []struct {
		key  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}, "2026-10-09"},
		{tea.KeyMsg{Type: tea.KeyCtrlJ}, "2026-10-16"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}, "2026-10-15"},
		{tea.KeyMsg{Type: tea.KeyCtrlK}, "2026-10-08"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}}, "2026-11-08"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}}, "2026-10-08"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'}'}}, "2027-10-08"},
		{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'{'}}, "2026-10-08"},
	} {
		updated, _ := m.Update(step.key)
		m = updated.(Model)
		if got := m.selected.Format("2006-01-02"); got != step.want {
			t.Fatalf("%s selected %s, want %s", step.key.String(), got, step.want)
		}
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.focusedPane != paneAgenda {
		t.Fatalf("enter focus = %v, want Agenda", m.focusedPane)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if got := updated.(Model).focusedPane; got != paneCalendar {
		t.Fatalf("h focus = %v, want Calendar", got)
	}

}

func TestAgendaJKSelectsItemsWithoutChangingDay(t *testing.T) {
	day := dayStart(time.Now())
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(config.Default(), calendar.Dataset{
		Calendars: []calendar.Calendar{cal},
		Events: []calendar.Event{
			{UID: "one", Source: "src", Calendar: "cal", Start: day.Add(9 * time.Hour), End: day.Add(10 * time.Hour)},
			{UID: "two", Source: "src", Calendar: "cal", Start: day.Add(11 * time.Hour), End: day.Add(12 * time.Hour)},
		},
	}, nil)
	m.selected, m.agendaStart = day, day
	m.eventCursor = 0
	first := m.selectedAgendaItemKey()
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = next.(Model)
	if m.selectedAgendaItemKey() == first || !m.selected.Equal(day) {
		t.Fatalf("j changed date or failed to select next item: date=%v cursor=%d", m.selected, m.eventCursor)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = next.(Model)
	if m.selectedAgendaItemKey() != first {
		t.Fatal("k did not return to previous agenda item")
	}
}

func TestCalendarEnterSelectsFirstTaskOnOrAfterDate(t *testing.T) {
	before := time.Date(2026, time.October, 6, 9, 0, 0, 0, time.Local)
	after := time.Date(2026, time.October, 9, 9, 0, 0, 0, time.Local)
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{
		Calendars: []calendar.Calendar{cal},
		Todos: []calendar.Todo{
			{UID: "before", Source: cal.Source, Calendar: cal.Name, Due: &before},
			{UID: "after", Source: cal.Source, Calendar: cal.Name, Due: &after},
		},
	}, nil)
	m.selected = time.Date(2026, time.October, 8, 0, 0, 0, 0, time.Local)
	m.focusedPane = paneCalendar

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(Model)
	item := next.agendaItems()[next.eventCursor]
	if next.focusedPane != paneAgenda || item.Todo == nil || item.Todo.UID != "after" {
		t.Fatalf("calendar enter focus/item = %v/%#v, want Agenda/after", next.focusedPane, item)
	}
}

func TestFormReturnsToOriginatingPane(t *testing.T) {
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{Calendars: []calendar.Calendar{cal}}, nil)
	m.focusedPane = paneDetails

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = *modelValue(t, updated)
	if m.eventForm == nil {
		t.Fatal("n did not open the event form")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = *modelValue(t, updated)
	if m.eventForm != nil || m.focusedPane != paneDetails {
		t.Fatalf("cancel returned form/focus = %v/%v, want nil/Details", m.eventForm != nil, m.focusedPane)
	}
}

func TestCancellingRecurringEditScopeReturnsToOriginatingPane(t *testing.T) {
	now := time.Now()
	cal := calendar.Calendar{Source: "src", Name: "cal"}
	event := calendar.Event{
		UID: "recurring", Source: cal.Source, Calendar: cal.Name,
		Summary: "Recurring", Start: now, End: now.Add(time.Hour), Recurring: true,
	}
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{
		Calendars: []calendar.Calendar{cal},
		Events:    []calendar.Event{event},
	}, nil)
	m.focusedPane = paneDetails

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = *modelValue(t, updated)
	if m.eventForm == nil || m.eventForm.activeKey != "edit-scope" {
		t.Fatal("e did not open the recurring event edit-scope dialog")
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = *modelValue(t, updated)
	if m.eventForm != nil || m.focusedPane != paneDetails {
		t.Fatalf("cancel returned form/focus = %v/%v, want nil/Details", m.eventForm != nil, m.focusedPane)
	}
}

func TestViewRendersFourPanesWithinTerminal(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.width = 100
	m.height = 40
	view := m.View()

	for _, title := range []string{"Calendar", "Calendars", "Agenda from", "Details"} {
		if !strings.Contains(view, title) {
			t.Fatalf("view is missing %q", title)
		}
	}
	if got := strings.Count(view, "╭"); got != 4 {
		t.Fatalf("top border count = %d, want 4", got)
	}
	if got := lipgloss.Width(view); got != m.width {
		t.Fatalf("view width = %d, want %d", got, m.width)
	}
	if got := lipgloss.Height(view); got != m.height {
		t.Fatalf("view height = %d, want %d", got, m.height)
	}
}

func TestCalendarsAndDetailsPanesStayAligned(t *testing.T) {
	for _, height := range []int{16, 25, 40} {
		m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
		m.width = 100
		m.height = height

		topBorders := 0
		bottomBorders := 0
		for _, line := range strings.Split(m.View(), "\n") {
			if strings.Count(line, "╭") == 2 {
				topBorders++
			}
			if strings.Count(line, "╰") == 2 {
				bottomBorders++
			}
		}
		if topBorders != 2 || bottomBorders != 2 {
			t.Fatalf("height %d has %d aligned top and %d aligned bottom borders, want 2 each", height, topBorders, bottomBorders)
		}
	}
}

func TestTaskEditorKeepsFocusVisibleAfterValidationError(t *testing.T) {
	m := NewTaskModeModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.width, m.height = 90, 22
	m.openTodoFormNew()
	m.todoForm.description = strings.Repeat("A long description that wraps across the editor pane. ", 60)
	m.todoForm.startDate, m.todoForm.startTime = "2026-10-03", "09:15"
	for _, dueDate := range []string{"2026-10-03", "2026-10-02"} {
		m.todoForm.dueDate, m.todoForm.dueTime = dueDate, "09:15"
		_, _, err := parseTodoFormTimesOptional(*m.todoForm)
		if err == nil || err.Error() != "due must be after start" {
			t.Fatalf("invalid task schedule error for due date %s = %v", dueDate, err)
		}
		m.todoForm.errMsg = err.Error()

		for _, tc := range []struct{ key, focus string }{
			{"due-date", " Due date:"},
			{"start-date", " Start date:"},
			{"description", " Description:"},
			{"form-save", "Save"},
		} {
			setTodoEditorCursor(t, &m, tc.key)
			assertEditorFocusVisible(t, m, tc.focus, "Error: due must be after start")
		}
		setTodoEditorCursor(t, &m, "due-date")
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = *modelValue(t, updated)
		assertEditorFocusVisible(t, m, " Due time:", "Error: due must be after start")
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = *modelValue(t, updated)
		if editorRowKey(m.todoEditorRows()[m.todoForm.cursor]) != "start-date" {
			t.Fatal("moving down did not select Start date")
		}
		assertEditorFocusVisible(t, m, " Start date:", "Error: due must be after start")
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = *modelValue(t, updated)
		assertEditorFocusVisible(t, m, " Due time:", "Error: due must be after start")
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = *modelValue(t, updated)
		assertEditorFocusVisible(t, m, " Due date:", "Error: due must be after start")
	}
}

func TestEventEditorKeepsFocusVisibleAfterValidationError(t *testing.T) {
	m := NewModel(&config.Config{SidebarWidth: 30}, calendar.Dataset{}, nil)
	m.width, m.height = 90, 22
	m.openEventFormNew()
	m.eventForm.description = strings.Repeat("A long description that wraps across the editor pane. ", 60)
	m.eventForm.errMsg = "invalid time range"

	for _, tc := range []struct{ key, focus string }{
		{"description", " Description:"},
		{"date", " Date:"},
		{"form-save", "Save"},
	} {
		setEventEditorCursor(t, &m, tc.key)
		assertEditorFocusVisible(t, m, tc.focus, "Error: invalid time range")
	}
}

func assertEditorFocusVisible(t *testing.T, m Model, focus, errMsg string) {
	t.Helper()
	view := m.View()
	if got := lipgloss.Height(view); got != m.height {
		t.Fatalf("editor height = %d, terminal height = %d:\n%s", got, m.height, view)
	}
	if !strings.Contains(view, errMsg) || !strings.Contains(ansi.Strip(view), focus) {
		t.Fatalf("editor lost error or focused row %q:\n%s", focus, view)
	}
	if got := strings.Count(view, "╰"); got != 3 {
		t.Fatalf("editor bottom borders = %d, want 3:\n%s", got, view)
	}
}

func TestReadOnlyDetailsShowActualItemCalendar(t *testing.T) {
	now := time.Now()
	locked := calendar.Calendar{Source: "src", Name: "locked", DisplayName: "Shared", ReadOnly: true}
	writable := calendar.Calendar{Source: "src", Name: "personal", DisplayName: "Personal"}
	event := calendar.Event{UID: "event", Source: locked.Source, Calendar: locked.Name, Start: now, End: now.Add(time.Hour)}
	todo := calendar.Todo{UID: "task", Source: locked.Source, Calendar: locked.Name, Due: &now}
	m := NewModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{writable, locked}}, nil)
	for _, tc := range []struct {
		name   string
		render func() string
	}{
		{"event", func() string { return m.renderEventDetailsFor(event, 100, 40) }},
		{"task", func() string { return m.renderTodoDetailsFor(todo, "todo-end", 100, 40) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ansi.Strip(tc.render())
			if !strings.Contains(got, "Shared (Read-only)") || strings.Contains(got, "Personal (Read-only)") {
				t.Fatalf("wrong calendar marked read-only:\n%s", got)
			}
		})
	}
	event.Calendar, todo.Calendar = writable.Name, writable.Name
	if strings.Contains(m.renderEventDetailsFor(event, 100, 40), "Read-only") ||
		strings.Contains(m.renderTodoDetailsFor(todo, "todo-end", 100, 40), "Read-only") {
		t.Fatal("writable details marked read-only")
	}
}

func TestReadOnlyShortcutsAndMutationErrors(t *testing.T) {
	now := time.Now()
	locked := calendar.Calendar{Source: "src", Name: "locked", DisplayName: "Shared", ReadOnly: true}
	writable := calendar.Calendar{Source: "src", Name: "personal"}
	eventStart := dayStart(now).Add(9 * time.Hour)
	event := calendar.Event{UID: "locked-event", Source: "src", Calendar: "locked", Start: eventStart, End: eventStart.Add(time.Hour)}
	nextEvent := calendar.Event{UID: "next-event", Source: "src", Calendar: "personal", Start: eventStart.Add(2 * time.Hour), End: eventStart.Add(3 * time.Hour)}
	task := calendar.Todo{UID: "locked-task", Source: "src", Calendar: "locked", Due: &now, Priority: 5}
	nextDue := now.Add(time.Hour)
	nextTask := calendar.Todo{UID: "next-task", Source: "src", Calendar: "personal", Due: &nextDue}
	for _, tc := range []struct {
		name     string
		newModel func() Model
		keys     []tea.KeyMsg
	}{
		{"event", func() Model {
			return NewModel(&config.Config{}, calendar.Dataset{
				Calendars: []calendar.Calendar{locked, writable}, Events: []calendar.Event{event, nextEvent},
			}, nil)
		}, []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'e'}}, {Type: tea.KeyCtrlD}}},
		{"task", func() Model {
			return NewTaskModeModel(&config.Config{}, calendar.Dataset{
				Calendars: []calendar.Calendar{locked, writable}, Todos: []calendar.Todo{task, nextTask},
			}, nil)
		}, []tea.KeyMsg{
			{Type: tea.KeyRunes, Runes: []rune{'e'}}, {Type: tea.KeyCtrlD},
			{Type: tea.KeySpace}, {Type: tea.KeyRunes, Runes: []rune{'x'}},
			{Type: tea.KeyRunes, Runes: []rune{'d'}}, {Type: tea.KeyRunes, Runes: []rune{'p'}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.newModel()
			m.width, m.height = 120, 40
			original := append([]calendar.Todo(nil), m.data.Todos...)
			for _, pane := range []workspacePane{paneAgenda, paneDetails} {
				m.focusedPane = pane
				legend := m.shortcutsLegend()
				if strings.Contains(legend, "[e] Edit") || strings.Contains(legend, "[spc] Done") ||
					!strings.Contains(legend, "[n] New") {
					t.Fatalf("read-only %s footer: %s", tc.name, legend)
				}
				help := strings.Join(m.helpLines(), "\n")
				for _, shortcut := range []string{"e           Edit selected", "ctrl+d      Delete selected"} {
					found := false
					for _, line := range m.helpLines() {
						if strings.HasPrefix(line, shortcut) && strings.HasSuffix(line, "(writable items only)") {
							found = true
							break
						}
					}
					if !found {
						t.Fatalf("%s help lacks qualified %s: %s", tc.name, shortcut, help)
					}
				}
				if pane == paneDetails {
					for _, key := range tc.keys[:2] {
						next, _ := m.Update(key)
						m = next.(Model)
						if !strings.Contains(m.actionErr, `calendar "Shared" is read-only`) {
							t.Fatalf("%s Details %s error: %q", tc.name, key.String(), m.actionErr)
						}
					}
					m.focusedPane = paneAgenda
					continue
				}
				for _, key := range tc.keys {
					next, _ := m.Update(key)
					m = next.(Model)
					if !strings.Contains(m.actionErr, `calendar "Shared" is read-only`) || m.eventForm != nil ||
						m.todoForm != nil || m.deleteConfirm != nil || !reflect.DeepEqual(m.data.Todos, original) {
						t.Fatalf("%s %s changed read-only item: error=%q todos=%+v", tc.name, key.String(), m.actionErr, m.data.Todos)
					}
					if !strings.Contains(m.View(), `Error: calendar "Shared" is read-only`) {
						t.Fatalf("%s %s did not render error", tc.name, key.String())
					}
				}
			}
			next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
			m = next.(Model)
			if m.actionErr != "" || !m.selectedItemEditable() {
				t.Fatalf("%s moving to writable item left error or disabled edit: %q", tc.name, m.actionErr)
			}
			if !strings.Contains(m.shortcutsLegend(), "[e] Edit") && tc.name == "event" {
				t.Fatal("writable event lost Edit footer")
			}
			if !strings.Contains(m.shortcutsLegend(), "[spc] Done") && tc.name == "task" {
				t.Fatal("writable task lost Done footer")
			}
			next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
			m = next.(Model)
			if m.eventForm == nil && m.todoForm == nil {
				t.Fatalf("%s New was blocked by prior read-only item", tc.name)
			}
		})
	}
}

func TestReadOnlyTaskSharedUpdateRejectsWithoutStore(t *testing.T) {
	now := time.Now()
	todo := calendar.Todo{UID: "task", Source: "src", Calendar: "locked", Due: &now, Priority: 5}
	m := NewTaskModeModel(&config.Config{}, calendar.Dataset{
		Calendars: []calendar.Calendar{{Source: "src", Name: "locked", ReadOnly: true}},
		Todos:     []calendar.Todo{todo},
	}, nil)
	priority := 1
	if err := m.updateSelectedTodo(todo.UID, calendar.TodoUpdate{Priority: &priority}); !strings.Contains(err, "read-only") {
		t.Fatalf("shared update error = %q", err)
	}
	if !reflect.DeepEqual(m.data.Todos[0], todo) {
		t.Fatalf("shared update modified read-only task: %+v", m.data.Todos[0])
	}
}

func TestReadOnlyReasonClearsAndIsAbsentWithoutItem(t *testing.T) {
	now := time.Now()
	event := calendar.Event{UID: "event", Source: "src", Calendar: "locked", Start: now, End: now.Add(time.Hour)}
	m := NewModel(&config.Config{}, calendar.Dataset{
		Calendars: []calendar.Calendar{{Source: "src", Name: "locked", ReadOnly: true}},
		Events:    []calendar.Event{event},
	}, nil)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = next.(Model)
	if m.actionErr == "" {
		t.Fatal("readonly event did not report blocked edit")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	m = next.(Model)
	if m.actionErr != "" {
		t.Fatalf("next non-mutating action left error: %q", m.actionErr)
	}
	m = NewModel(&config.Config{}, calendar.Dataset{
		Calendars: []calendar.Calendar{{Source: "src", Name: "locked", ReadOnly: true}},
	}, nil)
	m.eventCursor = -1
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'e'}}, {Type: tea.KeyCtrlD}} {
		next, _ = m.Update(key)
		m = next.(Model)
		if m.actionErr != "" {
			t.Fatalf("unselected %s reported read-only: %q", key.String(), m.actionErr)
		}
	}

	m = NewModel(&config.Config{}, calendar.Dataset{
		Calendars: []calendar.Calendar{{Source: "src", Name: "locked", ReadOnly: true}},
	}, nil)
	m.temporaryFreeStart = dayStart(now).Add(12 * time.Hour)
	freeFound := false
	for i, item := range m.agendaItems() {
		if item.IsFree {
			m.eventCursor = i
			freeFound = true
			break
		}
	}
	if !freeFound {
		t.Fatal("temporary free slot missing")
	}
	if m.selectedItemEditable() || strings.Contains(m.shortcutsLegend(), "[e] Edit") {
		t.Fatal("free slot advertises editing")
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'e'}}, {Type: tea.KeyCtrlD}} {
		next, _ = m.Update(key)
		m = next.(Model)
		if m.actionErr != "" {
			t.Fatalf("free slot %s reported read-only: %q", key.String(), m.actionErr)
		}
	}
}

func TestNewRequiresWritableCalendar(t *testing.T) {
	locked := calendar.Calendar{Source: "src", Name: "locked", ReadOnly: true}
	for _, tc := range []struct {
		name  string
		model Model
	}{
		{"event", NewModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{locked}}, nil)},
		{"task", NewTaskModeModel(&config.Config{}, calendar.Dataset{Calendars: []calendar.Calendar{locked}}, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, pane := range []workspacePane{paneCalendar, paneAgenda, paneDetails} {
				m := tc.model
				m.focusedPane = pane
				if strings.Contains(m.shortcutsLegend(), "[n] New") ||
					!strings.Contains(strings.Join(m.helpLines(), "\n"), "writable calendar required") {
					t.Fatalf("%s pane %d advertises unavailable New", tc.name, pane)
				}
				next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
				m = next.(Model)
				if m.eventForm != nil || m.todoForm != nil || m.actionErr != "no writable calendar available" {
					t.Fatalf("%s pane %d opened unavailable New: %q", tc.name, pane, m.actionErr)
				}
			}
		})
	}
}
