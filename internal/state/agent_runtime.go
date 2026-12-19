package state

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/computeruse"
	"omni/internal/editorx"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/store"
)

// dispatchAgentUI executes fn safely on the main UI goroutine when RunOnUI is wired,
// or under AgentMu in headless tests, then requests a redraw.
func (s *AppState) dispatchAgentUI(fn func()) {
	if s.RunOnUI != nil {
		s.RunOnUI(fn)
		return
	}
	s.AgentMu.Lock()
	defer s.AgentMu.Unlock()
	fn()
	s.Notify()
}

// StartAgentTurn launches a real asynchronous Agent execution turn (CLI subprocess or API/Ollama tool loop)
// for thread th and streams all events back into th.Messages safely on the UI thread.
func (s *AppState) StartAgentTurn(th *Thread, text string, ctxCopy []agent.ContextRef) {
	if th == nil {
		return
	}
	// Cancel any existing live run on this thread before starting the new turn
	if th.CancelTurn != nil || th.ActiveSession != nil {
		s.stopThreadLocked(th, false)
	}

	th.Provider = s.ActiveProv
	th.Model = s.ActiveModel
	th.Effort = s.ActiveEffort
	th.Perm = s.ActivePerm
	th.LastPrompt = text
	th.LastError = ""
	th.TurnEdited = nil
	th.RunSeq++
	seq := th.RunSeq

	prov := s.ProviderByID(s.ActiveProv)
	modeSuffix := ""
	if s.PlanMode {
		modeSuffix = " · " + i18n.L("规划模式", "Plan Mode")
	}

	msgID := nextID("a")
	reply := ThreadMessage{
		ID:        msgID,
		Role:      "agent",
		Provider:  s.ActiveProv,
		Model:     s.ActiveModel,
		Meta:      fmt.Sprintf("%s %s%s", i18n.L("推理强度", "Effort"), s.ActiveEffort, modeSuffix),
		StartedAt: time.Now(),
	}

	// Build driver & validate provider availability BEFORE spawning background worker
	drv, actionKind, diagTitle, diagDetail := s.buildAgentDriver(prov)
	if drv == nil {
		reply.Blocks = []MessageBlock{
			{
				Kind:        "error",
				Title:       diagTitle,
				Text:        diagDetail,
				ErrorAction: actionKind,
				ProviderID:  s.ActiveProv,
			},
		}
		th.Messages = append(th.Messages, reply)
		th.Status = "failed"
		th.LastError = diagDetail
		th.TimeLabel = i18n.L("刚刚", "Just now")
		s.Locks.Release(th.Workspace, th.ID)
		s.Notify()
		return
	}

	// Resolve workspace directory & gather prior history + active skills + slash command context
	workDir := ""
	if ws := s.Workspaces[th.Workspace]; ws != nil && ws.Dir != "" {
		workDir = ws.Dir
	}
	if workDir == "" {
		if proj := s.ProjectByID(th.Project); proj != nil && proj.Path != "" {
			workDir = proj.Path
		}
	}

	// Include prior messages up to (not including) the user message we just appended
	priorEnd := len(th.Messages) - 1
	if priorEnd < 0 {
		priorEnd = 0
	}
	history := buildThreadHistoryRange(th.Messages, 0, priorEnd)

	// Only reuse native CLI --resume when the stored CLI session belongs to the SAME provider
	// and that CLI supports native resume. If out-of-band messages (workflow / automation / subagent)
	// were inserted after that CLI session turn, pass them via DeltaHistory so the resumed CLI sees them!
	resumeID := ""
	var deltaHistory []agent.HistoryMessage
	if th.CLISessionID != "" &&
		(th.CLISessionProvider == "" || th.CLISessionProvider == s.ActiveProv) &&
		agent.CLISupportsResume(s.ActiveProv) {
		resumeID = th.CLISessionID
		if th.CLISessionMsgCount > 0 && th.CLISessionMsgCount < priorEnd {
			deltaHistory = buildThreadHistoryRange(th.Messages, th.CLISessionMsgCount, priorEnd)
		}
	}

	var activeSkills []string
	for _, sk := range s.Skills {
		if sk.Enabled {
			activeSkills = append(activeSkills, sk.Name)
		}
	}

	extraHint := s.buildSlashContextHint(text)
	sysPrompt := agent.BuildSystemPrompt(workDir, s.PlanMode, th.Perm == policy.ReadOnly, activeSkills)
	var activeCU *computeruse.Controller
	if s.IsComputerUseActiveForTurn() {
		activeCU = s.ComputerUse
		sysPrompt = agent.AppendComputerUsePrompt(sysPrompt, th.Perm == policy.ReadOnly || s.PlanMode)
	}
	extraPATH := strings.Join(cliSearchDirs(), string(os.PathListSeparator))

	th.Messages = append(th.Messages, reply)
	th.Status = "running"
	th.RunningStage = i18n.L("正在连接 Agent…", "Connecting to Agent…")
	th.TimeLabel = i18n.L("运行中", "Running")

	turnCtx, cancel := context.WithCancel(context.Background())
	th.CancelTurn = cancel

	effectiveModel := s.ResolveEffectiveModelID(s.ActiveProv, s.ActiveModel, s.ActiveEffort)

	var coalescer *agentDeltaCoalescer
	if s.RunOnUI != nil {
		coalescer = newAgentDeltaCoalescer(33*time.Millisecond, func(ev agent.Event) {
			s.dispatchAgentUI(func() {
				s.applyAgentEvent(th, msgID, seq, ev)
			})
		})
	}

	opts := agent.StartOptions{
		ThreadID:      th.ID,
		ProviderID:    s.ActiveProv,
		BinPath:       provBinPath(prov),
		ExtraPATH:     extraPATH,
		Resume:        resumeID,
		Workdir:       workDir,
		InWorktree:    th.Env == "worktree",
		Model:         effectiveModel,
		Effort:        agent.Effort(s.ActiveEffort),
		Permission:    th.Perm,
		PlanMode:      s.PlanMode,
		ComputerUse:   activeCU,
		SubagentDepth: 0,
		Subagents:     s.AvailableSubagents(),
		RunSubagent:   s.RunSubagent,
		ExternalTools: s.BuildCoordinatorWorkflowTools(th),
		SystemPrompt:  sysPrompt,
		History:       history,
		DeltaHistory:  deltaHistory,
		Policy:        s.Policy,
		MaxSteps:      16,
		OnEvent: func(ev agent.Event) {
			if coalescer != nil {
				coalescer.Push(ev)
				return
			}
			s.dispatchAgentUI(func() {
				s.applyAgentEvent(th, msgID, seq, ev)
			})
		},
	}

	sess, err := drv.Start(turnCtx, opts)
	if err != nil {
		cancel()
		th.CancelTurn = nil
		th.Status = "failed"
		th.RunningStage = ""
		th.LastError = err.Error()
		s.appendErrorBlock(th, msgID, i18n.L("无法启动 Agent 会话", "Failed to start Agent session"), err.Error(), classifyAgentErrorAction(prov, err.Error()), s.ActiveProv)
		s.Locks.Release(th.Workspace, th.ID)
		s.Notify()
		return
	}
	th.ActiveSession = sess
	s.Notify()

	userTurn := agent.UserTurn{
		Text:      text,
		Contexts:  ctxCopy,
		ExtraHint: extraHint,
	}

	go func() {
		defer func() {
			_ = sess.Close()
			cancel()
		}()
		sendErr := sess.Send(turnCtx, userTurn)
		if coalescer != nil {
			coalescer.Close()
		}
		// Ensure turn always finalizes even if a custom/test driver returned without emitting EvTurnEnded
		s.dispatchAgentUI(func() {
			if th.RunSeq != seq || th.ActiveSession == nil {
				return
			}
			st := "done"
			errMsg := ""
			if sendErr != nil {
				if turnCtx.Err() != nil {
					st = "canceled"
				} else {
					st = "failed"
					errMsg = sendErr.Error()
				}
			}
			s.applyAgentEvent(th, msgID, seq, agent.Event{Kind: agent.EvTurnEnded, Status: st, Error: errMsg})
		})
	}()
}

