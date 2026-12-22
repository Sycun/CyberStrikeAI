package list

import (
	"errors"
	"testing"

	"cyberstrike-ai/internal/conversation"
)

type chatStub struct {
	rows, count, groups conversation.ChatFilter
	countErr, groupErr  error
}

func (s *chatStub) ChatRows(f conversation.ChatFilter, _ string, _, _ int) ([]conversation.Summary, error) {
	s.rows = f
	return nil, nil
}

func (s *chatStub) ChatCount(f conversation.ChatFilter) (int, error) {
	s.count = f
	return 0, s.countErr
}

func (s *chatStub) ChatGroups(f conversation.ChatFilter) ([]conversation.ProjectGroup, error) {
	s.groups = f
	return nil, s.groupErr
}

func TestChatListFilters(t *testing.T) {
	s := &chatStub{}
	filter := conversation.ChatFilter{ProjectID: " p1 ", UserID: "u1", Scope: "own", Search: "title", Archived: " YES "}
	got, err := Chat(s, ChatQuery{Filter: filter, GroupByProject: true})
	if err != nil {
		t.Fatal(err)
	}
	filter.ProjectID = "p1"
	filter.Archived = conversation.Archived
	if s.rows != filter || s.count != filter {
		t.Fatalf("rows and count must use the same normalized filter: %+v", s)
	}
	filter.ProjectID = ""
	if s.groups != filter {
		t.Fatalf("unexpected group filter: %+v", s.groups)
	}
	if got.Conversations == nil || got.ProjectGroups == nil || *got.ProjectGroups == nil {
		t.Fatal("requested empty collections must be arrays")
	}
}

func TestChatListFailures(t *testing.T) {
	failure := errors.New("read failure")
	s := &chatStub{countErr: failure}
	q := ChatQuery{GroupByProject: true}
	if _, err := Chat(s, q); !errors.Is(err, failure) || s.groups.Archived != "" {
		t.Fatalf("count failure should stop the grouped query: %+v, %v", s, err)
	}
	s = &chatStub{groupErr: failure}
	if _, err := Chat(s, q); !errors.Is(err, failure) {
		t.Fatalf("group failure: %v", err)
	}
	q.GroupByProject = false
	if got, err := Chat(s, q); err != nil || got.ProjectGroups != nil {
		t.Fatalf("groups not requested: %+v, %v", got, err)
	}
}

type projectStub struct{}

func (projectStub) CheckProject(string) error { return nil }
func (projectStub) ProjectRows(string, string, int, int) ([]conversation.Summary, error) {
	return []conversation.Summary{{ID: "row"}}, nil
}
func (projectStub) ProjectCount(_, mode string) (int, error) {
	if mode == conversation.Active {
		return 0, errors.New("count unavailable")
	}
	return 1, nil
}

func TestProjectListCountFailurePreservesOtherResults(t *testing.T) {
	got, err := Project(projectStub{}, ProjectQuery{ProjectID: "p1", Archived: "all"})
	if err != nil || len(got.Conversations) != 1 || got.Total != 1 || got.ActiveTotal != 0 || got.ArchivedTotal != 1 {
		t.Fatalf("project counters are independent: %+v, %v", got, err)
	}
}
