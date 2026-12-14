package state

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omni/internal/agent"
	"omni/internal/computeruse"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/store"
)

// RefreshSubagents discovers built-in, user (~/.omni/agents, ~/.claude/agents),
// and project (<workDir>/.omni/agents, <workDir>/.claude/agents) Claude-style subagents.
func (s *AppState) RefreshSubagents() []agent.SubagentDef {
	workDir := ""
	if ws := s.ActiveWorkspace(); ws != nil && ws.Dir != "" {
		workDir = ws.Dir
	} else if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		workDir = pr.Path
	}
	defs := agent.DiscoverSubagents(workDir)
	s.Subagents = defs
	return defs
}

// AvailableSubagents returns the discovered subagent catalog (lazily populated).
func (s *AppState) AvailableSubagents() []agent.SubagentDef {
	if len(s.Subagents) == 0 {
		return s.RefreshSubagents()
	}
	return s.Subagents
}

// OpenNewSubagentModal opens the custom subagent creation sheet with clean defaults.
func (s *AppState) OpenNewSubagentModal() {
	s.SubagentModalOpen = true
	s.SubagentDraftName = ""
	s.SubagentDraftDisplay = ""
	s.SubagentDraftDesc = ""
	s.SubagentDraftModel = ""
	s.SubagentDraftTools = "read_file, list_files, search_code"
	s.SubagentDraftScope = "user"
	if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		s.SubagentDraftScope = "project"
	}
	s.SubagentDraftReadOnly = true
	s.SubagentDraftPrompt = i18n.L(
		"你是一名专注特定领域的子代理。请严格在分配的子任务范围内工作，完成后返回结构化结论与精确文件位置。",
		"You are a focused specialist subagent. Stay strictly within your assigned scope and return structured findings with exact file paths.",
	)
	s.SubagentDraftErr = ""
}

// SaveCustomSubagentDraft validates and writes the custom subagent Markdown file
// into <project>/.omni/agents/ or ~/.omni/agents/, then refreshes the registry.
func (s *AppState) SaveCustomSubagentDraft() error {
	name := strings.TrimSpace(s.SubagentDraftName)
	if name == "" {
		s.SubagentDraftErr = i18n.L("请输入子代理标识名（如 security-auditor / drama-writer）", "Please enter a subagent slug name")
		return fmt.Errorf("%s", s.SubagentDraftErr)
	}
	baseDir := store.UserAgentsDir()
	if s.SubagentDraftScope == "project" {
		if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
			baseDir = filepath.Join(pr.Path, ".omni", "agents")
		}
	}
	var tools []string
	for _, part := range strings.Split(s.SubagentDraftTools, ",") {
		if p := strings.TrimSpace(part); p != "" {
			tools = append(tools, p)
		}
	}
	perm := policy.Auto
	if s.SubagentDraftReadOnly {
		perm = policy.ReadOnly
	}
	def := agent.SubagentDef{
		Name:         name,
		DisplayName:  strings.TrimSpace(s.SubagentDraftDisplay),
		Description:  strings.TrimSpace(s.SubagentDraftDesc),
		Model:        strings.TrimSpace(s.SubagentDraftModel),
		Tools:        tools,
		Permission:   perm,
		ReadOnly:     s.SubagentDraftReadOnly,
		MaxSteps:     10,
		Icon:         "users",
		Color:        "#a98bff",
		SystemPrompt: strings.TrimSpace(s.SubagentDraftPrompt),
	}
	savedPath, err := agent.SaveCustomSubagent(baseDir, def)
	if err != nil {
		s.SubagentDraftErr = err.Error()
		return err
	}
	s.SubagentModalOpen = false
	s.SubagentDraftErr = ""
	s.RefreshSubagents()
	s.Toast("ok", i18n.L("已保存子代理到 ", "Saved subagent to ")+savedPath)
	return nil
}