// StopThread immediately interrupts an active Agent session/subprocess on threadID (⌘. or Stop button).
func (s *AppState) StopThread(threadID string) bool {
	for _, th := range s.Threads {
		if th.ID == threadID {
			return s.stopThreadLocked(th, true)
		}
	}
	return false
}

func (s *AppState) stopThreadLocked(th *Thread, toast bool) bool {
	if th == nil {
		return false
	}
	wasActive := th.Status == "running" || th.Status == "approval" || th.ActiveSession != nil || th.CancelTurn != nil
	if !wasActive {
		return false
	}
	sess := th.ActiveSession
	cancel := th.CancelTurn
	th.ActiveSession = nil
	th.CancelTurn = nil
	th.RunSeq++
	th.Status = "idle"
	th.RunningStage = ""
	th.TimeLabel = i18n.L("已中断", "Stopped")
	s.Locks.Release(th.Workspace, th.ID)

	// Finalize any in-flight message timing / blocks & mark pending approval cards as denied
	if len(th.Messages) > 0 {
		last := &th.Messages[len(th.Messages)-1]
		if last.Role == "agent" {
			if !last.StartedAt.IsZero() && last.DurationSec == 0 {
				last.DurationSec = time.Since(last.StartedAt).Seconds()
			}
			for bi := range last.Blocks {
				b := &last.Blocks[bi]
				if !b.Completed {
					b.Completed = true
					if !b.StartedAt.IsZero() && b.DurationSec == 0 {
						b.DurationSec = time.Since(b.StartedAt).Seconds()
					}
				}
			}
		}
	}
	for mi := range th.Messages {
		for bi := range th.Messages[mi].Blocks {
			b := &th.Messages[mi].Blocks[bi]
			if b.Kind == "approval" && b.ApprovalState == "pending" {
				b.ApprovalState = "denied"
			}
		}
	}

	if sess != nil {
		go func() { _ = sess.Interrupt() }()
	}
	if s.ComputerUse != nil && s.ComputerUse.Status().Active {
		s.ComputerUse.EmergencyStop()
	}
	if cancel != nil {
		cancel()
	}
	if toast {
		s.Toast("warn", i18n.L("已中断当前 Agent 执行", "Interrupted Agent execution"))
	}
	s.Notify()
	return true
}

// RetryLastTurn re-runs the most recent prompt on threadID.
func (s *AppState) RetryLastTurn(threadID string) {
	for _, th := range s.Threads {
		if th.ID == threadID && strings.TrimSpace(th.LastPrompt) != "" {
			s.ThreadID = th.ID
			s.View = "thread"
			th.ScrollToBottomSeq++
			s.StartAgentTurn(th, th.LastPrompt, nil)
			return
		}
	}
}

func (s *AppState) buildAgentDriver(prov *Provider) (drv agent.Driver, actionKind, title, detail string) {
	return s.buildAgentDriverWithKey(prov, "")
}

