package netmeter

import (
	"encoding/json"
	"testing"
	"time"
)

// TestDaysUntil pins the counting convention the whole SLA clock rests on:
// elapsed calendar days, so a stage opened and closed on one day took nought
// days. Getting this wrong by one would add a day to every stage in the tool.
func TestDaysUntil(t *testing.T) {
	cases := []struct {
		name     string
		from, to Date
		want     int
	}{
		{"the same day", day(2026, time.March, 2), day(2026, time.March, 2), 0},
		{"the next day", day(2026, time.March, 2), day(2026, time.March, 3), 1},
		{"across a month", day(2026, time.January, 25), day(2026, time.February, 4), 10},
		{"across a year", day(2025, time.December, 28), day(2026, time.January, 4), 7},
		{"across 29 February", day(2024, time.February, 27), day(2024, time.March, 1), 3},
		{"across a non-leap February", day(2026, time.February, 27), day(2026, time.March, 1), 2},
		{"backwards", day(2026, time.March, 10), day(2026, time.March, 2), -8},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.from.DaysUntil(tc.to); got != tc.want {
				t.Errorf("%s to %s = %d days, want %d", tc.from, tc.to, got, tc.want)
			}
		})
	}
}

func TestParseDate(t *testing.T) {
	if parsed, err := ParseDate("  2026-02-28 "); err != nil || parsed != day(2026, time.February, 28) {
		t.Errorf("ParseDate = %s, %v", parsed, err)
	}
	// An empty date is "not known yet", which is a real state in an
	// application, not an error.
	if parsed, err := ParseDate(""); err != nil || !parsed.Zero() {
		t.Errorf("an empty date gave %s, %v; want the zero date and no error", parsed, err)
	}
	for _, bad := range []string{"28-02-2026", "2026/02/28", "2026-02-30", "today", "2026-13-01"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q was accepted as a date", bad)
		}
	}
}

func TestDateJSONRoundTrip(t *testing.T) {
	type holder struct {
		When Date `json:"when"`
	}
	raw, err := json.Marshal(holder{When: day(2026, time.July, 4)})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"when":"2026-07-04"}` {
		t.Errorf("encoded as %s", raw)
	}

	var back holder
	if err := json.Unmarshal([]byte(`{"when":"2026-07-04"}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.When != day(2026, time.July, 4) {
		t.Errorf("decoded as %s", back.When)
	}

	// An unset date is null both ways, never 1 January year zero.
	raw, _ = json.Marshal(holder{})
	if string(raw) != `{"when":null}` {
		t.Errorf("an unset date encoded as %s", raw)
	}
	back = holder{}
	if err := json.Unmarshal([]byte(`{"when":null}`), &back); err != nil || !back.When.Zero() {
		t.Errorf("null decoded as %s, %v", back.When, err)
	}
	if err := json.Unmarshal([]byte(`{"when":"4 July"}`), &back); err == nil {
		t.Error("a malformed date was accepted by the decoder")
	}
}

func TestAddDaysAndCompare(t *testing.T) {
	start := day(2026, time.February, 26)
	if got := start.AddDays(3); got != day(2026, time.March, 1) {
		t.Errorf("26 February plus 3 days = %s", got)
	}
	if !start.Before(day(2026, time.March, 1)) || !day(2026, time.March, 1).After(start) {
		t.Error("date comparison is wrong")
	}
	if !start.Equal(day(2026, time.February, 26)) {
		t.Error("equal dates do not compare equal")
	}
	if NewDate(2026, time.April, 31) != day(2026, time.May, 1) {
		t.Error("an out-of-range day does not normalise the way the calendar does")
	}
}

func TestStampJSON(t *testing.T) {
	stamp := Stamp{time.Date(2026, time.March, 2, 10, 30, 0, 0, time.UTC)}
	raw, err := json.Marshal(stamp)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"2026-03-02T10:30:00Z"` {
		t.Errorf("stamp encoded as %s", raw)
	}
	var back Stamp
	if err := json.Unmarshal(raw, &back); err != nil || !back.Equal(stamp.Time) {
		t.Errorf("stamp decoded as %s, %v", back, err)
	}
	if err := json.Unmarshal([]byte(`null`), &back); err != nil || !back.IsZero() {
		t.Errorf("null stamp decoded as %s, %v", back, err)
	}
}
