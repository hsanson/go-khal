package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestListCommandEmitsOmarchyJSONForRequestedRange(t *testing.T) {
	root := t.TempDir()
	calendarPath := filepath.Join(root, "personal")
	if err := os.Mkdir(calendarPath, 0o755); err != nil {
		t.Fatal(err)
	}
	ics := `BEGIN:VCALENDAR
VERSION:2.0
BEGIN:VEVENT
UID:daily@example.test
DTSTART:20350101T100000
DTEND:20350101T110000
RRULE:FREQ=DAILY;COUNT=2
SUMMARY:Daily meeting
STATUS:TENTATIVE
END:VEVENT
BEGIN:VEVENT
UID:holiday@example.test
DTSTART;VALUE=DATE:20350101
DTEND;VALUE=DATE:20350102
SUMMARY:Holiday
END:VEVENT
END:VCALENDAR
`
	if err := os.WriteFile(filepath.Join(calendarPath, "events.ics"), []byte(ics), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(root, "config.toml")
	calendarsFile := filepath.Join(root, "calendars.toml")
	if err := os.WriteFile(configPath, []byte("[locale]\ntime_format = \"15:04\"\nlong_date_format = \"2006-01-02\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calendarsBody := "[[calendars]]\npath = " + strconv.Quote(calendarPath) + "\ntype = [\"events\", \"tasks\"]\ncolor = \"#123456\"\n"
	if err := os.WriteFile(calendarsFile, []byte(calendarsBody), 0o644); err != nil {
		t.Fatal(err)
	}
	oldConfigPath, oldCalendarsPath := cfgPath, calendarsPath
	cfgPath, calendarsPath = configPath, calendarsFile
	t.Cleanup(func() { cfgPath, calendarsPath = oldConfigPath, oldCalendarsPath })

	args := make([]string, 0, len(omarchyJSONFields)*2+3)
	for _, field := range omarchyJSONFields {
		args = append(args, "--json", field)
	}
	args = append(args, "--day-format=", "2035-01-01", "2d")
	command := newListCommand()
	var stdout bytes.Buffer
	command.SetOut(&stdout)
	command.SetArgs(args)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}

	var rows []khalJSONEvent
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("decode list output: %v\n%s", err, stdout.String())
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %s", len(rows), stdout.String())
	}
	var holiday, recurring *khalJSONEvent
	for index := range rows {
		switch rows[index].UID {
		case "holiday@example.test":
			holiday = &rows[index]
		case "daily@example.test":
			recurring = &rows[index]
		}
	}
	if holiday == nil || holiday.AllDay != "True" || holiday.EndDateLong != "2035-01-01" || holiday.EndTime != "" {
		t.Fatalf("all-day output is not khal-compatible: %+v", holiday)
	}
	if recurring == nil || recurring.Status != "TENTATIVE" || recurring.RepeatPattern != "FREQ=DAILY;COUNT=2" {
		t.Fatalf("recurring output lost status/RRULE: %+v", recurring)
	}
}

func TestPrintFormatsUsesGoLocaleLayouts(t *testing.T) {
	root := t.TempDir()

	configPath := filepath.Join(root, "config.toml")
	body := `[locale]
long_date_time_format = "2006-01-02 03:04 PM"
date_time_format = "2006-01-02 15:04"
long_date_format = "2006-01-02"
date_format = "02/01/2006"
time_format = "03:04 PM"
`
	if err := os.WriteFile(configPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	oldConfigPath, oldCalendarsPath := cfgPath, calendarsPath
	cfgPath, calendarsPath = configPath, filepath.Join(root, "missing-calendars.toml")
	t.Cleanup(func() { cfgPath, calendarsPath = oldConfigPath, oldCalendarsPath })
	command := newPrintFormatsCommand()
	var stdout bytes.Buffer
	command.SetOut(&stdout)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"longdatetimeformat: 2013-12-21 09:45 PM",
		"datetimeformat: 2013-12-21 21:45",
		"longdateformat: 2013-12-21",
		"dateformat: 21/12/2013",
		"timeformat: 09:45 PM",
		"",
	}, "\n")
	if stdout.String() != want {
		t.Fatalf("printformats output:\n%s\nwant:\n%s", stdout.String(), want)
	}
}

func TestVersionCommand(t *testing.T) {
	oldVersion := version
	version = "v1.2.3"
	t.Cleanup(func() { version = oldVersion })

	command := newVersionCommand()
	var stdout bytes.Buffer
	command.SetOut(&stdout)
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	want := "go-khal v1.2.3 (" + runtime.Version() + ")\n"
	if stdout.String() != want {
		t.Fatalf("version output = %q, want %q", stdout.String(), want)
	}
}
