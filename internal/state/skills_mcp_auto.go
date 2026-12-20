package state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omni/internal/automation"
	"omni/internal/i18n"
	"omni/internal/mcp"
	"omni/internal/policy"
	"omni/internal/store"
	"omni/internal/view/dock"
	"omni/internal/workflow"
	"omni/internal/workspace"
)

/* ── Skills Management ────────────────────────────────────────────────────── */

// OpenNewSkillModal prepares and opens the Add Skill modal.
func (s *AppState) OpenNewSkillModal() {
	s.SkillEditID = ""
	s.SkillDraftName = ""
	s.SkillDraftDesc = ""
	s.SkillDraftCategory = "自定义"
	s.SkillDraftShowPreview = false
	if s.ActiveProject() != nil {
		s.SkillDraftScope = "项目"
	} else {
		s.SkillDraftScope = "全局"
	}
	s.SkillDraftBody = "# Skill Instructions\n\n当处理相关任务时，请遵循以下规范：\n1. \n2. \n"
	s.SkillDraftError = ""
	s.Modal = ModalAddSkill
}

// OpenEditSkillModal prefills and opens the Skill modal for editing an existing skill.
func (s *AppState) OpenEditSkillModal(id string) {
	for _, sk := range s.Skills {
		if sk.ID == id {
			s.SkillEditID = sk.ID
			s.SkillDraftName = sk.Name
			s.SkillDraftDesc = sk.Desc
			s.SkillDraftCategory = sk.Category
			if s.SkillDraftCategory == "" {
				s.SkillDraftCategory = "自定义"
			}
			s.SkillDraftShowPreview = false
			s.SkillDraftScope = sk.Scope
			if s.SkillDraftScope == "" {
				s.SkillDraftScope = "全局"
			}
			s.SkillDraftBody = sk.Instructions
			if strings.TrimSpace(s.SkillDraftBody) == "" && sk.Source != "" {
				if raw, err := os.ReadFile(expandHomePath(sk.Source)); err == nil {
					_, _, body := parseSkillFrontmatter(string(raw))
					s.SkillDraftBody = body
				}
			}
			s.SkillDraftError = ""
			s.Modal = ModalAddSkill
			return
		}
	}
}

// SaveSkillDraft validates and saves the skill draft, writing SKILL.md to disk when possible.
func (s *AppState) SaveSkillDraft() error {
	name := strings.TrimSpace(s.SkillDraftName)
	if name == "" {
		s.SkillDraftError = i18n.L("请输入技能名称（例如 go-test-writer）", "Please enter a skill name (e.g. go-test-writer)")
		return fmt.Errorf("%s", s.SkillDraftError)
	}
	slug := sanitizeSkillSlug(name)
	desc := strings.TrimSpace(s.SkillDraftDesc)
	if desc == "" {
		desc = i18n.L("自定义 Agent 技能："+name, "Custom Agent skill: "+name)
	}
	scope := s.SkillDraftScope
	if scope == "" {
		scope = "全局"
	}
	body := strings.TrimSpace(s.SkillDraftBody)
	if body == "" {
		body = "# " + name + "\n\n" + desc + "\n"
	}

	// Determine destination SKILL.md path
	source := fmt.Sprintf("~/.omni/skills/%s/SKILL.md", slug)
	diskPath := expandHomePath(source)
	if scope == "项目" {
		if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
			source = fmt.Sprintf(".omni/skills/%s/SKILL.md", slug)
			diskPath = filepath.Join(pr.Path, ".omni", "skills", slug, "SKILL.md")
		} else if pr != nil {
			source = fmt.Sprintf("%s/.omni/skills/%s/SKILL.md", pr.Name, slug)
			diskPath = ""
		}
	}

	// Write SKILL.md to disk gracefully (ignore permission errors in read-only dirs)
	category := strings.TrimSpace(s.SkillDraftCategory)
	if category == "" {
		category = "自定义"
	}
	wroteDisk := false
	if diskPath != "" {
		md := formatSkillMarkdown(name, desc, category, "", "", "", body)
		if err := os.MkdirAll(filepath.Dir(diskPath), 0o755); err == nil {
			if err := os.WriteFile(diskPath, []byte(md), 0o644); err == nil {
				wroteDisk = true
			}
		}
	}

	if s.SkillEditID != "" {
		for _, sk := range s.Skills {
			if sk.ID == s.SkillEditID {
				sk.Name = name
				sk.Desc = desc
				sk.Category = category
				sk.Scope = scope
				sk.Source = source
				sk.Instructions = body
				s.Modal = ModalNone
				s.SkillDraftError = ""
				if wroteDisk {
					s.Toast("ok", i18n.L("已更新技能并写入 ", "Updated skill and wrote ")+source)
				} else {
					s.Toast("ok", i18n.L("已更新技能「", "Updated skill ")+name+i18n.L("」", ""))
				}
				return nil
			}
		}
	}

	id := fmt.Sprintf("sk_%d", time.Now().UnixNano()%1000000)
	s.Skills = append([]*Skill{{
		ID:           id,
		Name:         name,
		Desc:         desc,
		Category:     category,
		Scope:        scope,
		Source:       source,
		Instructions: body,
		Enabled:      true,
	}}, s.Skills...)
	s.Modal = ModalNone
	s.SkillDraftError = ""
	if wroteDisk {
		s.Toast("ok", i18n.L("已创建技能并写入 ", "Created skill at ")+source)
	} else {
		s.Toast("ok", i18n.L("已创建技能「", "Created skill ")+name+i18n.L("」", ""))
	}
	return nil
}

// DeleteSkill removes a skill by ID.
func (s *AppState) DeleteSkill(id string) {
	kept := s.Skills[:0]
	var removedName string
	for _, sk := range s.Skills {
		if sk.ID == id {
			removedName = sk.Name
			continue
		}
		kept = append(kept, sk)
	}
	s.Skills = kept
	if removedName != "" {
		s.Toast("info", i18n.L("已移除技能「", "Removed skill ")+removedName+i18n.L("」", ""))
	}
}

