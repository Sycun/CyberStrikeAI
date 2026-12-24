package attachment

import (
	"errors"
	"testing"
)

type fixture struct {
	found bool
	err   error
}

func (f fixture) LookupChatUploadArtifact(string) (string, string, bool, error) {
	if !f.found {
		return "", "", false, f.err
	}
	return "private", "alice", true, f.err
}
func (fixture) UserCanAccessResource(user, scope, kind, id string) bool {
	return user == "alice" && kind == "conversation" && id == "shared"
}

func TestAttachmentParentPrivacy(t *testing.T) {
	actor := Access{UserID: "alice", Scope: "own"}
	path := "2026-01-01/shared/document.txt"
	if parent, ok, err := actor.Resolve(fixture{}, path); err != nil || !ok || parent != "shared" {
		t.Fatal("legacy path not resolved")
	}
	if parent, ok, err := actor.Resolve(fixture{found: true}, path); err != nil || !ok || parent != "" {
		t.Fatal("uploader should not receive private parent metadata")
	}
	actor.UserID = "bob"
	if _, ok, _ := actor.Resolve(fixture{found: true}, path); ok {
		t.Fatal("foreign file")
	}
	actor.UserID = "alice"
	if _, ok, err := actor.Resolve(fixture{err: errors.New("read error")}, path); ok || err == nil {
		t.Fatal("lookup failure must not fall back to directory")
	}
}
