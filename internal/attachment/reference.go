// Package attachment resolves the ownership of ordinary uploaded documents.
// It does not open files or perform mutations.
package attachment

import (
	"path/filepath"
	"strings"
)

type Reader interface {
	LookupChatUploadArtifact(path string) (conversation, owner string, found bool, err error)
	UserCanAccessResource(user, scope, kind, id string) bool
}

type Access struct {
	UserID, Scope string
	All           bool
}

// Resolve returns the visible parent and the file access decision separately.
// The original uploader can retain access to the file without access to its
// parent conversation's title or project. Only unregistered legacy files
// derive their ownership from the directory name.
func (a Access) Resolve(r Reader, path string) (parent string, allowed bool, err error) {
	if !a.All && strings.TrimSpace(a.UserID) == "" {
		return "", false, nil
	}
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(path)))
	if !filepath.IsLocal(rel) {
		return "", false, nil
	}
	rel = filepath.ToSlash(rel)
	conversation, owner, found, err := r.LookupChatUploadArtifact(rel)
	if err != nil {
		return "", false, err
	}
	if !found {
		parts := strings.Split(rel, "/")
		if len(parts) >= 2 {
			conversation = parts[1]
		}
	}
	if a.All {
		return conversation, true, nil
	}
	if conversation != "" && conversation != "_manual" && r.UserCanAccessResource(a.UserID, a.Scope, "conversation", conversation) {
		return conversation, true, nil
	}
	return "", found && strings.TrimSpace(owner) == a.UserID, nil
}