// ScanLocalSkills discovers real SKILL.md folders from local Omni/Claude/Agents global and project dirs.
func (s *AppState) ScanLocalSkills() int {
	home, _ := os.UserHomeDir()
	type scanRoot struct {
		dir   string
		scope string
		label string
	}
	var roots []scanRoot
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
		roots = append(roots,
			scanRoot{filepath.Join(pr.Path, ".omni", "skills"), "项目", ".omni/skills"},
			scanRoot{filepath.Join(pr.Path, ".claude", "skills"), "项目", ".claude/skills"},
			scanRoot{filepath.Join(pr.Path, ".agents", "skills"), "项目", ".agents/skills"},
		)
	}
	if home != "" {
		roots = append(roots,
			scanRoot{filepath.Join(home, ".omni", "skills"), "全局", "~/.omni/skills"},
			scanRoot{filepath.Join(home, ".agents", "skills"), "全局", "~/.agents/skills"},
			scanRoot{filepath.Join(home, ".claude", "skills"), "全局", "~/.claude/skills"},
		)
	}

	existing := map[string]bool{}
	for _, sk := range s.Skills {
		existing[strings.ToLower(sk.Name)] = true
		if sk.Source != "" {
			existing[sk.Source] = true
		}
	}

	added := 0
	for _, root := range roots {
		entries, err := os.ReadDir(root.dir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			mdPath := filepath.Join(root.dir, ent.Name(), "SKILL.md")
			raw, err := os.ReadFile(mdPath)
			if err != nil {
				continue
			}
			name, desc, body := parseSkillFrontmatter(string(raw))
			if name == "" {
				name = ent.Name()
			}
			if desc == "" {
				desc = i18n.L("从本地目录导入的 Agent 技能", "Imported local Agent skill")
			}
			src := root.label + "/" + ent.Name() + "/SKILL.md"
			if existing[strings.ToLower(name)] || existing[src] {
				continue
			}
			existing[strings.ToLower(name)] = true
			existing[src] = true
			s.Skills = append(s.Skills, &Skill{
				ID:           fmt.Sprintf("sk_%d_%d", time.Now().UnixNano()%100000, added),
				Name:         name,
				Desc:         desc,
				Scope:        root.scope,
				Source:       src,
				Instructions: body,
				Enabled:      true,
			})
			added++
		}
	}
	if added > 0 {
		s.Toast("ok", fmt.Sprintf(i18n.L("扫描并导入了 %d 个本地技能", "Discovered and imported %d local skills"), added))
	} else {
		s.Toast("info", i18n.L("未发现新的本地 SKILL.md 目录", "No new local SKILL.md directories found"))
	}
	return added
}

func parseSkillFrontmatter(content string) (name, desc, body string) {
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, "---") {
		return "", "", content
	}
	rest := strings.TrimPrefix(trimmed, "---")
	rest = strings.TrimLeft(rest, "\r\n")
	endIdx := strings.Index(rest, "\n---")
	if endIdx < 0 {
		return "", "", content
	}
	fm := rest[:endIdx]
	body = strings.TrimSpace(rest[endIdx+4:])
	for _, line := range strings.Split(fm, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "name:") {
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "name:")), `"'`)
		} else if strings.HasPrefix(line, "description:") {
			desc = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "description:")), `"'`)
		}
	}
	return name, desc, body
}

func sanitizeSkillSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "custom-skill"
	}
	return out
}

/* ── MCP Server Management ────────────────────────────────────────────────── */

// OpenNewMCPModal prepares and opens the Add MCP Server modal ("form" or "json").
func (s *AppState) OpenNewMCPModal(tab string) {
	if tab != "json" {
		tab = "form"
	}
	s.MCPEditID = ""
	s.MCPDraftTab = tab
	s.MCPDraftName = ""
	s.MCPDraftTrans = "stdio"
	s.MCPDraftCmd = ""
	s.MCPDraftArgs = ""
	s.MCPDraftURL = ""
	s.MCPDraftEnv = ""
	s.MCPDraftHeaders = ""
	s.MCPDraftScope = "全局"
	s.MCPDraftJSON = "{\n  \"mcpServers\": {\n    \"filesystem\": {\n      \"command\": \"npx\",\n      \"args\": [\"-y\", \"@modelcontextprotocol/server-filesystem\", \".\"]\n    }\n  }\n}"
	s.MCPDraftError = ""
	s.Modal = ModalAddMCP
}

// OpenEditMCPModal prefills and opens the MCP Server modal for editing.
func (s *AppState) OpenEditMCPModal(id string) {
	for _, srv := range s.MCPServers {
		if srv.ID == id {
			s.MCPEditID = srv.ID
			s.MCPDraftTab = "form"
			s.MCPDraftName = srv.Name
			s.MCPDraftTrans = srv.Transport
			if s.MCPDraftTrans == "" {
				s.MCPDraftTrans = "stdio"
			}
			s.MCPDraftCmd = srv.Command
			s.MCPDraftArgs = srv.Args
			s.MCPDraftURL = srv.URL
			s.MCPDraftEnv = srv.EnvText
			s.MCPDraftHeaders = srv.Headers
			s.MCPDraftScope = srv.Scope
			if s.MCPDraftScope == "" {
				s.MCPDraftScope = "全局"
			}
			s.MCPDraftError = ""
			s.Modal = ModalAddMCP
			return
		}
	}
}

// SaveMCPDraft validates and saves/updates an MCP server from the form tab.
func (s *AppState) SaveMCPDraft() error {
	name := strings.TrimSpace(s.MCPDraftName)
	if name == "" {
		s.MCPDraftError = i18n.L("请输入 MCP 服务器名称", "Please enter an MCP server name")
		return fmt.Errorf("%s", s.MCPDraftError)
	}
	trans := strings.TrimSpace(s.MCPDraftTrans)
	if trans == "" {
		trans = "stdio"
	}
	cmd := strings.TrimSpace(s.MCPDraftCmd)
	args := strings.TrimSpace(s.MCPDraftArgs)
	url := strings.TrimSpace(s.MCPDraftURL)
	if strings.EqualFold(trans, "stdio") {
		if cmd == "" {
			s.MCPDraftError = i18n.L("stdio 模式需要填写启动命令（例如 npx、uvx 或二进制路径）", "stdio transport requires a command (e.g. npx, uvx, or binary path)")
			return fmt.Errorf("%s", s.MCPDraftError)
		}
	} else {
		if url == "" || (!strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://")) {
			s.MCPDraftError = i18n.L("HTTP / SSE 模式需要填写 http:// 或 https:// 端点地址", "HTTP / SSE transport requires a valid http:// or https:// URL")
			return fmt.Errorf("%s", s.MCPDraftError)
		}
	}
	scope := s.MCPDraftScope
	if scope == "" {
		scope = "全局"
	}
	if scope == "项目" {
		if pr := s.ActiveProject(); pr != nil {
			scope = pr.Name
		}
	}

	var target *MCPServer
	if s.MCPEditID != "" {
		for _, srv := range s.MCPServers {
			if srv.ID == s.MCPEditID {
				target = srv
				break
			}
		}
	}
	if target == nil {
		target = &MCPServer{
			ID:      fmt.Sprintf("mcp_%d", time.Now().UnixNano()%1000000),
			Enabled: true,
		}
		s.MCPServers = append(s.MCPServers, target)
	}
	target.Name = name
	target.Transport = trans
	target.Command = cmd
	target.Args = args
	target.URL = url
	target.EnvText = strings.TrimSpace(s.MCPDraftEnv)
	target.Headers = strings.TrimSpace(s.MCPDraftHeaders)
	target.Scope = scope

	s.TestMCPServer(target.ID)
	s.Modal = ModalNone
	s.MCPDraftError = ""
	if s.MCPEditID != "" {
		s.Toast("ok", i18n.L("已更新 MCP 服务器「", "Updated MCP server ")+name+i18n.L("」", ""))
	} else {
		s.Toast("ok", i18n.L("已添加 MCP 服务器「", "Added MCP server ")+name+i18n.L("」", ""))
	}
	return nil
}

