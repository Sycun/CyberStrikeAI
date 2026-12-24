package archive

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestArchiveLimitsAfterNormalization(t *testing.T) {
	for _, tc := range []struct {
		limit     int
		summarize bool
	}{{100, false}, {20, true}} {
		raw := []string{"  ", " item-0 "}
		for i := 0; i < tc.limit; i++ {
			raw = append(raw, fmt.Sprintf("item-%d", i))
		}
		got, err := IDs(raw, true, tc.summarize)
		if err != nil || !slices.Equal(got, raw[2:]) {
			t.Fatalf("limit %d: got %v, %v", tc.limit, got, err)
		}
		if _, err := IDs(append(raw, "overflow"), true, tc.summarize); err == nil {
			t.Fatalf("allowed %d ids", tc.limit+1)
		}
	}
	if _, err := IDs([]string{" "}, false, false); err == nil {
		t.Error("accepted empty input")
	}
	if _, err := IDs([]string{"id"}, false, true); err == nil {
		t.Error("accepted restore with summary")
	}
}

func TestArchiveBatchChecksAccessFirst(t *testing.T) {
	var checked, written []string
	s := Changes[string]{
		Running: func(id string) bool { checked = append(checked, id); return id == "busy" },
		Save: func(id string, archived bool) (*string, error) {
			written = append(written, id)
			if id == "broken" {
				return nil, errors.New("write failed")
			}
			return &id, nil
		},
	}
	got := s.Batch([]string{"denied", "busy", "one", "broken", "two"}, true, func(id string) bool { return id != "denied" })
	if !slices.Equal(checked, []string{"busy", "one", "broken", "two"}) || !slices.Equal(written, []string{"one", "broken", "two"}) {
		t.Fatalf("checked %v, wrote %v", checked, written)
	}
	want := []Failure{{"denied", "无权修改该对话"}, {"busy", ErrRunning.Error()}, {"broken", "write failed"}}
	if !slices.Equal(got.Failed, want) || !slices.Equal(got.Succeeded, []string{"one", "two"}) {
		t.Fatalf("result: %+v", got)
	}
	checked = nil
	if _, err := s.Set("busy", false); err != nil || len(checked) != 0 {
		t.Fatalf("restore consulted busy state: %v, %v", checked, err)
	}
}
