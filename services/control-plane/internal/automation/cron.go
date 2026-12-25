package automation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type cronSpec struct {
	minutes [60]bool
	hours   [24]bool
	doms    [32]bool // 1..31
	months  [13]bool // 1..12
	dows    [7]bool  // 0..6 (0 = Sunday)
}

// ValidateCron validates a standard 5-field cron expression:
// minute (0-59) hour (0-23) day-of-month (1-31) month (1-12) day-of-week (0-6).
func ValidateCron(expr string) error {
	_, err := parseCron(expr)
	return err
}

// NextRunAfter computes the next UTC run time strictly after from (at minute precision).
func NextRunAfter(expr string, from time.Time) (time.Time, error) {
	spec, err := parseCron(expr)
	if err != nil {
		return time.Time{}, err
	}
	t := from.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)

	for t.Before(limit) {
		if !spec.months[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !spec.doms[t.Day()] || !spec.dows[int(t.Weekday())] {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, time.UTC)
			continue
		}
		if !spec.hours[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, time.UTC)
			continue
		}
		if !spec.minutes[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t, nil
	}
	return time.Time{}, errors.New("cron schedule does not match any date within 5 years")
}

func parseCron(expr string) (cronSpec, error) {
	var spec cronSpec
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return spec, fmt.Errorf("cron expression must have 5 fields (minute hour dom month dow), got %d", len(fields))
	}
	if err := parseCronField(fields[0], 0, 59, false, spec.minutes[:]); err != nil {
		return spec, fmt.Errorf("minute field: %w", err)
	}
	if err := parseCronField(fields[1], 0, 23, false, spec.hours[:]); err != nil {
		return spec, fmt.Errorf("hour field: %w", err)
	}
	if err := parseCronField(fields[2], 1, 31, false, spec.doms[:]); err != nil {
		return spec, fmt.Errorf("day-of-month field: %w", err)
	}
	if err := parseCronField(fields[3], 1, 12, false, spec.months[:]); err != nil {
		return spec, fmt.Errorf("month field: %w", err)
	}
	if err := parseCronField(fields[4], 0, 6, true, spec.dows[:]); err != nil {
		return spec, fmt.Errorf("day-of-week field: %w", err)
	}
	return spec, nil
}

func parseCronField(raw string, minVal, maxVal int, allowSevenAsZero bool, dst []bool) error {
	if raw == "" {
		return errors.New("empty field")
	}
	parts := strings.Split(raw, ",")
	anySet := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return errors.New("empty list item")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			pieces := strings.Split(part, "/")
			if len(pieces) != 2 {
				return fmt.Errorf("invalid step syntax %q", part)
			}
			rangePart = pieces[0]
			s, err := strconv.Atoi(pieces[1])
			if err != nil || s <= 0 {
				return fmt.Errorf("invalid step value %q", pieces[1])
			}
			step = s
		}

		var start, end int
		if rangePart == "*" {
			start, end = minVal, maxVal
		} else if strings.Contains(rangePart, "-") {
			bounds := strings.Split(rangePart, "-")
			if len(bounds) != 2 {
				return fmt.Errorf("invalid range %q", rangePart)
			}
			a, err := parseCronInt(bounds[0], minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			b, err := parseCronInt(bounds[1], minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			if a > b {
				return fmt.Errorf("range start %d exceeds end %d", a, b)
			}
			start, end = a, b
		} else {
			v, err := parseCronInt(rangePart, minVal, maxVal, allowSevenAsZero)
			if err != nil {
				return err
			}
			if strings.Contains(part, "/") {
				start, end = v, maxVal
			} else {
				start, end = v, v
			}
		}

		for v := start; v <= end; v += step {
			dst[v] = true
			anySet = true
		}
	}
	if !anySet {
		return errors.New("field matched no values")
	}
	return nil
}

func parseCronInt(s string, minVal, maxVal int, allowSevenAsZero bool) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q", s)
	}
	if allowSevenAsZero && v == 7 {
		v = 0
	}
	if v < minVal || v > maxVal {
		return 0, fmt.Errorf("value %d out of range [%d, %d]", v, minVal, maxVal)
	}
	return v, nil
}
