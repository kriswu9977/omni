package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

type forEachCtxKey struct{}

// ForEachItem carries the active batch iteration element inside a For-Each node execution context.
type ForEachItem struct {
	VarName string
	Index   int
	Total   int
	Value   any
}

// WithForEachItem attaches a ForEachItem to ctx for race-free concurrent item execution.
func WithForEachItem(ctx context.Context, item ForEachItem) context.Context {
	return context.WithValue(ctx, forEachCtxKey{}, item)
}

// ForEachItemFromContext retrieves the active ForEachItem from ctx if running inside a For-Each batch.
func ForEachItemFromContext(ctx context.Context) (ForEachItem, bool) {
	if ctx == nil {
		return ForEachItem{}, false
	}
	v, ok := ctx.Value(forEachCtxKey{}).(ForEachItem)
	return v, ok
}

// EffectiveScope returns a per-item overlay scope when ctx carries a ForEachItem, otherwise base.
func EffectiveScope(ctx context.Context, base *EvalScope) *EvalScope {
	if item, ok := ForEachItemFromContext(ctx); ok && base != nil {
		varName := strings.TrimSpace(item.VarName)
		if varName == "" {
			varName = "item"
		}
		return base.WithLocals(map[string]any{
			varName:      item.Value,
			"item":       item.Value,
			"item_index": item.Index,
			"item_total": item.Total,
		})
	}
	return base
}

// LoopState holds active loop runtime context exposed under {{loop.*}}.
type LoopState struct {
	Index      int            `json:"index"`
	Max        int            `json:"max"`
	PrevOutput string         `json:"prev_output"`
	Carry      map[string]any `json:"carry,omitempty"`
}

// EvalScope is a thread-safe runtime variable store for workflow execution.
type EvalScope struct {
	mu            sync.RWMutex
	parent        *EvalScope
	locals        map[string]any
	nodes         map[string]map[string]any
	predecessors  map[string]string // targetNodeID -> most recently executed direct upstream nodeID
	initialInputs map[string]any
	loop          LoopState
}

// WithLocals creates a lightweight child EvalScope overlaying local variables (such as For-Each item / item_index)
// on top of s without mutating s, safe for concurrent goroutines.
func (s *EvalScope) WithLocals(locals map[string]any) *EvalScope {
	cp := make(map[string]any, len(locals))
	for k, v := range locals {
		cp[k] = v
	}
	return &EvalScope{
		parent: s,
		locals: cp,
	}
}

// NewEvalScope creates an initialized EvalScope.
func NewEvalScope() *EvalScope {
	return &EvalScope{
		nodes:         map[string]map[string]any{},
		predecessors:  map[string]string{},
		initialInputs: map[string]any{},
	}
}

// SetInitialInputs stores workflow-level Start inputs.
func (s *EvalScope) SetInitialInputs(inputs map[string]any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range inputs {
		s.initialInputs[k] = v
	}
}

// SetNodeFields merges fields into nodeID's output map.
func (s *EvalScope) SetNodeFields(nodeID string, fields map[string]any) {
	if s == nil || nodeID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.nodes[nodeID]
	if m == nil {
		m = map[string]any{}
		s.nodes[nodeID] = m
	}
	for k, v := range fields {
		m[k] = v
	}
}

// SetNodeField sets one field on nodeID's output map.
func (s *EvalScope) SetNodeField(nodeID, key string, val any) {
	if s == nil || nodeID == "" || key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.nodes[nodeID]
	if m == nil {
		m = map[string]any{}
		s.nodes[nodeID] = m
	}
	m[key] = val
}