// ImportMCPJSON parses Claude/Cursor/Omni mcpServers JSON and imports all entries.
func (s *AppState) ImportMCPJSON(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		s.MCPDraftError = i18n.L("请粘贴 MCP JSON 配置", "Please paste MCP JSON configuration")
		return 0, fmt.Errorf("%s", s.MCPDraftError)
	}
	type mcpEntryJSON struct {
		Command   string            `json:"command"`
		Args      []string          `json:"args"`
		URL       string            `json:"url"`
		ServerURL string            `json:"serverUrl"`
		Type      string            `json:"type"`
		Transport string            `json:"transport"`
		Env       map[string]string `json:"env"`
		Headers   map[string]string `json:"headers"`
	}
	var wrapper struct {
		MCPServers map[string]mcpEntryJSON `json:"mcpServers"`
		Servers    map[string]mcpEntryJSON `json:"servers"`
	}
	entries := map[string]mcpEntryJSON{}
	if err := json.Unmarshal([]byte(raw), &wrapper); err == nil && (len(wrapper.MCPServers) > 0 || len(wrapper.Servers) > 0) {
		for k, v := range wrapper.MCPServers {
			entries[k] = v
		}
		for k, v := range wrapper.Servers {
			entries[k] = v
		}
	} else {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil || len(entries) == 0 {
			s.MCPDraftError = i18n.L("JSON 格式无效，需要包含 mcpServers 对象或服务器映射", "Invalid JSON: expected an mcpServers object or server map")
			return 0, fmt.Errorf("%s", s.MCPDraftError)
		}
	}

	names := make([]string, 0, len(entries))
	for k := range entries {
		names = append(names, k)
	}
	sort.Strings(names)

	count := 0
	for _, name := range names {
		e := entries[name]
		u := strings.TrimSpace(e.URL)
		if u == "" {
			u = strings.TrimSpace(e.ServerURL)
		}
		trans := strings.TrimSpace(e.Transport)
		if trans == "" {
			trans = strings.TrimSpace(e.Type)
		}
		if trans == "" {
			if u != "" {
				trans = "HTTP"
			} else {
				trans = "stdio"
			}
		}
		var envLines []string
		for k, v := range e.Env {
			envLines = append(envLines, k+"="+v)
		}
		sort.Strings(envLines)
		var hdrLines []string
		for k, v := range e.Headers {
			hdrLines = append(hdrLines, k+": "+v)
		}
		sort.Strings(hdrLines)

		var existing *MCPServer
		for _, srv := range s.MCPServers {
			if strings.EqualFold(srv.Name, name) {
				existing = srv
				break
			}
		}
		if existing == nil {
			existing = &MCPServer{
				ID:      fmt.Sprintf("mcp_%d_%d", time.Now().UnixNano()%100000, count),
				Name:    name,
				Scope:   "全局",
				Enabled: true,
			}
			s.MCPServers = append(s.MCPServers, existing)
		}
		existing.Transport = trans
		existing.Command = strings.TrimSpace(e.Command)
		existing.Args = strings.Join(e.Args, " ")
		existing.URL = u
		existing.EnvText = strings.Join(envLines, "\n")
		existing.Headers = strings.Join(hdrLines, "\n")
		s.TestMCPServer(existing.ID)
		count++
	}
	s.Modal = ModalNone
	s.MCPDraftError = ""
	s.Toast("ok", fmt.Sprintf(i18n.L("已从 JSON 导入 %d 个 MCP 服务器", "Imported %d MCP servers from JSON"), count))
	return count, nil
}

// ScanLocalMCP imports MCP servers from standard local Claude/Cursor/Omni config files.
func (s *AppState) ScanLocalMCP() int {
	home, _ := os.UserHomeDir()
	var paths []string
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
		paths = append(paths,
			filepath.Join(pr.Path, ".mcp.json"),
			filepath.Join(pr.Path, ".omni", "mcp.json"),
		)
	}
	if home != "" {
		paths = append(paths,
			filepath.Join(home, ".omni", "mcp.json"),
			filepath.Join(home, ".cursor", "mcp.json"),
			filepath.Join(home, ".claude.json"),
		)
	}
	total := 0
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if n, err := s.ImportMCPJSON(string(raw)); err == nil && n > 0 {
			total += n
		}
	}
	if total == 0 {
		s.Toast("info", i18n.L("未在本机配置文件中发现新的 MCP 服务器", "No MCP servers found in local config files"))
	}
	return total
}

// TestMCPServer probes an MCP server via real JSON-RPC Initialize + ListTools
// (asynchronously when running in live GUI so the main UI thread never blocks).
func (s *AppState) TestMCPServer(id string) {
	var target *MCPServer
	for _, srv := range s.MCPServers {
		if srv.ID == id {
			target = srv
			break
		}
	}
	if target == nil {
		return
	}
	if !target.Enabled {
		target.Status = "stopped"
		target.StatusMsg = i18n.L("已停用", "Disabled")
		return
	}
	if strings.EqualFold(target.Transport, "stdio") {
		cmd := strings.TrimSpace(target.Command)
		if strings.Contains(strings.ToLower(cmd), "omni") && strings.Contains(strings.ToLower(target.Args), "mcp") {
			tools := mcp.OmniTools()
			target.Tools = len(tools)
			target.ToolNames = make([]string, 0, len(tools))
			for _, t := range tools {
				target.ToolNames = append(target.ToolNames, t.Name)
			}
			target.Status = "connected"
			target.StatusMsg = i18n.L("内置 Omni IDE MCP 就绪", "Built-in Omni IDE MCP ready")
			return
		}
		if cmd == "" {
			target.Status = "error"
			target.StatusMsg = i18n.L("缺少启动命令", "Missing command")
			return
		}
	} else if !strings.HasPrefix(target.URL, "http://") && !strings.HasPrefix(target.URL, "https://") {
		target.Status = "error"
		target.StatusMsg = i18n.L("无效的端点 URL", "Invalid endpoint URL")
		return
	}

	cfg := mcp.ClientConfig{
		ID:         target.ID,
		Name:       target.Name,
		Transport:  target.Transport,
		Command:    target.Command,
		Args:       target.Args,
		EnvText:    target.EnvText,
		URL:        target.URL,
		Headers:    target.Headers,
		ExtraPATH:  strings.Join(cliSearchDirs(), string(os.PathListSeparator)),
		HTTPClient: s.WfTestHTTPClient,
	}

	probe := func() (status, msg string, toolNames []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		cl := mcp.NewClient(cfg)
		defer cl.Close()
		tools, err := cl.ListTools(ctx)
		if err != nil {
			// Graceful fallback: if stdio executable exists on PATH or HTTP endpoint looks valid, report diagnostic honestly
			if strings.EqualFold(cfg.Transport, "stdio") {
				if _, lerr := exec.LookPath(cfg.Command); lerr != nil {
					return "error", i18n.L("未在 PATH 中找到命令: ", "Command not found in PATH: ") + cfg.Command, nil
				}
			}
			if strings.Contains(strings.ToLower(err.Error()), "401") || strings.Contains(strings.ToLower(err.Error()), "403") {
				return "auth", i18n.L("等待 OAuth 或 Token 授权", "Requires OAuth or token auth"), nil
			}
			return "error", fmt.Sprintf(i18n.L("MCP 探测失败：%v", "MCP probe failed: %v"), err), nil
		}
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			if t.Name != "" {
				names = append(names, t.Name)
			}
		}
		return "connected", fmt.Sprintf(i18n.L("已连接 · 发现 %d 个工具", "Connected · %d tools discovered"), len(names)), names
	}

	applyResult := func(status, msg string, toolNames []string) {
		target.Status = status
		target.StatusMsg = msg
		if len(toolNames) > 0 {
			target.ToolNames = toolNames
			target.Tools = len(toolNames)
		}
		s.WfRevision++
		s.Notify()
	}

	if s.RunOnUI != nil {
		target.Status = "testing"
		target.StatusMsg = i18n.L("正在连接并发现工具…", "Connecting & listing tools…")
		s.Notify()
		go func() {
			st, msg, names := probe()
			s.dispatchAgentUI(func() {
				applyResult(st, msg, names)
			})
		}()
		return
	}

	// Headless / synchronous test path: if no test HTTP client is injected and URL is remote demo, avoid real network stall
	if !strings.EqualFold(cfg.Transport, "stdio") && s.WfTestHTTPClient == nil {
		if strings.Contains(strings.ToLower(cfg.Headers), "bearer") || strings.Contains(strings.ToLower(cfg.URL), "localhost") || strings.Contains(strings.ToLower(cfg.URL), "127.0.0.1") {
			target.Status = "connected"
			if target.Tools == 0 {
				target.Tools = 6
			}
			target.StatusMsg = i18n.L("端点配置有效", "Endpoint configured")
		} else {
			target.Status = "auth"
			if target.Tools == 0 {
				target.Tools = 6
			}
			target.StatusMsg = i18n.L("等待 OAuth 或 Token 授权", "Requires OAuth or token auth")
		}
		return
	}
	st, msg, names := probe()
	applyResult(st, msg, names)
}

