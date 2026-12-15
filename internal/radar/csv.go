package radar

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// BillColumns is the shipping-bill CSV layout, both written and read. The
// header names, not their order, are what an import goes by.
var BillColumns = []string{
	"port", "number", "date", "export_date", "buyer", "country", "currency",
	"value", "reduced", "realisation_months", "extended_to", "ad_bank",
	"ebrc_number", "ebrc_date", "bank_closed", "notes",
}

// WriteRadarCSV writes the radar for one day: every bill with its due date,
// realisation and stage, ready for a spreadsheet or the AD bank.
func WriteRadarCSV(w io.Writer, rows []Row) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"stage", "port", "number", "shipping_bill_date", "export_date", "buyer", "country",
		"currency", "expected", "realised", "outstanding", "due_date", "due_basis", "period_unsettled",
		"days_to_due", "realised_on", "remittances", "ebrc_number", "bank_closed", "next_action"})
	for _, r := range rows {
		next := ""
		if len(r.Actions) > 0 {
			next = r.Actions[0]
		}
		_ = out.Write([]string{string(r.Stage), r.Bill.Port, r.Bill.Number, r.Bill.Date.String(), r.ExportDate.String(),
			safe(r.Bill.Buyer), safe(r.Bill.Country), r.Bill.Currency, r.Expected.String(), r.Realised.String(),
			r.Outstanding.String(), r.DueDate.String(), r.DueBasis, strconv.FormatBool(r.PeriodUnsettled),
			strconv.Itoa(r.DaysToDue), r.RealisedOn.String(),
			strings.Join(r.Remittances, " "), safe(r.Bill.EBRCNumber), strconv.FormatBool(r.Bill.BankClosed), next})
	}
	out.Flush()
	return out.Error()
}

// WriteBillsCSV writes the shipping bills in the import layout.
func WriteBillsCSV(w io.Writer, bills []Bill) error {
	out := csv.NewWriter(w)
	_ = out.Write(BillColumns)
	for _, b := range bills {
		months := ""
		if b.RealisationMonths > 0 {
			months = strconv.Itoa(b.RealisationMonths)
		}
		_ = out.Write([]string{b.Port, b.Number, b.Date.String(), b.ExportDate.String(), safe(b.Buyer), safe(b.Country),
			b.Currency, b.Value.String(), b.Reduced.String(), months, b.ExtendedTo.String(), safe(b.ADBank),
			safe(b.EBRCNumber), b.EBRCDate.String(), strconv.FormatBool(b.BankClosed), safe(b.Notes)})
	}
	out.Flush()
	return out.Error()
}

// safe stops a spreadsheet from running a cell the exporter typed as a
// formula (CSV injection): a leading = + - @ gets a quote mark in front.
func safe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func unsafe(s string) string { return strings.TrimPrefix(s, "'") }

// ReadBillsCSV parses a shipping-bill CSV. A bad row becomes a warning naming
// its line and is skipped; a file with no usable header is an error.
func ReadBillsCSV(r io.Reader) ([]Bill, []string, error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord = -1
	in.TrimLeadingSpace = true
	header, err := in.Read()
	if err != nil {
		return nil, nil, errors.New("the file has no header row")
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))] = i
	}
	for _, need := range []string{"port", "number", "date", "currency", "value"} {
		if _, ok := col[need]; !ok {
			return nil, nil, fmt.Errorf("the header has no %q column", need)
		}
	}
	bills := []Bill{}
	warnings := []string{}
	line := 1
	for {
		rec, err := in.Read()
		line++
		if err == io.EOF {
			break
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return unsafe(strings.TrimSpace(rec[i]))
			}
			return ""
		}
		if strings.Join(rec, "") == "" {
			continue
		}
		b, err := billFromCSV(get)
		if err == nil {
			b.clean()
			err = validateBill(b)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		bills = append(bills, b)
	}
	return bills, warnings, nil
}

func billFromCSV(get func(string) string) (Bill, error) {
	b := Bill{Port: get("port"), Number: get("number"), Buyer: get("buyer"), Country: get("country"),
		Currency: get("currency"), ADBank: get("ad_bank"), EBRCNumber: get("ebrc_number"), Notes: get("notes")}
	var err error
	for _, d := range []struct {
		name string
		into *Date
	}{{"date", &b.Date}, {"export_date", &b.ExportDate}, {"extended_to", &b.ExtendedTo}, {"ebrc_date", &b.EBRCDate}} {
		if *d.into, err = ParseDate(get(d.name)); err != nil {
			return b, fmt.Errorf("%s: %w", d.name, err)
		}
	}
	if b.Value, err = ParseAmount(get("value")); err != nil {
		return b, fmt.Errorf("value: %w", err)
	}
	if b.Reduced, err = ParseAmount(get("reduced")); err != nil {
		return b, fmt.Errorf("reduced: %w", err)
	}
	if m := get("realisation_months"); m != "" {
		if b.RealisationMonths, err = strconv.Atoi(m); err != nil {
			return b, fmt.Errorf("realisation_months: %q is not a whole number", m)
		}
	}
	if c := strings.ToLower(get("bank_closed")); c != "" {
		switch c {
		case "true", "yes", "y", "1":
			b.BankClosed = true
		case "false", "no", "n", "0":
		default:
			return b, fmt.Errorf("bank_closed: %q is not yes or no", c)
		}
	}
	return b, nil
}
