package database

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

type ExternalMCPTrustSnapshot struct {
	ServerName    string    `json:"server_name"`
	CatalogSHA256 string    `json:"catalog_sha256"`
	ToolsJSON     string    `json:"tools_json"`
	ApprovedBy    string    `json:"approved_by"`
	ApprovedAt    time.Time `json:"approved_at"`
	Note          string    `json:"note,omitempty"`
}

func (db *DB) ensureExternalMCPTrustTable() error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS external_mcp_trust_snapshots (
		server_name TEXT PRIMARY KEY,
		catalog_sha256 TEXT NOT NULL,
		tools_json TEXT NOT NULL,
		approved_by TEXT NOT NULL,
		approved_at DATETIME NOT NULL,
		note TEXT NOT NULL DEFAULT ''
	);`)
	return err
}

func (db *DB) GetExternalMCPTrustSnapshot(serverName string) (*ExternalMCPTrustSnapshot, error) {
	if err := db.ensureExternalMCPTrustTable(); err != nil {
		return nil, err
	}
	var snap ExternalMCPTrustSnapshot
	err := db.QueryRow(`SELECT server_name, catalog_sha256, tools_json, approved_by, approved_at, note
		FROM external_mcp_trust_snapshots WHERE server_name=?`, strings.TrimSpace(serverName)).Scan(
		&snap.ServerName, &snap.CatalogSHA256, &snap.ToolsJSON, &snap.ApprovedBy, &snap.ApprovedAt, &snap.Note,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func (db *DB) ListExternalMCPTrustSnapshots() (map[string]*ExternalMCPTrustSnapshot, error) {
	if err := db.ensureExternalMCPTrustTable(); err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT server_name, catalog_sha256, tools_json, approved_by, approved_at, note FROM external_mcp_trust_snapshots`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*ExternalMCPTrustSnapshot{}
	for rows.Next() {
		var snap ExternalMCPTrustSnapshot
		if err := rows.Scan(&snap.ServerName, &snap.CatalogSHA256, &snap.ToolsJSON, &snap.ApprovedBy, &snap.ApprovedAt, &snap.Note); err != nil {
			return nil, err
		}
		cp := snap
		out[snap.ServerName] = &cp
	}
	return out, rows.Err()
}

func (db *DB) SaveExternalMCPTrustSnapshot(snap ExternalMCPTrustSnapshot) error {
	if err := db.ensureExternalMCPTrustTable(); err != nil {
		return err
	}
	if snap.ApprovedAt.IsZero() {
		snap.ApprovedAt = time.Now().UTC()
	}
	_, err := db.Exec(`INSERT INTO external_mcp_trust_snapshots(server_name, catalog_sha256, tools_json, approved_by, approved_at, note)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(server_name) DO UPDATE SET
			catalog_sha256=excluded.catalog_sha256,
			tools_json=excluded.tools_json,
			approved_by=excluded.approved_by,
			approved_at=excluded.approved_at,
			note=excluded.note`,
		strings.TrimSpace(snap.ServerName), snap.CatalogSHA256, snap.ToolsJSON,
		strings.TrimSpace(snap.ApprovedBy), snap.ApprovedAt.UTC(), strings.TrimSpace(snap.Note))
	return err
}

func (db *DB) DeleteExternalMCPTrustSnapshot(serverName string) error {
	if err := db.ensureExternalMCPTrustTable(); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM external_mcp_trust_snapshots WHERE server_name=?`, strings.TrimSpace(serverName))
	return err
}