// NodeFields returns a shallow copy of nodeID's stored fields.
func (s *EvalScope) NodeFields(nodeID string) map[string]any {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	if s.parent != nil {
		parent := s.parent
		s.mu.RUnlock()
		return parent.NodeFields(nodeID)
	}
	defer s.mu.RUnlock()
	src := s.nodes[nodeID]
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// RecordPredecessor records the most recently executed direct predecessor for targetNodeID.
func (s *EvalScope) RecordPredecessor(targetNodeID, fromNodeID string) {
	if s == nil || targetNodeID == "" || fromNodeID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.predecessors[targetNodeID] = fromNodeID
}

// SetLoop updates the active loop context.
func (s *EvalScope) SetLoop(index, maxIter int, prevOutput string, carry map[string]any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := map[string]any{}
	for k, v := range carry {
		cp[k] = v
	}
	s.loop = LoopState{
		Index:      index,
		Max:        maxIter,
		PrevOutput: prevOutput,
		Carry:      cp,
	}
}

// ResolvePath resolves a dotted/indexed path such as "n1.topic", "n4.json.shots.0.title",
// "prev.exitCode", "loop.index", or "loop.carry.feedback".
func (s *EvalScope) ResolvePath(path, curNodeID string) (any, bool) {
	if s == nil {
		return nil, false
	}
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "{{") && strings.HasSuffix(path, "}}") {
		path = strings.TrimSpace(path[2 : len(path)-2])
	}
	if path == "" {
		return nil, false
	}

	parts := splitPathSegments(path)
	if len(parts) == 0 {
		return nil, false
	}

	s.mu.RLock()
	if s.locals != nil {
		if lv, ok := s.locals[parts[0]]; ok {
			s.mu.RUnlock()
			if len(parts) == 1 {
				return lv, true
			}
			return traverseAny(lv, parts[1:])
		}
	}
	if s.parent != nil {
		parent := s.parent
		s.mu.RUnlock()
		return parent.ResolvePath(path, curNodeID)
	}
	defer s.mu.RUnlock()

	root := parts[0]
	var cur any

	switch root {
	case "loop":
		if len(parts) == 1 {
			return map[string]any{
				"index":       s.loop.Index,
				"max":         s.loop.Max,
				"prev_output": s.loop.PrevOutput,
				"carry":       s.loop.Carry,
			}, true
		}
		switch parts[1] {
		case "index":
			return s.loop.Index, true
		case "max":
			return s.loop.Max, true
		case "prev_output":
			return s.loop.PrevOutput, true
		case "carry":
			if len(parts) == 2 {
				return s.loop.Carry, true
			}
			cur = s.loop.Carry
			return traverseAny(cur, parts[2:])
		default:
			return nil, false
		}
	case "prev":
		predID := s.predecessors[curNodeID]
		if predID == "" {
			return nil, false
		}
		m, ok := s.nodes[predID]
		if !ok {
			return nil, false
		}
		if len(parts) == 1 {
			return m, true
		}
		return traverseAny(m, parts[1:])
	case "input", "inputs":
		if len(parts) == 1 {
			return s.initialInputs, true
		}
		return traverseAny(s.initialInputs, parts[1:])
	default:
		if m, ok := s.nodes[root]; ok {
			if len(parts) == 1 {
				return m, true
			}
			return traverseAny(m, parts[1:])
		}
		// Fallback to initialInputs if single key matches
		if v, ok := s.initialInputs[root]; ok {
			if len(parts) == 1 {
				return v, true
			}
			return traverseAny(v, parts[1:])
		}
		return nil, false
	}
}

