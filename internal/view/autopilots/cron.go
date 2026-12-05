package autopilots

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The web saves schedule triggers as "TZ=<zone> <5 fields>" (schedule-editor/cron-mapping.ts toCron) and
// mirrors the zone in the trigger's timezone column; robfig reads an embedded zone first. These helpers
// read both shapes and describe the structurable ones in plain words, like describe.ts does.

// splitTZ strips a leading "TZ=zone " or "CRON_TZ=zone " prefix.
func splitTZ(expr string) (zone, rest string) {
	s := strings.TrimSpace(expr)
	for _, p := range []string{"TZ=", "CRON_TZ="} {
		if strings.HasPrefix(s, p) {
			z, r, _ := strings.Cut(s[len(p):], " ")
			return z, strings.TrimSpace(r)
		}
	}
	return "", s
}

// withTZ is the wire expression for a schedule: the zone rides in the text (as the web sends it).
func withTZ(fields, tz string) string {
	fields = strings.TrimSpace(fields)
	if z, _ := splitTZ(fields); z != "" || tz == "" || strings.Contains(tz, " ") {
		return fields
	}
	return "TZ=" + tz + " " + fields
}

var dayNames = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// DescribeCron is a one-line summary of a schedule: "Every weekday 09:00 UTC", "Every 15 min UTC",
// "Every Mon, Wed 18:30 Europe/Berlin". Expressions it cannot structure come back as "cron <fields> <zone>".
func DescribeCron(expr, tz string) string {
	zone, body := splitTZ(expr)
	if zone == "" {
		zone = tz
	}
	if zone == "" {
		zone = "UTC"
	}
	if d, ok := describeFields(body); ok {
		return d + " " + zone
	}
	return "cron " + body + " " + zone
}

func describeFields(body string) (string, bool) {
	switch strings.ToLower(body) {
	case "@hourly":
		return "Every hour at :00", true
	case "@daily", "@midnight":
		return "Every day 00:00", true
	case "@weekly":
		return "Every Sun 00:00", true
	case "@monthly":
		return "Monthly on day 1 00:00", true
	case "@yearly", "@annually":
		return "Every Jan 1 00:00", true
	}
	if rest, ok := strings.CutPrefix(body, "@every "); ok {
		return "Every " + strings.TrimSpace(rest), true
	}
	f := strings.Fields(body)
	if len(f) != 5 || f[3] != "*" {
		return "", false
	}
	minute, hour, dom, dow := f[0], f[1], f[2], f[4]

	var days string
	switch {
	case dom == "*" && (dow == "*" || dow == "?"):
		days = ""
	case dom == "*" || dom == "?":
		set, ok := expandDow(dow)
		if !ok {
			return "", false
		}
		if len(set) < 7 {
			days = dayPhrase(set)
		}
	case dow == "*" || dow == "?":
		n, err := strconv.Atoi(dom)
		if err != nil || n < 1 || n > 31 {
			return "", false
		}
		days = fmt.Sprintf("Monthly on day %d", n)
	default:
		return "", false // dom+dow is an OR in cron; not structurable
	}

	// "at" times: plain minute, plain hour or a list of plain hours.
	if m, err := strconv.Atoi(minute); err == nil && m >= 0 && m < 60 {
		if hours, ok := plainList(hour, 0, 23); ok {
			times := make([]string, len(hours))
			for i, h := range hours {
				times[i] = fmt.Sprintf("%02d:%02d", h, m)
			}
			at := strings.Join(times, ", ")
			if days == "" {
				return "Every day " + at, true
			}
			if strings.HasPrefix(days, "Monthly") {
				return days + " " + at, true
			}
			return "Every " + days + " " + at, true
		}
		var every string
		switch {
		case hour == "*":
			every = fmt.Sprintf("Every hour at :%02d", m)
		case strings.HasPrefix(hour, "*/"):
			n, err := strconv.Atoi(hour[2:])
			if err != nil || n < 1 || n > 23 {
				return "", false
			}
			every = fmt.Sprintf("Every %d hours at :%02d", n, m)
		default:
			return "", false
		}
		return joinDays(every, days), true
	}
	if hour != "*" {
		return "", false
	}
	switch {
	case minute == "*":
		return joinDays("Every minute", days), true
	case strings.HasPrefix(minute, "*/"):
		n, err := strconv.Atoi(minute[2:])
		if err != nil || n < 1 || n > 59 {
			return "", false
		}
		return joinDays(fmt.Sprintf("Every %d min", n), days), true
	}
	return "", false
}

func joinDays(every, days string) string {
	if days == "" {
		return every
	}
	if strings.HasPrefix(days, "Monthly") {
		return every + " · " + strings.ToLower(days[:1]) + days[1:]
	}
	if days == "weekday" || days == "weekend" {
		days += "s"
	}
	return every + " on " + days
}

// dayPhrase names a weekday set: "weekday", "weekend", "Mon–Thu", "Mon, Wed, Fri".
func dayPhrase(set []int) string {
	switch {
	case slices.Equal(set, []int{1, 2, 3, 4, 5}):
		return "weekday"
	case slices.Equal(set, []int{0, 6}):
		return "weekend"
	}
	var parts []string
	for i := 0; i < len(set); {
		j := i
		for j+1 < len(set) && set[j+1] == set[j]+1 {
			j++
		}
		if j-i >= 2 { // runs of three or more collapse, as describe.ts formatDayList does
			parts = append(parts, dayNames[set[i]]+"–"+dayNames[set[j]])
		} else {
			for k := i; k <= j; k++ {
				parts = append(parts, dayNames[set[k]])
			}
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

var dowAlias = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

func dowValue(s string) (int, bool) {
	if n, ok := dowAlias[strings.ToLower(s)]; ok {
		return n, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 7 {
		return 0, false
	}
	return n % 7, true // 7 is Sunday too
}

// expandDow expands a day-of-week field (lists, ranges, names) into a sorted set.
func expandDow(field string) ([]int, bool) {
	seen := map[int]bool{}
	for part := range strings.SplitSeq(field, ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		a, ok := dowValue(lo)
		if !ok {
			return nil, false
		}
		b := a
		if isRange {
			if b, ok = dowValue(hi); !ok {
				return nil, false
			}
			if hi == "7" {
				b = 7
			}
		}
		if b < a {
			return nil, false
		}
		for d := a; d <= b; d++ {
			seen[d%7] = true
		}
	}
	out := make([]int, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	slices.Sort(out)
	return out, len(out) > 0
}

// plainList parses "9" or "9,17" (plain values only) within [lo,hi].
func plainList(field string, lo, hi int) ([]int, bool) {
	var out []int
	for part := range strings.SplitSeq(field, ",") {
		n, err := strconv.Atoi(part)
		if err != nil || n < lo || n > hi {
			return nil, false
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return out, true
}

// cronShapeError is the local pre-check before asking the server: five fields (or an @descriptor).
// The server's cron-preview is the authority on everything else.
func cronShapeError(fields string) string {
	_, body := splitTZ(fields)
	if body == "" {
		return "Enter a cron expression, e.g. 0 9 * * 1-5"
	}
	if strings.HasPrefix(body, "@") {
		return ""
	}
	if n := len(strings.Fields(body)); n != 5 {
		return fmt.Sprintf("Cron needs 5 fields (minute hour day month weekday); this has %d", n)
	}
	return ""
}
