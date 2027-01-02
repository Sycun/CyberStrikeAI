package codegraph

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodeGraphIndexRoutesCallGraphAndDataflowPaths(t *testing.T) {
	root := t.TempDir()
	src := `package demo

import (
	"database/sql"
	"github.com/gin-gonic/gin"
)

func Register(r *gin.Engine, db *sql.DB) {
	r.GET("/api/orders", HandleListOrders)
}

func HandleListOrders(c *gin.Context) {
	filter := c.Query("tenant")
	runOrderLookup(nil, filter)
}

func runOrderLookup(db *sql.DB, tenant string) {
	_, _ = db.Query("SELECT id FROM orders WHERE tenant = " + tenant)
}
`
	if err := os.WriteFile(filepath.Join(root, "orders.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(func() []string { return []string{root} })

	// 1. Path confinement blocks escaping outside root.
	if _, err := svc.BuildIndex(filepath.Join(root, "..")); err == nil {
		t.Fatal("expected workspace confinement error for parent directory")
	}

	idx, err := svc.BuildIndex(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.SearchSymbols("HandleListOrders", 10)) != 1 {
		t.Fatalf("expected symbol HandleListOrders, got %+v", idx.Symbols)
	}
	routes := idx.FindRoutes("/api/orders")
	if len(routes) != 1 || routes[0].Handler != "HandleListOrders" {
		t.Fatalf("expected route /api/orders -> HandleListOrders, got %+v", routes)
	}
	callers := idx.CallersOf("runOrderLookup", 10)
	if len(callers) != 1 || callers[0].Caller != "HandleListOrders" {
		t.Fatalf("expected caller HandleListOrders, got %+v", callers)
	}
	paths := idx.TraceDataflowPaths("database_query", 4)
	if len(paths) == 0 || paths[0].EntrySymbol != "HandleListOrders" || paths[0].SinkSymbol != "runOrderLookup" {
		t.Fatalf("expected inter-procedural dataflow path HandleListOrders -> runOrderLookup, got %+v", paths)
	}
}