func (s *AppState) buildAgentDriverWithKey(prov *Provider, overrideAPIKey string) (drv agent.Driver, actionKind, title, detail string) {
	if prov == nil {
		return nil, "settings",
			i18n.L("未选择可用的 Agent 接入", "No Agent provider selected"),
			i18n.L("请在「设置 › 模型与接入」中配置 CLI Agent 或自定义 API。", "Configure a CLI Agent or Custom API in Settings › Models & Providers.")
	}
	apiKey := strings.TrimSpace(overrideAPIKey)
	if apiKey == "" && prov.Kind == "api" && s.Vault != nil {
		apiKey, _ = s.Vault.Get("provider." + prov.ID)
	}
	if s.AgentDriverFactory != nil {
		d, err := s.AgentDriverFactory(prov, apiKey)
		if err != nil {
			return nil, classifyAgentErrorAction(prov, err.Error()),
				fmt.Sprintf(i18n.L("%s 不可用", "%s unavailable"), prov.Name), err.Error()
		}
		if d != nil {
			return d, "", "", ""
		}
	}

	if prov.Kind == "api" {
		if strings.TrimSpace(prov.BaseURL) == "" {
			return nil, "settings",
				fmt.Sprintf(i18n.L("自定义 API「%s」缺少 Base URL", "Custom API %q missing Base URL"), prov.Name),
				i18n.L("请前往「设置 › 模型与接入」补充接口地址和 API Key。", "Add a Base URL and API Key in Settings › Models & Providers.")
		}
		return agent.NewAPIDriver(agent.APIConfig{
			ID:       prov.ID,
			Name:     prov.Name,
			Protocol: prov.Protocol,
			BaseURL:  prov.BaseURL,
			APIKey:   apiKey,
			Models:   prov.Models,
		}), "", "", ""
	}

	if prov.ID == "ollama" {
		if prov.Status == "missing" && provBinPath(prov) == "" {
			return nil, "install",
				i18n.L("本机尚未安装 Ollama", "Ollama is not installed"),
				i18n.L("点击下方「一键安装」安装 Ollama，或切换到其他已安装的 CLI / 自定义 API。", "Click Install below to install Ollama, or switch to another CLI / Custom API.")
		}
		return agent.NewOllamaDriver(prov.Models), "", "", ""
	}

	// Official CLI provider
	bin := provBinPath(prov)
	if bin == "" {
		// Re-probe PATH dynamically in case user just installed it
		bin = findCLIBinaryPath(prov.Cmd, prov.AltCmds)
		if bin != "" {
			prov.Path = bin
			if prov.Status == "missing" {
				prov.Status = "ok"
			}
		}
	}
	if bin == "" {
		cmdHint := prov.InstallCmd
		if cmdHint == "" && len(prov.InstallOpts) > 0 {
			cmdHint = prov.InstallOpts[0].Cmd
		}
		return nil, "install",
			fmt.Sprintf(i18n.L("本机未检测到 %s (%s)", "%s (%s) not found on this machine"), prov.Name, prov.Cmd),
			fmt.Sprintf(i18n.L("无法启动真实 CLI 会话。你可以点击下方一键安装（%s），或在输入框切换为其他已安装的 Agent / 自定义 API。",
				"Cannot start CLI session. Click Install below (%s), or switch to another installed Agent / Custom API."), cmdHint)
	}
	return agent.NewCLIDriver(prov.ID, bin, prov.InstallCmd, prov.Models), "", "", ""
}

func provBinPath(prov *Provider) string {
	if prov == nil {
		return ""
	}
	p := strings.TrimSpace(prov.Path)
	if p == "" || strings.HasPrefix(p, "未") || strings.Contains(p, "Not ") {
		return ""
	}
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

func findCLIBinaryPath(primary string, alts []string) string {
	candidates := append([]string{primary}, alts...)
	dirs := cliSearchDirs()
	for _, name := range candidates {
		if name == "" {
			continue
		}
		for _, d := range dirs {
			full := filepath.Join(d, name)
			if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
				return full
			}
		}
	}
	return ""
}

func (s *AppState) buildSlashContextHint(text string) string {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch {
	case strings.HasPrefix(lower, "/review"):
		diffs := s.WorkspaceDiffs()
		if len(diffs) == 0 {
			return "User requested /review. No uncommitted git diffs detected in workspace."
		}
		var sb strings.Builder
		sb.WriteString("User requested /review of current uncommitted changes:\n")
		for i, d := range diffs {
			if i >= 20 {
				sb.WriteString(fmt.Sprintf("... and %d more files\n", len(diffs)-20))
				break
			}
			sb.WriteString(fmt.Sprintf("- %s [%s] +%d/-%d\n", d.Path, d.Status, d.Added, d.Removed))
		}
		return sb.String()
	case strings.HasPrefix(lower, "/test"):
		if rc := s.ActiveRunConfig(); rc != nil {
			return fmt.Sprintf("User requested /test. Active Run Configuration: %s (type=%s).", rc.Name, rc.Type)
		}
	case strings.HasPrefix(lower, "/commit"):
		diffs := s.WorkspaceDiffs()
		if len(diffs) > 0 {
			var files []string
			for _, d := range diffs {
				files = append(files, fmt.Sprintf("%s (%s +%d/-%d)", d.Path, d.Status, d.Added, d.Removed))
			}
			return "User requested /commit. Modified files:\n" + strings.Join(files, "\n")
		}
	}
	return ""
}

func (s *AppState) findThreadMsg(th *Thread, msgID string) *ThreadMessage {
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if th.Messages[i].ID == msgID {
			return &th.Messages[i]
		}
	}
	return nil
}

func (s *AppState) findOrAppendBlock(msg *ThreadMessage, itemID, kind string) *MessageBlock {
	if itemID != "" {
		for i := range msg.Blocks {
			if msg.Blocks[i].ItemID == itemID {
				return &msg.Blocks[i]
			}
		}
	}
	msg.Blocks = append(msg.Blocks, MessageBlock{
		ItemID: itemID,
		Kind:   kind,
	})
	return &msg.Blocks[len(msg.Blocks)-1]
}

func (s *AppState) appendErrorBlock(th *Thread, msgID, title, detail, action, provID string) {
	msg := s.findThreadMsg(th, msgID)
	if msg == nil {
		return
	}
	msg.Blocks = append(msg.Blocks, MessageBlock{
		Kind:        "error",
		Title:       title,
		Text:        detail,
		ErrorAction: action,
		ProviderID:  provID,
	})
}

