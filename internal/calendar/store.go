package calendar

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-vcard"
	"github.com/hsanson/go-khal/internal/config"
	"github.com/teambition/rrule-go"
)

const propGoKhalRSVP = "X-GO-KHAL-RSVP"

type calendarSource struct {
	sourceName        string
	calendar          Calendar
	location          *time.Location
	timezone          string
	timezoneComponent *ical.Component
}

type Store struct {
	config     *config.Config
	rangeStart *time.Time
	rangeEnd   *time.Time
}

func NewStore(cfg *config.Config) *Store {
	return &Store{config: cfg}
}

func (s *Store) LoadRange(start, end time.Time) (Dataset, error) {
	if !end.After(start) {
		return Dataset{}, errors.New("range end must be after start")
	}
	scoped := *s
	scoped.rangeStart = &start
	scoped.rangeEnd = &end
	return scoped.Load()
}

// ParseEvents decodes the distinct VEVENT masters in an iCalendar stream.
// Recurrence overrides are not returned as separate events.
func ParseEvents(r io.Reader) ([]Event, error) {
	dec := ical.NewDecoder(r)
	var components []*ical.Component
	for {
		cal, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode iCalendar data: %w", err)
		}
		components = append(components, cal.Children...)
	}
	zones := embeddedTimezones(components, timezoneHorizon(components, nil))
	masters := make([]*ical.Component, 0, len(components))
	seen := map[string]bool{}
	for _, comp := range components {
		if comp == nil || comp.Name != ical.CompEvent {
			continue
		}
		uid, _ := comp.Props.Text(ical.PropUID)
		if strings.TrimSpace(uid) == "" || comp.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		if !seen[uid] {
			masters = append(masters, comp)
			seen[uid] = true
		}
	}
	parser := NewStore(config.Default())
	events := make([]Event, 0, len(masters))
	for _, comp := range masters {
		uid, _ := comp.Props.Text(ical.PropUID)
		clean, src, err := customEventSource(comp, calendarSource{location: time.Local}, zones)
		if err != nil {
			return nil, fmt.Errorf("event %q: %w", uid, err)
		}
		parsed := parser.componentToEvents(clean, src, "", nil, true)
		if len(parsed) > 0 {
			events = append(events, parsed[0])
		}
	}
	if len(events) == 0 {
		return nil, errors.New("iCalendar data contains no events")
	}
	return events, nil
}

func (s *Store) Load() (Dataset, error) {
	if s.config == nil {
		return Dataset{}, errors.New("missing config")
	}

	var out Dataset
	birthdayEvents := make([]Event, 0, 64)
	hasAddressBook := false
	for _, src := range s.config.Sources {
		if src.Path == "" {
			continue
		}
		if src.Supports("events") || src.Supports("tasks") {
			resolved := s.resolveCalendarSource(src)
			out.Calendars = append(out.Calendars, resolved.calendar)
			events, todos, err := s.loadCalendarFolder(resolved)
			if err == nil {
				out.Events = append(out.Events, events...)
				out.Todos = append(out.Todos, todos...)
			}
		}
		if src.Supports("contacts") {
			hasAddressBook = true
			sourceName := sourceID(src)
			events, err := s.loadAddressBook(src.Path, sourceName)
			if err == nil {
				birthdayEvents = append(birthdayEvents, events...)
			}
		}
	}
	if hasAddressBook {
		out.Events = append(out.Events, birthdayEvents...)
		out.Calendars = append(out.Calendars, Calendar{
			Source:      SpecialSourceBirthdays,
			Name:        SpecialCalendarBirthdays,
			Path:        "virtual://birthdays-anniversaries",
			DisplayName: "Birthdays & Aniversaries",
			Color:       "#d49e00",
			Hidden:      false,
		})
	}

	sort.Slice(out.Calendars, func(i, j int) bool {
		if out.Calendars[i].Source == out.Calendars[j].Source {
			return out.Calendars[i].Name < out.Calendars[j].Name
		}
		return out.Calendars[i].Source < out.Calendars[j].Source
	})
	sort.Slice(out.Events, func(i, j int) bool {
		if out.Events[i].Start.Equal(out.Events[j].Start) {
			return out.Events[i].Summary < out.Events[j].Summary
		}
		return out.Events[i].Start.Before(out.Events[j].Start)
	})
	sort.Slice(out.Todos, func(i, j int) bool {
		left := out.Todos[i]
		right := out.Todos[j]
		if left.Due == nil {
			return false
		}
		if right.Due == nil {
			return true
		}
		return left.Due.Before(*right.Due)
	})

	return out, nil
}

func (s *Store) resolveCalendarSource(src config.Source) calendarSource {
	metaDisplay, metaColor := readCalendarMeta(src.Path)
	name := filepath.Base(filepath.Clean(src.Path))
	id := sourceID(src)
	return calendarSource{
		sourceName: id,
		location:   time.Local,
		calendar: Calendar{
			Source:      id,
			Name:        name,
			Path:        src.Path,
			Email:       sourceUserEmail(src),
			Addresses:   append([]string(nil), src.Addresses...),
			Types:       append([]string(nil), src.Types...),
			DisplayName: emptyDefault(src.DisplayName, emptyDefault(metaDisplay, name)),
			Color:       emptyDefault(src.Color, metaColor),
			Hidden:      src.Hidden,
			ReadOnly:    src.ReadOnly,
		},
	}
}

func readCalendarMeta(path string) (displayName string, color string) {
	displayName = readTrimmedFile(filepath.Join(path, "displayname"))
	if displayName == "" {
		displayName = readTrimmedFile(filepath.Join(path, ".displayname"))
	}
	color = readTrimmedFile(filepath.Join(path, "color"))
	if color == "" {
		color = readTrimmedFile(filepath.Join(path, ".color"))
	}
	return displayName, color
}

func readTrimmedFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Store) loadCalendarFolder(src calendarSource) ([]Event, []Todo, error) {
	entries, err := os.ReadDir(src.calendar.Path)
	if err != nil {
		return nil, nil, fmt.Errorf("read calendar %s: %w", src.calendar.Path, err)
	}

	var events []Event
	var todos []Todo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(filepath.Ext(entry.Name())) != ".ics" {
			continue
		}
		fullPath := filepath.Join(src.calendar.Path, entry.Name())
		e, t, err := s.loadICSFile(src, fullPath)
		if err != nil {
			continue
		}
		events = append(events, e...)
		todos = append(todos, t...)
	}
	return events, todos, nil
}

// stripDescriptionAltRep removes unused alternate descriptions only from the
// read-only load path; write paths decode the original file to preserve them.
func stripDescriptionAltRep(raw []byte) []byte {
	var out []byte
	copied := 0
	for start := 0; start < len(raw); {
		end := start
		for {
			next := bytes.IndexByte(raw[end:], '\n')
			if next < 0 {
				end = len(raw)
				break
			}
			end += next + 1
			if end == len(raw) || (raw[end] != ' ' && raw[end] != '\t') {
				break
			}
		}
		// shortcut: folded property names pass through; handle them if they cause slow loads.
		if end-start >= 12 && bytes.EqualFold(raw[start:start+11], []byte("DESCRIPTION")) && raw[start+11] == ';' {
			if line, changed := stripDescriptionLineAltRep(raw[start:end]); changed {
				if out == nil {
					out = make([]byte, 0, len(raw))
				}
				out = append(out, raw[copied:start]...)
				out = append(out, line...)
				copied = end
			}
		}
		start = end
	}
	if out == nil {
		return raw
	}
	return append(out, raw[copied:]...)
}

func stripDescriptionLineAltRep(line []byte) ([]byte, bool) {
	body := line
	if bytes.HasSuffix(body, []byte("\r\n")) {
		body = body[:len(body)-2]
	} else if bytes.HasSuffix(body, []byte("\n")) {
		body = body[:len(body)-1]
	}
	unfolded := make([]byte, 0, len(body))
	for i := 0; i < len(body); i++ {
		if body[i] == '\r' && i+2 < len(body) && body[i+1] == '\n' && (body[i+2] == ' ' || body[i+2] == '\t') {
			i += 2
			continue
		}
		if body[i] == '\n' && i+1 < len(body) && (body[i+1] == ' ' || body[i+1] == '\t') {
			i++
			continue
		}
		unfolded = append(unfolded, body[i])
	}

	colon, quoted := -1, false
	for i, c := range unfolded {
		if c == '"' {
			quoted = !quoted
		} else if c == ':' && !quoted {
			colon = i
			break
		}
	}
	if colon < 0 {
		return nil, false
	}
	kept := unfolded[:11]
	removed := false
	for at := 11; at < colon; {
		if unfolded[at] != ';' {
			return nil, false
		}
		end, quoted := at+1, false
		for end < colon {
			if unfolded[end] == '"' {
				quoted = !quoted
			} else if unfolded[end] == ';' && !quoted {
				break
			}
			end++
		}
		if quoted {
			return nil, false
		}
		param := unfolded[at+1 : end]
		if len(param) >= 9 && bytes.EqualFold(param[:7], []byte("ALTREP=")) &&
			param[7] == '"' && param[len(param)-1] == '"' && bytes.IndexByte(param[8:len(param)-1], '"') < 0 {
			removed = true
		} else {
			kept = append(kept, unfolded[at:end]...)
		}
		at = end
	}
	if !removed {
		return nil, false
	}
	kept = append(kept, unfolded[colon:]...)
	return append(kept, line[len(body):]...), true
}

func (s *Store) loadICSFile(src calendarSource, filePath string) ([]Event, []Todo, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, nil, err
	}
	dec := ical.NewDecoder(bytes.NewReader(stripDescriptionAltRep(raw)))

	var eventComponents []*ical.Component
	var timezoneComponents []*ical.Component
	var allTodos []Todo
	for {
		cal, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		for _, child := range cal.Children {
			switch child.Name {
			case ical.CompTimezone:
				timezoneComponents = append(timezoneComponents, child)
			case ical.CompEvent:
				if src.calendar.Supports("events") {
					eventComponents = append(eventComponents, child)
				}
			case ical.CompToDo:
				if src.calendar.Supports("tasks") {
					todo, ok := componentToTodo(child, src, filePath)
					if ok {
						allTodos = append(allTodos, todo)
					}
				}
			}
		}
	}

	zones := embeddedTimezones(timezoneComponents, timezoneHorizon(eventComponents, s.rangeEnd))
	sources := make(map[*ical.Component]calendarSource, len(eventComponents))
	prepared := make([]*ical.Component, 0, len(eventComponents))
	for _, comp := range eventComponents {
		clean, eventSrc, err := customEventSource(comp, src, zones)
		if err != nil {
			continue
		}
		prepared = append(prepared, clean)
		sources[clean] = eventSrc
	}
	return s.componentsToEvents(prepared, sources, filePath), allTodos, nil
}

