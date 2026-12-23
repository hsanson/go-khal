package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Source struct {
	Name        string
	Path        string
	Types       []string
	DisplayName string
	Color       string
	Email       string
	Addresses   []string
	Hidden      bool
	ReadOnly    bool
	Discovered  bool
}

func (s Source) Supports(kind string) bool {
	for _, typ := range s.Types {
		if typ == kind {
			return true
		}
	}
	return false
}

type Config struct {
	Sources                   []Source
	DefaultView               string
	WeekStartsOn              string
	TimeFormat                string
	DateFormat                string
	LongDateFormat            string
	DateTimeFormat            string
	LongDateTimeFormat        string
	SidebarWidth              int
	MinimapStartTime          string
	MinimapEndTime            string
	RecurrenceLookbackMonths  int
	RecurrenceLookaheadMonths int
	Keys                      map[string][]string

	originalSources []Source
	originalApp     appFile
	appExists       bool
	sharedExists    bool
}

type appFile struct {
	Locale struct {
		WeekStartsOn       string `toml:"week_starts_on"`
		TimeFormat         string `toml:"time_format"`
		DateFormat         string `toml:"date_format"`
		LongDateFormat     string `toml:"long_date_format"`
		DateTimeFormat     string `toml:"date_time_format"`
		LongDateTimeFormat string `toml:"long_date_time_format"`
	} `toml:"locale"`
	UI struct {
		DefaultView               string   `toml:"default_view"`
		SidebarWidth              int      `toml:"sidebar_width"`
		MinimapStartTime          string   `toml:"minimap_start_time"`
		MinimapEndTime            string   `toml:"minimap_end_time"`
		RecurrenceLookbackMonths  int      `toml:"recurrence_lookback_months"`
		RecurrenceLookaheadMonths int      `toml:"recurrence_lookahead_months"`
		HiddenCalendarPaths       []string `toml:"hidden_calendar_paths"`
	} `toml:"ui"`
	Keys keysFile `toml:"keys"`
}

type sharedFile struct {
	Calendars []struct {
		Name      string      `toml:"name"`
		Path      string      `toml:"path"`
		Type      interface{} `toml:"type"`
		Color     string      `toml:"color"`
		Addresses []string    `toml:"addresses"`
		ReadOnly  bool        `toml:"readonly"`
	} `toml:"calendars"`
}

func configHome() string {
	if home := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); home != "" {
		return home
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".config"
	}
	return filepath.Join(home, ".config")
}

func DefaultPath() string          { return filepath.Join(configHome(), "go-khal", "config.toml") }
func DefaultCalendarsPath() string { return filepath.Join(configHome(), "go-khal", "calendars.toml") }

func defaultConfig() *Config {
	return &Config{
		DefaultView: "agenda", WeekStartsOn: "monday", TimeFormat: "15:04",
		DateFormat: "2006-01-02", LongDateFormat: "2006-01-02",
		DateTimeFormat: "2006-01-02 15:04", LongDateTimeFormat: "2006-01-02 15:04",
		SidebarWidth: 30, MinimapStartTime: "08:00", MinimapEndTime: "18:00",
		RecurrenceLookbackMonths: 12, RecurrenceLookaheadMonths: 24,
		Keys: defaultKeyBindings(),
	}
}

func Default() *Config { return defaultConfig() }

func Load(appPath, calendarsPath string) (*Config, error) {
	return load(appPath, calendarsPath, true)
}

