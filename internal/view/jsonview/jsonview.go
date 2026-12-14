package jsonview

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/db"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// OpenFromDB opens the JSON Viewer modal for a Database result cell (F-DS-08~10).
func OpenFromDB(s *state.AppState, col string, rowIdx int, raw string, dialect db.Dialect) {
	s.JVTitle = "JSON 查看器"
	s.JVCol = col
	s.JVRowIdx = rowIdx
	s.JVRawJSON = raw
	s.JVDialect = dialect
	s.JVMode = "tree"
	s.JVSearch = ""
	s.JVSelected = nil
	s.JVSelType = db.JSONObject
	s.JVSelVal = nil
	s.JVDrillPath = nil
	s.Modal = state.ModalJSONViewer
}

// OpenFromHTTP opens the JSON Viewer modal for an HTTP JSON response (F-HT-19).
func OpenFromHTTP(s *state.AppState, title, raw string) {
	s.JVTitle = title
	s.JVCol = ""
	s.JVRowIdx = -1
	s.JVRawJSON = raw
	s.JVDialect = ""
	s.JVMode = "tree"
	s.JVSearch = ""
	s.JVSelected = nil
	s.JVDrillPath = nil
	s.Modal = state.ModalJSONViewer
}

// Modal renders the 860px shared JSON Viewer dialog (Tree / Table / Text + JSONPath + Dialect Expr + Filter).
func Modal(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.Modal != state.ModalJSONViewer {
		return
	}
	var root any
	parseErr := json.Unmarshal([]byte(s.JVRawJSON), &root)

	closed := widgets.ModalShell(c, p, 860, 620, "JSON 查看器", func() {
		// Top Context Bar (DB mode)
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Gap(8).
			Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "braces", 15, p.Purple)
			ui.Text(c, s.JVTitle).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			if s.JVCol != "" {
				// Column switcher when DB result has >1 JSON columns (PRD F-DS-10)
				var jsonCols []widgets.SegItem
				for _, col := range s.DBResult.Columns {
					if col.IsJSON {
						jsonCols = append(jsonCols, widgets.SegItem{ID: col.Name, Label: col.Name})
					}
				}
				if len(jsonCols) > 1 && s.JVRowIdx >= 0 {
					nextCol := widgets.Segmented(c, p, s.JVCol, 22, jsonCols, false)
					if nextCol != s.JVCol {
						switchDBCol(s, nextCol)
					}
				} else {
					widgets.Tag(c, p, s.JVCol+" · jsonb", p.Purple, p.Purple.Alpha(0.35), p.Purple.Alpha(0.12))
				}
			}
			if s.JVRowIdx >= 0 && len(s.DBResult.Rows) > 0 {
				ui.Text(c, fmt.Sprintf("第 %d/%d 行", s.JVRowIdx+1, len(s.DBResult.Rows))).FontSize(12).TextColor(p.Tx3)
				if widgets.IconBtn(c, p, "chevron-up", "上一行", 24, p.Tx2, false).Clicked() && s.JVRowIdx > 0 {
					switchDBRow(s, s.JVRowIdx-1)
				}
				if widgets.IconBtn(c, p, "chevron-down", "下一行", 24, p.Tx2, false).Clicked() && s.JVRowIdx < len(s.DBResult.Rows)-1 {
					switchDBRow(s, s.JVRowIdx+1)
				}
			}
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "x", "关闭", 26, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})

		// Toolbar: Tree / Table / Text + Search + Expand/Collapse
		ui.Row(c).Height(40).FillWidth().Padding(0, 14).Gap(8).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.JVMode = widgets.Segmented(c, p, s.JVMode, 22, []widgets.SegItem{
				{ID: "tree", Icon: "list-tree", Label: "树"},
				{ID: "table", Icon: "table", Label: "表格"},
				{ID: "text", Icon: "file-json", Label: "文本"},
			}, false)

			widgets.SearchBox(c, p, &s.JVSearch, "搜索键或值", 26)

			if s.JVMode == "tree" {
				if widgets.IconBtn(c, p, "chevrons-up-down", "全部展开", 26, p.Tx2, false).Clicked() {
					expandAll(root, "$", s.JVExpanded)
				}
				if widgets.IconBtn(c, p, "chevrons-down-up", "全部折叠", 26, p.Tx2, false).Clicked() {
					s.JVExpanded = map[string]bool{"$": true}
				}
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "copy", "复制格式化", "").Clicked() {
				c.WriteClipboard(prettyJSON(root, s.JVRawJSON))
				s.Toast("ok", "已复制格式化 JSON")
			}
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "minimize-2", "紧凑", "").Clicked() {
				c.WriteClipboard(compactJSON(root, s.JVRawJSON))
				s.Toast("ok", "已复制紧凑 JSON")
			}
			if len(s.JVSelected) > 0 && s.JVSelType.Scalar() {
				if widgets.Btn(c, p, widgets.BtnGhost, 26, "clipboard", "复制选中值", "").Clicked() {
					val := fmt.Sprint(s.JVSelVal)
					c.WriteClipboard(val)
					s.Toast("ok", "已复制选中值："+val)
				}
			}
		})

		// Main Content Area
		ui.Scroll(c).Grow(1).FillWidth().Padding(12, 16).Background(p.BgCode).Children(func() {
			if parseErr != nil {
				ui.Text(c, "JSON 解析失败: "+parseErr.Error()).FontSize(12.5).TextColor(p.Red)
				return
			}
			switch s.JVMode {
			case "table":
				renderTable(c, p, s, root)
			case "text":
				ui.Text(c, prettyJSON(root, s.JVRawJSON)).Font("monospace").FontSize(12).TextColor(p.CodeTx)
			default:
				renderTree(c, p, s, "$", nil, root, 0)
			}
		})

		// Bottom Footer: JSONPath + Dialect SQL Expr + Filter-by-Value (F-DS-09/10)
		jp := db.JSONPath(s.JVSelected)
		ui.Row(c).MinHeight(44).FillWidth().Padding(8, 14).Gap(10).Background(p.BgElev).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Wrap().Shrink(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "路径").FontSize(11.5).TextColor(p.Tx3)
				widgets.Tag(c, p, jp, p.Tx, p.Line, p.BgInput)
				if widgets.IconBtn(c, p, "copy", "复制 JSONPath", 22, p.Tx2, false).Clicked() {
					c.WriteClipboard(jp)
					s.Toast("ok", "已复制 "+jp)
				}
			})

			if s.JVCol != "" && s.JVDialect != "" && len(s.JVSelected) > 0 {
				expr := db.Expr(s.JVDialect, s.JVCol, s.JVSelected, s.JVSelType)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "SQL").FontSize(11.5).TextColor(p.Tx3)
					widgets.Tag(c, p, expr, p.Accent, p.AccentLine, p.AccentWeak)
					if widgets.IconBtn(c, p, "copy", "复制 SQL 取值表达式", 22, p.Tx2, false).Clicked() {
						c.WriteClipboard(expr)
						s.Toast("ok", "已复制 "+expr)
					}
				})
				ui.Spacer(c)
				if s.JVSelType.Scalar() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "list-filter", "按此值筛选", "").Clicked() {
						cond := db.FilterCondition(s.JVDialect, s.JVCol, s.JVSelected, s.JVSelType, s.JVSelVal)
						s.DBSQLText = db.AppendFilterSQL(s.DBSQLText, cond)
						if ds := s.ActiveDBSource(); ds != nil {
							ds.SQLText = s.DBSQLText
						}
						s.Modal = state.ModalNone
						s.Toast("ok", "已在 SQL 中追加筛选条件: "+cond)
					}
				}
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func renderTree(c *ui.Context, p theme.Palette, s *state.AppState, keyPath string, segs []db.Seg, val any, depth int) {
	q := strings.ToLower(strings.TrimSpace(s.JVSearch))
	// Handle double-encoded JSON string expansion (F-DS-10)
	parsedFromStr := false
	if str, ok := val.(string); ok && s.JVParsedStr[keyPath] {
		var inner any
		if json.Unmarshal([]byte(str), &inner) == nil {
			val = inner
			parsedFromStr = true
		}
	}

	jtype := jsonTypeOf(val)
	padL := float32(depth * 18)
	selected := db.JSONPath(s.JVSelected) == keyPath

	switch v := val.(type) {
	case map[string]any:
		open := s.JVExpanded[keyPath] || depth < 2 || q != ""
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6, 0, padL).Radius(4).
			AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(keyPath)
		if selected {
			row.Background(p.AccentSoft)
		} else if row.Hovered() {
			row.Background(p.BgHover)
		}
		row.Children(func() {
			ch := "chevron-right"
			if open {
				ch = "chevron-down"
			}
			widgets.Icon(c, ch, 11, p.Tx3)
			ui.Text(c, lastLabel(segs)).Font("monospace").FontSize(12).TextColor(p.SynField).SingleLine()
			ui.Text(c, fmt.Sprintf("{%d 个键}", len(v))).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
			if parsedFromStr {
				widgets.Chip(c, p, "", "已解析", p.Green, p.Green.Alpha(0.14))
			}
		})
		if row.Clicked() {
			s.JVExpanded[keyPath] = !open
			s.JVSelected = append([]db.Seg(nil), segs...)
			s.JVSelType = jtype
			s.JVSelVal = nil
		}
		if open {
			for _, k := range keys {
				nextSegs := append(append([]db.Seg(nil), segs...), db.Seg{Key: k})
				renderTree(c, p, s, db.JSONPath(nextSegs), nextSegs, v[k], depth+1)
			}
		}

	case []any:
		open := s.JVExpanded[keyPath] || depth < 2 || q != ""
		row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6, 0, padL).Radius(4).
			AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(keyPath)
		if selected {
			row.Background(p.AccentSoft)
		} else if row.Hovered() {
			row.Background(p.BgHover)
		}
		row.Children(func() {
			ch := "chevron-right"
			if open {
				ch = "chevron-down"
			}
			widgets.Icon(c, ch, 11, p.Tx3)
			ui.Text(c, lastLabel(segs)).Font("monospace").FontSize(12).TextColor(p.SynField).SingleLine()
			ui.Text(c, fmt.Sprintf("[%d 项]", len(v))).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
		})
		if row.Clicked() {
			s.JVExpanded[keyPath] = !open
			s.JVSelected = append([]db.Seg(nil), segs...)
			s.JVSelType = jtype
			s.JVSelVal = nil
		}
		if open {
			for i, elem := range v {
				nextSegs := append(append([]db.Seg(nil), segs...), db.Seg{Index: i, IsIndex: true})
				renderTree(c, p, s, db.JSONPath(nextSegs), nextSegs, elem, depth+1)
			}
		}

	default:
		valStr := formatScalar(val)
		hit := q != "" && (strings.Contains(strings.ToLower(lastLabel(segs)), q) || strings.Contains(strings.ToLower(valStr), q))
		row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6, 0, padL+14).Radius(4).
			AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(keyPath)
		if selected {
			row.Background(p.AccentSoft)
		} else if hit {
			row.Background(p.Yellow.Alpha(0.18))
		} else if row.Hovered() {
			row.Background(p.BgHover)
		}
		row.Children(func() {
			ui.Text(c, lastLabel(segs)+":").Font("monospace").FontSize(12).TextColor(p.SynField).SingleLine()
			ui.Text(c, valStr).Font("monospace").FontSize(12).TextColor(scalarColor(p, jtype)).SingleLine().Ellipsis("…").Grow(1)
			// Offer "解析 JSON" for string-encoded JSON payloads (PRD F-DS-10)
			if str, ok := val.(string); ok && looksLikeJSON(str) {
				if widgets.Btn(c, p, widgets.BtnAccent, 20, "braces", "解析 JSON", "").Clicked() {
					s.JVParsedStr[keyPath] = true
					s.JVExpanded[keyPath] = true
				}
			}
		})
		if row.Clicked() {
			s.JVSelected = append([]db.Seg(nil), segs...)
			s.JVSelType = jtype
			s.JVSelVal = val
		}
	}
}