func splitPathSegments(path string) []string {
	// Support both dot notation (a.0.b) and bracket notation (a[0].b)
	normalized := strings.ReplaceAll(path, "[", ".")
	normalized = strings.ReplaceAll(normalized, "]", "")
	raw := strings.Split(normalized, ".")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func traverseAny(cur any, segs []string) (any, bool) {
	for _, seg := range segs {
		if cur == nil {
			return nil, false
		}
		switch v := cur.(type) {
		case map[string]any:
			nxt, ok := v[seg]
			if !ok {
				return nil, false
			}
			cur = nxt
		case map[string]string:
			nxt, ok := v[seg]
			if !ok {
				return nil, false
			}
			cur = nxt
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(v) {
				return nil, false
			}
			cur = v[idx]
		case []map[string]any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(v) {
				return nil, false
			}
			cur = v[idx]
		case []string:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(v) {
				return nil, false
			}
			cur = v[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

// ResolveBindings evaluates a node's InputBindings against scope.
func ResolveBindings(bindings []InputBinding, scope *EvalScope, curNodeID string) map[string]any {
	if len(bindings) == 0 {
		return nil
	}
	out := make(map[string]any, len(bindings))
	for _, b := range bindings {
		name := strings.TrimSpace(b.Name)
		if name == "" {
			continue
		}
		if b.Mode == "ref" || (b.Mode == "" && strings.TrimSpace(b.Ref) != "") {
			if val, ok := scope.ResolvePath(b.Ref, curNodeID); ok {
				out[name] = val
			} else {
				out[name] = ""
			}
		} else {
			out[name] = RenderTemplate(b.Literal, scope, curNodeID)
		}
	}
	return out
}

// EvalCarryFields evaluates LoopConfig.CarryFields into a map for loop.carry.*.
func EvalCarryFields(fields []InputBinding, scope *EvalScope, curNodeID string) map[string]any {
	return ResolveBindings(fields, scope, curNodeID)
}

// RenderTemplate performs a single-pass replacement of {{path}} tokens using scope.
// Unknown paths are left unchanged so literal template text is never silently destroyed.
func RenderTemplate(tpl string, scope *EvalScope, curNodeID string) string {
	if tpl == "" || scope == nil || !strings.Contains(tpl, "{{") {
		return tpl
	}
	var sb strings.Builder
	sb.Grow(len(tpl))
	i := 0
	for i < len(tpl) {
		start := strings.Index(tpl[i:], "{{")
		if start < 0 {
			sb.WriteString(tpl[i:])
			break
		}
		sb.WriteString(tpl[i : i+start])
		tokenStart := i + start
		end := strings.Index(tpl[tokenStart+2:], "}}")
		if end < 0 {
			sb.WriteString(tpl[tokenStart:])
			break
		}
		rawPath := strings.TrimSpace(tpl[tokenStart+2 : tokenStart+2+end])
		if val, ok := scope.ResolvePath(rawPath, curNodeID); ok {
			sb.WriteString(formatValueString(val))
		} else {
			sb.WriteString(tpl[tokenStart : tokenStart+2+end+2])
		}
		i = tokenStart + 2 + end + 2
	}
	return sb.String()
}

// RenderJSONTemplate renders {{path}} inside a JSON template safely:
//   - Inside quotes (`"{{n1.text}}"`), string values are JSON-escaped (without outer quotes).
//   - Outside quotes (`{"count": {{n1.count}}}`), numbers/bools/objects/arrays are serialized as valid JSON literals.
func RenderJSONTemplate(tpl string, scope *EvalScope, curNodeID string) string {
	if tpl == "" || scope == nil || !strings.Contains(tpl, "{{") {
		return tpl
	}
	var sb strings.Builder
	sb.Grow(len(tpl))
	inString := false
	escaped := false
	i := 0
	for i < len(tpl) {
		ch := tpl[i]
		if !inString && strings.HasPrefix(tpl[i:], "{{") {
			end := strings.Index(tpl[i+2:], "}}")
			if end >= 0 {
				rawPath := strings.TrimSpace(tpl[i+2 : i+2+end])
				if val, ok := scope.ResolvePath(rawPath, curNodeID); ok {
					b, err := json.Marshal(val)
					if err == nil {
						sb.Write(b)
					} else {
						sb.WriteString("null")
					}
				} else {
					sb.WriteString(tpl[i : i+2+end+2])
				}
				i += 2 + end + 2
				continue
			}
		}
		if inString && !escaped && strings.HasPrefix(tpl[i:], "{{") {
			end := strings.Index(tpl[i+2:], "}}")
			if end >= 0 {
				rawPath := strings.TrimSpace(tpl[i+2 : i+2+end])
				if val, ok := scope.ResolvePath(rawPath, curNodeID); ok {
					s := formatValueString(val)
					b, _ := json.Marshal(s)
					// Strip outer quotes from JSON-encoded string so it embeds cleanly inside existing quotes.
					if len(b) >= 2 {
						sb.Write(b[1 : len(b)-1])
					}
				} else {
					sb.WriteString(tpl[i : i+2+end+2])
				}
				i += 2 + end + 2
				continue
			}
		}
		sb.WriteByte(ch)
		if inString {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
		} else if ch == '"' {
			inString = true
		}
		i++
	}
	return sb.String()
}

func formatValueString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.Trunc(x) == x && !math.IsInf(x, 0) && !math.IsNaN(x) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprintf("%v", x)
		}
		return string(b)
	}
}

func coerceVarDefault(varType, raw string) any {
	raw = strings.TrimSpace(raw)
	switch strings.ToLower(strings.TrimSpace(varType)) {
	case "number":
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return f
		}
	case "boolean":
		if b, err := strconv.ParseBool(raw); err == nil {
			return b
		}
	case "object", "array":
		var parsed any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			return parsed
		}
	}
	return raw
}

