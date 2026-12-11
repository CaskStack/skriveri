package content

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// formDateLayout is the stored form of a date.
const formDateLayout = "2006-01-02"

// formDateToday is the word that stands for the current date in a date
// field's "min" and "max" config.
const formDateToday = "today"

// parseFormDate reads a date written YYYY-MM-DD that exists in the calendar.
func parseFormDate(s string) (time.Time, bool) {
	if len(s) != len(formDateLayout) {
		return time.Time{}, false
	}
	t, err := time.Parse(formDateLayout, s)

	return t, err == nil
}

// formDateBound reads a date field's "min" or "max": a date written
// YYYY-MM-DD (or read from YAML as a time, whose date is used), or the
// word "today". It returns the date, whether the bound is "today", and
// whether the key is set.
func formDateBound(f Field, key string) (date time.Time, today, set bool, err error) {
	v, ok := f.Config[key]
	if !ok || v == nil {
		return time.Time{}, false, false, nil
	}
	switch x := v.(type) {
	case string:
		if x == formDateToday {
			return time.Time{}, true, true, nil
		}
		if d, ok := parseFormDate(x); ok {
			return d, false, true, nil
		}
	case time.Time:
		return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC), false, true, nil
	}

	return time.Time{}, false, false, fmt.Errorf(`config %q must be a date written YYYY-MM-DD, such as "2027-01-31", or the word "today"; got %s`, key, got(v))
}

// formDateBounds are a date field's limits.
type formDateBounds struct {
	min, max           time.Time
	hasMin, hasMax     bool
	minToday, maxToday bool
}

func readFormDateBounds(f Field) (b formDateBounds, err error) {
	var set bool
	if b.min, b.minToday, set, err = formDateBound(f, "min"); err != nil {
		return b, err
	}
	b.hasMin = set && !b.minToday
	if b.max, b.maxToday, set, err = formDateBound(f, "max"); err != nil {
		return b, err
	}
	b.hasMax = set && !b.maxToday
	if b.hasMin && b.hasMax && b.min.After(b.max) {
		return b, fmt.Errorf(`config "min" (%s) must not be after "max" (%s)`, b.min.Format(formDateLayout), b.max.Format(formDateLayout))
	}

	return b, nil
}

// formDateType is a calendar date, stored as text written YYYY-MM-DD.
// Config: min and max, dates written the same way or the word "today". A
// date outside the explicit bounds is refused (rules "min" and "max") by
// Normalize; a bound of "today" needs the current date, which the content
// package does not have, so the service layer checks it with
// [CheckFormDateToday].
type formDateType struct{}

func (formDateType) Name() string { return "date" }

func (formDateType) Input() bool { return true }

func (formDateType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "min", "max"); err != nil {
		return err
	}
	_, err := readFormDateBounds(f)

	return err
}

func (formDateType) Describe(f Field) string {
	d := "a date written YYYY-MM-DD, such as \"2027-01-31\""
	b, err := readFormDateBounds(f)
	if err != nil {
		return d
	}
	var lo, hi string
	switch {
	case b.minToday:
		lo = formDateToday
	case b.hasMin:
		lo = b.min.Format(formDateLayout)
	}
	switch {
	case b.maxToday:
		hi = formDateToday
	case b.hasMax:
		hi = b.max.Format(formDateLayout)
	}
	switch {
	case lo != "" && hi != "":
		d += fmt.Sprintf(", from %s to %s", lo, hi)
	case lo != "":
		d += ", " + lo + " or later"
	case hi != "":
		d += ", " + hi + " or earlier"
	}

	return d
}

// readFormDate reads a value as a date.
func readFormDate(v any, describe string) (time.Time, *FieldError) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if d, ok := parseFormDate(s); ok {
			return d, nil
		}

		return time.Time{}, Invalid("date", "must be %s; got %s", describe, got(v))
	case time.Time:
		return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC), nil
	}

	return time.Time{}, Invalid("type", "must be %s; got %s", describe, got(v))
}

