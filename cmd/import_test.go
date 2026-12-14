package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hsanson/go-khal/internal/calendar"
	"github.com/hsanson/go-khal/internal/config"
)

func TestImportEventsBatchAddsAndUpdatesWithoutInput(t *testing.T) {
	calDir := filepath.Join(t.TempDir(), "personal")
	if err := os.MkdirAll(calDir, 0o755); err != nil {
		t.Fatal(err)
	}
	store := calendar.NewStore(&config.Config{Sources: []config.Source{{Path: calDir, Types: []string{"events", "tasks"}}}})
	ds, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.July, 26, 9, 0, 0, 0, time.UTC)
	if err := store.CreateEvent(ds.Calendars[0].Source, ds.Calendars[0].Name, calendar.Event{
		UID: "existing@example.test", Summary: "Old", Start: start, End: start.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	ds, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}

	created, updated, err := importEventsBatch(store, ds, []calendar.Event{
		{UID: "existing@example.test", Summary: "Updated", Start: start, End: start.Add(2 * time.Hour)},
		{UID: "new@example.test", Summary: "New", Start: start.AddDate(0, 0, 1), End: start.AddDate(0, 0, 1).Add(time.Hour)},
	}, "")
	if err != nil {
		t.Fatalf("importEventsBatch: %v", err)
	}
	if created != 1 || updated != 1 {
		t.Fatalf("created=%d updated=%d, want 1 and 1", created, updated)
	}
	existing, err := store.FindEvent("existing@example.test")
	if err != nil || existing.Summary != "Updated" {
		t.Fatalf("existing event was not updated: %+v, %v", existing, err)
	}
	added, err := store.FindEvent("new@example.test")
	if err != nil || added.Summary != "New" {
		t.Fatalf("new event was not added: %+v, %v", added, err)
	}
}

func TestImportEventsBatchRetainsEmbeddedTimezoneOnUpdate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "personal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	store := calendar.NewStore(&config.Config{Sources: []config.Source{{Path: dir, Types: []string{"events"}}}})
	ds, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.October, 14, 11, 30, 0, 0, time.UTC)
	if err := store.CreateEvent(ds.Calendars[0].Source, ds.Calendars[0].Name,
		calendar.Event{UID: "existing@example", Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	ds, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	imported, err := calendar.ParseEvents(strings.NewReader(`BEGIN:VCALENDAR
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
UID:existing@example
DTSTART;TZID=Customized Time Zone:20261014T133000
DTEND;TZID=Customized Time Zone:20261014T153000
END:VEVENT
END:VCALENDAR
`))
	if err != nil {
		t.Fatal(err)
	}
	_, updated, err := importEventsBatch(store, ds, imported, "")
	if err != nil || updated != 1 {
		t.Fatalf("import update: %d, %v", updated, err)
	}
	ev, err := store.FindEvent("existing@example")
	if err != nil || !ev.Start.Equal(start) || ev.Timezone != "Customized Time Zone" {
		t.Fatalf("updated event: %+v, %v", ev, err)
	}
	raw, err := os.ReadFile(ev.FilePath)
	if err != nil || !strings.Contains(string(raw), "BEGIN:VTIMEZONE") ||
		!strings.Contains(string(raw), "DTSTART;TZID=Customized Time Zone:20261014T133000") {
		t.Fatalf("updated event lost timezone: %s, %v", raw, err)
	}
}

func TestImportEventsBatchUsesSelectedCalendar(t *testing.T) {
	root := t.TempDir()
	personalDir := filepath.Join(root, "personal")
	workDir := filepath.Join(root, "work")
	for _, dir := range []string{personalDir, workDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	store := calendar.NewStore(&config.Config{Sources: []config.Source{
		{Path: personalDir, Types: []string{"events", "tasks"}, DisplayName: "Personal"},
		{Path: workDir, Types: []string{"events", "tasks"}, DisplayName: "Work Calendar"},
	}})
	ds, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, time.July, 26, 9, 0, 0, 0, time.UTC)

	if _, _, err := importEventsBatch(store, ds, []calendar.Event{{
		UID: "work@example.test", Summary: "Work", Start: start, End: start.Add(time.Hour),
	}}, "Work Calendar"); err != nil {
		t.Fatalf("importEventsBatch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "work@example.test.ics")); err != nil {
		t.Fatalf("event was not imported into selected calendar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(personalDir, "work@example.test.ics")); !os.IsNotExist(err) {
		t.Fatalf("event unexpectedly imported into default calendar: %v", err)
	}
}

func TestImportCalendarSkipsTasksOnlyAndReadOnly(t *testing.T) {
	ds := calendar.Dataset{Calendars: []calendar.Calendar{
		{Source: "src", Name: "tasks", Types: []string{"tasks"}},
		{Source: "src", Name: "locked", Types: []string{"events"}, ReadOnly: true},
		{Source: "src", Name: "events", Types: []string{"events"}},
	}}
	got, err := importCalendar(ds, "")
	if err != nil || got.Name != "events" {
		t.Fatalf("default import calendar = %+v, err=%v", got, err)
	}
	for _, invalid := range []string{"tasks", "locked"} {
		if _, err := importCalendar(ds, invalid); err == nil {
			t.Fatalf("import accepted %s calendar", invalid)
		}
	}
}
