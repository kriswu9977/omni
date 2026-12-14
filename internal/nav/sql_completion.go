package nav

import (
	"fmt"
	"regexp"
	"strings"
)

// SQLColumnMeta holds column metadata for schema-aware DataGrip-style SQL autocomplete.
type SQLColumnMeta struct {
	Name     string
	Type     string
	Nullable bool
	IsPK     bool
}

// SQLSchemaMeta holds tables and columns inside one database schema/namespace.
type SQLSchemaMeta struct {
	Name    string
	Tables  []string
	Columns map[string][]SQLColumnMeta // tableName -> columns
}

// SQLCompletionCtx provides live database schema context to CompleteSQL.
type SQLCompletionCtx struct {
	Dialect      string // "postgres" | "mysql" | "sqlite" | "clickhouse" | "redis"
	Database     string
	ActiveSchema string
	Schemas      []SQLSchemaMeta
}

var (
	reSQLTableRef = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+(?:(?:"?([A-Za-z_][A-Za-z0-9_]*)"?\.)?"?([A-Za-z_][A-Za-z0-9_]*)"?)(?:\s+(?:AS\s+)?([A-Za-z_][A-Za-z0-9_]*))?`)
	sqlAliasStop  = map[string]bool{
		"WHERE": true, "ON": true, "SET": true, "VALUES": true, "LEFT": true, "RIGHT": true,
		"INNER": true, "OUTER": true, "FULL": true, "CROSS": true, "JOIN": true, "GROUP": true,
		"ORDER": true, "HAVING": true, "LIMIT": true, "OFFSET": true, "UNION": true, "EXCEPT": true,
		"INTERSECT": true, "RETURNING": true, "AND": true, "OR": true, "USING": true, "AS": true,
	}
)

// CompleteSQL returns context-aware SQL (or Redis) autocomplete items at byte offset `off`,
// supporting table/alias dot-completion (`fm.`, `public.`), FROM/JOIN table completion,
// SELECT/WHERE/ORDER BY column completion, dialect functions, and DataGrip live snippets.
func CompleteSQL(query string, off int, explicit bool, ctx SQLCompletionCtx) (startOffset int, items []CompletionItem) {
	if off < 0 {
		off = 0
	}
	if off > len(query) {
		off = len(query)
	}
	lineStart := strings.LastIndexByte(query[:off], '\n') + 1
	beforeCaret := query[lineStart:off]

	// Skip inside line comments unless explicitly requested
	if !explicit {
		tb := strings.TrimSpace(beforeCaret)
		if strings.HasPrefix(tb, "--") || strings.HasPrefix(tb, "#") {
			return off, nil
		}
		if insideUnclosedSingleQuote(beforeCaret) {
			return off, nil
		}
	}

	// Extract typed word prefix
	wordStart := off
	for wordStart > lineStart {
		b := query[wordStart-1]
		if isASCIIWordByte(b) || b == ':' {
			if ctx.Dialect != "redis" && b == ':' {
				break
			}
			wordStart--
		} else {
			break
		}
	}
	prefix := query[wordStart:off]
	prefixLow := strings.ToLower(prefix)

	if strings.EqualFold(ctx.Dialect, "redis") {
		return wordStart, completeRedis(query[:wordStart], prefixLow, explicit, ctx)
	}

	// Build fast lookup maps across schemas
	allTables := map[string]string{}              // lower(table) -> canonical table name
	tableSchema := map[string]string{}            // lower(table) -> schema name
	tableCols := map[string][]SQLColumnMeta{}     // lower(table) -> columns
	schemaTables := map[string][]string{}         // lower(schema) -> tables
	schemaCanon := map[string]string{}            // lower(schema) -> canonical schema name
	activeScLow := strings.ToLower(ctx.ActiveSchema)

	for _, sc := range ctx.Schemas {
		scLow := strings.ToLower(sc.Name)
		schemaCanon[scLow] = sc.Name
		for _, tb := range sc.Tables {
			tbLow := strings.ToLower(tb)
			schemaTables[scLow] = append(schemaTables[scLow], tb)
			// Prefer active schema mapping when table name exists in multiple schemas
			if _, exists := allTables[tbLow]; !exists || scLow == activeScLow {
				allTables[tbLow] = tb
				tableSchema[tbLow] = sc.Name
			}
			if cols := sc.Columns[tb]; len(cols) > 0 {
				if _, exists := tableCols[tbLow]; !exists || scLow == activeScLow {
					tableCols[tbLow] = cols
				}
			}
		}
		// Also include any table present only in Columns map
		for tb, cols := range sc.Columns {
			tbLow := strings.ToLower(tb)
			if _, exists := tableCols[tbLow]; !exists || scLow == activeScLow {
				tableCols[tbLow] = cols
			}
			if _, exists := allTables[tbLow]; !exists {
				allTables[tbLow] = tb
				tableSchema[tbLow] = sc.Name
				schemaTables[scLow] = append(schemaTables[scLow], tb)
			}
		}
	}

	// Parse referenced tables & aliases anywhere in the current SQL statement
	aliasToTable := map[string]string{} // lower(alias) -> lower(table)
	var refTables []string              // ordered lower(table) names
	refSeen := map[string]bool{}
	for _, m := range reSQLTableRef.FindAllStringSubmatch(query, -1) {
		if len(m) < 4 {
			continue
		}
		tbLow := strings.ToLower(m[2])
		if tbLow == "" {
			continue
		}
		if !refSeen[tbLow] {
			refSeen[tbLow] = true
			refTables = append(refTables, tbLow)
		}
		alias := strings.TrimSpace(m[3])
		if alias != "" && !sqlAliasStop[strings.ToUpper(alias)] {
			aliasToTable[strings.ToLower(alias)] = tbLow
		}
	}

	var out []CompletionItem
	seen := map[string]bool{}
	add := func(it CompletionItem) {
		if it.Label == "" {
			return
		}
		if prefixLow != "" && !fuzzyContains(strings.ToLower(it.Label), prefixLow) {
			return
		}
		k := strings.ToLower(it.Label) + "|" + fmt.Sprint(it.Kind)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, it)
	}

	// 1. Dot completion: `schema.` -> tables, `table.` or `alias.` -> columns!
	if wordStart > lineStart && query[wordStart-1] == '.' {
		qEnd := wordStart - 1
		if qEnd > lineStart && query[qEnd-1] == '"' {
			qEnd--
		}
		qStart := qEnd
		for qStart > lineStart && isASCIIWordByte(query[qStart-1]) {
			qStart--
		}
		qual := strings.ToLower(query[qStart:qEnd])
		if qual == "" {
			return wordStart, nil
		}
		// 1a. Matches a table alias or table name -> suggest columns!
		targetTbl := qual
		if mapped, ok := aliasToTable[qual]; ok {
			targetTbl = mapped
		}
		if cols := tableCols[targetTbl]; len(cols) > 0 {
			canonTbl := allTables[targetTbl]
			if canonTbl == "" {
				canonTbl = targetTbl
			}
			for _, col := range cols {
				det := col.Type
				if col.IsPK {
					det = "PK · " + det
				}
				add(CompletionItem{
					Label:         col.Name,
					Detail:        det,
					Kind:          CompField,
					Insert:        col.Name,
					Documentation: fmt.Sprintf("%s.%s (%s)", canonTbl, col.Name, col.Type),
					Score:         300,
				})
			}
			add(CompletionItem{Label: "*", Detail: "all columns of " + canonTbl, Kind: CompField, Insert: "*", Score: 240})
		}
		// 1b. Matches a schema name -> suggest tables in that schema!
		if tbls := schemaTables[qual]; len(tbls) > 0 {
			scName := schemaCanon[qual]
			for _, tb := range tbls {
				det := "table · " + scName
				if n := len(tableCols[strings.ToLower(tb)]); n > 0 {
					det = fmt.Sprintf("table (%d cols) · %s", n, scName)
				}
				add(CompletionItem{
					Label:         tb,
					Detail:        det,
					Kind:          CompType,
					Insert:        tb,
					Documentation: fmt.Sprintf("%s.%s", scName, tb),
					Score:         290,
				})
			}
		}
		return wordStart, rankCompletions(out, prefixLow, 160)
	}

	if !explicit && len(prefix) == 0 {
		return wordStart, nil
	}

	// Determine active SQL clause right before the current token
	clause := detectSQLClause(query[:wordStart])

	// 2. Table & Schema suggestions (highest priority after FROM / JOIN / UPDATE / INTO / TABLE)
	tableBoost := 185
	if clause == "table" {
		tableBoost = 290
	}
	for _, sc := range ctx.Schemas {
		scLow := strings.ToLower(sc.Name)
		scBonus := 0
		if scLow == activeScLow || activeScLow == "" {
			scBonus = 25
		}
		add(CompletionItem{
			Label:  sc.Name,
			Detail: fmt.Sprintf("schema (%d tables)", len(sc.Tables)),
			Kind:   CompModule,
			Insert: sc.Name,
			Score:  tableBoost - 35 + scBonus,
		})
		for _, tb := range sc.Tables {
			tbLow := strings.ToLower(tb)
			det := "table"
			if sc.Name != "" {
				det = "table · " + sc.Name
			}
			if n := len(tableCols[tbLow]); n > 0 {
				det = fmt.Sprintf("%d cols · %s", n, sc.Name)
			}
			add(CompletionItem{
				Label:         tb,
				Detail:        det,
				Kind:          CompType,
				Insert:        tb,
				Documentation: formatTableDoc(sc.Name, tb, tableCols[tbLow]),
				Score:         tableBoost + scBonus,
			})
		}
	}

	// 3. Column & Alias suggestions (highest priority in SELECT / WHERE / ON / SET / GROUP BY / ORDER BY / HAVING)
	colBoost := 200
	if clause == "column" {
		colBoost = 295
	}
	// Suggest table aliases first when in column clause
	for alias, tbLow := range aliasToTable {
		canonTbl := allTables[tbLow]
		if canonTbl == "" {
			canonTbl = tbLow
		}
		add(CompletionItem{
			Label:  alias,
			Detail: "alias → " + canonTbl,
			Kind:   CompVariable,
			Insert: alias,
			Score:  colBoost + 10,
		})
	}
	// Columns of explicitly referenced tables get top score
	for _, tbLow := range refTables {
		canonTbl := allTables[tbLow]
		if canonTbl == "" {
			canonTbl = tbLow
		}
		for _, col := range tableCols[tbLow] {
			det := fmt.Sprintf("%s · %s", col.Type, canonTbl)
			if col.IsPK {
				det = "PK · " + det
			}
			add(CompletionItem{
				Label:         col.Name,
				Detail:        det,
				Kind:          CompField,
				Insert:        col.Name,
				Documentation: fmt.Sprintf("%s.%s (%s)", canonTbl, col.Name, col.Type),
				Score:         colBoost,
			})
		}
	}
	// If no table referenced yet (e.g. typing `SELECT na` before `FROM`), also suggest columns from active schema tables
	if len(refTables) == 0 && clause == "column" {
		colLimit := 0
		for _, sc := range ctx.Schemas {
			if activeScLow != "" && strings.ToLower(sc.Name) != activeScLow {
				continue
			}
			for _, tb := range sc.Tables {
				for _, col := range tableCols[strings.ToLower(tb)] {
					add(CompletionItem{
						Label:  col.Name,
						Detail: fmt.Sprintf("%s · %s", col.Type, tb),
						Kind:   CompField,
						Insert: col.Name,
						Score:  220,
					})
					colLimit++
					if colLimit >= 80 {
						break
					}
				}
				if colLimit >= 80 {
					break
				}
			}
		}
	}

	// 4. SQL Functions & Dialect Helpers
	funcScore := 170
	if clause == "column" {
		funcScore = 225
	}
	for _, fn := range sqlBuiltinFunctions(ctx.Dialect) {
		fn.Score = funcScore
		add(fn)
	}

	// 5. SQL Keywords & DataGrip Live Snippets
	for _, kw := range sqlKeywordsAndSnippets(ctx.Dialect) {
		add(kw)
	}

	return wordStart, rankCompletions(out, prefixLow, 220)
}

func completeRedis(before, prefixLow string, explicit bool, ctx SQLCompletionCtx) []CompletionItem {
	if !explicit && prefixLow == "" {
		return nil
	}
	trimmed := strings.TrimSpace(before)
	var out []CompletionItem
	seen := map[string]bool{}
	add := func(it CompletionItem) {
		if prefixLow != "" && !fuzzyContains(strings.ToLower(it.Label), prefixLow) {
			return
		}
		k := strings.ToLower(it.Label)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, it)
	}
	// If first token -> suggest Redis commands; if after command -> suggest cached keys!
	if trimmed == "" {
		cmds := []struct{ cmd, det string }{
			{"GET", "GET key"},
			{"SET", "SET key value [EX seconds]"},
			{"MGET", "MGET key [key ...]"},
			{"DEL", "DEL key [key ...]"},
			{"EXISTS", "EXISTS key"},
			{"TTL", "TTL key"},
			{"EXPIRE", "EXPIRE key seconds"},
			{"KEYS", "KEYS pattern"},
			{"SCAN", "SCAN cursor [MATCH pattern] [COUNT count]"},
			{"HGETALL", "HGETALL key"},
			{"HGET", "HGET key field"},
			{"HSET", "HSET key field value"},
			{"LRANGE", "LRANGE key start stop"},
			{"LPUSH", "LPUSH key element"},
			{"SMEMBERS", "SMEMBERS key"},
			{"ZRANGE", "ZRANGE key start stop [WITHSCORES]"},
			{"INCR", "INCR key"},
			{"TYPE", "TYPE key"},
			{"DBSIZE", "DBSIZE"},
			{"INFO", "INFO [section]"},
			{"PING", "PING"},
		}
		for _, c := range cmds {
			add(CompletionItem{Label: c.cmd, Detail: c.det, Kind: CompKeyword, Insert: c.cmd + " ", Score: 240})
		}
	} else {
		for _, sc := range ctx.Schemas {
			for _, key := range sc.Tables {
				add(CompletionItem{Label: key, Detail: "key · " + sc.Name, Kind: CompVariable, Insert: key, Score: 250})
			}
		}
	}
	return rankCompletions(out, prefixLow, 120)
}

func detectSQLClause(before string) string {
	// Tokenize words in `before` and look at the last SQL structural keyword
	toks := strings.FieldsFunc(strings.ToUpper(before), func(r rune) bool {
		return !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_')
	})
	for i := len(toks) - 1; i >= 0; i-- {
		switch toks[i] {
		case "FROM", "JOIN", "INTO", "UPDATE", "TRUNCATE", "TABLE", "DESCRIBE", "DESC":
			return "table"
		case "SELECT", "WHERE", "ON", "SET", "HAVING", "AND", "OR", "BY", "DISTINCT", "CASE", "WHEN", "THEN", "ELSE":
			return "column"
		case "LIMIT", "OFFSET", "VALUES":
			return "value"
		}
	}
	return "general"
}

func insideUnclosedSingleQuote(s string) bool {
	inS := false
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			if i+1 < len(s) && s[i+1] == '\'' {
				i++
				continue
			}
			inS = !inS
		}
	}
	return inS
}

func formatTableDoc(schema, table string, cols []SQLColumnMeta) string {
	if len(cols) == 0 {
		if schema != "" {
			return schema + "." + table
		}
		return table
	}
	var names []string
	for i, c := range cols {
		if i >= 6 {
			names = append(names, fmt.Sprintf("+%d more", len(cols)-6))
			break
		}
		names = append(names, c.Name+":"+c.Type)
	}
	prefix := table
	if schema != "" {
		prefix = schema + "." + table
	}
	return prefix + " (" + strings.Join(names, ", ") + ")"
}

func sqlBuiltinFunctions(dialect string) []CompletionItem {
	fns := []CompletionItem{
		{Label: "COUNT", Detail: "COUNT(*) / COUNT(expr)", Kind: CompFunction, Insert: "COUNT(*)"},
		{Label: "SUM", Detail: "SUM(expr)", Kind: CompFunction, Insert: "SUM()"},
		{Label: "AVG", Detail: "AVG(expr)", Kind: CompFunction, Insert: "AVG()"},
		{Label: "MIN", Detail: "MIN(expr)", Kind: CompFunction, Insert: "MIN()"},
		{Label: "MAX", Detail: "MAX(expr)", Kind: CompFunction, Insert: "MAX()"},
		{Label: "COALESCE", Detail: "COALESCE(val, fallback)", Kind: CompFunction, Insert: "COALESCE()"},
		{Label: "NULLIF", Detail: "NULLIF(a, b)", Kind: CompFunction, Insert: "NULLIF()"},
		{Label: "NOW", Detail: "NOW() current timestamp", Kind: CompFunction, Insert: "NOW()"},
		{Label: "LOWER", Detail: "LOWER(text)", Kind: CompFunction, Insert: "LOWER()"},
		{Label: "UPPER", Detail: "UPPER(text)", Kind: CompFunction, Insert: "UPPER()"},
		{Label: "CONCAT", Detail: "CONCAT(a, b, ...)", Kind: CompFunction, Insert: "CONCAT()"},
		{Label: "CAST", Detail: "CAST(expr AS type)", Kind: CompFunction, Insert: "CAST( AS )"},
		{Label: "ROW_NUMBER", Detail: "ROW_NUMBER() OVER (PARTITION BY ...)", Kind: CompFunction, Insert: "ROW_NUMBER() OVER ()"},
	}
	switch strings.ToLower(dialect) {
	case "postgres", "postgresql":
		fns = append(fns,
			CompletionItem{Label: "DATE_TRUNC", Detail: "DATE_TRUNC('day', ts)", Kind: CompFunction, Insert: "DATE_TRUNC('day', )"},
			CompletionItem{Label: "STRING_AGG", Detail: "STRING_AGG(col, ',')", Kind: CompFunction, Insert: "STRING_AGG(, ',')"},
			CompletionItem{Label: "JSONB_EXTRACT_PATH_TEXT", Detail: "JSONB_EXTRACT_PATH_TEXT(col, key)", Kind: CompFunction, Insert: "JSONB_EXTRACT_PATH_TEXT()"},
			CompletionItem{Label: "GENERATE_SERIES", Detail: "GENERATE_SERIES(start, stop)", Kind: CompFunction, Insert: "GENERATE_SERIES()"},
		)
	case "mysql":
		fns = append(fns,
			CompletionItem{Label: "DATE_FORMAT", Detail: "DATE_FORMAT(dt, '%Y-%m-%d')", Kind: CompFunction, Insert: "DATE_FORMAT(, '%Y-%m-%d')"},
			CompletionItem{Label: "GROUP_CONCAT", Detail: "GROUP_CONCAT(col SEPARATOR ',')", Kind: CompFunction, Insert: "GROUP_CONCAT()"},
			CompletionItem{Label: "IFNULL", Detail: "IFNULL(expr, fallback)", Kind: CompFunction, Insert: "IFNULL()"},
			CompletionItem{Label: "JSON_EXTRACT", Detail: "JSON_EXTRACT(doc, '$.path')", Kind: CompFunction, Insert: "JSON_EXTRACT(, '$.')"},
		)
	case "clickhouse":
		fns = append(fns,
			CompletionItem{Label: "toDate", Detail: "toDate(ts)", Kind: CompFunction, Insert: "toDate()"},
			CompletionItem{Label: "toStartOfHour", Detail: "toStartOfHour(ts)", Kind: CompFunction, Insert: "toStartOfHour()"},
			CompletionItem{Label: "uniqExact", Detail: "uniqExact(expr)", Kind: CompFunction, Insert: "uniqExact()"},
		)
	}
	return fns
}

func sqlKeywordsAndSnippets(dialect string) []CompletionItem {
	words := []string{
		"SELECT", "FROM", "WHERE", "JOIN", "LEFT JOIN", "INNER JOIN", "RIGHT JOIN", "FULL OUTER JOIN",
		"ON", "GROUP BY", "ORDER BY", "HAVING", "LIMIT", "OFFSET", "ASC", "DESC", "DISTINCT", "AS",
		"AND", "OR", "NOT", "IN", "NOT IN", "EXISTS", "BETWEEN", "LIKE", "IS NULL", "IS NOT NULL",
		"UNION", "UNION ALL", "WITH", "CASE", "WHEN", "THEN", "ELSE", "END",
		"INSERT INTO", "VALUES", "UPDATE", "SET", "DELETE FROM",
		"CREATE TABLE", "ALTER TABLE", "DROP TABLE", "CREATE INDEX", "EXPLAIN", "EXPLAIN ANALYZE",
		"BEGIN", "COMMIT", "ROLLBACK",
	}
	if strings.EqualFold(dialect, "postgres") || strings.EqualFold(dialect, "postgresql") {
		words = append(words, "ILIKE", "RETURNING", "ON CONFLICT", "LATERAL")
	}
	out := make([]CompletionItem, 0, len(words)+10)
	for _, w := range words {
		out = append(out, CompletionItem{Label: w, Detail: "SQL keyword", Kind: CompKeyword, Insert: w, Score: 160})
	}
	// DataGrip-style SQL Live Templates
	out = append(out,
		CompletionItem{Label: "sel", Detail: "SELECT * FROM table LIMIT 100;", Kind: CompSnippet, Insert: "SELECT * FROM  LIMIT 100;", Score: 195},
		CompletionItem{Label: "selc", Detail: "SELECT COUNT(*) FROM table;", Kind: CompSnippet, Insert: "SELECT COUNT(*) FROM ;", Score: 190},
		CompletionItem{Label: "selw", Detail: "SELECT * FROM table WHERE ... LIMIT 100;", Kind: CompSnippet, Insert: "SELECT *\nFROM \nWHERE \nLIMIT 100;", Score: 190},
		CompletionItem{Label: "lj", Detail: "LEFT JOIN table ON a.id = b.id", Kind: CompSnippet, Insert: "LEFT JOIN  ON ", Score: 185},
		CompletionItem{Label: "gb", Detail: "GROUP BY col ORDER BY col DESC", Kind: CompSnippet, Insert: "GROUP BY \nORDER BY  DESC", Score: 185},
		CompletionItem{Label: "ins", Detail: "INSERT INTO table (...) VALUES (...);", Kind: CompSnippet, Insert: "INSERT INTO  ()\nVALUES ();", Score: 180},
		CompletionItem{Label: "upd", Detail: "UPDATE table SET col = val WHERE ...;", Kind: CompSnippet, Insert: "UPDATE \nSET \nWHERE ;", Score: 180},
		CompletionItem{Label: "del", Detail: "DELETE FROM table WHERE ...;", Kind: CompSnippet, Insert: "DELETE FROM \nWHERE ;", Score: 180},
	)
	return out
}

// FormatSQL cleanly formats a SQL query onto structured multi-line clauses (DataGrip ⌥⌘L).
func FormatSQL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Normalize excessive whitespace outside quotes
	var collapsed strings.Builder
	inS, inD, prevSp := false, false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inD {
			inS = !inS
			prevSp = false
			collapsed.WriteByte(ch)
			continue
		}
		if ch == '"' && !inS {
			inD = !inD
			prevSp = false
			collapsed.WriteByte(ch)
			continue
		}
		if !inS && !inD && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') {
			if !prevSp {
				collapsed.WriteByte(' ')
				prevSp = true
			}
			continue
		}
		prevSp = false
		collapsed.WriteByte(ch)
	}
	out := collapsed.String()
	clauses := []string{
		"LEFT OUTER JOIN", "RIGHT OUTER JOIN", "FULL OUTER JOIN",
		"LEFT JOIN", "RIGHT JOIN", "INNER JOIN", "CROSS JOIN", "JOIN",
		"FROM", "WHERE", "GROUP BY", "HAVING", "ORDER BY", "LIMIT", "OFFSET", "UNION ALL", "UNION", "SET", "VALUES",
	}
	for _, cl := range clauses {
		re := regexp.MustCompile(`(?i)\s+` + strings.ReplaceAll(cl, " ", `\s+`) + `\b`)
		out = re.ReplaceAllString(out, "\n"+cl)
	}
	// Uppercase leading SELECT / INSERT INTO / UPDATE / DELETE FROM
	for _, lead := range []string{"SELECT", "INSERT INTO", "UPDATE", "DELETE FROM", "WITH", "EXPLAIN ANALYZE", "EXPLAIN"} {
		re := regexp.MustCompile(`(?i)^` + strings.ReplaceAll(lead, " ", `\s+`) + `\b`)
		out = re.ReplaceAllString(out, lead)
	}
	return strings.TrimSpace(out)
}
