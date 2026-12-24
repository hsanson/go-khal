package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadMissingFilesAndAppCreation(t *testing.T) {
	root := t.TempDir()
	appPath, sharedPath := filepath.Join(root, "app.toml"), filepath.Join(root, "calendars.toml")
	cfg, err := Load(appPath, sharedPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sources) != 0 || cfg.TimeFormat != "15:04" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if _, err := os.Stat(appPath); !os.IsNotExist(err) {
		t.Fatalf("Load created app config: %v", err)
	}
	if err := EnsureApp(appPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(appPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sharedPath); !os.IsNotExist(err) {
		t.Fatalf("created shared calendars: %v", err)
	}
}

func TestDefaultLoadCreatesOnlyAppConfig(t *testing.T) {
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	if got, want := DefaultCalendarsPath(), filepath.Join(configHome, "go-khal", "calendars.toml"); got != want {
		t.Fatalf("shared calendars path = %q, want %q", got, want)
	}
	cfg, err := Load(DefaultPath(), DefaultCalendarsPath())
	if err != nil || len(cfg.Sources) != 0 {
		t.Fatalf("default config: %+v, %v", cfg, err)
	}
	if _, err := os.Stat(DefaultPath()); err != nil {
		t.Fatalf("app config missing: %v", err)
	}
	if _, err := os.Stat(DefaultCalendarsPath()); !os.IsNotExist(err) {
		t.Fatalf("created shared calendars: %v", err)
	}
}

func TestWorkspaceKeysDefaultsOverridesAndConflicts(t *testing.T) {
	root := t.TempDir()
	appPath, sharedPath := filepath.Join(root, "config.toml"), filepath.Join(root, "calendars.toml")
	if err := EnsureApp(appPath); err != nil {
		t.Fatal(err)
	}
	generated, err := os.ReadFile(appPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[keys]", "[keys.calendar]", "next_week = [\"ctrl+j\", \"down\"]", "today = [\"t\"]",
		"[keys.agenda]", "next_item = [\"j\", \"down\"]", "open_url = [\"o\"]", "copy_url = [\"y\"]",
		"[keys.details]", "[keys.calendars]",
	} {
		if !strings.Contains(string(generated), want) {
			t.Fatalf("generated config missing %q", want)
		}
	}
	if strings.Contains(string(generated), "calendar_next_week =") || strings.Contains(string(generated), "agenda_next_item =") {
		t.Fatalf("generated config still has flat pane action names:\n%s", generated)
	}

	for _, tc := range []struct {
		name, text, errorPart string
	}{
		{"partial override", "[keys]\nnext_pane = [\"z\"]\n[keys.calendar]\nnext_day = []\n[keys.agenda]\nnext_item = [\"i\"]\nopen_url = [\"u\"]\ncopy_url = [\"Y\"]\n[keys.details]\nopen_url = [\"O\"]\n", ""},
		{"shared collision", "[keys]\nnext_pane = [\"j\"]\n", "conflicts"},
		{"pane collision", "[keys.details]\nscroll_down = [\"e\"]\n", "keys.details.scroll_down"},
		{"unknown shared action", "[keys]\nnot_an_action = [\"z\"]\n", "keys.not_an_action: unknown action"},
		{"unknown pane action", "[keys.calendar]\nnot_an_action = [\"z\"]\n", "keys.calendar.not_an_action: unknown action"},
		{"obsolete video shortcut", "[keys.agenda]\nvideo = [\"v\"]\n", "keys.agenda.video: unknown action"},
		{"old flat action", "[keys]\ncalendar_next_day = [\"u\"]\n", "keys.calendar_next_day: unknown action"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(appPath, []byte(tc.text), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(appPath, sharedPath)
			if tc.errorPart != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorPart) {
					t.Fatalf("load error = %v, want %q", err, tc.errorPart)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.KeyBindings("next_pane"); len(got) != 1 || got[0] != "z" {
				t.Fatalf("next pane override = %v", got)
			}
			if got := cfg.KeyBindings("calendar_next_day"); len(got) != 0 {
				t.Fatalf("disabled calendar day binding = %v", got)
			}
			if got := cfg.KeyBindings("agenda_next_item"); len(got) != 1 || got[0] != "i" {
				t.Fatalf("agenda override = %v", got)
			}
			if got := cfg.KeyBindings("agenda_open_url"); len(got) != 1 || got[0] != "u" {
				t.Fatalf("agenda open override = %v", got)
			}
			if got := cfg.KeyBindings("agenda_copy_url"); len(got) != 1 || got[0] != "Y" {
				t.Fatalf("agenda copy override = %v", got)
			}
			if got := cfg.KeyBindings("details_open_url"); len(got) != 1 || got[0] != "O" {
				t.Fatalf("details open override = %v", got)
			}
			if got := cfg.KeyBindings("details_edit"); len(got) != 1 || got[0] != "e" {
				t.Fatalf("missing details key did not use defaults: %v", got)
			}
			cfg.SidebarWidth = 35
			if err := Save(appPath, sharedPath, cfg); err != nil {
				t.Fatal(err)
			}
			reloaded, err := Load(appPath, sharedPath)
			if err != nil || reloaded.SidebarWidth != 35 || len(reloaded.KeyBindings("calendar_next_day")) != 0 ||
				len(reloaded.KeyBindings("next_pane")) != 1 || reloaded.KeyBindings("next_pane")[0] != "z" ||
				len(reloaded.KeyBindings("agenda_next_item")) != 1 || reloaded.KeyBindings("agenda_next_item")[0] != "i" ||
				len(reloaded.KeyBindings("agenda_open_url")) != 1 || reloaded.KeyBindings("agenda_open_url")[0] != "u" ||
				len(reloaded.KeyBindings("agenda_copy_url")) != 1 || reloaded.KeyBindings("agenda_copy_url")[0] != "Y" ||
				len(reloaded.KeyBindings("details_open_url")) != 1 || reloaded.KeyBindings("details_open_url")[0] != "O" {
				t.Fatalf("saved overrides lost: cfg=%+v err=%v", reloaded, err)
			}
		})
	}
}

func TestLoadRejectsDuplicatePaths(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "mixed")
	sharedPath := filepath.Join(root, "calendars.toml")
	body := "[[calendars]]\npath = " + strconvQuote(path) + "\ntype = \"contacts\"\n" +
		"[[calendars]]\npath = " + strconvQuote(path) + "\ntype = [\"events\", \"tasks\"]\n"
	if err := os.WriteFile(sharedPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(root, "app.toml"), sharedPath); err == nil || !strings.Contains(err.Error(), "duplicate path") {
		t.Fatalf("duplicate collection accepted: %v", err)
	}
}
func TestLoadSharedTypesAndHiddenUI(t *testing.T) {
	root := t.TempDir()
	appPath, sharedPath := filepath.Join(root, "app.toml"), filepath.Join(root, "calendars.toml")
	sourcePath := filepath.Join(root, "data")
	shared := "[[calendars]]\npath = " + strconvQuote(sourcePath) + "\ntype = [\"contacts\", \"events\", \"tasks\"]\ncolor = \"#abcdef\"\n"
	app := "[locale]\nweek_starts_on = \"wednesday\"\n[ui]\nhidden_calendar_paths = [" + strconvQuote(sourcePath) + "]\n"
	if err := os.WriteFile(sharedPath, []byte(shared), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appPath, []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(appPath, sharedPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sources) != 1 || !cfg.Sources[0].Supports("contacts") || !cfg.Sources[0].Supports("events") || !cfg.Sources[0].Supports("tasks") || !cfg.Sources[0].Hidden || cfg.WeekStart() != time.Wednesday {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	cfg.Sources[0].Hidden = false
	if err := Save(appPath, sharedPath, cfg); err != nil {
		t.Fatal(err)
	}
	unchanged, err := os.ReadFile(sharedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != shared {
		t.Fatalf("visibility rewrote shared calendars:\n%s", unchanged)
	}
	reloaded, err := Load(appPath, sharedPath)
	if err != nil || reloaded.Sources[0].Hidden {
		t.Fatalf("hidden path persisted incorrectly: %+v, %v", reloaded, err)
	}
}

func TestSharedSourceValidationAndSave(t *testing.T) {
	root := t.TempDir()
	appPath, sharedPath := filepath.Join(root, "app.toml"), filepath.Join(root, "calendars.toml")
	if err := os.WriteFile(sharedPath, []byte("[[calendars]]\npath = \"relative\"\ntype = \"events\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(appPath, sharedPath); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative path accepted: %v", err)
	}
	cfg := Default()
	cfg.Sources = []Source{{Path: filepath.Join(root, "data"), Types: []string{"events", "tasks"}, Color: "#112233"}}
	if err := Save(appPath, sharedPath, cfg); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(appPath, sharedPath)
	if err != nil || len(reloaded.Sources) != 1 || !reloaded.Sources[0].Supports("tasks") {
		t.Fatalf("round trip: %+v, %v", reloaded, err)
	}
}

func TestMinimapHourDefaultsAndValidation(t *testing.T) {
	cfg := Default()
	cfg.MinimapStartTime = "09:30"
	if _, err := minimapHour(cfg.MinimapStartTime); err == nil {
		t.Fatal("partial hour accepted")
	}
	if start, end := cfg.MinimapHours(); start != 8 || end != 18 {
		t.Fatalf("fallback = %d-%d", start, end)
	}
}

func TestKhalWriterPreservesUnrelatedAndMixedCalendars(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "khal")
	calendarPath := filepath.Join(root, "mixed")
	original := "# keep this comment\n[calendars]\n[[unmatched]]\npath = /elsewhere\nfuture_key = yes\n\n[default]\ndefault_calendar = unmatched\n\n[go-khal]\nold_setting = discard\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	cfg.Sources = []Source{{Path: calendarPath, Types: []string{"contacts", "events", "tasks"}}}
	data, err := RenderKhal(path, cfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, expected := range []string{"# keep this comment", "[[unmatched]]", "future_key = yes", "[default]\ndefault_calendar = unmatched", "type = calendar", "type = birthdays"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q:\n%s", expected, text)
		}
	}
	if strings.Contains(text, "[go-khal]") || strings.Count(text, "path = "+strconvQuote(calendarPath)) != 2 {
		t.Fatalf("unexpected khal output:\n%s", text)
	}
	if err := WriteKhal(path, data); err != nil {
		t.Fatal(err)
	}
	repeated, err := RenderKhal(path, cfg)
	if err != nil || string(repeated) != text {
		t.Fatalf("writer not idempotent: %v\n%s", err, repeated)
	}
}

func TestKhalWriterRejectsMalformedBeforeWrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "khal")
	original := []byte("[calendars\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	cfg.Sources = []Source{{Path: filepath.Join(root, "events"), Types: []string{"events"}}}
	if _, err := RenderKhal(path, cfg); err == nil {
		t.Fatal("malformed khal accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(original) {
		t.Fatalf("malformed khal rewritten: %v", err)
	}
}

func strconvQuote(value string) string { return `"` + value + `"` }
