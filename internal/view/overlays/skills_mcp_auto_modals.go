package overlays

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"omni/internal/automation"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

/* ── Add / Edit Agent Skill Modal ─────────────────────────────────────────── */

func skillSlugPreview(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return "my-skill"
	}
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "custom-skill"
	}
	return out
}

func addSkillModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.SkillEditID != ""
	title := i18n.L("新建 Agent 技能", "New Agent Skill")
	if editing {
		title = i18n.L("编辑 Agent 技能", "Edit Agent Skill")
	}
	if s.SkillDraftScope == "" {
		s.SkillDraftScope = "全局"
	}
	if s.SkillDraftCategory == "" {
		s.SkillDraftCategory = "自定义"
	}

	slug := skillSlugPreview(s.SkillDraftName)
	targetPath := fmt.Sprintf("~/.omni/skills/%s/SKILL.md", slug)
	if s.SkillDraftScope == "项目" {
		targetPath = fmt.Sprintf(".omni/skills/%s/SKILL.md", slug)
	}

	closed := widgets.ModalShell(c, p, 640, 0, title, func() {
		ui.Column(c).FillWidth().MaxHeight(740).Children(func() {
			// Framed Header: icon badge + title + live /<slug> command pill + Marketplace shortcut + close
			ui.Row(c).FillWidth().Padding(14, 16, 12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35)).
					Center().Shrink(0).Children(func() {
					widgets.Icon(c, "sparkles", 15, p.Accent)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
						ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						ui.Row(c).Height(20).Padding(0, 7).Radius(5).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.3)).
							AlignItems(ui.Center).Children(func() {
							ui.Text(c, "/"+slug).Font("monospace").FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
						})
					})
					ui.Text(c, targetPath).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				})
				if !editing {
					if widgets.Btn(c, p, widgets.BtnGhost, 26, "store", i18n.L("去技能市场", "Marketplace"), "").Clicked() {
						s.Modal = state.ModalNone
						s.View = "extensions"
						s.ExtTab = "market"
					}
				}
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx3, false).Clicked() {
					s.Modal = state.ModalNone
				}
			})

			// Scrollable Body
			ui.Scroll(c).FillWidth().MaxHeight(520).Padding(14, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					// Starter Templates Bar (new mode only)
					if !editing {
						ui.Column(c).FillWidth().Padding(10, 12).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(7).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
								widgets.Icon(c, "zap", 13, p.Accent)
								ui.Text(c, i18n.L("快速模板", "Starter Templates")).FontSize(12).FontWeight(600).TextColor(p.Tx)
								ui.Text(c, i18n.L("一键填充规范化 SKILL.md 结构", "Prefill a structured SKILL.md template")).FontSize(11).TextColor(p.Tx3)
							})
							ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
								tpls := []struct{ key, icon, label string }{
									{"review", "scan-search", i18n.L("代码审查", "Code Review")},
									{"unittest", "flask-conical", i18n.L("单元测试", "Unit Tests")},
									{"openapi", "book-open", i18n.L("接口文档", "API Docs")},
									{"sqlopt", "database", i18n.L("SQL 优化", "SQL Tuning")},
									{"refactor", "wrench", i18n.L("安全重构", "Refactoring")},
								}
								for _, t := range tpls {
									item := t
									if widgets.Pill(c, p, item.icon, item.label, false).Clicked() {
										s.ApplySkillTemplate(item.key)
									}
								}
							})
						})
					}

					// Card 1: Metadata (Name, Scope, Category, Trigger Description)
					ui.Column(c).FillWidth().Padding(12, 14).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(10).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "sliders-horizontal", 13.5, p.Accent)
							ui.Text(c, i18n.L("基本信息与作用域", "Metadata & Scope")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
						})

						// Name + Scope row
						ui.Row(c).FillWidth().Gap(10).AlignItems(ui.End).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, i18n.L("技能名称 / 命令标识 *", "Skill Name / Slash ID *")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
								ui.TextInput(c, &s.SkillDraftName).Placeholder("例如：go-test-writer / spring-review").FillWidth().Font("monospace").Label("技能名称")
							})
							ui.Column(c).Gap(4).Shrink(0).Children(func() {
								ui.Text(c, i18n.L("生效作用域", "Scope")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
								s.SkillDraftScope = widgets.Segmented(c, p, s.SkillDraftScope, 28, []widgets.SegItem{
									{ID: "项目", Label: i18n.L("项目", "Project")},
									{ID: "全局", Label: i18n.L("全局", "Global")},
									{ID: "团队", Label: i18n.L("团队", "Team")},
								}, false)
							})
						})

						// Category pills
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("技能分类", "Category")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
							ui.Row(c).FillWidth().Gap(5).Wrap().Children(func() {
								cats := []string{"代码质量", "测试", "架构设计", "数据库", "前端", "DevOps", "文档", "自定义"}
								for _, cat := range cats {
									ct := cat
									if widgets.Pill(c, p, "", ct, s.SkillDraftCategory == ct).Clicked() {
										s.SkillDraftCategory = ct
									}
								}
							})
						})

						// Trigger description
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("触发描述（说明何时自动激活该技能）", "Trigger Description (when Agent activates this skill)")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
							ui.TextInput(c, &s.SkillDraftDesc).Placeholder(i18n.L("例如：编写 Go 表驱动单元测试、补充边界条件覆盖", "e.g. Write Go table-driven unit tests with edge cases")).FillWidth().Label("技能描述")
						})
					})

					// Card 2: SKILL.md Instructions Editor + File Import + Frontmatter Preview
					ui.Column(c).FillWidth().Padding(12, 14).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
							widgets.Icon(c, "file-text", 13.5, p.Accent)
							ui.Text(c, i18n.L("技能指令正文 (SKILL.md)", "Skill Instructions (SKILL.md)")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							ui.Spacer(c)
							if widgets.Pill(c, p, "eye", i18n.L("Frontmatter 预览", "Frontmatter"), s.SkillDraftShowPreview).Clicked() {
								s.SkillDraftShowPreview = !s.SkillDraftShowPreview
							}
							if widgets.Btn(c, p, widgets.BtnDefault, 24, "folder-open", i18n.L("导入 SKILL.md", "Import File"), "").Clicked() {
								if s.PickFile != nil {
									s.PickFile(i18n.L("选择 SKILL.md 文件", "Choose SKILL.md"), "", func(path string) {
										if path != "" {
											_ = s.ImportSkillFileToDraft(path)
										}
									})
								} else {
									s.Toast("info", i18n.L("请直接在下方粘贴 SKILL.md 内容", "Paste SKILL.md content directly below"))
								}
							}
						})

						if s.SkillDraftShowPreview {
							descPreview := strings.TrimSpace(s.SkillDraftDesc)
							if descPreview == "" {
								descPreview = i18n.L("（待填写描述）", "(description)")
							}
							fm := fmt.Sprintf("---\nname: %s\ndescription: %s\ncategory: %s\n---", slug, descPreview, s.SkillDraftCategory)
							ui.Box(c).FillWidth().Padding(8, 10).Radius(6).Background(p.BgInput).Border(1, p.Line).Children(func() {
								ui.Text(c, fm).Font("monospace").FontSize(11).TextColor(p.Tx2)
							})
						}

						c.Key("skill-draft-body")
						taH := float32(170)
						if s.SkillDraftShowPreview {
							taH = 138
						}
						ui.TextArea(c, &s.SkillDraftBody).Height(taH).FillWidth().Font("monospace").FontSize(12).Label("技能指令正文")
					})

					if s.SkillDraftError != "" {
						ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).
							AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "triangle-alert", 14, p.Red)
							ui.Text(c, s.SkillDraftError).FontSize(12).TextColor(p.Red)
						})
					}
				})
			})

			// Sticky Footer
			ui.Row(c).FillWidth().Padding(11, 16).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if editing {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "trash-2", i18n.L("删除", "Delete"), "").Clicked() {
						s.DeleteSkill(s.SkillEditID)
						s.Modal = state.ModalNone
					}
				} else {
					widgets.Icon(c, "sparkles", 13, p.Tx3)
					ui.Text(c, fmt.Sprintf(i18n.L("保存后在对话中输入 /%s 即可调用", "Invoke with /%s in chat after saving"), slug)).
						FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("创建技能", "Create Skill")
				if editing {
					saveLbl = i18n.L("保存修改", "Save Changes")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", saveLbl, "").Clicked() {
					_ = s.SaveSkillDraft()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

/* ── Add / Edit MCP Server Modal ──────────────────────────────────────────── */

func addMCPModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.MCPEditID != ""
	title := i18n.L("添加 MCP 服务器", "Add MCP Server")
	if editing {
		title = i18n.L("编辑 MCP 服务器", "Edit MCP Server")
	}

	closed := widgets.ModalShell(c, p, 600, 0, title, func() {
		ui.Column(c).FillWidth().Padding(18).Gap(11).Children(func() {
			// Header + Mode switcher (Form vs JSON Import)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "plug", 16, p.Accent)
				ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx)
				ui.Spacer(c)
				if !editing {
					s.MCPDraftTab = widgets.Segmented(c, p, s.MCPDraftTab, 24, []widgets.SegItem{
						{ID: "form", Icon: "sliders-horizontal", Label: i18n.L("表单配置", "Form")},
						{ID: "json", Icon: "file-json", Label: i18n.L("JSON 导入", "Import JSON")},
					}, false)
				}
			})

			if s.MCPDraftTab == "json" && !editing {
				ui.Text(c, i18n.L("粘贴标准 Claude Desktop / Cursor / Omni 的 mcpServers JSON 配置，支持一次导入多个服务器：",
					"Paste standard Claude Desktop / Cursor / Omni mcpServers JSON to import one or more servers:")).
					FontSize(12).TextColor(p.Tx2)
				ui.TextArea(c, &s.MCPDraftJSON).Height(210).FillWidth().Font("monospace").FontSize(12).Label("MCP JSON 配置")

				if s.MCPDraftError != "" {
					ui.Row(c).FillWidth().Padding(7, 10).Radius(7).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).
						AlignItems(ui.Center).Gap(6).Children(func() {
						widgets.Icon(c, "triangle-alert", 14, p.Red)
						ui.Text(c, s.MCPDraftError).FontSize(12).TextColor(p.Red)
					})
				}

				ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
						s.Modal = state.ModalNone
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "download", i18n.L("解析并导入", "Parse & Import"), "").Clicked() {
						_, _ = s.ImportMCPJSON(s.MCPDraftJSON)
					}
				})
				return
			}

			// Quick Presets row (when creating)
			if !editing {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					ui.Text(c, i18n.L("快速模板", "Quick Presets")).FontSize(11.5).TextColor(p.Tx3)
					ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
						presets := []struct {
							label, name, trans, cmd, args, url string
						}{
							{"Filesystem", "filesystem", "stdio", "npx", "-y @modelcontextprotocol/server-filesystem .", ""},
							{"GitHub", "github", "HTTP", "", "", "https://api.githubcopilot.com/mcp/"},
							{"Fetch", "fetch", "stdio", "uvx", "mcp-server-fetch", ""},
							{"Omni IDE", "omni-ide", "stdio", "omni", "mcp", ""},
						}
						for _, pr := range presets {
							item := pr
							if widgets.Pill(c, p, "zap", item.label, false).Clicked() {
								s.MCPDraftName = item.name
								s.MCPDraftTrans = item.trans
								s.MCPDraftCmd = item.cmd
								s.MCPDraftArgs = item.args
								s.MCPDraftURL = item.url
								s.MCPDraftError = ""
							}
						}
					})
				})
			}

			// Name + Transport + Scope
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("服务器名称", "Server Name")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					ui.TextInput(c, &s.MCPDraftName).Placeholder("例如：github / postgres / filesystem").FillWidth().Label("MCP 名称")
				})
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("传输协议", "Transport")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					s.MCPDraftTrans = widgets.Segmented(c, p, s.MCPDraftTrans, 28, []widgets.SegItem{
						{ID: "stdio", Label: "stdio"},
						{ID: "HTTP", Label: "HTTP"},
						{ID: "SSE", Label: "SSE"},
					}, false)
				})
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("作用域", "Scope")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					s.MCPDraftScope = widgets.Segmented(c, p, s.MCPDraftScope, 28, []widgets.SegItem{
						{ID: "全局", Label: i18n.L("全局", "Global")},
						{ID: "项目", Label: i18n.L("项目", "Project")},
					}, false)
				})
			})

			if strings.EqualFold(s.MCPDraftTrans, "stdio") {
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Width(170).Gap(4).Children(func() {
						ui.Text(c, i18n.L("启动命令", "Command")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
						ui.TextInput(c, &s.MCPDraftCmd).Placeholder("npx / uvx / node").FillWidth().Font("monospace").Label("启动命令")
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, i18n.L("参数（空格分隔）", "Arguments")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
						ui.TextInput(c, &s.MCPDraftArgs).Placeholder("-y @modelcontextprotocol/server-filesystem .").FillWidth().Font("monospace").Label("命令参数")
					})
				})
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("环境变量（可选，每行 KEY=VALUE）", "Environment Variables (optional, KEY=VALUE per line)")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					ui.TextArea(c, &s.MCPDraftEnv).Height(68).FillWidth().Font("monospace").FontSize(12).Label("MCP 环境变量")
				})
			} else {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("端点 URL", "Endpoint URL")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					ui.TextInput(c, &s.MCPDraftURL).Placeholder("https://mcp.example.com/sse").FillWidth().Font("monospace").Label("MCP URL")
				})
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("请求头（可选，每行 Header: Value）", "Headers (optional, Header: Value per line)")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
					ui.TextArea(c, &s.MCPDraftHeaders).Height(68).FillWidth().Font("monospace").FontSize(12).Label("MCP 请求头")
				})
			}

			if s.MCPDraftError != "" {
				ui.Row(c).FillWidth().Padding(7, 10).Radius(7).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).
					AlignItems(ui.Center).Gap(6).Children(func() {
					widgets.Icon(c, "triangle-alert", 14, p.Red)
					ui.Text(c, s.MCPDraftError).FontSize(12).TextColor(p.Red)
				})
			}

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if editing {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "trash-2", i18n.L("删除", "Delete"), "").Clicked() {
						s.DeleteMCPServer(s.MCPEditID)
						s.Modal = state.ModalNone
					}
					ui.Spacer(c)
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("添加服务器", "Add Server")
				if editing {
					saveLbl = i18n.L("保存并测试", "Save & Test")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", saveLbl, "").Clicked() {
					_ = s.SaveMCPDraft()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

/* ── Create / Edit Scheduled Automation Modal (with Workflow Linkage) ─────── */

type visualCronSpec struct {
	freq     string // "daily" | "weekday" | "weekly" | "hourly" | "interval"
	dow      int    // 0 (Sun) .. 6 (Sat)
	hour     int    // 0..23
	min      int    // 0..59
	interval int    // minutes: 5, 10, 15, 30
}

func parseVisualCron(expr string) visualCronSpec {
	def := visualCronSpec{freq: "weekday", dow: 1, hour: 9, min: 0, interval: 15}
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return def
	}
	minF, hourF, domF, monF, dowF := fields[0], fields[1], fields[2], fields[3], fields[4]
	if strings.HasPrefix(minF, "*/") && hourF == "*" && domF == "*" && monF == "*" && dowF == "*" {
		if n, err := strconv.Atoi(strings.TrimPrefix(minF, "*/")); err == nil && n > 0 && n <= 59 {
			def.freq = "interval"
			def.interval = n
			return def
		}
	}
	m, mErr := strconv.Atoi(minF)
	if mErr == nil && m >= 0 && m <= 59 && hourF == "*" && domF == "*" && monF == "*" && dowF == "*" {
		def.freq = "hourly"
		def.min = m
		return def
	}
	h, hErr := strconv.Atoi(hourF)
	if mErr == nil && hErr == nil && m >= 0 && m <= 59 && h >= 0 && h <= 23 && domF == "*" && monF == "*" {
		def.hour = h
		def.min = m
		switch dowF {
		case "*":
			def.freq = "daily"
		case "1-5":
			def.freq = "weekday"
		default:
			if d, err := strconv.Atoi(dowF); err == nil && d >= 0 && d <= 7 {
				def.freq = "weekly"
				def.dow = d % 7
			}
		}
	}
	return def
}

