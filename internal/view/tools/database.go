package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/db"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/jsonview"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// DatabaseView renders Tool Window 5 in a JetBrains DataGrip-style IDE layout:
// Collapsible Multi-Connection Schema/Column Explorer, Multi-Tab Native GPU SQL Console
// with Schema-Aware SQL Autocomplete & Syntax Diagnostics, and Clean DataGrip Data/DDL/History Grid.
func DatabaseView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	ds := s.ActiveDBSource()
	if ds != nil {
		if ds.SQLText == "" && s.DBSQLText != "" {
			ds.SQLText = s.DBSQLText
		}
		if len(ds.Result.Columns) == 0 && len(s.DBResult.Columns) > 0 && ds.ID == s.DBActiveID {
			ds.Result = s.DBResult
		}
		if ds.RowLimit <= 0 {
			ds.RowLimit = 100
		}
		if ds.ResultTab == "" {
			ds.ResultTab = "data"
		}
	}

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		sub := ""
		if len(s.DBSources) > 0 {
			connCount := 0
			for _, src := range s.DBSources {
				if src.Connected {
					connCount++
				}
			}
			sub = fmt.Sprintf(i18n.L("%d 个数据源 (%d 已连接)", "%d sources (%d live)"), len(s.DBSources), connCount)
		}
		ToolHeader(c, p, s, comp, dock.ToolDatabase, "database", i18n.L("数据库", "Database"), sub, func() {
			if widgets.IconBtn(c, p, "plus", i18n.L("新建数据源连接", "New Data Source"), 24, p.Tx2, false).Clicked() {
				s.OpenNewDBModal()
			}
			if ds != nil {
				if widgets.IconBtn(c, p, "panel-left", i18n.L("展开/收起左侧对象树", "Toggle Database Explorer"), 24, p.Tx2, !ds.ExplorerClosed).Clicked() {
					ds.ExplorerClosed = !ds.ExplorerClosed
				}
				if widgets.IconBtn(c, p, "sliders-horizontal", i18n.L("编辑当前连接属性", "Data Source Properties"), 24, p.Tx2, false).Clicked() {
					s.OpenEditDBModal(ds)
				}
				if widgets.IconBtn(c, p, "refresh-cw", i18n.L("刷新数据库与列元数据", "Refresh Schema & Columns"), 24, p.Tx2, false).Clicked() {
					s.RefreshDBSourceSchema(ds, true)
				}
			}
		})

		if len(s.DBSources) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "database", 30, p.Tx3)
				ui.Text(c, i18n.L("暂无数据源连接", "No Data Sources Connected")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("支持同时管理多个 PostgreSQL、MySQL、Redis、ClickHouse、SQLite 连接，内置 DataGrip 风格对象树与 SQL 智能提示",
					"Manage PostgreSQL, MySQL, Redis, ClickHouse, and SQLite with DataGrip-style explorer and schema-aware SQL completion")).
					FontSize(12).TextColor(p.Tx3)
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新建数据源连接", "New Data Source"), "").Clicked() {
					s.OpenNewDBModal()
				}
			})
			return
		}

		showTree := ds == nil || !ds.ExplorerClosed
		stacked := comp.IDEW <= 440
		if stacked {
			ui.Column(c).Grow(1).FillWidth().Children(func() {
				if showTree {
					ui.Box(c).Height(156).FillWidth().BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
						renderDBTree(c, p, s, ds)
					})
				}
				renderDBConsoleArea(c, p, s, ds)
			})
		} else {
			treeW := float32(236)
			if comp.IDEW < 680 {
				treeW = 204
			}
			ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
				if showTree {
					ui.Box(c).Width(treeW).FillHeight().BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
						renderDBTree(c, p, s, ds)
					})
				}
				renderDBConsoleArea(c, p, s, ds)
			})
		}
	})
}

