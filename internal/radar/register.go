package radar

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// DefaultRealisationMonths is the realisation period applied to a bill that
// does not carry its own and is not invoiced in Indian Rupees.
//
// Nine months — from the date of shipment for goods, the date of invoice for
// services — is the general period in Regulation 5(1)(a) of the Foreign
// Exchange Management (Export and Import of Goods and Services) Regulations,
// 2026 (Notification No. FEMA 23(R)/2026-RB dated 13 January 2026), in force
// from 1 October 2026, the figure having been substituted for "fifteen months"
// by Notification No. FEMA 23(R)/(1)/2026-RB dated 22 September 2026 with
// effect from that same day. Those Regulations are issued in supersession of
// the Foreign Exchange Management (Export of Goods & Services) Regulations,
// 2015, and A.P. (DIR Series) Circular No. 20 dated 16 January 2026 supersedes
// the Master Direction on Export of Goods and Services from the same date —
// so neither the 2015 Regulations nor that Master Direction is the authority
// for this figure, however current RBI's published copy of them looks.
//
// RBI moved this figure twice inside a year (nine to fifteen months on
// 13 November 2025, back to nine on 5 June 2026), so it stays a setting the
// exporter confirms with their AD bank, never a constant baked into the
// arithmetic.
const DefaultRealisationMonths = 9

// DefaultRealisationMonthsINR is the period for an export invoiced and/or
// settled in Indian Rupees: twelve months, under the first proviso to
// Regulation 5(1) of the same Regulations ("eighteen months" substituted by
// "twelve months" by FEMA 23(R)/(1)/2026-RB dated 22 September 2026). Putting
// a rupee-invoiced bill on the nine-month clock calls it overdue three months
// before it is, and Nepal, Bhutan and Vostro-settled trade are not exotic for
// a small exporter.
const DefaultRealisationMonthsINR = 12

// INRCurrency is the invoice currency that earns the longer rupee period.
const INRCurrency = "INR"

// DefaultTiers are the reminder points, in days before the realisation due
// date. This tool's own convention: three months is long enough to chase a
// buyer, one month is the last comfortable moment to ask the AD bank about an
// extension, one week is an emergency.
var DefaultTiers = []int{90, 30, 7}

// Settings are the exporter's own, kept with the register.
type Settings struct {
	Exporter          string `json:"exporter"`
	IEC               string `json:"iec"`
	RealisationMonths int    `json:"realisationMonths"`
	// RealisationMonthsINR is the period for bills invoiced in Indian Rupees.
	RealisationMonthsINR int   `json:"realisationMonthsINR"`
	Tiers                []int `json:"tiers"`
}

// Bill is one shipping bill and the export proceeds expected against it.
type Bill struct {
	ID         string `json:"id"` // port code + "/" + shipping bill number, derived
	Number     string `json:"number"`
	Port       string `json:"port"`
	Date       Date   `json:"date"`       // shipping bill date
	ExportDate Date   `json:"exportDate"` // date of export, if different; the clock runs from this
	Buyer      string `json:"buyer"`
	Country    string `json:"country"`
	Currency   string `json:"currency"`
	Value      Amount `json:"value"`   // full export value expected
	Reduced    Amount `json:"reduced"` // reduction or write-off approved by the AD bank
	// RealisationMonths overrides the register's period for this bill; 0 means
	// use the register's.
	RealisationMonths int    `json:"realisationMonths"`
	ExtendedTo        Date   `json:"extendedTo"` // extension granted by the AD bank, if any
	ADBank            string `json:"adBank"`
	EBRCNumber        string `json:"ebrcNumber"`
	EBRCDate          Date   `json:"ebrcDate"`
	BankClosed        bool   `json:"bankClosed"` // AD bank has closed the bill in EDPMS
	Notes             string `json:"notes"`
}

// Allocation maps part of a remittance to one shipping bill.
type Allocation struct {
	BillID string `json:"billId"`
	Amount Amount `json:"amount"`
}

// Remittance is one inward remittance — an IRM as the bank reports it — and
// how it has been mapped to shipping bills. A buyer who pays three bills in one
// wire, or one bill in three wires, is the normal case, not the exception.
type Remittance struct {
	ID          string       `json:"id"` // IRM / bank reference
	Date        Date         `json:"date"`
	Remitter    string       `json:"remitter"`
	Currency    string       `json:"currency"`
	Amount      Amount       `json:"amount"`
	Allocations []Allocation `json:"allocations"`
	Notes       string       `json:"notes"`
}

// Register is everything the tool knows, as stored in the data file.
type Register struct {
	Settings    Settings     `json:"settings"`
	Bills       []Bill       `json:"bills"`
	Remittances []Remittance `json:"remittances"`
}