func (s *Store) componentsToEvents(comps []*ical.Component, sources map[*ical.Component]calendarSource, filePath string) []Event {
	exdatesByUID := map[string][]time.Time{}
	masterRecurrenceByUID := map[string]*Recurrence{}
	masterRepeatPatternByUID := map[string]string{}
	masterRSVPByUID := map[string]string{}
	rangesByUID := map[string][]*ical.Component{}
	for _, comp := range comps {
		src := sources[comp]
		uid, _ := comp.Props.Text(ical.PropUID)
		if uid == "" {
			continue
		}
		recurrenceID, err := comp.Props.DateTime(ical.PropRecurrenceID, src.location)
		if err != nil || recurrenceID.IsZero() {
			masterRSVPByUID[uid], _ = comp.Props.Text(propGoKhalRSVP)
			if recurrence := propsToRecurrence(comp.Props); recurrence != nil {
				masterRecurrenceByUID[uid] = recurrence
			}
			if rule := comp.Props.Get(ical.PropRecurrenceRule); rule != nil {
				masterRepeatPatternByUID[uid] = strings.TrimSpace(rule.Value)
			}
			continue
		}
		if recurrenceRangeIsThisAndFuture(comp) {
			rangesByUID[uid] = append(rangesByUID[uid], comp)
			continue
		}
		exdatesByUID[uid] = append(exdatesByUID[uid], recurrenceID.In(src.location))
	}
	for uid := range rangesByUID {
		sort.Slice(rangesByUID[uid], func(i, j int) bool {
			left, _ := rangesByUID[uid][i].Props.DateTime(ical.PropRecurrenceID, sources[rangesByUID[uid][i]].location)
			right, _ := rangesByUID[uid][j].Props.DateTime(ical.PropRecurrenceID, sources[rangesByUID[uid][j]].location)
			return left.Before(right)
		})
	}

	var out []Event
	for _, comp := range comps {
		src := sources[comp]
		uid, _ := comp.Props.Text(ical.PropUID)
		status, _ := comp.Props.Text(ical.PropStatus)
		if strings.EqualFold(status, "CANCELLED") {
			continue
		}
		recurrenceID, err := comp.Props.DateTime(ical.PropRecurrenceID, src.location)
		if err == nil && !recurrenceID.IsZero() && recurrenceRangeIsThisAndFuture(comp) {
			continue
		}
		forceSingle := err == nil && !recurrenceID.IsZero()
		events := s.componentToEvents(comp, src, filePath, exdatesByUID[uid], forceSingle)
		if forceSingle {
			for i := range events {
				if events[i].UserRSVP == "" {
					events[i].UserRSVP = masterRSVPByUID[uid]
				}
				rid := recurrenceID.In(src.location)
				events[i].RecurrenceID = &rid
				events[i].Recurring = true
				if masterRecurrenceByUID[uid] != nil {
					events[i].Recurrence = cloneRecurrence(masterRecurrenceByUID[uid])
				}
				if events[i].RepeatPattern == "" {
					events[i].RepeatPattern = masterRepeatPatternByUID[uid]
				}
			}
		} else if len(rangesByUID[uid]) > 0 {
			for i := range events {
				applyRecurrenceRangeToEvent(&events[i], rangesByUID[uid], src)
			}
		}
		out = append(out, events...)
	}
	return dedupeEvents(out)
}

func recurrenceRangeIsThisAndFuture(comp *ical.Component) bool {
	if comp == nil {
		return false
	}
	prop := comp.Props.Get(ical.PropRecurrenceID)
	return prop != nil && strings.EqualFold(strings.TrimSpace(prop.Params.Get(ical.ParamRange)), "THISANDFUTURE")
}

func applyRecurrenceRangeToEvent(ev *Event, ranges []*ical.Component, src calendarSource) {
	if ev == nil || ev.RecurrenceID == nil {
		return
	}
	var selected *ical.Component
	for _, comp := range ranges {
		rid, err := comp.Props.DateTime(ical.PropRecurrenceID, src.location)
		if err != nil || rid.After(*ev.RecurrenceID) {
			continue
		}
		selected = comp
	}
	if selected == nil {
		return
	}
	rangeAttendees := propsToAttendees(selected.Props)
	status := attendeeStatusForEmail(rangeAttendees, src.calendar.Email)
	if status == "" {
		return
	}
	for i := range ev.Attendees {
		if sameEmail(ev.Attendees[i].Email, src.calendar.Email) {
			ev.Attendees[i].Status = status
			ev.UserRSVP = status
			return
		}
	}
}

func cloneRecurrence(rec *Recurrence) *Recurrence {
	if rec == nil {
		return nil
	}
	out := *rec
	out.Weekdays = append([]string{}, rec.Weekdays...)
	if rec.Until != nil {
		until := *rec.Until
		out.Until = &until
	}
	return &out
}

func (s *Store) componentToEvents(comp *ical.Component, src calendarSource, filePath string, extraExdates []time.Time, forceSingle bool) []Event {
	uid, err := comp.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return nil
	}
	summary, _ := comp.Props.Text(ical.PropSummary)
	desc, _ := comp.Props.Text(ical.PropDescription)
	location, _ := comp.Props.Text(ical.PropLocation)
	urlText, _ := comp.Props.Text(ical.PropURL)
	if urlText == "" {
		if u, err := comp.Props.URI(ical.PropURL); err == nil && u != nil {
			urlText = u.String()
		}
	}
	organizer := propEmail(comp.Props.Get(ical.PropOrganizer))
	attendees := propsToAttendees(comp.Props)
	userRSVP := attendeeStatusForEmails(attendees, src.calendar.Addresses)
	if userRSVP == "" {
		userRSVP = attendeeStatusForEmail(attendees, src.calendar.Email)
	}
	if userRSVP == "" {
		userRSVP, _ = comp.Props.Text(propGoKhalRSVP)
	}
	status, _ := comp.Props.Text(ical.PropStatus)
	repeatPattern := ""
	if rule := comp.Props.Get(ical.PropRecurrenceRule); rule != nil {
		repeatPattern = strings.TrimSpace(rule.Value)
	}
	availability := propsToAvailability(comp.Props)
	visibility := propsToVisibility(comp.Props)
	recurrence := propsToRecurrence(comp.Props)
	alarms := componentToAlarms(comp)
	start, err := comp.Props.DateTime(ical.PropDateTimeStart, src.location)
	if err != nil {
		return nil
	}
	start = start.In(src.location)
	end, err := comp.Props.DateTime(ical.PropDateTimeEnd, src.location)
	if err != nil {
		end = start.Add(time.Hour)
	}
	end = end.In(src.location)
	duration := end.Sub(start)
	if duration <= 0 {
		duration = time.Hour
	}
	recurrenceID, recurrenceIDErr := comp.Props.DateTime(ical.PropRecurrenceID, src.location)
	if forceSingle && recurrenceIDErr == nil && !recurrenceID.IsZero() {
		start = overrideStartFromRecurrenceID(start, recurrenceID.In(src.location))
		end = start.Add(duration)
	}

	allDay := eventPropsAllDay(comp.Props)
	timezone := eventPropsTimezone(comp.Props)
	recurring := comp.Props.Get(ical.PropRecurrenceRule) != nil || len(comp.Props.Values(ical.PropRecurrenceDates)) > 0
	if src.timezone != "" {
		timezone = src.timezone
	}
	hasAlarm := false
	for _, child := range comp.Children {
		if child != nil && child.Name == ical.CompAlarm {
			hasAlarm = true
			break
		}
	}
	base := Event{
		UID:               uid,
		Summary:           emptyDefault(summary, "(untitled event)"),
		Description:       desc,
		Location:          location,
		URL:               urlText,
		Organizer:         organizer,
		Status:            status,
		RepeatPattern:     repeatPattern,
		Attendees:         attendees,
		UserRSVP:          userRSVP,
		Availability:      availability,
		Visibility:        visibility,
		Recurrence:        recurrence,
		Alarms:            alarms,
		AllDay:            allDay,
		Timezone:          timezone,
		TimezoneComponent: src.timezoneComponent,
		Recurring:         recurring || recurrence != nil || forceSingle,
		HasAlarm:          hasAlarm || len(alarms) > 0,
		Source:            src.sourceName,
		Calendar:          src.calendar.Name,
		CalendarDir:       src.calendar.Path,
		DisplayName:       src.calendar.DisplayName,
		Color:             src.calendar.Color,
		Hidden:            src.calendar.Hidden,
		FilePath:          filePath,
	}

	if !recurring || forceSingle {
		base.Start = start
		base.End = end
		return []Event{base}
	}

	set, err := comp.RecurrenceSet(src.location)
	if err != nil {
		base.Start = start
		base.End = end
		return []Event{base}
	}

	var from, to time.Time
	if s != nil && s.rangeStart != nil && s.rangeEnd != nil {
		from = s.rangeStart.In(src.location).Add(-duration)
		to = s.rangeEnd.In(src.location)
	} else {
		lookbackMonths := 12
		lookaheadMonths := 24
		if s != nil && s.config != nil {
			lookbackMonths = s.config.RecurrenceLookbackMonths
			lookaheadMonths = s.config.RecurrenceLookaheadMonths
			if lookbackMonths <= 0 {
				lookbackMonths = 12
			}
			if lookaheadMonths <= 0 {
				lookaheadMonths = 24
			}
		}
		from = time.Now().In(src.location).AddDate(0, -lookbackMonths, 0)
		to = time.Now().In(src.location).AddDate(0, lookaheadMonths, 0)
		if start.Before(from) {
			from = start.AddDate(0, -1, 0)
		}
	}
	occs := set.Between(from, to, true)
	if len(occs) == 0 {
		if s != nil && s.rangeStart != nil {
			return nil
		}
		base.Start = start
		base.End = end
		return []Event{base}
	}

	result := make([]Event, 0, len(occs))
	seen := map[int64]bool{}
	for _, occ := range occs {
		occ = occ.In(src.location)
		if occurrenceExcluded(occ, extraExdates) {
			continue
		}
		key := occ.UnixNano()
		if seen[key] {
			continue
		}
		seen[key] = true
		e := base
		e.Start = occ
		e.End = occ.Add(duration).In(src.location)
		rid := occ
		e.RecurrenceID = &rid
		result = append(result, e)
	}
	return result
}

func occurrenceExcluded(occ time.Time, exdates []time.Time) bool {
	for _, exdate := range exdates {
		if occ.Equal(exdate) {
			return true
		}
	}
	return false
}

func dedupeEvents(events []Event) []Event {
	if len(events) < 2 {
		return events
	}
	seen := map[string]int{}
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		key := fmt.Sprintf("%s\x00%d\x00%d", ev.UID, ev.Start.UnixNano(), ev.End.UnixNano())
		if idx, ok := seen[key]; ok {
			if len(ev.Alarms) > len(out[idx].Alarms) || len(ev.Attendees) > len(out[idx].Attendees) {
				out[idx] = ev
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, ev)
	}
	return out
}

func overrideStartFromRecurrenceID(start, recurrenceID time.Time) time.Time {
	if sameDate(start, recurrenceID) {
		return start
	}
	return time.Date(
		recurrenceID.Year(),
		recurrenceID.Month(),
		recurrenceID.Day(),
		start.Hour(),
		start.Minute(),
		start.Second(),
		start.Nanosecond(),
		recurrenceID.Location(),
	)
}

func sameDate(a, b time.Time) bool {
	a = a.In(b.Location())
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func propsToAttendees(props ical.Props) []Attendee {
	values := props.Values(ical.PropAttendee)
	if len(values) == 0 {
		return nil
	}
	out := make([]Attendee, 0, len(values))
	for _, prop := range values {
		email := propValueEmail(prop.Value)
		name := strings.TrimSpace(prop.Params.Get("CN"))
		if name == "" {
			name = email
		}
		if email == "" && name == "" {
			continue
		}
		status := normalizeAttendeeStatus(prop.Params.Get(ical.ParamParticipationStatus))
		rsvp := strings.EqualFold(strings.TrimSpace(prop.Params.Get(ical.ParamRSVP)), "TRUE")
		role := normalizeAttendeeRole(prop.Params.Get(ical.ParamRole))
		out = append(out, Attendee{Name: name, Email: email, Status: status, RSVP: rsvp, Role: role})
	}
	return out
}

func attendeeStatusForEmail(attendees []Attendee, email string) string {
	for _, attendee := range attendees {
		if sameEmail(attendee.Email, email) {
			return attendee.Status
		}
	}
	return ""
}

func attendeeStatusForEmails(attendees []Attendee, emails []string) string {
	for _, email := range emails {
		if status := attendeeStatusForEmail(attendees, email); status != "" {
			return status
		}
	}
	return ""
}

func propEmail(prop *ical.Prop) string {
	if prop == nil {
		return ""
	}
	return propValueEmail(prop.Value)
}

func propValueEmail(value string) string {
	raw := strings.TrimSpace(value)
	raw = strings.TrimPrefix(raw, "mailto:")
	raw = strings.TrimPrefix(raw, "MAILTO:")
	return strings.TrimSpace(raw)
}

func propsToAvailability(props ical.Props) string {
	value, _ := props.Text(ical.PropTransparency)
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "TRANSPARENT":
		return "free"
	case "OPAQUE":
		return "busy"
	default:
		return ""
	}
}

