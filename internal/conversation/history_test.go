package conversation

import (
	"errors"
	"testing"
)

func TestParseArchiveFilter(t *testing.T) {
	for want, aliases := range map[string][]string{
		Active:   {"", "  ", "FALSE", "0", "No", " active "},
		Archived: {"TRUE", "1", " YES ", "archived"},
		All:      {"All"},
	} {
		for _, raw := range aliases {
			if got, err := ParseArchiveFilter(raw); err != nil || got != want {
				t.Errorf("%q: got %q, %v, want %q", raw, got, err, want)
			}
		}
	}
	if _, err := ParseArchiveFilter(" bad "); !errors.Is(err, ErrArchiveFilter) || err.Error() != "invalid archived filter: bad" {
		t.Fatalf("unexpected filter error: %v", err)
	}
}