func renderTable(c *ui.Context, p theme.Palette, s *state.AppState, root any) {
	cur := root
	for _, seg := range s.JVDrillPath {
		switch v := cur.(type) {
		case map[string]any:
			cur = v[seg.Key]
		case []any:
			if seg.Index >= 0 && seg.Index < len(v) {
				cur = v[seg.Index]
			}
		}
	}

	// Breadcrumb bar
	ui.Row(c).Gap(6).Padding(0, 0, 10, 0).AlignItems(ui.Center).Children(func() {
		if widgets.Pill(c, p, "", "$", len(s.JVDrillPath) == 0).Clicked() {
			s.JVDrillPath = nil
		}
		for i, seg := range s.JVDrillPath {
			idx := i
			lbl := seg.Key
			if seg.IsIndex {
				lbl = fmt.Sprintf("[%d]", seg.Index)
			}
			widgets.Icon(c, "chevron-right", 12, p.Tx3)
			if widgets.Pill(c, p, "", lbl, i == len(s.JVDrillPath)-1).Clicked() {
				s.JVDrillPath = s.JVDrillPath[:idx+1]
			}
		}
	})

	switch v := cur.(type) {
	case []any:
		// Pivot array of objects into columns (PRD F-DS-08)
		colSet := map[string]bool{}
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				for k := range m {
					colSet[k] = true
				}
			}
		}
		if len(colSet) > 0 {
			cols := make([]string, 0, len(colSet))
			for k := range colSet {
				cols = append(cols, k)
			}
			sort.Strings(cols)
			ui.Column(c).FillWidth().Radius(8).Border(1, p.Line).Clip().Children(func() {
				ui.Row(c).FillWidth().Padding(6, 10).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(10).Children(func() {
					ui.Text(c, "#").FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(28)
					for _, col := range cols {
						ui.Text(c, col).Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
					}
				})
				for ri, item := range v {
					m, _ := item.(map[string]any)
					ui.Row(c).FillWidth().Padding(6, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Gap(10).Children(func() {
						ui.Text(c, fmt.Sprint(ri)).Font("monospace").FontSize(11.5).TextColor(p.Tx3).Width(28)
						for _, col := range cols {
							val := m[col]
							ui.Text(c, formatScalar(val)).Font("monospace").FontSize(12).TextColor(scalarColor(p, jsonTypeOf(val))).Grow(1).SingleLine().Ellipsis("…")
						}
					})
				}
			})
			return
		}
		for i, item := range v {
			ui.Row(c).Padding(4, 8).Gap(10).Children(func() {
				ui.Text(c, fmt.Sprintf("[%d]", i)).Font("monospace").FontSize(12).TextColor(p.Tx3).Width(40)
				ui.Text(c, formatScalar(item)).Font("monospace").FontSize(12).TextColor(p.Tx)
			})
		}

	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ui.Column(c).FillWidth().Radius(8).Border(1, p.Line).Clip().Children(func() {
			ui.Row(c).FillWidth().Padding(6, 10).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(10).Children(func() {
				ui.Text(c, "键").FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(160)
				ui.Text(c, "值").FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, "类型").FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(70)
			})
			for _, k := range keys {
				key := k
				val := v[key]
				jt := jsonTypeOf(val)
				ui.Row(c).FillWidth().Padding(6, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, key).Font("monospace").FontSize(12).TextColor(p.SynField).Width(160)
					if jt == db.JSONObject || jt == db.JSONArray {
						badge := "{…}"
						if m, ok := val.(map[string]any); ok {
							badge = fmt.Sprintf("{%d}", len(m))
						} else if arr, ok := val.([]any); ok {
							badge = fmt.Sprintf("[%d]", len(arr))
						}
						if widgets.Btn(c, p, widgets.BtnAccent, 22, "", badge+" 下钻", "").Clicked() {
							s.JVDrillPath = append(s.JVDrillPath, db.Seg{Key: key})
						}
						ui.Spacer(c)
					} else {
						ui.Text(c, formatScalar(val)).Font("monospace").FontSize(12).TextColor(scalarColor(p, jt)).Grow(1).SingleLine().Ellipsis("…")
					}
					ui.Text(c, string(jt)).Font("monospace").FontSize(11).TextColor(p.Tx3).Width(70)
				})
			}
		})
	}
}