func load(appPath, calendarsPath string, createApp bool) (*Config, error) {
	cfg := defaultConfig()
	if createApp && filepath.Clean(appPath) == filepath.Clean(DefaultPath()) {
		if err := EnsureApp(appPath); err != nil {
			return nil, err
		}
	}
	var app appFile
	if metadata, err := toml.DecodeFile(appPath, &app); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read app config %s: %w", appPath, err)
		}
	} else {
		cfg.appExists = true
		for _, key := range metadata.Undecoded() {
			if len(key) > 0 && key[0] == "keys" {
				return nil, fmt.Errorf("%s: unknown action", strings.Join(key, "."))
			}
		}
	}
	cfg.applyApp(app)
	var shared sharedFile
	if _, err := toml.DecodeFile(calendarsPath, &shared); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read calendars %s: %w", calendarsPath, err)
		}
	} else {
		cfg.sharedExists = true
	}
	seen := make(map[string]bool, len(shared.Calendars))
	for i, entry := range shared.Calendars {
		clean := filepath.Clean(entry.Path)
		if seen[clean] {
			return nil, fmt.Errorf("calendar %d: duplicate path %s", i+1, clean)
		}
		seen[clean] = true
		source := Source{Name: entry.Name, Path: entry.Path, DisplayName: entry.Name,
			Color: entry.Color, Addresses: entry.Addresses, ReadOnly: entry.ReadOnly}
		switch types := entry.Type.(type) {
		case string:
			source.Types = []string{types}
		case []interface{}:
			for _, value := range types {
				typ, ok := value.(string)
				if !ok {
					return nil, fmt.Errorf("calendar %d type must contain strings", i+1)
				}
				source.Types = append(source.Types, typ)
			}
		default:
			return nil, fmt.Errorf("calendar %d type must be a string or array of strings", i+1)
		}
		cfg.Sources = append(cfg.Sources, source)
	}
	if err := normalize(cfg); err != nil {
		return nil, err
	}
	cfg.originalSources = cloneSources(cfg.Sources)
	for i := range cfg.Sources {
		for _, path := range app.UI.HiddenCalendarPaths {
			if cfg.Sources[i].Path == filepath.Clean(path) {
				cfg.Sources[i].Hidden = true
			}
		}
	}
	cfg.originalApp = cfg.appValue()
	return cfg, nil
}

func LoadOrDefault(appPath, calendarsPath string) (*Config, error) {
	return load(appPath, calendarsPath, false)
}

func (cfg *Config) applyApp(app appFile) {
	for _, entry := range []struct {
		action   string
		bindings []string
	}{
		{"quit", app.Keys.Quit}, {"help", app.Keys.Help},
		{"previous_pane", app.Keys.PreviousPane}, {"next_pane", app.Keys.NextPane},
	} {
		if entry.bindings != nil {
			cfg.Keys[entry.action] = append([]string{}, entry.bindings...)
		}
	}
	for _, table := range app.Keys.tables() {
		for action, bindings := range table.bindings {
			cfg.Keys[table.pane+"_"+action] = append([]string{}, bindings...)
		}
	}
	if app.Locale.WeekStartsOn != "" {
		cfg.WeekStartsOn = app.Locale.WeekStartsOn
	}
	if app.Locale.TimeFormat != "" {
		cfg.TimeFormat = app.Locale.TimeFormat
	}
	if app.Locale.DateFormat != "" {
		cfg.DateFormat = app.Locale.DateFormat
	}
	if app.Locale.LongDateFormat != "" {
		cfg.LongDateFormat = app.Locale.LongDateFormat
	}
	if app.Locale.DateTimeFormat != "" {
		cfg.DateTimeFormat = app.Locale.DateTimeFormat
	}
	if app.Locale.LongDateTimeFormat != "" {
		cfg.LongDateTimeFormat = app.Locale.LongDateTimeFormat
	}
	if app.UI.DefaultView != "" {
		cfg.DefaultView = app.UI.DefaultView
	}
	if app.UI.SidebarWidth > 0 {
		cfg.SidebarWidth = app.UI.SidebarWidth
	}
	if app.UI.MinimapStartTime != "" {
		cfg.MinimapStartTime = app.UI.MinimapStartTime
	}
	if app.UI.MinimapEndTime != "" {
		cfg.MinimapEndTime = app.UI.MinimapEndTime
	}
	if app.UI.RecurrenceLookbackMonths > 0 {
		cfg.RecurrenceLookbackMonths = app.UI.RecurrenceLookbackMonths
	}
	if app.UI.RecurrenceLookaheadMonths > 0 {
		cfg.RecurrenceLookaheadMonths = app.UI.RecurrenceLookaheadMonths
	}
}

