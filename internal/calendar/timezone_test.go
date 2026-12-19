package calendar

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
	"github.com/hsanson/go-khal/internal/config"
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
	if !event.Start.Equal(want) || !event.End.Equal(want.Add(time.Hour)) || event.Timezone != "Tokyo Standard Time" {
		t.Fatalf("imported event time = %v–%v (%s), want %v with embedded zone", event.Start, event.End, event.Timezone, want)
	}
	if event.Recurrence == nil || event.Recurrence.Frequency != "WEEKLY" || !strings.Contains(event.Description, "teams.microsoft.com") {
		t.Fatalf("meeting metadata missing: recurrence=%+v, description=%q", event.Recurrence, event.Description)
	}
	store, _, _ := testStore(t)
	if err := store.CreateEvent("src", "cal", event); err != nil {
		t.Fatal(err)
	}
	saved, err := store.FindEvent(event.UID)
	if err != nil || !saved.Start.Equal(want) || saved.Timezone != "Tokyo Standard Time" || saved.Recurrence == nil {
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

const customizedTimezoneEvent = `BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VTIMEZONE
TZID:Customized Time Zone
BEGIN:DAYLIGHT
DTSTART:20260329T030000
TZOFFSETFROM:+0100
TZOFFSETTO:+0200
END:DAYLIGHT
BEGIN:STANDARD
DTSTART:20261025T020000
TZOFFSETFROM:+0200
TZOFFSETTO:+0100
END:STANDARD
END:VTIMEZONE
BEGIN:VEVENT
UID:test@example
SUMMARY:Lunch
DTSTART;TZID=Customized Time Zone:20261014T133000
DTEND;TZID=Customized Time Zone:20261014T153000
DTSTAMP:20261005T091610Z
END:VEVENT
END:VCALENDAR
`

const exchangePlaceholderTimezoneEvent = `BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VTIMEZONE
TZID:Customized Time Zone
BEGIN:STANDARD
DTSTART:16010101T030000
TZOFFSETFROM:+0200
TZOFFSETTO:+0100
RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=10
END:STANDARD
BEGIN:DAYLIGHT
DTSTART:16010101T020000
TZOFFSETFROM:+0100
TZOFFSETTO:+0200
RRULE:FREQ=YEARLY;INTERVAL=1;BYDAY=-1SU;BYMONTH=3
END:DAYLIGHT
END:VTIMEZONE
BEGIN:VEVENT
UID:test@example
SUMMARY:Lunch
DTSTART;TZID=Customized Time Zone:20261214T133000
DTEND;TZID=Customized Time Zone:20261214T153000
DTSTAMP:20261005T091610Z
END:VEVENT
END:VCALENDAR
`

func TestExchangePlaceholderTimezoneLoadsImportsAndPreservesEdits(t *testing.T) {
	want := time.Date(2026, time.December, 14, 12, 30, 0, 0, time.UTC)
	events, err := ParseEvents(strings.NewReader(exchangePlaceholderTimezoneEvent))
	if err != nil || len(events) != 1 || !events[0].Start.Equal(want) {
		t.Fatalf("import parsing: %+v, %v", events, err)
	}
	store, _, calDir := testStore(t)
	path := filepath.Join(calDir, "test@example.ics")
	if err := os.WriteFile(path, []byte(exchangePlaceholderTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	ds, err := store.Load()
	if err != nil || len(ds.Events) != 1 || !ds.Events[0].Start.Equal(want) {
		t.Fatalf("calendar load: %+v, %v", ds, err)
	}
	preserved := func() {
		t.Helper()
		cal, err := readCalendarFile(path)
		if err != nil || len(cal.Children) == 0 || !reflect.DeepEqual(cal.Children[0], events[0].TimezoneComponent) {
			t.Fatalf("edit changed original VTIMEZONE: %v", err)
		}
	}
	summary := "Updated"
	if err := store.UpdateEvent(ds.Events[0].UID, EventUpdate{Summary: &summary}); err != nil {
		t.Fatal(err)
	}
	preserved()
	later := time.Date(2026, time.December, 14, 14, 30, 0, 0, ds.Events[0].Start.Location())
	if err := store.UpdateEvent(ds.Events[0].UID, EventUpdate{Start: &later}); err != nil {
		t.Fatal(err)
	}
	preserved()
	if raw := readEventFile(t, path); !strings.Contains(raw, "DTSTART;TZID=Customized Time Zone:20261214T143000") {
		t.Fatalf("time edit changed wall time:\n%s", raw)
	}
}

func TestExchangePlaceholderTimezoneRecursAcrossDST(t *testing.T) {
	raw := strings.ReplaceAll(exchangePlaceholderTimezoneEvent, "20261214T", "20260322T")
	raw = strings.Replace(raw, "DTSTAMP:20261005T091610Z", "RRULE:FREQ=WEEKLY;COUNT=3\nDTSTAMP:20261005T091610Z", 1)
	store, _, calDir := testStore(t)
	if err := os.WriteFile(filepath.Join(calDir, "dst.ics"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	ds, err := store.Load()
	if err != nil || len(ds.Events) != 3 {
		t.Fatalf("recurring calendar load: %+v, %v", ds, err)
	}
	for i, utcHour := range []int{12, 11, 11} {
		ev := ds.Events[i]
		if ev.Start.UTC().Hour() != utcHour || ev.Start.Hour() != 13 || ev.Timezone != "Customized Time Zone" {
			t.Fatalf("occurrence %d = %s (%s)", i, ev.Start, ev.Timezone)
		}
	}
}

func TestCustomizedTimezoneRejectsConflictingObservances(t *testing.T) {
	raw := strings.Replace(customizedTimezoneEvent, "DTSTART:20261025T020000", "DTSTART:20260329T040000", 1)
	if _, err := ParseEvents(strings.NewReader(raw)); err == nil || !strings.Contains(err.Error(), `unsupported time zone "Customized Time Zone"`) {
		t.Fatalf("conflicting observances error = %v", err)
	}
}

func TestFailedCalendarWritePreservesOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "event.ics")
	if err := os.WriteFile(path, []byte(customizedTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeCalendarFile(path, ical.NewCalendar()); err == nil {
		t.Fatal("expected invalid calendar encoding to fail")
	}
	raw := readEventFile(t, path)
	if raw != customizedTimezoneEvent {
		t.Fatalf("failed update changed source calendar:\n%s", raw)
	}
}

func TestCalendarWritePreservesSymlink(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "event.ics")
	link := filepath.Join(root, "link.ics")
	if err := os.WriteFile(path, []byte(customizedTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	cal, err := readCalendarFile(link)
	if err != nil {
		t.Fatal(err)
	}
	cal.Props.SetText(ical.PropProductID, "updated")
	if err := writeCalendarFile(link, cal); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(link); err != nil || target != path {
		t.Fatalf("calendar link = %q, %v", target, err)
	}
	if raw := readEventFile(t, path); !strings.Contains(raw, "PRODID:updated") {
		t.Fatalf("linked calendar target unchanged:\n%s", raw)
	}
}

func TestCreateEventDoesNotReplaceUnloadedFile(t *testing.T) {
	store, _, calDir := testStore(t)
	path := filepath.Join(calDir, "test@example.ics")
	if err := os.WriteFile(path, []byte(customizedTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateEvent("src", "cal", Event{UID: "test@example"}); err == nil {
		t.Fatal("duplicate event file was replaced")
	}
	if raw := readEventFile(t, path); raw != customizedTimezoneEvent {
		t.Fatalf("duplicate creation changed source calendar:\n%s", raw)
	}
}

func TestCustomizedTimezoneLoadsImportsAndPreservesEdits(t *testing.T) {
	store, _, calDir := testStore(t)
	path := filepath.Join(calDir, "test@example.ics")
	if err := os.WriteFile(path, []byte(customizedTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, time.October, 14, 11, 30, 0, 0, time.UTC)
	ds, err := store.Load()
	if err != nil || len(ds.Events) != 1 {
		t.Fatalf("calendar load: %d events, %v", len(ds.Events), err)
	}
	ev := ds.Events[0]
	if !ev.Start.Equal(want) || !ev.End.Equal(want.Add(2*time.Hour)) || ev.Timezone != "Customized Time Zone" {
		t.Fatalf("loaded event = %+v, want %v", ev, want)
	}
	summary := "Updated"
	if err := store.UpdateEvent(ev.UID, EventUpdate{Summary: &summary}); err != nil {
		t.Fatal(err)
	}
	raw := readEventFile(t, path)
	if !strings.Contains(raw, "DTSTART;TZID=Customized Time Zone:20261014T133000") ||
		!strings.Contains(raw, "BEGIN:VTIMEZONE") || !strings.Contains(raw, "TZID:Customized Time Zone") {
		t.Fatalf("unrelated edit changed embedded timezone:\n%s", raw)
	}
	later := ev.Start.Add(time.Hour).In(ev.Start.Location())
	if err := store.UpdateEvent(ev.UID, EventUpdate{Start: &later}); err != nil {
		t.Fatal(err)
	}
	raw = readEventFile(t, path)
	if !strings.Contains(raw, "DTSTART;TZID=Customized Time Zone:20261014T143000") ||
		!strings.Contains(raw, "BEGIN:VTIMEZONE") {
		t.Fatalf("time edit changed embedded timezone:\n%s", raw)
	}
	earlier := time.Date(2026, time.March, 1, 13, 30, 0, 0, ev.Start.Location())
	if err := store.UpdateEvent(ev.UID, EventUpdate{Start: &earlier}); err == nil ||
		!strings.Contains(err.Error(), "no valid observance") {
		t.Fatalf("uncovered edit error = %v", err)
	}
	if updated := readEventFile(t, path); updated != raw {
		t.Fatalf("uncovered edit changed source calendar:\n%s", updated)
	}
	parsed, err := ParseEvents(strings.NewReader(customizedTimezoneEvent))
	if err != nil || len(parsed) != 1 || !parsed[0].Start.Equal(want) {
		t.Fatalf("import parsing: %+v, %v", parsed, err)
	}
	if err := store.CreateEvent("src", "cal", Event{
		UID: "imported@example", Summary: parsed[0].Summary, Start: parsed[0].Start,
		End: parsed[0].End, Timezone: parsed[0].Timezone, TimezoneComponent: parsed[0].TimezoneComponent,
	}); err != nil {
		t.Fatal(err)
	}
	imported, err := store.FindEvent("imported@example")
	if err != nil || !imported.Start.Equal(want) || imported.Timezone != "Customized Time Zone" {
		t.Fatalf("imported event = %+v, %v", imported, err)
	}
}

func TestCustomizedTimezoneSurvivesCalendarMove(t *testing.T) {
	store, root, calDir := testStore(t)
	targetDir := filepath.Join(root, "work")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store.config.Sources = append(store.config.Sources, config.Source{Path: targetDir, Types: []string{"events"}})
	path := filepath.Join(calDir, "test@example.ics")
	if err := os.WriteFile(path, []byte(customizedTimezoneEvent), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, err := store.FindEvent("test@example")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MoveEvent(ev, "src", "work"); err != nil {
		t.Fatal(err)
	}
	moved, err := store.FindEvent(ev.UID)
	if err != nil || moved.Calendar != "work" || !moved.Start.Equal(ev.Start) {
		t.Fatalf("moved event = %+v, %v", moved, err)
	}
	raw := readEventFile(t, filepath.Join(targetDir, "test@example.ics"))
	if !strings.Contains(raw, "BEGIN:VTIMEZONE") || !strings.Contains(raw, "TZID:Customized Time Zone") {
		t.Fatalf("moved event lost timezone:\n%s", raw)
	}
}

func TestCustomizedTimezoneRecursAcrossDST(t *testing.T) {
	raw := strings.Replace(customizedTimezoneEvent, "DTSTART:20260329T030000",
		"DTSTART:20260329T030000\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU", 1)
	raw = strings.Replace(raw, "DTSTART:20261025T020000",
		"DTSTART:20261025T020000\nRRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU", 1)
	raw = strings.Replace(raw, "20261014T133000", "20261018T133000", 1)
	raw = strings.Replace(raw, "20261014T153000", "20261018T153000", 1)
	raw = strings.Replace(raw, "DTSTAMP:20261005T091610Z", "RRULE:FREQ=WEEKLY;COUNT=3\nDTSTAMP:20261005T091610Z", 1)
	store, _, calDir := testStore(t)
	if err := os.WriteFile(filepath.Join(calDir, "dst.ics"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	ds, err := store.Load()
	if err != nil || len(ds.Events) != 3 {
		t.Fatalf("recurring calendar load: %d events, %v", len(ds.Events), err)
	}
	for i, utcHour := range []int{11, 12, 12} {
		ev := ds.Events[i]
		if ev.Start.UTC().Hour() != utcHour || ev.Start.Hour() != 13 || ev.Timezone != "Customized Time Zone" {
			t.Fatalf("occurrence %d = %s (%s)", i, ev.Start, ev.Timezone)
		}
	}
}

func TestCustomizedTimezoneRDATETransition(t *testing.T) {
	raw := strings.Replace(customizedTimezoneEvent, "DTSTART:20260329T030000",
		"DTSTART:20260329T030000\nRDATE:20270328T030000", 1)
	raw = strings.Replace(raw, "DTSTART:20261025T020000",
		"DTSTART:20261025T020000\nRDATE:20271031T020000", 1)
	raw = strings.ReplaceAll(raw, "20261014T", "20271014T")
	events, err := ParseEvents(strings.NewReader(raw))
	want := time.Date(2027, time.October, 14, 11, 30, 0, 0, time.UTC)
	if err != nil || len(events) != 1 || !events[0].Start.Equal(want) {
		t.Fatalf("RDATE timezone: %+v, %v", events, err)
	}
}

func TestCustomizedTimezoneRejectsUncoveredDate(t *testing.T) {
	raw := strings.Replace(customizedTimezoneEvent, "20261014", "20260301", 2)
	if _, err := ParseEvents(strings.NewReader(raw)); err == nil || !strings.Contains(err.Error(), "no valid observance") {
		t.Fatalf("uncovered date error = %v", err)
	}
	store, _, calDir := testStore(t)
	if err := os.WriteFile(filepath.Join(calDir, "uncovered.ics"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	ds, err := store.Load()
	if err != nil || len(ds.Events) != 0 {
		t.Fatalf("uncovered calendar load: %d events, %v", len(ds.Events), err)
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