func switchDBCol(s *state.AppState, colName string) {
	if s.JVRowIdx < 0 || s.JVRowIdx >= len(s.DBResult.Rows) {
		return
	}
	for i, c := range s.DBResult.Columns {
		if c.Name == colName {
			s.JVCol = colName
			if val := s.DBResult.Rows[s.JVRowIdx][i]; val != nil {
				s.JVRawJSON = fmt.Sprint(val)
			}
			s.JVSelected = nil
			s.JVSelVal = nil
			s.JVDrillPath = nil
			return
		}
	}
}

func compactJSON(v any, fallback string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	return string(b)
}

func switchDBRow(s *state.AppState, nextRow int) {
	if nextRow < 0 || nextRow >= len(s.DBResult.Rows) {
		return
	}
	colIdx := -1
	for i, c := range s.DBResult.Columns {
		if c.Name == s.JVCol {
			colIdx = i
			break
		}
	}
	if colIdx < 0 {
		return
	}
	if val := s.DBResult.Rows[nextRow][colIdx]; val != nil {
		s.JVRowIdx = nextRow
		s.JVRawJSON = fmt.Sprint(val)
	}
}

func expandAll(v any, keyPath string, m map[string]bool) {
	m[keyPath] = true
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			expandAll(child, keyPath+"."+k, m)
		}
	case []any:
		for i, child := range x {
			expandAll(child, fmt.Sprintf("%s[%d]", keyPath, i), m)
		}
	}
}

