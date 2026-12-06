package planner

import (
	"regexp"
	"strings"
	"time"
)

var isoDateRegex = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// NormalizeDateInput normalises date inputs like "2026-11-09", "Monday", "tomorrow", "today", "tonight"
// to an ISO date string "YYYY-MM-DD". If refTime is zero, time.Now().UTC() is used.
func NormalizeDateInput(val string, refTime time.Time) string {
	if refTime.IsZero() {
		refTime = time.Now().UTC()
	}
	s := strings.TrimSpace(strings.ToLower(val))
	if s == "" {
		return refTime.Format("2006-01-02")
	}

	if isoDateRegex.MatchString(s) {
		if _, err := time.Parse("2006-01-02", s); err == nil {
			return s
		}
	}

	if s == "today" || s == "tonight" {
		return refTime.Format("2006-01-02")
	}
	if s == "tomorrow" || s == "tmrw" {
		return refTime.AddDate(0, 0, 1).Format("2006-01-02")
	}
	if s == "yesterday" {
		return refTime.AddDate(0, 0, -1).Format("2006-01-02")
	}

	dayNames := []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	// In Go: Sunday=0, Monday=1, ..., Saturday=6
	// Convert to Monday=0, ..., Sunday=6
	refWeekday := (int(refTime.Weekday()) + 6) % 7

	for idx, name := range dayNames {
		if strings.Contains(s, name) || (len(s) >= 3 && strings.HasPrefix(s, name[:3])) {
			daysAhead := idx - refWeekday
			if daysAhead < 0 {
				daysAhead += 7
			} else if daysAhead == 0 && strings.Contains(s, "next") {
				daysAhead += 7
			}
			return refTime.AddDate(0, 0, daysAhead).Format("2006-01-02")
		}
	}

	return refTime.Format("2006-01-02")
}