// EvalConditionBranches evaluates ordered IF/ELIF/ELSE branches and returns the first matched branch ID.
func EvalConditionBranches(branches []ConditionBranch, scope *EvalScope, curNodeID string) string {
	elseID := ""
	for _, br := range branches {
		if br.IsElse {
			if elseID == "" {
				elseID = br.ID
			}
			continue
		}
		if len(br.Conditions) > 0 {
			if EvalConditionRules(br.Logic, br.Conditions, scope, curNodeID) {
				return br.ID
			}
		} else if strings.TrimSpace(br.RawExpr) != "" {
			if EvalRawExpr(br.RawExpr, scope, curNodeID) {
				return br.ID
			}
		}
	}
	if elseID != "" {
		return elseID
	}
	if len(branches) > 0 {
		return branches[len(branches)-1].ID
	}
	return "no"
}

// EvalLoopConfig evaluates a LoopConfig's visual rules or raw expression.
func EvalLoopConfig(cfg *LoopConfig, scope *EvalScope, curNodeID string) bool {
	if cfg == nil {
		return false
	}
	if len(cfg.Conditions) > 0 {
		return EvalConditionRules(cfg.Logic, cfg.Conditions, scope, curNodeID)
	}
	if strings.TrimSpace(cfg.RawExpr) != "" {
		return EvalRawExpr(cfg.RawExpr, scope, curNodeID)
	}
	return false
}

// EvalConditionRules evaluates a list of structured ConditionRule entries combined by "and" or "or".
func EvalConditionRules(logic string, rules []ConditionRule, scope *EvalScope, curNodeID string) bool {
	if len(rules) == 0 {
		return false
	}
	isOr := strings.EqualFold(strings.TrimSpace(logic), "or")
	for _, r := range rules {
		ok := evalSingleRule(r, scope, curNodeID)
		if isOr && ok {
			return true
		}
		if !isOr && !ok {
			return false
		}
	}
	return !isOr
}

