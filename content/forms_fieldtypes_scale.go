package content

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Limits of the scale and rating types.
const (
	// maxScalePoints is the most points a scale has.
	maxScalePoints = 11
	// scaleBound is the largest absolute value of a scale's min or max.
	scaleBound = 1000000
	// Rating limits.
	minRatingMax     = 3
	maxRatingMax     = 10
	defaultRatingMax = 5
)

// readFormInt reads a whole number given as a number or as its text.
func readFormInt(v any) (int64, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		i, err := strconv.ParseInt(s, 10, 64)

		return i, err == nil
	case json.Number:
		return toInt64(x)
	case bool:
		return 0, false
	}

	return toInt64(v)
}

// checkIntInRange checks a whole number against min and max.
func checkIntInRange(n, lo, hi int64, describe string) *FieldError {
	if n < lo {
		return Invalid("min", "must be %s; %d is below the lowest value, %d", describe, n, lo).With("min", lo)
	}
	if n > hi {
		return Invalid("max", "must be %s; %d is above the highest value, %d", describe, n, hi).With("max", hi)
	}

	return nil
}

// coerceFormInt returns the first posted value as text for Normalize, or
// nil when nothing (or only blank text) was posted.
func coerceFormInt(raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}

	return strings.TrimSpace(s)
}

// --- scale ---

// formScaleType is an opinion scale: a whole number from min to max, with
// optional labels for the two ends. Config: min (default 1), max (default
// 5), min_label, max_label. The scale has at most 11 points, and min is
// below max.
type formScaleType struct{}

func (formScaleType) Name() string { return "scale" }

func (formScaleType) Input() bool { return true }

// bounds returns the scale's min and max, with the defaults.
func (formScaleType) bounds(f Field) (lo, hi int64) {
	lo, hi = 1, 5
	if v, ok := configInt(f, "min"); ok {
		lo = v
	}
	if v, ok := configInt(f, "max"); ok {
		hi = v
	}

	return lo, hi
}

func (t formScaleType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "min", "max", "min_label", "max_label"); err != nil {
		return err
	}
	for _, k := range []string{"min", "max"} {
		if v, ok := f.Config[k]; ok && v != nil {
			n, isInt := toInt64(v)
			if !isInt || n < -scaleBound || n > scaleBound {
				return fmt.Errorf("config %q must be a whole number; got %s", k, got(v))
			}
		}
	}
	lo, hi := t.bounds(f)
	if lo >= hi {
		return fmt.Errorf(`config "min" (%d) must be less than "max" (%d)`, lo, hi)
	}
	if hi-lo+1 > maxScalePoints {
		return fmt.Errorf(`a scale has at most %d points; "min" %d to "max" %d has %d`, maxScalePoints, lo, hi, hi-lo+1)
	}
	for _, k := range []string{"min_label", "max_label"} {
		if err := checkConfigString(f, k); err != nil {
			return err
		}
	}

	return nil
}

func (t formScaleType) Describe(f Field) string {
	lo, hi := t.bounds(f)

	return fmt.Sprintf("a whole number from %d to %d", lo, hi)
}

func (t formScaleType) Normalize(f Field, v any) (any, error) {
	n, ok := readFormInt(v)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	lo, hi := t.bounds(f)
	if fe := checkIntInRange(n, lo, hi, t.Describe(f)); fe != nil {
		return nil, fe
	}

	return n, nil
}

func (t formScaleType) Schema(f Field) map[string]any {
	lo, hi := t.bounds(f)

	return map[string]any{"type": "integer", "minimum": lo, "maximum": hi}
}

func (formScaleType) Coerce(f Field, raw []string) any { return coerceFormInt(raw) }

func (t formScaleType) Display(f Field, v any) string {
	n, ok := readFormInt(v)
	if !ok {
		return displayFormValue(v)
	}
	lo, hi := t.bounds(f)
	if lo == 1 {
		return fmt.Sprintf("%d of %d", n, hi)
	}

	return fmt.Sprintf("%d (%d to %d)", n, lo, hi)
}

func (t formScaleType) Fake(f Field, r *rand.Rand) any {
	lo, hi := t.bounds(f)
	if lo >= hi {
		return nil
	}

	return lo + r.Int64N(hi-lo+1)
}

// --- rating ---

// formRatingType is a star rating: a whole number from 1 to max. Config:
// max (default 5, from 3 to 10).
type formRatingType struct{}

func (formRatingType) Name() string { return "rating" }

func (formRatingType) Input() bool { return true }

func (formRatingType) max(f Field) int64 {
	if v, ok := configInt(f, "max"); ok {
		return v
	}

	return defaultRatingMax
}

func (formRatingType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "max"); err != nil {
		return err
	}
	if v, ok := f.Config["max"]; ok && v != nil {
		n, isInt := toInt64(v)
		if !isInt || n < minRatingMax || n > maxRatingMax {
			return fmt.Errorf(`config "max" must be a whole number from %d to %d; got %s`, minRatingMax, maxRatingMax, got(v))
		}
	}

	return nil
}

func (t formRatingType) Describe(f Field) string {
	return fmt.Sprintf("a whole number of stars from 1 to %d", t.max(f))
}

func (t formRatingType) Normalize(f Field, v any) (any, error) {
	n, ok := readFormInt(v)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if fe := checkIntInRange(n, 1, t.max(f), t.Describe(f)); fe != nil {
		return nil, fe
	}

	return n, nil
}

func (t formRatingType) Schema(f Field) map[string]any {
	return map[string]any{"type": "integer", "minimum": 1, "maximum": t.max(f)}
}

func (formRatingType) Coerce(f Field, raw []string) any { return coerceFormInt(raw) }

func (t formRatingType) Display(f Field, v any) string {
	n, ok := readFormInt(v)
	if !ok {
		return displayFormValue(v)
	}

	return fmt.Sprintf("%d of %d", n, t.max(f))
}

func (t formRatingType) Fake(f Field, r *rand.Rand) any { return 1 + r.Int64N(t.max(f)) }