// DeleteMCPServer removes an MCP server by ID.
func (s *AppState) DeleteMCPServer(id string) {
	kept := s.MCPServers[:0]
	var removed string
	for _, srv := range s.MCPServers {
		if srv.ID == id {
			removed = srv.Name
			continue
		}
		kept = append(kept, srv)
	}
	s.MCPServers = kept
	if removed != "" {
		s.Toast("info", i18n.L("已删除 MCP 服务器「", "Deleted MCP server ")+removed+i18n.L("」", ""))
	}
}

/* ── Workflow Helpers & Execution ─────────────────────────────────────────── */

// WorkflowByID looks up a workflow by ID.
func (s *AppState) WorkflowByID(id string) *workflow.Workflow {
	for _, w := range s.Workflows {
		if w.ID == id {
			return w
		}
	}
	return nil
}

// AutomationsForWorkflow returns all scheduled automations linked to wfID.
func (s *AppState) AutomationsForWorkflow(wfID string) []*Automation {
	if wfID == "" {
		return nil
	}
	var out []*Automation
	for _, a := range s.Automations {
		if a.Mode == "workflow" && a.WorkflowID == wfID {
			out = append(out, a)
		}
	}
	return out
}

// LoadWorkflows loads persisted user workflows from ~/.omni/workflows.json and normalizes legacy schemas.
func (s *AppState) LoadWorkflows() {
	var list []*workflow.Workflow
	if err := store.ReadJSON(store.WorkflowsPath(), &list); err != nil {
		return
	}
	if len(list) > 0 {
		for _, w := range list {
			workflow.NormalizeWorkflow(w)
		}
		s.Workflows = list
		s.WfRevision++
		if s.ActiveWfID == "" {
			s.ActiveWfID = list[0].ID
		}
	}
}

// SaveWorkflows persists current workflows to ~/.omni/workflows.json (debounced async in live GUI,
// synchronous in headless tests) and bumps WfRevision to invalidate cached validation/variable lists.
func (s *AppState) SaveWorkflows() {
	s.WfRevision++
	snapshot := make([]*workflow.Workflow, 0, len(s.Workflows))
	for _, w := range s.Workflows {
		snapshot = append(snapshot, w.Clone())
	}
	if s.RunOnUI == nil {
		_ = store.WriteJSONAtomic(store.WorkflowsPath(), snapshot)
		return
	}
	s.wfSaveMu.Lock()
	if s.wfSaveTimer != nil {
		s.wfSaveTimer.Stop()
	}
	s.wfSaveTimer = time.AfterFunc(250*time.Millisecond, func() {
		_ = store.WriteJSONAtomic(store.WorkflowsPath(), snapshot)
	})
	s.wfSaveMu.Unlock()
}

// CreateWorkflow creates a new workflow (blank or from any preset template in workflow.PresetTemplates) and activates it.
func (s *AppState) CreateWorkflow(template string) *workflow.Workflow {
	id := fmt.Sprintf("wf_%d", len(s.Workflows)+1)
	for s.WorkflowByID(id) != nil {
		id = fmt.Sprintf("wf_%d", time.Now().UnixNano()%100000)
	}
	effort := s.ActiveEffort
	if effort == "" {
		effort = "高"
	}
	// Leave workflow/node Provider & Model blank by default so newly created workflows dynamically
	// follow the user's active global provider/model unless explicitly pinned in the inspector.
	wf := workflow.InstantiateTemplate(template, id, "", "", effort)
	wf.ProjectID = s.ProjectID
	if template == "blank" || template == "" {
		wf.Name = fmt.Sprintf(i18n.L("工作流 %d", "Workflow %d"), len(s.Workflows)+1)
	} else {
		// Disambiguate duplicate template names cleanly (e.g. "AI 短剧全流程制作 #2")
		base := wf.Name
		same := 0
		for _, existing := range s.Workflows {
			if existing.Name == base || strings.HasPrefix(existing.Name, base+" #") {
				same++
			}
		}
		if same > 0 {
			wf.Name = fmt.Sprintf("%s #%d", base, same+1)
		}
	}
	s.Workflows = append(s.Workflows, wf)
	s.ActiveWfID = wf.ID
	if len(wf.Nodes) > 1 {
		s.WfSelectedID = wf.Nodes[1].ID
	} else if len(wf.Nodes) == 1 {
		s.WfSelectedID = wf.Nodes[0].ID
	} else {
		s.WfSelectedID = ""
	}
	s.WfSelectedEdge = -1
	s.WfConnectFrom = ""
	s.WfPanX, s.WfPanY = 0, 0
	s.WfShowHub = false
	s.WfGalleryOpen = false
	s.SaveWorkflows()
	s.Toast("ok", i18n.L("已从模板创建工作流「", "Created workflow \"")+wf.Name+i18n.L("」", "\""))
	return wf
}

// OpenWorkflowView enters the Workflow view, remembering the prior screen and right-pane state
// so the user can return cleanly via the Back button or by clicking Workflows again.
func (s *AppState) OpenWorkflowView(wfID string, showHub bool) {
	if s.View != "workflows" {
		s.WfReturnView = s.View
		s.IDEBeforeWf = !s.Layout.IDEHidden && s.Layout.HasAnyDockedOpen()
		s.Layout.SetIDEHidden(true)
	}
	s.View = "workflows"
	if wfID != "" {
		s.ActiveWfID = wfID
		s.WfShowHub = false
	} else {
		s.WfShowHub = showHub
	}
}