func renderDBTree(c *ui.Context, p theme.Palette, s *state.AppState, active *state.DBSource) {
	ui.Column(c).Fill().Background(p.BgSide).Children(func() {
		// DataGrip Database Explorer Mini Toolbar
		ui.Row(c).Height(30).FillWidth().Padding(0, 6).Gap(2).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widgets.IconBtn(c, p, "plus", i18n.L("新建数据源", "New Data Source"), 22, p.Tx2, false).Clicked() {
				s.OpenNewDBModal()
			}
			if active != nil {
				if widgets.IconBtn(c, p, "refresh-cw", i18n.L("刷新 Schema 与列", "Refresh Schema & Columns"), 22, p.Tx2, false).Clicked() {
					s.RefreshDBSourceSchema(active, true)
				}
				if widgets.IconBtn(c, p, "sliders-horizontal", i18n.L("连接属性", "Properties"), 22, p.Tx2, false).Clicked() {
					s.OpenEditDBModal(active)
				}
				connIcon, connTip, connCol := "plug", i18n.L("连接", "Connect"), p.Tx2
				if active.Connected {
					connIcon, connTip, connCol = "unplug", i18n.L("断开连接", "Disconnect"), p.Green
				}
				if widgets.IconBtn(c, p, connIcon, connTip, 22, connCol, false).Clicked() {
					s.ToggleDBConnect(active.ID)
				}
				if widgets.IconBtn(c, p, "copy", i18n.L("复制数据源", "Duplicate"), 22, p.Tx2, false).Clicked() {
					s.DuplicateDBSource(active.ID)
				}
				ui.Spacer(c)
				if widgets.IconBtn(c, p, "trash-2", i18n.L("删除数据源", "Remove"), 22, p.Tx3, false).Clicked() {
					s.DeleteDBSource(active.ID)
				}
			}
		})

		// Search / filter bar for connections, schemas, tables & columns
		ui.Box(c).FillWidth().Padding(6, 6, 4, 6).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.DBFilter, i18n.L("筛选数据源、表或列…", "Filter sources, tables, cols…"), 24)
		})

		q := strings.ToLower(strings.TrimSpace(s.DBFilter))

		ui.Scroll(c).Grow(1).FillWidth().Padding(2, 6, 8, 6).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				shown := 0
				for _, src := range s.DBSources {
					ds := src
					if q != "" && !dbSourceMatchesFilter(ds, q) {
						continue
					}
					shown++
					sel := active != nil && ds.ID == active.ID

					row := ui.ButtonBase(c).Height(27).FillWidth().Padding(0, 6).Radius(5).
						Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(ds.Name)
					if sel {
						row.Background(p.AccentSoft)
					} else if row.Hovered() {
						row.Background(p.BgHover)
					}
					row.Children(func() {
						ch := "chevron-right"
						if ds.Expanded || q != "" {
							ch = "chevron-down"
						}
						widgets.Icon(c, ch, 11, p.Tx3)
						dotCol := p.Tx3.Alpha(0.45)
						if ds.Connected {
							dotCol = p.Green
						}
						ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
						widgets.ProjTile(c, ds.Badge, ds.Color, 16)
						ui.Text(c, ds.Name).FontSize(12).FontWeight(500).TextColor(func() ui.Color {
							if ds.Connected {
								return p.Tx
							}
							return p.Tx2
						}()).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						envCol := p.Tx3
						if ds.Env == "prod" {
							envCol = p.Red
						} else if ds.Env == "staging" {
							envCol = p.Yellow
						}
						ui.Text(c, ds.Env).FontSize(9.5).TextColor(envCol).SingleLine().Shrink(0)
					})
					if row.Clicked() {
						if sel {
							ds.Expanded = !ds.Expanded
						} else {
							s.SelectDBSource(ds.ID)
							ds.Expanded = true
						}
					}
					if row.RightClicked() {
						openDBSourceContextMenu(s, ds)
					}

					if ds.Expanded || q != "" {
						// Database switcher node inside tree (DataGrip style)
						curDB := ds.Database
						if curDB == "" {
							curDB = "default"
						}
						if ds.Dialect == db.DialectRedis {
							curDB = "db" + curDB
						}
						dbRow := ui.ButtonBase(c).Height(22).FillWidth().Padding(0, 6, 0, 18).Radius(4).
							Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).
							Label(i18n.L("切换数据库", "Switch Database"))
						if dbRow.Hovered() {
							dbRow.Background(p.BgHover)
						}
						dbRow.Children(func() {
							widgets.Icon(c, "database", 11.5, p.Cyan)
							ui.Text(c, curDB).Font("monospace").FontSize(11).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							if len(ds.Databases) > 1 {
								ui.Text(c, fmt.Sprintf("%d", len(ds.Databases))).FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
							}
							widgets.Icon(c, "chevron-down", 10, p.Tx3)
						})
						widgets.AttachTooltip(c, p, dbRow, i18n.L("点击切换当前数据库", "Click to switch active database"))
						if dbRow.Clicked() || dbRow.RightClicked() {
							s.SelectDBSource(ds.ID)
							openDBDatabaseMenu(s, ds)
						}

						for si := range ds.Schemas {
							sc := &ds.Schemas[si]
							isActiveSc := sc.Name == ds.ActiveSchema || (ds.ActiveSchema == "" && si == 0)
							sRow := ui.ButtonBase(c).Height(22).FillWidth().Padding(0, 6, 0, 22).Radius(4).
								Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("schema " + sc.Name)
							if isActiveSc {
								sRow.Background(p.AccentWeak)
							} else if sRow.Hovered() {
								sRow.Background(p.BgHover)
							}
							sRow.Children(func() {
								ch := "chevron-right"
								if sc.Expanded || q != "" {
									ch = "chevron-down"
								}
								widgets.Icon(c, ch, 10, p.Tx3)
								scCol, txCol := p.Tx3, p.Tx2
								if isActiveSc {
									scCol, txCol = p.Accent, p.Tx
								}
								widgets.Icon(c, "layers", 11.5, scCol)
								ui.Text(c, sc.Name).FontSize(11.5).TextColor(txCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								if len(sc.Tables) > 0 {
									ui.Text(c, fmt.Sprint(len(sc.Tables))).FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
								}
							})
							if sRow.Clicked() {
								sc.Expanded = !sc.Expanded
								s.SelectDBSource(ds.ID)
								ds.ActiveSchema = sc.Name
								if ds.Dialect == db.DialectMySQL || ds.Dialect == db.DialectClickHouse {
									if ds.Database != sc.Name {
										s.SwitchDBDatabase(ds, sc.Name)
									}
								}
							}
							if sRow.RightClicked() {
								scName := sc.Name
								s.OpenContextMenu("Schema · "+scName, []state.ContextMenuItem{
									{Icon: "check", Label: i18n.L("设为当前默认 Schema", "Set as Active Schema"), Accent: true, OnClick: func() {
										s.SwitchDBSchema(ds, scName)
									}},
									{Icon: "refresh-cw", Label: i18n.L("刷新 Schema 与表列", "Refresh Schema & Columns"), OnClick: func() {
										s.RefreshDBSourceSchema(ds, true)
									}},
								})
							}
							if sc.Expanded || q != "" {
								for _, tbl := range sc.Tables {
									tName := tbl
									scName := sc.Name
									cols := sc.Columns[tName]
									if q != "" && !tableMatchesFilter(tName, ds.Name, cols, q) {
										continue
									}
									tblExpanded := sc.ExpandedTables != nil && sc.ExpandedTables[tName]
									isSelTbl := ds.SelectedTable == tName

									tRow := ui.Row(c).Height(22).FillWidth().Padding(0, 4, 0, 30).Radius(4).
										AlignItems(ui.Center).Gap(3)
									if isSelTbl {
										tRow.Background(p.BgActive)
									} else if tRow.Hovered() {
										tRow.Background(p.BgHover)
									}
									tRow.Children(func() {
										// Chevron to expand table columns (DataGrip style!)
										if len(cols) > 0 {
											chevIc := "chevron-right"
											if tblExpanded || q != "" {
												chevIc = "chevron-down"
											}
											cb := ui.ButtonBase(c).Size(15, 18).Center().Cursor(ui.CursorPointer).Label("展开列 " + tName)
											cb.Children(func() {
												widgets.Icon(c, chevIc, 9.5, p.Tx3)
											})
											if cb.Clicked() {
												if sc.ExpandedTables == nil {
													sc.ExpandedTables = map[string]bool{}
												}
												sc.ExpandedTables[tName] = !tblExpanded
											}
										} else {
											ui.Box(c).Width(15).Height(1)
										}

										tbBtn := ui.ButtonBase(c).Height(22).Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Center).
											Gap(5).Cursor(ui.CursorPointer).Label("表 " + tName)
										tbBtn.Children(func() {
											ic, icCol := "table", p.Accent
											if ds.Dialect == db.DialectRedis {
												ic, icCol = "key-round", p.Red
											}
											widgets.Icon(c, ic, 11.5, icCol)
											ui.Text(c, tName).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
											if len(cols) > 0 {
												ui.Text(c, fmt.Sprintf("%d", len(cols))).FontSize(9.5).TextColor(p.Tx3).SingleLine().Shrink(0)
											}
										})
										if tbBtn.Clicked() {
											s.SelectDBSource(ds.ID)
											ds.ActiveSchema = scName
											ds.SelectedTable = tName
											lim := ds.RowLimit
											if lim <= 0 {
												lim = 100
											}
											s.SetDBSQLText(ds, buildTablePreviewSQL(ds, scName, tName, lim))
											s.Toast("ok", fmt.Sprintf(i18n.L("已加载 %s.%s 查询（按 ⌘⏎ 执行）", "Loaded query for %s.%s (⌘⏎ to run)"), scName, tName))
										}
										if tbBtn.RightClicked() {
											openDBTableContextMenu(s, ds, scName, tName)
										}
										// Quick hover Run button on table row (1-click preview!)
										if tRow.Hovered() || isSelTbl {
											if widgets.IconBtn(c, p, "play", i18n.L("立即查询此表前 ", "Quick query top ")+fmt.Sprint(ds.RowLimit)+i18n.L(" 行", " rows"), 18, p.Green, false).Clicked() {
												s.SelectDBSource(ds.ID)
												ds.ActiveSchema = scName
												ds.SelectedTable = tName
												s.SetDBSQLText(ds, buildTablePreviewSQL(ds, scName, tName, ds.RowLimit))
												s.RunDBQuery(ds)
											}
										}
									})

									// Expanded DataGrip Column List under table
									if len(cols) > 0 && (tblExpanded || (q != "" && !strings.Contains(strings.ToLower(tName), q))) {
										for _, col := range cols {
											colItem := col
											if q != "" && !strings.Contains(strings.ToLower(colItem.Name), q) && !strings.Contains(strings.ToLower(tName), q) {
												continue
											}
											cRow := ui.Row(c).Height(20).FillWidth().Padding(0, 6, 0, 52).Gap(5).AlignItems(ui.Center)
											cRow.Children(func() {
												if colItem.IsPK {
													widgets.Icon(c, "key-round", 10, p.Yellow)
												} else {
													ui.Box(c).Size(5, 5).Radius(2.5).Background(p.Tx3.Alpha(0.5)).Shrink(0)
												}
												ui.Text(c, colItem.Name).Font("monospace").FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
												tCol := p.Tx3
												if colItem.IsJSON {
													tCol = p.Purple
												}
												ui.Text(c, colItem.Type).Font("monospace").FontSize(9.5).TextColor(tCol).SingleLine().Shrink(0)
											})
										}
									}
								}
								if len(sc.Tables) == 0 {
									ui.Text(c, i18n.L("暂无缓存表（点刷新拉取）", "No tables cached")).FontSize(10.5).TextColor(p.Tx3).Padding(2, 6, 2, 36)
								}
							}
						}
					}
				}
				if shown == 0 {
					ui.Text(c, i18n.L("无匹配的数据源、表或列", "No matching sources, tables, or columns")).FontSize(11.5).TextColor(p.Tx3).Padding(12, 8)
				}
			})
		})
	})
}

