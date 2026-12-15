package radar

import (
	"fmt"
	"sort"
	"strings"
)

// Stage is where a shipping bill stands on the day asked about.
type Stage string

const (
	StageOverdue Stage = "overdue" // past its realisation due date with money outstanding
	StageUrgent  Stage = "urgent"  // inside the final reminder point
	StageWatch   Stage = "watch"   // inside an earlier reminder point
	StageOpen    Stage = "open"    // money outstanding, time in hand
	StageClosing Stage = "closing" // fully realised; eBRC or EDPMS closure still to do
	StageClosed  Stage = "closed"  // realised, eBRC recorded, bank has closed it
)

// Level is the traffic light the interface paints.
type Level string

const (
	Red   Level = "red"
	Amber Level = "amber"
	Green Level = "green"
	Grey  Level = "grey"
)

var stageRank = map[Stage]int{StageOverdue: 0, StageUrgent: 1, StageWatch: 2, StageClosing: 3, StageOpen: 4, StageClosed: 5}

// Row is one shipping bill as the radar sees it on a given day.
type Row struct {
	Bill        Bill   `json:"bill"`
	ExportDate  Date   `json:"exportDate"`
	DueDate     Date   `json:"dueDate"`
	DueBasis    string `json:"dueBasis"`
	DaysToDue   int    `json:"daysToDue"` // negative once overdue
	Expected    Amount `json:"expected"`
	Realised    Amount `json:"realised"`
	Outstanding Amount `json:"outstanding"`
	Percent     int    `json:"percent"`
	// RealisedOn is the date of the remittance that completed the bill, when
	// it is complete.
	RealisedOn   Date     `json:"realisedOn"`
	RealisedLate bool     `json:"realisedLate"`
	Remittances  []string `json:"remittances"`
	Stage        Stage    `json:"stage"`
	Level        Level    `json:"level"`
	Tier         int      `json:"tier"` // the reminder point crossed, 0 if none
	// PeriodUnsettled marks a due date resting on a realisation period this
	// tool cannot establish for that shipment's date. See PeriodUnsettled.
	PeriodUnsettled bool     `json:"periodUnsettled"`
	Actions         []string `json:"actions"`
}

const basisExtended = "extended by the AD bank"

// The window in which RBI's general realisation period was changed and changed
// back: fifteen months by Notification No. FEMA 23(R)/(7)/2025-RB dated
// 13 November 2025 (Regulation 9(1) and 9(2)(a) of the 2015 Regulations), nine
// again by Notification No. FEMA 23(R)/(8)/2026-RB dated 5 June 2026, and then
// the whole instrument superseded from 1 October 2026 by the 2026 Regulations,
// which save "things done or omitted to be done before such supersession".
//
// No RBI text this tool could cite settles which period a shipment made inside
// that window keeps, and secondary advisories contradict each other on exactly
// that point, so the tool does not pick a side: it computes the due date from
// the period the exporter has set and flags it as unconfirmed. The window
// starts at the notification date rather than its Gazette date, which could not
// be verified — flagging one extra day is the safe direction.
var (
	periodChangedFrom = MustDate("2025-11-13")
	periodChangedTo   = MustDate("2026-09-30")
)

// DueDate is the last day by which the full export value must be realised:
// the date of export plus the realisation period, or the extended date where
// the AD bank has granted one. Realisation on the due date itself is in time.
func (r *Register) DueDate(b Bill) (Date, string) {
	months, basis := r.periodFor(b)
	due := b.exportDay().AddMonths(months)
	if !b.ExtendedTo.Zero() && b.ExtendedTo.After(due) {
		return b.ExtendedTo, basisExtended
	}
	return due, basis
}