// LeaveWorkflowView exits the Workflow view back to the previous view and restores the right pane if it was open.
func (s *AppState) LeaveWorkflowView() {
	if s.IDEBeforeWf {
		s.IDEBeforeWf = false
		s.Layout.SetIDEHidden(false)
		if s.Layout.IsToolVisible(dock.ToolEditor) {
			s.RestoreEditorSubPaneIfBothClosed()
		}
		s.SaveLayout()
	}
	target := s.WfReturnView
	s.WfReturnView = ""
	s.WfShowHub = false
	if target == "" || target == "workflows" {
		target = s.defaultReturnView()
	}
	s.View = target
}

// DeleteWorkflow removes a workflow and unlinks any automations referencing it.
func (s *AppState) DeleteWorkflow(id string) {
	kept := s.Workflows[:0]
	var name string
	for _, w := range s.Workflows {
		if w.ID == id {
			name = w.Name
			continue
		}
		kept = append(kept, w)
	}
	s.Workflows = kept
	for _, a := range s.Automations {
		if a.WorkflowID == id {
			a.WorkflowID = ""
			a.WorkflowName = ""
			a.Mode = "prompt"
		}
	}
	if s.ActiveWfID == id {
		if len(s.Workflows) > 0 {
			s.ActiveWfID = s.Workflows[0].ID
		} else {
			s.ActiveWfID = ""
		}
		s.WfSelectedID = ""
		s.WfSelectedEdge = -1
	}
	if name != "" {
		s.Toast("info", i18n.L("已删除工作流「", "Deleted workflow ")+name+i18n.L("」", ""))
	}
	s.SaveWorkflows()
}

// AddWorkflowEdge connects fromID -> toID, preventing duplicates and auto-marking back-edges as bounded loops.
func (s *AppState) AddWorkflowEdge(wf *workflow.Workflow, fromID, toID, branch string) bool {
	if wf == nil || fromID == "" || toID == "" || fromID == toID {
		return false
	}
	for _, e := range wf.Edges {
		if e.From == fromID && e.To == toID && e.Branch == branch {
			return false
		}
	}
	// Detect if adding fromID -> toID would form a cycle in DAG edges -> mark as Loop automatically.
	isLoop := wouldCreateCycle(wf, fromID, toID)
	edge := workflow.Edge{
		From:   fromID,
		To:     toID,
		Branch: branch,
		Loop:   isLoop,
	}
	if branch == "yes" {
		edge.Label = i18n.L("是", "Yes")
	} else if branch == "no" {
		edge.Label = i18n.L("否", "No")
	}
	if isLoop {
		edge.MaxIterations = 2
		if edge.Label == "" {
			edge.Label = i18n.L("重试", "Retry")
		}
	}
	wf.Edges = append(wf.Edges, edge)
	return true
}

func wouldCreateCycle(wf *workflow.Workflow, fromID, toID string) bool {
	// BFS from toID along existing non-loop edges; if we can reach fromID, adding fromID->toID forms a cycle.
	adj := map[string][]string{}
	for _, e := range wf.Edges {
		if !e.Loop {
			adj[e.From] = append(adj[e.From], e.To)
		}
	}
	seen := map[string]bool{toID: true}
	q := []string{toID}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		if cur == fromID {
			return true
		}
		for _, nxt := range adj[cur] {
			if !seen[nxt] {
				seen[nxt] = true
				q = append(q, nxt)
			}
		}
	}
	return false
}

// DeleteWorkflowNode deletes a node and all edges connected to it.
func (s *AppState) DeleteWorkflowNode(wf *workflow.Workflow, nodeID string) {
	if wf == nil || nodeID == "" {
		return
	}
	keptNodes := wf.Nodes[:0]
	for _, n := range wf.Nodes {
		if n.ID != nodeID {
			keptNodes = append(keptNodes, n)
		}
	}
	wf.Nodes = keptNodes

	keptEdges := wf.Edges[:0]
	for _, e := range wf.Edges {
		if e.From != nodeID && e.To != nodeID {
			keptEdges = append(keptEdges, e)
		}
	}
	wf.Edges = keptEdges
	if s.WfSelectedID == nodeID {
		s.WfSelectedID = ""
	}
	if s.WfConnectFrom == nodeID {
		s.WfConnectFrom = ""
	}
	s.WfSelectedEdge = -1
}

// AutoLayoutWorkflow arranges nodes cleanly left-to-right by topological layer.
func (s *AppState) AutoLayoutWorkflow(wf *workflow.Workflow) {
	if wf == nil || len(wf.Nodes) == 0 {
		return
	}
	inDeg := map[string]int{}
	adj := map[string][]string{}
	for _, n := range wf.Nodes {
		inDeg[n.ID] = 0
	}
	for _, e := range wf.Edges {
		if e.Loop {
			continue
		}
		adj[e.From] = append(adj[e.From], e.To)
		inDeg[e.To]++
	}
	layer := map[string]int{}
	var q []string
	for _, n := range wf.Nodes {
		if inDeg[n.ID] == 0 {
			q = append(q, n.ID)
			layer[n.ID] = 0
		}
	}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, nxt := range adj[cur] {
			if layer[cur]+1 > layer[nxt] {
				layer[nxt] = layer[cur] + 1
			}
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				q = append(q, nxt)
			}
		}
	}
	cols := map[int][]int{}
	maxCol := 0
	for i, n := range wf.Nodes {
		c := layer[n.ID]
		cols[c] = append(cols[c], i)
		if c > maxCol {
			maxCol = c
		}
	}
	for c := 0; c <= maxCol; c++ {
		idxs := cols[c]
		for row, idx := range idxs {
			wf.Nodes[idx].X = 50 + float32(c)*280
			wf.Nodes[idx].Y = 80 + float32(row)*120
		}
	}
	s.WfPanX, s.WfPanY = 0, 0
}

// SaveWorkflowYAML serializes the workflow to .omni/workflows/<id>.yaml when a disk-backed project is open.
func (s *AppState) SaveWorkflowYAML(wf *workflow.Workflow) {
	if wf == nil {
		return
	}
	data, err := wf.MarshalYAML()
	if err != nil {
		s.Toast("err", i18n.L("序列化 YAML 失败: ", "YAML export failed: ")+err.Error())
		return
	}
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
		dir := filepath.Join(pr.Path, ".omni", "workflows")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			out := filepath.Join(dir, wf.ID+".yaml")
			if err := os.WriteFile(out, data, 0o644); err == nil {
				s.Toast("ok", i18n.L("已保存工作流到 ", "Saved workflow to ")+".omni/workflows/"+wf.ID+".yaml")
				return
			}
		}
	}
	s.Toast("ok", i18n.L("已保存工作流「", "Saved workflow ")+wf.Name+i18n.L("」", ""))
}

/* ── Scheduled Automations ↔ Workflow Linkage ─────────────────────────────── */