func buildTablePreviewSQL(ds *state.DBSource, scName, tName string, limit int) string {
	if limit <= 0 {
		limit = 100
	}
	if ds.Dialect == db.DialectRedis {
		return fmt.Sprintf("GET %s", tName)
	}
	if ds.Dialect == db.DialectPostgres && scName != "" && scName != "public" {
		return fmt.Sprintf("SELECT *\nFROM \"%s\".\"%s\"\nLIMIT %d;", scName, tName, limit)
	}
	return fmt.Sprintf("SELECT *\nFROM %s\nLIMIT %d;", tName, limit)
}

func openDBTableContextMenu(s *state.AppState, ds *state.DBSource, scName, tName string) {
	s.OpenContextMenu(scName+"."+tName, []state.ContextMenuItem{
		{Icon: "play", Label: i18n.L("查询前 100 行数据", "Select Top 100 Rows"), Accent: true, OnClick: func() {
			s.SelectDBSource(ds.ID)
			ds.ActiveSchema = scName
			ds.SelectedTable = tName
			s.SetDBSQLText(ds, buildTablePreviewSQL(ds, scName, tName, ds.RowLimit))
			s.RunDBQuery(ds)
		}},
		{Icon: "hash", Label: i18n.L("统计总行数 (COUNT)", "Count Total Rows"), OnClick: func() {
			s.SelectDBSource(ds.ID)
			ds.SelectedTable = tName
			s.SetDBSQLText(ds, fmt.Sprintf("SELECT COUNT(*) AS total_rows\nFROM %s;", tName))
			s.RunDBQuery(ds)
		}},
		{Icon: "table", Label: i18n.L("查看表结构与列信息", "Inspect Columns / Schema"), OnClick: func() {
			s.SelectDBSource(ds.ID)
			ds.SelectedTable = tName
			ds.ResultTab = "ddl"
		}},
	})
}

func openDBDatabaseMenu(s *state.AppState, ds *state.DBSource) {
	dbs := ds.Databases
	if len(dbs) == 0 && ds.Database != "" {
		dbs = []string{ds.Database}
	}
	var items []state.ContextMenuItem
	items = append(items, state.ContextMenuItem{Header: i18n.L("切换数据库 (Database)", "Select Database")})
	for _, name := range dbs {
		dn := name
		lbl := dn
		if ds.Dialect == db.DialectRedis {
			lbl = "db" + dn
		}
		items = append(items, state.ContextMenuItem{
			Icon:    "database",
			Label:   lbl,
			Checked: dn == ds.Database,
			OnClick: func() { s.SwitchDBDatabase(ds, dn) },
		})
	}
	items = append(items,
		state.ContextMenuItem{Sep: true},
		state.ContextMenuItem{Icon: "refresh-cw", Label: i18n.L("刷新数据库与 Schema 列表", "Refresh Databases & Schemas"), OnClick: func() {
			s.RefreshDBSourceSchema(ds, true)
		}},
		state.ContextMenuItem{Icon: "pencil", Label: i18n.L("编辑连接属性…", "Edit Connection Properties…"), OnClick: func() {
			s.OpenEditDBModal(ds)
		}},
	)
	s.OpenContextMenu(ds.Name+" · "+i18n.L("数据库", "Database"), items)
}

func openDBSchemaMenu(s *state.AppState, ds *state.DBSource) {
	var items []state.ContextMenuItem
	items = append(items, state.ContextMenuItem{Header: i18n.L("切换 Schema", "Select Schema")})
	activeSc := ds.ActiveSchema
	if activeSc == "" && len(ds.Schemas) > 0 {
		activeSc = ds.Schemas[0].Name
	}
	for _, sc := range ds.Schemas {
		sn := sc.Name
		lbl := sn
		if len(sc.Tables) > 0 {
			lbl = fmt.Sprintf("%s (%d)", sn, len(sc.Tables))
		}
		items = append(items, state.ContextMenuItem{
			Icon:    "layers",
			Label:   lbl,
			Checked: sn == activeSc,
			OnClick: func() { s.SwitchDBSchema(ds, sn) },
		})
	}
	items = append(items,
		state.ContextMenuItem{Sep: true},
		state.ContextMenuItem{Icon: "refresh-cw", Label: i18n.L("刷新 Schema 与列", "Refresh Schemas & Columns"), OnClick: func() {
			s.RefreshDBSourceSchema(ds, true)
		}},
	)
	s.OpenContextMenu(ds.Database+" · Schema", items)
}

func openDBLimitMenu(s *state.AppState, ds *state.DBSource) {
	var items []state.ContextMenuItem
	items = append(items, state.ContextMenuItem{Header: i18n.L("默认查询分页行数", "Default Page Limit")})
	for _, n := range []int{50, 100, 200, 500, 1000} {
		lim := n
		items = append(items, state.ContextMenuItem{
			Label:   fmt.Sprintf("LIMIT %d", lim),
			Checked: ds.RowLimit == lim,
			OnClick: func() { ds.RowLimit = lim },
		})
	}
	s.OpenContextMenu("Page Size", items)
}

