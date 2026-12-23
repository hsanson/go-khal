# go-khal

`go-khal` is a terminal calendar and task manager inspired by
[pimutils/khal](https://github.com/pimutils/khal). It reads calendars and todos
from local vdir directories (for example, synced by
[vdirsyncer](https://github.com/pimutils/vdirsyncer)) and renders an interactive
agenda with calendar visibility controls, event details, and task management.

## Status

Use `go-khal` at your own risk, especially when editing or deleting events and
tasks. These operations write directly to local `.ics` files and bugs may result
in data loss. Keep backups or use versioned/synced calendar directories before
trying destructive operations. I use it personally with Radicale and Google calendars
without issues but cannot guarantee there won't be issues with other calendars.

## Features

- Keyboard- and mouse-driven terminal calendar.
- Detects Google Meet, Microsoft Teams, and Zoom links in events descriptions, location, and URL fields and displays "Join call" and "Copy" controls.
- Event Location and URL fields containing web links provide "Open" and "Copy" controls.
- In Agenda or Details, `o` opens and `y` copies a selected event URL; when multiple distinct links are available, use `j`/`k` to choose, Enter to act, and Esc/`q` to cancel.
- Clickable calendar minimap with a weekly overview.
- Separate agenda and task modes.
- Event attendees auto-completion from VCARD contacts.
- Birthday, death-anniversary, and other anniversary events from vCard contacts.
- Per-calendar metadata (display name, color) including discovery from `displayname`/`color` files
- Per-calendar show/hide controls to include/exclude all events and todos
- Optional Nerd Font glyphs for the richest terminal rendering
- Omarchy themes synchronization via theme templates.

## Installation

Requirements:

- Local vdir calendar/task/contact data, commonly synced by
  [vdirsyncer](https://github.com/pimutils/vdirsyncer)
- A terminal that supports color and alternate screen applications
- A Nerd Font-compatible terminal font is recommended
- `$EDITOR` or `$VISUAL` is used for description editing with `ctrl+e`; if neither is set, `nano` is used

### Install From Release Binaries

Download the archive for your platform from the [GitHub releases page](https://github.com/hsanson/go-khal/releases).

Release artifacts are named by version, OS, and CPU architecture, for example
`go-khal_v0.9.0_linux_amd64.tar.gz`, `go-khal_v0.9.0_darwin_arm64.tar.gz`, and
`go-khal_v0.9.0_windows_amd64.zip`.

Linux x86_64 example:

```bash
export VERSION=0.9.0
curl -LO "https://github.com/hsanson/go-khal/releases/download/v${VERSION}/go-khal_v${VERSION}_linux_amd64.tar.gz"
curl -LO "https://github.com/hsanson/go-khal/releases/download/v${VERSION}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing
tar -xzf "go-khal_v${VERSION}_linux_amd64.tar.gz"
install -m 0755 go-khal ~/.local/bin/go-khal
```

Set `VERSION` to the release you want. Release pages include checksums in
`SHA256SUMS` for verification.

### Install From Source

Source installs require Go 1.24.2 or newer.

```bash
go install github.com/hsanson/go-khal@latest
```

Make sure `$GOPATH/bin` is in your `PATH`.

Print the application and build toolchain versions:

```bash
go-khal version
```

## Launch

Launch the interactive calendar:

```bash
go-khal
```

Open directly in task mode:

```bash
go-khal todo
```

Create a task directly in the same editor used by the interactive calendar:

```bash
go-khal todo new
```

## Configuration

### Base Configuration

go-khal reads `${XDG_CONFIG_HOME:-$HOME/.config}/go-khal/config.toml` for
locale and UI settings. It creates this file on first use if it does not exist.

```toml
[locale]
week_starts_on = "monday"
time_format = "15:04"
date_format = "2006-01-02"
long_date_format = "2006-01-02"
date_time_format = "2006-01-02 15:04"
long_date_time_format = "2006-01-02 15:04"

[ui]
default_view = "agenda"
sidebar_width = 30
minimap_start_time = "08:00"
minimap_end_time = "18:00"
recurrence_lookback_months = 12
recurrence_lookahead_months = 24
hidden_calendar_paths = []

[keys]
previous_pane = ["h", "shift+tab"]
next_pane = ["l", "tab"]

[keys.calendar]
next_day = ["j", "right"]
next_week = ["ctrl+j", "down"]

[keys.agenda]
next_item = ["j", "down"]
next_week = ["ctrl+j"]

[keys.details]
back = ["enter", " "]

[keys.calendars]
toggle = [" ", "enter"]
```

The generated `config.toml` lists shared workspace shortcuts in `[keys]` and
pane-specific shortcuts in `[keys.calendar]`, `[keys.agenda]`, `[keys.details]`,
and `[keys.calendars]`. The example above shows a subset; omitted actions keep
their defaults. A configured action replaces all its default keys. Use Bubble
Tea key names (`" "` means Space); conflicting bindings in one pane are
rejected. Editor and dialog shortcuts are unchanged. The help overlay (`?`)
shows bindings for the focused pane, while the footer shows its most-used
actions.

The locale formats use Go time layouts. The shared collections file is
`${XDG_CONFIG_HOME:-$HOME/.config}/go-khal/calendars.toml`; override it with
`--calendars PATH`. If it does not exist, the app starts with no collections.

### Collections Configuration

go-khal reads `${XDG_CONFIG_HOME:-$HOME/.config}/go-khal/calendars.toml` to get
calendar collections.

```toml
[[calendars]]
path = "/home/user/.local/share/calendars/personal"
type = ["events", "tasks"]
name = "Personal"
color = "#4caf50"
readonly = false
addresses = ["user@example.com"]

[[calendars]]
path = "/home/user/.local/share/contacts/personal"
type = "contacts"
```

- `path`: Required absolute path of the calendar storage.
- `type`: Required string or array of strings with values `"contacts"`,
`"events"`, or `"tasks"`.
  - `contacts`: VCARD files contain contacts used to display birthdays and
    anniversaries.
  - `events`: Calendar files contain VEVENT entries. Used to display and manage
    calendar events.
  - `tasks`: Calendar files contain VTODO entries. Used to display and manage tasks.
- `name`: Optional calendar name shown in the UI. If not present uses calendar
  metadata from the server.
- `color`: Optional calendar color shown in the UI. If not present uses calendar
  metadata from the server.
- `readonly`: Marks the calendar as readonly.

Readonly calendars are not selectable when creating, editing, moving, or copying
events and tasks. Calendars without the matching `events` or `tasks` type are
also excluded from the corresponding selector.

For example, Google calendars do not support VTODOs. Set `type = "events"` to
prevent creating tasks there.

### Vdirsyncer Import

The easiest way to create `calendars.toml` configuration is to import the
calendars from vdirsyncer configuration:

```bash
go-khal config from-vdirsyncer
```

This command creates or updates the calendars.toml configuration from vdirsyncer
configuration.

If no collections are found, nothing is written. Supply a vdirsyncer config path
as an optional argument:

```bash
go-khal config from-vdirsyncer /path/to/vdirsyncer/config
```

You can also add a collection manually:

```bash
go-khal config add-source --path /path/to/vdir/calendar --type events,tasks --display-name Personal --color '#4caf50'
go-khal config add-source --path /path/to/vdir/addressbook --type contacts --display-name Contacts
```

Inspect collections and set persistent calendar visibility:

```bash
go-khal config list-sources
go-khal config list-calendars
go-khal config hide-calendar --path /path/to/vdir/calendar
go-khal config show-calendar --path /path/to/vdir/calendar
```

### Theme Configuration

The UI theme syncs with Omarchy currently selected theme. If you prefer to
create your own theme then copy the Omarchy generated theme and modify it to
your taste:

```sh
mkdir -p ~/.config/go-khal/theme.toml
cp ~/.local/state/omarchy/current/theme/go-khal.toml ~/.config/go-khal/theme.toml
```

The `~/.config/go-khal/theme.toml` takes precedence over the Omarchy generated
one. If Omarchy generated theme file does not exist refresh the theme so Omarchy
generates it:

```sh
omarchy theme refresh
```

## Integrations

### Plain Text

`go-khal agenda` writes one upcoming event per line for status bars, scripts,
and other tools that consume plain text. Pass an optional positive `COUNT` to
limit the number of events. Use `--max-length` to limit each line's width or
`--birthdays` to show birthdays, death anniversaries, and other anniversaries
instead of regular events.

```bash
go-khal agenda
go-khal agenda 1
go-khal agenda 10
go-khal agenda --birthdays 10
go-khal agenda 1 --max-length 80
```

### tmux

Add the next event to the right side of the tmux status bar:

```tmux
set-option -ag status-right ' #(go-khal agenda 1 --max-length 80)'
```

### Lualine

Add a cached custom component to
[Lualine](https://github.com/nvim-lualine/lualine.nvim). This example retains
the default filename component and refreshes the next event at most once per
minute:

```lua
local next_event = ""
local refresh_after = 0

local function go_khal_agenda()
  local now = os.time()
  if now < refresh_after then
    return next_event
  end
  refresh_after = now + 60

  local ok, lines = pcall(vim.fn.systemlist, {
    "go-khal",
    "agenda",
    "1",
    "--max-length",
    "80",
  })
  next_event = ok and vim.v.shell_error == 0
      and vim.trim(lines[1] or "")
    or ""
  return next_event
end

require("lualine").setup({
  sections = {
    lualine_c = { "filename", go_khal_agenda },
  },
})
```

### NeoMutt

`go-khal import` reads iCalendar data from stdin and imports it
non-interactively:

```bash
go-khal import < invite.ics
go-khal import -a work < invite.ics
```

In NeoMutt, pipe the selected attachment to the same commands:

```text
<pipe-entry>go-khal import<enter>
<pipe-entry>go-khal import -a work<enter>
```

Without `-a`, new event UIDs are added to the first configured calendar.
Existing UIDs are updated in their current calendars.

### mailcap

Import a calendar file through a mailcap entry:

```mailcap
text/calendar; go-khal import "%s"; needsterminal
```

A file containing multiple events is imported non-interactively. For a
single-event file, go-khal opens a prefilled create form, or a prefilled edit
form when that UID already exists. The `needsterminal` flag lets NeoMutt run
that interactive form correctly. Do not use `copiousoutput`: it is intended
for commands whose text output should be displayed in NeoMutt's pager.

### Omarchy Calendar

Omarchy Calendar looks for an executable named `khal`. If the original khal is
not installed, link go-khal under that name:

```bash
mkdir -p ~/.local/bin
ln -s "$(command -v go-khal)" ~/.local/bin/khal
```

`config from-vdirsyncer` creates or updates `~/.config/khal/config` without
go-khal-specific settings; go-khal itself reads TOML instead.

The command also updates `${XDG_CONFIG_HOME:-$HOME/.config}/go-khal/config.toml`
and `${XDG_CONFIG_HOME:-$HOME/.config}/go-khal/calendars.toml`. It preserves
manual collection settings and unmatched khal entries.

Ensure `~/.local/bin` is in the environment inherited by Quickshell. The
`printformats` and JSON `list` commands implement only the argument forms used
by [omarchy-calendar](https://github.com/derekross/omarchy-calendar), not the
complete khal CLI.

## Screenshots

### Agenda with weekly minimap

![Four-pane agenda with Personal, Work, and Birthdays calendars and a weekly minimap](img/agenda-minimap.png)

### Todo view

![Four-pane todo view with tasks from Personal and Work calendars](img/todo-view.png)

### Event editor

![Event edit form](img/event-edit.png)

### Task editor

![Task edit form](img/task-edit.png)