func (t formDateType) Normalize(f Field, v any) (any, error) {
	b, err := readFormDateBounds(f)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	d, fe := readFormDate(v, t.Describe(f))
	if fe != nil {
		return nil, fe
	}
	if b.hasMin && d.Before(b.min) {
		return nil, Invalid("min", "must be %s or later; got %s", b.min.Format(formDateLayout), d.Format(formDateLayout)).With("min", b.min.Format(formDateLayout))
	}
	if b.hasMax && d.After(b.max) {
		return nil, Invalid("max", "must be %s or earlier; got %s", b.max.Format(formDateLayout), d.Format(formDateLayout)).With("max", b.max.Format(formDateLayout))
	}

	return d.Format(formDateLayout), nil
}

// CheckFormDateToday checks a date field's value against the bounds that
// are the word "today", with the date of the time it is given, which the
// content package does not have. v is a value as the field's Normalize
// takes it (a date written YYYY-MM-DD). It returns nil when the value is
// within those bounds, or when the field has none, and otherwise a
// *FieldError with the rule "min" or "max" and the date as a param, as
// Normalize reports an explicit bound. Only the date of today is used, in
// the location of today, so pass the time in the time zone the form's
// visitors are meant to be in (the application's). A value Normalize would
// refuse is not this function's to report: it returns nil for it.
func CheckFormDateToday(f Field, v any, today time.Time) *FieldError {
	b, err := readFormDateBounds(f)
	if err != nil || (!b.minToday && !b.maxToday) {
		return nil
	}
	d, fe := readFormDate(v, "")
	if fe != nil {
		return nil
	}
	now := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if b.minToday && d.Before(now) {
		return Invalid("min", "must be today (%s) or later; got %s", now.Format(formDateLayout), d.Format(formDateLayout)).With("min", now.Format(formDateLayout))
	}
	if b.maxToday && d.After(now) {
		return Invalid("max", "must be today (%s) or earlier; got %s", now.Format(formDateLayout), d.Format(formDateLayout)).With("max", now.Format(formDateLayout))
	}

	return nil
}

func (formDateType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "format": "date", "pattern": `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`}
}

func (formDateType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}

	return s
}

func (formDateType) Display(f Field, v any) string {
	s, ok := v.(string)
	if !ok {
		return displayFormValue(v)
	}
	d, ok := parseFormDate(s)
	if !ok {
		return s
	}

	return d.Format("2 January 2006")
}

// Fake returns a date within the explicit bounds, or within a few years
// of 2026 when there are none. A bound of "today" is not known to it.
func (formDateType) Fake(f Field, r *rand.Rand) any {
	b, err := readFormDateBounds(f)
	if err != nil {
		return nil
	}
	lo := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	hi := time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC)
	switch {
	case b.hasMin && b.hasMax:
		lo, hi = b.min, b.max
	case b.hasMin:
		lo = b.min
		hi = lo.AddDate(0, 0, 730)
	case b.hasMax:
		hi = b.max
		lo = hi.AddDate(0, 0, -730)
	}
	days := int(hi.Sub(lo).Hours() / 24)

	return lo.AddDate(0, 0, r.IntN(days+1)).Format(formDateLayout)
}

// --- time ---

// formTimeType is a time of day, stored as text written HH:MM on a 24-hour
// clock ("07:05", "23:59").
type formTimeType struct{}

func (formTimeType) Name() string { return "time" }

func (formTimeType) Input() bool { return true }

func (formTimeType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formTimeType) Describe(f Field) string {
	return `a time written HH:MM on a 24-hour clock, such as "14:30"`
}

// validFormTime reports whether s is HH:MM, 00:00 to 23:59.
func validFormTime(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')

	return h <= 23 && m <= 59
}

func (t formTimeType) Normalize(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	s = strings.TrimSpace(s)
	if !validFormTime(s) {
		return nil, Invalid("time", "must be %s; got %s", t.Describe(f), got(v))
	}

	return s, nil
}

func (formTimeType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "pattern": `^([01][0-9]|2[0-3]):[0-5][0-9]$`}
}

func (formTimeType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}

	return s
}

func (formTimeType) Display(f Field, v any) string { return displayFormValue(v) }

func (formTimeType) Fake(f Field, r *rand.Rand) any {
	return fmt.Sprintf("%02d:%02d", r.IntN(24), r.IntN(60))
}
