package query

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

type countRecorder struct {
	calls []Filter
	fail  int
}

func (r *countRecorder) Count(f Filter) (int64, error) {
	r.calls = append(r.calls, f)
	if len(r.calls) == r.fail {
		return 0, errors.New("count failed")
	}
	return int64(len(r.calls)), nil
}

func TestAuditSummarySemantics(t *testing.T) {
	now := time.Date(2026, 10, 2, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	since, until := now.AddDate(0, 0, -30), now.Add(-time.Hour)
	base := Filter{Actor: "bob", Result: "success", Category: "settings", Since: &since, Until: &until}
	r := new(countRecorder)
	stats, err := Summary(r, Access{Username: "alice"}, base, now)
	if err != nil || stats != (Stats{1, 2, 3}) {
		t.Fatal(stats, err)
	}
	expected := base
	expected.Actor = "alice"
	failed, recent := expected, expected
	failed.Result = "failure"
	week := time.Date(2026, 9, 25, 0, 0, 0, 0, now.Location())
	recent.Since = &week
	if !reflect.DeepEqual(r.calls, []Filter{expected, failed, recent}) {
		t.Fatalf("changed filters: %+v", r.calls)
	}
	if base.Actor != "bob" || base.Result != "success" || !base.Since.Equal(since) {
		t.Fatal("input mutated")
	}
	for i := 1; i <= 3; i++ {
		r := &countRecorder{fail: i}
		got, err := Summary(r, Access{All: true}, base, now)
		if err == nil || got != (Stats{}) || len(r.calls) != i || r.calls[0].Actor != "bob" {
			t.Fatalf("failed count %d returned partial summary: %+v", i, got)
		}
	}
}

func TestAuditMissingIdentity(t *testing.T) {
	access := Access{Username: " "}
	if _, err := List(nil, access, Filter{}, 1, 20); !errors.Is(err, ErrForbidden) {
		t.Fatal("list should fail closed")
	}
	if _, err := Summary(nil, access, Filter{}, time.Time{}); !errors.Is(err, ErrForbidden) {
		t.Fatal("summary should fail closed")
	}
	if _, err := Export(nil, access, Filter{}); !errors.Is(err, ErrForbidden) {
		t.Fatal("export should fail closed")
	}
	if _, err := Detail(nil, access, "example"); !errors.Is(err, ErrForbidden) {
		t.Fatal("detail should fail closed")
	}
}