// periodFor is the realisation period for one bill in months, and where that
// figure came from. A bill invoiced in Indian Rupees gets the longer rupee
// period of the first proviso to Regulation 5(1); a period set on the bill
// itself beats both, which is how an export whose period this tool does not
// model — a warehouse or project export, or one settled in rupees against a
// foreign-currency invoice — gets the right date.
func (r *Register) periodFor(b Bill) (int, string) {
	if b.RealisationMonths > 0 {
		return b.RealisationMonths, fmt.Sprintf("%d months from export (set on this bill)", b.RealisationMonths)
	}
	if strings.EqualFold(b.Currency, INRCurrency) {
		m := r.Settings.RealisationMonthsINR
		return m, fmt.Sprintf("%d months from export (register setting, invoiced in INR)", m)
	}
	m := r.Settings.RealisationMonths
	return m, fmt.Sprintf("%d months from export (register setting)", m)
}

// PeriodUnsettled reports a bill exported inside the window where RBI's general
// realisation period went to fifteen months and back to nine, and which carries
// neither a period of its own nor an extension that governs its due date. The
// due date shown for such a bill is a working figure, not a date this tool can
// stand behind.
func (r *Register) PeriodUnsettled(b Bill) bool {
	if b.RealisationMonths > 0 {
		return false
	}
	if _, basis := r.DueDate(b); basis == basisExtended {
		return false
	}
	d := b.exportDay()
	return !d.Before(periodChangedFrom) && !d.After(periodChangedTo)
}

// Assess works out one bill on the day asOf, counting only remittances dated
// on or before that day, so the radar can be run for a past or future date.
func (r *Register) Assess(b Bill, asOf Date) Row {
	due, basis := r.DueDate(b)
	row := Row{
		Bill: b, ExportDate: b.exportDay(), DueDate: due, DueBasis: basis,
		DaysToDue: asOf.DaysUntil(due), Expected: b.Expected(),
		PeriodUnsettled: r.PeriodUnsettled(b),
		Remittances:     []string{}, Actions: []string{},
	}

	type credit struct {
		date   Date
		amount Amount
	}
	var credits []credit
	for _, rem := range r.Remittances {
		if rem.Date.After(asOf) {
			continue
		}
		for _, a := range rem.Allocations {
			if a.BillID == b.ID {
				credits = append(credits, credit{rem.Date, a.Amount})
				row.Remittances = append(row.Remittances, rem.ID)
			}
		}
	}
	sort.SliceStable(credits, func(i, j int) bool { return credits[i].date.Before(credits[j].date) })
	for _, c := range credits {
		row.Realised += c.amount
		if row.RealisedOn.Zero() && row.Realised >= row.Expected {
			row.RealisedOn = c.date
		}
	}
	row.Outstanding = row.Expected - row.Realised
	row.Percent = Percent(row.Realised, row.Expected)
	row.RealisedLate = !row.RealisedOn.Zero() && row.RealisedOn.After(due)

	cur := b.Currency
	if row.Outstanding <= 0 {
		row.Outstanding = 0
		row.Stage, row.Level = StageClosed, Grey
		if row.RealisedLate {
			row.Actions = append(row.Actions, fmt.Sprintf("Realised on %s, after the due date of %s. Ask your AD bank whether the late realisation needs regularising.", row.RealisedOn, due))
			if row.PeriodUnsettled {
				row.Actions = append(row.Actions, periodCaveat(b, due))
			}
		}
		if !b.BankClosed {
			row.Stage, row.Level = StageClosing, Amber
			if row.Realised == 0 {
				row.Actions = append(row.Actions, "Written off in full: ask your AD bank to close this shipping bill in EDPMS against the approved write-off.")
			} else {
				row.Actions = append(row.Actions, fmt.Sprintf("Ask your AD bank to map %s to this shipping bill and close it in EDPMS.", strings.Join(row.Remittances, ", ")))
			}
		}
		if b.EBRCNumber == "" && row.Realised > 0 {
			row.Stage, row.Level = StageClosing, Amber
			row.Actions = append(row.Actions, "Generate the eBRC on the DGFT platform, or confirm your bank has, and record its number here.")
		}
		return row
	}

	tiers := r.Settings.Tiers // descending
	switch {
	case row.DaysToDue < 0:
		row.Stage, row.Level = StageOverdue, Red
		row.Actions = append(row.Actions,
			fmt.Sprintf("Overdue by %d days with %s %s outstanding. Chase the buyer, and if the delay is genuine ask your AD bank about an extension or a write-off (check current rules).", -row.DaysToDue, cur, row.Outstanding))
	case len(tiers) > 0 && row.DaysToDue <= tiers[len(tiers)-1]:
		row.Stage, row.Level, row.Tier = StageUrgent, Red, tiers[len(tiers)-1]
		row.Actions = append(row.Actions,
			fmt.Sprintf("%s %s must be realised by %s (%d days). If it will not arrive, apply to your AD bank for an extension before the due date.", cur, row.Outstanding, due, row.DaysToDue))
	case len(tiers) > 0 && row.DaysToDue <= tiers[0]:
		row.Stage, row.Level = StageWatch, Amber
		for _, t := range tiers {
			if row.DaysToDue <= t {
				row.Tier = t
			}
		}
		row.Actions = append(row.Actions,
			fmt.Sprintf("%s %s due by %s (%d days). Confirm the buyer's payment date.", cur, row.Outstanding, due, row.DaysToDue))
	default:
		row.Stage, row.Level = StageOpen, Green
	}
	if row.PeriodUnsettled {
		row.Actions = append(row.Actions, periodCaveat(b, due))
	}
	if row.Realised > 0 {
		row.Actions = append(row.Actions, fmt.Sprintf("Part realised (%d%%). Make sure the bank has mapped %s to this bill in EDPMS.", row.Percent, strings.Join(row.Remittances, ", ")))
	}
	return row
}