func openDBSourceContextMenu(s *state.AppState, ds *state.DBSource) {
	connLbl, connIcon := i18n.L("连接数据源", "Connect"), "plug"
	if ds.Connected {
		connLbl, connIcon = i18n.L("断开连接", "Disconnect"), "unplug"
	}
	s.OpenContextMenu(ds.Name, []state.ContextMenuItem{
		{Icon: "terminal", Label: i18n.L("打开查询控制台", "Open Query Console"), OnClick: func() {
			s.SelectDBSource(ds.ID)
		}},
		{Icon: connIcon, Label: connLbl, OnClick: func() {
			s.ToggleDBConnect(ds.ID)
		}},
		{Icon: "refresh-cw", Label: i18n.L("刷新 Schema 与列", "Refresh Schema & Columns"), OnClick: func() {
			s.RefreshDBSourceSchema(ds, true)
		}},
		{Sep: true},
		{Icon: "pencil", Label: i18n.L("连接属性…", "Properties…"), OnClick: func() {
			s.OpenEditDBModal(ds)
		}},
		{Icon: "copy", Label: i18n.L("复制数据源", "Duplicate"), OnClick: func() {
			s.DuplicateDBSource(ds.ID)
		}},
		{Sep: true},
		{Icon: "trash-2", Label: i18n.L("删除数据源", "Remove"), Danger: true, OnClick: func() {
			s.DeleteDBSource(ds.ID)
		}},
	})
}

func tableMatchesFilter(tName, dsName string, cols []state.DBColumn, q string) bool {
	if strings.Contains(strings.ToLower(tName), q) || strings.Contains(strings.ToLower(dsName), q) {
		return true
	}
	for _, col := range cols {
		if strings.Contains(strings.ToLower(col.Name), q) {
			return true
		}
	}
	return false
}

func dbSourceMatchesFilter(ds *state.DBSource, q string) bool {
	if strings.Contains(strings.ToLower(ds.Name), q) ||
		strings.Contains(strings.ToLower(ds.Host), q) ||
		strings.Contains(strings.ToLower(ds.Database), q) ||
		strings.Contains(strings.ToLower(ds.Env), q) {
		return true
	}
	for _, sc := range ds.Schemas {
		if strings.Contains(strings.ToLower(sc.Name), q) {
			return true
		}
		for _, t := range sc.Tables {
			if tableMatchesFilter(t, ds.Name, sc.Columns[t], q) {
				return true
			}
		}
	}
	return false
}