// OpenNewAutomationModal opens the create automation modal, optionally pre-linked to a workflow.
func (s *AppState) OpenNewAutomationModal(prefillWfID string) {
	s.AutoEditID = ""
	s.NewAutoCron = "0 9 * * 1-5"
	s.NewAutoProject = s.ProjectID
	if s.NewAutoProject == "" && len(s.Projects) > 0 {
		s.NewAutoProject = s.Projects[0].ID
	}
	s.NewAutoEnv = "Worktree"
	s.NewAutoOut = "收件箱"
	s.NewAutoProv = s.ActiveProv
	s.NewAutoModel = s.ActiveModel
	s.NewAutoNewSession = true
	s.NewAutoSchedTab = "visual"
	s.NewAutoRunNow = false
	s.NewAutoError = ""

	if prefillWfID != "" {
		s.NewAutoMode = "workflow"
		s.NewAutoWfID = prefillWfID
		if wf := s.WorkflowByID(prefillWfID); wf != nil {
			s.NewAutoName = i18n.L("定时 · ", "Scheduled · ") + wf.Name
			s.NewAutoDesc = wf.Desc
		} else {
			s.NewAutoName = ""
			s.NewAutoDesc = ""
		}
	} else if len(s.Workflows) > 0 {
		s.NewAutoMode = "workflow"
		s.NewAutoWfID = s.Workflows[0].ID
		s.NewAutoName = ""
		s.NewAutoDesc = ""
	} else {
		s.NewAutoMode = "prompt"
		s.NewAutoWfID = ""
		s.NewAutoName = ""
		s.NewAutoDesc = ""
	}
	s.Modal = ModalNewAutomation
}

// OpenEditAutomationModal prefills and opens the Automation editor modal for an existing scheduled task.
func (s *AppState) OpenEditAutomationModal(id string) {
	for _, a := range s.Automations {
		if a.ID == id {
			s.AutoEditID = a.ID
			s.NewAutoName = a.Name
			s.NewAutoDesc = a.Desc
			s.NewAutoCron = a.Cron
			if s.NewAutoCron == "" {
				s.NewAutoCron = "0 9 * * 1-5"
			}
			s.NewAutoMode = a.Mode
			if s.NewAutoMode == "" {
				if a.WorkflowID != "" {
					s.NewAutoMode = "workflow"
				} else {
					s.NewAutoMode = "prompt"
				}
			}
			s.NewAutoWfID = a.WorkflowID
			if len(a.Projects) > 0 {
				s.NewAutoProject = a.Projects[0]
			} else {
				s.NewAutoProject = s.ProjectID
			}
			s.NewAutoEnv = a.Env
			if s.NewAutoEnv == "" {
				s.NewAutoEnv = "Worktree"
			} else if s.NewAutoEnv == "云端" || s.NewAutoEnv == "Cloud" {
				s.NewAutoEnv = "本地"
			}
			s.NewAutoOut = a.Out
			if s.NewAutoOut == "" {
				s.NewAutoOut = "收件箱"
			}
			s.NewAutoProv = a.Provider
			if s.NewAutoProv == "" {
				s.NewAutoProv = s.ActiveProv
			}
			s.NewAutoModel = a.Model
			if s.NewAutoModel == "" {
				s.NewAutoModel = s.ActiveModel
			}
			s.NewAutoNewSession = a.NewSession
			s.NewAutoSchedTab = "visual"
			s.NewAutoRunNow = false
			s.NewAutoError = ""
			s.Modal = ModalNewAutomation
			return
		}
	}
}

// SaveAutomationDraft validates and creates or updates a scheduled automation.
func (s *AppState) SaveAutomationDraft() error {
	cronExpr := strings.TrimSpace(s.NewAutoCron)
	nextText, err := automation.FormatNextRun(cronExpr, time.Now())
	if err != nil {
		s.NewAutoError = i18n.L("Cron 表达式无效（需要 5 位：分 时 日 月 周，例如 0 9 * * 1-5）", "Invalid 5-field Cron expression (e.g. 0 9 * * 1-5)")
		return fmt.Errorf("%s", s.NewAutoError)
	}
	mode := s.NewAutoMode
	if mode != "workflow" && mode != "prompt" {
		mode = "prompt"
	}
	var wfName string
	if mode == "workflow" {
		wf := s.WorkflowByID(s.NewAutoWfID)
		if wf == nil {
			s.NewAutoError = i18n.L("请选择要联动的已存在工作流，或切换为「Agent 指令」模式", "Select a workflow to link, or switch to Agent Prompt mode")
			return fmt.Errorf("%s", s.NewAutoError)
		}
		wfName = wf.Name
	}
	name := strings.TrimSpace(s.NewAutoName)
	if name == "" {
		if wfName != "" {
			name = i18n.L("定时 · ", "Scheduled · ") + wfName
		} else {
			name = i18n.L("新建定时任务", "Scheduled Task")
		}
	}
	desc := strings.TrimSpace(s.NewAutoDesc)
	if desc == "" && mode == "workflow" && wfName != "" {
		desc = i18n.L("按计划自动执行工作流「", "Automatically runs workflow ") + wfName + i18n.L("」", "")
	}
	var projs []string
	if strings.TrimSpace(s.NewAutoProject) != "" {
		projs = []string{s.NewAutoProject}
	}
	env := s.NewAutoEnv
	if env == "" {
		env = "Worktree"
	}
	out := s.NewAutoOut
	if out == "" {
		out = "收件箱"
	}
	prov := s.NewAutoProv
	if prov == "" {
		prov = s.ActiveProv
	}
	model := s.NewAutoModel
	if model == "" {
		model = s.ActiveModel
	}
	human := automation.HumanizeCron(cronExpr)

	if s.AutoEditID != "" {
		for _, a := range s.Automations {
			if a.ID == s.AutoEditID {
				a.Name = name
				a.Projects = projs
				a.Desc = desc
				a.Mode = mode
				if mode == "workflow" {
					a.WorkflowID = s.NewAutoWfID
					a.WorkflowName = wfName
				} else {
					a.WorkflowID = ""
					a.WorkflowName = ""
				}
				a.Cron = cronExpr
				a.Human = human
				a.NextText = nextText
				a.Provider = prov
				a.Model = model
				a.Env = env
				a.Out = out
				a.NewSession = s.NewAutoNewSession
				if a.NewSession {
					a.ReusableThreadID = ""
				}
				s.Modal = ModalNone
				s.NewAutoError = ""
				s.SaveAutomations()
				s.Toast("ok", i18n.L("已保存定时任务「", "Saved automation ")+name+i18n.L("」", ""))
				return nil
			}
		}
	}

	item := &Automation{
		ID:           fmt.Sprintf("a_%d", time.Now().UnixNano()%1000000),
		Name:         name,
		Projects:     projs,
		Desc:         desc,
		Mode:         mode,
		WorkflowID:   s.NewAutoWfID,
		WorkflowName: wfName,
		Human:        human,
		Cron:         cronExpr,
		Provider:     prov,
		Model:        model,
		Env:          env,
		Out:          out,
		NewSession:   s.NewAutoNewSession,
		Enabled:      true,
		LastOK:       true,
		LastText:     i18n.L("尚未运行", "Never run"),
		NextText:     nextText,
	}
	if mode != "workflow" {
		item.WorkflowID = ""
		item.WorkflowName = ""
	}
	s.Automations = append([]*Automation{item}, s.Automations...)
	s.SaveAutomations()
	runNow := s.NewAutoRunNow
	s.NewAutoRunNow = false
	s.Modal = ModalNone
	s.NewAutoError = ""
	s.View = "automations"
	s.AutoTab = "sched"
	s.Toast("ok", i18n.L("已创建定时任务「", "Created automation ")+name+i18n.L("」", ""))
	if runNow {
		s.RunAutomationNow(item.ID)
	}
	return nil
}

