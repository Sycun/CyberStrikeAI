package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
)

func TestNormalizeBatchQueueConcurrency(t *testing.T) {
	if got := normalizeBatchQueueConcurrency(0); got != DefaultBatchQueueConcurrency {
		t.Fatalf("expected default %d, got %d", DefaultBatchQueueConcurrency, got)
	}
	if got := normalizeBatchQueueConcurrency(99); got != MaxBatchQueueConcurrency {
		t.Fatalf("expected max %d, got %d", MaxBatchQueueConcurrency, got)
	}
}

func TestClaimNextPendingTaskParallel(t *testing.T) {
	m := NewBatchTaskManager(zap.NewNop())
	queue, err := m.CreateBatchQueue("test", "", "single", "manual", "", "", nil, 3, []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("CreateBatchQueue: %v", err)
	}
	m.UpdateQueueStatus(queue.ID, BatchQueueStatusRunning)

	t1, ok1 := m.ClaimNextPendingTask(queue.ID)
	t2, ok2 := m.ClaimNextPendingTask(queue.ID)
	if !ok1 || !ok2 || t1.ID == t2.ID {
		t.Fatalf("expected two distinct claims, got ok1=%v ok2=%v t1=%v t2=%v", ok1, ok2, t1, t2)
	}
	if t1.Status != BatchTaskStatusRunning || t2.Status != BatchTaskStatusRunning {
		t.Fatalf("claimed tasks should be running")
	}
	t3, ok3 := m.ClaimNextPendingTask(queue.ID)
	if !ok3 {
		t.Fatal("expected third claim")
	}
	_, ok4 := m.ClaimNextPendingTask(queue.ID)
	if ok4 {
		t.Fatal("expected no fourth pending task")
	}
	_ = t3
}

func TestBatchQueueExecutionShouldStop(t *testing.T) {
	t.Parallel()
	if !batchQueueExecutionShouldStop(nil, false) {
		t.Fatal("expected stop when queue missing")
	}
	if !batchQueueExecutionShouldStop(nil, true) {
		t.Fatal("expected stop when queue is nil but exists=true")
	}
	q := &BatchTaskQueue{Status: BatchQueueStatusRunning}
	if batchQueueExecutionShouldStop(q, true) {
		t.Fatal("expected continue when running")
	}
	q.Status = BatchQueueStatusCancelled
	if !batchQueueExecutionShouldStop(q, true) {
		t.Fatal("expected stop when cancelled")
	}
}

func TestBatchSubTaskConversationMetaKeepsQueueRole(t *testing.T) {
	t.Parallel()

	meta := batchSubTaskConversationMeta(nil, &BatchTaskQueue{Role: " Penetration Testing "})
	if meta.Source != "batch_task" {
		t.Fatalf("expected batch_task source, got %q", meta.Source)
	}
	if meta.RoleName != "Penetration Testing" {
		t.Fatalf("expected queue role to be stored on child conversation, got %q", meta.RoleName)
	}
}

func TestDeleteQueueBlockedWhileExecutorActive(t *testing.T) {
	t.Parallel()
	m := NewBatchTaskManager(zap.NewNop())
	queue, err := m.CreateBatchQueue("test", "", "single", "manual", "", "", nil, 1, []string{"hello"})
	if err != nil {
		t.Fatalf("CreateBatchQueue: %v", err)
	}
	if !m.TryMarkQueueExecutor(queue.ID) {
		t.Fatal("expected to mark executor")
	}
	m.UpdateQueueStatus(queue.ID, BatchQueueStatusCancelled)

	err = m.DeleteQueue(queue.ID)
	if !errors.Is(err, ErrBatchQueueExecutorActive) {
		t.Fatalf("expected ErrBatchQueueExecutorActive, got %v", err)
	}
	if _, ok := m.GetBatchQueue(queue.ID); !ok {
		t.Fatal("queue should still exist while executor active")
	}

	m.UnmarkQueueExecutor(queue.ID)
	if err := m.DeleteQueue(queue.ID); err != nil {
		t.Fatalf("expected delete after executor unmarked, got %v", err)
	}
	if _, ok := m.GetBatchQueue(queue.ID); ok {
		t.Fatal("queue should be deleted")
	}
}

func TestDeleteQueueBlockedWhileRunning(t *testing.T) {
	t.Parallel()
	m := NewBatchTaskManager(zap.NewNop())
	queue, err := m.CreateBatchQueue("test", "", "single", "manual", "", "", nil, 1, []string{"hello"})
	if err != nil {
		t.Fatalf("CreateBatchQueue: %v", err)
	}
	m.UpdateQueueStatus(queue.ID, BatchQueueStatusRunning)

	err = m.DeleteQueue(queue.ID)
	if !errors.Is(err, ErrBatchQueueStillRunning) {
		t.Fatalf("expected ErrBatchQueueStillRunning, got %v", err)
	}
}