func (s *AppState) applyAgentEvent(th *Thread, msgID string, seq uint64, ev agent.Event) {
	if th == nil || th.RunSeq != seq {
		return
	}
	msg := s.findThreadMsg(th, msgID)
	if msg == nil {
		return
	}

	switch ev.Kind {
	case agent.EvSessionStarted:
		if ev.SessionID != "" {
			th.CLISessionID = ev.SessionID
			th.CLISessionProvider = th.Provider
		}

	case agent.EvTurnStarted:
		th.Status = "running"
		th.RunningStage = i18n.L("思考与分析中…", "Thinking…")
		th.RunningFocus = ""

	case agent.EvFocusUpdated:
		if f := strings.TrimSpace(firstNonEmpty(ev.Focus, ev.Title)); f != "" {
			th.RunningFocus = f
			th.RunningStage = f
		}

	case agent.EvItemStarted:
		kind := ev.ItemKind
		if kind == "" {
			kind = "text"
		}
		blk := s.findOrAppendBlock(msg, ev.ItemID, kind)
		if blk.StartedAt.IsZero() {
			blk.StartedAt = time.Now()
		}
		if ev.Title != "" {
			blk.Title = ev.Title
		}
		if ev.Path != "" {
			blk.Path = ev.Path
		}
		if len(ev.Items) > 0 {
			blk.Items = ev.Items
		}
		if len(ev.PlanSteps) > 0 {
			blk.PlanSteps = convertPlanSteps(ev.PlanSteps)
		}
		if f := strings.TrimSpace(ev.Focus); f != "" {
			th.RunningFocus = f
		}
		if len(ev.ImagePNG) > 0 {
			blk.ImagePNG = ev.ImagePNG
			blk.ImageWidth = ev.ImageWidth
			blk.ImageHeight = ev.ImageHeight
			blk.LogicalW = ev.LogicalW
			blk.LogicalH = ev.LogicalH
		}
		if ev.HasClick {
			blk.ClickX = ev.ClickX
			blk.ClickY = ev.ClickY
			blk.HasClick = true
		}
		if ev.AppName != "" {
			blk.AppName = ev.AppName
		}
		if kind == "subagent" {
			if ev.SubagentID != "" {
				blk.SubagentID = ev.SubagentID
			}
			if ev.SubagentType != "" {
				blk.SubagentType = ev.SubagentType
			}
			if ev.ChildThreadID != "" {
				blk.ChildThreadID = ev.ChildThreadID
			}
			if ev.SubagentSteps > 0 {
				blk.SubagentSteps = ev.SubagentSteps
			}
			if ev.SubagentTools > 0 {
				blk.SubagentTools = ev.SubagentTools
			}
			if ev.SubagentStatus != "" {
				blk.SubagentStatus = ev.SubagentStatus
			}
			if ev.DurationSec > 0 {
				blk.DurationSec = ev.DurationSec
			}
			if ev.InputTok > 0 {
				blk.SubagentTokensIn = ev.InputTok
			}
			if ev.OutputTok > 0 {
				blk.SubagentTokensOut = ev.OutputTok
			}
		}
		switch kind {
		case "thinking":
			th.RunningStage = i18n.L("深度思考中…", "Thinking…")
		case "text":
			th.RunningStage = i18n.L("正在生成回复…", "Generating…")
		case "cmd":
			th.RunningStage = i18n.L("执行命令：", "Running: ") + ev.Title
		case "edit":
			th.RunningStage = i18n.L("修改文件：", "Editing: ") + ev.Path
		case "explore":
			th.RunningStage = ev.Title
		case "plan":
			th.RunningStage = formatPlanStage(blk.PlanSteps)
		case "computer":
			th.RunningStage = i18n.L("桌面操控：", "Computer Use: ") + ev.Title
		case "subagent":
			if ev.SubagentID != "" {
				blk.SubagentID = ev.SubagentID
			}
			if ev.SubagentType != "" {
				blk.SubagentType = ev.SubagentType
			}
			if ev.ChildThreadID != "" {
				blk.ChildThreadID = ev.ChildThreadID
			}
			blk.SubagentStatus = "running"
			th.RunningStage = fmt.Sprintf(i18n.L("子代理 [%s]：%s", "Subagent [%s]: %s"), ev.SubagentType, ev.Title)
		}

	case agent.EvItemDelta:
		kind := ev.ItemKind
		if kind == "" {
			kind = "text"
		}
		blk := s.findOrAppendBlock(msg, ev.ItemID, kind)
		if blk.StartedAt.IsZero() {
			blk.StartedAt = time.Now()
		}
		blk.Text += ev.Text
		if kind == "thinking" {
			th.RunningStage = i18n.L("深度思考中…", "Thinking…")
		} else {
			th.RunningStage = i18n.L("正在生成回复…", "Generating…")
		}

	case agent.EvItemCompleted:
		kind := ev.ItemKind
		if kind == "" {
			kind = "text"
		}
		blk := s.findOrAppendBlock(msg, ev.ItemID, kind)
		blk.Completed = true
		if !blk.StartedAt.IsZero() && blk.DurationSec == 0 {
			blk.DurationSec = time.Since(blk.StartedAt).Seconds()
		}
		if ev.Title != "" {
			blk.Title = ev.Title
		}
		if ev.Text != "" && blk.Text == "" {
			blk.Text = ev.Text
		}
		if ev.Path != "" {
			blk.Path = ev.Path
		}
		if ev.Output != "" {
			blk.Output = ev.Output
		}
		if ev.Result != "" {
			blk.Result = ev.Result
		}
		blk.ResultOK = ev.ResultOK
		if ev.Added > 0 {
			blk.Added = ev.Added
		}
		if ev.Removed > 0 {
			blk.Removed = ev.Removed
		}
		if len(ev.Items) > 0 {
			blk.Items = ev.Items
		}
		if len(ev.PlanSteps) > 0 {
			blk.PlanSteps = convertPlanSteps(ev.PlanSteps)
			th.RunningStage = formatPlanStage(blk.PlanSteps)
		}
		if f := strings.TrimSpace(ev.Focus); f != "" {
			th.RunningFocus = f
		}
		if len(ev.ImagePNG) > 0 {
			blk.ImagePNG = ev.ImagePNG
			blk.ImageWidth = ev.ImageWidth
			blk.ImageHeight = ev.ImageHeight
			blk.LogicalW = ev.LogicalW
			blk.LogicalH = ev.LogicalH
		}
		if ev.HasClick {
			blk.ClickX = ev.ClickX
			blk.ClickY = ev.ClickY
			blk.HasClick = true
		}
		if ev.AppName != "" {
			blk.AppName = ev.AppName
		}
		if kind == "subagent" {
			if ev.SubagentID != "" {
				blk.SubagentID = ev.SubagentID
			}
			if ev.SubagentType != "" {
				blk.SubagentType = ev.SubagentType
			}
			if ev.ChildThreadID != "" {
				blk.ChildThreadID = ev.ChildThreadID
			}
			if ev.SubagentSteps > 0 {
				blk.SubagentSteps = ev.SubagentSteps
			}
			if ev.SubagentTools > 0 {
				blk.SubagentTools = ev.SubagentTools
			}
			if ev.SubagentStatus != "" {
				blk.SubagentStatus = ev.SubagentStatus
			}
			if ev.DurationSec > 0 {
				blk.DurationSec = ev.DurationSec
			}
			if ev.InputTok > 0 {
				blk.SubagentTokensIn = ev.InputTok
			}
			if ev.OutputTok > 0 {
				blk.SubagentTokensOut = ev.OutputTok
			}
		}
		if kind == "edit" && ev.Path != "" {
			th.Added += ev.Added
			th.Removed += ev.Removed
			th.TurnEdited = mergeChangeFileRef(th.TurnEdited, ChangeFileRef{
				Path: ev.Path, Added: ev.Added, Removed: ev.Removed,
			})
			s.reloadEditedFile(th.Project, ev.Path)
		}

	case agent.EvApprovalRequested:
		th.Status = "approval"
		th.RunningStage = i18n.L("等待用户批准…", "Waiting for approval…")
		cmdDisp := ev.Command
		if cmdDisp == "" {
			cmdDisp = ev.Action.RawCommand
		}
		if cmdDisp == "" {
			cmdDisp = ev.Action.Path
		}
		msg.Blocks = append(msg.Blocks, MessageBlock{
			ItemID:         "ap_" + ev.ApprovalID,
			Kind:           "approval",
			ApprovalID:     ev.ApprovalID,
			ApprovalCmd:    cmdDisp,
			ApprovalReason: ev.Reason,
			ApprovalState:  "pending",
		})

	case agent.EvApprovalResolved:
		for i := range msg.Blocks {
			if msg.Blocks[i].Kind == "approval" && msg.Blocks[i].ApprovalID == ev.ApprovalID {
				if ev.Decision.Approved {
					msg.Blocks[i].ApprovalState = "approved"
				} else {
					msg.Blocks[i].ApprovalState = "denied"
				}
			}
		}
		if th.Status == "approval" {
			th.Status = "running"
			th.RunningStage = i18n.L("继续执行中…", "Resuming…")
		}

	case agent.EvUsageReported:
		th.TokensIn += ev.InputTok
		th.TokensOut += ev.OutputTok
		th.CostUSD += ev.CostUSD
		msg.TokensIn += ev.InputTok
		msg.TokensOut += ev.OutputTok
		s.UsageTokensIn += ev.InputTok
		s.UsageTokensOut += ev.OutputTok

	case agent.EvTurnEnded:
		th.ActiveSession = nil
		th.CancelTurn = nil
		th.RunningStage = ""
		th.RunningFocus = ""
		th.TimeLabel = i18n.L("刚刚", "Just now")
		if !msg.StartedAt.IsZero() && msg.DurationSec == 0 {
			msg.DurationSec = time.Since(msg.StartedAt).Seconds()
		}
		for i := range msg.Blocks {
			b := &msg.Blocks[i]
			if !b.Completed {
				b.Completed = true
				if !b.StartedAt.IsZero() && b.DurationSec == 0 {
					b.DurationSec = time.Since(b.StartedAt).Seconds()
				}
			}
		}
		s.Locks.Release(th.Workspace, th.ID)

		// Sync modified files & Git changes back to IDE panels
		s.syncIDEAfterAgentTurn(th, msg)

		switch ev.Status {
		case "canceled":
			th.Status = "idle"
			hasContent := false
			for _, b := range msg.Blocks {
				if (b.Kind == "text" && strings.TrimSpace(b.Text) != "") || b.Kind == "edit" || b.Kind == "cmd" {
					hasContent = true
					break
				}
			}
			if !hasContent {
				msg.Blocks = append(msg.Blocks, MessageBlock{
					Kind: "text",
					Text: i18n.L("*已由用户中断本次生成。*", "*Generation interrupted by user.*"),
				})
			}
		case "failed":
			th.Status = "failed"
			th.LastError = ev.Error
			prov := s.ProviderByID(th.Provider)
			action := classifyAgentErrorAction(prov, ev.Error)
			title := i18n.L("Agent 执行出错", "Agent execution failed")
			if action == "login" {
				title = i18n.L("CLI 需要先完成账号登录", "CLI authentication required")
			}
			s.appendErrorBlock(th, msgID, title, ev.Error, action, th.Provider)
		default:
			th.Status = "done"
			if th.CLISessionID != "" && (th.CLISessionProvider == "" || th.CLISessionProvider == th.Provider) {
				th.CLISessionProvider = th.Provider
				th.CLISessionMsgCount = len(th.Messages)
			}
		}
		s.NotifyVoiceAgentTurnEnded(th, msg, ev.Status)

		// Auto-dequeue the next queued follow-up prompt once the current turn completes cleanly
		if ev.Status != "canceled" && ev.Status != "failed" && len(th.QueuedPrompts) > 0 {
			next := th.QueuedPrompts[0]
			th.QueuedPrompts = th.QueuedPrompts[1:]
			s.Locks.Acquire(th.Workspace, th.ID)
			th.Messages = append(th.Messages, ThreadMessage{
				ID:       nextID("m"),
				Role:     "user",
				Text:     next.Text,
				Contexts: next.Contexts,
			})
			th.ScrollToBottomSeq++
			s.StartAgentTurn(th, next.Text, next.Contexts)
			return
		}
	}
	s.Notify()
}

