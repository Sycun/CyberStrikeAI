package query

import (
	"testing"
	"time"
)

func TestUsageWindow(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 9, 0, 1, 2, 0, loc)
	w := NewWindow(now, 0, -3, "bad", "")
	if w.Days != 7 || w.Limit != 10 || !w.Until.IsZero() || w.Since != time.Date(2026, 3, 3, 0, 0, 0, 0, loc) || w.TodayStart.Sub(w.Since) != 143*time.Hour {
		t.Fatalf("calendar window: %+v", w)
	}
	w = NewWindow(now, 999, 501, "2026-03-01", " 2026-03-02T00:00:00.125+08:00 ")
	if w.Days != 365 || w.Limit != 500 || w.Since != time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) || !w.Until.Equal(time.Date(2026, 3, 1, 16, 0, 0, 125000000, time.UTC)) {
		t.Fatalf("explicit window: %+v", w)
	}
}
