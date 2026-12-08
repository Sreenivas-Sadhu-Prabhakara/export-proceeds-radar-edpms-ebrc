package radar

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Amount is money in integer minor units of the bill's own currency: cents of
// a US dollar, cents of a euro, pence of a pound. Two decimal places are
// assumed for every currency (shortcut: a zero-decimal currency such as JPY is
// simply entered with ".00"; add per-currency exponents if that ever matters).
// No float ever touches an amount, so a bill realised in three instalments sums
// to exactly its invoice value or it does not.
type Amount int64

// maxAmount keeps a typed-in figure far away from int64 overflow when many of
// them are summed: a hundred trillion in major units is more than any MSME
// will ever invoice.
const maxAmount = Amount(100_000_000_000_000 * 100)

// ParseAmount reads "12,345.67", "12345.6", "12345" or "" (zero). Thousands
// separators and spaces are ignored. More than two decimals is refused rather
// than rounded, because a rounded realisation figure no longer matches the
// bank's.
func ParseAmount(raw string) (Amount, error) {
	s := strings.NewReplacer(",", "", " ", "", "_", "").Replace(strings.TrimSpace(raw))
	if s == "" {
		return 0, nil
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && frac == "" || len(frac) > 2 || !digits(whole) || !digits(frac) {
		return 0, fmt.Errorf("%q is not an amount with at most two decimals", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || Amount(w) > maxAmount/100 {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	a := Amount(w*100 + f)
	if neg {
		a = -a
	}
	return a, nil
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// String renders 1234567 as "12345.67" — no grouping, so it round-trips
// through ParseAmount and a spreadsheet alike.
func (a Amount) String() string {
	sign := ""
	if a < 0 {
		sign = "-"
		a = -a
	}
	return fmt.Sprintf("%s%d.%02d", sign, a/100, a%100)
}

// Percent of a whole that a part is, in whole per cent rounded down, for the
// "62% realised" bar. Integer arithmetic only.
func Percent(part, whole Amount) int {
	if whole <= 0 {
		return 0
	}
	if part >= whole {
		return 100
	}
	if part <= 0 {
		return 0
	}
	return int(int64(part) * 100 / int64(whole))
}

// MarshalJSON writes an amount as a decimal string, never a JSON number, so
// no JavaScript float ever holds it.
func (a Amount) MarshalJSON() ([]byte, error) { return json.Marshal(a.String()) }

// UnmarshalJSON accepts a decimal string, or a JSON integer of major units.
// A JSON number with a fraction is refused: it has already been a float.
func (a *Amount) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseAmount(s)
		if err != nil {
			return err
		}
		*a = parsed
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err != nil {
		return errors.New("an amount must be a decimal string such as \"12500.00\"")
	}
	i, err := n.Int64()
	if err != nil || i > math.MaxInt64/100 || i < -math.MaxInt64/100 {
		return fmt.Errorf("send %s as a decimal string such as \"12500.00\"", n)
	}
	parsed, err := ParseAmount(n.String())
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}