func TestBlockedTasksEnterQueueSummary(t *testing.T) {
	h := &AgentHandler{batchTaskManager: NewBatchTaskManager(zap.NewNop()), logger: zap.NewNop()}
	all, err := h.batchTaskManager.CreateBatchQueue("all blocked", "", "single", "manual", "", "", nil, 1, []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	h.batchTaskManager.UpdateQueueStatus(all.ID, BatchQueueStatusRunning)
	h.batchTaskManager.UpdateTaskStatus(all.ID, all.Tasks[0].ID, BatchTaskStatusBlocked, "", "asset collection could not be confirmed")
	h.batchTaskManager.UpdateTaskStatus(all.ID, all.Tasks[1].ID, BatchTaskStatusBlocked, "", "asset collection could not be confirmed")
	h.tryFinalizeBatchQueue(all.ID)
	got, ok := h.batchTaskManager.GetBatchQueue(all.ID)
	if !ok || got.LastRunError == "" || !strings.Contains(got.LastRunError, "2 item(s) blocked") || !strings.Contains(got.LastRunError, "asset collection could not be confirmed") {
		t.Fatalf("all blocked finished without a reason: ok=%v err=%q", ok, got.LastRunError)
	}

	mixed, err := h.batchTaskManager.CreateBatchQueue("mixed", "", "single", "manual", "", "", nil, 1, []string{"done", "held"})
	if err != nil {
		t.Fatal(err)
	}
	h.batchTaskManager.UpdateQueueStatus(mixed.ID, BatchQueueStatusRunning)
	h.batchTaskManager.UpdateTaskStatus(mixed.ID, mixed.Tasks[0].ID, BatchTaskStatusCompleted, "ok", "")
	h.batchTaskManager.UpdateTaskStatus(mixed.ID, mixed.Tasks[1].ID, BatchTaskStatusBlocked, "", "member is currently not visible")
	h.tryFinalizeBatchQueue(mixed.ID)
	got, ok = h.batchTaskManager.GetBatchQueue(mixed.ID)
	if !ok || got.Status != BatchQueueStatusCompleted || !strings.Contains(got.LastRunError, "1 item(s) blocked") || !strings.Contains(got.LastRunError, "member is currently not visible") {
		t.Fatalf("mixed result: ok=%v status=%s err=%q", ok, got.Status, got.LastRunError)
	}
}

func TestTryMarkQueueExecutorDedupes(t *testing.T) {
	t.Parallel()
	m := NewBatchTaskManager(zap.NewNop())
	if !m.TryMarkQueueExecutor("q-1") {
		t.Fatal("first mark should succeed")
	}
	if m.TryMarkQueueExecutor("q-1") {
		t.Fatal("second mark should fail")
	}
	m.UnmarkQueueExecutor("q-1")
	if !m.TryMarkQueueExecutor("q-1") {
		t.Fatal("mark after unmark should succeed")
	}
}

func TestBatchQueueScheduleReenableAndUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &AgentHandler{
		batchTaskManager: NewBatchTaskManager(zap.NewNop()),
		batchCronParser:  cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor),
		logger:           zap.NewNop(),
	}
	r := gin.New()
	r.PUT("/api/batch-tasks/:queueId/schedule", h.UpdateBatchQueueSchedule)
	r.PUT("/api/batch-tasks/:queueId/schedule-enabled", h.SetBatchQueueScheduleEnabled)

	queue, err := h.batchTaskManager.CreateBatchQueue("sched-test", "", "single", "manual", "", "", nil, 1, []string{"scan target"})
	if err != nil {
		t.Fatal(err)
	}
	h.batchTaskManager.SetScheduleEnabled(queue.ID, false)

	// Switch manual -> cron and verify ScheduleEnabled + future NextRunAt
	putJSON := func(url, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, url, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	w := putJSON("/api/batch-tasks/"+queue.ID+"/schedule", `{"scheduleMode":"cron","cronExpr":"0 */2 * * *"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update schedule status=%d body=%s", w.Code, w.Body.String())
	}
	updated, _ := h.batchTaskManager.GetBatchQueue(queue.ID)
	if updated.ScheduleMode != "cron" || updated.CronExpr != "0 */2 * * *" || !updated.ScheduleEnabled || updated.NextRunAt == nil || !updated.NextRunAt.After(time.Now()) {
		t.Fatalf("unexpected cron schedule state: %+v", updated)
	}

	// Disable schedule, expire NextRunAt, then re-enable and verify NextRunAt refreshes into the future
	w = putJSON("/api/batch-tasks/"+queue.ID+"/schedule-enabled", `{"scheduleEnabled":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("disable schedule status=%d", w.Code)
	}
	past := time.Now().Add(-2 * time.Hour)
	h.batchTaskManager.UpdateQueueSchedule(queue.ID, "cron", "0 */2 * * *", &past)

	w = putJSON("/api/batch-tasks/"+queue.ID+"/schedule-enabled", `{"scheduleEnabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("enable schedule status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Queue BatchTaskQueue `json:"queue"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Queue.ScheduleEnabled || resp.Queue.NextRunAt == nil || !resp.Queue.NextRunAt.After(time.Now()) {
		t.Fatalf("re-enabling cron should refresh expired nextRunAt, got: %+v", resp.Queue)
	}
}