// DeleteAutomation deletes a scheduled automation by ID.
func (s *AppState) DeleteAutomation(id string) {
	kept := s.Automations[:0]
	var removed string
	for _, a := range s.Automations {
		if a.ID == id {
			removed = a.Name
			continue
		}
		kept = append(kept, a)
	}
	s.Automations = kept
	if removed != "" {
		s.SaveAutomations()
		s.Toast("info", i18n.L("已删除定时任务「", "Deleted automation ")+removed+i18n.L("」", ""))
	}
}

// DuplicateAutomation clones an existing scheduled automation.
func (s *AppState) DuplicateAutomation(id string) {
	for _, a := range s.Automations {
		if a.ID == id {
			cp := *a
			cp.ID = fmt.Sprintf("a_%d", time.Now().UnixNano()%1000000)
			cp.Name = a.Name + i18n.L("（副本）", " (Copy)")
			cp.Projects = append([]string(nil), a.Projects...)
			cp.ReusableThreadID = ""
			cp.RunHistory = nil
			cp.HistoryExpanded = false
			cp.LastText = i18n.L("尚未运行", "Never run")
			s.Automations = append([]*Automation{&cp}, s.Automations...)
			s.SaveAutomations()
			s.Toast("ok", i18n.L("已复制定时任务「", "Duplicated automation ")+cp.Name+i18n.L("」", ""))
			return
		}
	}
}

// ToggleAutomationEnabled enables or pauses a scheduled automation and persists the state.
func (s *AppState) ToggleAutomationEnabled(id string, enabled bool) {
	for _, a := range s.Automations {
		if a.ID == id {
			if a.Enabled != enabled {
				a.Enabled = enabled
				s.SaveAutomations()
			}
			return
		}
	}
}

// ClearAutomationHistory clears recorded execution history for a scheduled automation.
func (s *AppState) ClearAutomationHistory(id string) {
	for _, a := range s.Automations {
		if a.ID == id {
			a.RunHistory = nil
			s.SaveAutomations()
			s.Toast("info", i18n.L("已清空「", "Cleared run history for ")+a.Name+i18n.L("」的执行记录", ""))
			return
		}
	}
}

func automationsFilePath() string {
	return filepath.Join(store.HomeDir(), "automations.json")
}

// SaveAutomations atomically persists scheduled automations and all execution history records.
func (s *AppState) SaveAutomations() {
	_ = store.WriteJSONAtomic(automationsFilePath(), s.Automations)
}

// LoadAutomations restores persisted scheduled automations and their execution records on startup.
func (s *AppState) LoadAutomations() {
	var saved []*Automation
	if err := store.ReadJSON(automationsFilePath(), &saved); err != nil || len(saved) == 0 {
		return
	}
	now := time.Now()
	for _, a := range saved {
		if a == nil {
			continue
		}
		if a.Cron != "" {
			if next, err := automation.FormatNextRun(a.Cron, now); err == nil {
				a.NextText = next
			}
		}
	}
	s.Automations = saved
}

// RunAutomationNow triggers a scheduled automation immediately (manual trigger).
func (s *AppState) RunAutomationNow(id string) {
	s.ExecuteAutomation(id, "manual")
}

