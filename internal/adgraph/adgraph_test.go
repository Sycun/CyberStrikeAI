package adgraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestADGraphShortestPathToDomainAdmins(t *testing.T) {
	root := t.TempDir()
	bhJSON := `{
  "meta": {"type": "groups"},
  "data": [
    {
      "ObjectIdentifier": "S-1-5-21-100-1001",
      "Properties": {"name": "SVC_BACKUP@CORP.LOCAL", "hasspn": true},
      "ObjectType": "User"
    },
    {
      "ObjectIdentifier": "S-1-5-21-100-2001",
      "Properties": {"name": "TIER1_OPS@CORP.LOCAL"},
      "ObjectType": "Group",
      "Aces": [
        {"PrincipalSID": "S-1-5-21-100-1001", "RightName": "AddMember"}
      ]
    },
    {
      "ObjectIdentifier": "S-1-5-21-100-512",
      "Properties": {"name": "DOMAIN ADMINS@CORP.LOCAL", "highvalue": true},
      "ObjectType": "Group",
      "Members": [
        {"ObjectIdentifier": "S-1-5-21-100-2001", "ObjectType": "Group"}
      ]
    }
  ]
}`
	snapPath := filepath.Join(root, "bh_groups.json")
	if err := os.WriteFile(snapPath, []byte(bhJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(func() []string { return []string{root} })
	g, err := svc.LoadGraph(snapPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := g.Summarize()
	if sum.TotalNodes < 3 || len(sum.HighValueTargets) == 0 {
		t.Fatalf("unexpected AD summary: %+v", sum)
	}
	paths := g.ShortestPaths("SVC_BACKUP", "DOMAIN ADMINS", 5)
	if len(paths) != 1 || paths[0].Hops != 2 {
		t.Fatalf("expected 2-hop path SVC_BACKUP -> TIER1_OPS -> DOMAIN ADMINS, got %+v", paths)
	}
}