// RunSubagent executes an isolated Claude Code–style specialist subagent session,
// creating or resuming a nested Omni child thread (`ParentID = req.ParentThreadID`)
// and updating live progress on the parent thread's inline subagent card.
func (s *AppState) RunSubagent(ctx context.Context, req agent.SubagentRequest) (agent.SubagentResult, error) {
	started := time.Now()
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		agentID = fmt.Sprintf("sub_%d", time.Now().UnixNano()%1_000_000_000)
	}

	// Snapshot parent thread & workspace metadata safely
	var (
		parentProj string
		parentWS   = s.Win.Workspace
		parentBr   string
		parentProv = s.ActiveProv
		parentMod  = s.ActiveModel
		parentEff  = s.ActiveEffort
		parentPerm = s.ActivePerm
		workDir    string
		inWorktree bool
	)
	s.dispatchAgentUI(func() {
		for _, t := range s.Threads {
			if t.ID == req.ParentThreadID {
				parentProj = t.Project
				if t.Workspace != "" {
					parentWS = t.Workspace
				}
				parentBr = t.Branch
				if t.Provider != "" {
					parentProv = t.Provider
				}
				if t.Model != "" {
					parentMod = t.Model
				}
				if t.Effort != "" {
					parentEff = t.Effort
				}
				if t.Perm != "" {
					parentPerm = t.Perm
				}
				inWorktree = t.Env == "worktree"
				break
			}
		}
		if ws := s.Workspaces[parentWS]; ws != nil && ws.Dir != "" {
			workDir = ws.Dir
			if parentBr == "" {
				parentBr = ws.Branch
			}
		}
		if workDir == "" {
			if pr := s.ProjectByID(parentProj); pr != nil && pr.Path != "" {
				workDir = pr.Path
			}
		}
	})

	prov := s.ProviderByID(parentProv)
	drv, _, diagTitle, diagDetail := s.buildAgentDriver(prov)
	if drv == nil {
		return agent.SubagentResult{
			AgentID:      agentID,
			SubagentType: req.SubagentType,
			Description:  req.Description,
			Status:       "failed",
			Error:        diagTitle + ": " + diagDetail,
			DurationSec:  time.Since(started).Seconds(),
		}, fmt.Errorf("%s: %s", diagTitle, diagDetail)
	}

	subModel := strings.TrimSpace(req.Model)
	if subModel == "" {
		subModel = strings.TrimSpace(req.Def.Model)
	}
	if subModel == "" {
		subModel = parentMod
	}
	effectiveModel := s.ResolveEffectiveModelID(parentProv, subModel, parentEff)

	subPerm := req.Def.Permission
	if subPerm == "" {
		if req.Def.ReadOnly {
			subPerm = policy.ReadOnly
		} else {
			subPerm = parentPerm
		}
	}
	if subPerm == "" {
		subPerm = policy.Auto
	}
	maxSteps := req.Def.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 10
	}

	// Create or reuse Omni child thread so the user can inspect the subagent's full trace in the sidebar!
	var childTh *Thread
	childMsgID := fmt.Sprintf("sa_%d", time.Now().UnixNano())
	s.dispatchAgentUI(func() {
		for _, t := range s.Threads {
			if t.SubagentID == agentID && t.ParentID == req.ParentThreadID {
				childTh = t
				break
			}
		}
		if childTh == nil {
			title := req.Description
			if title == "" {
				title = req.Def.DisplayName
			}
			childTh = &Thread{
				ID:           fmt.Sprintf("th_sub_%d", time.Now().UnixNano()%1_000_000_000),
				Project:      parentProj,
				Title:        title,
				Status:       "running",
				RunningStage: i18n.L("子代理启动中…", "Subagent starting…"),
				Provider:     parentProv,
				Model:        subModel,
				Effort:       parentEff,
				Perm:         subPerm,
				Env:          "local",
				Workspace:    parentWS,
				Branch:       parentBr,
				TimeLabel:    i18n.L("运行中", "Running"),
				ReadOnly:     req.Def.ReadOnly,
				ParentID:     req.ParentThreadID,
				SubagentID:   agentID,
				SubagentType: req.SubagentType,
				From:         "subagent:" + req.SubagentType,
			}
			s.Threads = append(s.Threads, childTh)
		} else {
			childTh.Status = "running"
			childTh.TimeLabel = i18n.L("运行中", "Running")
		}
		childTh.RunSeq++
		childTh.Messages = append(childTh.Messages,
			ThreadMessage{ID: fmt.Sprintf("su_%d", time.Now().UnixNano()), Role: "user", Text: req.Prompt},
			ThreadMessage{
				ID:        childMsgID,
				Role:      "agent",
				Provider:  parentProv,
				Model:     subModel,
				Meta:      fmt.Sprintf("%s · %s", i18n.L("子代理", "Subagent"), req.SubagentType),
				StartedAt: time.Now(),
			},
		)
		// Link ChildThreadID onto parent's inline subagent progress card immediately
		s.updateParentSubagentCard(req.ParentThreadID, req.CallID, childTh.ID, agentID, req.SubagentType, "running", 0, 0, 0, 0)
	})

	// Build subagent system prompt (isolated role instructions + workspace base)
	sysPrompt := agent.BuildSystemPrompt(workDir, false, req.Def.ReadOnly, nil)
	if strings.TrimSpace(req.Def.SystemPrompt) != "" {
		sysPrompt = strings.TrimSpace(req.Def.SystemPrompt) + "\n\n" + sysPrompt
	}

	// Load prior history if resuming this agentID
	s.subagentHistMu.Lock()
	var history []agent.HistoryMessage
	if s.SubagentHistories != nil {
		history = append(history, s.SubagentHistories[agentID]...)
	}
	s.subagentHistMu.Unlock()

	var (
		summaryBuf strings.Builder
		stepsCnt   int
		toolsCnt   int
		inTok      int64
		outTok     int64
		childSeq   = childTh.RunSeq
	)

	extraPATH := strings.Join(cliSearchDirs(), string(os.PathListSeparator))
	var activeCU *computeruse.Controller
	if !req.Def.ReadOnly && s.IsComputerUseActiveForTurn() {
		activeCU = s.ComputerUse
	}

	subResume := ""
	if childTh.CLISessionID != "" && (childTh.CLISessionProvider == "" || childTh.CLISessionProvider == parentProv) && agent.CLISupportsResume(parentProv) {
		subResume = childTh.CLISessionID
	}

	opts := agent.StartOptions{
		ThreadID:      childTh.ID,
		ProviderID:    parentProv,
		BinPath:       provBinPath(prov),
		ExtraPATH:     extraPATH,
		Resume:        subResume,
		Workdir:       workDir,
		InWorktree:    inWorktree,
		Model:         effectiveModel,
		Effort:        agent.Effort(parentEff),
		Permission:    subPerm,
		PlanMode:      req.SubagentType == "plan",
		ComputerUse:   activeCU,
		SubagentDepth: req.Depth, // >= 1 prevents recursive subagent loops!
		AllowedTools:  req.Def.Tools,
		SystemPrompt:  sysPrompt,
		RolePrompt:    strings.TrimSpace(req.Def.SystemPrompt),
		History:       history,
		Policy:        s.Policy,
		MaxSteps:      maxSteps,
		OnEvent: func(ev agent.Event) {
			switch ev.Kind {
			case agent.EvItemDelta:
				if ev.ItemKind == "" || ev.ItemKind == "text" {
					summaryBuf.WriteString(ev.Text)
				}
			case agent.EvItemCompleted:
				if (ev.ItemKind == "" || ev.ItemKind == "text") && summaryBuf.Len() == 0 && ev.Text != "" {
					summaryBuf.WriteString(ev.Text)
				}
				if ev.ItemKind == "explore" || ev.ItemKind == "cmd" || ev.ItemKind == "edit" || ev.ItemKind == "computer" {
					toolsCnt++
				}
				stepsCnt++
			case agent.EvUsageReported:
				inTok += ev.InputTok
				outTok += ev.OutputTok
			}
			s.dispatchAgentUI(func() {
				s.applyAgentEvent(childTh, childMsgID, childSeq, ev)
				s.updateParentSubagentCard(req.ParentThreadID, req.CallID, childTh.ID, agentID, req.SubagentType, "running", stepsCnt, toolsCnt, inTok, outTok)
			})
		},
	}

	sess, err := drv.Start(ctx, opts)
	if err != nil {
		s.dispatchAgentUI(func() {
			childTh.Status = "failed"
			childTh.LastError = err.Error()
			childTh.TimeLabel = i18n.L("失败", "Failed")
		})
		return agent.SubagentResult{
			AgentID:       agentID,
			ChildThreadID: childTh.ID,
			SubagentType:  req.SubagentType,
			Description:   req.Description,
			Status:        "failed",
			Error:         err.Error(),
			DurationSec:   time.Since(started).Seconds(),
		}, err
	}
	defer func() { _ = sess.Close() }()

	// Cascade cancellation from parent ctx into child session
	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = sess.Interrupt()
		case <-stopWatch:
		}
	}()
	sendErr := sess.Send(ctx, agent.UserTurn{Text: req.Prompt})
	close(stopWatch)

	elapsed := time.Since(started).Seconds()
	summary := strings.TrimSpace(summaryBuf.String())
	status := "done"
	errMsg := ""
	if sendErr != nil {
		if ctx.Err() != nil {
			status = "canceled"
		} else {
			status = "failed"
			errMsg = sendErr.Error()
		}
	}
	if summary == "" && errMsg == "" {
		summary = i18n.L("子代理已完成任务。", "Subagent completed task.")
	}

	// Persist conversation history for future `resume_agent_id` calls
	if status == "done" {
		s.subagentHistMu.Lock()
		if s.SubagentHistories == nil {
			s.SubagentHistories = map[string][]agent.HistoryMessage{}
		}
		s.SubagentHistories[agentID] = append(s.SubagentHistories[agentID],
			agent.HistoryMessage{Role: "user", Text: req.Prompt},
			agent.HistoryMessage{Role: "assistant", Text: summary},
		)
		s.subagentHistMu.Unlock()
	}

	s.dispatchAgentUI(func() {
		if childTh.Status == "running" {
			s.applyAgentEvent(childTh, childMsgID, childSeq, agent.Event{Kind: agent.EvTurnEnded, Status: status, Error: errMsg})
		}
		s.updateParentSubagentCard(req.ParentThreadID, req.CallID, childTh.ID, agentID, req.SubagentType, status, stepsCnt, toolsCnt, inTok, outTok)
	})

	return agent.SubagentResult{
		AgentID:       agentID,
		ChildThreadID: childTh.ID,
		SubagentType:  req.SubagentType,
		Description:   req.Description,
		Summary:       summary,
		Steps:         stepsCnt,
		ToolCalls:     toolsCnt,
		DurationSec:   elapsed,
		InputTok:      inTok,
		OutputTok:     outTok,
		Status:        status,
		Error:         errMsg,
	}, sendErr
}