func renderDBConsoleArea(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DBSource) {
	if ds == nil {
		return
	}
	var openTabs []*state.DBSource
	for _, src := range s.DBSources {
		if src.OpenTab {
			openTabs = append(openTabs, src)
		}
	}
	if len(openTabs) == 0 {
		ds.OpenTab = true
		openTabs = []*state.DBSource{ds}
	}

	// Count cached tables & columns for the SQL intelligence status bar
	totalTbls, totalCols := 0, 0
	for _, sc := range ds.Schemas {
		totalTbls += len(sc.Tables)
		for _, cols := range sc.Columns {
			totalCols += len(cols)
		}
	}

	ui.Column(c).Grow(1).FillHeight().MinWidth(0).Children(func() {
		// 1. DataGrip Console Tab Strip
		ui.Row(c).Height(31).FillWidth().Padding(0, 6).Gap(4).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.ScrollHorizontal(c).Grow(1).FillHeight().MinWidth(0).Children(func() {
				ui.Row(c).FillHeight().Gap(2).AlignItems(ui.End).Children(func() {
					for _, src := range openTabs {
						tabDS := src
						isCur := tabDS.ID == ds.ID
						tab := ui.Row(c).Height(27).Padding(0, 6, 0, 8).Radius(6, 6, 0, 0).Gap(5).AlignItems(ui.Center).Shrink(0)
						if isCur {
							tab.Background(p.BgCode).BorderWidth(0, 0, 2, 0).BorderColor(p.Accent)
						}
						tab.Children(func() {
							btn := ui.ButtonBase(c).Height(23).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("控制台 " + tabDS.Name)
							btn.Children(func() {
								dotCol := p.Tx3.Alpha(0.45)
								if tabDS.Connected {
									dotCol = p.Green
								}
								ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
								widgets.ProjTile(c, tabDS.Badge, tabDS.Color, 15)
								ui.Text(c, tabDS.Name).FontSize(11.5).FontWeight(func() int {
									if isCur {
										return 600
									}
									return 400
								}()).TextColor(func() ui.Color {
									if isCur {
										return p.Tx
									}
									return p.Tx2
								}()).SingleLine()
							})
							if btn.Clicked() {
								s.SelectDBSource(tabDS.ID)
							}
							if len(openTabs) > 1 {
								if widgets.IconBtn(c, p, "x", i18n.L("关闭控制台标签", "Close Console"), 16, p.Tx3, false).Clicked() {
									s.CloseDBTab(tabDS.ID)
								}
							}
						})
					}
				})
			})
			ui.Text(c, ds.Host).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Ellipsis("…").MaxWidth(130).Shrink(1)
			if widgets.IconBtn(c, p, "plus", i18n.L("新建数据源连接", "New Connection"), 22, p.Tx2, false).Clicked() {
				s.OpenNewDBModal()
			}
			if ds.Access == db.AccessReadOnly {
				widgets.Chip(c, p, "lock", i18n.L("只读", "RO"), p.Green, p.Green.Alpha(0.14))
			}
		})

		// 2. DataGrip Console Action Toolbar (crisp single row; AI SQL is an on-demand toggle!)
		ui.Row(c).Height(32).FillWidth().Padding(0, 8).Gap(4).Background(p.BgPanel).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Clip().Children(func() {
			// Primary Green Execute icon button (DataGrip iconic green ▶ with ⌘⏎ tooltip)
			runBtn := ui.ButtonBase(c).Size(26, 22).Radius(5).Background(p.Green.Alpha(0.18)).
				Border(1, p.Green.Alpha(0.42)).Center().Cursor(ui.CursorPointer).Shrink(0).
				Label(i18n.L("执行查询 (⌘⏎)", "Execute Query (⌘⏎)"))
			if runBtn.Hovered() {
				runBtn.Background(p.Green.Alpha(0.28))
			}
			runBtn.Children(func() {
				widgets.Icon(c, "play", 11.5, p.Green)
			})
			widgets.AttachTooltip(c, p, runBtn, i18n.L("执行当前 SQL 语句 (⌘⏎)", "Execute query (⌘⏎)"))
			if runBtn.Clicked() {
				s.RunDBQuery(ds)
			}

			widgets.VSep(c, p, 14)

			// Database & Schema Context Switchers (DataGrip namespace selectors)
			dbDisp := ds.Database
			if dbDisp == "" {
				dbDisp = "default"
			}
			if ds.Dialect == db.DialectRedis {
				dbDisp = "db" + dbDisp
			}
			dbPick := ui.ButtonBase(c).Height(22).Padding(0, 5).Radius(5).Background(p.BgInput).Border(1, p.Line2).
				AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("切换数据库", "Switch Database"))
			if dbPick.Hovered() {
				dbPick.Background(p.BgHover)
			}
			dbPick.Children(func() {
				widgets.Icon(c, "database", 11, p.Cyan)
				ui.Text(c, dbDisp).Font("monospace").FontSize(11).TextColor(p.Tx).SingleLine().MaxWidth(84).Ellipsis("…")
				widgets.Icon(c, "chevron-down", 9.5, p.Tx3)
			})
			widgets.AttachTooltip(c, p, dbPick, i18n.L("切换当前数据库 (Database)", "Switch active Database"))
			if dbPick.Clicked() {
				openDBDatabaseMenu(s, ds)
			}

			if ds.Dialect != db.DialectRedis {
				scDisp := ds.ActiveSchema
				if scDisp == "" && len(ds.Schemas) > 0 {
					scDisp = ds.Schemas[0].Name
				}
				if scDisp == "" {
					scDisp = "public"
				}
				scPick := ui.ButtonBase(c).Height(22).Padding(0, 5).Radius(5).Background(p.BgInput).Border(1, p.Line2).
					AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("切换 Schema", "Switch Schema"))
				if scPick.Hovered() {
					scPick.Background(p.BgHover)
				}
				scPick.Children(func() {
					widgets.Icon(c, "layers", 11, p.Accent)
					ui.Text(c, scDisp).Font("monospace").FontSize(11).TextColor(p.Tx).SingleLine().MaxWidth(76).Ellipsis("…")
					widgets.Icon(c, "chevron-down", 9.5, p.Tx3)
				})
				widgets.AttachTooltip(c, p, scPick, i18n.L("切换当前 Schema（默认命名空间）", "Switch active Schema"))
				if scPick.Clicked() {
					openDBSchemaMenu(s, ds)
				}

				// Row Limit pill
				limPick := ui.ButtonBase(c).Height(22).Padding(0, 5).Radius(5).Background(p.BgInput).Border(1, p.Line).
					AlignItems(ui.Center).Gap(2).Cursor(ui.CursorPointer).Shrink(0).Label("Page Size")
				if limPick.Hovered() {
					limPick.Background(p.BgHover)
				}
				limPick.Children(func() {
					ui.Text(c, fmt.Sprintf("%d", ds.RowLimit)).Font("monospace").FontSize(10.5).TextColor(p.Tx2).SingleLine()
					widgets.Icon(c, "chevron-down", 9, p.Tx3)
				})
				widgets.AttachTooltip(c, p, limPick, i18n.L("每页默认返回行数 (LIMIT)", "Default row limit"))
				if limPick.Clicked() {
					openDBLimitMenu(s, ds)
				}

				widgets.VSep(c, p, 14)

				if widgets.IconBtn(c, p, "code-xml", i18n.L("格式化 SQL (⌥⌘L)", "Format SQL (⌥⌘L)"), 22, p.Tx2, false).Clicked() {
					s.FormatActiveDBSQL(ds)
				}
				if widgets.IconBtn(c, p, "list-tree", i18n.L("执行计划 (EXPLAIN)", "Explain Plan"), 22, p.Tx2, false).Clicked() {
					s.Toast("info", fmt.Sprintf("EXPLAIN (%s.%s): Index Scan (cost=0.42..18.2 rows=3)", ds.Database, ds.ActiveSchema))
				}
			}

			// On-demand AI SQL bar toggle (keeps console ultra-clean like DataGrip!)
			if widgets.IconBtn(c, p, "sparkles", i18n.L("展开/收起 AI 自然语言生成 SQL", "Toggle AI SQL Assistant"), 22, p.Accent, ds.ShowNLBar).Clicked() {
				ds.ShowNLBar = !ds.ShowNLBar
			}
			if widgets.IconBtn(c, p, "history", i18n.L("查看 SQL 执行历史", "Query History"), 22, p.Tx2, ds.ResultTab == "history").Clicked() {
				if ds.ResultTab == "history" {
					ds.ResultTab = "data"
				} else {
					ds.ResultTab = "history"
				}
			}
			ui.Spacer(c)
		})

		// 3. Optional Collapsible AI NL-to-SQL Bar (only rendered when user toggles `sparkles`)
		if ds.ShowNLBar {
			ui.Row(c).FillWidth().Padding(5, 10).Gap(6).Background(p.AccentWeak).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "sparkles", 13.5, p.Accent)
				ph := i18n.L("用自然语言描述查询，如「统计每种分类的食材数量」", "Describe query in natural language…")
				if ds.Dialect == db.DialectRedis {
					ph = i18n.L("用自然语言描述 Redis 命令，如「查看所有退款锁 key」", "Describe Redis command…")
				}
				ui.TextInput(c, &ds.NLQuery).Placeholder(ph).Grow(1).Label("自然语言查询")
				if widgets.Btn(c, p, widgets.BtnAccent, 23, "wand-sparkles", i18n.L("生成 SQL", "Generate"), "").Clicked() {
					tbl := ds.SelectedTable
					if tbl == "" {
						for _, sc := range ds.Schemas {
							if len(sc.Tables) > 0 {
								tbl = sc.Tables[0]
								break
							}
						}
					}
					if tbl == "" {
						tbl = "orders"
					}
					switch ds.Dialect {
					case db.DialectRedis:
						s.SetDBSQLText(ds, "SCAN 0 MATCH * COUNT 100")
					case db.DialectClickHouse:
						s.SetDBSQLText(ds, fmt.Sprintf("SELECT *\nFROM %s\nLIMIT %d;", tbl, ds.RowLimit))
					default:
						s.SetDBSQLText(ds, fmt.Sprintf("SELECT *\nFROM %s\nORDER BY 1 DESC\nLIMIT %d;", tbl, ds.RowLimit))
					}
					s.Toast("ok", fmt.Sprintf(i18n.L("已为 %s 生成查询语句，按 ⌘⏎ 执行", "Generated SQL for %s (⌘⏎ to run)"), ds.Name))
				}
				if widgets.IconBtn(c, p, "x", i18n.L("收起", "Hide"), 20, p.Tx3, false).Clicked() {
					ds.ShowNLBar = false
				}
			})
		}

		// 4. Native GPU SQL Code Editor (SQL syntax highlighting + Schema-Aware Autocomplete + ⌘⏎ Run!)
		sqlEd := s.EnsureDBEditor(ds)
		if sqlEd != nil {
			sqlEd.Theme = p.EditorTheme()
			sqlEd.Font = ui.Font{Size: 12.5}
			sqlEd.LineHeight = 1.5
			if ds.Dialect == db.DialectRedis {
				sqlEd.Placeholder = i18n.L("输入 Redis 命令（如 PING / KEYS * / GET key），按 ⌃Space 补全…", "Enter Redis command (⌃Space to complete)…")
			} else {
				sqlEd.Placeholder = i18n.L("输入 SQL 语句（支持表名/列名/别名自动补全，⌃Space 提示，⌘⏎ 执行）…", "Enter SQL (schema-aware autocomplete, ⌃Space, ⌘⏎ to run)…")
			}
			dsCopy := ds
			edCopy := sqlEd
			sqlEd.OnCompletion = func(req editor.CompletionRequest) {
				if edCopy == nil || edCopy.Buffer == nil {
					return
				}
				start, items := s.ResolveDBSQLCompletions(dsCopy, edCopy.Buffer.String(), req)
				edCopy.ShowCompletions(start, items)
			}
			sqlEd.OnInput = func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputKeyDown {
					if ev.Mods == ui.Cmd && ev.Key == ui.KeyEnter {
						s.RunDBQuery(dsCopy)
						return true
					}
					if ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyL {
						s.FormatActiveDBSQL(dsCopy)
						return true
					}
				}
				return false
			}
		}

		edH := float32(142)
		if ds.EditorTall {
			edH = 240
		}
		ui.Box(c).Height(edH).FillWidth().Background(p.BgCode).Shrink(0).Clip().Children(func() {
			if sqlEd != nil {
				editor.View(c, sqlEd).Fill()
			}
		})

		// Compact DataGrip SQL Editor Status Strip (intelligence indicator + ⌃Space trigger + resize)
		ui.Row(c).Height(22).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
			BorderWidth(1, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if ds.SQLDiagErrCnt > 0 {
				widgets.Icon(c, "circle-x", 11, p.Red)
				ui.Text(c, fmt.Sprintf(i18n.L("%d 处 SQL 语法错误", "%d SQL syntax error(s)"), ds.SQLDiagErrCnt)).FontSize(10.5).TextColor(p.Red).SingleLine()
			} else {
				widgets.Icon(c, "circle-check", 11, p.Green)
				ui.Text(c, fmt.Sprintf(i18n.L("SQL 智能提示已就绪 · %d 表 %d 列", "SQL Assist Ready · %d tables %d cols"), totalTbls, totalCols)).
					FontSize(10.5).TextColor(p.Tx3).SingleLine()
			}
			ui.Spacer(c)
			compTrigger := ui.ButtonBase(c).Height(18).Padding(0, 5).Radius(4).AlignItems(ui.Center).Gap(3).
				Cursor(ui.CursorPointer).Label("SQL 补全")
			if compTrigger.Hovered() {
				compTrigger.Background(p.BgHover)
			}
			compTrigger.Children(func() {
				ui.Text(c, i18n.L("⌃Space 补全 · ⌘⏎ 执行", "⌃Space Complete · ⌘⏎ Run")).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine()
			})
			if compTrigger.Clicked() && sqlEd != nil {
				sqlEd.Run(editor.ShowCompletions)
			}
			expIc, expTip := "maximize-2", i18n.L("展开 SQL 编辑区", "Expand SQL Editor")
			if ds.EditorTall {
				expIc, expTip = "minimize-2", i18n.L("收起 SQL 编辑区", "Compact SQL Editor")
			}
			if widgets.IconBtn(c, p, expIc, expTip, 18, p.Tx3, false).Clicked() {
				ds.EditorTall = !ds.EditorTall
			}
		})

		// 5. DataGrip Services / Output Tab Bar (Data Result | DDL / Columns | Query History)
		res := ds.Result
		ui.Row(c).Height(31).FillWidth().Padding(0, 10).Gap(6).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			tabBtn := func(id, icon, lbl string) {
				active := ds.ResultTab == id
				b := ui.ButtonBase(c).Height(25).Padding(0, 8).Radius(5).AlignItems(ui.Center).Gap(5).
					Cursor(ui.CursorPointer).Shrink(0).Label(lbl)
				fg := p.Tx2
				if active {
					b.Background(p.BgActive)
					fg = p.Tx
				} else if b.Hovered() {
					b.Background(p.BgHover)
					fg = p.Tx
				}
				b.Children(func() {
					widgets.Icon(c, icon, 12, fg)
					ui.Text(c, lbl).FontSize(11.5).FontWeight(func() int {
						if active {
							return 600
						}
						return 400
					}()).TextColor(fg).SingleLine()
				})
				if b.Clicked() {
					ds.ResultTab = id
				}
			}

			dataLbl := i18n.L("结果集", "Result")
			if len(res.Columns) > 0 {
				dataLbl = fmt.Sprintf(i18n.L("结果集 (%d 行 · %d ms)", "Result (%d rows · %d ms)"), len(res.Rows), res.DurationMs)
			}
			tabBtn("data", "table", dataLbl)
			if ds.Dialect != db.DialectRedis {
				tabBtn("ddl", "layers", i18n.L("表结构", "Schema"))
			}
			histLbl := fmt.Sprintf(i18n.L("历史 (%d)", "History (%d)"), len(ds.SQLHistory))
			tabBtn("history", "history", histLbl)

			ui.Spacer(c)

			if ds.ResultTab == "data" && len(res.Columns) > 0 {
				// Inline DataGrip result filter box
				ui.Box(c).Width(140).Shrink(1).Children(func() {
					widgets.SearchBox(c, p, &ds.ResultFilter, i18n.L("筛选当前结果…", "Filter rows…"), 22)
				})
				if widgets.IconBtn(c, p, "refresh-cw", i18n.L("重新执行当前查询", "Reload Query"), 22, p.Tx2, false).Clicked() {
					s.RunDBQuery(ds)
				}
				if widgets.IconBtn(c, p, "clipboard", i18n.L("复制结果集为 CSV", "Copy Result as CSV"), 22, p.Tx2, false).Clicked() {
					c.WriteClipboard(state.ExportDBResultCSV(res))
					s.Toast("ok", fmt.Sprintf(i18n.L("已复制 %d 行 CSV 到剪贴板", "Copied %d rows as CSV"), len(res.Rows)))
				}
				if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 分析当前查询结果", "Ask Agent to Analyze Results"), 22, p.Accent, false).Clicked() {
					s.AddContext(agent.ContextRef{Kind: "db", Label: fmt.Sprintf("%s · %d 行结果", ds.Name, len(res.Rows))})
					s.DraftText = fmt.Sprintf("请分析数据源 %s 的查询结果（共 %d 行）", ds.Name, len(res.Rows))
					s.Layout.AgentCollapsed = false
					s.View = "thread"
				}
			}
		})

		// 6. Active Services Tab Body
		switch ds.ResultTab {
		case "ddl":
			renderDBSchemaDDLTab(c, p, s, ds)
		case "history":
			renderDBHistoryTab(c, p, s, ds)
		default:
			renderDBResultGrid(c, p, s, ds)
		}
	})
}

