package handler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"cyberstrike-ai/internal/database"
	"cyberstrike-ai/internal/security"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func usageRouter(db *database.DB, user string, perms map[string]bool, scope string) *gin.Engine {
	r := gin.New()
	h := NewConversationHandler(db, zap.NewNop())
	r.Use(func(c *gin.Context) {
		c.Set(security.ContextSessionKey, security.Session{UserID: user, Username: user, Scope: database.RBACScopeAll, Permissions: perms, PermissionScopes: map[string]string{"dashboard:read": scope, "chat:read": scope}})
	}, security.RBACMiddleware(db))
	r.GET("/api/usage/tokens", h.GetTokenUsageStats)
	r.GET("/api/conversations/:id/token-usage", h.GetConversationTokenUsageStats)
	return r
}

func usageNote(t *testing.T, db *database.DB, user, project string, at []string) string {
	t.Helper()
	note, err := db.CreateConversation(user, database.ConversationCreateMeta{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE conversations SET owner_user_id=? WHERE id=?", user, note.ID); err != nil {
		t.Fatal(err)
	}
	for i, stamp := range at {
		msg, err := db.AddMessage(note.ID, "assistant", "sample", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AddProcessDetail(msg.ID, note.ID, "agent_usage_summary", "usage", map[string]any{"model": fmt.Sprintf("label-%d", i), "modelCalls": 1, "promptTokens": 10 * (i + 1), "completionTokens": i + 1, "cachedTokens": i + 1, "cacheWriteTokens": 3 * (i + 1)}); err != nil {
			t.Fatal(err)
		}
		if res, err := db.Exec("UPDATE model_token_usage SET created_at=? WHERE message_id=?", stamp, msg.ID); err != nil {
			t.Fatal(err)
		} else if n, _ := res.RowsAffected(); n != 1 {
			t.Fatal("missing fixture")
		}
	}
	return note.ID
}

func TestUsageReadContract(t *testing.T) {
	db := newRESTSemanticsDB(t)
	for _, id := range []string{"p1", "p2"} {
		if _, err := db.CreateProject(&database.Project{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	stamps := []string{"2026-03-01T23:59:58+08:00", "2026-03-01 15:59:59", "2026-03-02T00:00:00+08:00", "2026-03-01T16:00:01Z"}
	a := usageNote(t, db, "alice", "p1", stamps)
	b := usageNote(t, db, "bob", "p2", stamps)
	perms := map[string]bool{"dashboard:read": true, "chat:read": true}
	own := usageRouter(db, "alice", perms, database.RBACScopeOwn)
	all := usageRouter(db, "bob", perms, database.RBACScopeAll)
	const window = "?since=2026-03-01T15:59:59Z&until=2026-03-01T16:00:00Z"
	const path = "/api/usage/tokens"
	for _, tc := range []struct {
		r       *gin.Engine
		url     string
		code, n int
	}{
		{own, path + window, 200, 2}, {own, path + window + "&project_id=p2", 200, 0},
		{own, path + window + "&conversation_id=" + b, 200, 0}, {all, path + window, 200, 4}, {all, path + window + "&project_id=p1", 200, 2},
		{own, "/api/conversations/" + a + "/token-usage" + window + "&conversation_id=" + b, 200, 2},
		{own, "/api/conversations/" + b + "/token-usage" + window, 403, 0},
		{usageRouter(db, "alice", map[string]bool{"chat:read": true}, database.RBACScopeOwn), path + window, 403, 0},
		{usageRouter(db, "", perms, database.RBACScopeOwn), path + window, 403, 0},
	} {
		w := restSemanticsRequest(tc.r, "GET", tc.url)
		if w.Code != tc.code {
			t.Errorf("status %d, want %d for %s", w.Code, tc.code, tc.url)
			continue
		}
		if tc.code != 200 {
			if strings.Contains(w.Body.String(), "totalTokens") {
				t.Error("forbidden response contains usage")
			}
			continue
		}
		var stats database.ModelTokenUsageStats
		if err := json.Unmarshal(w.Body.Bytes(), &stats); err != nil {
			t.Fatal(err)
		}
		want := int64(tc.n / 2 * 55)
		if stats.Summary.Events != int64(tc.n) || stats.Summary.TotalTokens != want || len(stats.Recent) != tc.n || stats.Recent == nil || stats.ByDay == nil || stats.ByModel == nil || stats.ByOrchestration == nil {
			t.Errorf("%s events=%d tokens=%d recent=%d want %d/%d", tc.url, stats.Summary.Events, stats.Summary.TotalTokens, len(stats.Recent), tc.n, want)
			continue
		}
		var sum int64
		days := map[string]int64{}
		var previous time.Time
		for _, row := range stats.Recent {
			if tc.r == own && row.ConversationID != a {
				t.Fatal("foreign row")
			}
			if row.CreatedAt.IsZero() || (!previous.IsZero() && row.CreatedAt.After(previous)) {
				t.Error("recent time order")
			}
			previous = row.CreatedAt
			sum += row.TotalTokens
			days[row.CreatedAt.Local().Format("2006-01-02")] += row.TotalTokens
		}
		if sum != want || len(days) != len(stats.ByDay) {
			t.Error("recent and day counts disagree")
		}
		for _, row := range stats.ByDay {
			if days[row.Key] != row.TotalTokens {
				t.Errorf("day %s expected %d got %d", row.Key, days[row.Key], row.TotalTokens)
			}
		}
		for _, group := range [][]database.ModelTokenUsageBreakdown{stats.ByModel, stats.ByOrchestration, stats.ByDay} {
			var tokens int64
			for _, row := range group {
				tokens += row.TotalTokens
			}
			if tokens != want {
				t.Error("group and total disagree")
			}
		}
	}
}

func TestUsageReadWindowParity(t *testing.T) {
	db := newRESTSemanticsDB(t)
	note := usageNote(t, db, "alice", "", []string{"2020-01-01 00:00:00", "2020-01-02 04:00:00"})
	usageNote(t, db, "bob", "", []string{"2020-01-01 00:00:00"})
	own := usageRouter(db, "alice", map[string]bool{"chat:read": true, "dashboard:read": true}, database.RBACScopeOwn)
	for _, path := range []string{"/api/usage/tokens", "/api/conversations/" + note + "/token-usage"} {
		w := restSemanticsRequest(own, "GET", path+"?since=2019-01-01&until=2021-01-01&limit=1")
		var stats database.ModelTokenUsageStats
		if err := json.Unmarshal(w.Body.Bytes(), &stats); err != nil || w.Code != 200 || stats.Summary.Events != 2 || stats.Summary.TotalTokens != 33 || len(stats.ByDay) != 2 || len(stats.Recent) != 1 || len(stats.ByModel) != 1 || stats.Recent[0].ConversationID != note || stats.Today.TotalTokens != 0 {
			t.Fatalf("%s: unexpected usage totals or limit, status=%d err=%v", path, w.Code, err)
		}
	}
}
