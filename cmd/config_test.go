package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hsanson/go-khal/internal/config"
)

func TestSourcesFromVdirsyncerDiscoversConcreteFolders(t *testing.T) {
	root := t.TempDir()
	calRoot := filepath.Join(root, "calendars")
	personalCal := filepath.Join(calRoot, "personal")
	workCal := filepath.Join(calRoot, "work")
	emptyCal := filepath.Join(calRoot, "empty")
	addressBook := filepath.Join(root, "contacts", "personal")

	for _, dir := range []string{personalCal, workCal, emptyCal, addressBook} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(personalCal, "event.ics"), []byte("BEGIN:VCALENDAR\nEND:VCALENDAR\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workCal, "event.ics"), []byte("BEGIN:VCALENDAR\nEND:VCALENDAR\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(addressBook, "person.vcf"), []byte("BEGIN:VCARD\nEND:VCARD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workCal, "displayname"), []byte("Work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workCal, "color"), []byte("#00aa00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emptyCal, "displayname"), []byte("Empty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	configPath := filepath.Join(root, "vdirsyncer.conf")
	configData := `[storage calendars]
type = "filesystem"
path = "` + calRoot + `"
fileext = ".ics"

[storage contacts]
type = "filesystem"
path = "` + filepath.Dir(addressBook) + `"
fileext = ".vcf"
`
	if err := os.WriteFile(configPath, []byte(configData), 0o644); err != nil {
		t.Fatal(err)
	}

	sources, err := sourcesFromVdirsyncer(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(sources), 4; got != want {
		t.Fatalf("source count = %d, want %d: %#v", got, want, sources)
	}

	byPath := map[string][]string{}
	for _, src := range sources {
		byPath[src.Path] = src.Types
	}
	for _, path := range []string{personalCal, workCal, emptyCal} {
		if len(byPath[path]) != 2 || byPath[path][0] != "events" || byPath[path][1] != "tasks" {
			t.Fatalf("missing events and tasks for %s: %#v", path, sources)
		}
	}
	if got := byPath[addressBook]; len(got) != 1 || got[0] != "contacts" {
		t.Fatalf("contacts source missing: %#v", sources)
	}
}

func TestSourcesFromVdirsyncerMergesMixedFolder(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"event.ics", "contact.vcf"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "vdirsyncer.conf")
	body := `[storage events]
type = "filesystem"
path = "` + root + `"
fileext = ".ics"
[storage contacts]
type = "filesystem"
path = "` + root + `"
fileext = ".vcf"
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	sources, err := sourcesFromVdirsyncer(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || !sources[0].Supports("events") || !sources[0].Supports("tasks") || !sources[0].Supports("contacts") {
		t.Fatalf("mixed folder was not merged: %#v", sources)
	}
}

func TestSourcesFromVdirsyncerInfersExtensions(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"event.ics", "contact.vcf"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "vdirsyncer.conf")
	if err := os.WriteFile(path, []byte("[storage local]\ntype = filesystem\npath = "+root+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sources, err := sourcesFromVdirsyncer(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || !sources[0].Supports("events") || !sources[0].Supports("tasks") || !sources[0].Supports("contacts") {
		t.Fatalf("extension inference failed: %#v", sources)
	}
}

func TestFromVdirsyncerDoesNotWriteOnInvalidKhal(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "calendar")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "one.ics"), []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	vdirPath := filepath.Join(root, "vdirsyncer.conf")
	if err := os.WriteFile(vdirPath, []byte("[storage local]\ntype = filesystem\npath = "+folder+"\nfileext = .ics\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldApp, oldShared, oldKhal := cfgPath, calendarsPath, khalPath
	defer func() { cfgPath, calendarsPath, khalPath = oldApp, oldShared, oldKhal }()
	cfgPath = filepath.Join(root, "app.toml")
	calendarsPath = filepath.Join(root, "calendars.toml")
	khalPath = filepath.Join(root, "khal.conf")
	original := []byte("[calendars\n")
	if err := os.WriteFile(khalPath, original, 0o644); err != nil {
		t.Fatal(err)
	}
	command := newConfigFromVdirsyncerCommand()
	if err := command.RunE(command, []string{vdirPath}); err == nil {
		t.Fatal("malformed khal accepted")
	}
	if _, err := os.Stat(calendarsPath); !os.IsNotExist(err) {
		t.Fatalf("wrote shared calendars despite invalid khal: %v", err)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("wrote app config despite invalid khal: %v", err)
	}
	after, err := os.ReadFile(khalPath)
	if err != nil || string(after) != string(original) {
		t.Fatalf("modified khal config: %v", err)
	}
}

func TestUpsertPreservesManualOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mixed")
	cfg := &config.Config{Sources: []config.Source{{
		Path: path, Types: []string{"contacts"}, DisplayName: "Custom", Color: "#123456",
		Email: "owner@example.test", ReadOnly: true,
	}}}
	upsertSource(cfg, config.Source{Path: path, Types: []string{"events", "tasks"}, DisplayName: "Filesystem", Color: "#ffffff"}, true)
	src := cfg.Sources[0]
	if len(cfg.Sources) != 1 || !src.Supports("contacts") || src.Supports("events") || src.Supports("tasks") ||
		src.DisplayName != "Custom" || src.Color != "#123456" || src.Email != "owner@example.test" || !src.ReadOnly {
		t.Fatalf("manual fields lost: %+v", src)
	}
}

func TestAbsolutePathRejectsRelativePath(t *testing.T) {
	if _, err := absolutePath("relative/calendar"); err == nil {
		t.Fatal("expected relative path to fail")
	}
}

func TestFromVdirsyncerPreservesManualTypesAndCreatesApp(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "calendar")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "one.ics"), []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	vdirPath := filepath.Join(root, "vdirsyncer.conf")
	if err := os.WriteFile(vdirPath, []byte("[storage local]\ntype = filesystem\npath = "+folder+"\nfileext = .ics\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldApp, oldShared, oldKhal := cfgPath, calendarsPath, khalPath
	defer func() { cfgPath, calendarsPath, khalPath = oldApp, oldShared, oldKhal }()
	cfgPath, calendarsPath, khalPath = filepath.Join(root, "app.toml"), filepath.Join(root, "calendars.toml"), filepath.Join(root, "khal.conf")
	shared := "[[calendars]]\npath = \"" + folder + "\"\ntype = \"events\"\nname = \"My events\"\nreadonly = true\n"
	if err := os.WriteFile(calendarsPath, []byte(shared), 0o644); err != nil {
		t.Fatal(err)
	}
	command := newConfigFromVdirsyncerCommand()
	if err := command.RunE(command, []string{vdirPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("app config missing: %v", err)
	}
	loaded, err := config.Load(cfgPath, calendarsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Sources) != 1 || !loaded.Sources[0].Supports("events") ||
		loaded.Sources[0].Supports("tasks") || !loaded.Sources[0].ReadOnly ||
		loaded.Sources[0].DisplayName != "My events" {
		t.Fatalf("discovery changed manual overrides: %+v", loaded.Sources)
	}
}