func (s *AppState) reloadEditedFile(projID, relPath string) {
	p := s.ProjectByID(projID)
	if p == nil || p.Path == "" || relPath == "" {
		return
	}
	rel := filepath.ToSlash(relPath)
	diskPath := filepath.Join(p.Path, filepath.FromSlash(rel))
	data, err := os.ReadFile(diskPath)
	if err != nil {
		return
	}
	content := string(data)
	if p.Files == nil {
		p.Files = map[string]string{}
	}
	p.Files[rel] = content

	key := projID + ":" + rel
	if ed, ok := s.EditorStates[key]; ok && ed != nil {
		buf := editor.NewBuffer(content)
		if lang := editorx.LanguageForFile(rel); lang != nil {
			buf.SetLanguage(lang)
		}
		ed.Buffer = buf
	}
	if s.Changes != nil {
		s.Changes.Mark(rel, 1, editorx.OriginAgent)
	}
	if s.AgentBannerDismissed != nil {
		delete(s.AgentBannerDismissed, rel)
	}
}

func (s *AppState) syncIDEAfterAgentTurn(th *Thread, msg *ThreadMessage) {
	if th == nil {
		return
	}
	if len(th.TurnEdited) > 0 {
		msg.Blocks = append(msg.Blocks, MessageBlock{
			Kind:        "changes",
			ChangeFiles: append([]ChangeFileRef(nil), th.TurnEdited...),
		})
	}
	// Reload any open editor tabs from disk in case a CLI modified files directly
	if p := s.ProjectByID(th.Project); p != nil && p.Path != "" {
		reloaded := map[string]bool{}
		for _, cf := range th.TurnEdited {
			if cf.Path != "" && !reloaded[cf.Path] {
				reloaded[cf.Path] = true
				s.reloadEditedFile(th.Project, cf.Path)
			}
		}
		if ws := s.Workspaces[th.Workspace]; ws != nil && ws.IDE != nil {
			for _, openRel := range ws.IDE.OpenFiles {
				if openRel != "" && !reloaded[openRel] {
					reloaded[openRel] = true
					s.reloadEditedFile(th.Project, openRel)
				}
			}
		}
		// Refresh live Git diff tree asynchronously (runs off the UI thread in desktop mode,
		// stays deterministic/synchronous in headless tests) so turn completion never stutters.
		if s.ProjectID == th.Project {
			s.RefreshGitAsync(true)
		}
	}
}

