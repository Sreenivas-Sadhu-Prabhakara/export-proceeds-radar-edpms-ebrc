package radar

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone. A shipping bill date, a
// remittance value date and a realisation deadline are all days printed on a
// piece of paper; carrying a time.Time around for them is how an exporter ends
// up a day out on a deadline.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ISO is the only format read or written: what an <input type="date"> sends
// and what a spreadsheet sorts correctly.
const ISO = "2006-01-02"

// NewDate normalises as it builds, so NewDate(2026, 2, 30) is 2 March.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

// Today is the local calendar day on the exporter's own machine.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

func (d Date) t() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// Zero reports a date that was never set.
func (d Date) Zero() bool { return d == Date{} }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.t().Format(ISO)
}

func (d Date) Before(o Date) bool { return d.t().Before(o.t()) }
func (d Date) After(o Date) bool  { return d.t().After(o.t()) }

// AddDays moves forward (or back, for a negative n) by whole days.
func (d Date) AddDays(n int) Date { return fromTime(d.t().AddDate(0, 0, n)) }

// AddMonths moves by whole calendar months and clamps to the last day of the
// target month, so 31 May plus nine months is the last day of February, not
// 2 or 3 March as time.AddDate would make it. Clamping gives the earlier of the
// two readings, which is the safe side of a deadline.
func (d Date) AddMonths(n int) Date {
	first := time.Date(d.Year, d.Month, 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	day := d.Day
	if day > last {
		day = last
	}
	return NewDate(first.Year(), first.Month(), day)
}

// DaysUntil counts whole days from d to o: positive when o is later.
func (d Date) DaysUntil(o Date) int {
	return int(o.t().Sub(d.t()).Hours() / 24)
}

// ParseDate reads YYYY-MM-DD and refuses a day that is not in its month. An
// empty string is the zero date, which a form legitimately sends.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil || t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date in YYYY-MM-DD form", raw)
	}
	return fromTime(t), nil
}

// MustDate is for tests and literals in this repository.
func MustDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a date must be a string in YYYY-MM-DD form, not %s", string(raw))
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