// New is an empty register with the default settings.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills defaults after loading and keeps lists in a stable order.
func (r *Register) Normalise() {
	if r.Settings.RealisationMonths <= 0 {
		r.Settings.RealisationMonths = DefaultRealisationMonths
	}
	if r.Settings.RealisationMonthsINR <= 0 {
		r.Settings.RealisationMonthsINR = DefaultRealisationMonthsINR
	}
	if len(r.Settings.Tiers) == 0 {
		r.Settings.Tiers = append([]int(nil), DefaultTiers...)
	}
	r.Settings.Tiers = normaliseTiers(r.Settings.Tiers)
	if r.Bills == nil {
		r.Bills = []Bill{}
	}
	if r.Remittances == nil {
		r.Remittances = []Remittance{}
	}
	for i := range r.Remittances {
		if r.Remittances[i].Allocations == nil {
			r.Remittances[i].Allocations = []Allocation{}
		}
	}
	sort.SliceStable(r.Bills, func(i, j int) bool { return r.Bills[i].exportDay().Before(r.Bills[j].exportDay()) })
	sort.SliceStable(r.Remittances, func(i, j int) bool { return r.Remittances[i].Date.Before(r.Remittances[j].Date) })
}

func normaliseTiers(in []int) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, t := range in {
		if t > 0 && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out
}

// ValidateSettings refuses settings that would make the radar meaningless.
func ValidateSettings(s Settings) error {
	if s.RealisationMonths < 1 || s.RealisationMonths > 60 {
		return fmt.Errorf("a realisation period of %d months is outside 1 to 60", s.RealisationMonths)
	}
	if s.RealisationMonthsINR < 1 || s.RealisationMonthsINR > 60 {
		return fmt.Errorf("a rupee realisation period of %d months is outside 1 to 60", s.RealisationMonthsINR)
	}
	if len(s.Tiers) == 0 || len(s.Tiers) > 5 {
		return errors.New("give between one and five reminder points")
	}
	for _, t := range s.Tiers {
		if t < 1 || t > 365 {
			return fmt.Errorf("a reminder %d days out is outside 1 to 365", t)
		}
	}
	if s.IEC != "" && !iecPattern.MatchString(s.IEC) {
		return fmt.Errorf("%q is not a ten-character Importer-Exporter Code", s.IEC)
	}
	return nil
}