// periodCaveat says, next to the countdown and in the nudge list, that the due
// date is a working figure: a date this tool cannot stand behind must not look
// like one it can.
func periodCaveat(b Bill, due Date) string {
	return fmt.Sprintf("The realisation period for a shipment exported on %s is not settled: RBI put the general period at fifteen months on 13 November 2025 (FEMA 23(R)/(7)/2025-RB) and back at nine on 5 June 2026 (FEMA 23(R)/(8)/2026-RB), and no RBI text states which period a shipment of that date keeps. The due date of %s is this tool's working figure — confirm the period with your AD bank and set it on this shipping bill.", b.exportDay(), due)
}

// Radar is every bill on the day asOf, worst first.
func (r *Register) Radar(asOf Date) []Row {
	rows := make([]Row, 0, len(r.Bills))
	for _, b := range r.Bills {
		rows = append(rows, r.Assess(b, asOf))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if stageRank[a.Stage] != stageRank[b.Stage] {
			return stageRank[a.Stage] < stageRank[b.Stage]
		}
		if a.DaysToDue != b.DaysToDue {
			return a.DaysToDue < b.DaysToDue
		}
		return a.Bill.ID < b.Bill.ID
	})
	return rows
}

// Bucket labels for the ageing table. Fixed bands, this tool's convention.
var Buckets = []string{"overdue >180d", "overdue 91–180d", "overdue 1–90d", "due 0–30d", "due 31–90d", "due >90d"}

func bucketOf(days int) int {
	switch {
	case days < -180:
		return 0
	case days < -90:
		return 1
	case days < 0:
		return 2
	case days <= 30:
		return 3
	case days <= 90:
		return 4
	}
	return 5
}

// Exposure is the money position in one currency. Currencies are never added
// together: this tool holds no exchange rate.
type Exposure struct {
	Currency    string   `json:"currency"`
	Bills       int      `json:"bills"`
	Expected    Amount   `json:"expected"`
	Realised    Amount   `json:"realised"`
	Outstanding Amount   `json:"outstanding"`
	Overdue     Amount   `json:"overdue"`
	Ageing      []Amount `json:"ageing"` // outstanding by Buckets
	Unmapped    Amount   `json:"unmapped"`
}

// Summary counts bills by stage and totals each currency.
type Summary struct {
	Counts    map[Stage]int `json:"counts"`
	Exposures []Exposure    `json:"exposures"`
}