func normalize(cfg *Config) error {
	if err := cfg.validateKeys(); err != nil {
		return err
	}
	start, err := minimapHour(cfg.MinimapStartTime)
	if err != nil {
		return fmt.Errorf("minimap_start_time: %w", err)
	}
	end, err := minimapHour(cfg.MinimapEndTime)
	if err != nil {
		return fmt.Errorf("minimap_end_time: %w", err)
	}
	if end < start {
		return errors.New("minimap_end_time must not be before minimap_start_time")
	}
	for i := range cfg.Sources {
		src := &cfg.Sources[i]
		if !filepath.IsAbs(src.Path) {
			return fmt.Errorf("source %d path must be absolute: %s", i+1, src.Path)
		}
		src.Path = filepath.Clean(src.Path)
		if len(src.Types) == 0 {
			return fmt.Errorf("source %d type is required", i+1)
		}
		seen := make(map[string]bool, len(src.Types))
		var types []string
		for _, typ := range src.Types {
			typ = strings.ToLower(strings.TrimSpace(typ))
			if typ != "contacts" && typ != "events" && typ != "tasks" {
				return fmt.Errorf("source %d unsupported type %q", i+1, typ)
			}
			if !seen[typ] {
				types = append(types, typ)
				seen[typ] = true
			}
		}
		src.Types = types
		if len(src.Addresses) == 0 && src.Email != "" {
			src.Addresses = []string{src.Email}
		}
		if src.Email == "" && len(src.Addresses) > 0 {
			src.Email = src.Addresses[0]
		}
	}
	return nil
}

func cloneSources(sources []Source) []Source {
	out := make([]Source, len(sources))
	copy(out, sources)
	for i := range out {
		out[i].Types = append([]string(nil), sources[i].Types...)
		out[i].Addresses = append([]string(nil), sources[i].Addresses...)
	}
	return out
}

func (cfg *Config) appValue() appFile {
	var app appFile
	app.Keys = keysFile{
		Quit:         append([]string{}, cfg.KeyBindings("quit")...),
		Help:         append([]string{}, cfg.KeyBindings("help")...),
		PreviousPane: append([]string{}, cfg.KeyBindings("previous_pane")...),
		NextPane:     append([]string{}, cfg.KeyBindings("next_pane")...),
		Calendar:     make(map[string][]string),
		Agenda:       make(map[string][]string),
		Details:      make(map[string][]string),
		Calendars:    make(map[string][]string),
	}
	for _, table := range app.Keys.tables() {
		prefix := table.pane + "_"
		for action := range defaultKeys {
			if strings.HasPrefix(action, prefix) {
				table.bindings[strings.TrimPrefix(action, prefix)] = append([]string{}, cfg.KeyBindings(action)...)
			}
		}
	}
	app.Locale.WeekStartsOn = cfg.WeekStartsOn
	app.Locale.TimeFormat = cfg.TimeFormat
	app.Locale.DateFormat = cfg.DateFormat
	app.Locale.LongDateFormat = cfg.LongDateFormat
	app.Locale.DateTimeFormat = cfg.DateTimeFormat
	app.Locale.LongDateTimeFormat = cfg.LongDateTimeFormat
	app.UI.DefaultView = cfg.DefaultView
	app.UI.SidebarWidth = cfg.SidebarWidth
	app.UI.MinimapStartTime = cfg.MinimapStartTime
	app.UI.MinimapEndTime = cfg.MinimapEndTime
	app.UI.RecurrenceLookbackMonths = cfg.RecurrenceLookbackMonths
	app.UI.RecurrenceLookaheadMonths = cfg.RecurrenceLookaheadMonths
	for _, src := range cfg.Sources {
		if src.Hidden {
			app.UI.HiddenCalendarPaths = append(app.UI.HiddenCalendarPaths, src.Path)
		}
	}
	sort.Strings(app.UI.HiddenCalendarPaths)
	return app
}

