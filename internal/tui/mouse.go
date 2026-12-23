package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type mouseTarget uint8

const (
	mouseCalendarPane mouseTarget = iota + 1
	mouseCalendarsPane
	mouseAgendaPane
	mouseDetailsPane
	mouseVideoCall
	mouseVideoCallCopy
	mouseLocationOpen
	mouseLocationCopy
	mouseEventURLOpen
	mouseEventURLCopy
	mouseCalendarDay
	mouseCalendarPreviousYear
	mouseCalendarPreviousMonth
	mouseCalendarNextMonth
	mouseCalendarNextYear
	mouseCalendarRow
	mouseAgendaItem
	mouseMinimapEvent
	mouseMinimapTime
	mouseMinimapAllDay
	mouseEventEditorRow
	mouseTodoEditorRow
	mouseEditScope
	mouseDeleteScope
	mouseChoiceOption
	mouseAttendeeRow
	mouseNotificationRow
	mouseSearchOption
	mouseTimeDigit
	mouseDateDay
	mouseDatePreviousYear
	mouseDatePreviousMonth
	mouseDateNextMonth
	mouseDateNextYear
	mouseDateToday
	mouseDateMultiDay
	mouseDateClear
	mouseDialogApply
	mouseDialogCancel
	mouseDeleteConfirm
)

type mouseRect struct {
	x      int
	y      int
	width  int
	height int
}

type mouseHit struct {
	rect  mouseRect
	kind  mouseTarget
	day   time.Time
	index int
	value string
}

type mouseState struct {
	hits []mouseHit
}

func (s *mouseState) reset() {
	s.hits = s.hits[:0]
}

func (s *mouseState) add(hit mouseHit) {
	if hit.rect.width > 0 && hit.rect.height > 0 {
		s.hits = append(s.hits, hit)
	}
}

func (s *mouseState) at(x, y int) (mouseHit, bool) {
	for i := len(s.hits) - 1; i >= 0; i-- {
		hit := s.hits[i]
		if x >= hit.rect.x && x < hit.rect.x+hit.rect.width && y >= hit.rect.y && y < hit.rect.y+hit.rect.height {
			return hit, true
		}
	}
	return mouseHit{}, false
}

func (m Model) addMouseHit(hit mouseHit) {
	if m.mouse != nil {
		m.mouse.add(hit)
	}
}