func (s *AppState) updateParentSubagentCard(parentID, callID, childID, agentID, role, status string, steps, tools int, inTok, outTok int64) {
	if parentID == "" || callID == "" {
		return
	}
	for _, th := range s.Threads {
		if th.ID != parentID {
			continue
		}
		for mi := len(th.Messages) - 1; mi >= 0; mi-- {
			for bi := range th.Messages[mi].Blocks {
				b := &th.Messages[mi].Blocks[bi]
				if b.ItemID == callID && b.Kind == "subagent" {
					if childID != "" {
						b.ChildThreadID = childID
					}
					if agentID != "" {
						b.SubagentID = agentID
					}
					if role != "" {
						b.SubagentType = role
					}
					if status != "" {
						b.SubagentStatus = status
					}
					b.SubagentSteps = steps
					b.SubagentTools = tools
					b.SubagentTokensIn = inTok
					b.SubagentTokensOut = outTok
					return
				}
			}
		}
	}
}

// DispatchManualSubagent launches a specialist subagent directly from `/subagent <role> <prompt>`.
func (s *AppState) DispatchManualSubagent(subagentType, taskPrompt string) {
	def, _ := agent.FindSubagentDef(s.AvailableSubagents(), subagentType)
	th := s.ActiveThread()
	if s.View == "newthread" || th == nil {
		title := fmt.Sprintf("[%s] %s", def.Name, taskPrompt)
		if len([]rune(title)) > 34 {
			title = string([]rune(title)[:34]) + "…"
		}
		ws := s.ActiveWorkspace()
		wsID := s.Win.Workspace
		br := ""
		if ws != nil {
			br = ws.Branch
		}
		th = &Thread{
			ID:        fmt.Sprintf("th_%d", time.Now().UnixNano()%1_000_000_000),
			Project:   s.ProjectID,
			Title:     title,
			Status:    "running",
			Provider:  s.ActiveProv,
			Model:     s.ActiveModel,
			Effort:    s.ActiveEffort,
			Perm:      s.ActivePerm,
			Env:       s.ActiveEnv,
			Workspace: wsID,
			Branch:    br,
			TimeLabel: i18n.L("运行中", "Running"),
		}
		s.Threads = append([]*Thread{th}, s.Threads...)
		s.ThreadID = th.ID
		s.View = "thread"
	}

	callID := fmt.Sprintf("sub_manual_%d", time.Now().UnixNano())
	agentID := fmt.Sprintf("sub_%d", time.Now().UnixNano()%1_000_000_000)
	desc := taskPrompt
	if len([]rune(desc)) > 48 {
		desc = string([]rune(desc)[:48]) + "…"
	}
	msgID := fmt.Sprintf("a_%d", time.Now().UnixNano())
	th.Messages = append(th.Messages,
		ThreadMessage{ID: fmt.Sprintf("u_%d", time.Now().UnixNano()), Role: "user", Text: fmt.Sprintf("/subagent %s %s", def.Name, taskPrompt)},
		ThreadMessage{
			ID:        msgID,
			Role:      "agent",
			Provider:  s.ActiveProv,
			Model:     s.ActiveModel,
			Meta:      fmt.Sprintf("%s · %s", i18n.L("子代理分发", "Subagent Dispatch"), def.Name),
			StartedAt: time.Now(),
			Blocks: []MessageBlock{
				{
					ItemID:         callID,
					Kind:           "subagent",
					Title:          desc,
					SubagentID:     agentID,
					SubagentType:   def.Name,
					SubagentStatus: "running",
					StartedAt:      time.Now(),
				},
			},
		},
	)
	th.Status = "running"
	th.RunningStage = fmt.Sprintf(i18n.L("子代理 [%s] 执行中…", "Subagent [%s] running…"), def.Name)
	ctx, cancel := context.WithCancel(context.Background())
	th.CancelTurn = cancel
	th.RunSeq++
	seq := th.RunSeq
	s.Notify()

	go func() {
		defer cancel()
		res, err := s.RunSubagent(ctx, agent.SubagentRequest{
			ParentThreadID: th.ID,
			CallID:         callID,
			AgentID:        agentID,
			SubagentType:   def.Name,
			Description:    desc,
			Prompt:         taskPrompt,
			Def:            def,
			Depth:          1,
		})
		s.dispatchAgentUI(func() {
			if th.RunSeq != seq {
				return
			}
			msg := s.findThreadMsg(th, msgID)
			if msg != nil {
				for bi := range msg.Blocks {
					if msg.Blocks[bi].ItemID == callID {
						b := &msg.Blocks[bi]
						b.ChildThreadID = res.ChildThreadID
						b.SubagentSteps = res.Steps
						b.SubagentTools = res.ToolCalls
						b.DurationSec = res.DurationSec
						b.SubagentTokensIn = res.InputTok
						b.SubagentTokensOut = res.OutputTok
						if err != nil {
							b.SubagentStatus = "failed"
							b.Result = i18n.L("失败", "Failed")
							b.ResultOK = false
							b.Output = err.Error()
						} else {
							b.SubagentStatus = "done"
							b.Result = fmt.Sprintf("%.1fs · %d %s", res.DurationSec, res.ToolCalls, i18n.L("工具", "tools"))
							b.ResultOK = true
							b.Output = res.Summary
						}
					}
				}
				if err == nil && strings.TrimSpace(res.Summary) != "" {
					msg.Blocks = append(msg.Blocks, MessageBlock{
						ItemID: callID + "_sum",
						Kind:   "text",
						Text:   res.Summary,
					})
				}
				msg.DurationSec = res.DurationSec
				msg.TokensIn += res.InputTok
				msg.TokensOut += res.OutputTok
			}
			th.CancelTurn = nil
			th.RunningStage = ""
			if err != nil {
				th.Status = "failed"
				th.LastError = err.Error()
				th.TimeLabel = i18n.L("失败", "Failed")
			} else {
				th.Status = "done"
				th.TimeLabel = i18n.L("刚刚", "Just now")
			}
		})
	}()
}