func evalSingleRule(r ConditionRule, scope *EvalScope, curNodeID string) bool {
	leftVal, leftFound := scope.ResolvePath(r.LeftVar, curNodeID)
	if !leftFound {
		leftVal = nil
	}
	op := normalizeOp(r.Op)
	switch op {
	case "is_empty":
		return isValueEmpty(leftVal)
	case "not_empty":
		return !isValueEmpty(leftVal)
	}

	var rightVal any
	if strings.EqualFold(strings.TrimSpace(r.RightMode), "ref") {
		if rv, ok := scope.ResolvePath(r.RightVal, curNodeID); ok {
			rightVal = rv
		} else {
			rightVal = nil
		}
	} else {
		rightVal = r.RightVal
	}

	switch op {
	case "eq":
		return valuesEqual(leftVal, rightVal)
	case "neq":
		return !valuesEqual(leftVal, rightVal)
	case "gt":
		cmp, ok := compareValues(leftVal, rightVal)
		return ok && cmp > 0
	case "gte":
		cmp, ok := compareValues(leftVal, rightVal)
		return ok && cmp >= 0
	case "lt":
		cmp, ok := compareValues(leftVal, rightVal)
		return ok && cmp < 0
	case "lte":
		cmp, ok := compareValues(leftVal, rightVal)
		return ok && cmp <= 0
	case "contains":
		return strings.Contains(strings.ToLower(formatValueString(leftVal)), strings.ToLower(formatValueString(rightVal)))
	case "not_contains":
		return !strings.Contains(strings.ToLower(formatValueString(leftVal)), strings.ToLower(formatValueString(rightVal)))
	case "matches":
		pat := formatValueString(rightVal)
		if pat == "" {
			return false
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return false
		}
		target := formatValueString(leftVal)
		if len(target) > 65536 {
			target = target[:65536]
		}
		return re.MatchString(target)
	default:
		return false
	}
}

func normalizeOp(op string) string {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "eq", "==", "=":
		return "eq"
	case "neq", "!=", "<>":
		return "neq"
	case "gt", ">":
		return "gt"
	case "gte", ">=":
		return "gte"
	case "lt", "<":
		return "lt"
	case "lte", "<=":
		return "lte"
	case "contains", "in":
		return "contains"
	case "not_contains", "not contains":
		return "not_contains"
	case "is_empty", "empty":
		return "is_empty"
	case "not_empty", "not empty":
		return "not_empty"
	case "matches", "regex", "~=":
		return "matches"
	default:
		return strings.ToLower(strings.TrimSpace(op))
	}
}

func isValueEmpty(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case []map[string]any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case map[string]string:
		return len(x) == 0
	default:
		return false
	}
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	if b, ok := toBool(v); ok {
		return b
	}
	if f, ok := toFloat64(v); ok {
		return f != 0
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if ab, okA := toBool(a); okA {
		if bb, okB := toBool(b); okB {
			return ab == bb
		}
	}
	if af, okA := toFloat64(a); okA {
		if bf, okB := toFloat64(b); okB {
			return math.Abs(af-bf) < 1e-9
		}
	}
	return strings.TrimSpace(formatValueString(a)) == strings.TrimSpace(formatValueString(b))
}

func compareValues(a, b any) (int, bool) {
	if af, okA := toFloat64(a); okA {
		if bf, okB := toFloat64(b); okB {
			switch {
			case af < bf:
				return -1, true
			case af > bf:
				return 1, true
			default:
				return 0, true
			}
		}
	}
	sa := formatValueString(a)
	sb := formatValueString(b)
	switch {
	case sa < sb:
		return -1, true
	case sa > sb:
		return 1, true
	default:
		return 0, true
	}
}

// ---- Recursive-descent RawExpr evaluator ----

type exprTokKind int

const (
	tokEOF exprTokKind = iota
	tokOr
	tokAnd
	tokNot
	tokLParen
	tokRParen
	tokOp
	tokVar
	tokString
	tokNumber
	tokBool
	tokIdent
)

type exprTok struct {
	kind exprTokKind
	val  string
}

// EvalRawExpr evaluates boolean expressions such as:
//   {{n5.ok}} && {{n6.exitCode}} == 0 && {{n7.ok}}
//   {{prev.risk}} == 'low' || !{{n2.failed}}
func EvalRawExpr(expr string, scope *EvalScope, curNodeID string) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	toks := lexRawExpr(expr)
	p := &exprParser{toks: toks, scope: scope, curNodeID: curNodeID}
	v := p.parseOr()
	return isTruthy(v)
}