func renderDBResultGrid(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DBSource) {
	res := ds.Result
	if len(res.Columns) == 0 {
		ui.Column(c).Grow(1).FillWidth().Background(p.BgCode).Center().Gap(6).Padding(24).Children(func() {
			widgets.Icon(c, "table", 24, p.Tx3)
			msg := i18n.L("尚未执行查询，按 ⌘⏎ 或点击左上角「执行」运行 SQL", "No query results yet — press ⌘⏎ or click Run")
			if ds.StatusMsg != "" {
				msg = ds.StatusMsg
			}
			ui.Text(c, msg).FontSize(12).TextColor(p.Tx3)
		})
		return
	}

	// Precompute smart DataGrip column widths so column headers NEVER overlap or get squashed!
	colWidths := make([]float32, len(res.Columns))
	for ci, col := range res.Columns {
		hdrChars := utf8.RuneCountInString(col.Name) + utf8.RuneCountInString(col.Type) + 3
		maxChars := hdrChars
		sampleLimit := min(len(res.Rows), 25)
		for ri := 0; ri < sampleLimit; ri++ {
			if ci < len(res.Rows[ri]) && res.Rows[ri][ci] != nil {
				n := utf8.RuneCountInString(fmt.Sprint(res.Rows[ri][ci]))
				if n > maxChars {
					maxChars = n
				}
			}
		}
		w := float32(maxChars)*7.6 + 24
		if col.IsJSON {
			w = max(w, 190)
		}
		if w < 112 {
			w = 112
		}
		if w > 250 {
			w = 250
		}
		colWidths[ci] = w
	}

	filterQ := strings.ToLower(strings.TrimSpace(ds.ResultFilter))

	ui.Column(c).Grow(1).FillWidth().MinWidth(0).Background(p.BgCode).Children(func() {
		ui.ScrollBoth(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).Children(func() {
				// DataGrip Header Row with column dividers and clean name + type pill
				ui.Row(c).Height(29).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line2).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(42).FillHeight().BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Center().Shrink(0).Children(func() {
						ui.Text(c, "#").Font("monospace").FontSize(10.5).FontWeight(600).TextColor(p.Tx3)
					})
					for ci, col := range res.Columns {
						w := colWidths[ci]
						ui.Row(c).Width(w).FillHeight().Padding(0, 9).Gap(5).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
							AlignItems(ui.Center).Shrink(0).Clip().Children(func() {
							ui.Text(c, col.Name).Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
							tCol := p.Tx3
							if col.IsJSON {
								tCol = p.Purple
							}
							ui.Text(c, col.Type).Font("monospace").FontSize(9.5).TextColor(tCol).SingleLine().Shrink(0)
						})
					}
				})

				// Data Rows with subtle zebra shading, vertical cell separators & clickable cell inspection
				shownRows := 0
				for ri, row := range res.Rows {
					if filterQ != "" {
						matched := false
						for _, cell := range row {
							if cell != nil && strings.Contains(strings.ToLower(fmt.Sprint(cell)), filterQ) {
								matched = true
								break
							}
						}
						if !matched {
							continue
						}
					}
					rowIdx := ri
					shownRows++
					rBg := p.BgCode
					if shownRows%2 == 0 {
						rBg = p.BgPanel
					}
					ui.Row(c).Height(27).Background(rBg).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Width(42).FillHeight().Background(p.BgSide).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Center().Shrink(0).Children(func() {
							ui.Text(c, fmt.Sprint(rowIdx+1)).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
						})
						for ci, cell := range row {
							if ci >= len(res.Columns) {
								break
							}
							col := res.Columns[ci]
							w := colWidths[ci]
							cellSelected := ds.SelectedCellRow == rowIdx+1 && ds.SelectedCellCol == col.Name

							if cell == nil {
								cellBox := ui.ButtonBase(c).Width(w).FillHeight().Padding(0, 9).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
									Justify(ui.Start).AlignItems(ui.Center).Shrink(0).Cursor(ui.CursorPointer).Label("NULL")
								if cellSelected {
									cellBox.Background(p.AccentSoft)
								}
								cellBox.Children(func() {
									ui.Text(c, "NULL").Font("monospace").FontSize(11).Italic().TextColor(p.Tx3)
								})
								if cellBox.Clicked() {
									ds.SelectedCellRow = rowIdx + 1
									ds.SelectedCellCol = col.Name
									ds.SelectedCellVal = "NULL"
								}
								continue
							}
							raw := fmt.Sprint(cell)
							if col.IsJSON && !s.DBRawJSON {
								badge, preview := jsonCellSummary(raw)
								cellWrap := ui.Row(c).Width(w).FillHeight().Padding(0, 6).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
									AlignItems(ui.Center).Shrink(0)
								cellWrap.Children(func() {
									jb := ui.ButtonBase(c).FillWidth().Height(21).Padding(0, 5).Radius(4).Background(p.BgHover).
										Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("查看 JSON " + col.Name)
									if jb.Hovered() {
										jb.Background(p.AccentSoft)
									}
									jb.Children(func() {
										ui.Box(c).Height(16).Padding(0, 4).Radius(3).Background(p.Purple.Alpha(0.18)).Center().Shrink(0).Children(func() {
											ui.Text(c, badge).Font("monospace").FontSize(10).FontWeight(600).TextColor(p.Purple).SingleLine()
										})
										ui.Text(c, preview).Font("monospace").FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
										widgets.Icon(c, "maximize-2", 10.5, p.Tx3)
									})
									if jb.Clicked() {
										s.DBResult = res
										jsonview.OpenFromDB(s, col.Name, rowIdx, raw, ds.Dialect)
									}
								})
								continue
							}

							fg := p.Tx
							if col.Name == "diff_cents" && strings.HasPrefix(raw, "-") {
								fg = p.Red
							}
							cb := ui.ButtonBase(c).Width(w).FillHeight().Padding(0, 9).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
								Justify(ui.Start).AlignItems(ui.Center).Shrink(0).Cursor(ui.CursorPointer).Clip().Label(col.Name)
							if cellSelected {
								cb.Background(p.AccentSoft)
							} else if cb.Hovered() {
								cb.Background(p.BgHover.Alpha(0.6))
							}
							cb.Children(func() {
								ui.Text(c, raw).Font("monospace").FontSize(11.5).TextColor(fg).SingleLine().Ellipsis("…")
							})
							if cb.Clicked() {
								ds.SelectedCellRow = rowIdx + 1
								ds.SelectedCellCol = col.Name
								ds.SelectedCellVal = raw
							}
						}
					})
				}
				if shownRows == 0 && filterQ != "" {
					ui.Text(c, i18n.L("没有匹配筛选条件的结果行", "No rows match the current filter")).FontSize(12).TextColor(p.Tx3).Padding(16)
				}
			})
		})

		// Compact DataGrip Cell Value Preview / Copy Bar (appears when user clicks any cell!)
		if ds.SelectedCellCol != "" {
			ui.Row(c).Height(25).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Tag(c, p, fmt.Sprintf("#%d · %s", ds.SelectedCellRow, ds.SelectedCellCol), p.Accent, p.Accent.Alpha(0.35), p.AccentSoft)
				ui.Text(c, ds.SelectedCellVal).Font("monospace").FontSize(11).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
				if widgets.IconBtn(c, p, "copy", i18n.L("复制单元格完整内容", "Copy Full Cell Value"), 20, p.Tx2, false).Clicked() {
					c.WriteClipboard(ds.SelectedCellVal)
					s.Toast("ok", i18n.L("已复制单元格内容", "Copied cell value"))
				}
				if widgets.IconBtn(c, p, "x", i18n.L("关闭预览", "Close"), 18, p.Tx3, false).Clicked() {
					ds.SelectedCellCol = ""
					ds.SelectedCellVal = ""
				}
			})
		}
	})
}

