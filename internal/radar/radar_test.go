package radar

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func amt(s string) Amount {
	a, err := ParseAmount(s)
	if err != nil {
		panic(err)
	}
	return a
}

func mustBill(t *testing.T, r *Register, b Bill) Bill {
	t.Helper()
	saved, err := r.PutBill(b, "")
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func mustRem(t *testing.T, r *Register, rem Remittance) {
	t.Helper()
	if _, err := r.PutRemittance(rem, ""); err != nil {
		t.Fatal(err)
	}
}

func bill(number, date, cur, value string) Bill {
	return Bill{Port: "INNSA1", Number: number, Date: MustDate(date), Buyer: "Acme GmbH", Currency: cur, Value: amt(value)}
}

func TestDueDateDefaultOverrideAndExtension(t *testing.T) {
	r := New()
	b := mustBill(t, r, bill("1001", "2026-05-31", "USD", "1000"))
	if due, _ := r.DueDate(b); due.String() != "2027-02-28" {
		t.Errorf("default due %s", due)
	}
	b.ExportDate = MustDate("2026-06-02")
	if due, _ := r.DueDate(b); due.String() != "2027-03-02" {
		t.Errorf("export date should drive the clock, got %s", due)
	}
	b.RealisationMonths = 15
	if due, basis := r.DueDate(b); due.String() != "2027-09-02" || !strings.Contains(basis, "this bill") {
		t.Errorf("override: %s %s", due, basis)
	}
	b.ExtendedTo = MustDate("2027-12-31")
	if due, basis := r.DueDate(b); due.String() != "2027-12-31" || basis != "extended by the AD bank" {
		t.Errorf("extension: %s %s", due, basis)
	}
	// An "extension" earlier than the period itself changes nothing.
	b.ExtendedTo = MustDate("2027-01-01")
	if due, _ := r.DueDate(b); due.String() != "2027-09-02" {
		t.Errorf("earlier extension should be ignored, got %s", due)
	}
	r.Settings.RealisationMonths = 15
	b.RealisationMonths, b.ExtendedTo = 0, Date{}
	if due, _ := r.DueDate(b); due.String() != "2027-09-02" {
		t.Errorf("register setting: %s", due)
	}
}

func TestRupeePeriodAndUnsettledWindow(t *testing.T) {
	r := New()
	if r.Settings.RealisationMonths != 9 || r.Settings.RealisationMonthsINR != 12 {
		t.Fatalf("defaults are %d and %d months", r.Settings.RealisationMonths, r.Settings.RealisationMonthsINR)
	}

	// First proviso to Regulation 5(1) of the 2026 Regulations: twelve months
	// where the export is invoiced in rupees. On the general nine months this
	// bill would be called overdue three months before it is.
	inr := mustBill(t, r, bill("3001", "2026-10-10", "INR", "500000"))
	due, basis := r.DueDate(inr)
	if due.String() != "2027-10-10" || !strings.Contains(basis, "INR") {
		t.Errorf("rupee bill: due %s, basis %q", due, basis)
	}
	usd := mustBill(t, r, bill("3002", "2026-10-10", "USD", "5000"))
	if due, _ := r.DueDate(usd); due.String() != "2027-07-10" {
		t.Errorf("foreign-currency bill: due %s", due)
	}
	// A period set on the bill still beats the currency.
	own := bill("3003", "2026-10-10", "INR", "500000")
	own.RealisationMonths = 6
	own = mustBill(t, r, own)
	if due, b := r.DueDate(own); due.String() != "2027-04-10" || !strings.Contains(b, "this bill") {
		t.Errorf("per-bill period: due %s, basis %q", due, b)
	}
	// An editable setting, not a constant: a changed rupee period moves the date.
	r.Settings.RealisationMonthsINR = 15
	if due, _ := r.DueDate(inr); due.String() != "2028-01-10" {
		t.Errorf("rupee setting not honoured: %s", due)
	}
	r.Settings.RealisationMonthsINR = DefaultRealisationMonthsINR

	// Shipments exported in the 15-then-9-months window: the tool must not
	// quietly pick a period for them.
	for i, d := range []string{"2025-11-13", "2026-06-05", "2026-09-30"} {
		b := mustBill(t, r, bill(fmt.Sprintf("31%02d", i), d, "USD", "1000"))
		if !r.PeriodUnsettled(b) {
			t.Errorf("%s should be flagged as unsettled", d)
		}
	}
	for i, d := range []string{"2025-11-12", "2026-10-01"} {
		b := mustBill(t, r, bill(fmt.Sprintf("32%02d", i), d, "USD", "1000"))
		if r.PeriodUnsettled(b) {
			t.Errorf("%s is outside the window and should not be flagged", d)
		}
	}

	// Either the exporter's own period or an extension that governs the due
	// date settles it.
	set := bill("3301", "2026-01-15", "USD", "1000")
	set.RealisationMonths = 15
	if r.PeriodUnsettled(mustBill(t, r, set)) {
		t.Error("a period set on the bill settles it")
	}
	ext := bill("3302", "2026-01-15", "USD", "1000")
	ext.ExtendedTo = MustDate("2027-06-30")
	ext = mustBill(t, r, ext)
	if r.PeriodUnsettled(ext) {
		t.Error("an extension that governs the due date settles it")
	}
	// An extension earlier than the period itself does not govern, so the
	// caveat stands.
	ext.ExtendedTo = MustDate("2026-02-01")
	if !r.PeriodUnsettled(ext) {
		t.Error("an extension that is ignored must not settle the period")
	}

	// The caveat has to reach the exporter, next to the countdown.
	window := mustBill(t, r, bill("3401", "2026-03-10", "USD", "2000"))
	row := r.Assess(window, MustDate("2026-07-01"))
	if !row.PeriodUnsettled {
		t.Fatal("the row must carry the unsettled flag")
	}
	caveat := false
	for _, a := range row.Actions {
		if strings.Contains(a, "is not settled") {
			caveat = true
		}
	}
	if !caveat {
		t.Errorf("the unconfirmed period must show in the actions: %v", row.Actions)
	}
	if plain := r.Assess(usd, MustDate("2026-11-01")); plain.PeriodUnsettled || len(plain.Actions) != 0 {
		t.Errorf("a bill outside the window gets no caveat: %+v", plain.Actions)
	}
}

func TestStagesAtTierBoundaries(t *testing.T) {
	r := New()                                                     // tiers 90, 30, 7; 9 months
	b := mustBill(t, r, bill("2001", "2026-01-10", "USD", "5000")) // due 2026-10-10
	due := MustDate("2026-10-10")
	cases := []struct {
		asOf  Date
		stage Stage
		level Level
		tier  int
	}{
		{due.AddDays(-91), StageOpen, Green, 0},
		{due.AddDays(-90), StageWatch, Amber, 90},
		{due.AddDays(-31), StageWatch, Amber, 90},
		{due.AddDays(-30), StageWatch, Amber, 30},
		{due.AddDays(-8), StageWatch, Amber, 30},
		{due.AddDays(-7), StageUrgent, Red, 7},
		{due, StageUrgent, Red, 7}, // realisation on the due date is in time
		{due.AddDays(1), StageOverdue, Red, 0},
	}
	for _, c := range cases {
		row := r.Assess(b, c.asOf)
		if row.Stage != c.stage || row.Level != c.level || row.Tier != c.tier {
			t.Errorf("as of %s: got %s/%s/%d, want %s/%s/%d", c.asOf, row.Stage, row.Level, row.Tier, c.stage, c.level, c.tier)
		}
	}
	if row := r.Assess(b, due.AddDays(40)); row.DaysToDue != -40 || !strings.Contains(row.Actions[0], "Overdue by 40 days") {
		t.Errorf("overdue row: %+v", row)
	}
}

func TestStaggeredPaymentsAcrossBills(t *testing.T) {
	r := New()
	a := mustBill(t, r, bill("3001", "2026-02-01", "USD", "10000"))
	b := mustBill(t, r, bill("3002", "2026-03-01", "USD", "4000"))
	// One wire paying part of A, then one wire clearing A and B together.
	mustRem(t, r, Remittance{ID: "IRM-1", Date: MustDate("2026-05-01"), Currency: "USD", Amount: amt("6000"),
		Allocations: []Allocation{{BillID: a.ID, Amount: amt("6000")}}})
	mustRem(t, r, Remittance{ID: "IRM-2", Date: MustDate("2026-11-20"), Currency: "USD", Amount: amt("8000"),
		Allocations: []Allocation{{BillID: a.ID, Amount: amt("4000")}, {BillID: b.ID, Amount: amt("4000")}}})

	mid := r.Assess(a, MustDate("2026-06-01"))
	if mid.Realised != amt("6000") || mid.Outstanding != amt("4000") || mid.Percent != 60 || mid.Stage != StageOpen {
		t.Errorf("mid: %+v", mid)
	}
	if !strings.Contains(strings.Join(mid.Actions, " "), "Part realised (60%)") {
		t.Errorf("part-realised nudge missing: %v", mid.Actions)
	}
	// A was due 2026-11-01 and completed on 2026-11-20: realised, but late.
	end := r.Assess(a, MustDate("2026-12-01"))
	if end.Stage != StageClosing || end.Outstanding != 0 || end.RealisedOn.String() != "2026-11-20" || !end.RealisedLate {
		t.Errorf("end: %+v", end)
	}
	// A was exported 2026-02-01, inside the window where RBI's general period
	// went to fifteen months and back, so "late" carries its own caveat.
	if len(end.Actions) != 4 { // late, period unconfirmed, EDPMS, eBRC
		t.Errorf("actions: %v", end.Actions)
	}
	// B was due 2026-12-01: realised in time.
	rb := r.Assess(b, MustDate("2026-12-01"))
	if rb.RealisedLate || rb.Stage != StageClosing || len(rb.Actions) != 2 {
		t.Errorf("b: %+v", rb)
	}
	// Close B fully.
	b.EBRCNumber, b.EBRCDate, b.BankClosed = "EBRC-77", MustDate("2026-11-25"), true
	b = mustBill(t, r, b)
	if rb := r.Assess(b, MustDate("2026-12-01")); rb.Stage != StageClosed || rb.Level != Grey || len(rb.Actions) != 0 {
		t.Errorf("closed: %+v", rb)
	}
	// Viewed before the second wire, A is overdue? No: it was due 2026-11-01.
	if row := r.Assess(a, MustDate("2026-11-02")); row.Stage != StageOverdue || row.Outstanding != amt("4000") {
		t.Errorf("as of 2 Nov: %+v", row)
	}
}

func TestRemittanceValidation(t *testing.T) {
	r := New()
	usd := mustBill(t, r, bill("4001", "2026-01-01", "USD", "1000"))
	eur := mustBill(t, r, bill("4002", "2026-01-01", "EUR", "1000"))
	bad := []Remittance{
		{ID: "", Date: MustDate("2026-03-01"), Currency: "USD", Amount: 100},
		{ID: "R1", Currency: "USD", Amount: 100},
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "usdx", Amount: 100},
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: 0},
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("500"),
			Allocations: []Allocation{{BillID: eur.ID, Amount: amt("500")}}}, // currency mismatch
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("500"),
			Allocations: []Allocation{{BillID: usd.ID, Amount: amt("600")}}}, // beyond own amount
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("500"),
			Allocations: []Allocation{{BillID: "INNSA1/none", Amount: amt("100")}}},
		{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("500"),
			Allocations: []Allocation{{BillID: usd.ID, Amount: -1}}},
	}
	for i, rem := range bad {
		if _, err := r.PutRemittance(rem, ""); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	if len(r.Remittances) != 0 {
		t.Fatalf("a refused remittance was kept: %v", r.Remittances)
	}
	// Bill capacity is checked across remittances.
	mustRem(t, r, Remittance{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("800"),
		Allocations: []Allocation{{BillID: usd.ID, Amount: amt("800")}}})
	_, err := r.PutRemittance(Remittance{ID: "R2", Date: MustDate("2026-04-01"), Currency: "USD", Amount: amt("500"),
		Allocations: []Allocation{{BillID: usd.ID, Amount: amt("300")}}}, "")
	if err == nil || !strings.Contains(err.Error(), "only 200.00 more fits") {
		t.Fatalf("capacity: %v", err)
	}
	// Re-saving R1 with a different split does not count its own old mapping.
	if _, err := r.PutRemittance(Remittance{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("1000"),
		Allocations: []Allocation{{BillID: usd.ID, Amount: amt("600")}, {BillID: usd.ID, Amount: amt("400")}}}, ""); err != nil {
		t.Fatal(err)
	}
	rem, _ := r.FindRemittance("R1")
	if len(rem.Allocations) != 1 || rem.Allocations[0].Amount != amt("1000") {
		t.Errorf("repeated lines should merge: %+v", rem.Allocations)
	}
	// Duplicate reference refused.
	if _, err := r.PutRemittance(Remittance{ID: "R1", Date: MustDate("2026-03-01"), Currency: "USD", Amount: 1}, "X"); err == nil {
		t.Error("renaming onto an existing reference accepted")
	}
}

