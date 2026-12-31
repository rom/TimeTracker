package domain

// How the application presents itself: where the navigation sits, how a clock
// and a date are written, and which hours the day pane covers.
//
// These live in the domain rather than in the web layer because they are
// validated in one place and read in three - the settings form, the page shell
// and the timeline builder - and because an unrecognised value must degrade to
// a known one rather than reaching a template as a mystery string.

// NavPosition is where the main navigation sits.
type NavPosition string

const (
	// NavTop is the horizontal bar across the head of the page.
	NavTop NavPosition = "top"
	// NavLeft is a vertical rail down the side. It fits more items without
	// crowding and keeps them in a fixed order, which is what makes it worth
	// offering once the navigation has ten entries in it.
	NavLeft NavPosition = "left"
)

// NavPositions are the choices, in the order the form offers them.
var NavPositions = []NavPosition{NavTop, NavLeft}

// Valid reports whether this is a position the stylesheet knows how to draw.
func (p NavPosition) Valid() bool {
	return p == NavTop || p == NavLeft
}

// OrDefault degrades an unrecognised value to the top bar rather than to
// nothing: a page whose navigation has no layout at all is unusable, and a
// stored value nobody recognises should not be able to cause that.
func (p NavPosition) OrDefault() NavPosition {
	if p.Valid() {
		return p
	}
	return NavTop
}

// MessageKey is the catalogue key naming this position.
func (p NavPosition) MessageKey() string { return "settings.nav." + string(p.OrDefault()) }

// ClockFormat is whether times are written on a 24- or 12-hour clock.
type ClockFormat string

const (
	// ClockAuto follows the interface language. It is the default because it is
	// what the application did before the setting existed, and an upgrade must
	// not silently reformat every time on every screen.
	ClockAuto ClockFormat = "auto"
	// Clock24 and Clock12 override the language. Somebody reading a Swedish
	// interface may still want a 12-hour clock, and somebody reading an English
	// one may want 24; neither preference follows from the other.
	Clock24 ClockFormat = "24h" // 17:30
	Clock12 ClockFormat = "12h" // 5:30 pm
)

// ClockFormats are the choices, in the order the form offers them.
var ClockFormats = []ClockFormat{ClockAuto, Clock24, Clock12}

// Valid reports whether this is a format the renderer knows.
func (c ClockFormat) Valid() bool {
	return c == ClockAuto || c == Clock24 || c == Clock12
}

// OrDefault degrades an unrecognised value to following the language, which is
// what every screen did before the setting existed.
func (c ClockFormat) OrDefault() ClockFormat {
	if c.Valid() {
		return c
	}
	return ClockAuto
}

// MessageKey is the catalogue key naming this format.
func (c ClockFormat) MessageKey() string { return "settings.clock." + string(c.OrDefault()) }

// DateFormat is the order a date's parts are written in.
type DateFormat string

const (
	// DateAuto follows the interface language.
	DateAuto DateFormat = "auto"
	// DateISO is 2026-08-19: the Swedish everyday format, unambiguous
	// everywhere, and what this application used before the setting existed.
	DateISO DateFormat = "iso"
	// DateDMY is 19/08/2026 and DateMDY is 08/19/2026. Both are offered because
	// both are what somebody's accounting department asks for; neither is a
	// default, because 03/04 is genuinely ambiguous between them and a
	// timesheet is not the place to guess.
	DateDMY DateFormat = "dmy"
	// DateMDY is the American order. It shares DateDMY's doc comment above
	// because the pair only makes sense read together.
	DateMDY DateFormat = "mdy"
)

// DateFormats are the choices, in the order the form offers them.
var DateFormats = []DateFormat{DateAuto, DateISO, DateDMY, DateMDY}

// Valid reports whether this is a format the renderer knows.
func (d DateFormat) Valid() bool {
	switch d {
	case DateAuto, DateISO, DateDMY, DateMDY:
		return true
	default:
		return false
	}
}

// OrDefault degrades an unrecognised value to following the language rather
// than guessing between the two ambiguous orders.
func (d DateFormat) OrDefault() DateFormat {
	if d.Valid() {
		return d
	}
	return DateAuto
}

// MessageKey is the catalogue key naming this format.
func (d DateFormat) MessageKey() string { return "settings.date." + string(d.OrDefault()) }

// DayOverflow is what the day pane does with time recorded outside its window.
type DayOverflow string

const (
	// DayOverflowExpand grows the pane until everything fits. Right for somebody
	// who works late once a month; wrong for somebody who does it nightly, whose
	// ordinary day then lives in the top third of the pane every day.
	DayOverflowExpand DayOverflow = "expand"
	// DayOverflowArrows keeps the window fixed and marks what falls outside it,
	// so the scale of an ordinary hour never changes.
	DayOverflowArrows DayOverflow = "arrows"
)

// DayOverflows are the choices, in the order the form offers them.
var DayOverflows = []DayOverflow{DayOverflowExpand, DayOverflowArrows}

// Valid reports whether this is a behaviour the timeline builder implements.
func (o DayOverflow) Valid() bool {
	return o == DayOverflowExpand || o == DayOverflowArrows
}

// OrDefault degrades to expanding the pane, which is what the day view did
// before the setting existed: an unrecognised value must not be able to hide
// somebody's evening work behind an arrow they were never shown.
func (o DayOverflow) OrDefault() DayOverflow {
	if o.Valid() {
		return o
	}
	return DayOverflowExpand
}

// MessageKey is the catalogue key naming this behaviour.
func (o DayOverflow) MessageKey() string { return "settings.overflow." + string(o.OrDefault()) }

// DayWindow is the pane's default range of hours.
type DayWindow struct {
	StartHour int
	EndHour   int
}

// DefaultDayWindow is a working day: eight in the morning to six in the evening.
// It is what the timeline was hard-coded to before this was configurable.
var DefaultDayWindow = DayWindow{StartHour: 8, EndHour: 18}

// NormaliseDayWindow clamps a stored or submitted window to something drawable.
//
// A window must lie inside a day and must not be empty. Rather than refusing -
// which would let one bad row make the day screen unreachable - an impossible
// window falls back to the default, and a merely reversed one is put the right
// way round, because "6 to 18" typed as "18 to 6" is a slip with an obvious
// intent.
func NormaliseDayWindow(start, end int) DayWindow {
	if start > end {
		start, end = end, start
	}
	if start < 0 || end > 24 || start >= end {
		return DefaultDayWindow
	}
	return DayWindow{StartHour: start, EndHour: end}
}

// TimesheetOrder is the direction a compiled timesheet's days run in.
//
// A presentation choice like the rest of this file, and an instance-wide one
// rather than a personal preference: it is a property of the document that
// leaves the building, not of whoever presses the button. A client who gets
// one timesheet oldest-first and the next newest-first will ask which is
// right.
type TimesheetOrder string

// The two directions. Oldest-first is the default, and the zero value, because
// it is what every export produced before the choice existed.
const (
	TimesheetAscending  TimesheetOrder = "asc"
	TimesheetDescending TimesheetOrder = "desc"
)

// Descending reports whether the newest day comes first.
//
// Asked this way round rather than Ascending, because ascending is both the
// default and the zero value: a caller that forgets to ask gets the order the
// application has always produced.
func (o TimesheetOrder) Descending() bool { return o == TimesheetDescending }

// OrDefault reduces anything unrecognised to ascending, as the rest of this
// file does: a mistyped query string is not worth an error page.
func (o TimesheetOrder) OrDefault() TimesheetOrder {
	if o == TimesheetDescending {
		return TimesheetDescending
	}
	return TimesheetAscending
}