func (m Model) updateMouse(event tea.MouseEvent) (tea.Model, tea.Cmd) {
	if event.Button == tea.MouseButtonWheelUp {
		return m.Update(tea.KeyMsg{Type: tea.KeyUp})
	}
	if event.Button == tea.MouseButtonWheelDown {
		return m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if event.Action != tea.MouseActionPress || event.Button != tea.MouseButtonLeft || m.showHelpOverlay || m.mouse == nil {
		return m, nil
	}

	hit, ok := m.mouse.at(event.X, event.Y)
	if !ok {
		return m, nil
	}
	activeDialog := m.urlPicker != nil || m.deleteConfirm != nil ||
		(m.eventForm != nil && m.eventForm.hasActiveDialog()) ||
		(m.todoForm != nil && (m.todoForm.activeForm != nil || m.todoForm.datePicker != nil || m.todoForm.timeEditor != nil))
	if activeDialog && !mouseDialogTarget(hit.kind) {
		return m, nil
	}
	m.actionErr = ""

	switch hit.kind {
	case mouseCalendarPane:
		m.focusedPane = paneCalendar
	case mouseCalendarsPane:
		m.focusedPane = paneCalendars
	case mouseAgendaPane:
		m.focusedPane = paneAgenda
	case mouseDetailsPane:
		m.focusedPane = paneDetails
	case mouseVideoCall:
		m.actionErr = ""
		return m, openURL(hit.value, "video call")
	case mouseVideoCallCopy:
		m.actionErr = ""
		m.videoCallCopyURL = ""
		m.videoCallCopyFailed = false
		m.videoCallCopyStatusID++
		return m, copyVideoCall(hit.value, m.videoCallCopyStatusID)
	case mouseLocationOpen:
		m.actionErr = ""
		return m, openURL(hit.value, "location")
	case mouseLocationCopy:
		m.actionErr = ""
		m.locationCopyValue = ""
		m.locationCopyFailed = false
		m.locationCopyStatusID++
		return m, copyLocation(hit.value, m.locationCopyStatusID)
	case mouseEventURLOpen:
		m.actionErr = ""
		return m, openURL(hit.value, "URL")
	case mouseEventURLCopy:
		m.actionErr = ""
		m.urlFieldCopyValue = ""
		m.urlFieldCopyFailed = false
		m.urlFieldCopyStatusID++
		return m, copyURLField(hit.value, m.urlFieldCopyStatusID)
	case mouseCalendarDay:
		m.navigateToDate(hit.day)
		m.focusedPane = paneCalendar
		m.ensureEventSelectionValid()
	case mouseCalendarPreviousYear:
		m.focusedPane = paneCalendar
		m.navigateToDate(addMonthsClamped(m.selected, -12))
	case mouseCalendarPreviousMonth:
		m.focusedPane = paneCalendar
		m.navigateToDate(addMonthsClamped(m.selected, -1))
	case mouseCalendarNextMonth:
		m.focusedPane = paneCalendar
		m.navigateToDate(addMonthsClamped(m.selected, 1))
	case mouseCalendarNextYear:
		m.focusedPane = paneCalendar
		m.navigateToDate(addMonthsClamped(m.selected, 12))
	case mouseCalendarRow:
		if hit.index >= 0 && hit.index < len(m.calendarOrder) {
			m.focusedPane = paneCalendars
			m.temporaryFreeStart = time.Time{}
			m.calendarCursor = hit.index
			key := m.calendarOrder[hit.index]
			m.calendarVisibility[key] = !m.calendarVisibility[key]
			m.ensureEventSelectionValid()
		}
	case mouseAgendaItem:
		items := m.agendaItems()
		if hit.index < 0 || hit.index >= len(items) {
			break
		}
		selectedIndex := hit.index
		if !m.temporaryFreeStart.IsZero() {
			target := items[hit.index]
			m.temporaryFreeStart = time.Time{}
			selectedIndex = -1
			for i, item := range m.agendaItems() {
				matches := target.Event != nil && item.Day.Equal(target.Day) && sameEventOccurrence(item.Event, target.Event)
				if target.Todo != nil && item.Todo != nil {
					matches = target.Todo.UID == item.Todo.UID
				}
				if target.IsFree && item.IsFree {
					matches = target.Day.Equal(item.Day) && target.Start.Equal(item.Start) && target.End.Equal(item.End)
				}
				if matches {
					selectedIndex = i
					break
				}
			}
			if selectedIndex < 0 {
				break
			}
		}
		showDetails := m.focusedPane == paneAgenda && m.eventCursor == selectedIndex
		m.eventCursor = selectedIndex
		m.ensureEventSelectionValid()
		m.focusedPane = paneAgenda
		if showDetails {
			m.focusedPane = paneDetails
			m.detailScroll = 0
		}
	case mouseMinimapEvent:
		m.selectMinimapEvent(hit.index, hit.day)
	case mouseMinimapTime:
		m.selectMinimapHour(hit.day)
	case mouseMinimapAllDay:
		startHour, _ := m.cfg.MinimapHours()
		m.selectMinimapHour(time.Date(hit.day.Year(), hit.day.Month(), hit.day.Day(), startHour, 0, 0, 0, hit.day.Location()))
	case mouseEventEditorRow:
		if m.eventForm == nil {
			break
		}
		rows := m.eventEditorRows()
		if hit.index < 0 || hit.index >= len(rows) || !isEditorSelectable(rows[hit.index]) {
			break
		}
		m.eventForm.cursor = hit.index
		if m.toggleEventEditorBoolean() {
			break
		}
		return m, m.openEventEditorForm()
	case mouseTodoEditorRow:
		if m.todoForm == nil {
			break
		}
		rows := m.todoEditorRows()
		if hit.index < 0 || hit.index >= len(rows) || !isEditorSelectable(rows[hit.index]) {
			break
		}
		m.todoForm.cursor = hit.index
		if m.toggleTodoEditorBoolean() {
			break
		}
		return m, m.openTodoEditorForm()
	case mouseChoiceOption:
		if m.eventForm != nil && m.eventForm.choicePicker != nil {
			m.eventForm.choicePicker.choose(hit.index)
		} else if m.todoForm != nil && m.todoForm.choicePicker != nil {
			m.todoForm.choicePicker.choose(hit.index)
		}
	case mouseAttendeeRow:
		if m.eventForm != nil {
			cycleAttendeeState(m.eventForm.attendeeManager, hit.index)
		}
	case mouseNotificationRow:
		if m.eventForm != nil && m.eventForm.notificationManager != nil {
			m.eventForm.notificationManager.cycle(hit.index)
		}
	case mouseSearchOption:
		if m.eventForm != nil && m.eventForm.searchPicker != nil {
			picker := m.eventForm.searchPicker
			if hit.index >= 0 && hit.index < len(picker.filtered) {
				picker.cursor = hit.index
				picker.ensureVisible()
				picker.selected = picker.options[picker.filtered[hit.index]].value
			}
		}
	case mouseTimeDigit:
		if editor := m.activeTimeEditor(); editor != nil && hit.index >= 0 && hit.index < editor.slotCount {
			editor.cursor = hit.index
		}
	case mouseDateDay:
		if picker := m.activeDatePicker(); picker != nil {
			picker.selectByMouse(hit.day)
		}
	case mouseDatePreviousYear:
		if picker := m.activeDatePicker(); picker != nil {
			picker.moveMonth(-12)
		}
	case mouseDatePreviousMonth:
		if picker := m.activeDatePicker(); picker != nil {
			picker.moveMonth(-1)
		}
	case mouseDateNextMonth:
		if picker := m.activeDatePicker(); picker != nil {
			picker.moveMonth(1)
		}
	case mouseDateNextYear:
		if picker := m.activeDatePicker(); picker != nil {
			picker.moveMonth(12)
		}
	case mouseDateToday:
		if picker := m.activeDatePicker(); picker != nil {
			picker.selectToday()
		}
	case mouseDateMultiDay:
		if picker := m.activeDatePicker(); picker != nil && !picker.singleDate {
			picker.toggleRange()
		}
	case mouseDateClear:
		if picker := m.activeDatePicker(); picker != nil && picker.clearable {
			picker.cleared = true
		}
	case mouseDialogApply:
		if m.eventForm != nil && m.eventForm.hasActiveFieldDialog() {
			return m, m.applyEventDialog()
		}
		if m.todoForm != nil && m.todoForm.hasActiveFieldDialog() {
			return m, m.applyTodoDialog()
		}
	case mouseDialogCancel:
		if m.eventForm != nil && m.eventForm.hasActiveFieldDialog() {
			m.eventForm.cancelActive()
		} else if m.todoForm != nil && m.todoForm.hasActiveFieldDialog() {
			m.todoForm.cancelActive()
		}
	case mouseEditScope:
		if m.eventForm != nil && m.eventForm.activeKey == "edit-scope" {
			m.eventForm.editScope = hit.value
			m.eventForm.activeForm = nil
			m.eventForm.activeKey = ""
			m.eventForm.backup = nil
		}
	case mouseDeleteScope:
		if m.deleteConfirm != nil && m.deleteConfirm.stage == "scope" {
			m.deleteConfirm.scope = hit.value
			return m.finishDeleteConfirm()
		}
	case mouseDeleteConfirm:
		if m.deleteConfirm != nil && m.deleteConfirm.stage == "confirm" {
			m.deleteConfirm.confirm = hit.value == "true"
			return m.finishDeleteConfirm()
		}
	}
	return m, nil
}

func mouseDialogTarget(kind mouseTarget) bool {
	switch kind {
	case mouseEditScope, mouseDeleteScope, mouseDeleteConfirm,
		mouseChoiceOption, mouseAttendeeRow, mouseNotificationRow, mouseSearchOption,
		mouseTimeDigit, mouseDateDay, mouseDatePreviousYear, mouseDatePreviousMonth, mouseDateNextMonth, mouseDateNextYear,
		mouseDateToday, mouseDateMultiDay, mouseDateClear, mouseDialogApply, mouseDialogCancel:
		return true
	default:
		return false
	}
}

func (m Model) activeDatePicker() *dateRangePicker {
	if m.eventForm != nil && m.eventForm.datePicker != nil {
		return m.eventForm.datePicker
	}
	if m.todoForm != nil {
		return m.todoForm.datePicker
	}
	return nil
}

func (m Model) activeTimeEditor() *timeRangeEditor {
	if m.eventForm != nil && m.eventForm.timeEditor != nil {
		return m.eventForm.timeEditor
	}
	if m.todoForm != nil {
		return m.todoForm.timeEditor
	}
	return nil
}