func TestBillEditsGuardMappedMoney(t *testing.T) {
	r := New()
	b := mustBill(t, r, bill("5001", "2026-01-01", "USD", "1000"))
	mustRem(t, r, Remittance{ID: "R1", Date: MustDate("2026-02-01"), Currency: "USD", Amount: amt("700"),
		Allocations: []Allocation{{BillID: b.ID, Amount: amt("700")}}})

	if err := r.RemoveBill(b.ID); err == nil {
		t.Error("removed a bill with money mapped to it")
	}
	changed := b
	changed.Currency = "EUR"
	if _, err := r.PutBill(changed, b.ID); err == nil {
		t.Error("changed currency under a mapping")
	}
	changed = b
	changed.Value = amt("500")
	if _, err := r.PutBill(changed, b.ID); err == nil {
		t.Error("reduced value below what is mapped")
	}
	// Renaming follows the mapping.
	renamed := b
	renamed.Number = "5001A"
	saved, err := r.PutBill(renamed, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rem, _ := r.FindRemittance("R1"); rem.Allocations[0].BillID != saved.ID {
		t.Errorf("mapping did not follow rename: %v", rem.Allocations)
	}
	// eBRC needs something to certify, and cannot be orphaned.
	lone := mustBill(t, r, bill("5002", "2026-01-01", "USD", "10"))
	lone.EBRCNumber = "E1"
	if _, err := r.PutBill(lone, ""); err == nil {
		t.Error("eBRC on an unrealised bill accepted")
	}
	saved.EBRCNumber = "E2"
	saved = mustBill(t, r, saved)
	if err := r.RemoveRemittance("R1"); err == nil {
		t.Error("removed the only remittance behind an eBRC")
	}
	if _, err := r.PutRemittance(Remittance{ID: "R1", Date: MustDate("2026-02-01"), Currency: "USD", Amount: amt("700")}, ""); err == nil {
		t.Error("unmapped the only remittance behind an eBRC")
	}
	if rem, _ := r.FindRemittance("R1"); len(rem.Allocations) != 1 {
		t.Error("a refused edit changed the remittance")
	}
	saved.EBRCNumber = ""
	mustBill(t, r, saved)
	if err := r.RemoveRemittance("R1"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveBill(saved.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveBill("nope"); err == nil {
		t.Error("removed a bill that is not there")
	}
}

func TestBillValidation(t *testing.T) {
	r := New()
	base := bill("6001", "2026-01-10", "USD", "100")
	mutate := []func(*Bill){
		func(b *Bill) { b.Number = "" },
		func(b *Bill) { b.Port = "" },
		func(b *Bill) { b.Date = Date{} },
		func(b *Bill) { b.ExportDate = MustDate("2026-01-09") },
		func(b *Bill) { b.Currency = "US" },
		func(b *Bill) { b.Value = 0 },
		func(b *Bill) { b.Reduced = amt("101") },
		func(b *Bill) { b.RealisationMonths = 61 },
		func(b *Bill) { b.ExtendedTo = MustDate("2026-01-01") },
		func(b *Bill) { b.EBRCDate = MustDate("2026-05-01") },
	}
	for i, m := range mutate {
		b := base
		m(&b)
		if _, err := r.PutBill(b, ""); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	mustBill(t, r, base)
	if _, err := r.PutBill(base, "INNSA1/other"); err == nil {
		t.Error("duplicate key accepted")
	}
	// Lower-case port and currency are cleaned, the same number at another port is a different bill.
	other := base
	other.Port, other.Currency = "inmaa1", "usd"
	saved := mustBill(t, r, other)
	if saved.ID != "INMAA1/6001" || saved.Currency != "USD" {
		t.Errorf("clean: %+v", saved)
	}
}

func TestWriteOffClosesWithoutEBRC(t *testing.T) {
	r := New()
	b := bill("7001", "2026-01-01", "USD", "100")
	b.Reduced = amt("100")
	b = mustBill(t, r, b)
	row := r.Assess(b, MustDate("2027-06-01"))
	if row.Stage != StageClosing || len(row.Actions) != 1 || !strings.Contains(row.Actions[0], "Written off") {
		t.Errorf("write-off: %+v", row)
	}
	b.BankClosed = true
	b = mustBill(t, r, b)
	if row := r.Assess(b, MustDate("2027-06-01")); row.Stage != StageClosed {
		t.Errorf("closed write-off: %+v", row)
	}
}

func TestRadarOrderSummaryAndNudges(t *testing.T) {
	r := New()
	asOf := MustDate("2026-12-01")
	overdue := mustBill(t, r, bill("8001", "2025-12-01", "USD", "1000")) // due 2026-09-01: 91 days over
	urgent := mustBill(t, r, bill("8002", "2026-03-05", "USD", "2000"))  // due 2026-12-05
	open := mustBill(t, r, bill("8003", "2026-11-01", "EUR", "3000"))    // due 2027-08-01
	mustRem(t, r, Remittance{ID: "R1", Date: MustDate("2026-11-15"), Currency: "USD", Amount: amt("2500"), Remitter: "Acme GmbH",
		Allocations: []Allocation{{BillID: urgent.ID, Amount: amt("500")}}})
	mustRem(t, r, Remittance{ID: "R-future", Date: MustDate("2026-12-20"), Currency: "EUR", Amount: amt("50")})

	rows := r.Radar(asOf)
	if rows[0].Bill.ID != overdue.ID || rows[1].Bill.ID != urgent.ID || rows[2].Bill.ID != open.ID {
		t.Fatalf("order: %s %s %s", rows[0].Bill.ID, rows[1].Bill.ID, rows[2].Bill.ID)
	}
	s := r.Summarise(rows, asOf)
	if s.Counts[StageOverdue] != 1 || s.Counts[StageUrgent] != 1 || s.Counts[StageOpen] != 1 || s.Counts[StageClosed] != 0 {
		t.Errorf("counts %v", s.Counts)
	}
	if len(s.Exposures) != 2 || s.Exposures[0].Currency != "EUR" {
		t.Fatalf("exposures %+v", s.Exposures)
	}
	eur, usd := s.Exposures[0], s.Exposures[1]
	if usd.Expected != amt("3000") || usd.Realised != amt("500") || usd.Outstanding != amt("2500") || usd.Overdue != amt("1000") {
		t.Errorf("usd %+v", usd)
	}
	if usd.Ageing[1] != amt("1000") || usd.Ageing[3] != amt("1500") {
		t.Errorf("usd ageing %v", usd.Ageing)
	}
	if usd.Unmapped != amt("2000") || eur.Unmapped != 0 { // the future EUR wire is not counted yet
		t.Errorf("unmapped usd %s eur %s", usd.Unmapped, eur.Unmapped)
	}
	if eur.Ageing[5] != amt("3000") {
		t.Errorf("eur ageing %v", eur.Ageing)
	}
	n := r.Nudges(rows, asOf)
	if len(n) == 0 || n[0].Level != Red || n[0].Ref != overdue.ID {
		t.Fatalf("nudges %+v", n)
	}
	found := false
	for _, x := range n {
		if x.Kind == "remittance" && x.Ref == "R1" && strings.Contains(x.Message, "USD 2000.00") {
			found = true
		}
		if x.Ref == "R-future" {
			t.Error("a remittance after the as-of date nudged")
		}
	}
	if !found {
		t.Errorf("unmapped remittance nudge missing: %+v", n)
	}
}

func TestSuggestOldestFirstBuyerFirst(t *testing.T) {
	r := New()
	old := mustBill(t, r, bill("9001", "2026-01-01", "USD", "1000"))
	newer := mustBill(t, r, bill("9002", "2026-02-01", "USD", "1000"))
	other := bill("9003", "2025-12-01", "USD", "1000")
	other.Buyer = "Someone Else"
	other = mustBill(t, r, other)
	mustBill(t, r, bill("9004", "2025-01-01", "EUR", "1000"))
	mustRem(t, r, Remittance{ID: "PART", Date: MustDate("2026-03-01"), Currency: "USD", Amount: amt("400"),
		Allocations: []Allocation{{BillID: old.ID, Amount: amt("400")}}})
	mustRem(t, r, Remittance{ID: "WIRE", Date: MustDate("2026-04-01"), Currency: "USD", Amount: amt("2000"), Remitter: "acme gmbh"})

	got, left, err := r.Suggest("WIRE")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].BillID != old.ID || got[0].Amount != amt("600") ||
		got[1].BillID != newer.ID || got[1].Amount != amt("1000") ||
		got[2].BillID != other.ID || got[2].Amount != amt("400") || left != 0 {
		t.Errorf("suggest %+v left %s", got, left)
	}
	// Applying the suggestion is accepted as-is.
	wire, _ := r.FindRemittance("WIRE")
	wire.Allocations = got
	if _, err := r.PutRemittance(wire, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Suggest("missing"); err == nil {
		t.Error("suggest on a missing remittance")
	}
}

func TestCSVRoundTripAndInjection(t *testing.T) {
	r := New()
	b := bill("1100", "2026-01-01", "USD", "1234.50")
	b.Buyer = "=HYPERLINK(\"x\")"
	b.RealisationMonths = 15
	b.ExtendedTo = MustDate("2027-12-31")
	mustBill(t, r, b)
	var buf bytes.Buffer
	if err := WriteBillsCSV(&buf, r.Bills); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'=HYPERLINK") {
		t.Errorf("formula not neutralised: %s", buf.String())
	}
	bills, warnings, err := ReadBillsCSV(strings.NewReader(buf.String() + "INNSA1,bad,2026-02-30,,,,USD,1\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(bills) != 1 || len(warnings) != 1 || !strings.HasPrefix(warnings[0], "line 3:") {
		t.Fatalf("bills %+v warnings %v", bills, warnings)
	}
	got := bills[0]
	if got.Buyer != b.Buyer || got.Value != amt("1234.50") || got.RealisationMonths != 15 || got.ExtendedTo != b.ExtendedTo || got.ID != "INNSA1/1100" {
		t.Errorf("round trip %+v", got)
	}
	if _, _, err := ReadBillsCSV(strings.NewReader("port,number\n")); err == nil {
		t.Error("missing columns accepted")
	}
	buf.Reset()
	if err := WriteRadarCSV(&buf, r.Radar(MustDate("2026-06-01"))); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(buf.String()), "\n"); len(lines) != 2 || !strings.HasPrefix(lines[1], "open,INNSA1,1100") {
		t.Errorf("radar csv %q", buf.String())
	}
}
