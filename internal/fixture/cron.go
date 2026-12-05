package fixture

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // timezones without a system zoneinfo
)

// cronSpec is a parsed 5-field cron expression (minute hour dom month dow), robfig-compatible
// for the subset the web UI writes: *, lists, ranges, steps, month/day names, @descriptors and a
// leading TZ=/CRON_TZ= zone.
type cronSpec struct {
	min, hour, dom, month, dow uint64
	domStar, dowStar           bool
	loc                        *time.Location
}

var (
	errInvalidCron = errors.New("invalid cron expression")
	errInvalidTZ   = errors.New("invalid timezone")
)

var monthNames = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
var dowNames = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// parseCron parses expr; tz is used unless expr carries its own TZ= prefix.
func parseCron(expr, tz string) (*cronSpec, error) {
	expr = strings.TrimSpace(expr)
	for _, pre := range []string{"TZ=", "CRON_TZ="} {
		if strings.HasPrefix(expr, pre) {
			zone, rest, ok := strings.Cut(strings.TrimPrefix(expr, pre), " ")
			if !ok {
				return nil, errInvalidCron
			}
			tz, expr = zone, strings.TrimSpace(rest)
		}
	}
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", errInvalidTZ, tz)
	}
	switch expr {
	case "@yearly", "@annually":
		expr = "0 0 1 1 *"
	case "@monthly":
		expr = "0 0 1 * *"
	case "@weekly":
		expr = "0 0 * * 0"
	case "@daily", "@midnight":
		expr = "0 0 * * *"
	case "@hourly":
		expr = "0 * * * *"
	}
	f := strings.Fields(expr)
	if len(f) != 5 {
		return nil, fmt.Errorf("%w: want 5 fields", errInvalidCron)
	}
	s := &cronSpec{loc: loc}
	parts := []struct {
		dst      *uint64
		lo, hi   int
		names    map[string]int
		starFlag *bool
	}{{&s.min, 0, 59, nil, nil}, {&s.hour, 0, 23, nil, nil}, {&s.dom, 1, 31, nil, &s.domStar}, {&s.month, 1, 12, monthNames, nil}, {&s.dow, 0, 7, dowNames, &s.dowStar}}
	for i, p := range parts {
		bits, star, err := parseCronField(f[i], p.lo, p.hi, p.names)
		if err != nil {
			return nil, err
		}
		*p.dst = bits
		if p.starFlag != nil {
			*p.starFlag = star
		}
	}
	if s.dow&(1<<7) != 0 { // 7 = Sunday
		s.dow |= 1
	}
	return s, nil
}

func parseCronField(field string, lo, hi int, names map[string]int) (uint64, bool, error) {
	var bits uint64
	star := field == "*" || field == "?"
	for _, part := range strings.Split(field, ",") {
		rng, stepStr, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepStr)
			if err != nil || n <= 0 {
				return 0, false, fmt.Errorf("%w: bad step %q", errInvalidCron, part)
			}
			step = n
		}
		start, end := lo, hi
		switch {
		case rng == "*" || rng == "?":
		default:
			a, b, isRange := strings.Cut(rng, "-")
			var err error
			if start, err = cronValue(a, names); err != nil {
				return 0, false, err
			}
			end = start
			if isRange {
				if end, err = cronValue(b, names); err != nil {
					return 0, false, err
				}
			} else if hasStep {
				end = hi
			}
		}
		if start < lo || end > hi || start > end {
			return 0, false, fmt.Errorf("%w: %q out of range %d-%d", errInvalidCron, part, lo, hi)
		}
		for v := start; v <= end; v += step {
			bits |= 1 << uint(v)
		}
	}
	return bits, star, nil
}

func cronValue(s string, names map[string]int) (int, error) {
	if v, ok := names[strings.ToLower(s)]; ok {
		return v, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", errInvalidCron, s)
	}
	return n, nil
}

func (s *cronSpec) dayMatches(t time.Time) bool {
	dom := s.dom&(1<<uint(t.Day())) != 0
	dow := s.dow&(1<<uint(t.Weekday())) != 0
	if s.domStar || s.dowStar {
		return dom && dow
	}
	return dom || dow
}

// next returns up to n run times strictly after from (searching at most ~5 years).
func (s *cronSpec) next(from time.Time, n int) []time.Time {
	var out []time.Time
	t := from.In(s.loc).Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for len(out) < n && t.Before(limit) {
		switch {
		case s.month&(1<<uint(t.Month())) == 0:
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, s.loc)
		case !s.dayMatches(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, s.loc)
		case s.hour&(1<<uint(t.Hour())) == 0:
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, s.loc)
		case s.min&(1<<uint(t.Minute())) == 0:
			t = t.Add(time.Minute)
		default:
			out = append(out, t.UTC())
			t = t.Add(time.Minute)
		}
	}
	return out
}
