package main

import (
	"path/filepath"
	"testing"
)

func TestOperatorInjectionBlocked(t *testing.T) {
	row := Row{"email": "alice@test.com"}
	if _, err := matchFilter(row, map[string]any{"email": map[string]any{"$where": "1==1"}}); err == nil {
		t.Fatal("expected error for disallowed $where operator")
	}
}

func TestPathTraversalBlocked(t *testing.T) {
	if _, err := safeVaultPath(t.TempDir(), "../../etc/passwd.json"); err == nil {
		t.Fatal("expected error for path traversal")
	}
}

func TestEmptyWhereRefused(t *testing.T) {
	mvPath := filepath.Join(t.TempDir(), "test.qj.json")
	if err := InitMiniVault(mvPath); err != nil {
		t.Fatal(err)
	}
	v, _ := OpenVault(mvPath)
	_ = v.WriteTable("users", Table{{"id": 1, "name": "Alice"}})
	if _, err := ExecuteMutation(v, MutationSpec{Op: "delete", Table: "users"}, false); err == nil {
		t.Fatal("expected error for delete without where")
	}
}

func TestCompositeJoinAndPivot(t *testing.T) {
	mvPath := filepath.Join(t.TempDir(), "test.qj.json")
	if err := InitMiniVault(mvPath); err != nil {
		t.Fatal(err)
	}
	v, _ := OpenVault(mvPath)
	_ = v.WriteTable("users", Table{
		{"org": "a", "id": 1, "name": "Alice"},
		{"org": "b", "id": 1, "name": "Bob"},
	})
	_ = v.WriteTable("orders", Table{
		{"org": "a", "user_id": 1, "amount": 50.0},
		{"org": "a", "user_id": 1, "amount": 25.0},
		{"org": "b", "user_id": 1, "amount": 100.0},
	})

	res, err := ExecuteQuery(v, QuerySpec{
		From: "users",
		Join: &JoinSpec{
			From:    "orders",
			Type:    "inner",
			OnLeft:  []string{"org", "id"},
			OnRight: []string{"org", "user_id"},
			As:      "o",
		},
		Pivot: &PivotSpec{
			GroupBy: []string{"name"},
			Metrics: map[string]string{"total": "sum:o.amount", "cnt": "count:*"},
		},
	})
	if err != nil {
		t.Fatalf("query failed: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(res))
	}
}