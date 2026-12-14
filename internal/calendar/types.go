package calendar

import (
	"time"

	"github.com/emersion/go-ical"
)

type Event struct {
	UID               string
	Summary           string
	Description       string
	Location          string
	URL               string
	Organizer         string
	Status            string
	RepeatPattern     string
	Attendees         []Attendee
	UserRSVP          string
	Availability      string
	Visibility        string
	Recurrence        *Recurrence
	RecurrenceID      *time.Time
	Alarms            []Alarm
	Start             time.Time
	End               time.Time
	Timezone          string
	TimezoneComponent *ical.Component
	AllDay            bool
	Kind              string
	Recurring         bool
	HasAlarm          bool
	Source            string
	Calendar          string
	CalendarDir       string
	DisplayName       string
	Color             string
	Hidden            bool
	FilePath          string
}

type Attendee struct {
	Name   string
	Email  string
	Status string
	RSVP   bool
	Role   string
}

type Recurrence struct {
	Frequency    string
	Interval     int
	Weekdays     []string
	MonthlyBy    string
	MonthDay     int
	MonthWeekday string
	MonthWeek    int
	Until        *time.Time
	Count        int
}

type Alarm struct {
	Offset time.Duration
	Action string
}

const (
	EventKindBirthday         = "birthday"
	EventKindAnniversary      = "anniversary"
	EventKindDeathAnniversary = "death-anniversary"

	SpecialSourceBirthdays   = "__special__"
	SpecialCalendarBirthdays = "birthdays-anniversaries"

	EventTimezoneUTC      = "UTC"
	EventTimezoneFloating = "FLOATING"
)

type EventUserRole string

const (
	EventUserRoleUnknown   EventUserRole = ""
	EventUserRoleOrganizer EventUserRole = "organizer"
	EventUserRoleAttendee  EventUserRole = "attendee"
	EventUserRoleLocal     EventUserRole = "local"
)

type Todo struct {
	UID         string
	Summary     string
	Description string
	Location    string
	Status      string
	Priority    int
	Start       *time.Time
	Due         *time.Time
	Completed   *time.Time
	Percent     int
	Source      string
	Calendar    string
	CalendarDir string
	DisplayName string
	Color       string
	Hidden      bool
	FilePath    string
}

type Dataset struct {
	Events    []Event
	Todos     []Todo
	Calendars []Calendar
}

type Calendar struct {
	Source      string
	Name        string
	Path        string
	Email       string
	Addresses   []string
	DisplayName string
	Color       string
	Hidden      bool
	ReadOnly    bool
	Types       []string
}

func (c Calendar) Supports(kind string) bool {
	if len(c.Types) == 0 {
		return true
	}
	for _, supported := range c.Types {
		if supported == kind {
			return true
		}
	}
	return false
}

type TodoUpdate struct {
	Summary     *string
	Description *string
	Location    *string
	Status      *string
	Priority    *int
	Completed   **time.Time
	Start       **time.Time
	Due         **time.Time
	Percent     *int
}

type EventUpdate struct {
	Summary           *string
	Description       *string
	Location          *string
	URL               *string
	Organizer         *string
	Attendees         *[]Attendee
	UserRSVP          *string
	Availability      *string
	Visibility        *string
	Recurrence        **Recurrence
	Alarms            *[]Alarm
	Start             *time.Time
	End               *time.Time
	Timezone          *string
	TimezoneComponent *ical.Component
	AllDay            *bool
}

type Contact struct {
	Name  string
	Email string
}

type DeleteRecurringScope string

const (
	DeleteRecurringAll        DeleteRecurringScope = "all"
	DeleteRecurringOccurrence DeleteRecurringScope = "occurrence"
	DeleteRecurringFuture     DeleteRecurringScope = "future"
)

type EditRecurringScope string

const (
	EditRecurringAll        EditRecurringScope = "all"
	EditRecurringOccurrence EditRecurringScope = "occurrence"
	EditRecurringFuture     EditRecurringScope = "future"
)
