package deepassessment

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// AcceptanceModePerItem requires every acceptance line to have evidence before completion.
const AcceptanceModePerItem = "per_item"

const (
	AcceptanceSourceManual = "manual"
	AcceptanceSourceAgent  = "agent"
)

const AcceptanceSourcePageSize = 20

// AcceptanceLinkError reports that a fact was persisted but its acceptance
// binding could not be saved. Callers can surface a warning without asking the
// agent to retry the fact write.
type AcceptanceLinkError struct {
	Err error
}

func (e *AcceptanceLinkError) Error() string {
	if e == nil || e.Err == nil {
		return "The fact was saved, but linking it to the acceptance item failed"
	}
	return "The fact was saved, but linking it to the acceptance item failed: " + e.Err.Error()
}

func (e *AcceptanceLinkError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type AcceptanceMapping struct {
	FactIDs     []string `json:"fact_ids"`
	ReceiptIDs  []string `json:"receipt_ids"`
	NeedsReview bool     `json:"needs_review"`
	ReviewNote  string   `json:"review_note"`
	Revision    int64    `json:"revision"`
	Source      string   `json:"source,omitempty"`
}

type AcceptanceSource struct {
	ID         string   `json:"id"`
	StepID     string   `json:"step_id"`
	Title      string   `json:"title"`
	State      string   `json:"state"`
	ReceiptIDs []string `json:"receipt_ids,omitempty"`
	AssetIDs   []string `json:"-"`
	CreatedAt  string   `json:"created_at,omitempty"`
}

type AcceptanceRow struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
	Status string `json:"status"`
	AcceptanceMapping
	Facts    []AcceptanceSource `json:"facts"`
	Receipts []AcceptanceSource `json:"receipts"`
}

func AcceptanceCriteria(t *Task) []string {
	return acceptanceCriteria(t)
}

func acceptanceCriteria(t *Task) []string {
	text := strings.TrimSpace(t.Criteria)
	if text == "" || text == strings.TrimSpace(t.Objective) {
		return []string{strings.TrimSpace(t.Objective)}
	}
	var criteria []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			criteria = append(criteria, line)
		}
	}
	return criteria
}

type acceptanceQueryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func queryAcceptanceSources(db acceptanceQueryer, task, kind, suffix string, args ...any) ([]AcceptanceSource, error) {
	var query string
	switch kind {
	case "fact":
		query = `SELECT id,step_id,summary,confidence,evidence_json,assets_json,created_at FROM deep_assessment_facts WHERE task_id=?`
	case "receipt":
		query = `SELECT id,step_id,tool,status,'[]','[]',updated_at FROM deep_assessment_calls WHERE task_id=?
			AND ` + originalEvidenceTool
	default:
		return nil, fmt.Errorf("invalid evidence source kind")
	}
	rows, err := db.Query(query+suffix, append([]any{task}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []AcceptanceSource{}
	for rows.Next() {
		var item AcceptanceSource
		var refs, assets string
		if err = rows.Scan(&item.ID, &item.StepID, &item.Title, &item.State, &refs, &assets, &item.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(refs), &item.ReceiptIDs); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(assets), &item.AssetIDs); err != nil {
			return nil, err
		}
		sources = append(sources, item)
	}
	return sources, rows.Err()
}

func (s *Store) AcceptanceSources(task, kind, search string, offset int) ([]AcceptanceSource, error) {
	column, order := "summary", "created_at"
	if kind == "receipt" {
		column, order = "tool", "updated_at"
	}
	search = Clip(strings.TrimSpace(search), 300)
	return queryAcceptanceSources(s.DB, task, kind, " AND (instr(lower("+column+"),lower(?))>0 OR instr(id,?)>0 OR instr(step_id,?)>0) ORDER BY "+order+" DESC,id LIMIT ? OFFSET ?", search, search, search, AcceptanceSourcePageSize+1, max(0, offset))
}

func acceptanceSourcesByID(db acceptanceQueryer, task, kind string, ids []string) (map[string]AcceptanceSource, error) {
	out := make(map[string]AcceptanceSource, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	data, _ := json.Marshal(ids)
	sources, err := queryAcceptanceSources(db, task, kind, ` AND id IN (SELECT value FROM json_each(?))`, string(data))
	for _, source := range sources {
		out[source.ID] = source
	}
	return out, err
}

// AcceptanceGate is the completion rule for one saved task version.
// A task with no per-item mode and no saved mapping is legacy: the model verdict
// can still finish it. Enabling per-item acceptance, or saving any mapping, keeps
// the task incomplete while any required line is missing evidence or waiting for review.
type AcceptanceGate struct {
	Legacy   bool
	Blocking bool
	Version  string
	Reason   string
}

func (s *Store) AcceptanceGate(t *Task) (AcceptanceGate, error) {
	return acceptanceGate(s.DB, t)
}

func acceptanceGate(db acceptanceQueryer, t *Task) (AcceptanceGate, error) {
	var manualSaved int
	if err := db.QueryRow(`SELECT COUNT(*) FROM deep_assessment_acceptance WHERE task_id=? AND COALESCE(json_extract(mapping,'$.source'),'manual')<>'agent'`, t.ID).Scan(&manualSaved); err != nil {
		return AcceptanceGate{}, err
	}
	matrix, err := acceptanceMatrix(db, t)
	if err != nil {
		return AcceptanceGate{}, err
	}
	missingGoals, goalVersion, err := requiredGoalCoverageGaps(db, t.ID)
	if err != nil {
		return AcceptanceGate{}, err
	}
	hasGoals := goalVersion != ""
	gate := AcceptanceGate{Legacy: t.AcceptanceMode != AcceptanceModePerItem && manualSaved == 0 && !hasGoals, Version: acceptanceVersion(t, matrix, goalVersion)}
	if gate.Legacy {
		return gate, nil
	}
	labels := graphLabelsFor(t.Language)
	if t.AcceptanceMode == AcceptanceModePerItem || manualSaved > 0 {
		for _, row := range matrix {
			switch row.Status {
			case "missing":
				gate.Blocking = true
				gate.Reason = labels.missingEvidence
			case "needs_review":
				gate.Blocking = true
				if gate.Reason == "" {
					gate.Reason = labels.pendingAcceptance
				}
			}
		}
	}
	if len(missingGoals) > 0 {
		gate.Blocking = true
		if gate.Reason == "" {
			gate.Reason = labels.missingCoverage + strings.Join(missingGoals, ", ")
		}
	}
	return gate, nil
}

func requiredGoalCoverageGaps(db acceptanceQueryer, taskID string) ([]string, string, error) {
	rows, err := db.Query(`SELECT goal_id, risk_class FROM deep_assessment_goals WHERE task_id=? ORDER BY goal_id`, taskID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	type goalRow struct{ id, risk string }
	var goals []goalRow
	var ver strings.Builder
	for rows.Next() {
		var g goalRow
		if err = rows.Scan(&g.id, &g.risk); err != nil {
			return nil, "", err
		}
		goals = append(goals, g)
		fmt.Fprintf(&ver, "goal:%s=%s\n", g.id, g.risk)
	}
	if err = rows.Err(); err != nil || len(goals) == 0 {
		return nil, "", err
	}
	var missing []string
	seen := map[string]bool{}
	for _, g := range goals {
		risk := strings.TrimSpace(g.risk)
		if risk == "" {
			continue
		}
		key := strings.ToLower(risk)
		var validCount, openFollowUp int
		err = db.QueryRow(`SELECT
			COALESCE(SUM(CASE
				WHEN l.outcome='reported' THEN 1
				WHEN l.outcome IN ('ruled_out','not_applicable') AND trim(l.reason)<>'' THEN 1
				WHEN l.outcome='no_issue_found' AND (
					EXISTS(SELECT 1 FROM deep_assessment_calls c WHERE c.id=l.evidence AND c.task_id=l.task_id AND c.status='completed' AND c.`+originalEvidenceTool+`) OR
					EXISTS(SELECT 1 FROM deep_assessment_facts f WHERE f.id=l.evidence AND f.task_id=l.task_id AND `+trustedObservation+`)
				) THEN 1
				ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN l.outcome='needs_follow_up' THEN 1 ELSE 0 END), 0)
			FROM deep_assessment_coverage l WHERE l.task_id=? AND lower(l.risk_area)=?`, taskID, key).Scan(&validCount, &openFollowUp)
		if err != nil {
			return nil, "", err
		}
		fmt.Fprintf(&ver, "cov:%s=%d/%d\n", key, validCount, openFollowUp)
		if (validCount == 0 || openFollowUp > 0) && !seen[key] {
			seen[key] = true
			missing = append(missing, risk)
		}
	}
	return missing, ver.String(), nil
}

func acceptanceVersion(t *Task, rows []AcceptanceRow, extra ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n%s\n", t.AcceptanceMode, t.Criteria, strings.Join(extra, "\n"))
	for _, row := range rows {
		fmt.Fprintf(&b, "%d\t%s\t%d\t%t\t%s\t%s\t%s\t%s\n", row.Number, row.Status, row.Revision, row.NeedsReview, row.Source, strings.Join(row.FactIDs, ","), strings.Join(row.ReceiptIDs, ","), row.ReviewNote)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func (s *Store) AcceptanceMatrix(t *Task) ([]AcceptanceRow, error) {
	return acceptanceMatrix(s.DB, t)
}

func acceptanceMatrix(db acceptanceQueryer, t *Task) ([]AcceptanceRow, error) {
	criteria := acceptanceCriteria(t)
	matrix := make([]AcceptanceRow, len(criteria))
	for i, text := range criteria {
		matrix[i] = AcceptanceRow{Number: i + 1, Text: text, Status: "missing"}
	}
	rows, err := db.Query(`SELECT criterion,revision,mapping FROM deep_assessment_acceptance WHERE task_id=? ORDER BY criterion`, t.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var factIDs, receiptIDs []string
	for rows.Next() {
		var number int
		var revision int64
		var mapping string
		if err = rows.Scan(&number, &revision, &mapping); err != nil {
			return nil, err
		}
		if number < 1 || number > len(matrix) {
			continue
		}
		row := &matrix[number-1]
		if err = json.Unmarshal([]byte(mapping), &row.AcceptanceMapping); err != nil {
			return nil, err
		}
		if row.Source == "" {
			row.Source = AcceptanceSourceManual
		}
		row.Revision = revision
		factIDs = append(factIDs, row.FactIDs...)
		receiptIDs = append(receiptIDs, row.ReceiptIDs...)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	facts, err := acceptanceSourcesByID(db, t.ID, "fact", factIDs)
	if err != nil {
		return nil, err
	}
	for _, fact := range facts {
		receiptIDs = append(receiptIDs, fact.ReceiptIDs...)
	}
	receipts, err := acceptanceSourcesByID(db, t.ID, "receipt", receiptIDs)
	if err != nil {
		return nil, err
	}
	for i := range matrix {
		resolveAcceptanceRow(&matrix[i], facts, receipts)
	}
	return matrix, nil
}

func resolveAcceptanceRow(row *AcceptanceRow, facts, receipts map[string]AcceptanceSource) {
	review := row.NeedsReview
	seen := map[string]bool{}
	for _, id := range row.ReceiptIDs {
		receipt, ok := receipts[id]
		review = review || !ok || receipt.State != "completed"
		if ok {
			row.Receipts = append(row.Receipts, receipt)
			seen[id] = true
		}
	}
	for _, id := range row.FactIDs {
		fact, ok := facts[id]
		if !ok {
			review = true
			continue
		}
		review = review || fact.State != "observed" || len(fact.ReceiptIDs) == 0
		validIDs := make([]string, 0, len(fact.ReceiptIDs))
		for _, ref := range fact.ReceiptIDs {
			receipt, ok := receipts[ref]
			if !ok || receipt.StepID != fact.StepID {
				review = true
				continue
			}
			review = review || receipt.State != "completed"
			validIDs = append(validIDs, ref)
			if !seen[ref] {
				row.Receipts = append(row.Receipts, receipt)
				seen[ref] = true
			}
		}
		fact.ReceiptIDs = validIDs
		row.Facts = append(row.Facts, fact)
	}
	switch {
	case review:
		row.Status = "needs_review"
	case len(row.Receipts) > 0:
		row.Status = "has_evidence"
	}
}

func (s *Store) SaveAcceptanceMapping(t *Task, number int, mapping AcceptanceMapping) error {
	if number < 1 || number > len(acceptanceCriteria(t)) {
		return sql.ErrNoRows
	}
	mapping.ReviewNote = strings.TrimSpace(mapping.ReviewNote)
	if len(mapping.FactIDs) > 32 || len(mapping.ReceiptIDs) > 32 || len([]rune(mapping.ReviewNote)) > 2000 || mapping.Revision < 0 {
		return fmt.Errorf("acceptance items can link at most 32 facts and 32 direct receipts, and review notes can contain at most 2000 characters")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var revision int64
	if err = tx.QueryRow(`SELECT COALESCE((SELECT revision FROM deep_assessment_acceptance WHERE task_id=? AND criterion=?),0)`, t.ID, number).Scan(&revision); err != nil {
		return err
	}
	if mapping.Revision != revision {
		return ErrConflict
	}
	for _, source := range []struct {
		kind string
		ids  *[]string
	}{{"fact", &mapping.FactIDs}, {"receipt", &mapping.ReceiptIDs}} {
		ids := slices.Clone(*source.ids)
		slices.Sort(ids)
		ids = slices.Compact(ids)
		matches, err := acceptanceSourcesByID(tx, t.ID, source.kind, ids)
		if err != nil {
			return err
		}
		if len(matches) != len(ids) {
			return fmt.Errorf("evidence does not exist, is not an original receipt, or does not belong to this assessment")
		}
		*source.ids = ids
	}
	mapping.Revision = 0 // The column is the source of truth for optimistic edits.
	mapping.Source = AcceptanceSourceManual
	data, _ := json.Marshal(mapping)
	if _, err = tx.Exec(`INSERT INTO deep_assessment_acceptance(task_id,criterion,revision,mapping) VALUES(?,?,?,?)
		ON CONFLICT(task_id,criterion) DO UPDATE SET revision=excluded.revision,mapping=excluded.mapping`, t.ID, number, revision+1, string(data)); err != nil {
		return err
	}
	return tx.Commit()
}

func resolveOriginalReceiptIDs(db acceptanceQueryer, taskID string, refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		var id string
		err := db.QueryRow(`SELECT id FROM deep_assessment_calls WHERE task_id=? AND (id=? OR execution_id=?) AND status='completed' AND `+originalEvidenceTool+` LIMIT 1`, taskID, ref, ref).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("evidence does not exist, is not a successful original receipt, or does not belong to this assessment: %s", ref)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func appendUniqueLimited(existing, incoming []string, limit int) []string {
	merged := make([]string, 0, len(existing)+len(incoming))
	seen := map[string]bool{}
	for _, list := range [][]string{existing, incoming} {
		for _, id := range list {
			id = strings.TrimSpace(id)
			if id != "" && !seen[id] {
				seen[id] = true
				merged = append(merged, id)
			}
		}
	}
	if len(merged) > limit {
		merged = merged[len(merged)-limit:]
	}
	return merged
}

func isTrustedObservedAcceptanceFact(f AcceptanceSource, receipts map[string]AcceptanceSource) bool {
	if f.State != "observed" || len(f.ReceiptIDs) == 0 {
		return false
	}
	for _, ref := range f.ReceiptIDs {
		r, ok := receipts[ref]
		if !ok || r.StepID != f.StepID || r.State != "completed" {
			return false
		}
	}
	return true
}

// UpsertAgentAcceptanceMapping merges agent-identified facts/receipts into one acceptance row.
// Rows manually edited by a human reviewer (source="manual" or legacy empty) are never overwritten.
func (s *Store) UpsertAgentAcceptanceMapping(t *Task, number int, input AcceptanceMapping) (bool, error) {
	if t == nil || number < 1 || number > len(acceptanceCriteria(t)) {
		return false, sql.ErrNoRows
	}
	note := Clip(strings.TrimSpace(input.ReviewNote), 2000)
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	factIDs := appendUniqueLimited(nil, input.FactIDs, 32)
	if len(factIDs) > 0 {
		matches, err := acceptanceSourcesByID(tx, t.ID, "fact", factIDs)
		if err != nil {
			return false, err
		}
		if len(matches) != len(factIDs) {
			return false, fmt.Errorf("evidence does not exist, is not an original receipt, or does not belong to this assessment")
		}
	}
	receiptIDs, err := resolveOriginalReceiptIDs(tx, t.ID, input.ReceiptIDs)
	if err != nil {
		return false, err
	}
	if len(receiptIDs) > 32 {
		receiptIDs = receiptIDs[len(receiptIDs)-32:]
	}
	if len(factIDs) == 0 && len(receiptIDs) == 0 && !input.NeedsReview && note == "" {
		return false, fmt.Errorf("provide at least one linked fact ID, original receipt ID, or review note")
	}

	var revision int64
	var existingRaw string
	var existing AcceptanceMapping
	err = tx.QueryRow(`SELECT revision, mapping FROM deep_assessment_acceptance WHERE task_id=? AND criterion=?`, t.ID, number).Scan(&revision, &existingRaw)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if err == nil {
		if unmarshalErr := json.Unmarshal([]byte(existingRaw), &existing); unmarshalErr != nil {
			return false, unmarshalErr
		}
		if existing.Source != AcceptanceSourceAgent {
			return false, nil
		}
	}

	mergedFacts := appendUniqueLimited(existing.FactIDs, factIDs, 64)
	mergedReceipts := appendUniqueLimited(existing.ReceiptIDs, receiptIDs, 64)

	factsMap, err := acceptanceSourcesByID(tx, t.ID, "fact", mergedFacts)
	if err != nil {
		return false, err
	}
	allReceiptRefs := slices.Clone(mergedReceipts)
	for _, f := range factsMap {
		allReceiptRefs = append(allReceiptRefs, f.ReceiptIDs...)
	}
	receiptsMap, err := acceptanceSourcesByID(tx, t.ID, "receipt", allReceiptRefs)
	if err != nil {
		return false, err
	}

	hasStrongEvidence := false
	for _, id := range mergedFacts {
		if f, ok := factsMap[id]; ok && isTrustedObservedAcceptanceFact(f, receiptsMap) {
			hasStrongEvidence = true
			break
		}
	}
	if !hasStrongEvidence {
		for _, id := range mergedReceipts {
			if r, ok := receiptsMap[id]; ok && r.State == "completed" {
				hasStrongEvidence = true
				break
			}
		}
	}
	if hasStrongEvidence && !input.NeedsReview {
		keptFacts := make([]string, 0, len(mergedFacts))
		for _, id := range mergedFacts {
			if f, ok := factsMap[id]; ok && isTrustedObservedAcceptanceFact(f, receiptsMap) {
				keptFacts = append(keptFacts, id)
			}
		}
		mergedFacts = keptFacts
		keptReceipts := make([]string, 0, len(mergedReceipts))
		for _, id := range mergedReceipts {
			if r, ok := receiptsMap[id]; ok && r.State == "completed" {
				keptReceipts = append(keptReceipts, id)
			}
		}
		mergedReceipts = keptReceipts
	}
	if len(mergedFacts) > 32 {
		mergedFacts = mergedFacts[len(mergedFacts)-32:]
	}
	if len(mergedReceipts) > 32 {
		mergedReceipts = mergedReceipts[len(mergedReceipts)-32:]
	}
	slices.Sort(mergedFacts)
	mergedFacts = slices.Compact(mergedFacts)
	slices.Sort(mergedReceipts)
	mergedReceipts = slices.Compact(mergedReceipts)

	mergedNote := note
	if mergedNote == "" && input.NeedsReview && existing.NeedsReview {
		mergedNote = existing.ReviewNote
	}
	updated := AcceptanceMapping{
		FactIDs:     mergedFacts,
		ReceiptIDs:  mergedReceipts,
		NeedsReview: input.NeedsReview,
		ReviewNote:  mergedNote,
		Source:      AcceptanceSourceAgent,
	}
	if revision > 0 && slices.Equal(existing.FactIDs, updated.FactIDs) && slices.Equal(existing.ReceiptIDs, updated.ReceiptIDs) &&
		existing.NeedsReview == updated.NeedsReview && existing.ReviewNote == updated.ReviewNote && existing.Source == updated.Source {
		return false, nil
	}
	data, _ := json.Marshal(updated)
	if _, err = tx.Exec(`INSERT INTO deep_assessment_acceptance(task_id,criterion,revision,mapping) VALUES(?,?,?,?)
		ON CONFLICT(task_id,criterion) DO UPDATE SET revision=excluded.revision,mapping=excluded.mapping`, t.ID, number, revision+1, string(data)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// SyncSingleCriterionEvidence populates Criterion 1 from verified task evidence when the task
// has a single acceptance item (either inherited Objective or verified steps passed in stepFilter).
func (s *Store) SyncSingleCriterionEvidence(t *Task, stepFilter []string) (bool, error) {
	if t == nil || len(acceptanceCriteria(t)) != 1 {
		return false, nil
	}
	stepAllowed := map[string]bool{}
	for _, id := range stepFilter {
		if id = strings.TrimSpace(id); id != "" {
			stepAllowed[id] = true
		}
	}
	filterSteps := len(stepAllowed) > 0

	rows, err := s.DB.Query(`SELECT f.id, f.step_id FROM deep_assessment_facts f WHERE f.task_id=? AND `+trustedObservation+` ORDER BY f.created_at DESC, f.id DESC LIMIT 64`, t.ID)
	if err != nil {
		return false, err
	}
	var factIDs []string
	for rows.Next() {
		var id, stepID string
		if scanErr := rows.Scan(&id, &stepID); scanErr != nil {
			rows.Close()
			return false, scanErr
		}
		if filterSteps && !stepAllowed[stepID] {
			continue
		}
		factIDs = append(factIDs, id)
		if len(factIDs) >= 32 {
			break
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return false, err
	}

	var receiptIDs []string
	if len(factIDs) == 0 {
		for _, st := range t.Steps {
			if st.Status != "completed" || (filterSteps && !stepAllowed[st.ID]) {
				continue
			}
			for _, ref := range st.Evidence {
				receiptIDs = append(receiptIDs, ref)
				if len(receiptIDs) >= 32 {
					break
				}
			}
			if len(receiptIDs) >= 32 {
				break
			}
		}
		if len(receiptIDs) > 0 {
			resolved, resolveErr := resolveOriginalReceiptIDs(s.DB, t.ID, receiptIDs)
			if resolveErr == nil {
				receiptIDs = resolved
			} else {
				receiptIDs = nil
			}
		}
		if len(receiptIDs) == 0 {
			callRows, callErr := s.DB.Query(`SELECT id, step_id FROM deep_assessment_calls WHERE task_id=? AND status='completed' AND `+originalEvidenceTool+` ORDER BY updated_at DESC, id DESC LIMIT 64`, t.ID)
			if callErr != nil {
				return false, callErr
			}
			for callRows.Next() {
				var id, stepID string
				if scanErr := callRows.Scan(&id, &stepID); scanErr != nil {
					callRows.Close()
					return false, scanErr
				}
				if filterSteps && !stepAllowed[stepID] {
					continue
				}
				receiptIDs = append(receiptIDs, id)
				if len(receiptIDs) >= 32 {
					break
				}
			}
			callRows.Close()
			if err = callRows.Err(); err != nil {
				return false, err
			}
		}
	}
	if len(factIDs) == 0 && len(receiptIDs) == 0 {
		return false, nil
	}
	return s.UpsertAgentAcceptanceMapping(t, 1, AcceptanceMapping{FactIDs: factIDs, ReceiptIDs: receiptIDs})
}

func (s *Store) SyncInheritedAcceptance(t *Task) (bool, error) {
	if t == nil || t.AcceptanceMode == AcceptanceModePerItem || len(acceptanceCriteria(t)) != 1 {
		return false, nil
	}
	return s.SyncSingleCriterionEvidence(t, nil)
}