func renderDBSchemaDDLTab(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DBSource) {
	// Resolve columns for ds.SelectedTable (or first table with columns)
	tblName := ds.SelectedTable
	var cols []state.DBColumn
	schemaName := ds.ActiveSchema
	for _, sc := range ds.Schemas {
		if tblName != "" && len(sc.Columns[tblName]) > 0 {
			cols = sc.Columns[tblName]
			schemaName = sc.Name
			break
		}
	}
	if len(cols) == 0 {
		for _, sc := range ds.Schemas {
			for tb, list := range sc.Columns {
				if len(list) > 0 {
					tblName = tb
					cols = list
					schemaName = sc.Name
					break
				}
			}
			if len(cols) > 0 {
				break
			}
		}
	}
	if len(cols) == 0 && len(ds.Result.Columns) > 0 {
		cols = ds.Result.Columns
		if tblName == "" {
			tblName = i18n.L("当前结果集", "Active Result")
		}
	}

	ui.Scroll(c).Grow(1).FillWidth().Background(p.BgCode).Padding(10, 14).Children(func() {
		if len(cols) == 0 {
			ui.Column(c).FillWidth().Padding(24).Center().Gap(6).Children(func() {
				widgets.Icon(c, "layers", 22, p.Tx3)
				ui.Text(c, i18n.L("点击左侧表或刷新 Schema 查看列与数据类型定义", "Select a table or refresh schema to inspect columns")).FontSize(12).TextColor(p.Tx3)
			})
			return
		}
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "table", 14, p.Accent)
				ui.Text(c, fmt.Sprintf("%s.%s", schemaName, tblName)).Font("monospace").FontSize(12.5).FontWeight(600).TextColor(p.Tx)
				widgets.Tag(c, p, fmt.Sprintf(i18n.L("%d 列", "%d cols"), len(cols)), p.Tx2, p.Line, p.BgHover)
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 22, "play", i18n.L("查询此表", "Select Top"), "").Clicked() {
					s.SetDBSQLText(ds, buildTablePreviewSQL(ds, schemaName, tblName, ds.RowLimit))
					s.RunDBQuery(ds)
				}
			})
			ui.Column(c).FillWidth().Radius(8).Border(1, p.Line).Clip().Children(func() {
				ui.Row(c).Height(26).FillWidth().Padding(0, 10).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.L("列名", "Column")).FontSize(11).FontWeight(600).TextColor(p.Tx3).Grow(1)
					ui.Text(c, i18n.L("数据类型", "Data Type")).FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(150)
					ui.Text(c, i18n.L("约束", "Constraints")).FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(110)
				})
				for i, col := range cols {
					row := ui.Row(c).Height(26).FillWidth().Padding(0, 10).AlignItems(ui.Center)
					if i > 0 {
						row.BorderWidth(1, 0, 0, 0).BorderColor(p.Line)
					}
					row.Children(func() {
						ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
							if col.IsPK {
								widgets.Icon(c, "key-round", 11, p.Yellow)
							}
							ui.Text(c, col.Name).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine()
						})
						tCol := p.Tx2
						if col.IsJSON {
							tCol = p.Purple
						}
						ui.Text(c, col.Type).Font("monospace").FontSize(11.5).TextColor(tCol).Width(150).SingleLine()
						ui.Row(c).Width(110).Gap(4).AlignItems(ui.Center).Children(func() {
							if col.IsPK {
								widgets.Tag(c, p, "PK", p.Yellow, p.Yellow.Alpha(0.35), p.Yellow.Alpha(0.12))
							}
							if !col.Nullable {
								widgets.Tag(c, p, "NOT NULL", p.Tx3, p.Line, p.BgHover)
							} else {
								ui.Text(c, "NULLABLE").Font("monospace").FontSize(10).TextColor(p.Tx3)
							}
						})
					})
				}
			})
		})
	})
}