func Save(appPath, calendarsPath string, cfg *Config) error {
	if cfg == nil {
		return errors.New("nil config")
	}
	if err := normalize(cfg); err != nil {
		return err
	}
	app := cfg.appValue()
	changedSources := cloneSources(cfg.Sources)
	for i := range changedSources {
		changedSources[i].Hidden = false
	}
	originalSources := cloneSources(cfg.originalSources)
	for i := range originalSources {
		originalSources[i].Hidden = false
	}
	if !reflect.DeepEqual(changedSources, originalSources) {
		var text strings.Builder
		for _, src := range cfg.Sources {
			fmt.Fprintln(&text, "[[calendars]]")
			fmt.Fprintf(&text, "path = %q\n", src.Path)
			if name := src.DisplayName; name != "" {
				fmt.Fprintf(&text, "name = %q\n", name)
			} else if src.Name != "" {
				fmt.Fprintf(&text, "name = %q\n", src.Name)
			}
			if len(src.Types) == 1 {
				fmt.Fprintf(&text, "type = %q\n", src.Types[0])
			} else {
				fmt.Fprint(&text, "type = [")
				for i, typ := range src.Types {
					if i > 0 {
						fmt.Fprint(&text, ", ")
					}
					fmt.Fprintf(&text, "%q", typ)
				}
				fmt.Fprintln(&text, "]")
			}
			if src.Color != "" {
				fmt.Fprintf(&text, "color = %q\n", src.Color)
			}
			if len(src.Addresses) > 0 {
				fmt.Fprint(&text, "addresses = [")
				for i, address := range src.Addresses {
					if i > 0 {
						fmt.Fprint(&text, ", ")
					}
					fmt.Fprintf(&text, "%q", address)
				}
				fmt.Fprintln(&text, "]")
			}
			if src.ReadOnly {
				fmt.Fprintln(&text, "readonly = true")
			}
			fmt.Fprintln(&text)
		}
		if err := writeFileAtomic(calendarsPath, []byte(text.String())); err != nil {
			return err
		}
		cfg.originalSources = cloneSources(cfg.Sources)
		cfg.sharedExists = true
	}
	if !cfg.appExists || !reflect.DeepEqual(app, cfg.originalApp) {
		var text strings.Builder
		if err := toml.NewEncoder(&text).Encode(app); err != nil {
			return fmt.Errorf("encode app config: %w", err)
		}
		if err := writeFileAtomic(appPath, []byte(text.String())); err != nil {
			return err
		}
		cfg.originalApp = app
		cfg.appExists = true
	}
	return nil
}

func EnsureApp(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var text strings.Builder
	if err := toml.NewEncoder(&text).Encode(defaultConfig().appValue()); err != nil {
		return err
	}
	return writeFileAtomic(path, []byte(text.String()))
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".go-khal-config-*")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	name := file.Name()
	defer func() { _ = os.Remove(name) }()
	if err := file.Chmod(0o644); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func (c *Config) WeekStart() time.Weekday {
	if c == nil {
		return time.Monday
	}
	switch strings.ToLower(strings.TrimSpace(c.WeekStartsOn)) {
	case "sunday":
		return time.Sunday
	case "tuesday":
		return time.Tuesday
	case "wednesday":
		return time.Wednesday
	case "thursday":
		return time.Thursday
	case "friday":
		return time.Friday
	case "saturday":
		return time.Saturday
	default:
		return time.Monday
	}
}

func (c *Config) MinimapHours() (int, int) {
	if c == nil {
		return 8, 18
	}
	start, startErr := minimapHour(c.MinimapStartTime)
	end, endErr := minimapHour(c.MinimapEndTime)
	if startErr != nil || endErr != nil || end < start {
		return 8, 18
	}
	return start, end
}

func minimapHour(value string) (int, error) {
	parsed, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil || parsed.Minute() != 0 {
		return 0, errors.New("must be a whole hour in HH:00 format")
	}
	return parsed.Hour(), nil
}

func (c *Config) SourceByName(name string) *Source {
	if c == nil {
		return nil
	}
	for i := range c.Sources {
		if c.Sources[i].Path == name || filepath.Base(c.Sources[i].Path) == name {
			return &c.Sources[i]
		}
	}
	return nil
}
