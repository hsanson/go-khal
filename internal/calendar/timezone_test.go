package calendar

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNamedEventTimezoneRoundTripsAndSurvivesUnrelatedEdit(t *testing.T) {
	store, _, calDir := testStore(t)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.January, 15, 9, 0, 0, 0, berlin)
	if err := store.CreateEvent("src", "cal", Event{
		UID: "timezone@example.test", Summary: "Planning", Start: start, End: start.Add(time.Hour), Timezone: "Europe/Berlin",
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(calDir, "timezone@example.test.ics")
	raw := readEventFile(t, path)
	if !strings.Contains(raw, "DTSTART;TZID=Europe/Berlin:20260115T090000") {
		t.Fatalf("named DTSTART missing:\n%s", raw)
	}

	event, err := store.FindEvent("timezone@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if event.Timezone != "Europe/Berlin" || !event.Start.Equal(start) {
		t.Fatalf("round-tripped event = %+v", event)
	}
	summary := "Updated"
	if err := store.UpdateEvent(event.UID, EventUpdate{Summary: &summary}); err != nil {
		t.Fatal(err)
	}
	raw = readEventFile(t, path)
	if !strings.Contains(raw, "DTSTART;TZID=Europe/Berlin:20260115T090000") {
		t.Fatalf("summary edit changed timezone representation:\n%s", raw)
	}
}

func TestRecurringNamedTimezoneKeepsWallClockAcrossDST(t *testing.T) {
	store, _, _ := testStore(t)
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.October, 25, 9, 0, 0, 0, newYork)
	if err := store.CreateEvent("src", "cal", Event{
		UID: "dst@example.test", Summary: "Weekly", Start: start, End: start.Add(time.Hour), Timezone: "America/New_York",
		Recurrence: &Recurrence{Frequency: "WEEKLY", Interval: 1, Count: 3},
	}); err != nil {
		t.Fatal(err)
	}

	dataset, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	var occurrences []Event
	for _, event := range dataset.Events {
		if event.UID == "dst@example.test" {
			occurrences = append(occurrences, event)
		}
	}
	if len(occurrences) < 2 {
		t.Fatalf("occurrence count = %d: %+v", len(occurrences), occurrences)
	}
	for _, event := range occurrences {
		if event.Timezone != "America/New_York" || event.Start.In(newYork).Hour() != 9 {
			t.Fatalf("DST occurrence changed wall clock: %+v", event)
		}
	}
}

func TestParseEventsDistinguishesUTCAndFloatingTimes(t *testing.T) {
	events, err := ParseEvents(strings.NewReader(`BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VEVENT
UID:utc@example.test
DTSTART:20261001T090000Z
DTEND:20261001T100000Z
END:VEVENT
BEGIN:VEVENT
UID:floating@example.test
DTSTART:20261002T090000
DTEND:20261002T100000
END:VEVENT
END:VCALENDAR
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("event count = %d", len(events))
	}
	if events[0].Timezone != EventTimezoneUTC || events[1].Timezone != EventTimezoneFloating {
		t.Fatalf("timezone kinds = %q, %q", events[0].Timezone, events[1].Timezone)
	}
}

func TestParseEventsImportsFixedVTIMEZONE(t *testing.T) {
	events, err := ParseEvents(strings.NewReader(`BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VTIMEZONE
TZID:Tokyo Standard Time
BEGIN:STANDARD
DTSTART:16010101T000000
TZOFFSETFROM:+0900
TZOFFSETTO:+0900
END:STANDARD
BEGIN:DAYLIGHT
DTSTART:16010101T000000
TZOFFSETFROM:+0900
TZOFFSETTO:+0900
END:DAYLIGHT
END:VTIMEZONE
BEGIN:VEVENT
UID:meeting@example.test
SUMMARY:Meeting
DESCRIPTION:Join https://teams.microsoft.com/l/meetup-join/example
DTSTART;TZID=Tokyo Standard Time:20261209T160000
DTEND;TZID=Tokyo Standard Time:20261209T170000
RRULE:FREQ=WEEKLY;BYDAY=WE
END:VEVENT
END:VCALENDAR
`))
	if err != nil || len(events) != 1 {
		t.Fatalf("ParseEvents: events=%d, err=%v", len(events), err)
	}
	event := events[0]
	want := time.Date(2026, time.December, 9, 7, 0, 0, 0, time.UTC)
	if !event.Start.Equal(want) || !event.End.Equal(want.Add(time.Hour)) || event.Timezone != EventTimezoneUTC {
		t.Fatalf("imported event time = %v–%v (%s), want %v UTC", event.Start, event.End, event.Timezone, want)
	}
	if event.Recurrence == nil || event.Recurrence.Frequency != "WEEKLY" || !strings.Contains(event.Description, "teams.microsoft.com") {
		t.Fatalf("meeting metadata missing: recurrence=%+v, description=%q", event.Recurrence, event.Description)
	}
	store, _, _ := testStore(t)
	if err := store.CreateEvent("src", "cal", event); err != nil {
		t.Fatal(err)
	}
	saved, err := store.FindEvent(event.UID)
	if err != nil || !saved.Start.Equal(want) || saved.Recurrence == nil {
		t.Fatalf("saved event = %+v, err=%v", saved, err)
	}
}

func TestParseEventsRejectsChangingUnknownTimezone(t *testing.T) {
	_, err := ParseEvents(strings.NewReader(`BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VTIMEZONE
TZID:Example/Changing
BEGIN:STANDARD
TZOFFSETTO:+0900
END:STANDARD
BEGIN:DAYLIGHT
TZOFFSETTO:+1000
END:DAYLIGHT
END:VTIMEZONE
BEGIN:VEVENT
UID:changing@example.test
DTSTART;TZID=Example/Changing:20261209T160000
DTEND;TZID=Example/Changing:20261209T170000
END:VEVENT
END:VCALENDAR
`))
	if err == nil || !strings.Contains(err.Error(), `unsupported time zone "Example/Changing"`) {
		t.Fatalf("unsupported timezone error = %v", err)
	}
}

func TestAllDayEventDoesNotWriteTimezone(t *testing.T) {
	store, _, calDir := testStore(t)
	start := time.Date(2026, time.October, 1, 0, 0, 0, 0, time.Local)
	if err := store.CreateEvent("src", "cal", Event{
		UID: "all-day-timezone@example.test", Summary: "Trip", Start: start, End: start.AddDate(0, 0, 3),
		AllDay: true, Timezone: "Europe/Berlin",
	}); err != nil {
		t.Fatal(err)
	}
	raw := readEventFile(t, filepath.Join(calDir, "all-day-timezone@example.test.ics"))
	if strings.Contains(raw, "TZID") || !strings.Contains(raw, "DTEND;VALUE=DATE:20261004") {
		t.Fatalf("all-day event has invalid timezone/end:\n%s", raw)
	}
}
