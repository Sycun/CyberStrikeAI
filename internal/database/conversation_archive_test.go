package database

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestConversationArchiveLifecycleAndFiltering(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "conv_archive.db"), zap.NewNop())
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	defer db.Close()

	proj, err := db.CreateProject(&Project{Name: "Ledger Project"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	c1, err := db.CreateConversation("Recon session", ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation c1: %v", err)
	}
	c2, err := db.CreateConversation("Active exploit session", ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation c2: %v", err)
	}
	if _, err := db.AddMessage(c1.ID, "user", "enumerate api endpoints", nil); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	if err := db.UpsertRobotSessionBinding("tg:user1", c1.ID, "默认", "single"); err != nil {
		t.Fatalf("UpsertRobotSessionBinding: %v", err)
	}

	origBefore, err := db.GetConversationLite(c1.ID)
	if err != nil {
		t.Fatalf("GetConversationLite: %v", err)
	}

	archivedConv, err := db.SetConversationArchived(c1.ID, true)
	if err != nil {
		t.Fatalf("SetConversationArchived(true): %v", err)
	}
	if !archivedConv.Archived || archivedConv.ArchivedAt == nil {
		t.Fatalf("expected archived=true and archivedAt non-nil, got %+v", archivedConv)
	}
	if !archivedConv.UpdatedAt.Equal(origBefore.UpdatedAt) {
		t.Fatalf("archiving must not clobber updated_at: got %v, want %v", archivedConv.UpdatedAt, origBefore.UpdatedAt)
	}
	if len(archivedConv.Messages) != 1 {
		t.Fatalf("archiving must retain messages: got %d", len(archivedConv.Messages))
	}

	binding, err := db.GetRobotSessionBinding("tg:user1")
	if err != nil || binding != nil {
		t.Fatalf("expected robot binding detached on archive, got %+v, err=%v", binding, err)
	}

	// Default listing only shows active conversations.
	activeList, err := db.ListConversations(10, 0, "", "", proj.ID)
	if err != nil || len(activeList) != 1 || activeList[0].ID != c2.ID {
		t.Fatalf("active list mismatch: %+v, err=%v", activeList, err)
	}
	archivedList, err := db.ListConversations(10, 0, "", "", proj.ID, ConversationArchiveArchived)
	if err != nil || len(archivedList) != 1 || archivedList[0].ID != c1.ID || !archivedList[0].Archived {
		t.Fatalf("archived list mismatch: %+v, err=%v", archivedList, err)
	}
	allList, err := db.ListConversations(10, 0, "", "", proj.ID, ConversationArchiveAll)
	if err != nil || len(allList) != 2 {
		t.Fatalf("all list mismatch: len=%d, err=%v", len(allList), err)
	}

	// Project stats separate active vs archived conversation counts.
	stats, err := db.GetProjectStatsCounts(proj.ID)
	if err != nil {
		t.Fatalf("GetProjectStatsCounts: %v", err)
	}
	if stats.ConversationCount != 1 || stats.ArchivedConversationCount != 1 {
		t.Fatalf("stats mismatch: %+v", stats)
	}

	// Project group counts respect archive filter.
	activeGroups, err := db.ListConversationProjectGroups("", "", RBACScopeAll)
	if err != nil || len(activeGroups) != 1 || activeGroups[0].Total != 1 {
		t.Fatalf("active groups mismatch: %+v, err=%v", activeGroups, err)
	}
	archivedGroups, err := db.ListConversationProjectGroups("", "", RBACScopeAll, ConversationArchiveArchived)
	if err != nil || len(archivedGroups) != 1 || archivedGroups[0].Total != 1 {
		t.Fatalf("archived groups mismatch: %+v, err=%v", archivedGroups, err)
	}

	// WebShell conversation cannot be archived.
	wsConv, err := db.CreateConversationWithWebshell("ws-conn-1", "WebShell AI", ConversationCreateMeta{})
	if err != nil {
		t.Fatalf("CreateConversationWithWebshell: %v", err)
	}
	if _, err := db.SetConversationArchived(wsConv.ID, true); !errors.Is(err, ErrWebShellConversationArchiveUnsupported) {
		t.Fatalf("expected ErrWebShellConversationArchiveUnsupported, got %v", err)
	}

	// Running deep assessment step blocks archiving; completed step allows archiving.
	stepConv, err := db.CreateConversation("Assessment Step", ConversationCreateMeta{ProjectID: proj.ID})
	if err != nil {
		t.Fatalf("CreateConversation stepConv: %v", err)
	}
	now := time.Now().UTC()
	_, err = db.Exec(`INSERT INTO deep_assessments(id, owner_user_id, project_id, name, status, payload, updated_at)
		VALUES ('da-1', 'admin', ?, 'Test Assessment', 'running', ?, ?)`,
		proj.ID, `{"status":"running","steps":[{"id":"s1","status":"running","conversation_id":"`+stepConv.ID+`"}]}`, now)
	if err != nil {
		t.Fatalf("insert deep_assessments: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO deep_assessment_sessions(task_id, step_id, conversation_id) VALUES ('da-1', 's1', ?)`, stepConv.ID); err != nil {
		t.Fatalf("insert deep_assessment_sessions: %v", err)
	}
	if _, err := db.SetConversationArchived(stepConv.ID, true); !errors.Is(err, ErrConversationArchiveBusy) {
		t.Fatalf("expected ErrConversationArchiveBusy for running step, got %v", err)
	}
	if _, err := db.Exec(`UPDATE deep_assessments SET status='completed', payload=? WHERE id='da-1'`,
		`{"status":"completed","steps":[{"id":"s1","status":"completed","conversation_id":"`+stepConv.ID+`"}]}`); err != nil {
		t.Fatalf("update deep_assessments: %v", err)
	}
	if _, err := db.SetConversationArchived(stepConv.ID, true); err != nil {
		t.Fatalf("completed step should allow archive, got %v", err)
	}

	// Unarchive restores conversation to active list.
	restored, err := db.SetConversationArchived(c1.ID, false)
	if err != nil || restored.Archived || restored.ArchivedAt != nil {
		t.Fatalf("unarchive mismatch: %+v, err=%v", restored, err)
	}
}

func TestConversationArchiveDetachAtomicity(t *testing.T) {
	db, err := NewDB(filepath.Join(t.TempDir(), "binding.db"), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := db.CreateConversation("meeting notes", ConversationCreateMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRobotSessionBinding("local:fixture", c.ID, "", "single"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_detach BEFORE DELETE ON robot_user_sessions
		BEGIN SELECT RAISE(ABORT,'detach rejected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetConversationArchived(c.ID, true); err == nil {
		t.Error("archive incorrectly reported success despite failed detach")
	}
	after, err := db.GetConversationLite(c.ID)
	if err != nil || after.Archived || after.ArchivedAt != nil || !after.UpdatedAt.Equal(c.UpdatedAt) {
		t.Fatalf("partial commit after failed detach: %+v, err=%v", after, err)
	}
	if binding, err := db.GetRobotSessionBinding("local:fixture"); err != nil || binding == nil {
		t.Fatalf("original binding should remain: %v, err=%v", binding, err)
	}
}
