package netmeter

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone.
//
// Every date in this tool is a day somebody wrote on a form or read off a
// receipt: the day the feasibility application was submitted, the day the
// DISCOM asked for the structural stability certificate, the day the meter was
// fitted. None of them is an instant in time, and turning them into one is how
// an SLA count quietly drifts by a day when the machine's zone changes.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// NewDate builds a date, normalising an out-of-range day the way the calendar
// does (31 April becomes 1 May).
func NewDate(year int, month time.Month, day int) Date {
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Today is the local calendar day on the machine the tool runs on.
func Today() Date {
	now := time.Now()
	return Date{Year: now.Year(), Month: now.Month(), Day: now.Day()}
}

// Zero reports whether the date was never set. An unset date is not 1 January
// of year zero — it is "nobody has told this tool yet", and the difference
// matters: a stage with no recorded start date has no SLA position at all,
// which must never be shown as a comfortable one.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

func (d Date) time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// String is ISO yyyy-mm-dd, the only unambiguous way to write a date for a
// reader who may be Indian, and the format every <input type="date"> speaks.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.time().Format("2006-01-02")
}

// MarshalJSON writes the date as "yyyy-mm-dd", or null when unset.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.Zero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON accepts "yyyy-mm-dd", null, or the empty string.
func (d *Date) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*d = Date{}
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return fmt.Errorf("a date must be written \"yyyy-mm-dd\": %w", err)
	}
	parsed, err := ParseDate(text)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// ParseDate reads yyyy-mm-dd. An empty string is the zero date, not an error:
// most dates in an application are legitimately not known yet.
func ParseDate(text string) (Date, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return Date{}, nil
	}
	t, err := time.Parse("2006-01-02", trimmed)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date written as yyyy-mm-dd", trimmed)
	}
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}, nil
}

// Before, After and Equal compare two calendar days.
func (d Date) Before(other Date) bool { return d.time().Before(other.time()) }
func (d Date) After(other Date) bool  { return d.time().After(other.time()) }
func (d Date) Equal(other Date) bool  { return d == other }

// DaysUntil counts calendar days from d to other: negative if other is earlier.
//
// This is elapsed days, not inclusive days. A stage opened and closed on the
// same day took nought days, not one. That choice is stated in the interface
// and in the README, because an SLA of "fifteen days from a complete
// application" is read the same way by everyone and the tool must not quietly
// add a day to it.
func (d Date) DaysUntil(other Date) int {
	return int(other.time().Sub(d.time()).Hours() / 24)
}

// AddDays returns the day n days later.
func (d Date) AddDays(n int) Date {
	t := d.time().AddDate(0, 0, n)
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Stamp is a recording time: when this tool wrote an entry down, as opposed to
// the day the entry says something happened. The two are always separate
// fields in the history, because a delay complaint rests on being able to show
// both — what the date on the paper was, and when it was entered here.
type Stamp struct {
	time.Time
}

// Now is the recording time for a new entry.
func Now() Stamp { return Stamp{time.Now().UTC().Truncate(time.Second)} }

// MarshalJSON writes RFC 3339 in UTC.
func (s Stamp) MarshalJSON() ([]byte, error) {
	if s.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(s.UTC().Format(time.RFC3339))
}

// UnmarshalJSON reads RFC 3339, or null for an entry written before stamps
// existed in the file.
func (s *Stamp) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*s = Stamp{}
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return fmt.Errorf("a recording time must be RFC 3339: %w", err)
	}
	if strings.TrimSpace(text) == "" {
		*s = Stamp{}
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return fmt.Errorf("%q is not a recording time in RFC 3339: %w", text, err)
	}
	*s = Stamp{parsed.UTC()}
	return nil
}
