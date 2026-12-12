package database

import (
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap"
)

func newAssetChangeDB(t *testing.T, path string) *DB {
	t.Helper()
	db, err := NewDB(path, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func addAssetProject(t *testing.T, db *DB, name, scope string) string {
	t.Helper()
	project, err := db.CreateProject(&Project{Name: name, ScopeJSON: scope})
	if err != nil {
		t.Fatal(err)
	}
	return project.ID
}

func refreshAssetProject(t *testing.T, db *DB, project string, want int) []*Asset {
	t.Helper()
	if _, err := db.SyncProjectPrecipitatedAssets(project, "", true); err != nil {
		t.Fatal(err)
	}
	rows, total, err := db.ListAssets(100, 0, AssetListFilter{ProjectID: project}, RBACListAccess{Scope: RBACScopeAll})
	if err != nil || total != want || len(rows) != want {
		t.Fatalf("after refresh: got %d rows, total=%d, want %d, err=%v", len(rows), total, want, err)
	}
	return rows
}

func TestAssetManualUnbindSurvivesOtherProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	db := newAssetChangeDB(t, path)
	const scope = `{"targets":["https://192.0.2.6","https://192.0.2.7"]}`
	a := addAssetProject(t, db, "A", scope)
	b := addAssetProject(t, db, "B", scope)
	c := addAssetProject(t, db, "C", scope)
	access := RBACListAccess{Scope: RBACScopeAll}
	rows := refreshAssetProject(t, db, a, 2)
	if _, err := db.UpdateAssetsProject([]string{rows[0].ID}, "", access); err != nil {
		t.Fatal(err)
	}
	rows[1].ProjectID = ""
	if err := db.UpdateAsset(rows[1].ID, rows[1], access); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = newAssetChangeDB(t, path)
	for _, project := range []string{c, b, a} {
		refreshAssetProject(t, db, project, 0)
	}
	for _, r := range rows {
		item, err := db.GetAsset(r.ID, access)
		if err != nil || item.ProjectID != "" {
			t.Fatalf("unbound asset changed: %+v, %v", item, err)
		}
	}
	if _, err := db.UpdateAssetsProject([]string{rows[0].ID}, b, access); err != nil {
		t.Fatal(err)
	}
	res, err := db.UpsertAssets([]*Asset{{ProjectID: b, Host: rows[1].Host, IP: rows[1].IP, Port: rows[1].Port, Protocol: rows[1].Protocol}}, "", true)
	if err != nil || res.Updated != 1 {
		t.Fatalf("manual import: %+v, %v", res, err)
	}
	refreshAssetProject(t, db, b, 2)
	refreshAssetProject(t, db, a, 0)
	var locked int
	if err := db.QueryRow("SELECT count(*) FROM assets WHERE manually_unbound <> 0").Scan(&locked); err != nil || locked != 0 {
		t.Fatalf("explicit assignments left %d locked rows: %v", locked, err)
	}
}

func TestAssetManualUnbindUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db := newAssetChangeDB(t, path)
	a := addAssetProject(t, db, "A", "")
	b := addAssetProject(t, db, "B", `{"targets":["https://192.0.2.6","https://192.0.2.7"]}`)
	assets := []*Asset{{Host: "https://192.0.2.6"}, {Host: "https://192.0.2.7"}}
	if _, err := db.UpsertAssets(assets, "", true); err != nil {
		t.Fatal(err)
	}
	// Match the preceding schema. Only the first row has an unbind marker
	// from its last modification. The second has an unrelated, older move.
	if _, err := db.Exec(`ALTER TABLE assets DROP COLUMN manually_unbound`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO asset_suppressions(scope_project_id,dedup_key,reason,updated_at)
		SELECT ?,dedup_key,'reassigned',CASE WHEN id=? THEN updated_at ELSE '2020-01-01' END FROM assets`, a, assets[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = newAssetChangeDB(t, path)
	if got := refreshAssetProject(t, db, b, 1); got[0].ID != assets[1].ID {
		t.Fatalf("legacy unbind incorrectly adopted: %s", got[0].ID)
	}
}

func TestAssetManualUnbindConversationAdoption(t *testing.T) {
	db := newAssetChangeDB(t, filepath.Join(t.TempDir(), "assets.db"))
	a := addAssetProject(t, db, "A", "")
	b := addAssetProject(t, db, "B", "")
	access := RBACListAccess{Scope: RBACScopeAll}
	conv, err := db.CreateConversation("records", ConversationCreateMeta{})
	if err != nil {
		t.Fatal(err)
	}
	locked := &Asset{IP: "192.0.2.1", ProjectID: a}
	ordinary := &Asset{IP: "192.0.2.2"}
	if _, err := db.UpsertAssets([]*Asset{locked, ordinary}, "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.UpdateAssetsProject([]string{locked.ID}, "", access); err != nil {
		t.Fatal(err)
	}
	// An address correction should preserve a user's decision to keep the row unassigned.
	if err := db.UpdateAsset(locked.ID, &Asset{IP: "192.0.2.3"}, access); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE assets SET last_scan_conversation_id=?, owner_user_id='user'", conv.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.SetConversationProjectID(conv.ID, b); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetAsset(locked.ID, access); err != nil || got.ProjectID != "" {
		t.Errorf("conversation binding moved unbound row: %+v, %v", got, err)
	}
	if got, err := db.GetAsset(ordinary.ID, access); err != nil || got.ProjectID != b {
		t.Fatalf("ordinary row did not follow conversation: %+v, %v", got, err)
	}
	for _, global := range []bool{true, false} {
		if _, err := db.SyncProjectPrecipitatedAssets(b, "user", global); err != nil {
			t.Fatal(err)
		}
		if got, err := db.GetAsset(locked.ID, access); err != nil || got.ProjectID != "" {
			t.Errorf("project refresh moved unbound row (global=%t): %+v, %v", global, got, err)
		}
	}
}

func TestAssetManualMergeAndEditPersist(t *testing.T) {
	db := newAssetChangeDB(t, filepath.Join(t.TempDir(), "assets.db"))
	p := addAssetProject(t, db, "A", `{"targets":["http://192.0.2.6","https://192.0.2.6","https://192.0.2.7"]}`)
	access := RBACListAccess{Scope: RBACScopeAll}
	rows := refreshAssetProject(t, db, p, 3)
	byPort := map[int]*Asset{}
	var edited *Asset
	for _, row := range rows {
		if row.IP == "192.0.2.7" {
			edited = row
		} else {
			byPort[row.Port] = row
		}
	}
	if edited == nil || byPort[80] == nil || byPort[443] == nil {
		t.Fatal("expected one editable row and two rows for the same address")
	}
	if _, err := db.MergeAssets(byPort[443], []string{byPort[80].ID}, access, access); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAsset(edited.ID, &Asset{ProjectID: p, Host: "https://192.0.2.8"}, access); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		rows = refreshAssetProject(t, db, p, 2)
		for _, row := range rows {
			if row.ID != byPort[443].ID && row.ID != edited.ID {
				t.Fatalf("unexpected replacement: %+v", row)
			}
		}
	}
	reimport, err := db.UpsertAssets([]*Asset{{ProjectID: p, Host: "http://192.0.2.6"}, {ProjectID: p, Host: "https://192.0.2.7"}}, "", true)
	if err != nil || reimport.Created != 2 {
		t.Fatalf("manual restore: %+v, %v", reimport, err)
	}
	refreshAssetProject(t, db, p, 4)
}

func TestAssetManualMergeKeepsOnlyFinalIdentity(t *testing.T) {
	db := newAssetChangeDB(t, filepath.Join(t.TempDir(), "assets.db"))
	p := addAssetProject(t, db, "A", `{"targets":["http://192.0.2.6","https://192.0.2.6"]}`)
	access := RBACListAccess{Scope: RBACScopeAll}
	rows := refreshAssetProject(t, db, p, 2)
	primary := *rows[1]
	primary.ID = rows[0].ID
	if _, err := db.MergeAssets(&primary, []string{rows[1].ID}, access, access); err != nil {
		t.Fatal(err)
	}
	saved := refreshAssetProject(t, db, p, 1)[0]
	if saved.ID != primary.ID || assetDedupKey(saved) != assetDedupKey(&primary) {
		t.Fatalf("lost merged identity: %+v", saved)
	}
	var suppressed int
	if err := db.QueryRow("SELECT count(*) FROM asset_suppressions WHERE dedup_key=?", assetDedupKey(saved)).Scan(&suppressed); err != nil || suppressed != 0 {
		t.Fatalf("surviving row suppressed: %d, %v", suppressed, err)
	}
}

func TestAssetTimeFiltersCompareInstants(t *testing.T) {
	db := newAssetChangeDB(t, filepath.Join(t.TempDir(), "assets.db"))
	assets := []*Asset{{IP: "192.0.2.1"}, {IP: "192.0.2.2"}, {IP: "192.0.2.3"}}
	if _, err := db.UpsertAssets(assets, ""); err != nil {
		t.Fatal(err)
	}
	for i, stamp := range []string{"2026-12-01 07:30:00+08:00", "2026-11-30 23:30:00+00:00", "2026-12-01 00:00:00+00:00"} {
		if _, err := db.Exec("UPDATE assets SET first_seen_at=?, last_seen_at=?, last_scan_at=? WHERE id=?", stamp, stamp, stamp, assets[i].ID); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	lower := cutoff.Add(-time.Hour).In(time.FixedZone("UTC+8", 8*3600))
	for name, filter := range map[string]AssetListFilter{
		"first": {FirstSeenAfter: &lower, FirstSeenBefore: &cutoff},
		"last":  {LastSeenAfter: &lower, LastSeenBefore: &cutoff},
		"scan":  {LastScanAfter: &lower, LastScanBefore: &cutoff},
	} {
		t.Run(name, func(t *testing.T) {
			rows, total, err := db.ListAssets(10, 0, filter, RBACListAccess{Scope: RBACScopeAll})
			if err != nil || total != 2 || len(rows) != 2 || rows[0].IP != "192.0.2.1" || rows[1].IP != "192.0.2.2" {
				t.Fatalf("expected both representations of 23:30 UTC, got %d rows, err=%v", total, err)
			}
		})
	}
}