// Summarise totals the rows; unmapped remittance money (as of asOf) is
// reported beside each currency because it is usually the reason a bill still
// shows outstanding.
func (r *Register) Summarise(rows []Row, asOf Date) Summary {
	s := Summary{Counts: map[Stage]int{}, Exposures: []Exposure{}}
	for _, st := range []Stage{StageOverdue, StageUrgent, StageWatch, StageOpen, StageClosing, StageClosed} {
		s.Counts[st] = 0
	}
	idx := map[string]int{}
	get := func(cur string) *Exposure {
		i, ok := idx[cur]
		if !ok {
			i = len(s.Exposures)
			idx[cur] = i
			s.Exposures = append(s.Exposures, Exposure{Currency: cur, Ageing: make([]Amount, len(Buckets))})
		}
		return &s.Exposures[i]
	}
	for _, row := range rows {
		s.Counts[row.Stage]++
		e := get(row.Bill.Currency)
		e.Bills++
		e.Expected += row.Expected
		e.Realised += row.Realised
		e.Outstanding += row.Outstanding
		if row.Outstanding > 0 {
			if row.DaysToDue < 0 {
				e.Overdue += row.Outstanding
			}
			e.Ageing[bucketOf(row.DaysToDue)] += row.Outstanding
		}
	}
	for _, rem := range r.Remittances {
		if !rem.Date.After(asOf) && rem.Unallocated() > 0 {
			get(rem.Currency).Unmapped += rem.Unallocated()
		}
	}
	sort.Slice(s.Exposures, func(i, j int) bool { return s.Exposures[i].Currency < s.Exposures[j].Currency })
	return s
}

// Nudge is one thing the exporter should do, worst first.
type Nudge struct {
	Level   Level  `json:"level"`
	Kind    string `json:"kind"` // "bill" or "remittance"
	Ref     string `json:"ref"`
	Message string `json:"message"`
}

// Nudges lists every action on the radar plus every remittance with money not
// yet mapped to a shipping bill.
func (r *Register) Nudges(rows []Row, asOf Date) []Nudge {
	out := []Nudge{}
	for _, row := range rows {
		for _, a := range row.Actions {
			out = append(out, Nudge{Level: row.Level, Kind: "bill", Ref: row.Bill.ID, Message: a})
		}
	}
	for _, rem := range r.Remittances {
		if rem.Date.After(asOf) {
			continue
		}
		if left := rem.Unallocated(); left > 0 {
			out = append(out, Nudge{Level: Amber, Kind: "remittance", Ref: rem.ID,
				Message: fmt.Sprintf("%s %s of this remittance is not mapped to any shipping bill. Map it, and tell your AD bank which bills it settles.", rem.Currency, left)})
		}
	}
	rank := map[Level]int{Red: 0, Amber: 1, Green: 2, Grey: 3}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Level] < rank[out[j].Level] })
	return out
}

// Suggest proposes how to map the unallocated part of a remittance: oldest
// due date first among same-currency bills with room, bills whose buyer
// matches the remitter ahead of the rest. It changes nothing; the exporter
// reviews the lines and saves them.
func (r *Register) Suggest(remID string) ([]Allocation, Amount, error) {
	rem, ok := r.FindRemittance(remID)
	if !ok {
		return nil, 0, fmt.Errorf("remittance %s is not on the register", remID)
	}
	left := rem.Unallocated()
	type cand struct {
		bill  Bill
		due   Date
		room  Amount
		match bool
	}
	var cands []cand
	remitter := strings.ToLower(rem.Remitter)
	for _, b := range r.Bills {
		if b.Currency != rem.Currency {
			continue
		}
		room := b.Expected() - r.mappedTo(b.ID)
		if room <= 0 {
			continue
		}
		due, _ := r.DueDate(b)
		match := remitter != "" && strings.ToLower(b.Buyer) == remitter
		cands = append(cands, cand{b, due, room, match})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].match != cands[j].match {
			return cands[i].match
		}
		if cands[i].due != cands[j].due {
			return cands[i].due.Before(cands[j].due)
		}
		return cands[i].bill.ID < cands[j].bill.ID
	})
	out := []Allocation{}
	for _, c := range cands {
		if left <= 0 {
			break
		}
		take := min(c.room, left)
		out = append(out, Allocation{BillID: c.bill.ID, Amount: take})
		left -= take
	}
	return out, left, nil
}
