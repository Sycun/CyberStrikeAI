// Package query defines the reporting window shared by usage views.
package query

import (
	"strings"
	"time"
)

const (
	DefaultDays  = 7
	MaxDays      = 365
	DefaultLimit = 10
	MaxLimit     = 500
)

type Window struct {
	Since, Until time.Time
	TodayStart   time.Time
	Days, Limit  int
}

// StartOfDay uses the server's calendar for both the default range and today.
func StartOfDay(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
}

func NewWindow(now time.Time, days, limit int, since, until string) Window {
	if days <= 0 {
		days = DefaultDays
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	w := Window{
		Since: parseTime(since), Until: parseTime(until), TodayStart: StartOfDay(now),
		Days: min(days, MaxDays), Limit: min(limit, MaxLimit),
	}
	if w.Since.IsZero() {
		w.Since = w.TodayStart.AddDate(0, 0, 1-w.Days)
	}
	return w
}

// Date-only API values retain their original interpretation as UTC midnight.
func parseTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		if at, err := time.Parse(layout, raw); err == nil {
			return at
		}
	}
	return time.Time{}
}