func lexRawExpr(src string) []exprTok {
	var toks []exprTok
	i := 0
	n := len(src)
	for i < n {
		ch := src[i]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			i++
			continue
		}
		if strings.HasPrefix(src[i:], "||") {
			toks = append(toks, exprTok{kind: tokOr, val: "||"})
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "&&") {
			toks = append(toks, exprTok{kind: tokAnd, val: "&&"})
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "==") || strings.HasPrefix(src[i:], "!=") ||
			strings.HasPrefix(src[i:], "<=") || strings.HasPrefix(src[i:], ">=") {
			toks = append(toks, exprTok{kind: tokOp, val: src[i : i+2]})
			i += 2
			continue
		}
		if ch == '<' || ch == '>' {
			toks = append(toks, exprTok{kind: tokOp, val: string(ch)})
			i++
			continue
		}
		if ch == '!' {
			toks = append(toks, exprTok{kind: tokNot, val: "!"})
			i++
			continue
		}
		if ch == '(' {
			toks = append(toks, exprTok{kind: tokLParen, val: "("})
			i++
			continue
		}
		if ch == ')' {
			toks = append(toks, exprTok{kind: tokRParen, val: ")"})
			i++
			continue
		}
		if strings.HasPrefix(src[i:], "{{") {
			end := strings.Index(src[i+2:], "}}")
			if end >= 0 {
				path := strings.TrimSpace(src[i+2 : i+2+end])
				toks = append(toks, exprTok{kind: tokVar, val: path})
				i += 2 + end + 2
				continue
			}
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			i++
			var sb strings.Builder
			for i < n && src[i] != quote {
				if src[i] == '\\' && i+1 < n {
					i++
				}
				sb.WriteByte(src[i])
				i++
			}
			if i < n && src[i] == quote {
				i++
			}
			toks = append(toks, exprTok{kind: tokString, val: sb.String()})
			continue
		}
		if (ch >= '0' && ch <= '9') || (ch == '-' && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9') {
			start := i
			if ch == '-' {
				i++
			}
			for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '.') {
				i++
			}
			toks = append(toks, exprTok{kind: tokNumber, val: src[start:i]})
			continue
		}
		// Identifiers / keywords (true, false, and, or, not, contains)
		start := i
		for i < n && (src[i] == '_' || src[i] == '.' || src[i] == '-' ||
			(src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z') ||
			(src[i] >= '0' && src[i] <= '9')) {
			i++
		}
		if i == start {
			i++
			continue
		}
		word := src[start:i]
		switch strings.ToLower(word) {
		case "true", "false":
			toks = append(toks, exprTok{kind: tokBool, val: strings.ToLower(word)})
		case "and":
			toks = append(toks, exprTok{kind: tokAnd, val: "&&"})
		case "or":
			toks = append(toks, exprTok{kind: tokOr, val: "||"})
		case "not":
			toks = append(toks, exprTok{kind: tokNot, val: "!"})
		case "contains":
			toks = append(toks, exprTok{kind: tokOp, val: "contains"})
		default:
			toks = append(toks, exprTok{kind: tokIdent, val: word})
		}
	}
	toks = append(toks, exprTok{kind: tokEOF})
	return toks
}

type exprParser struct {
	toks      []exprTok
	pos       int
	scope     *EvalScope
	curNodeID string
}

func (p *exprParser) peek() exprTok {
	if p.pos >= len(p.toks) {
		return exprTok{kind: tokEOF}
	}
	return p.toks[p.pos]
}

func (p *exprParser) next() exprTok {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *exprParser) parseOr() any {
	left := p.parseAnd()
	for p.peek().kind == tokOr {
		p.next()
		right := p.parseAnd()
		left = isTruthy(left) || isTruthy(right)
	}
	return left
}

func (p *exprParser) parseAnd() any {
	left := p.parseNot()
	for p.peek().kind == tokAnd {
		p.next()
		right := p.parseNot()
		left = isTruthy(left) && isTruthy(right)
	}
	return left
}

