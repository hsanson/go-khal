package calendar

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
)

type embeddedTimezone struct {
	location  *time.Location
	first     time.Time
	component *ical.Component
}

type zoneTransition struct {
	at   time.Time
	from int
	to   int
}

func timezoneHorizon(comps []*ical.Component, rangeEnd *time.Time) time.Time {
	year := time.Now().Year() + 3
	if rangeEnd != nil && rangeEnd.Year()+1 > year {
		year = rangeEnd.Year() + 1
	}
	for _, comp := range comps {
		if comp == nil || comp.Name != ical.CompEvent {
			continue
		}
		for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd} {
			if prop := comp.Props.Get(name); prop != nil && len(prop.Value) >= 4 {
				if parsed, err := time.Parse("2006", prop.Value[:4]); err == nil && parsed.Year()+3 > year {
					year = parsed.Year() + 3
				}
			}
		}
	}
	return time.Date(year, time.December, 31, 23, 59, 59, 0, time.UTC)
}

func replaceEventTimezone(cal *ical.Calendar, zone *ical.Component) {
	id, _ := zone.Props.Text(ical.PropTimezoneID)
	for i, child := range cal.Children {
		if child == nil || child.Name != ical.CompTimezone {
			continue
		}
		current, _ := child.Props.Text(ical.PropTimezoneID)
		if current == id {
			cal.Children[i] = cloneComponent(zone)
			return
		}
	}
	cal.Children = append(cal.Children, cloneComponent(zone))
}

// embeddedTimezones builds locations from the observances actually supplied by the calendar.
func embeddedTimezones(children []*ical.Component, horizon time.Time) map[string]embeddedTimezone {
	zones := make(map[string]embeddedTimezone)
	for _, child := range children {
		if child == nil || child.Name != ical.CompTimezone {
			continue
		}
		id, _ := child.Props.Text(ical.PropTimezoneID)
		if _, err := time.LoadLocation(id); err == nil {
			continue
		}
		if id == "" {
			continue
		}
		zone, err := embeddedLocation(child, id, horizon)
		if err == nil {
			zones[id] = zone
		}
	}
	return zones
}

func embeddedLocation(comp *ical.Component, id string, horizon time.Time) (embeddedTimezone, error) {
	var transitions []zoneTransition
	for _, rule := range comp.Children {
		if rule == nil || (rule.Name != ical.CompTimezoneStandard && rule.Name != ical.CompTimezoneDaylight) {
			continue
		}
		startProp := rule.Props.Get(ical.PropDateTimeStart)
		fromProp := rule.Props.Get(ical.PropTimezoneOffsetFrom)
		toProp := rule.Props.Get(ical.PropTimezoneOffsetTo)
		if startProp == nil || fromProp == nil || toProp == nil {
			return embeddedTimezone{}, fmt.Errorf("incomplete observance")
		}
		start, err := time.Parse("20060102T150405", startProp.Value)
		if err != nil {
			return embeddedTimezone{}, err
		}
		from, err := zoneOffset(fromProp.Value)
		if err != nil {
			return embeddedTimezone{}, err
		}
		to, err := zoneOffset(toProp.Value)
		if err != nil {
			return embeddedTimezone{}, err
		}
		add := func(wall time.Time) {
			transitions = append(transitions, zoneTransition{wall.Add(-time.Duration(from) * time.Second), from, to})
		}
		if prop := rule.Props.Get(ical.PropRecurrenceRule); prop != nil {
			option, err := rrule.StrToROption(prop.Value)
			if err != nil {
				return embeddedTimezone{}, err
			}
			option.Dtstart = start
			if option.Until.IsZero() && !horizon.Before(start) {
				option.Until = horizon // rrule-go otherwise stops unbounded rules after about 290 years.
			}
			r, err := rrule.NewRRule(*option)
			if err != nil {
				return embeddedTimezone{}, err
			}
			occurrences := r.Between(start, horizon, true)
			// Exchange uses 1601 DTSTART placeholders that do not match their RRULE.
			if start.Year() != 1601 || len(occurrences) > 0 && occurrences[0].Equal(start) {
				add(start)
			}
			for _, wall := range occurrences {
				if !wall.Equal(start) {
					add(wall)
				}
			}
		} else {
			add(start)
		}
		for _, prop := range rule.Props.Values(ical.PropRecurrenceDates) {
			for _, value := range strings.Split(prop.Value, ",") {
				wall, err := time.Parse("20060102T150405", value)
				if err != nil {
					return embeddedTimezone{}, err
				}
				if !wall.Equal(start) && !wall.After(horizon) {
					add(wall)
				}
			}
		}
	}
	if len(transitions) == 0 {
		return embeddedTimezone{}, fmt.Errorf("no observances")
	}
	sort.Slice(transitions, func(i, j int) bool { return transitions[i].at.Before(transitions[j].at) })
	for i := 1; i < len(transitions); i++ {
		if transitions[i].at.Equal(transitions[i-1].at) && transitions[i].to != transitions[i-1].to {
			return embeddedTimezone{}, fmt.Errorf("conflicting observances")
		}
	}
	data := timezoneData(transitions)
	loc, err := time.LoadLocationFromTZData(id, data)
	if err != nil {
		return embeddedTimezone{}, err
	}
	return embeddedTimezone{loc, transitions[0].at, comp}, nil
}