func convertPlanSteps(steps []agent.PlanStep) []PlanStep {
	out := make([]PlanStep, len(steps))
	for i, st := range steps {
		out[i] = PlanStep{Text: st.Text, Status: st.Status}
	}
	return out
}

func formatPlanStage(steps []PlanStep) string {
	if len(steps) == 0 {
		return ""
	}
	done := 0
	activeText := ""
	for _, st := range steps {
		if st.Status == "done" {
			done++
		} else if activeText == "" && st.Status == "active" {
			activeText = st.Text
		}
	}
	if activeText != "" {
		return fmt.Sprintf(i18n.L("步骤 %d/%d：%s", "Step %d/%d: %s"), done+1, len(steps), activeText)
	}
	return fmt.Sprintf(i18n.L("步骤进度 %d/%d", "Steps %d/%d"), done, len(steps))
}

// agentDeltaCoalescer batches high-frequency EvItemDelta text/thinking tokens into ~30fps UI flushes
// so fast streaming models (150-300 tok/s) never saturate the main UI thread, while flushing
// immediately before any structural event (EvItemStarted / EvItemCompleted / EvTurnEnded).
type agentDeltaCoalescer struct {
	mu       sync.Mutex
	interval time.Duration
	deliver  func(agent.Event)
	pending  *agent.Event
	buf      strings.Builder
	timer    *time.Timer
	closed   bool
}

func newAgentDeltaCoalescer(interval time.Duration, deliver func(agent.Event)) *agentDeltaCoalescer {
	return &agentDeltaCoalescer{interval: interval, deliver: deliver}
}

func (dc *agentDeltaCoalescer) Push(ev agent.Event) {
	if ev.Kind != agent.EvItemDelta {
		dc.Flush()
		dc.deliver(ev)
		return
	}
	dc.mu.Lock()
	if dc.closed {
		dc.mu.Unlock()
		return
	}
	if dc.pending != nil && (dc.pending.ItemID != ev.ItemID || dc.pending.ItemKind != ev.ItemKind) {
		flushed := *dc.pending
		flushed.Text = dc.buf.String()
		dc.pending = nil
		dc.buf.Reset()
		if dc.timer != nil {
			dc.timer.Stop()
			dc.timer = nil
		}
		dc.mu.Unlock()
		dc.deliver(flushed)
		dc.mu.Lock()
		if dc.closed {
			dc.mu.Unlock()
			return
		}
	}
	if dc.pending == nil {
		cp := ev
		cp.Text = ""
		dc.pending = &cp
		dc.timer = time.AfterFunc(dc.interval, dc.Flush)
	}
	dc.buf.WriteString(ev.Text)
	dc.mu.Unlock()
}