func (p *exprParser) parseNot() any {
	if p.peek().kind == tokNot {
		p.next()
		return !isTruthy(p.parseNot())
	}
	return p.parseCompare()
}

func (p *exprParser) parseCompare() any {
	left := p.parsePrimary()
	if p.peek().kind == tokOp {
		op := p.next().val
		right := p.parsePrimary()
		switch op {
		case "==":
			return valuesEqual(left, right)
		case "!=":
			return !valuesEqual(left, right)
		case "<":
			c, ok := compareValues(left, right)
			return ok && c < 0
		case "<=":
			c, ok := compareValues(left, right)
			return ok && c <= 0
		case ">":
			c, ok := compareValues(left, right)
			return ok && c > 0
		case ">=":
			c, ok := compareValues(left, right)
			return ok && c >= 0
		case "contains":
			return strings.Contains(strings.ToLower(formatValueString(left)), strings.ToLower(formatValueString(right)))
		}
	}
	return left
}

func (p *exprParser) parsePrimary() any {
	t := p.peek()
	switch t.kind {
	case tokLParen:
		p.next()
		v := p.parseOr()
		if p.peek().kind == tokRParen {
			p.next()
		}
		return v
	case tokVar:
		p.next()
		if v, ok := p.scope.ResolvePath(t.val, p.curNodeID); ok {
			return v
		}
		return nil
	case tokString:
		p.next()
		return t.val
	case tokNumber:
		p.next()
		f, _ := strconv.ParseFloat(t.val, 64)
		return f
	case tokBool:
		p.next()
		return t.val == "true"
	case tokIdent:
		p.next()
		// Allow bare variable path like prev.ok or n1.score as well as bare string token
		if strings.Contains(t.val, ".") {
			if v, ok := p.scope.ResolvePath(t.val, p.curNodeID); ok {
				return v
			}
			return nil
		}
		return t.val
	default:
		return nil
	}
}

var reJSONFence = regexp.MustCompile("(?s)```(?:json|JSON)?\\s*\\n?(.*?)```")

// ExtractJSONObject extracts a structured JSON object (map[string]any) from raw or markdown-fenced LLM text.
// When multiple fenced JSON blocks exist, it prefers the last valid JSON object block.
func ExtractJSONObject(text string) (map[string]any, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, false
	}
	// 1. Direct JSON object
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		var m map[string]any
		if err := json.Unmarshal([]byte(trimmed), &m); err == nil && m != nil {
			return m, true
		}
	}
	// 2. Fenced code blocks (prefer last valid JSON object)
	matches := reJSONFence.FindAllStringSubmatch(trimmed, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		body := strings.TrimSpace(matches[i][1])
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err == nil && m != nil {
			return m, true
		}
	}
	// 3. Fallback: scan balanced outermost {...} from the end
	if lastBrace := strings.LastIndex(trimmed, "}"); lastBrace >= 0 {
		depth := 0
		inStr := false
		esc := false
		for i := lastBrace; i >= 0; i-- {
			c := trimmed[i]
			if inStr {
				if esc {
					esc = false
				} else if c == '\\' {
					esc = true
				} else if c == '"' {
					inStr = false
				}
				continue
			}
			if c == '"' {
				inStr = true
				continue
			}
			if c == '}' {
				depth++
			} else if c == '{' {
				depth--
				if depth == 0 {
					cand := trimmed[i : lastBrace+1]
					var m map[string]any
					if err := json.Unmarshal([]byte(cand), &m); err == nil && m != nil {
						return m, true
					}
					break
				}
			}
		}
	}
	return nil, false
}

var reTemplateVarRef = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// ExtractTemplateRefs returns all unique {{path}} variable references inside s.
func ExtractTemplateRefs(s string) []string {
	if s == "" || !strings.Contains(s, "{{") {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range reTemplateVarRef.FindAllStringSubmatch(s, -1) {
		p := strings.TrimSpace(m[1])
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
