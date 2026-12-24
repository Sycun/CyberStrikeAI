package audit

import (
	"cyberstrike-ai/internal/audit/query"
	"cyberstrike-ai/internal/database"
)

// History delegates storage reads without exposing a write API to query.
type History struct{ DB *database.DB }

func (h History) Count(filter query.Filter) (int64, error) { return h.DB.CountAuditLogs(filter) }

func (h History) Get(id string) (*query.Log, error) {
	row, err := h.DB.GetAuditLogByID(id)
	if row != nil {
		protectDetail(row)
	}
	return row, err
}

func (h History) List(filter query.Filter) ([]*query.Log, error) {
	return protectedRows(h.DB.ListAuditLogs(filter))
}

func (h History) Export(filter query.Filter) ([]*query.Log, error) {
	return protectedRows(h.DB.ListAuditLogsForExport(filter))
}

func protectedRows(logs []*query.Log, err error) ([]*query.Log, error) {
	for _, row := range logs {
		protectDetail(row)
	}
	return logs, err
}

// Historical imports can predate write-time redaction. Do not truncate
// the already persisted detail a second time.
func protectDetail(row *query.Log) {
	if row != nil && row.Detail != nil {
		row.Detail = sanitizeValue("", row.Detail).(map[string]interface{})
	}
}