func zoneOffset(raw string) (int, error) {
	layout := "-0700"
	if len(raw) == 7 {
		layout = "-070000"
	}
	parsed, err := time.Parse(layout, raw)
	if err != nil {
		return 0, err
	}
	_, seconds := parsed.Zone()
	return seconds, nil
}

// timezoneData encodes explicit VTIMEZONE transitions as TZif v2 for Go's time.Location.
func timezoneData(transitions []zoneTransition) []byte {
	offsets := []int{transitions[0].from}
	index := func(offset int) byte {
		for i, value := range offsets {
			if value == offset {
				return byte(i)
			}
		}
		offsets = append(offsets, offset)
		return byte(len(offsets) - 1)
	}
	indices := make([]byte, len(transitions))
	for i, transition := range transitions {
		indices[i] = index(transition.to)
	}
	header := func(count, types int) []byte {
		b := make([]byte, 44)
		copy(b, "TZif2")
		binary.BigEndian.PutUint32(b[32:36], uint32(count))
		binary.BigEndian.PutUint32(b[36:40], uint32(types))
		binary.BigEndian.PutUint32(b[40:44], 3)
		return b
	}
	data := header(0, 1)
	data = appendZoneType(data, offsets[0])
	data = append(data, 'T', 'Z', 0)
	data = append(data, header(len(transitions), len(offsets))...)
	for _, transition := range transitions {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(transition.at.Unix()))
		data = append(data, b[:]...)
	}
	data = append(data, indices...)
	for _, offset := range offsets {
		data = appendZoneType(data, offset)
	}
	data = append(data, 'T', 'Z', 0, '\n', '\n')
	return data
}

func appendZoneType(data []byte, offset int) []byte {
	var b [6]byte
	binary.BigEndian.PutUint32(b[:4], uint32(int32(offset)))
	return append(data, b[:]...)
}

func customEventSource(comp *ical.Component, src calendarSource, zones map[string]embeddedTimezone) (*ical.Component, calendarSource, error) {
	start := comp.Props.Get(ical.PropDateTimeStart)
	if start == nil {
		return comp, src, nil
	}
	id := start.Params.Get(ical.ParamTimezoneID)
	if id == "" {
		return comp, src, nil
	}
	if _, err := time.LoadLocation(id); err == nil {
		return comp, src, nil
	}
	zone, ok := zones[id]
	if !ok {
		return nil, src, fmt.Errorf("unsupported time zone %q", id)
	}
	if _, err := time.Parse("20060102T150405", start.Value); err != nil {
		return nil, src, err
	}
	clean := cloneComponent(comp)
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropRecurrenceID, ical.PropExceptionDates, ical.PropRecurrenceDates} {
		for i := range clean.Props[name] {
			if clean.Props[name][i].Params.Get(ical.ParamTimezoneID) == id {
				clean.Props[name][i].Params.Del(ical.ParamTimezoneID)
			}
		}
	}
	src.location = zone.location
	src.timezone = id
	src.timezoneComponent = zone.component
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd} {
		prop := clean.Props.Get(name)
		if prop == nil || prop.Params.Get(ical.ParamValue) == string(ical.ValueDate) {
			continue
		}
		if other := comp.Props.Get(name).Params.Get(ical.ParamTimezoneID); other != id {
			if other == "" {
				continue
			}
			if _, err := time.LoadLocation(other); err != nil {
				return nil, src, fmt.Errorf("unsupported time zone %q", other)
			}
			continue
		}
		parsed, err := prop.DateTime(src.location)
		if err != nil || parsed.Before(zone.first) || parsed.In(zone.location).Format("20060102T150405") != prop.Value {
			return nil, src, fmt.Errorf("time zone %q has no valid observance for %s", id, prop.Value)
		}
	}
	return clean, src, nil
}

func resolveEmbeddedTime(value *time.Time, zone embeddedTimezone, id string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	wall := value.In(zone.location)
	if value.Location().String() == id {
		wall = *value
	}
	resolved := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(),
		wall.Second(), wall.Nanosecond(), zone.location)
	if candidate := value.In(zone.location); candidate.Format("20060102T150405") == wall.Format("20060102T150405") {
		resolved = candidate
	}
	if resolved.Before(zone.first) || resolved.Format("20060102T150405") != wall.Format("20060102T150405") {
		return nil, fmt.Errorf("time zone %q has no valid observance for %s", id, wall.Format("20060102T150405"))
	}
	return &resolved, nil
}