func (dc *agentDeltaCoalescer) Flush() {
	dc.mu.Lock()
	if dc.pending == nil {
		dc.mu.Unlock()
		return
	}
	flushed := *dc.pending
	flushed.Text = dc.buf.String()
	dc.pending = nil
	dc.buf.Reset()
	if dc.timer != nil {
		dc.timer.Stop()
		dc.timer = nil
	}
	dc.mu.Unlock()
	if flushed.Text != "" {
		dc.deliver(flushed)
	}
}

func (dc *agentDeltaCoalescer) Close() {
	dc.Flush()
	dc.mu.Lock()
	dc.closed = true
	if dc.timer != nil {
		dc.timer.Stop()
		dc.timer = nil
	}
	dc.mu.Unlock()
}

func mergeChangeFileRef(list []ChangeFileRef, ref ChangeFileRef) []ChangeFileRef {
	for i := range list {
		if list[i].Path == ref.Path {
			list[i].Added += ref.Added
			list[i].Removed += ref.Removed
			return list
		}
	}
	return append(list, ref)
}

func classifyAgentErrorAction(prov *Provider, errMsg string) string {
	low := strings.ToLower(errMsg)
	if strings.Contains(low, "not found") || strings.Contains(low, "no such file") || strings.Contains(low, "未检测") {
		return "install"
	}
	if prov != nil && prov.Kind == "cli" {
		if strings.Contains(low, "login") || strings.Contains(low, "auth") || strings.Contains(low, "unauthorized") ||
			strings.Contains(low, "401") || strings.Contains(low, "token") || strings.Contains(low, "sign in") ||
			strings.Contains(low, "credential") || strings.Contains(low, "api key") {
			return "login"
		}
	}
	if prov != nil && prov.Kind == "api" {
		if strings.Contains(low, "401") || strings.Contains(low, "403") || strings.Contains(low, "404") ||
			strings.Contains(low, "key") || strings.Contains(low, "base url") {
			return "settings"
		}
	}
	return "retry"
}

// ---------- Custom API Connection Test & Persistence (~/.omni/providers.json) ----------

type persistedAPIProvider struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Color    string            `json:"color"`
	Letter   string            `json:"letter"`
	Protocol string            `json:"protocol"`
	BaseURL  string            `json:"baseUrl"`
	KeyMask  string            `json:"keyMask"`
	Models   []agent.ModelInfo `json:"models"`
}

func providersJSONPath() string {
	return filepath.Join(store.HomeDir(), "providers.json")
}

// LoadCustomProviders restores user-configured custom API providers from ~/.omni/providers.json.
// Secret API keys remain stored in OS Keychain / s.Vault under "provider.<id>".
func (s *AppState) LoadCustomProviders() {
	var saved []persistedAPIProvider
	if err := store.ReadJSON(providersJSONPath(), &saved); err != nil || len(saved) == 0 {
		return
	}
	existing := map[string]bool{}
	for _, p := range s.Providers {
		existing[p.ID] = true
	}
	for _, sp := range saved {
		if sp.ID == "" || existing[sp.ID] {
			continue
		}
		models := sp.Models
		if len(models) == 0 {
			models = []agent.ModelInfo{{ID: "custom-default", Label: "custom-default"}}
		}
		s.Providers = append(s.Providers, &Provider{
			ID:       sp.ID,
			Kind:     "api",
			Name:     sp.Name,
			Color:    sp.Color,
			Letter:   sp.Letter,
			Status:   "ok",
			Protocol: sp.Protocol,
			BaseURL:  sp.BaseURL,
			KeyMask:  sp.KeyMask,
			Models:   models,
		})
	}
}

// SaveCustomProviders writes all user-added API providers (metadata only; keys stay in Vault) to ~/.omni/providers.json.
func (s *AppState) SaveCustomProviders() error {
	var list []persistedAPIProvider
	for _, p := range s.Providers {
		if p.Kind != "api" {
			continue
		}
		list = append(list, persistedAPIProvider{
			ID:       p.ID,
			Name:     p.Name,
			Color:    p.Color,
			Letter:   p.Letter,
			Protocol: p.Protocol,
			BaseURL:  p.BaseURL,
			KeyMask:  p.KeyMask,
			Models:   p.Models,
		})
	}
	return store.WriteJSONAtomic(providersJSONPath(), list)
}

// TestCustomAPIConnectionAsync performs a real HTTP connectivity check on s.CustomAPI and updates TestStatus.
func (s *AppState) TestCustomAPIConnectionAsync() {
	var models []agent.ModelInfo
	for _, rawM := range strings.Split(s.CustomAPI.ModelsCSV, ",") {
		if m := strings.TrimSpace(rawM); m != "" {
			models = append(models, agent.ModelInfo{ID: m, Label: m})
		}
	}
	cfg := agent.APIConfig{
		Name:     s.CustomAPI.Name,
		Protocol: s.CustomAPI.Protocol,
		BaseURL:  strings.TrimSpace(s.CustomAPI.BaseURL),
		APIKey:   strings.TrimSpace(s.CustomAPI.APIKey),
		Models:   models,
	}
	s.CustomAPI.TestStatus = i18n.L("正在测试连通性…", "Testing connection…")
	s.Notify()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		lat, err := agent.TestConnection(ctx, cfg)
		s.dispatchAgentUI(func() {
			if err != nil {
				s.CustomAPI.TestStatus = "✕ " + err.Error()
			} else {
				s.CustomAPI.TestStatus = fmt.Sprintf(i18n.L("✓ 连通性正常 (%d ms)", "✓ Connected (%d ms)"), lat.Milliseconds())
			}
		})
	}()
}

