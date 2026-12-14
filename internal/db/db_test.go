package db

import (
	"strings"
	"testing"
)

func TestDialectExpressionsAndFilter(t *testing.T) {
	opName := []Seg{{Key: "operator"}, {Key: "name"}}
	if got := JSONPath(opName); got != "$.operator.name" {
		t.Fatalf("JSONPath=%q", got)
	}
	if got := Expr(DialectPostgres, "ext", opName, JSONString); got != "ext->'operator'->>'name'" {
		t.Fatalf("PG=%q", got)
	}
	if got := Expr(DialectMySQL, "ext", opName, JSONString); got != "ext->>'$.operator.name'" {
		t.Fatalf("MySQL=%q", got)
	}
	if got := Expr(DialectClickHouse, "ext", opName, JSONString); got != "JSONExtractString(ext, 'operator', 'name')" {
		t.Fatalf("CH=%q", got)
	}

	// PRD F-DS-10 acceptance test: items->1->>'sku' = 'C-007'
	skuPath := []Seg{{Index: 1, IsIndex: true}, {Key: "sku"}}
	cond := FilterCondition(DialectPostgres, "items", skuPath, JSONString, "C-007")
	if cond != "items->1->>'sku' = 'C-007'" {
		t.Fatalf("cond=%q", cond)
	}
	sql := "SELECT * FROM refund_audit WHERE diff_cents < 0 ORDER BY id DESC;"
	updated := AppendFilterSQL(sql, cond)
	if !strings.Contains(updated, "AND items->1->>'sku' = 'C-007'") || !strings.Contains(updated, "ORDER BY id DESC;") {
		t.Fatalf("unexpected AppendFilterSQL:\n%s", updated)
	}

	// ClickHouse array index is 1-based
	if got := Expr(DialectClickHouse, "items", skuPath, JSONString); got != "JSONExtractString(items, 2, 'sku')" {
		t.Fatalf("CH array=%q", got)
	}
}
