package content

import (
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"strconv"
	"strings"
)

// maxDecimalDigits is the most digits (before and after the point) of a
// decimal value a number or currency field reads.
const maxDecimalDigits = 30

// maxFormDecimals is the most decimal places a number field may ask for.
const maxFormDecimals = 10

// Why a decimal text was not read.
const (
	decimalSyntax = iota + 1 // not plain decimal text
	decimalPlaces            // more decimal places than allowed
	decimalDigits            // too many digits
)

// parseFormDecimal reads plain decimal text (an optional sign, digits, and
// optionally a point and digits: no exponent, no separators, no spaces) and
// returns the number scaled by 10^places, as an exact integer, so that
// "12.5" with two places is 1250. Fewer places than asked for are padded;
// more are refused. On failure it returns one of the decimal* reasons.
func parseFormDecimal(s string, places int) (*big.Int, int) {
	i := 0
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	whole := s[start:i]
	frac := ""
	if whole == "" {
		return nil, decimalSyntax
	}
	if i < len(s) {
		if s[i] != '.' {
			return nil, decimalSyntax
		}
		i++
		fs := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i != len(s) || fs == i {
			return nil, decimalSyntax
		}
		frac = s[fs:i]
	}
	if len(whole)+len(frac) > maxDecimalDigits {
		return nil, decimalDigits
	}
	if len(frac) > places {
		return nil, decimalPlaces
	}
	n, ok := new(big.Int).SetString(whole+frac+strings.Repeat("0", places-len(frac)), 10)
	if !ok {
		return nil, decimalSyntax
	}
	if neg {
		n.Neg(n)
	}

	return n, 0
}

// formatFormDecimal writes n, scaled by 10^places, as decimal text with
// exactly that many places: 1250 with two places is "12.50".
func formatFormDecimal(n *big.Int, places int) string {
	s := new(big.Int).Abs(n).String()
	if places > 0 {
		if len(s) <= places {
			s = strings.Repeat("0", places-len(s)+1) + s
		}
		s = s[:len(s)-places] + "." + s[len(s)-places:]
	}
	if n.Sign() < 0 {
		s = "-" + s
	}

	return s
}

// formDecimalValue reads a value a number or currency field was given as a
// scaled integer. For places > 0 it takes decimal text (or a whole number
// or json.Number); a float is refused, since it cannot be written exactly.
// For places == 0 it takes a whole number or its text.
func formDecimalValue(v any, places int, describe string) (*big.Int, *FieldError) {
	var text string
	switch x := v.(type) {
	case string:
		text = strings.TrimSpace(x)
	case json.Number:
		text = x.String()
	case float32, float64:
		if places > 0 {
			return nil, Invalid("type", "must be %s, written as text such as %q rather than as a floating-point number; got %s", describe, formatFormDecimal(big.NewInt(1250), places), got(v))
		}
		i, ok := toInt64(v)
		if !ok {
			return nil, Invalid("type", "must be %s; got %s", describe, got(v))
		}

		return big.NewInt(i), nil
	default:
		i, ok := toInt64(v)
		if !ok {
			return nil, Invalid("type", "must be %s; got %s", describe, got(v))
		}
		n := big.NewInt(i)
		if places > 0 {
			n.Mul(n, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil))
		}

		return n, nil
	}
	n, why := parseFormDecimal(text, places)
	switch why {
	case decimalPlaces:
		if places == 0 {
			return nil, Invalid("type", "must be %s; got %s", describe, got(v))
		}

		return nil, Invalid("decimals", "must have at most %d decimal places; got %s", places, got(v)).With("decimals", places)
	case decimalSyntax, decimalDigits:
		return nil, Invalid("type", "must be %s; got %s", describe, got(v))
	}

	return n, nil
}

// formDecimalBound reads a min or max config as a scaled integer; ok is
// false when the key is not set.
func formDecimalBound(f Field, key string, places int) (n *big.Int, ok bool, err error) {
	v, set := f.Config[key]
	if !set || v == nil {
		return nil, false, nil
	}
	var text string
	switch x := v.(type) {
	case string:
		text = strings.TrimSpace(x)
	case json.Number:
		text = x.String()
	case float32:
		text = strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		text = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		i, isInt := toInt64(v)
		if !isInt {
			return nil, false, fmt.Errorf("config %q must be a number; got %s", key, got(v))
		}
		text = strconv.FormatInt(i, 10)
	}
	n, why := parseFormDecimal(text, places)
	switch why {
	case decimalPlaces:
		if places == 0 {
			return nil, false, fmt.Errorf("config %q must be a whole number, since the field takes whole numbers; got %s", key, got(v))
		}

		return nil, false, fmt.Errorf("config %q must have at most %d decimal places, like the field's values; got %s", key, places, got(v))
	case decimalSyntax, decimalDigits:
		return nil, false, fmt.Errorf("config %q must be a number written in plain decimal form, such as 10 or 12.50; got %s", key, got(v))
	}
	if places == 0 && !n.IsInt64() {
		return nil, false, fmt.Errorf("config %q must be a whole number that fits in 64 bits; got %s", key, got(v))
	}

	return n, true, nil
}