func buildVisualCron(v visualCronSpec) string {
	switch v.freq {
	case "interval":
		iv := v.interval
		if iv <= 0 {
			iv = 15
		}
		return fmt.Sprintf("*/%d * * * *", iv)
	case "hourly":
		return fmt.Sprintf("%d * * * *", v.min)
	case "daily":
		return fmt.Sprintf("%d %d * * *", v.min, v.hour)
	case "weekly":
		return fmt.Sprintf("%d %d * * %d", v.min, v.hour, v.dow%7)
	default:
		return fmt.Sprintf("%d %d * * 1-5", v.min, v.hour)
	}
}

func newAutomationModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.AutoEditID != ""
	title := i18n.L("新建定时任务", "New Scheduled Automation")
	if editing {
		title = i18n.L("编辑定时任务", "Edit Scheduled Automation")
	}
	if s.NewAutoSchedTab == "" {
		s.NewAutoSchedTab = "visual"
	}
	if s.NewAutoMode == "" {
		s.NewAutoMode = "prompt"
	}

	runs, cronErr := automation.NextRuns(s.NewAutoCron, time.Now(), 3)
	humanSched := automation.HumanizeCron(s.NewAutoCron)

	closed := widgets.ModalShell(c, p, 700, 0, title, func() {
		ui.Column(c).FillWidth().MaxHeight(830).Children(func() {
			// Framed Header: icon badge + title + live schedule pill + close
			ui.Row(c).FillWidth().Padding(12, 16, 10, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35)).
					Center().Shrink(0).Children(func() {
					widgets.Icon(c, "calendar-clock", 15, p.Accent)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						if cronErr == nil {
							widgets.Chip(c, p, "clock", humanSched, p.Green, p.Green.Alpha(0.14))
						} else {
							widgets.Chip(c, p, "triangle-alert", i18n.L("Cron 待修正", "Invalid Cron"), p.Red, p.Red.Alpha(0.14))
						}
					})
					ui.Text(c, i18n.L("按 Cron 计划无人值守触发可视化工作流或 Agent 指令，自动投递执行结果",
						"Run workflows or Agent prompts unattended on a Cron schedule")).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				})
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx3, false).Clicked() {
					s.Modal = state.ModalNone
				}
			})

			// Scrollable 3-Card Body
			ui.Scroll(c).FillWidth().MaxHeight(680).Padding(10, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					// Quick Scenario Templates (create mode only)
					if !editing {
						ui.Column(c).FillWidth().Padding(9, 12).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
								widgets.Icon(c, "zap", 13, p.Accent)
								ui.Text(c, i18n.L("场景模板", "Quick Scenarios")).FontSize(12).FontWeight(600).TextColor(p.Tx)
								ui.Text(c, i18n.L("一键填入常用巡检与回归计划", "Prefill common recurring tasks")).FontSize(11).TextColor(p.Tx3)
							})
							ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
								tpls := []struct{ key, icon, label string }{
									{"pr_audit", "git-pull-request", i18n.L("每日 PR 巡检", "Daily PR Audit")},
									{"nightly_test", "flask-conical", i18n.L("每晚回归测试", "Nightly Tests")},
									{"dep_security", "shield-check", i18n.L("每周依赖扫描", "Weekly Security")},
									{"weekly_digest", "file-text", i18n.L("周五周报汇总", "Weekly Digest")},
								}
								for _, t := range tpls {
									item := t
									if widgets.Pill(c, p, item.icon, item.label, false).Clicked() {
										s.ApplyAutomationTemplate(item.key)
									}
								}
							})
						})
					}

					// Card 1: Task Name + Execution Target (Workflow vs Agent Prompt)
					ui.Column(c).FillWidth().Padding(10, 13).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							widgets.Icon(c, "layers", 13.5, p.Accent)
							ui.Text(c, i18n.L("任务内容与执行目标", "Task & Execution Target")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							ui.Spacer(c)
							s.NewAutoMode = widgets.Segmented(c, p, s.NewAutoMode, 25, []widgets.SegItem{
								{ID: "workflow", Icon: "workflow", Label: i18n.L("联动工作流", "Workflow")},
								{ID: "prompt", Icon: "sparkles", Label: i18n.L("Agent 指令", "Agent Prompt")},
							}, false)
						})

						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("任务名称 *", "Task Name *")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
							ui.TextInput(c, &s.NewAutoName).Placeholder(i18n.L("例如：工作日 09:00 PR 巡检 / 每晚自动回归测试", "e.g. Weekday 09:00 Audit / Nightly Regression")).FillWidth().Label("自动化名称")
						})

						if s.NewAutoMode == "workflow" {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
								ui.Text(c, fmt.Sprintf(i18n.L("选择要联动的工作流 (%d)", "Select Workflow (%d)"), len(s.Workflows))).
									FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
								ui.Spacer(c)
								if widgets.Btn(c, p, widgets.BtnDefault, 23, "plus", i18n.L("新建巡检工作流", "New Audit Workflow"), "").Clicked() {
									wf := s.CreateWorkflow("scheduled_audit")
									s.NewAutoWfID = wf.ID
									if strings.TrimSpace(s.NewAutoName) == "" {
										s.NewAutoName = i18n.L("定时 · ", "Scheduled · ") + wf.Name
									}
									s.NewAutoError = ""
								}
							})

							if len(s.Workflows) == 0 {
								ui.Row(c).FillWidth().Padding(10, 12).Radius(8).Background(p.BgInput).Border(1, p.Line).
									AlignItems(ui.Center).Gap(10).Children(func() {
									widgets.Icon(c, "workflow", 16, p.Tx3)
									ui.Column(c).Grow(1).Gap(2).Children(func() {
										ui.Text(c, i18n.L("当前还没有可联动的工作流", "No workflows available yet")).FontSize(12).FontWeight(500).TextColor(p.Tx)
										ui.Text(c, i18n.L("点击右上角「新建巡检工作流」自动创建模板并绑定", "Click 'New Audit Workflow' to create and bind one automatically")).FontSize(11).TextColor(p.Tx3)
									})
								})
							} else {
								ui.Scroll(c).FillWidth().MaxHeight(132).Children(func() {
									ui.Column(c).FillWidth().Gap(5).Children(func() {
										for _, wf := range s.Workflows {
											w := wf
											c.Key("auto-wf-" + w.ID)
											sel := s.NewAutoWfID == w.ID
											row := ui.ButtonBase(c).FillWidth().Padding(8, 10).Radius(8).Justify(ui.Start).AlignItems(ui.Center).Gap(8).
												Border(1, p.Line).Background(p.BgInput).Cursor(ui.CursorPointer).Label("选择工作流 " + w.Name)
											if sel {
												row.Background(p.AccentSoft).Border(1, p.Accent)
											} else if row.Hovered() {
												row.Background(p.BgHover)
											}
											row.Children(func() {
												widgets.Icon(c, "workflow", 14, p.Accent)
												ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
													ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
														ui.Text(c, w.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
														widgets.Tag(c, p, fmt.Sprintf(i18n.L("%d 节点", "%d nodes"), len(w.Nodes)), p.Tx2, p.Line, p.BgHover)
													})
													if w.Desc != "" {
														ui.Text(c, w.Desc).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
													}
												})
												if sel {
													widgets.Icon(c, "check", 14, p.Accent)
												}
											})
											if row.Clicked() {
												s.NewAutoWfID = w.ID
												s.NewAutoError = ""
											}
										}
									})
								})
							}
							ui.Column(c).FillWidth().Gap(4).Children(func() {
								ui.Text(c, i18n.L("附加参数 / 备注（可选）", "Input Payload / Notes (optional)")).FontSize(11.5).TextColor(p.Tx3)
								ui.TextInput(c, &s.NewAutoDesc).Placeholder(i18n.L("传递给工作流触发器的参数或任务说明", "Optional payload or notes for workflow trigger")).FillWidth().Label("自动化指令")
							})
						} else {
							ui.Column(c).FillWidth().Gap(5).Children(func() {
								ui.Text(c, i18n.L("Agent 执行指令 *", "Agent Prompt *")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
								c.Key("auto-prompt-body")
								ui.TextArea(c, &s.NewAutoDesc).Height(58).FillWidth().Placeholder(i18n.L("描述定时到达时 Agent 需要执行的任务，可使用 /skill 引用已安装技能…", "Describe what the Agent should run on each trigger…")).Label("自动化指令")
								// Clickable installed skills quick-insert chips
								var enabledSkills []*state.Skill
								for _, sk := range s.Skills {
									if sk.Enabled {
										enabledSkills = append(enabledSkills, sk)
									}
								}
								if len(enabledSkills) > 0 {
									ui.Row(c).FillWidth().Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
										ui.Text(c, i18n.L("插入技能：", "Insert Skill:")).FontSize(11).TextColor(p.Tx3)
										limit := len(enabledSkills)
										if limit > 5 {
											limit = 5
										}
										for i := 0; i < limit; i++ {
											sk := enabledSkills[i]
											slug := skillSlugPreview(sk.Name)
											if widgets.Pill(c, p, "sparkles", "/"+slug, false).Clicked() {
												if strings.TrimSpace(s.NewAutoDesc) == "" {
													s.NewAutoDesc = "/" + slug + " "
												} else {
													s.NewAutoDesc = strings.TrimRight(s.NewAutoDesc, " \n") + "\n/" + slug + " "
												}
											}
										}
									})
								}
							})
						}
					})

					// Card 2: Visual Schedule Builder + Cron Expression + Live Next 3 Runs
					ui.Column(c).FillWidth().Padding(10, 13).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "clock", 13.5, p.Accent)
							ui.Text(c, i18n.L("触发周期 (Cron 调度)", "Schedule (Cron)")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							ui.Spacer(c)
							s.NewAutoSchedTab = widgets.Segmented(c, p, s.NewAutoSchedTab, 23, []widgets.SegItem{
								{ID: "visual", Label: i18n.L("可视化构建", "Visual")},
								{ID: "cron", Label: i18n.L("Cron 表达式", "Raw Cron")},
							}, false)
						})

						// 1-click common presets
						ui.Row(c).FillWidth().Gap(5).Wrap().Children(func() {
							presets := []struct{ label, expr string }{
								{i18n.L("工作日 09:00", "Weekdays 09:00"), "0 9 * * 1-5"},
								{i18n.L("每天 02:00", "Daily 02:00"), "0 2 * * *"},
								{i18n.L("每天 23:00", "Nightly 23:00"), "0 23 * * *"},
								{i18n.L("每小时", "Hourly"), "0 * * * *"},
								{i18n.L("每 15 分钟", "Every 15m"), "*/15 * * * *"},
								{i18n.L("每周一 10:00", "Mon 10:00"), "0 10 * * 1"},
							}
							for _, pr := range presets {
								item := pr
								active := strings.TrimSpace(s.NewAutoCron) == item.expr
								if widgets.Pill(c, p, "", item.label, active).Clicked() {
									s.NewAutoCron = item.expr
									s.NewAutoError = ""
								}
							}
						})

						if s.NewAutoSchedTab == "visual" {
							v := parseVisualCron(s.NewAutoCron)
							ui.Column(c).FillWidth().Padding(9, 10).Radius(7).Background(p.BgInput).Border(1, p.Line).Gap(7).Children(func() {
								// Row 1: Frequency
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
									ui.Text(c, i18n.L("频率", "Repeat")).FontSize(11.5).TextColor(p.Tx3).Width(42)
									freqs := []struct{ id, lbl string }{
										{"weekday", i18n.L("工作日", "Weekdays")},
										{"daily", i18n.L("每天", "Daily")},
										{"weekly", i18n.L("每周", "Weekly")},
										{"hourly", i18n.L("每小时", "Hourly")},
										{"interval", i18n.L("间隔分钟", "Interval")},
									}
									for _, fq := range freqs {
										f := fq
										if widgets.Pill(c, p, "", f.lbl, v.freq == f.id).Clicked() {
											v.freq = f.id
											s.NewAutoCron = buildVisualCron(v)
											s.NewAutoError = ""
										}
									}
								})

								// Row 2: Weekday selector (when weekly)
								if v.freq == "weekly" {
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Wrap().Children(func() {
										ui.Text(c, i18n.L("星期", "Day")).FontSize(11.5).TextColor(p.Tx3).Width(42)
										days := []struct {
											d   int
											lbl string
										}{
											{1, i18n.L("周一", "Mon")}, {2, i18n.L("周二", "Tue")}, {3, i18n.L("周三", "Wed")},
											{4, i18n.L("周四", "Thu")}, {5, i18n.L("周五", "Fri")}, {6, i18n.L("周六", "Sat")}, {0, i18n.L("周日", "Sun")},
										}
										for _, dy := range days {
											day := dy
											if widgets.Pill(c, p, "", day.lbl, v.dow == day.d).Clicked() {
												v.dow = day.d
												s.NewAutoCron = buildVisualCron(v)
												s.NewAutoError = ""
											}
										}
									})
								}

								// Row 3: Time / Interval selector
								switch v.freq {
								case "interval":
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Wrap().Children(func() {
										ui.Text(c, i18n.L("间隔", "Every")).FontSize(11.5).TextColor(p.Tx3).Width(42)
										for _, iv := range []int{5, 10, 15, 30} {
											n := iv
											if widgets.Pill(c, p, "", fmt.Sprintf(i18n.L("%d 分钟", "%dm"), n), v.interval == n).Clicked() {
												v.interval = n
												s.NewAutoCron = buildVisualCron(v)
												s.NewAutoError = ""
											}
										}
									})
								case "hourly":
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Wrap().Children(func() {
										ui.Text(c, i18n.L("分钟", "Minute")).FontSize(11.5).TextColor(p.Tx3).Width(42)
										for _, mn := range []int{0, 15, 30, 45} {
											m := mn
											if widgets.Pill(c, p, "", fmt.Sprintf(":%02d", m), v.min == m).Clicked() {
												v.min = m
												s.NewAutoCron = buildVisualCron(v)
												s.NewAutoError = ""
											}
										}
									})
								default:
									ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
										ui.Text(c, i18n.L("时间", "Time")).FontSize(11.5).TextColor(p.Tx3).Width(42)
										// Hour stepper
										if widgets.IconBtn(c, p, "minus", i18n.L("小时 -1", "Hour -1"), 22, p.Tx2, false).Clicked() {
											v.hour = (v.hour + 23) % 24
											s.NewAutoCron = buildVisualCron(v)
										}
										ui.Box(c).Height(22).MinWidth(38).Padding(0, 6).Radius(5).Background(p.BgCard).Border(1, p.Line).Center().Children(func() {
											ui.Text(c, fmt.Sprintf("%02d", v.hour)).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
										})
										if widgets.IconBtn(c, p, "plus", i18n.L("小时 +1", "Hour +1"), 22, p.Tx2, false).Clicked() {
											v.hour = (v.hour + 1) % 24
											s.NewAutoCron = buildVisualCron(v)
										}
										ui.Text(c, ":").Font("monospace").FontSize(12).TextColor(p.Tx3)
										for _, mn := range []int{0, 15, 30, 45} {
											m := mn
											if widgets.Pill(c, p, "", fmt.Sprintf("%02d", m), v.min == m).Clicked() {
												v.min = m
												s.NewAutoCron = buildVisualCron(v)
											}
										}
										ui.Spacer(c)
										widgets.Tag(c, p, s.NewAutoCron, p.Tx2, p.Line, p.BgCard)
									})
								}
							})
						} else {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, "Cron").Font("monospace").FontSize(11.5).TextColor(p.Tx3)
								c.Key("auto-cron-input")
								ui.TextInput(c, &s.NewAutoCron).Placeholder("0 9 * * 1-5").Width(190).Font("monospace").Label("Cron")
								ui.Text(c, i18n.L("分  时  日  月  周", "min hr dom mon dow")).Font("monospace").FontSize(11).TextColor(p.Tx3)
							})
						}

						// Live Verification & Next 3 Trigger Times Banner
						if cronErr == nil && len(runs) > 0 {
							parts := make([]string, 0, len(runs))
							for _, r := range runs {
								parts = append(parts, r.Format("01-02 15:04"))
							}
							ui.Row(c).FillWidth().Padding(7, 10).Radius(7).Background(p.Green.Alpha(0.10)).Border(1, p.Green.Alpha(0.32)).
								AlignItems(ui.Center).Gap(7).Children(func() {
								widgets.Icon(c, "circle-check", 13, p.Green)
								ui.Text(c, i18n.L("接下来 3 次触发：", "Next 3 runs: ")+strings.Join(parts, "  ·  ")).
									Font("monospace").FontSize(11).TextColor(p.Tx).SingleLine().Ellipsis("…")
							})
						} else {
							ui.Row(c).FillWidth().Padding(7, 10).Radius(7).Background(p.Red.Alpha(0.10)).Border(1, p.Red.Alpha(0.35)).
								AlignItems(ui.Center).Gap(7).Children(func() {
								widgets.Icon(c, "triangle-alert", 13, p.Red)
								ui.Text(c, i18n.L("Cron 表达式格式有误，请输入标准 5 位表达式（如 0 9 * * 1-5）", "Invalid 5-field Cron expression (e.g. 0 9 * * 1-5)")).
									FontSize(11.5).TextColor(p.Red)
							})
						}
					})

					// Card 3: Session Policy, Target Project, Execution Environment, Delivery & Model
					ui.Column(c).FillWidth().Padding(10, 13).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "sliders-horizontal", 13.5, p.Accent)
							ui.Text(c, i18n.L("会话策略与运行上下文", "Session Policy & Runtime Context")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
						})

						// Session Policy right at the top of Card 3 so it is immediately visible without scrolling!
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
								ui.Text(c, i18n.L("会话策略", "Session")).FontSize(11.5).TextColor(p.Tx3)
								sessMode := "reuse"
								if s.NewAutoNewSession {
									sessMode = "new"
								}
								nextSess := widgets.Segmented(c, p, sessMode, 25, []widgets.SegItem{
									{ID: "new", Icon: "message-square-plus", Label: i18n.L("每次使用新会话", "New Session Each Run")},
									{ID: "reuse", Icon: "repeat", Label: i18n.L("复用固定会话", "Reuse Single Session")},
								}, false)
								s.NewAutoNewSession = nextSess == "new"
							})
							sessTip := i18n.L("每次触发独立创建新会话线程，上下文干净隔离，适合周期巡检与回归测试",
								"Starts a clean new Agent thread on every run with isolated context")
							if !s.NewAutoNewSession {
								sessTip = i18n.L("多次触发持续在同一个 Agent 会话中续写，保留上次执行结论与上下文",
									"Appends each trigger to the same persistent Agent thread to keep historical context")
							}
							ui.Text(c, sessTip).FontSize(11).TextColor(p.Tx3)
						})

						if len(s.Projects) > 0 {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
								ui.Text(c, i18n.L("目标项目", "Project")).FontSize(11.5).TextColor(p.Tx3)
								for _, pr := range s.Projects {
									proj := pr
									if widgets.Pill(c, p, "folder-git-2", proj.Name, s.NewAutoProject == proj.ID).Clicked() {
										s.NewAutoProject = proj.ID
									}
								}
							})
						}

						ui.Row(c).FillWidth().Gap(12).Wrap().AlignItems(ui.End).Children(func() {
							ui.Column(c).Gap(4).Children(func() {
								ui.Text(c, i18n.L("运行环境", "Environment")).FontSize(11.5).TextColor(p.Tx3)
								if s.NewAutoEnv == "云端" || s.NewAutoEnv == "Cloud" {
									s.NewAutoEnv = "本地"
								}
								s.NewAutoEnv = widgets.Segmented(c, p, s.NewAutoEnv, 25, []widgets.SegItem{
									{ID: "Worktree", Icon: "git-fork", Label: "Worktree"},
									{ID: "本地", Icon: "laptop", Label: i18n.L("本地", "Local")},
								}, false)
							})
							ui.Column(c).Gap(4).Children(func() {
								ui.Text(c, i18n.L("结果投递", "Delivery")).FontSize(11.5).TextColor(p.Tx3)
								s.NewAutoOut = widgets.Segmented(c, p, s.NewAutoOut, 25, []widgets.SegItem{
									{ID: "收件箱", Icon: "inbox", Label: i18n.L("收件箱", "Inbox")},
									{ID: "创建 PR", Icon: "git-pull-request", Label: i18n.L("创建 PR", "PR")},
									{ID: "系统通知", Icon: "bell", Label: i18n.L("通知", "Notify")},
								}, false)
							})
						})

						if s.NewAutoMode == "prompt" {
							prov := s.ProviderByID(s.NewAutoProv)
							if prov == nil {
								prov = s.ProviderByID(s.ActiveProv)
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
								ui.Text(c, i18n.L("执行模型", "Model")).FontSize(11.5).TextColor(p.Tx3)
								if prov != nil {
									ui.Row(c).Height(22).Padding(0, 8, 0, 5).Radius(6).Background(p.BgInput).Border(1, p.Line).
										AlignItems(ui.Center).Gap(5).Children(func() {
										widgets.PvDot(c, prov.Letter, prov.Color, 14)
										ui.Text(c, s.ModelLabel(s.NewAutoProv, s.NewAutoModel)).FontSize(11.5).TextColor(p.Tx).SingleLine()
									})
								}
								for _, pr := range s.Providers {
									if pr.Status != "connected" || len(pr.Models) == 0 {
										continue
									}
									pItem := pr
									active := s.NewAutoProv == pItem.ID
									if widgets.Pill(c, p, "", pItem.Name, active).Clicked() {
										s.NewAutoProv = pItem.ID
										s.NewAutoModel = pItem.Models[0].ID
									}
								}
							})
						}
					})

					if s.NewAutoError != "" {
						ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).
							AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "triangle-alert", 14, p.Red)
							ui.Text(c, s.NewAutoError).FontSize(12).TextColor(p.Red)
						})
					}
				})
			})

			// Sticky Footer (never scrolls out of sight!)
			ui.Row(c).FillWidth().Padding(11, 16).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if editing {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "trash-2", i18n.L("删除任务", "Delete"), "").Clicked() {
						s.DeleteAutomation(s.AutoEditID)
						s.Modal = state.ModalNone
					}
				} else {
					s.NewAutoRunNow = widgets.ToggleSwitch(c, p, s.NewAutoRunNow, i18n.L("创建后立即试运行一次", "Run once immediately after creating"))
					ui.Text(c, i18n.L("创建后立即试运行一次", "Run once after saving")).FontSize(11.5).TextColor(p.Tx2).SingleLine()
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("创建定时任务", "Create Schedule")
				if editing {
					saveLbl = i18n.L("保存修改", "Save Changes")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", saveLbl, "").Clicked() {
					_ = s.SaveAutomationDraft()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

/* ── File Tree Operations Modal (New File / New Folder / Rename) ──────────── */

func fileOpModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	icon, title, ph, okLbl := "file-plus", i18n.L("新建文件", "New File"), i18n.L("例如：service.go 或 UserService.java", "e.g. service.go or UserService.java"), i18n.L("创建", "Create")
	switch s.FileOpKind {
	case "newfolder":
		icon = "folder-plus"
		title = i18n.L("新建目录", "New Directory")
		ph = i18n.L("例如：service 或 com/example/util", "e.g. service or com/example/util")
	case "rename":
		icon = "pencil"
		title = i18n.L("重命名", "Rename")
		ph = i18n.L("输入新名称…", "Enter new name…")
		okLbl = i18n.L("重命名", "Rename")
	}
	closed := widgets.ModalShell(c, p, 460, 0, title, func() {
		ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
				widgets.Icon(c, icon, 15, p.Accent)
				ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.Tx)
				if s.FileOpBaseDir != "" {
					ui.Spacer(c)
					ui.Text(c, s.FileOpBaseDir+"/").Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				}
			})
			in := ui.TextInput(c, &s.FileOpInput).Placeholder(ph).FillWidth().Font("monospace").Label(title)
			if in.Submitted() {
				_ = s.ExecuteFileOp()
			}
			if s.FileOpKind == "newfile" {
				ui.Row(c).Gap(5).Wrap().Children(func() {
					for _, tpl := range []struct{ lbl, ext string }{
						{"Go 文件", ".go"}, {"Java 类", ".java"}, {"TypeScript", ".ts"}, {"Markdown", ".md"}, {"HTTP", ".http"},
					} {
						item := tpl
						if widgets.Pill(c, p, "", item.lbl, false).Clicked() {
							if s.FileOpInput == "" {
								s.FileOpInput = "NewFile" + item.ext
							} else if !strings.HasSuffix(s.FileOpInput, item.ext) {
								s.FileOpInput += item.ext
							}
						}
					}
				})
			}
			if s.FileOpError != "" {
				ui.Text(c, s.FileOpError).FontSize(11.5).TextColor(p.Red)
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "check", okLbl, "⏎").Clicked() {
					_ = s.ExecuteFileOp()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}
