package radar

import (
	"encoding/json"
	"testing"
)

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := []struct {
		from   string
		months int
		want   string
	}{
		{"2026-01-15", 9, "2026-10-15"},
		{"2026-05-31", 9, "2027-02-28"}, // no 31 Feb: last day, not 3 March
		{"2027-05-31", 9, "2028-02-29"}, // leap year
		{"2026-03-31", 1, "2026-04-30"},
		{"2026-04-30", 9, "2027-01-30"},
		{"2026-12-31", 15, "2028-03-31"},
		{"2026-08-29", 6, "2027-02-28"},
	}
	for _, c := range cases {
		if got := MustDate(c.from).AddMonths(c.months).String(); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.from, c.months, got, c.want)
		}
	}
}

func TestDaysUntil(t *testing.T) {
	a := MustDate("2026-12-01")
	if d := a.DaysUntil(MustDate("2026-12-31")); d != 30 {
		t.Errorf("got %d", d)
	}
	if d := a.DaysUntil(MustDate("2026-11-30")); d != -1 {
		t.Errorf("got %d", d)
	}
	if d := MustDate("2026-03-01").DaysUntil(MustDate("2027-03-01")); d != 365 {
		t.Errorf("got %d", d)
	}
}

func TestParseDateRefusesImpossibleDays(t *testing.T) {
	for _, bad := range []string{"2026-02-30", "2027-02-29", "31/12/2026", "2026-13-01"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if d, err := ParseDate(" "); err != nil || !d.Zero() {
		t.Errorf("blank should be zero date, got %v %v", d, err)
	}
	var d Date
	if err := json.Unmarshal([]byte(`"2028-02-29"`), &d); err != nil || d.String() != "2028-02-29" {
		t.Errorf("json round trip: %v %v", d, err)
	}
}

func TestParseAmount(t *testing.T) {
	good := map[string]Amount{
		"12,345.67": 1234567, "12345.6": 1234560, "12345": 1234500, "": 0,
		"0.05": 5, ".5": 50, "-10.00": -1000, "1 000 000": 100000000,
	}
	for in, want := range good {
		got, err := ParseAmount(in)
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"1.234", "12.", "abc", "1e5", "1.2.3", "100000000000000000000"} {
		if _, err := ParseAmount(bad); err == nil {
			t.Errorf("ParseAmount(%q) accepted", bad)
		}
	}
	if s := Amount(-5).String(); s != "-0.05" {
		t.Errorf("String = %s", s)
	}
	if s := Amount(1234567).String(); s != "12345.67" {
		t.Errorf("String = %s", s)
	}
}

func TestAmountJSON(t *testing.T) {
	var a Amount
	if err := json.Unmarshal([]byte(`"100.10"`), &a); err != nil || a != 10010 {
		t.Fatalf("string: %d %v", a, err)
	}
	if err := json.Unmarshal([]byte(`250`), &a); err != nil || a != 25000 {
		t.Fatalf("integer: %d %v", a, err)
	}
	if err := json.Unmarshal([]byte(`0.1`), &a); err == nil {
		t.Fatal("a float amount must be refused")
	}
	raw, _ := json.Marshal(Amount(10010))
	if string(raw) != `"100.10"` {
		t.Fatalf("marshal: %s", raw)
	}
}

func TestPercent(t *testing.T) {
	if p := Percent(1, 3); p != 33 {
		t.Errorf("got %d", p)
	}
	if p := Percent(5, 0); p != 0 {
		t.Errorf("got %d", p)
	}
	if p := Percent(9, 5); p != 100 {
		t.Errorf("got %d", p)
	}
}

func TestValidateSettings(t *testing.T) {
	ok := Settings{RealisationMonths: 9, RealisationMonthsINR: 12, Tiers: []int{90, 30, 7}, IEC: "AB12345678"}
	if err := ValidateSettings(ok); err != nil {
		t.Fatal(err)
	}
	bad := []Settings{
		{RealisationMonths: 0, RealisationMonthsINR: 12, Tiers: []int{30}},
		{RealisationMonths: 9, RealisationMonthsINR: 0, Tiers: []int{30}},
		{RealisationMonths: 9, RealisationMonthsINR: 61, Tiers: []int{30}},
		{RealisationMonths: 9, RealisationMonthsINR: 12},
		{RealisationMonths: 9, RealisationMonthsINR: 12, Tiers: []int{400}},
		{RealisationMonths: 9, RealisationMonthsINR: 12, Tiers: []int{30}, IEC: "short"},
	}
	for i, s := range bad {
		if err := ValidateSettings(s); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if got := normaliseTiers([]int{7, 90, 30, 30, -1}); len(got) != 3 || got[0] != 90 || got[2] != 7 {
		t.Errorf("tiers %v", got)
	}
}
