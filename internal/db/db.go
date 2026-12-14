package db

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Dialect identifies the SQL engine for JSON extraction and filter expressions.
type Dialect string

const (
	DialectPostgres   Dialect = "postgres"
	DialectMySQL      Dialect = "mysql"
	DialectClickHouse Dialect = "clickhouse"
	DialectRedis      Dialect = "redis"
	DialectMongoDB    Dialect = "mongodb"
	DialectSQLite     Dialect = "sqlite"
)

// AccessLevel defines Agent & console write policies (F-DS-01).
type AccessLevel string

const (
	AccessReadOnly           AccessLevel = "ro"
	AccessWriteNeedsApproval AccessLevel = "approval"
	AccessUnrestricted       AccessLevel = "rw"
	AccessSchemaOnly         AccessLevel = "schema"
)

// JSONType represents the JSON value kind of a leaf or container node.
type JSONType string

const (
	JSONString JSONType = "string"
	JSONNumber JSONType = "number"
	JSONBool   JSONType = "bool"
	JSONNull   JSONType = "null"
	JSONObject JSONType = "object"
	JSONArray  JSONType = "array"
)

func (t JSONType) Scalar() bool {
	return t == JSONString || t == JSONNumber || t == JSONBool || t == JSONNull
}

// Seg is a single path segment in a JSON document (object key or array index).
type Seg struct {
	Key     string
	Index   int
	IsIndex bool
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func isIdent(s string) bool { return identRe.MatchString(s) }

func quoteIdent(col string) string {
	if isIdent(col) {
		return col
	}
	return `"` + strings.ReplaceAll(col, `"`, `""`) + `"`
}

func sqlEscape(s string) string {
	return strings.ReplaceAll(s, `'`, `''`)
}

// JSONPath formats p as a standard JSONPath string (e.g. $.operator.name or $[1].sku).
func JSONPath(p []Seg) string {
	var b strings.Builder
	b.WriteString("$")
	for _, s := range p {
		if s.IsIndex {
			fmt.Fprintf(&b, "[%d]", s.Index)
		} else if isIdent(s.Key) {
			b.WriteByte('.')
			b.WriteString(s.Key)
		} else {
			fmt.Fprintf(&b, "[%q]", s.Key)
		}
	}
	return b.String()
}

// Expr generates the dialect-specific SQL extraction expression (F-DS-09, §4.15):
// - PostgreSQL: ext->'operator'->>'name' / items->1->>'sku'
// - MySQL:      ext->>'$.operator.name'
// - ClickHouse: JSONExtractString(ext, 'operator', 'name') (1-based array index)
func Expr(d Dialect, col string, p []Seg, leaf JSONType) string {
	if len(p) == 0 {
		return quoteIdent(col)
	}
	switch d {
	case DialectPostgres:
		var b strings.Builder
		b.WriteString(quoteIdent(col))
		for i, s := range p {
			op := "->"
			if i == len(p)-1 && leaf.Scalar() {
				op = "->>"
			}
			if s.IsIndex {
				fmt.Fprintf(&b, "%s%d", op, s.Index)
			} else {
				fmt.Fprintf(&b, "%s'%s'", op, sqlEscape(s.Key))
			}
		}
		return b.String()
	case DialectMySQL:
		op := "->"
		if leaf.Scalar() {
			op = "->>"
		}
		return fmt.Sprintf("%s%s'%s'", quoteIdent(col), op, sqlEscape(JSONPath(p)))
	case DialectClickHouse:
		fn := "JSONExtractRaw"
		switch leaf {
		case JSONString:
			fn = "JSONExtractString"
		case JSONNumber:
			fn = "JSONExtractFloat"
		case JSONBool:
			fn = "JSONExtractBool"
		}
		args := []string{quoteIdent(col)}
		for _, s := range p {
			if s.IsIndex {
				args = append(args, strconv.Itoa(s.Index+1))
			} else {
				args = append(args, "'"+sqlEscape(s.Key)+"'")
			}
		}
		return fn + "(" + strings.Join(args, ", ") + ")"
	default:
		return fmt.Sprintf("json_extract(%s, '%s')", quoteIdent(col), sqlEscape(JSONPath(p)))
	}
}

// FilterCondition builds the SQL predicate for F-DS-10 ("按此值筛选").
func FilterCondition(d Dialect, col string, p []Seg, leaf JSONType, val any) string {
	expr := Expr(d, col, p, leaf)
	switch leaf {
	case JSONNull:
		return expr + " IS NULL"
	case JSONNumber:
		if d == DialectPostgres {
			return fmt.Sprintf("(%s)::numeric = %v", expr, val)
		}
		return fmt.Sprintf("%s = %v", expr, val)
	case JSONBool:
		if d == DialectPostgres {
			return fmt.Sprintf("(%s)::boolean = %v", expr, val)
		}
		return fmt.Sprintf("%s = %v", expr, val)
	default:
		return fmt.Sprintf("%s = '%s'", expr, sqlEscape(fmt.Sprint(val)))
	}
}

var clauseTailRe = regexp.MustCompile(`(?i)\b(GROUP\s+BY|ORDER\s+BY|LIMIT|OFFSET)\b`)
var whereRe = regexp.MustCompile(`(?i)\bWHERE\b`)

// AppendFilterSQL injects a filter condition into sql before GROUP BY / ORDER BY / LIMIT.
func AppendFilterSQL(sql, cond string) string {
	trimmed := strings.TrimSpace(sql)
	hasSemi := strings.HasSuffix(trimmed, ";")
	trimmed = strings.TrimSuffix(trimmed, ";")
	prefix := " WHERE "
	if whereRe.MatchString(trimmed) {
		prefix = "\n  AND "
	}
	var out string
	if loc := clauseTailRe.FindStringIndex(trimmed); loc != nil {
		out = strings.TrimRight(trimmed[:loc[0]], " \t\n") + prefix + cond + "\n" + trimmed[loc[0]:]
	} else {
		out = trimmed + prefix + cond
	}
	if hasSemi {
		out += ";"
	}
	return out
}

// IsWriteSQL reports whether sql starts with a mutating keyword (DML/DDL).
func IsWriteSQL(sql string) bool {
	s := strings.TrimSpace(sql)
	// Strip leading -- comments
	for strings.HasPrefix(s, "--") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = strings.TrimSpace(s[nl+1:])
		} else {
			return false
		}
	}
	end := strings.IndexFunc(s, unicode.IsSpace)
	first := s
	if end > 0 {
		first = s[:end]
	}
	switch strings.ToUpper(first) {
	case "SELECT", "WITH", "EXPLAIN", "SHOW", "DESCRIBE", "DESC", "PRAGMA":
		return false
	default:
		return first != ""
	}
}