func jsonTypeOf(v any) db.JSONType {
	switch v.(type) {
	case nil:
		return db.JSONNull
	case bool:
		return db.JSONBool
	case float64, int, int64:
		return db.JSONNumber
	case string:
		return db.JSONString
	case []any:
		return db.JSONArray
	case map[string]any:
		return db.JSONObject
	default:
		return db.JSONString
	}
}

func scalarColor(p theme.Palette, t db.JSONType) ui.Color {
	switch t {
	case db.JSONString:
		return p.SynStr
	case db.JSONNumber:
		return p.SynNum
	case db.JSONBool:
		return p.SynKw
	case db.JSONNull:
		return p.Tx3
	default:
		return p.Tx
	}
}

func formatScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return fmt.Sprintf("%q", x)
	default:
		return fmt.Sprint(x)
	}
}

func lastLabel(segs []db.Seg) string {
	if len(segs) == 0 {
		return "$"
	}
	last := segs[len(segs)-1]
	if last.IsIndex {
		return fmt.Sprintf("[%d]", last.Index)
	}
	return last.Key
}

func looksLikeJSON(s string) bool {
	t := strings.TrimSpace(s)
	return (strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}")) || (strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]"))
}

func prettyJSON(v any, fallback string) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fallback
	}
	return string(b)
}