// formDecimalBounds reads and checks a field's min and max config.
func formDecimalBounds(f Field, places int) (lo, hi *big.Int, err error) {
	var ok bool
	if lo, ok, err = formDecimalBound(f, "min", places); err != nil {
		return nil, nil, err
	} else if !ok {
		lo = nil
	}
	if hi, ok, err = formDecimalBound(f, "max", places); err != nil {
		return nil, nil, err
	} else if !ok {
		hi = nil
	}
	if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		return nil, nil, fmt.Errorf(`config "min" (%s) must not be more than "max" (%s)`, formatFormDecimal(lo, places), formatFormDecimal(hi, places))
	}

	return lo, hi, nil
}

// fakeFormDecimal returns a value between lo and hi (either may be nil),
// scaled by 10^places, drawn from r.
func fakeFormDecimal(lo, hi *big.Int, places int, r *rand.Rand) *big.Int {
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	span := new(big.Int).Mul(big.NewInt(1000), unit)
	switch {
	case lo == nil && hi == nil:
		lo = big.NewInt(0)
		hi = span
	case lo == nil:
		lo = new(big.Int).Sub(hi, span)
	case hi == nil:
		hi = new(big.Int).Add(lo, span)
	}
	width := new(big.Int).Sub(hi, lo)
	if !width.IsInt64() || width.Int64() > 1e15 {
		width = big.NewInt(1e15)
	}

	return new(big.Int).Add(lo, big.NewInt(r.Int64N(width.Int64()+1)))
}

// formNumberSchemaPattern is the pattern of decimal text with places places.
func formNumberSchemaPattern(places int) string {
	return fmt.Sprintf(`^-?[0-9]+\.[0-9]{%d}$`, places)
}

// checkFormDecimalRange applies min and max to n and returns the error of
// the rule it breaks.
func checkFormDecimalRange(n, lo, hi *big.Int, places int, whole bool) *FieldError {
	param := func(b *big.Int) any {
		if whole {
			return b.Int64()
		}

		return formatFormDecimal(b, places)
	}
	if lo != nil && n.Cmp(lo) < 0 {
		return Invalid("min", "must be at least %s; got %s", formatFormDecimal(lo, places), formatFormDecimal(n, places)).With("min", param(lo))
	}
	if hi != nil && n.Cmp(hi) > 0 {
		return Invalid("max", "must be at most %s; got %s", formatFormDecimal(hi, places), formatFormDecimal(n, places)).With("max", param(hi))
	}

	return nil
}

// rangeWords describes min and max for Describe, "" for none.
func rangeWords(lo, hi *big.Int, places int) string {
	switch {
	case lo != nil && hi != nil:
		return fmt.Sprintf(", from %s to %s", formatFormDecimal(lo, places), formatFormDecimal(hi, places))
	case lo != nil:
		return fmt.Sprintf(", at least %s", formatFormDecimal(lo, places))
	case hi != nil:
		return fmt.Sprintf(", at most %s", formatFormDecimal(hi, places))
	}

	return ""
}

// --- number ---

// formNumberType is a number. With no "decimals" (or 0) the stored value is
// a whole number (int64); with decimals > 0 it is decimal text with exactly
// that many places, such as "12.50", which is read without floating-point
// rounding. Config: min, max, decimals (0 to 10).
type formNumberType struct{}

func (formNumberType) Name() string { return "number" }

func (formNumberType) Input() bool { return true }

// places returns the field's decimals config, 0 when unset or invalid.
func (formNumberType) places(f Field) int {
	if n, ok := configInt(f, "decimals"); ok && n > 0 && n <= maxFormDecimals {
		return int(n)
	}

	return 0
}

func (formNumberType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "min", "max", "decimals"); err != nil {
		return err
	}
	places := 0
	if v, ok := f.Config["decimals"]; ok && v != nil {
		n, isInt := toInt64(v)
		if !isInt || n < 0 || n > maxFormDecimals {
			return fmt.Errorf(`config "decimals" must be a whole number from 0 to %d; got %s`, maxFormDecimals, got(v))
		}
		places = int(n)
	}
	_, _, err := formDecimalBounds(f, places)

	return err
}

func (t formNumberType) Describe(f Field) string {
	places := t.places(f)
	lo, hi, _ := formDecimalBounds(f, places)
	if places == 0 {
		return "a whole number" + rangeWords(lo, hi, 0)
	}

	return fmt.Sprintf("a number with exactly %d decimal places, written as text such as %q%s", places, formatFormDecimal(big.NewInt(1250), places), rangeWords(lo, hi, places))
}