func propsToVisibility(props ical.Props) string {
	value, _ := props.Text(ical.PropClass)
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "PUBLIC":
		return "public"
	case "PRIVATE":
		return "private"
	case "CONFIDENTIAL":
		return "confidential"
	default:
		return "default"
	}
}

func propsToRecurrence(props ical.Props) *Recurrence {
	opt, err := props.RecurrenceRule()
	if err != nil || opt == nil {
		return nil
	}
	interval := opt.Interval
	if interval <= 0 {
		interval = 1
	}
	rec := &Recurrence{
		Frequency: opt.Freq.String(),
		Interval:  interval,
		Count:     opt.Count,
	}
	for _, weekday := range opt.Byweekday {
		rec.Weekdays = append(rec.Weekdays, weekday.String())
	}
	if len(opt.Bymonthday) > 0 {
		rec.MonthlyBy = "month day"
		rec.MonthDay = opt.Bymonthday[0]
	}
	if len(opt.Byweekday) > 0 && strings.EqualFold(rec.Frequency, "MONTHLY") {
		rec.MonthlyBy = "weekday ordinal"
		rec.MonthWeekday = opt.Byweekday[0].String()
		rec.MonthWeek = monthWeekFromWeekdayString(rec.MonthWeekday)
	}
	if !opt.Until.IsZero() {
		until := opt.Until
		rec.Until = &until
	}
	return rec
}

func componentToAlarms(comp *ical.Component) []Alarm {
	var out []Alarm
	for _, child := range comp.Children {
		if child == nil || child.Name != ical.CompAlarm {
			continue
		}
		trigger := child.Props.Get(ical.PropTrigger)
		if trigger == nil {
			continue
		}
		offset, err := trigger.Duration()
		if err != nil {
			continue
		}
		action, _ := child.Props.Text(ical.PropAction)
		if action == "" {
			action = "DISPLAY"
		}
		out = append(out, Alarm{Offset: offset, Action: action})
	}
	return out
}

func componentToTodo(comp *ical.Component, src calendarSource, filePath string) (Todo, bool) {
	uid, err := comp.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return Todo{}, false
	}

	summary, _ := comp.Props.Text(ical.PropSummary)
	desc, _ := comp.Props.Text(ical.PropDescription)
	location, _ := comp.Props.Text(ical.PropLocation)
	status, _ := comp.Props.Text(ical.PropStatus)

	var start *time.Time
	if st, err := comp.Props.DateTime(ical.PropDateTimeStart, src.location); err == nil {
		if !st.IsZero() {
			start = &st
		}
	}

	var due *time.Time
	if dt, err := comp.Props.DateTime(ical.PropDue, src.location); err == nil {
		if !dt.IsZero() {
			due = &dt
		}
	}

	var completed *time.Time
	if ct, err := comp.Props.DateTime(ical.PropCompleted, src.location); err == nil {
		if !ct.IsZero() {
			completed = &ct
		}
	}

	percent := 0
	if prop := comp.Props.Get(ical.PropPercentComplete); prop != nil {
		if p, err := prop.Int(); err == nil {
			percent = p
		}
	}
	priority := 0
	if prop := comp.Props.Get(ical.PropPriority); prop != nil {
		if p, err := prop.Int(); err == nil {
			priority = p
		}
	}

	return Todo{
		UID:         uid,
		Summary:     emptyDefault(summary, "(untitled todo)"),
		Description: desc,
		Location:    location,
		Status:      emptyDefault(status, "NEEDS-ACTION"),
		Priority:    priority,
		Start:       start,
		Due:         due,
		Completed:   completed,
		Percent:     percent,
		Source:      src.sourceName,
		Calendar:    src.calendar.Name,
		CalendarDir: src.calendar.Path,
		DisplayName: src.calendar.DisplayName,
		Color:       src.calendar.Color,
		Hidden:      src.calendar.Hidden,
		FilePath:    filePath,
	}, true
}

func (s *Store) loadAddressBook(path string, sourceName string) ([]Event, error) {
	out := make([]Event, 0, 128)
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".vcf" {
			continue
		}
		events, err := readVCardFile(filepath.Join(path, entry.Name()), sourceName, s)
		if err != nil {
			continue
		}
		out = append(out, events...)
	}
	return out, nil
}

func readVCardFile(path string, sourceName string, store *Store) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	dec := vcard.NewDecoder(f)
	out := make([]Event, 0, 8)
	for {
		card, err := dec.Decode()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		out = append(out, birthdayEventsFromCard(card, sourceName, path, store)...)
	}
	return out, nil
}

func birthdayEventsFromCard(card vcard.Card, sourceName string, filePath string, store *Store) []Event {
	name := strings.TrimSpace(card.Value(vcard.FieldFormattedName))
	if name == "" {
		if n := card.Name(); n != nil {
			joined := strings.TrimSpace(strings.Join([]string{n.GivenName, n.AdditionalName, n.FamilyName}, " "))
			if joined != "" {
				name = joined
			}
		}
	}
	if name == "" {
		name = "Contact"
	}

	out := make([]Event, 0, 16)
	if _, deceased := card["DEATHDATE"]; deceased {
		birthYear := 0
		for _, value := range card.Values(vcard.FieldBirthday) {
			if date, hasYear, ok := parseVCardDate(value); ok && hasYear {
				birthYear = date.Year()
				break
			}
		}
		for i, field := range card["DEATHDATE"] {
			if strings.EqualFold(field.Params.Get("VALUE"), "text") {
				continue
			}
			date, hasYear, ok := parseVCardDate(field.Value)
			if !ok {
				continue
			}
			summary := name
			if hasYear {
				if birthYear != 0 {
					summary += fmt.Sprintf(" %d--%d", birthYear, date.Year())
				} else {
					summary += fmt.Sprintf(" %d", date.Year())
				}
			}
			from, to := store.birthdayWindow(time.Now())
			uid := fmt.Sprintf("death:%s:%s:%d:%02d%02d", sourceName, filePath, i, date.Month(), date.Day())
			out = append(out, makeBirthdayInstances(uid, summary, EventKindDeathAnniversary, filePath, date.Month(), date.Day(), hasYear, date.Year(), from, to)...)
		}
	} else {
		for i, v := range card.Values(vcard.FieldBirthday) {
			out = append(out, recurringAllDayFromDateValue(v, EventKindBirthday, name, sourceName, filePath, i, store)...)
		}
	}
	annValues := append([]string{}, card.Values(vcard.FieldAnniversary)...)
	annValues = append(annValues, card.Values("X-ANNIVERSARY")...)
	for i, v := range annValues {
		out = append(out, recurringAllDayFromDateValue(v, EventKindAnniversary, name, sourceName, filePath, i, store)...)
	}
	return out
}

func recurringAllDayFromDateValue(raw string, kind string, contactName string, sourceName string, filePath string, index int, store *Store) []Event {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}

	t, hasYear, ok := parseVCardDate(raw)
	if !ok {
		return nil
	}

	summary := contactName + " Birthday"
	if kind == EventKindAnniversary {
		summary = contactName + " Anniversary"
	}

	uidPrefix := "bday"
	if kind == EventKindAnniversary {
		uidPrefix = "anni"
	}
	uidBase := fmt.Sprintf("%s:%s:%s:%d:%02d%02d", uidPrefix, sourceName, filePath, index, t.Month(), t.Day())
	from, to := store.birthdayWindow(time.Now())
	events := makeBirthdayInstances(uidBase, summary, kind, filePath, t.Month(), t.Day(), hasYear, t.Year(), from, to)
	return events
}

func parseVCardDate(v string) (time.Time, bool, bool) {
	v = strings.TrimSpace(v)
	if len(v) == 10 || len(v) > 10 && v[10] == 'T' && validVCardDateTime(v) {
		if t, err := time.Parse("2006-01-02", v[:10]); err == nil {
			return t, true, true
		}
	}
	if len(v) > 8 && v[8] == 'T' && validVCardDateTime(v) {
		if t, err := time.Parse("20060102", v[:8]); err == nil {
			return t, true, true
		}
	}
	if len(v) == 8 {
		if t, err := time.Parse("20060102", v); err == nil {
			return t, true, true
		}
	}
	if len(v) == 7 && strings.HasPrefix(v, "--") {
		if t, err := time.Parse("2006-01-02", "2000"+v[1:]); err == nil {
			return t, false, true
		}
	}
	if len(v) == 6 && strings.HasPrefix(v, "--") {
		if t, err := time.Parse("20060102", "2000"+v[2:]); err == nil {
			return t, false, true
		}
	}
	if len(v) == 4 {
		if t, err := time.Parse("20060102", "2000"+v); err == nil {
			return t, false, true
		}
	}
	return time.Time{}, false, false
}

func validVCardDateTime(v string) bool {
	for _, layout := range []string{
		time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04:05Z0700",
		"20060102T150405", "20060102T150405Z0700", "20060102T150405Z",
	} {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	return false
}

func (s *Store) birthdayWindow(now time.Time) (time.Time, time.Time) {
	if s != nil && s.rangeStart != nil && s.rangeEnd != nil {
		return *s.rangeStart, *s.rangeEnd
	}
	lookbackMonths := 12
	lookaheadMonths := 24
	if s != nil && s.config != nil {
		if s.config.RecurrenceLookbackMonths > 0 {
			lookbackMonths = s.config.RecurrenceLookbackMonths
		}
		if s.config.RecurrenceLookaheadMonths > 0 {
			lookaheadMonths = s.config.RecurrenceLookaheadMonths
		}
	}
	if lookbackMonths > 120 {
		lookbackMonths = 120
	}
	if lookaheadMonths > 120 {
		lookaheadMonths = 120
	}
	return now.AddDate(0, -lookbackMonths, 0), now.AddDate(0, lookaheadMonths, 0)
}

func makeBirthdayInstances(uidBase, summary, kind, filePath string, month time.Month, day int, hasYear bool, originalYear int, from, to time.Time) []Event {
	out := make([]Event, 0, 8)
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local)
	to = time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.Local)

	for year := from.Year() - 1; year <= to.Year()+1; year++ {
		start := time.Date(year, month, day, 0, 0, 0, 0, time.Local)
		if start.Month() != month || start.Day() != day {
			continue
		}
		if kind == EventKindDeathAnniversary && hasYear && year < originalYear {
			continue
		}
		if start.Before(from) || !start.Before(to) {
			continue
		}

		desc := "Generated from vCard"
		if hasYear && originalYear > 0 {
			years := year - originalYear
			if years >= 0 {
				desc = fmt.Sprintf("Generated from vCard (%d years)", years)
			}
		}

		eventSummary := summary
		if hasYear && originalYear > 0 {
			years := year - originalYear
			if years > 0 {
				switch kind {
				case EventKindBirthday:
					eventSummary = strings.TrimSuffix(summary, " Birthday") + " " + ordinal(years) + " Birthday"
				case EventKindAnniversary:
					eventSummary = strings.TrimSuffix(summary, " Anniversary") + " " + ordinal(years) + " Anniversary"
				}
			}
		}

		out = append(out, Event{
			UID:           fmt.Sprintf("%s:%d", uidBase, year),
			Summary:       eventSummary,
			Description:   desc,
			Start:         start,
			End:           start.Add(24 * time.Hour),
			AllDay:        true,
			Kind:          kind,
			Recurring:     true,
			RepeatPattern: "FREQ=YEARLY",
			Source:        SpecialSourceBirthdays,
			Calendar:      SpecialCalendarBirthdays,
			DisplayName:   "Birthdays & Aniversaries",
			Color:         "#d49e00",
			Hidden:        false,
			FilePath:      filePath,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Start.Before(out[j].Start)
	})
	return out
}