func renderDBHistoryTab(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DBSource) {
	ui.Scroll(c).Grow(1).FillWidth().Background(p.BgCode).Padding(8, 12).Children(func() {
		if len(ds.SQLHistory) == 0 {
			ui.Column(c).FillWidth().Padding(24).Center().Gap(6).Children(func() {
				widgets.Icon(c, "history", 22, p.Tx3)
				ui.Text(c, i18n.L("暂无执行历史，执行查询后自动记录于此", "No SQL history yet — executed queries appear here")).FontSize(12).TextColor(p.Tx3)
			})
			return
		}
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			for i, h := range ds.SQLHistory {
				item := h
				c.Key(fmt.Sprintf("dbh-%d", i))
				row := ui.Row(c).FillWidth().Padding(7, 10).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8)
				row.Children(func() {
					ic, col := "circle-check", p.Green
					if !item.OK {
						ic, col = "circle-x", p.Red
					}
					widgets.Icon(c, ic, 13, col)
					ui.Text(c, item.Time).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
					oneLine := strings.Join(strings.Fields(item.SQL), " ")
					ui.Text(c, oneLine).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if item.OK {
						widgets.Tag(c, p, fmt.Sprintf("%d rows · %dms", item.Rows, item.DurationMs), p.Tx2, p.Line, p.BgHover)
					} else {
						widgets.Tag(c, p, i18n.L("失败", "Error"), p.Red, p.Red.Alpha(0.35), p.Red.Alpha(0.12))
					}
					if widgets.IconBtn(c, p, "play", i18n.L("加载并重新执行此 SQL", "Load & Run SQL"), 22, p.Green, false).Clicked() {
						s.SetDBSQLText(ds, item.SQL)
						s.RunDBQuery(ds)
					}
				})
			}
		})
	})
}

func jsonCellSummary(raw string) (badge, preview string) {
	var v any
	if json.Unmarshal([]byte(raw), &v) == nil {
		switch x := v.(type) {
		case map[string]any:
			badge = fmt.Sprintf("{%d}", len(x))
		case []any:
			badge = fmt.Sprintf("[%d]", len(x))
		default:
			badge = "{}"
		}
	} else {
		badge = "{}"
	}
	preview = raw
	if len(preview) > 36 {
		preview = preview[:36] + "…"
	}
	return
}