func (t formNumberType) Normalize(f Field, v any) (any, error) {
	places := t.places(f)
	lo, hi, err := formDecimalBounds(f, places)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	n, fe := formDecimalValue(v, places, t.Describe(f))
	if fe != nil {
		return nil, fe
	}
	if places == 0 && !n.IsInt64() {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if fe := checkFormDecimalRange(n, lo, hi, places, places == 0); fe != nil {
		return nil, fe
	}
	if places == 0 {
		return n.Int64(), nil
	}

	return formatFormDecimal(n, places), nil
}

func (t formNumberType) Schema(f Field) map[string]any {
	places := t.places(f)
	if places > 0 {
		return map[string]any{"type": "string", "pattern": formNumberSchemaPattern(places)}
	}
	s := map[string]any{"type": "integer"}
	if lo, hi, err := formDecimalBounds(f, 0); err == nil {
		if lo != nil {
			s["minimum"] = lo.Int64()
		}
		if hi != nil {
			s["maximum"] = hi.Int64()
		}
	}

	return s
}

func (formNumberType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}

	return s
}

func (formNumberType) Display(f Field, v any) string { return displayFormValue(v) }

func (t formNumberType) Fake(f Field, r *rand.Rand) any {
	places := t.places(f)
	lo, hi, err := formDecimalBounds(f, places)
	if err != nil {
		return nil
	}
	n := fakeFormDecimal(lo, hi, places, r)
	if places == 0 {
		return n.Int64()
	}

	return formatFormDecimal(n, places)
}

// --- currency ---

// currencyPlaces is the number of decimal places of a currency amount.
const currencyPlaces = 2

// defaultCurrency is the currency of a currency field with no "currency"
// config.
const defaultCurrency = "USD"

// formCurrencyType is an amount of money. The stored value is decimal text
// with two places, such as "12.50", read without floating-point rounding.
// Config: currency (an ISO 4217 code, default "USD"), min (default 0, so
// that a visitor cannot enter a negative amount), max. The currency is
// part of the field, not of the value.
type formCurrencyType struct{}

func (formCurrencyType) Name() string { return "currency" }

func (formCurrencyType) Input() bool { return true }

// code returns the field's currency.
func (formCurrencyType) code(f Field) string {
	if s, ok := f.Config["currency"].(string); ok && s != "" {
		return s
	}

	return defaultCurrency
}

// bounds reads min (default 0) and max.
func (formCurrencyType) bounds(f Field) (lo, hi *big.Int, err error) {
	lo, hi, err = formDecimalBounds(f, currencyPlaces)
	if err != nil {
		return nil, nil, err
	}
	if lo == nil {
		lo = big.NewInt(0)
		if hi != nil && hi.Sign() < 0 {
			return nil, nil, fmt.Errorf(`config "max" (%s) is below the default minimum 0; set "min" as well`, formatFormDecimal(hi, currencyPlaces))
		}
	}

	return lo, hi, nil
}

func (t formCurrencyType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "currency", "min", "max"); err != nil {
		return err
	}
	if v, ok := f.Config["currency"]; ok && v != nil {
		s, _ := v.(string)
		if e, found := currencyDictionary().find(s); !found || e.Code != s {
			return fmt.Errorf(`config "currency" must be an ISO 4217 code in capitals, such as "USD" or "EUR"; got %s`, got(v))
		}
	}
	_, _, err := t.bounds(f)

	return err
}

// currencyDictionary returns the currencies dictionary.
func currencyDictionary() dictionary {
	d, _ := findDictionary("currencies")

	return d
}

func (t formCurrencyType) Describe(f Field) string {
	lo, hi, _ := t.bounds(f)

	return fmt.Sprintf("an amount in %s with two decimal places, written as text such as \"12.50\"%s", t.code(f), rangeWords(lo, hi, currencyPlaces))
}

func (t formCurrencyType) Normalize(f Field, v any) (any, error) {
	lo, hi, err := t.bounds(f)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	n, fe := formDecimalValue(v, currencyPlaces, t.Describe(f))
	if fe != nil {
		return nil, fe
	}
	if fe := checkFormDecimalRange(n, lo, hi, currencyPlaces, false); fe != nil {
		return nil, fe
	}

	return formatFormDecimal(n, currencyPlaces), nil
}

func (formCurrencyType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "pattern": formNumberSchemaPattern(currencyPlaces)}
}

func (formCurrencyType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}

	return s
}

func (t formCurrencyType) Display(f Field, v any) string {
	s := displayFormValue(v)
	if s == "" {
		return ""
	}

	return s + " " + t.code(f)
}

func (t formCurrencyType) Fake(f Field, r *rand.Rand) any {
	lo, hi, err := t.bounds(f)
	if err != nil {
		return nil
	}

	return formatFormDecimal(fakeFormDecimal(lo, hi, currencyPlaces, r), currencyPlaces)
}