func ordinal(n int) string {
	mod10 := n % 10
	mod100 := n % 100
	suffix := "th"
	if mod100 < 11 || mod100 > 13 {
		switch mod10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

func (s *Store) CreateTodo(sourceName, calendarName string, t Todo) error {
	cal, _, err := s.findWritableCalendar(sourceName, calendarName, "tasks")
	if err != nil {
		return err
	}

	if t.UID == "" {
		t.UID = fmt.Sprintf("todo-%d@go-khal", time.Now().UnixNano())
	}

	comp := ical.NewComponent(ical.CompToDo)
	comp.Props.SetText(ical.PropUID, t.UID)
	comp.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	comp.Props.SetText(ical.PropSummary, emptyDefault(t.Summary, "(untitled todo)"))
	if t.Description != "" {
		comp.Props.SetText(ical.PropDescription, t.Description)
	}
	if t.Location != "" {
		comp.Props.SetText(ical.PropLocation, t.Location)
	}
	comp.Props.SetText(ical.PropStatus, emptyDefault(t.Status, "NEEDS-ACTION"))
	if t.Priority > 0 {
		propPriority := ical.NewProp(ical.PropPriority)
		propPriority.Value = fmt.Sprintf("%d", t.Priority)
		comp.Props.Set(propPriority)
	}
	if t.Start != nil {
		comp.Props.SetDateTime(ical.PropDateTimeStart, t.Start.UTC())
	}
	if t.Due != nil {
		comp.Props.SetDateTime(ical.PropDue, t.Due.UTC())
	}
	if t.Completed != nil {
		comp.Props.SetDateTime(ical.PropCompleted, t.Completed.UTC())
	}
	propPercent := ical.NewProp(ical.PropPercentComplete)
	propPercent.Value = fmt.Sprintf("%d", t.Percent)
	comp.Props.Set(propPercent)

	newCal := ical.NewCalendar()
	newCal.Props.SetText(ical.PropVersion, "2.0")
	newCal.Props.SetText(ical.PropProductID, "-//go-khal//EN")
	newCal.Children = append(newCal.Children, comp)

	filePath := filepath.Join(cal.Path, t.UID+".ics")
	f, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("create todo file: %w", err)
	}
	if err := ical.NewEncoder(f).Encode(newCal); err != nil {
		_ = f.Close()
		return fmt.Errorf("encode todo: %w", err)
	}
	return f.Close()
}

func (s *Store) UpdateTodo(uid string, update TodoUpdate) error {
	todo, err := s.FindTodo(uid)
	if err != nil {
		return err
	}
	if err := s.ensureCalendarWritable(todo.Source, todo.Calendar, "tasks"); err != nil {
		return err
	}

	f, err := os.Open(todo.FilePath)
	if err != nil {
		return err
	}
	dec := ical.NewDecoder(f)
	cal, err := dec.Decode()
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}

	for _, child := range cal.Children {
		if child.Name != ical.CompToDo {
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID != uid {
			continue
		}
		if update.Summary != nil {
			child.Props.SetText(ical.PropSummary, *update.Summary)
		}
		if update.Description != nil {
			child.Props.SetText(ical.PropDescription, *update.Description)
		}
		if update.Location != nil {
			child.Props.Del(ical.PropLocation)
			if strings.TrimSpace(*update.Location) != "" {
				child.Props.SetText(ical.PropLocation, *update.Location)
			}
		}
		if update.Status != nil {
			child.Props.SetText(ical.PropStatus, *update.Status)
		}
		if update.Priority != nil {
			child.Props.Del(ical.PropPriority)
			if *update.Priority > 0 {
				prop := ical.NewProp(ical.PropPriority)
				prop.Value = fmt.Sprintf("%d", *update.Priority)
				child.Props.Set(prop)
			}
		}
		if update.Completed != nil {
			child.Props.Del(ical.PropCompleted)
			if *update.Completed != nil {
				child.Props.SetDateTime(ical.PropCompleted, (**update.Completed).UTC())
			}
		}
		if update.Start != nil {
			child.Props.Del(ical.PropDateTimeStart)
			if *update.Start != nil {
				child.Props.SetDateTime(ical.PropDateTimeStart, (**update.Start).UTC())
			}
		}
		if update.Due != nil {
			child.Props.Del(ical.PropDue)
			if *update.Due != nil {
				child.Props.SetDateTime(ical.PropDue, (**update.Due).UTC())
			}
		}
		if update.Percent != nil {
			prop := ical.NewProp(ical.PropPercentComplete)
			prop.Value = fmt.Sprintf("%d", *update.Percent)
			child.Props.Set(prop)
		}
	}

	out, err := os.Create(todo.FilePath)
	if err != nil {
		return err
	}
	if err := ical.NewEncoder(out).Encode(cal); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (s *Store) MoveTodo(uid, sourceName, calendarName string) error {
	todo, err := s.FindTodo(uid)
	if err != nil {
		return err
	}
	if err := s.ensureCalendarWritable(todo.Source, todo.Calendar, "tasks"); err != nil {
		return err
	}
	target, _, err := s.findWritableCalendar(sourceName, calendarName, "tasks")
	if err != nil {
		return err
	}
	if sameFilePath(todo.CalendarDir, target.Path) {
		return nil
	}
	return moveCalendarComponents(todo.FilePath, target.Path, ical.CompToDo, uid)
}

func (s *Store) FindTodo(uid string) (Todo, error) {
	ds, err := s.Load()
	if err != nil {
		return Todo{}, err
	}
	for _, todo := range ds.Todos {
		if todo.UID == uid {
			return todo, nil
		}
	}
	return Todo{}, fmt.Errorf("todo with uid %q not found", uid)
}

func (s *Store) FindCalendar(sourceName, calendarName string) (Calendar, error) {
	ds, err := s.Load()
	if err != nil {
		return Calendar{}, err
	}
	for _, cal := range ds.Calendars {
		if (sourceName == "" || cal.Source == sourceName || filepath.Base(cal.Source) == sourceName) &&
			(calendarName == "" || cal.Name == calendarName || cal.Source == calendarName || filepath.Base(cal.Source) == calendarName) {
			return cal, nil
		}
	}
	return Calendar{}, fmt.Errorf("calendar %s/%s not found", sourceName, calendarName)
}

func (s *Store) FindEvent(uid string) (Event, error) {
	ds, err := s.Load()
	if err != nil {
		return Event{}, err
	}
	for _, ev := range ds.Events {
		if ev.UID == uid {
			return ev, nil
		}
	}
	return Event{}, fmt.Errorf("event with uid %q not found", uid)
}

func (s *Store) CalendarUserEmail(sourceName, calendarName string) string {
	return s.calendarUserEmail(sourceName, calendarName)
}

func (s *Store) EventUserRole(ev Event) EventUserRole {
	if ev.Source == SpecialSourceBirthdays {
		return EventUserRoleLocal
	}
	userEmails := s.calendarUserEmails(ev.Source, ev.Calendar)
	if len(userEmails) == 0 {
		return EventUserRoleUnknown
	}
	for _, userEmail := range userEmails {
		if sameEmail(ev.Organizer, userEmail) {
			return EventUserRoleOrganizer
		}
		for _, attendee := range ev.Attendees {
			if sameEmail(attendee.Email, userEmail) {
				if strings.TrimSpace(ev.Organizer) == "" {
					return EventUserRoleLocal
				}
				return EventUserRoleAttendee
			}
		}
	}
	if strings.TrimSpace(ev.Organizer) == "" {
		return EventUserRoleLocal
	}
	return EventUserRoleUnknown
}

func (s *Store) Contacts() ([]Contact, error) {
	if s == nil || s.config == nil {
		return nil, errors.New("missing config")
	}
	seen := map[string]bool{}
	var out []Contact
	for _, src := range s.config.Sources {
		if !src.Supports("contacts") {
			continue
		}
		contacts, err := readContacts(src.Path)
		if err != nil {
			continue
		}
		for _, contact := range contacts {
			key := strings.ToLower(contact.Name + "\x00" + contact.Email)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, contact)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].Email < out[j].Email
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func readContacts(path string) ([]Contact, error) {
	out := make([]Contact, 0, 128)
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".vcf" {
			continue
		}
		f, err := os.Open(filepath.Join(path, entry.Name()))
		if err != nil {
			continue
		}
		dec := vcard.NewDecoder(f)
		for {
			card, err := dec.Decode()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				_ = f.Close()
				return nil, err
			}
			name := strings.TrimSpace(card.Value(vcard.FieldFormattedName))
			if name == "" {
				if n := card.Name(); n != nil {
					name = strings.TrimSpace(strings.Join([]string{n.GivenName, n.AdditionalName, n.FamilyName}, " "))
				}
			}
			for _, email := range card.Values(vcard.FieldEmail) {
				email = strings.TrimSpace(email)
				if email == "" {
					continue
				}
				contactName := name
				if contactName == "" {
					contactName = email
				}
				out = append(out, Contact{Name: contactName, Email: email})
			}
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) DeleteTodo(uid string) error {
	todo, err := s.FindTodo(uid)
	if err != nil {
		return err
	}
	if err := s.ensureCalendarWritable(todo.Source, todo.Calendar, "tasks"); err != nil {
		return err
	}
	cal, err := readCalendarFile(todo.FilePath)
	if err != nil {
		return err
	}
	var removed bool
	children := cal.Children[:0]
	for _, child := range cal.Children {
		if child == nil || child.Name != ical.CompToDo {
			children = append(children, child)
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID == uid {
			removed = true
			continue
		}
		children = append(children, child)
	}
	if !removed {
		return fmt.Errorf("todo with uid %q not found", uid)
	}
	cal.Children = children
	if !hasCalendarObjectComponents(cal.Children) {
		return os.Remove(todo.FilePath)
	}
	return writeCalendarFile(todo.FilePath, cal)
}

func (s *Store) DeleteEvent(ev Event, scope DeleteRecurringScope) error {
	if ev.Source == SpecialSourceBirthdays {
		return errors.New("birthday and anniversary events are generated from contacts")
	}
	if err := s.ensureCalendarWritable(ev.Source, ev.Calendar, "events"); err != nil {
		return err
	}
	if scope == "" {
		scope = DeleteRecurringAll
	}
	current, err := s.FindEvent(ev.UID)
	if err != nil {
		return err
	}
	cal, err := readCalendarFile(current.FilePath)
	if err != nil {
		return err
	}
	var removed bool
	for _, child := range cal.Children {
		if child == nil || child.Name != ical.CompEvent {
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID != ev.UID {
			continue
		}
		switch scope {
		case DeleteRecurringOccurrence:
			if !current.Recurring {
				removed = true
				break
			}
			addEventExceptionDate(child, ev.Start, ev.AllDay, ev.Timezone)
			removed = true
		case DeleteRecurringFuture:
			if !current.Recurring || !ev.Start.After(current.Start) {
				removed = true
				break
			}
			truncateEventRecurrence(child, ev.Start.Add(-time.Second))
			removed = true
		default:
			removed = true
		}
		break
	}
	if !removed {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	if scope == DeleteRecurringAll || !current.Recurring || (scope == DeleteRecurringFuture && !ev.Start.After(current.Start)) {
		children := cal.Children[:0]
		for _, child := range cal.Children {
			if child == nil || child.Name != ical.CompEvent {
				children = append(children, child)
				continue
			}
			entryUID, _ := child.Props.Text(ical.PropUID)
			if entryUID == ev.UID {
				continue
			}
			children = append(children, child)
		}
		cal.Children = children
		if !hasCalendarObjectComponents(cal.Children) {
			return os.Remove(current.FilePath)
		}
	}
	return writeCalendarFile(current.FilePath, cal)
}

func (s *Store) CreateEvent(sourceName, calendarName string, e Event) error {
	cal, loc, err := s.findWritableCalendar(sourceName, calendarName, "events")
	if err != nil {
		return err
	}

	if e.UID == "" {
		e.UID = fmt.Sprintf("event-%d@go-khal", time.Now().UnixNano())
	}
	start := e.Start
	end := e.End
	if start.IsZero() {
		start = time.Now().In(loc).Truncate(time.Minute)
	}
	if end.IsZero() || !end.After(start) {
		end = start.Add(time.Hour)
	}
	if e.AllDay {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
		end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)
		if !end.After(start) {
			end = start.Add(24 * time.Hour)
		}
	}

	comp := ical.NewComponent(ical.CompEvent)
	comp.Props.SetText(ical.PropUID, e.UID)
	comp.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	comp.Props.SetText(ical.PropSummary, emptyDefault(e.Summary, "(untitled event)"))
	if strings.TrimSpace(e.Location) != "" {
		comp.Props.SetText(ical.PropLocation, e.Location)
	}
	if strings.TrimSpace(e.Description) != "" {
		comp.Props.SetText(ical.PropDescription, e.Description)
	}
	if strings.TrimSpace(e.URL) != "" {
		setEventURL(comp, e.URL)
	}
	organizer := strings.TrimSpace(e.Organizer)
	if organizer == "" && len(e.Attendees) > 0 {
		organizer = s.calendarUserEmail(sourceName, calendarName)
	}
	if organizer != "" {
		setEventOrganizer(comp, organizer)
	}
	setEventTimeProps(comp, start, end, e.AllDay, e.Timezone)
	setEventAttendees(comp, e.Attendees, organizer != "")
	setEventAvailability(comp, e.Availability)
	setEventVisibility(comp, e.Visibility)
	setEventRecurrence(comp, e.Recurrence, eventTimeInTimezone(start, e.Timezone))
	setEventAlarms(comp, e.Alarms)

	newCal := ical.NewCalendar()
	newCal.Props.SetText(ical.PropVersion, "2.0")
	newCal.Props.SetText(ical.PropProductID, "-//go-khal//EN")
	newCal.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
	newCal.Props.SetText(ical.PropMethod, "PUBLISH")
	newCal.Children = append(newCal.Children, comp)
	if e.TimezoneComponent != nil {
		newCal.Children = append(newCal.Children, cloneComponent(e.TimezoneComponent))
	}

	filePath := filepath.Join(cal.Path, url.PathEscape(e.UID)+".ics")
	f, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return fmt.Errorf("create event file: %w", err)
	}
	if err := ical.NewEncoder(f).Encode(newCal); err != nil {
		_ = f.Close()
		_ = os.Remove(filePath)
		return fmt.Errorf("encode event: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(filePath)
		return err
	}
	return nil
}

func (s *Store) UpdateEvent(uid string, update EventUpdate) error {
	ev, err := s.FindEvent(uid)
	if err != nil {
		return err
	}
	return s.UpdateEventScoped(ev, update, EditRecurringAll)
}

func (s *Store) UpdateEventScoped(ev Event, update EventUpdate, scope EditRecurringScope) error {
	if scope == "" {
		scope = EditRecurringAll
	}
	if err := s.ensureCalendarWritable(ev.Source, ev.Calendar, "events"); err != nil {
		return err
	}
	if ev.TimezoneComponent != nil && (update.Timezone == nil || *update.Timezone == ev.Timezone) &&
		(update.AllDay == nil || !*update.AllDay) && (update.Start != nil || update.End != nil) {
		year := time.Now().Year() + 3
		for _, value := range []*time.Time{update.Start, update.End} {
			if value != nil && value.Year()+3 > year {
				year = value.Year() + 3
			}
		}
		zone, err := embeddedLocation(ev.TimezoneComponent, ev.Timezone,
			time.Date(year, time.December, 31, 23, 59, 59, 0, time.UTC))
		if err != nil {
			return fmt.Errorf("time zone %q: %w", ev.Timezone, err)
		}
		update.Start, err = resolveEmbeddedTime(update.Start, zone, ev.Timezone)
		if err != nil {
			return err
		}
		update.End, err = resolveEmbeddedTime(update.End, zone, ev.Timezone)
		if err != nil {
			return err
		}
	}
	if s.EventUserRole(ev) == EventUserRoleAttendee {
		return s.updateAttendeeEventScoped(ev, s.attendeeScopedEventUpdate(ev, update), scope)
	}
	if !ev.Recurring || scope == EditRecurringAll {
		return s.updateEventAll(ev, update)
	}
	switch scope {
	case EditRecurringOccurrence:
		return s.updateEventOccurrence(ev, update)
	case EditRecurringFuture:
		return s.updateEventFuture(ev, update)
	default:
		return s.updateEventAll(ev, update)
	}
}

func (s *Store) updateAttendeeEventScoped(ev Event, update EventUpdate, scope EditRecurringScope) error {
	if !ev.Recurring {
		scope = EditRecurringAll
	}
	switch scope {
	case EditRecurringOccurrence:
		return s.updateAttendeeEventOccurrence(ev, update)
	case EditRecurringFuture:
		return s.updateAttendeeEventFuture(ev, update)
	default:
		return s.updateAttendeeEventAll(ev, update)
	}
}

func (s *Store) updateAttendeeEventAll(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	userEmail := s.calendarUserEmailForEvent(ev)
	updated := false
	for _, child := range cal.Children {
		if !eventComponentHasUID(child, ev.UID) {
			continue
		}
		if applyAttendeeEventUpdate(child, update, userEmail) {
			updated = true
		}
	}
	if !updated {
		return fmt.Errorf("attendee %q not found in event %q", userEmail, ev.UID)
	}
	return writeCalendarFile(ev.FilePath, cal)
}

func (s *Store) updateAttendeeEventOccurrence(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	userEmail := s.calendarUserEmailForEvent(ev)
	boundary := eventOriginalStart(ev)
	var master *ical.Component
	var override *ical.Component
	for _, child := range cal.Children {
		if !eventComponentHasUID(child, ev.UID) {
			continue
		}
		rid, hasRID := eventRecurrenceID(child, boundary.Location())
		if !hasRID {
			if master == nil {
				master = child
			}
			continue
		}
		if !recurrenceRangeIsThisAndFuture(child) && sameOccurrence(rid, boundary, ev.AllDay) {
			override = child
		}
	}
	if master == nil {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	if override == nil {
		override = cloneComponent(master)
		removeEventRecurrenceProps(override)
		setEventTimeProps(override, ev.Start, ev.End, ev.AllDay, ev.Timezone)
		setRecurrenceID(override, boundary, ev.AllDay, ev.Timezone)
		cal.Children = append(cal.Children, override)
	}
	if !applyAttendeeEventUpdate(override, update, userEmail) {
		return fmt.Errorf("attendee %q not found in event %q", userEmail, ev.UID)
	}
	return writeCalendarFile(ev.FilePath, cal)
}

func (s *Store) updateAttendeeEventFuture(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	userEmail := s.calendarUserEmailForEvent(ev)
	boundary := eventOriginalStart(ev)
	var master *ical.Component
	var ranged *ical.Component
	for _, child := range cal.Children {
		if !eventComponentHasUID(child, ev.UID) {
			continue
		}
		rid, hasRID := eventRecurrenceID(child, boundary.Location())
		if !hasRID {
			if master == nil {
				master = child
			}
			continue
		}
		if recurrenceRangeIsThisAndFuture(child) && sameOccurrence(rid, boundary, ev.AllDay) {
			ranged = child
		}
	}
	if master == nil {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	if ranged == nil {
		ranged = cloneComponent(master)
		removeEventRecurrenceProps(ranged)
		setEventTimeProps(ranged, ev.Start, ev.End, ev.AllDay, ev.Timezone)
		setRecurrenceIDRange(ranged, boundary, ev.AllDay, ev.Timezone, "THISANDFUTURE")
		cal.Children = append(cal.Children, ranged)
	}
	updated := applyAttendeeEventUpdate(ranged, update, userEmail)
	for _, child := range cal.Children {
		if child == ranged || !eventComponentHasUID(child, ev.UID) {
			continue
		}
		rid, hasRID := eventRecurrenceID(child, boundary.Location())
		if !hasRID || rid.Before(boundary) {
			continue
		}
		if applyAttendeeEventUpdate(child, update, userEmail) {
			updated = true
		}
	}
	if !updated {
		return fmt.Errorf("attendee %q not found in event %q", userEmail, ev.UID)
	}
	return writeCalendarFile(ev.FilePath, cal)
}

func applyAttendeeEventUpdate(comp *ical.Component, update EventUpdate, userEmail string) bool {
	if comp == nil {
		return false
	}
	status := ""
	if update.Attendees != nil {
		status = attendeeStatusForEmail(*update.Attendees, userEmail)
	}
	found := false
	values := comp.Props.Values(ical.PropAttendee)
	for i := range values {
		if !sameEmail(propValueEmail(values[i].Value), userEmail) {
			continue
		}
		found = true
		if status != "" {
			values[i].Params.Set(ical.ParamParticipationStatus, attendeePartstat(status))
		}
	}
	if !found {
		return false
	}
	if update.Availability != nil {
		setEventAvailability(comp, *update.Availability)
	}
	if update.Visibility != nil {
		setEventVisibility(comp, *update.Visibility)
	}
	if update.Alarms != nil {
		setEventAlarms(comp, *update.Alarms)
	}
	comp.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	return true
}

func eventComponentHasUID(comp *ical.Component, uid string) bool {
	if comp == nil || comp.Name != ical.CompEvent {
		return false
	}
	entryUID, _ := comp.Props.Text(ical.PropUID)
	return entryUID == uid
}

func eventOriginalStart(ev Event) time.Time {
	if ev.RecurrenceID != nil && !ev.RecurrenceID.IsZero() {
		return *ev.RecurrenceID
	}
	return ev.Start
}

func (s *Store) attendeeScopedEventUpdate(ev Event, update EventUpdate) EventUpdate {
	scoped := EventUpdate{
		Availability: update.Availability,
		Visibility:   update.Visibility,
		Alarms:       update.Alarms,
	}
	userEmail := s.calendarUserEmailForEvent(ev)
	if update.Attendees != nil && userEmail != "" {
		attendees := mergeAttendeeResponse(ev.Attendees, *update.Attendees, userEmail)
		scoped.Attendees = &attendees
	}
	return scoped
}

func mergeAttendeeResponse(base, update []Attendee, userEmail string) []Attendee {
	out := append([]Attendee{}, base...)
	for _, next := range update {
		if !sameEmail(next.Email, userEmail) {
			continue
		}
		for i := range out {
			if sameEmail(out[i].Email, userEmail) {
				out[i].Status = next.Status
				out[i].RSVP = next.RSVP
				return out
			}
		}
		out = append(out, next)
		return out
	}
	return out
}

func (s *Store) MoveEvent(ev Event, sourceName, calendarName string) error {
	if ev.Source == SpecialSourceBirthdays {
		return errors.New("birthday and anniversary events are generated from contacts")
	}
	if ev.UID == "" {
		return errors.New("event uid is required")
	}
	if err := s.ensureCalendarWritable(ev.Source, ev.Calendar, "events"); err != nil {
		return err
	}
	current, err := s.FindEvent(ev.UID)
	if err != nil {
		return err
	}
	target, _, err := s.findWritableCalendar(sourceName, calendarName, "events")
	if err != nil {
		return err
	}
	if sameFilePath(current.CalendarDir, target.Path) {
		return nil
	}
	return moveCalendarComponents(current.FilePath, target.Path, ical.CompEvent, ev.UID)
}

func (s *Store) updateEventAll(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	var master *ical.Component
	for _, child := range cal.Children {
		if !eventComponentHasUID(child, ev.UID) {
			continue
		}
		if _, hasRID := eventRecurrenceID(child, ev.Start.Location()); hasRID {
			continue
		}
		master = child
		break
	}
	if master == nil {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	base := eventBaseFromComponent(master, ev, ev.Start.Location())
	update = eventUpdateRelativeToMaster(ev, base, update)
	if update.TimezoneComponent != nil {
		replaceEventTimezone(cal, update.TimezoneComponent)
	}
	applyEventUpdateToComponent(master, base, update)
	if update.UserRSVP != nil {
		for _, child := range cal.Children {
			if child != master && eventComponentHasUID(child, ev.UID) {
				setLocalEventRSVP(child, *update.UserRSVP)
			}
		}
	}
	if update.Recurrence != nil && *update.Recurrence == nil {
		cal.Children = removeEventOverrides(cal.Children, ev.UID, ev.Start.Location())
	}
	return writeCalendarFile(ev.FilePath, cal)
}

func (s *Store) updateEventOccurrence(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	var master *ical.Component
	var override *ical.Component
	boundary := eventOriginalStart(ev)
	for _, child := range cal.Children {
		if child == nil || child.Name != ical.CompEvent {
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID != ev.UID {
			continue
		}
		rid, hasRID := eventRecurrenceID(child, boundary.Location())
		if hasRID {
			if !recurrenceRangeIsThisAndFuture(child) && sameOccurrence(rid, boundary, ev.AllDay) {
				override = child
			}
			continue
		}
		if master == nil {
			master = child
		}
	}
	if master == nil {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	if override == nil {
		override = cloneComponent(master)
		override.Props.SetText(ical.PropUID, ev.UID)
		setRecurrenceID(override, boundary, ev.AllDay, ev.Timezone)
		cal.Children = append(cal.Children, override)
	}
	setEventTimeProps(override, ev.Start, ev.End, ev.AllDay, ev.Timezone)
	occ := ev
	occ.Recurrence = nil
	occ.Recurring = false
	applyEventUpdateToComponent(override, occ, update)
	removeEventRecurrenceProps(override)
	setRecurrenceID(override, boundary, ev.AllDay, ev.Timezone)
	return writeCalendarFile(ev.FilePath, cal)
}

func (s *Store) updateEventFuture(ev Event, update EventUpdate) error {
	cal, err := readCalendarFile(ev.FilePath)
	if err != nil {
		return err
	}
	var master *ical.Component
	for _, child := range cal.Children {
		if child == nil || child.Name != ical.CompEvent {
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID != ev.UID {
			continue
		}
		if _, hasRID := eventRecurrenceID(child, ev.Start.Location()); hasRID {
			continue
		}
		master = child
		break
	}
	if master == nil {
		return fmt.Errorf("event with uid %q not found", ev.UID)
	}
	base := eventBaseFromComponent(master, ev, ev.Start.Location())
	boundary := eventOriginalStart(ev)
	if !boundary.After(base.Start) {
		update = eventUpdateRelativeToMaster(ev, base, update)
		applyEventUpdateToComponent(master, base, update)
		return writeCalendarFile(ev.FilePath, cal)
	}
	futureRecurrence := splitEventRecurrence(master, boundary, ev.Start.Location())
	cal.Children = removeEventOverridesFrom(cal.Children, ev.UID, boundary, ev.AllDay)

	next := cloneComponent(master)
	future := base
	future.UID = fmt.Sprintf("event-%d@go-khal", time.Now().UnixNano())
	future.Start = ev.Start
	future.End = ev.End
	future.Recurrence = futureRecurrence
	next.Props.SetText(ical.PropUID, future.UID)
	next.Props.Del(ical.PropRecurrenceID)
	next.Props.Del(ical.PropExceptionDates)
	sequence := ical.NewProp(ical.PropSequence)
	sequence.Value = "0"
	next.Props.Set(sequence)
	next.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	applyEventUpdateToComponent(next, future, update)
	cal.Children = append(cal.Children, next)
	return writeCalendarFile(ev.FilePath, cal)
}

func eventBaseFromComponent(comp *ical.Component, fallback Event, loc *time.Location) Event {
	base := fallback
	if comp == nil {
		return base
	}
	if value, err := comp.Props.Text(ical.PropSummary); err == nil && value != "" {
		base.Summary = value
	}
	base.Description, _ = comp.Props.Text(ical.PropDescription)
	base.Location, _ = comp.Props.Text(ical.PropLocation)
	base.Organizer = propEmail(comp.Props.Get(ical.PropOrganizer))
	base.Attendees = propsToAttendees(comp.Props)
	base.UserRSVP, _ = comp.Props.Text(propGoKhalRSVP)
	base.Availability = propsToAvailability(comp.Props)
	base.Visibility = propsToVisibility(comp.Props)
	base.Recurrence = propsToRecurrence(comp.Props)
	base.Alarms = componentToAlarms(comp)
	base.RecurrenceID = nil
	if rawURL, _ := comp.Props.Text(ical.PropURL); rawURL != "" {
		base.URL = rawURL
	} else if u, err := comp.Props.URI(ical.PropURL); err == nil && u != nil {
		base.URL = u.String()
	}
	if start, err := eventDateTime(comp.Props.Get(ical.PropDateTimeStart), loc); err == nil && !start.IsZero() {
		base.Start = start.In(loc)
	}
	if end, err := eventDateTime(comp.Props.Get(ical.PropDateTimeEnd), loc); err == nil && !end.IsZero() {
		base.End = end.In(loc)
	}
	base.AllDay = eventPropsAllDay(comp.Props)
	base.Timezone = eventPropsTimezone(comp.Props)
	base.Recurring = base.Recurrence != nil
	return base
}

func eventUpdateRelativeToMaster(selected, master Event, update EventUpdate) EventUpdate {
	if update.Start != nil {
		start := update.Start.Add(master.Start.Sub(selected.Start))
		update.Start = &start
	}
	if update.End != nil {
		end := update.End.Add(master.End.Sub(selected.End))
		update.End = &end
	}
	return update
}

func splitEventRecurrence(master *ical.Component, boundary time.Time, loc *time.Location) *Recurrence {
	future := cloneRecurrence(propsToRecurrence(master.Props))
	if future == nil {
		return nil
	}
	opt, err := master.Props.RecurrenceRule()
	if err != nil || opt == nil {
		return future
	}
	if opt.Count > 0 {
		clean := cloneComponent(master)
		for _, name := range []string{ical.PropDateTimeStart, ical.PropExceptionDates, ical.PropRecurrenceDates} {
			for i := range clean.Props[name] {
				if clean.Props[name][i].Params.Get(ical.ParamTimezoneID) == loc.String() {
					clean.Props[name][i].Params.Del(ical.ParamTimezoneID)
				}
			}
		}
		set, setErr := clean.RecurrenceSet(loc)
		masterStart, startErr := eventDateTime(master.Props.Get(ical.PropDateTimeStart), loc)
		if setErr == nil && startErr == nil {
			before := len(set.Between(masterStart, boundary.Add(-time.Nanosecond), true))
			opt.Count = before
			opt.Until = time.Time{}
			master.Props.SetRecurrenceRule(opt)
			future.Count -= before
			if future.Count < 0 {
				future.Count = 0
			}
			return future
		}
	}
	truncateEventRecurrence(master, boundary.Add(-time.Second))
	return future
}

func applyEventUpdateToComponent(comp *ical.Component, base Event, update EventUpdate) {
	if comp.Props.Get(ical.PropUID) == nil {
		comp.Props.SetText(ical.PropUID, base.UID)
	}
	if comp.Props.Get(ical.PropDateTimeStamp) == nil {
		comp.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	}

	summary := base.Summary
	if update.Summary != nil {
		summary = *update.Summary
	}
	comp.Props.SetText(ical.PropSummary, emptyDefault(summary, "(untitled event)"))

	location := base.Location
	if update.Location != nil {
		location = *update.Location
	}
	comp.Props.Del(ical.PropLocation)
	if strings.TrimSpace(location) != "" {
		comp.Props.SetText(ical.PropLocation, location)
	}

	description := base.Description
	if update.Description != nil {
		description = *update.Description
	}
	comp.Props.Del(ical.PropDescription)
	if strings.TrimSpace(description) != "" {
		comp.Props.SetText(ical.PropDescription, description)
	}

	url := base.URL
	if update.URL != nil {
		url = *update.URL
	}
	comp.Props.Del(ical.PropURL)
	if strings.TrimSpace(url) != "" {
		setEventURL(comp, url)
	}

	organizer := base.Organizer
	if update.Organizer != nil {
		organizer = *update.Organizer
	}
	comp.Props.Del(ical.PropOrganizer)
	if strings.TrimSpace(organizer) != "" {
		setEventOrganizer(comp, organizer)
	}

	attendees := base.Attendees
	if update.Attendees != nil {
		attendees = *update.Attendees
	}
	setEventAttendees(comp, attendees, strings.TrimSpace(organizer) != "")

	userRSVP := base.UserRSVP
	if update.UserRSVP != nil {
		userRSVP = *update.UserRSVP
	}
	setLocalEventRSVP(comp, userRSVP)

	availability := base.Availability
	if update.Availability != nil {
		availability = *update.Availability
	}
	setEventAvailability(comp, availability)

	visibility := base.Visibility
	if update.Visibility != nil {
		visibility = *update.Visibility
	}
	setEventVisibility(comp, visibility)

	alarms := base.Alarms
	if update.Alarms != nil {
		alarms = *update.Alarms
	}
	setEventAlarms(comp, alarms)

	nextStart := base.Start
	nextEnd := base.End
	timezone := base.Timezone
	if update.Start != nil {
		nextStart = *update.Start
	}
	if update.End != nil {
		nextEnd = *update.End
	}
	if update.Timezone != nil {
		timezone = *update.Timezone
	}
	allDay := base.AllDay
	if update.AllDay != nil {
		allDay = *update.AllDay
	}
	timeUpdated := update.Start != nil || update.End != nil || update.Timezone != nil || update.AllDay != nil
	if timeUpdated {
		if allDay {
			nextStart = time.Date(nextStart.Year(), nextStart.Month(), nextStart.Day(), 0, 0, 0, 0, nextStart.Location())
			nextEnd = time.Date(nextEnd.Year(), nextEnd.Month(), nextEnd.Day(), 0, 0, 0, 0, nextEnd.Location())
			if !nextEnd.After(nextStart) {
				nextEnd = nextStart.Add(24 * time.Hour)
			}
		} else if !nextEnd.After(nextStart) {
			nextEnd = nextStart.Add(time.Hour)
		}
		setEventTimeProps(comp, nextStart, nextEnd, allDay, timezone)
	}

	rec := base.Recurrence
	if update.Recurrence != nil {
		rec = *update.Recurrence
	}
	setEventRecurrence(comp, rec, eventTimeInTimezone(nextStart, timezone))
}

func setLocalEventRSVP(comp *ical.Component, value string) {
	comp.Props.Del(propGoKhalRSVP)
	if strings.TrimSpace(value) != "" {
		comp.Props.SetText(propGoKhalRSVP, strings.ToLower(strings.TrimSpace(value)))
	}
}

func setEventAttendees(comp *ical.Component, attendees []Attendee, requestRSVP bool) {
	comp.Props.Del(ical.PropAttendee)
	for _, attendee := range attendees {
		email := strings.TrimSpace(attendee.Email)
		name := strings.TrimSpace(attendee.Name)
		if email == "" && name == "" {
			continue
		}
		value := email
		if value != "" && !strings.Contains(value, ":") {
			value = "mailto:" + value
		}
		if value == "" {
			value = name
		}
		prop := ical.NewProp(ical.PropAttendee)
		prop.Value = value
		if name != "" {
			prop.Params.Set("CN", name)
		}
		status := attendeePartstat(attendee.Status)
		if status == "" && requestRSVP {
			status = "NEEDS-ACTION"
		}
		if status != "" {
			prop.Params.Set(ical.ParamParticipationStatus, status)
		}
		if attendee.RSVP || requestRSVP {
			prop.Params.Set(ical.ParamRSVP, "TRUE")
		}
		if role := attendeeRoleParam(attendee.Role); role != "" {
			prop.Params.Set(ical.ParamRole, role)
		}
		comp.Props.Add(prop)
	}
}

func setEventOrganizer(comp *ical.Component, organizer string) {
	comp.Props.Del(ical.PropOrganizer)
	email := strings.TrimSpace(organizer)
	if email == "" {
		return
	}
	value := email
	if !strings.Contains(value, ":") {
		value = "mailto:" + value
	}
	prop := ical.NewProp(ical.PropOrganizer)
	prop.Value = value
	comp.Props.Set(prop)
}

func setEventAvailability(comp *ical.Component, availability string) {
	comp.Props.Del(ical.PropTransparency)
	switch strings.ToLower(strings.TrimSpace(availability)) {
	case "free":
		comp.Props.SetText(ical.PropTransparency, "TRANSPARENT")
	case "busy":
		comp.Props.SetText(ical.PropTransparency, "OPAQUE")
	}
}

func setEventVisibility(comp *ical.Component, visibility string) {
	comp.Props.Del(ical.PropClass)
	switch strings.ToLower(strings.TrimSpace(visibility)) {
	case "public":
		comp.Props.SetText(ical.PropClass, "PUBLIC")
	case "private":
		comp.Props.SetText(ical.PropClass, "PRIVATE")
	case "confidential":
		comp.Props.SetText(ical.PropClass, "CONFIDENTIAL")
	}
}

func normalizeAttendeeStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "ACCEPTED":
		return "yes"
	case "DECLINED":
		return "no"
	case "TENTATIVE":
		return "maybe"
	case "NEEDS-ACTION":
		return "needs-action"
	default:
		return ""
	}
}

func attendeePartstat(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "yes":
		return "ACCEPTED"
	case "no":
		return "DECLINED"
	case "maybe":
		return "TENTATIVE"
	case "needs-action":
		return "NEEDS-ACTION"
	default:
		return ""
	}
}

func normalizeAttendeeRole(role string) string {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "OPT-PARTICIPANT":
		return "optional"
	case "NON-PARTICIPANT":
		return "non-participant"
	case "CHAIR":
		return "chair"
	default:
		return ""
	}
}

func attendeeRoleParam(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "optional":
		return "OPT-PARTICIPANT"
	case "non-participant":
		return "NON-PARTICIPANT"
	case "chair":
		return "CHAIR"
	default:
		return ""
	}
}

func setEventRecurrence(comp *ical.Component, rec *Recurrence, start time.Time) {
	removeEventRecurrenceProps(comp)
	if rec == nil || strings.TrimSpace(rec.Frequency) == "" || strings.EqualFold(rec.Frequency, "NONE") {
		return
	}
	freq, err := rrule.StrToFreq(strings.ToUpper(strings.TrimSpace(rec.Frequency)))
	if err != nil {
		return
	}
	interval := rec.Interval
	if interval <= 0 {
		interval = 1
	}
	opt := &rrule.ROption{
		Freq:     freq,
		Dtstart:  start,
		Interval: interval,
		Count:    rec.Count,
	}
	for _, weekday := range rec.Weekdays {
		if wd, ok := rruleWeekday(weekday, 0); ok {
			opt.Byweekday = append(opt.Byweekday, wd)
		}
	}
	if strings.EqualFold(rec.Frequency, "MONTHLY") {
		switch rec.MonthlyBy {
		case "month day":
			day := rec.MonthDay
			if day <= 0 {
				day = start.Day()
			}
			opt.Bymonthday = []int{day}
			opt.Byweekday = nil
		case "weekday ordinal":
			week := rec.MonthWeek
			if week == 0 {
				week = (start.Day()-1)/7 + 1
			}
			weekday := rec.MonthWeekday
			if weekday == "" {
				weekday = weekdayCode(start.Weekday())
			}
			if wd, ok := rruleWeekday(weekday, week); ok {
				opt.Byweekday = []rrule.Weekday{wd}
			}
			opt.Bymonthday = nil
		}
	}
	if rec.Until != nil {
		opt.Until = *rec.Until
	}
	comp.Props.SetRecurrenceRule(opt)
}

func removeEventRecurrenceProps(comp *ical.Component) {
	comp.Props.Del(ical.PropRecurrenceRule)
	comp.Props.Del(ical.PropRecurrenceDates)
	comp.Props.Del(ical.PropExceptionDates)
}

func eventRecurrenceID(comp *ical.Component, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.Local
	}
	rid, err := eventDateTime(comp.Props.Get(ical.PropRecurrenceID), loc)
	if err != nil || rid.IsZero() {
		return time.Time{}, false
	}
	return rid.In(loc), true
}

func eventDateTime(prop *ical.Prop, loc *time.Location) (time.Time, error) {
	if prop == nil {
		return time.Time{}, nil
	}
	if loc != nil && prop.Params.Get(ical.ParamTimezoneID) == loc.String() {
		copy := *prop
		copy.Params = make(ical.Params)
		return copy.DateTime(loc)
	}
	return prop.DateTime(loc)
}

func setRecurrenceID(comp *ical.Component, start time.Time, allDay bool, timezone string) {
	setRecurrenceIDRange(comp, start, allDay, timezone, "")
}

func setRecurrenceIDRange(comp *ical.Component, start time.Time, allDay bool, timezone, recurrenceRange string) {
	comp.Props.Del(ical.PropRecurrenceID)
	prop := ical.NewProp(ical.PropRecurrenceID)
	if allDay {
		prop.SetDate(start)
	} else {
		setEventDateTimeValue(prop, start, timezone)
	}
	if strings.TrimSpace(recurrenceRange) != "" {
		prop.Params.Set(ical.ParamRange, strings.ToUpper(strings.TrimSpace(recurrenceRange)))
	}
	comp.Props.Add(prop)
}

func cloneComponent(comp *ical.Component) *ical.Component {
	if comp == nil {
		return nil
	}
	out := ical.NewComponent(comp.Name)
	for name, values := range comp.Props {
		cloned := make([]ical.Prop, len(values))
		for i := range values {
			cloned[i] = values[i]
			cloned[i].Params = make(ical.Params, len(values[i].Params))
			for param, paramValues := range values[i].Params {
				cloned[i].Params[param] = append([]string{}, paramValues...)
			}
		}
		out.Props[name] = cloned
	}
	for _, child := range comp.Children {
		out.Children = append(out.Children, cloneComponent(child))
	}
	return out
}

func sameOccurrence(a, b time.Time, allDay bool) bool {
	if allDay {
		return sameDate(a, b)
	}
	return a.Equal(b)
}

func removeEventOverrides(children []*ical.Component, uid string, loc *time.Location) []*ical.Component {
	out := children[:0]
	for _, child := range children {
		if child == nil || child.Name != ical.CompEvent {
			out = append(out, child)
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID == uid {
			if _, hasRID := eventRecurrenceID(child, loc); hasRID {
				continue
			}
		}
		out = append(out, child)
	}
	return out
}

func removeEventOverridesFrom(children []*ical.Component, uid string, start time.Time, allDay bool) []*ical.Component {
	out := children[:0]
	for _, child := range children {
		if child == nil || child.Name != ical.CompEvent {
			out = append(out, child)
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID == uid {
			if rid, hasRID := eventRecurrenceID(child, start.Location()); hasRID {
				if sameOccurrence(rid, start, allDay) || rid.After(start) {
					continue
				}
			}
		}
		out = append(out, child)
	}
	return out
}

func rruleWeekday(raw string, nth int) (rrule.Weekday, bool) {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	if len(raw) > 2 {
		raw = raw[len(raw)-2:]
	}
	var wd rrule.Weekday
	switch raw {
	case "MO":
		wd = rrule.MO
	case "TU":
		wd = rrule.TU
	case "WE":
		wd = rrule.WE
	case "TH":
		wd = rrule.TH
	case "FR":
		wd = rrule.FR
	case "SA":
		wd = rrule.SA
	case "SU":
		wd = rrule.SU
	default:
		return rrule.Weekday{}, false
	}
	if nth != 0 {
		wd = wd.Nth(nth)
	}
	return wd, true
}

func weekdayCode(day time.Weekday) string {
	switch day {
	case time.Monday:
		return "MO"
	case time.Tuesday:
		return "TU"
	case time.Wednesday:
		return "WE"
	case time.Thursday:
		return "TH"
	case time.Friday:
		return "FR"
	case time.Saturday:
		return "SA"
	default:
		return "SU"
	}
}

func monthWeekFromWeekdayString(raw string) int {
	raw = strings.TrimSpace(strings.ToUpper(raw))
	if len(raw) <= 2 {
		return 0
	}
	n, err := strconv.Atoi(raw[:len(raw)-2])
	if err != nil {
		return 0
	}
	return n
}

func setEventAlarms(comp *ical.Component, alarms []Alarm) {
	children := comp.Children[:0]
	for _, child := range comp.Children {
		if child != nil && child.Name == ical.CompAlarm {
			continue
		}
		children = append(children, child)
	}
	comp.Children = children
	for _, alarm := range alarms {
		action := strings.TrimSpace(alarm.Action)
		if action == "" {
			action = "DISPLAY"
		}
		child := ical.NewComponent(ical.CompAlarm)
		child.Props.SetText(ical.PropAction, action)
		trigger := ical.NewProp(ical.PropTrigger)
		trigger.SetValueType(ical.ValueDuration)
		trigger.Value = formatICalDuration(alarm.Offset)
		child.Props.Set(trigger)
		if action == "DISPLAY" {
			child.Props.SetText(ical.PropDescription, "This is an event reminder")
		}
		comp.Children = append(comp.Children, child)
	}
}

func formatICalDuration(d time.Duration) string {
	neg := d < 0
	if neg {
		d = -d
	}
	total := int64(d / time.Second)
	days := total / int64((24 * time.Hour / time.Second))
	total -= days * int64((24*time.Hour)/time.Second)
	hours := total / int64((time.Hour / time.Second))
	total -= hours * int64((time.Hour)/time.Second)
	minutes := total / int64((time.Minute / time.Second))
	total -= minutes * int64((time.Minute)/time.Second)
	seconds := total

	prefix := ""
	if neg {
		prefix = "-"
	}
	return fmt.Sprintf("%sP%dDT%dH%dM%dS", prefix, days, hours, minutes, seconds)
}

func addEventExceptionDate(comp *ical.Component, start time.Time, allDay bool, timezone string) {
	prop := ical.NewProp(ical.PropExceptionDates)
	if allDay {
		prop.SetDate(start)
	} else {
		setEventDateTimeValue(prop, start, timezone)
	}
	comp.Props.Add(prop)
}

func truncateEventRecurrence(comp *ical.Component, until time.Time) {
	opt, err := comp.Props.RecurrenceRule()
	if err != nil || opt == nil {
		return
	}
	opt.Until = until.UTC()
	opt.Count = 0
	comp.Props.SetRecurrenceRule(opt)
}

func readCalendarFile(path string) (*ical.Calendar, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	cal, err := ical.NewDecoder(f).Decode()
	if err != nil {
		return nil, err
	}
	return cal, nil
}

func writeCalendarFile(path string, cal *ical.Calendar) error {
	if cal.Props.Get(ical.PropProductID) == nil {
		cal.Props.SetText(ical.PropProductID, "-//go-khal//EN")
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".go-khal-*.ics")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(out.Name()) }()
	if info, err := os.Stat(path); err == nil {
		if err := out.Chmod(info.Mode().Perm()); err != nil {
			_ = out.Close()
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		_ = out.Close()
		return err
	}
	if err := ical.NewEncoder(out).Encode(cal); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}

func moveCalendarComponents(sourcePath, targetDir, componentName, uid string) error {
	if strings.TrimSpace(sourcePath) == "" {
		return errors.New("source calendar file is required")
	}
	if strings.TrimSpace(targetDir) == "" {
		return errors.New("target calendar directory is required")
	}
	sourceCal, err := readCalendarFile(sourcePath)
	if err != nil {
		return err
	}

	moved := make([]*ical.Component, 0, 1)
	remaining := sourceCal.Children[:0]
	for _, child := range sourceCal.Children {
		if child == nil || child.Name != componentName {
			remaining = append(remaining, child)
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID != uid {
			remaining = append(remaining, child)
			continue
		}
		moved = append(moved, child)
	}
	if len(moved) == 0 {
		return fmt.Errorf("component with uid %q not found", uid)
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	targetPath := filepath.Join(targetDir, filepath.Base(sourcePath))
	if strings.TrimSpace(filepath.Base(sourcePath)) == "" || filepath.Ext(targetPath) == "" {
		targetPath = filepath.Join(targetDir, uid+".ics")
	}
	if sameFilePath(sourcePath, targetPath) {
		return nil
	}

	targetCal := cloneCalendarShell(sourceCal)
	if existing, err := readCalendarFile(targetPath); err == nil {
		targetCal = existing
		targetCal.Children = removeComponentsByUID(targetCal.Children, componentName, uid)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	targetCal.Children = append(targetCal.Children, moved...)
	if componentName == ical.CompEvent {
		for _, child := range moved {
			start := child.Props.Get(ical.PropDateTimeStart)
			if start == nil || start.Params.Get(ical.ParamTimezoneID) == "" {
				continue
			}
			id := start.Params.Get(ical.ParamTimezoneID)
			for _, zone := range sourceCal.Children {
				if zone == nil || zone.Name != ical.CompTimezone {
					continue
				}
				zoneID, _ := zone.Props.Text(ical.PropTimezoneID)
				if zoneID == id {
					replaceEventTimezone(targetCal, zone)
					break
				}
			}
		}
	}
	if err := writeCalendarFile(targetPath, targetCal); err != nil {
		return err
	}

	sourceCal.Children = remaining
	if !hasCalendarObjectComponents(sourceCal.Children) {
		return os.Remove(sourcePath)
	}
	return writeCalendarFile(sourcePath, sourceCal)
}

func hasCalendarObjectComponents(children []*ical.Component) bool {
	for _, child := range children {
		if child != nil && child.Name != ical.CompTimezone {
			return true
		}
	}
	return false
}

func cloneCalendarShell(cal *ical.Calendar) *ical.Calendar {
	out := ical.NewCalendar()
	if cal != nil {
		out.Props = cal.Props
	}
	if out.Props.Get(ical.PropVersion) == nil {
		out.Props.SetText(ical.PropVersion, "2.0")
	}
	if out.Props.Get(ical.PropProductID) == nil {
		out.Props.SetText(ical.PropProductID, "-//go-khal//EN")
	}
	return out
}

func removeComponentsByUID(children []*ical.Component, componentName, uid string) []*ical.Component {
	out := children[:0]
	for _, child := range children {
		if child == nil || child.Name != componentName {
			out = append(out, child)
			continue
		}
		entryUID, _ := child.Props.Text(ical.PropUID)
		if entryUID == uid {
			continue
		}
		out = append(out, child)
	}
	return out
}

func sameFilePath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA == nil {
		a = aa
	}
	if errB == nil {
		b = bb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func setEventURL(comp *ical.Component, raw string) {
	comp.Props.Del(ical.PropURL)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return
	}
	if u, err := url.Parse(trimmed); err == nil {
		comp.Props.SetURI(ical.PropURL, u)
		return
	}
	comp.Props.SetText(ical.PropURL, trimmed)
}

func setEventTimeProps(comp *ical.Component, start, end time.Time, allDay bool, timezone string) {
	comp.Props.Del(ical.PropDateTimeStart)
	comp.Props.Del(ical.PropDateTimeEnd)
	if allDay {
		startDate := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
		endDate := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, end.Location())
		if !endDate.After(startDate) {
			endDate = startDate.Add(24 * time.Hour)
		}
		comp.Props.SetDate(ical.PropDateTimeStart, startDate)
		comp.Props.SetDate(ical.PropDateTimeEnd, endDate)
		return
	}
	startProp := ical.NewProp(ical.PropDateTimeStart)
	setEventDateTimeValue(startProp, start, timezone)
	comp.Props.Set(startProp)
	endProp := ical.NewProp(ical.PropDateTimeEnd)
	setEventDateTimeValue(endProp, end, timezone)
	comp.Props.Set(endProp)
}

func setEventDateTimeValue(prop *ical.Prop, value time.Time, timezone string) {
	switch strings.ToUpper(strings.TrimSpace(timezone)) {
	case EventTimezoneFloating:
		prop.Value = value.Format("20060102T150405")
	default:
		prop.SetDateTime(eventTimeInTimezone(value, timezone))
	}
}

func eventTimeInTimezone(value time.Time, timezone string) time.Time {
	timezone = strings.TrimSpace(timezone)
	if timezone == "" || strings.EqualFold(timezone, EventTimezoneUTC) {
		return value.UTC()
	}
	if strings.EqualFold(timezone, EventTimezoneFloating) {
		return value
	}
	if value.Location().String() == timezone {
		return value
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return value.UTC()
	}
	return value.In(loc)
}

func eventPropsTimezone(props ical.Props) string {
	if eventPropsAllDay(props) {
		return ""
	}
	start := props.Get(ical.PropDateTimeStart)
	if start == nil {
		return ""
	}
	if timezone := strings.TrimSpace(start.Params.Get(ical.ParamTimezoneID)); timezone != "" {
		return timezone
	}
	if strings.HasSuffix(strings.ToUpper(strings.TrimSpace(start.Value)), "Z") {
		return EventTimezoneUTC
	}
	return EventTimezoneFloating
}

func eventPropsAllDay(props ical.Props) bool {
	start := props.Get(ical.PropDateTimeStart)
	return start != nil && strings.EqualFold(strings.TrimSpace(start.Params.Get(ical.ParamValue)), string(ical.ValueDate))
}

func (s *Store) SetCalendarHidden(sourceName, calendarName string, hidden bool) error {
	if s.config == nil {
		return errors.New("missing config")
	}
	for i := range s.config.Sources {
		src := &s.config.Sources[i]
		if !src.Supports("events") && !src.Supports("tasks") {
			continue
		}
		if sourceMatches(*src, sourceName, calendarName) {
			src.Hidden = hidden
			return nil
		}
	}
	return fmt.Errorf("calendar %s/%s not found", sourceName, calendarName)
}

func (s *Store) findWritableCalendar(sourceName, calendarName, kind string) (Calendar, *time.Location, error) {
	for _, src := range s.config.Sources {
		if !src.Supports(kind) {
			continue
		}
		if sourceName != "" && !sourceMatches(src, sourceName, calendarName) {
			continue
		}
		resolved := s.resolveCalendarSource(src)
		if calendarName != "" && resolved.calendar.Name != calendarName {
			continue
		}
		if src.ReadOnly {
			return Calendar{}, nil, fmt.Errorf("calendar %s/%s is readonly", sourceName, calendarName)
		}
		return resolved.calendar, time.Local, nil
	}
	return Calendar{}, nil, fmt.Errorf("calendar %s/%s does not support %s or was not found", sourceName, calendarName, kind)
}

func (s *Store) ensureCalendarWritable(sourceName, calendarName, kind string) error {
	if s == nil || s.config == nil {
		return errors.New("missing config")
	}
	for _, src := range s.config.Sources {
		if !src.Supports(kind) || !sourceMatches(src, sourceName, calendarName) {
			continue
		}
		if src.ReadOnly {
			return fmt.Errorf("calendar %s/%s is readonly", sourceName, calendarName)
		}
		return nil
	}
	return fmt.Errorf("calendar %s/%s does not support %s or was not found", sourceName, calendarName, kind)
}

func (s *Store) calendarUserEmail(sourceName, calendarName string) string {
	if s == nil || s.config == nil {
		return ""
	}
	for _, src := range s.config.Sources {
		if !src.Supports("events") && !src.Supports("tasks") {
			continue
		}
		if sourceMatches(src, sourceName, calendarName) {
			return sourceUserEmail(src)
		}
	}
	return ""
}

func (s *Store) calendarUserEmails(sourceName, calendarName string) []string {
	if s == nil || s.config == nil {
		return nil
	}
	for _, src := range s.config.Sources {
		if (src.Supports("events") || src.Supports("tasks")) && sourceMatches(src, sourceName, calendarName) {
			return sourceUserEmails(src)
		}
	}
	return nil
}

func (s *Store) calendarUserEmailForEvent(ev Event) string {
	emails := s.calendarUserEmails(ev.Source, ev.Calendar)
	for _, email := range emails {
		if sameEmail(ev.Organizer, email) || attendeeStatusForEmail(ev.Attendees, email) != "" {
			return email
		}
	}
	if len(emails) > 0 {
		return emails[0]
	}
	return ""
}

func sourceUserEmail(src config.Source) string {
	emails := sourceUserEmails(src)
	if len(emails) > 0 {
		return emails[0]
	}
	return ""
}

func sourceUserEmails(src config.Source) []string {
	candidates := src.Addresses
	if len(candidates) == 0 && src.Email != "" {
		candidates = []string{src.Email}
	}
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if email := normalizeEmail(candidate); email != "" {
			out = append(out, email)
		}
	}
	if len(out) > 0 {
		return out
	}
	candidate := normalizeEmail(filepath.Base(filepath.Clean(src.Path)))
	if strings.Count(candidate, "@") != 1 {
		return nil
	}
	parts := strings.SplitN(candidate, "@", 2)
	if parts[0] == "" || parts[1] == "" {
		return nil
	}
	return []string{candidate}
}

func sourceID(src config.Source) string {
	return filepath.Clean(src.Path)
}

func sourceBaseName(src config.Source) string {
	return filepath.Base(filepath.Clean(src.Path))
}

func sourceMatches(src config.Source, sourceName, calendarName string) bool {
	id := sourceID(src)
	name := sourceBaseName(src)
	if sourceName != "" && sourceName != id && sourceName != name {
		return calendarName != "" && (calendarName == name || calendarName == id)
	}
	if calendarName != "" && calendarName != name && calendarName != id {
		return false
	}
	return true
}

func sameEmail(a, b string) bool {
	a = normalizeEmail(a)
	b = normalizeEmail(b)
	return a != "" && b != "" && a == b
}

func normalizeEmail(email string) string {
	email = strings.TrimSpace(email)
	email = strings.TrimPrefix(email, "mailto:")
	email = strings.TrimPrefix(email, "MAILTO:")
	return strings.ToLower(strings.TrimSpace(email))
}

func emptyDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}