// SaveCustomAPIDraft persists the Settings › Models custom API draft into s.Providers + Vault + ~/.omni/providers.json.
func (s *AppState) SaveCustomAPIDraft() {
	name := strings.TrimSpace(s.CustomAPI.Name)
	if name == "" {
		name = i18n.L("自定义 API 网关", "Custom API Gateway")
	}
	id := fmt.Sprintf("custom_%d", time.Now().UnixNano()%1000000)
	keyMask := "—"
	if key := strings.TrimSpace(s.CustomAPI.APIKey); key != "" {
		if s.Vault != nil {
			_ = s.Vault.Set("provider."+id, key)
		}
		if len(key) > 7 {
			keyMask = key[:3] + "••••" + key[len(key)-4:]
		} else {
			keyMask = "sk-••••"
		}
	}
	var models []agent.ModelInfo
	for _, rawM := range strings.Split(s.CustomAPI.ModelsCSV, ",") {
		if m := strings.TrimSpace(rawM); m != "" {
			models = append(models, agent.ModelInfo{ID: m, Label: m})
		}
	}
	if len(models) == 0 {
		models = []agent.ModelInfo{{ID: "custom-default", Label: "custom-default"}}
	}
	letter := strings.ToUpper(string([]rune(name)[0]))
	s.Providers = append(s.Providers, &Provider{
		ID:       id,
		Kind:     "api",
		Name:     name,
		Color:    "#3fb6a8",
		Letter:   letter,
		Status:   "ok",
		Protocol: s.CustomAPI.Protocol,
		BaseURL:  strings.TrimSpace(s.CustomAPI.BaseURL),
		KeyMask:  keyMask,
		Models:   models,
	})
	_ = s.SaveCustomProviders()
	s.CustomAPI.Name = ""
	s.CustomAPI.APIKey = ""
	s.CustomAPI.BaseURL = ""
	s.CustomAPI.ModelsCSV = ""
	s.CustomAPI.TestStatus = ""
	s.SettingsShowAPIForm = false
	s.Toast("ok", i18n.L("已添加自定义 API「", "Added custom API \"")+name+i18n.L("」", "\""))
}

// buildThreadHistoryRange converts ThreadMessages[start:end] into structured HistoryMessages,
// preserving not only plain text but also workflow/subagent outputs, edited files, commands,
// and artifact file/folder paths so follow-up turns never lose context.
func buildThreadHistoryRange(msgs []ThreadMessage, start, end int) []agent.HistoryMessage {
	if start < 0 {
		start = 0
	}
	if end > len(msgs) {
		end = len(msgs)
	}
	if start >= end {
		return nil
	}
	out := make([]agent.HistoryMessage, 0, end-start)
	for _, m := range msgs[start:end] {
		switch m.Role {
		case "user":
			var sb strings.Builder
			if strings.TrimSpace(m.Text) != "" {
				sb.WriteString(strings.TrimSpace(m.Text))
			}
			if len(m.Contexts) > 0 {
				var refs []string
				for _, ref := range m.Contexts {
					if ref.Label != "" {
						refs = append(refs, ref.Kind+":"+ref.Label)
					}
				}
				if len(refs) > 0 {
					if sb.Len() > 0 {
						sb.WriteString("\n")
					}
					sb.WriteString("[Attached contexts: " + strings.Join(refs, ", ") + "]")
				}
			}
			if sb.Len() > 0 {
				out = append(out, agent.HistoryMessage{Role: "user", Text: sb.String()})
			}

		case "agent":
			var parts []string
			for _, b := range m.Blocks {
				switch b.Kind {
				case "text":
					if t := strings.TrimSpace(b.Text); t != "" {
						parts = append(parts, t)
					}
				case "subagent":
					title := firstNonEmpty(b.Title, b.SubagentType)
					status := firstNonEmpty(b.SubagentStatus, b.Result)
					line := fmt.Sprintf("[Step/%s: %s (%s)]", firstNonEmpty(b.SubagentType, "subagent"), title, status)
					if b.Path != "" {
						line += "\nOutput file: " + b.Path
					}
					if outTxt := strings.TrimSpace(b.Output); outTxt != "" {
						if r := []rune(outTxt); len(r) > 600 {
							outTxt = string(r[:600]) + "…"
						}
						line += "\n" + outTxt
					}
					parts = append(parts, line)
				case "video":
					if b.VideoPath != "" {
						parts = append(parts, fmt.Sprintf("[Rendered Short Drama MP4: %s | file=%s | specs=%s | dir=%s]",
							b.Title, b.VideoPath, b.VideoMeta, b.FolderPath))
					}
				case "link":
					if b.Path != "" || b.FolderPath != "" || b.Title != "" {
						var lp []string
						if b.Title != "" {
							lp = append(lp, b.Title)
						}
						if b.Path != "" {
							lp = append(lp, "file="+b.Path)
						}
						if b.FolderPath != "" {
							lp = append(lp, "dir="+b.FolderPath)
						}
						parts = append(parts, "[Artifact: "+strings.Join(lp, " | ")+"]")
					}
				case "edit":
					if b.Path != "" {
						parts = append(parts, fmt.Sprintf("[Edited file: %s (+%d/-%d)]", b.Path, b.Added, b.Removed))
					}
				case "cmd":
					if b.Title != "" {
						line := fmt.Sprintf("[Command: %s (%s)]", b.Title, b.Result)
						if outTxt := strings.TrimSpace(b.Output); outTxt != "" {
							if r := []rune(outTxt); len(r) > 300 {
								outTxt = string(r[:300]) + "…"
							}
							line += "\n" + outTxt
						}
						parts = append(parts, line)
					}
				case "changes":
					if len(b.ChangeFiles) > 0 {
						var fs []string
						for _, cf := range b.ChangeFiles {
							fs = append(fs, cf.Path)
						}
						parts = append(parts, "[Changed files: "+strings.Join(fs, ", ")+"]")
					}
				case "error":
					if b.Title != "" || b.Text != "" {
						parts = append(parts, fmt.Sprintf("[Error: %s] %s", b.Title, b.Text))
					}
				}
			}
			if len(parts) > 0 {
				out = append(out, agent.HistoryMessage{Role: "assistant", Text: strings.Join(parts, "\n\n")})
			}
		}
	}
	return out
}