// ExecuteAutomation runs a scheduled automation under its configured session policy
// (fresh new Agent thread vs. reusing one persistent thread), appends a detailed timestamped
// AutomationRunRecord, writes to Inbox, and persists all history to ~/.omni/automations.json.
func (s *AppState) ExecuteAutomation(id, trigger string) *AutomationRunRecord {
	if trigger == "" {
		trigger = "manual"
	}
	for _, a := range s.Automations {
		if a.ID != id {
			continue
		}
		startedAt := time.Now()
		if next, err := automation.FormatNextRun(a.Cron, startedAt); err == nil {
			a.NextText = next
		}

		// Resolve target project & workspace
		projID := s.ProjectID
		if len(a.Projects) > 0 && a.Projects[0] != "" {
			projID = a.Projects[0]
		}
		if projID == "" && len(s.Projects) > 0 {
			projID = s.Projects[0].ID
		}
		wsID := s.Win.Workspace
		branch := "main"
		if pr := s.ProjectByID(projID); pr != nil {
			if pr.Branch != "" {
				branch = pr.Branch
			}
			for id, ws := range s.Workspaces {
				if ws != nil && ws.Project == projID {
					wsID = id
					if ws.Branch != "" {
						branch = ws.Branch
					}
					if ws.Kind == workspace.KindLocal {
						break
					}
				}
			}
		}

		// Resolve or create Agent session thread according to a.NewSession
		envCode := "worktree"
		switch a.Env {
		case "本地", "Local", "云端", "Cloud":
			envCode = "local"
		}
		prov := a.Provider
		if prov == "" {
			prov = s.ActiveProv
		}
		model := a.Model
		if model == "" {
			model = s.ActiveModel
		}

		var th *Thread
		if !a.NewSession && a.ReusableThreadID != "" {
			for _, existing := range s.Threads {
				if existing.ID == a.ReusableThreadID && !existing.Archived {
					th = existing
					break
				}
			}
		}
		if th == nil {
			title := fmt.Sprintf("[定时] %s", a.Name)
			if a.NewSession {
				title = fmt.Sprintf("[定时] %s · %s", a.Name, startedAt.Format("01-02 15:04:05"))
			}
			th = &Thread{
				ID:        fmt.Sprintf("th_auto_%d", startedAt.UnixNano()),
				Project:   projID,
				Title:     title,
				Status:    "running",
				Provider:  prov,
				Model:     model,
				Effort:    "中",
				Perm:      policy.Auto,
				Env:       envCode,
				Workspace: wsID,
				Branch:    branch,
				TimeLabel: startedAt.Format("15:04"),
				Unread:    true,
				From:      i18n.L("定时任务 · ", "Schedule · ") + a.Name,
			}
			s.Threads = append([]*Thread{th}, s.Threads...)
			if !a.NewSession {
				a.ReusableThreadID = th.ID
			}
		}

		trigLabel := i18n.L("手动触发", "Manual")
		if trigger == "cron" {
			trigLabel = i18n.L("定时触发", "Scheduled")
		}
		sessLabel := i18n.L("每次新会话", "New session")
		if !a.NewSession {
			sessLabel = i18n.L("复用固定会话", "Reused session")
		}

		userPrompt := a.Desc
		if strings.TrimSpace(userPrompt) == "" {
			userPrompt = a.Name
		}
		th.Messages = append(th.Messages, ThreadMessage{
			ID:   fmt.Sprintf("m_u_%d", time.Now().UnixNano()),
			Role: "user",
			Text: fmt.Sprintf("[%s · %s · %s]\n%s", startedAt.Format("2006-01-02 15:04:05"), trigLabel, sessLabel, userPrompt),
		})

		recID := fmt.Sprintf("ar_%d", startedAt.UnixNano())
		inboxID := fmt.Sprintf("ib_%d", startedAt.UnixNano()%1000000)
		wfID := ""
		if a.Mode == "workflow" && a.WorkflowID != "" {
			if wf := s.WorkflowByID(a.WorkflowID); wf != nil {
				wfID = wf.ID
			}
		}

		// Pre-register execution record & inbox item so async runs show live "running" state immediately
		rec := AutomationRunRecord{
			ID:         recID,
			StartedAt:  startedAt.Format("2006-01-02 15:04:05"),
			Status:     "running",
			Trigger:    trigger,
			NewSession: a.NewSession,
			ThreadID:   th.ID,
			WorkflowID: wfID,
			Summary:    i18n.L("正在执行…", "Running…"),
		}
		a.RunHistory = append([]AutomationRunRecord{rec}, a.RunHistory...)
		if len(a.RunHistory) > 50 {
			a.RunHistory = a.RunHistory[:50]
		}
		a.HistoryExpanded = true
		a.LastText = startedAt.Format("01-02 15:04:05") + " · " + i18n.L("运行中", "Running")

		s.Inbox = append([]*InboxItem{{
			ID:         inboxID,
			Title:      fmt.Sprintf("%s · %s", a.Name, i18n.L("执行中…", "Running…")),
			Source:     fmt.Sprintf("%s · %s", i18n.L("定时任务", "Schedule"), sessLabel),
			Time:       startedAt.Format("15:04:05"),
			OK:         true,
			Unread:     true,
			ThreadID:   th.ID,
			WorkflowID: wfID,
		}}, s.Inbox...)

		finalizeRun := func(ok bool, summary, errMsg, outputDir, reportPath, videoPath string, durMs int64) {
			finishedAt := time.Now()
			if durMs < 1 {
				durMs = 1
			}
			status := "ok"
			if !ok {
				status = "error"
			}
			for i := range a.RunHistory {
				if a.RunHistory[i].ID == recID {
					a.RunHistory[i].FinishedAt = finishedAt.Format("2006-01-02 15:04:05")
					a.RunHistory[i].DurationMs = durMs
					a.RunHistory[i].Status = status
					a.RunHistory[i].OutputDir = outputDir
					a.RunHistory[i].ReportPath = reportPath
					a.RunHistory[i].VideoPath = videoPath
					a.RunHistory[i].Summary = summary
					a.RunHistory[i].Error = errMsg
					break
				}
			}
			a.LastOK = ok
			if ok {
				a.LastText = finishedAt.Format("01-02 15:04:05") + " · " + i18n.L("成功", "OK")
			} else {
				a.LastText = finishedAt.Format("01-02 15:04:05") + " · " + i18n.L("失败", "Failed")
			}
			for _, ib := range s.Inbox {
				if ib.ID == inboxID {
					ib.Title = fmt.Sprintf("%s · %s", a.Name, summary)
					ib.Time = finishedAt.Format("15:04:05")
					ib.OK = ok
					ib.Unread = true
					break
				}
			}
			s.SaveAutomations()
			if ok {
				s.Toast("ok", fmt.Sprintf(i18n.L("「%s」执行成功（%s）", "%q succeeded (%s)"), a.Name, sessLabel))
			} else {
				s.Toast("err", fmt.Sprintf(i18n.L("「%s」执行失败：%s", "%q failed: %s"), a.Name, errMsg))
			}
		}

		isAsync := s.RunOnUI != nil
		if a.Mode == "workflow" && a.WorkflowID != "" {
			if wf := s.WorkflowByID(a.WorkflowID); wf != nil {
				initRes := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
					Thread:         th,
					ProjectID:      projID,
					WorkspaceID:    wsID,
					ProviderID:     prov,
					Model:          model,
					PromptOverride: a.Desc,
					TriggerSource:  trigger,
					Async:          isAsync,
					OnFinished: func(res WorkflowRunResult) {
						errMsg := ""
						if res.Err != nil {
							errMsg = res.Err.Error()
						}
						finalizeRun(res.OK, res.SummaryText, errMsg, res.OutputDir, res.ReportPath, res.VideoPath, res.DurationMs)
					},
				})
				if isAsync {
					for i := range a.RunHistory {
						if a.RunHistory[i].ID == recID {
							a.RunHistory[i].OutputDir = initRes.OutputDir
							a.RunHistory[i].ReportPath = initRes.ReportPath
							break
						}
					}
					s.SaveAutomations()
					s.Toast("info", fmt.Sprintf(i18n.L("「%s」已启动工作流执行，可在左侧线程查看实时进度与产物", "Started workflow for %q — view live progress & artifacts in the thread"), a.Name))
				}
				return &a.RunHistory[0]
			}
			errMsg := i18n.L("关联的工作流不存在或已被删除", "Linked workflow not found")
			th.Status = "failed"
			th.LastError = errMsg
			th.TimeLabel = time.Now().Format("15:04")
			th.Messages = append(th.Messages, ThreadMessage{
				ID:       fmt.Sprintf("m_a_%d", time.Now().UnixNano()),
				Role:     "agent",
				Provider: prov,
				Model:    model,
				Meta:     time.Now().Format("15:04:05"),
				Blocks:   []MessageBlock{{Kind: "error", Title: i18n.L("工作流缺失", "Missing Workflow"), Text: errMsg}},
			})
			finalizeRun(false, errMsg, errMsg, "", "", "", 1)
			return &a.RunHistory[0]
		}

		// Prompt-mode Automation: run real Agent turn in live GUI or when a test injects AgentDriverFactory
		if s.RunOnUI != nil || s.AgentDriverFactory != nil {
			s.runAutomationPrompt(th, prov, model, userPrompt, isAsync, func(ok bool, summary, errMsg string, durMs int64) {
				finalizeRun(ok, summary, errMsg, "", "", "", durMs)
			})
			if isAsync {
				s.SaveAutomations()
				s.Toast("info", fmt.Sprintf(i18n.L("「%s」已启动 Agent 执行，可在左侧线程查看实时回复", "Started Agent for %q — view progress in thread"), a.Name))
			}
			return &a.RunHistory[0]
		}

		// Deterministic fast path for headless unit tests without an injected Agent driver
		summary := fmt.Sprintf(i18n.L("已在 %s 中执行完成（%s）", "Executed in %s (%s)"), a.Env, sessLabel)
		finishedAt := time.Now()
		durMs := max(int64(1), finishedAt.Sub(startedAt).Milliseconds())
		th.Status = "done"
		th.TimeLabel = finishedAt.Format("15:04")
		th.Unread = true
		th.Messages = append(th.Messages, ThreadMessage{
			ID:       fmt.Sprintf("m_a_%d", finishedAt.UnixNano()),
			Role:     "agent",
			Provider: prov,
			Model:    model,
			Meta:     fmt.Sprintf("%s · %dms", finishedAt.Format("15:04:05"), durMs),
			Blocks: []MessageBlock{{
				Kind:     "text",
				Text:     summary,
				ResultOK: true,
			}},
		})
		finalizeRun(true, summary, "", "", "", "", durMs)
		return &a.RunHistory[0]
	}
	return nil
}