var (
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	iecPattern      = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	refPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ./_-]{0,39}$`)
)

// BillKey is how a shipping bill is identified: the same number can recur at
// two ports, so the port code is part of the key.
func BillKey(port, number string) string {
	return strings.ToUpper(strings.TrimSpace(port)) + "/" + strings.TrimSpace(number)
}

func (b Bill) exportDay() Date {
	if !b.ExportDate.Zero() {
		return b.ExportDate
	}
	return b.Date
}

// Expected is what has to come in: the export value less any reduction the
// AD bank has approved.
func (b Bill) Expected() Amount { return b.Value - b.Reduced }

func (b *Bill) clean() {
	b.Number = strings.TrimSpace(b.Number)
	b.Port = strings.ToUpper(strings.TrimSpace(b.Port))
	b.Currency = strings.ToUpper(strings.TrimSpace(b.Currency))
	b.Buyer = strings.TrimSpace(b.Buyer)
	b.Country = strings.TrimSpace(b.Country)
	b.ADBank = strings.TrimSpace(b.ADBank)
	b.EBRCNumber = strings.TrimSpace(b.EBRCNumber)
	b.Notes = strings.TrimSpace(b.Notes)
	b.ID = BillKey(b.Port, b.Number)
}

func validateBill(b Bill) error {
	switch {
	case !refPattern.MatchString(b.Number):
		return errors.New("a shipping bill needs its number (letters, digits, / . - _)")
	case !refPattern.MatchString(b.Port):
		return errors.New("a shipping bill needs the port code it was filed at")
	case b.Date.Zero():
		return fmt.Errorf("shipping bill %s needs its date", b.ID)
	case !b.ExportDate.Zero() && b.ExportDate.Before(b.Date):
		return fmt.Errorf("shipping bill %s: the export date %s is before the shipping bill date %s", b.ID, b.ExportDate, b.Date)
	case !currencyPattern.MatchString(b.Currency):
		return fmt.Errorf("shipping bill %s: %q is not a three-letter currency code", b.ID, b.Currency)
	case b.Value <= 0:
		return fmt.Errorf("shipping bill %s needs an export value above nought", b.ID)
	case b.Reduced < 0 || b.Reduced > b.Value:
		return fmt.Errorf("shipping bill %s: a reduction of %s is outside nought to the export value", b.ID, b.Reduced)
	case b.RealisationMonths < 0 || b.RealisationMonths > 60:
		return fmt.Errorf("shipping bill %s: a realisation period of %d months is outside 0 to 60", b.ID, b.RealisationMonths)
	case !b.ExtendedTo.Zero() && !b.ExtendedTo.After(b.exportDay()):
		return fmt.Errorf("shipping bill %s: an extension to %s is not after the export date", b.ID, b.ExtendedTo)
	case b.EBRCNumber == "" && !b.EBRCDate.Zero():
		return fmt.Errorf("shipping bill %s: an eBRC date was given without its number", b.ID)
	}
	return nil
}

// FindBill returns the bill with that key.
func (r *Register) FindBill(id string) (Bill, bool) {
	for _, b := range r.Bills {
		if b.ID == id {
			return b, true
		}
	}
	return Bill{}, false
}

// PutBill adds a bill, or replaces the one with the same port and number.
// previousID lets the form rename a bill (fix a mistyped number); remittances
// mapped to it follow the new key.
func (r *Register) PutBill(b Bill, previousID string) (Bill, error) {
	b.clean()
	if err := validateBill(b); err != nil {
		return Bill{}, err
	}
	previousID = strings.TrimSpace(previousID)
	if previousID == "" {
		previousID = b.ID
	}
	idx := -1
	for i := range r.Bills {
		if r.Bills[i].ID == previousID {
			idx = i
		} else if r.Bills[i].ID == b.ID {
			return Bill{}, fmt.Errorf("shipping bill %s is already on the register", b.ID)
		}
	}
	mapped := r.mappedTo(previousID)
	if idx >= 0 && mapped > 0 {
		if r.Bills[idx].Currency != b.Currency {
			return Bill{}, fmt.Errorf("shipping bill %s already has %s %s mapped to it; unmap the remittances before changing its currency", previousID, r.Bills[idx].Currency, mapped)
		}
		if mapped > b.Expected() {
			return Bill{}, fmt.Errorf("shipping bill %s already has %s mapped to it, more than the %s now expected", previousID, mapped, b.Expected())
		}
	}
	if b.EBRCNumber != "" && r.mappedTo(previousID) == 0 {
		return Bill{}, fmt.Errorf("shipping bill %s has no remittance mapped to it yet, so there is nothing for an eBRC to certify", b.ID)
	}
	if idx < 0 {
		r.Bills = append(r.Bills, b)
	} else {
		r.Bills[idx] = b
		if previousID != b.ID {
			for i := range r.Remittances {
				for j := range r.Remittances[i].Allocations {
					if r.Remittances[i].Allocations[j].BillID == previousID {
						r.Remittances[i].Allocations[j].BillID = b.ID
					}
				}
			}
		}
	}
	r.Normalise()
	return b, nil
}

// RemoveBill deletes a bill that has nothing mapped to it. A bill with money
// against it cannot be deleted by accident: unmap the remittance first.
func (r *Register) RemoveBill(id string) error {
	for i, b := range r.Bills {
		if b.ID != id {
			continue
		}
		if m := r.mappedTo(id); m > 0 {
			return fmt.Errorf("shipping bill %s has %s %s mapped to it; unmap the remittances first", id, b.Currency, m)
		}
		r.Bills = append(r.Bills[:i], r.Bills[i+1:]...)
		return nil
	}
	return fmt.Errorf("shipping bill %s is not on the register", id)
}

// mappedTo is everything ever mapped to a bill, whatever the remittance date.
func (r *Register) mappedTo(billID string) Amount {
	var total Amount
	for _, rem := range r.Remittances {
		for _, a := range rem.Allocations {
			if a.BillID == billID {
				total += a.Amount
			}
		}
	}
	return total
}

// Unallocated is the part of a remittance not yet mapped to any bill.
func (rem Remittance) Unallocated() Amount {
	left := rem.Amount
	for _, a := range rem.Allocations {
		left -= a.Amount
	}
	return left
}

// PutRemittance adds or replaces a remittance and its mapping, after checking
// every allocation: the bill exists, it is in the same currency, the
// remittance is not mapped beyond its own amount, and no bill is mapped beyond
// what it expects across all remittances together.
func (r *Register) PutRemittance(rem Remittance, previousID string) (Remittance, error) {
	rem.ID = strings.TrimSpace(rem.ID)
	rem.Currency = strings.ToUpper(strings.TrimSpace(rem.Currency))
	rem.Remitter = strings.TrimSpace(rem.Remitter)
	rem.Notes = strings.TrimSpace(rem.Notes)
	previousID = strings.TrimSpace(previousID)
	if previousID == "" {
		previousID = rem.ID
	}
	switch {
	case !refPattern.MatchString(rem.ID):
		return Remittance{}, errors.New("a remittance needs its IRM or bank reference (letters, digits, / . - _)")
	case rem.Date.Zero():
		return Remittance{}, fmt.Errorf("remittance %s needs its date", rem.ID)
	case !currencyPattern.MatchString(rem.Currency):
		return Remittance{}, fmt.Errorf("remittance %s: %q is not a three-letter currency code", rem.ID, rem.Currency)
	case rem.Amount <= 0:
		return Remittance{}, fmt.Errorf("remittance %s needs an amount above nought", rem.ID)
	}

	// Merge repeated lines for the same bill and drop empty ones.
	merged := []Allocation{}
	pos := map[string]int{}
	for _, a := range rem.Allocations {
		a.BillID = strings.TrimSpace(a.BillID)
		if a.Amount == 0 && a.BillID == "" {
			continue
		}
		if a.Amount <= 0 {
			return Remittance{}, fmt.Errorf("remittance %s: the amount mapped to %s must be above nought", rem.ID, a.BillID)
		}
		bill, ok := r.FindBill(a.BillID)
		if !ok {
			return Remittance{}, fmt.Errorf("remittance %s: shipping bill %q is not on the register", rem.ID, a.BillID)
		}
		if bill.Currency != rem.Currency {
			return Remittance{}, fmt.Errorf("remittance %s is in %s but shipping bill %s is in %s; this tool does not convert currencies", rem.ID, rem.Currency, bill.ID, bill.Currency)
		}
		if i, seen := pos[a.BillID]; seen {
			merged[i].Amount += a.Amount
			continue
		}
		pos[a.BillID] = len(merged)
		merged = append(merged, a)
	}
	rem.Allocations = merged
	if left := rem.Unallocated(); left < 0 {
		return Remittance{}, fmt.Errorf("remittance %s maps %s more than its own amount of %s", rem.ID, -left, rem.Amount)
	}

	idx := -1
	for i := range r.Remittances {
		if r.Remittances[i].ID == previousID {
			idx = i
		} else if r.Remittances[i].ID == rem.ID {
			return Remittance{}, fmt.Errorf("remittance %s is already on the register", rem.ID)
		}
	}
	// Check bill capacity with this remittance's old mapping taken out.
	for _, a := range rem.Allocations {
		bill, _ := r.FindBill(a.BillID)
		others := r.mappedTo(a.BillID)
		if idx >= 0 {
			for _, old := range r.Remittances[idx].Allocations {
				if old.BillID == a.BillID {
					others -= old.Amount
				}
			}
		}
		if others+a.Amount > bill.Expected() {
			room := bill.Expected() - others
			return Remittance{}, fmt.Errorf("shipping bill %s expects %s %s and already has %s mapped; only %s more fits", bill.ID, bill.Currency, bill.Expected(), others, room)
		}
	}
	if idx < 0 {
		r.Remittances = append(r.Remittances, rem)
	} else {
		old := r.Remittances[idx]
		r.Remittances[idx] = rem
		if err := r.checkEBRCsStillBacked(); err != nil {
			r.Remittances[idx] = old
			return Remittance{}, err
		}
	}
	r.Normalise()
	return rem, nil
}

// checkEBRCsStillBacked is only reached when an edit removed the last mapping
// to a bill that already has an eBRC recorded; it is refused, because that
// would leave a certificate certifying nothing.
func (r *Register) checkEBRCsStillBacked() error {
	for _, b := range r.Bills {
		if b.EBRCNumber != "" && r.mappedTo(b.ID) == 0 {
			return fmt.Errorf("shipping bill %s has eBRC %s recorded; clear the eBRC before unmapping its last remittance", b.ID, b.EBRCNumber)
		}
	}
	return nil
}

// FindRemittance returns the remittance with that reference.
func (r *Register) FindRemittance(id string) (Remittance, bool) {
	for _, rem := range r.Remittances {
		if rem.ID == id {
			return rem, true
		}
	}
	return Remittance{}, false
}

// RemoveRemittance deletes a remittance and its mapping.
func (r *Register) RemoveRemittance(id string) error {
	for i, rem := range r.Remittances {
		if rem.ID != id {
			continue
		}
		kept := append(append([]Remittance{}, r.Remittances[:i]...), r.Remittances[i+1:]...)
		trial := Register{Settings: r.Settings, Bills: r.Bills, Remittances: kept}
		if err := trial.checkEBRCsStillBacked(); err != nil {
			return err
		}
		r.Remittances = kept
		return nil
	}
	return fmt.Errorf("remittance %s is not on the register", id)
}
