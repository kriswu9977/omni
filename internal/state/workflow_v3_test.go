package state

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"omni/internal/accounts"
	"omni/internal/agent"
	"omni/internal/browser"
	"omni/internal/workflow"
)

type mockTakeoverBrowser struct {
	calls atomic.Int32
}

func (m *mockTakeoverBrowser) Execute(ctx context.Context, req browser.ActionRequest) (browser.ActionResult, error) {
	c := m.calls.Add(1)
	if c == 1 {
		return browser.ActionResult{
			OK:               false,
			URL:              req.URL,
			TakeoverRequired: true,
			TakeoverReason:   "检测到滑块验证码，请人工完成验证后继续",
			Engine:           "mock-cdp",
		}, nil
	}
	return browser.ActionResult{
		OK:     true,
		URL:    req.URL,
		Title:  "抖店商家后台",
		Text:   `{"orders": 128, "low_stock": ["SKU-01"]}`,
		Data:   map[string]any{"orders": 128},
		Engine: "mock-cdp",
	}, nil
}

func TestV3ShortDramaExplicit16NodePipelineArtifacts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()

	s := NewCleanState()
	s.OpenLocalProject(projDir)
	wf := s.CreateWorkflow("ai_short_drama")
	if len(wf.Nodes) != 16 {
		t.Fatalf("expected 16 nodes in upgraded ai_short_drama workflow, got %d", len(wf.Nodes))
	}

	res := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:     s.ProjectID,
		WorkspaceID:   s.Win.Workspace,
		TriggerSource: "manual",
		Async:         false,
		InitialInputs: map[string]any{
			"topic":      "悬疑反转：外卖员雨夜撞见总裁加密U盘",
			"series_id":  "neon_rain",
			"episode_no": 1,
		},
	})
	if !res.OK || res.Err != nil {
		t.Fatalf("ai_short_drama run failed: %+v", res)
	}

	// Verify all explicit v3 deliverables on disk: cast_design.json, character sheets, storyboard, keyframes, audio, SRT, ASS, Jianying draft, memory.json, publish manifest, checkpoint.json!
	mustExist := []string{
		filepath.Join(projDir, "drama", "bible.md"),
		filepath.Join(projDir, "drama", "cast_design.json"),
		filepath.Join(projDir, "drama", "ep01_script.md"),
		filepath.Join(projDir, "drama", "ep01_storyboard.json"),
		filepath.Join(projDir, "drama", "assets", "cover_9x16.png"),
		filepath.Join(projDir, "drama", "assets", "keyframes", "shot_01.png"),
		filepath.Join(projDir, "drama", "assets", "audio_mix.wav"),
		filepath.Join(projDir, "drama", "assets", "ep01.srt"),
		filepath.Join(projDir, "drama", "assets", "ep01.ass"),
		filepath.Join(projDir, "drama", "jianying_draft_ep01", "draft_content.json"),
		filepath.Join(projDir, "drama", "jianying_draft_ep01", "draft_meta_info.json"),
		filepath.Join(projDir, "drama", "memory.json"),
		filepath.Join(res.OutputDir, "publish_douyin_n15.json"),
		res.CheckpointPath,
		res.ReportPath,
	}
	for _, p := range mustExist {
		if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
			t.Fatalf("expected non-empty deliverable at %s (err=%v)", p, err)
		}
	}
	// Character turnaround reference PNGs
	chars, _ := os.ReadDir(filepath.Join(projDir, "drama", "assets", "characters"))
	if len(chars) == 0 {
		t.Fatalf("expected generated character sheet PNGs in drama/assets/characters/")
	}
	if res.JianyingDraftDir == "" {
		t.Fatalf("expected WorkflowRunResult.JianyingDraftDir populated")
	}
}

func TestV3InteractiveHumanRejectLoopAndBrowserTakeover(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()

	s := NewCleanState()
	s.OpenLocalProject(projDir)
	mockBr := &mockTakeoverBrowser{}
	s.BrowserBackend = mockBr
	s.AccountStore = accounts.NewStore(filepath.Join(home, "accounts.json"))
	_, _ = s.AccountStore.Upsert(accounts.PlatformAccount{ID: "dd_1", Platform: "doudian", Name: "旗舰店"})

	wf := &workflow.Workflow{
		ID:       "wf_interactive_v3",
		Name:     "交互审批与浏览器接管测试",
		Defaults: workflow.Defaults{Concurrency: 1},
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "触发"},
			{ID: "n2", Type: "agent", Label: "设计稿", Prompt: "反馈={{loop.carry.feedback}}"},
			{ID: "n3", Type: "human", HumanKind: "cast_select", Label: "人工定妆审核"},
			{ID: "n4", Type: "tool", Label: "浏览器巡检", ToolCfg: &workflow.ToolConfig{Kind: "browser", Platform: "doudian", AccountID: "dd_1", BrowserAction: "extract", URL: "https://fxg.jinritemai.com"}},
			{ID: "n5", Type: "output", Label: "交付"},
		},
		Edges: []workflow.Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{
				From: "n3", To: "n2", Loop: true, MaxIterations: 2,
				LoopCfg: &workflow.LoopConfig{
					Enabled: true, Mode: "while", Logic: "and", MaxIterations: 2, OnMaxReached: "continue",
					Conditions:  []workflow.ConditionRule{{LeftVar: "n3.approved", Op: "eq", RightMode: "literal", RightVal: "false"}},
					CarryFields: []workflow.InputBinding{{Name: "feedback", Mode: "ref", Ref: "n3.feedback"}},
				},
			},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n5"},
		},
	}

	doneCh := make(chan WorkflowRunResult, 1)
	go func() {
		doneCh <- s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
			ProjectID:        s.ProjectID,
			WorkspaceID:      s.Win.Workspace,
			InteractiveHuman: true,
			TriggerSource:    "canvas",
			Async:            false,
		})
	}()

	waitPending := func(wantNode string) *WfPendingHumanGate {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if g := s.PendingHumanGate(); g != nil && g.NodeID == wantNode {
				return g
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for pending human gate on node %s", wantNode)
		return nil
	}

	// 1st cast review: reject with feedback -> should loop back to n2!
	g1 := waitPending("n3")
	if g1.HumanKind != "cast_select" {
		t.Fatalf("expected HumanKind=cast_select, got %q", g1.HumanKind)
	}
	if !s.ApproveWorkflowHuman(g1.RunID, g1.NodeID, false, "主角外套改为深蓝色") {
		t.Fatal("failed to submit rejection on 1st human gate")
	}

	// Wait briefly for loop back to n2 -> n3 again, then approve
	time.Sleep(40 * time.Millisecond)
	g2 := waitPending("n3")
	if !s.ApproveWorkflowHuman(g2.RunID, g2.NodeID, true, "定妆通过") {
		t.Fatal("failed to approve 2nd human gate")
	}

	// Browser node n4 hits mock CAPTCHA -> suspends into takeover human gate!
	g3 := waitPending("n4")
	if g3.HumanKind != "takeover" {
		t.Fatalf("expected HumanKind=takeover on browser captcha, got %q", g3.HumanKind)
	}
	if !s.ApproveWorkflowHuman(g3.RunID, g3.NodeID, true, "滑块已完成") {
		t.Fatal("failed to resume browser takeover gate")
	}

	res := <-doneCh
	if !res.OK || res.Err != nil {
		t.Fatalf("interactive workflow failed: %+v", res)
	}
	if mockBr.calls.Load() != 2 {
		t.Fatalf("expected browser node to re-attempt after human takeover (2 calls), got %d", mockBr.calls.Load())
	}
	if snaps := s.WfNodeSnapshots[wf.ID]["n2"]; len(snaps) != 2 {
		t.Fatalf("expected n2 to execute twice after cast rejection feedback, got %d snapshots", len(snaps))
	}
}

func TestV3EcommerceListingPublishAndComplianceGuardrail(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()

	s := NewCleanState()
	s.OpenLocalProject(projDir)

	// 1. Clean ecom_listing_publish template runs end-to-end and generates product photos + Jianying draft + store manifests
	wf := s.CreateWorkflow("ecom_listing_publish")
	res := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:     s.ProjectID,
		WorkspaceID:   s.Win.Workspace,
		TriggerSource: "manual",
		Async:         false,
	})
	if !res.OK || res.Err != nil {
		t.Fatalf("ecom_listing_publish run failed: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.OutputDir, "publish_doudian_n8.json")); err != nil {
		t.Fatalf("expected doudian publish manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(res.OutputDir, "publish_xiaohongshu_n9.json")); err != nil {
		t.Fatalf("expected xiaohongshu publish manifest: %v", err)
	}

	// 2. Banned Advertising Law copy MUST be blocked by platform_publish guardrail!
	badWf := &workflow.Workflow{
		ID:   "wf_bad_ad",
		Name: "违禁词拦截测试",
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{
				ID: "n2", Type: "tool", Label: "违规发布",
				ToolCfg: &workflow.ToolConfig{
					Kind:        "platform_publish",
					Platform:    "doudian",
					PublishMode: "draft",
					Title:       "全网第一国家级根治神器",
				},
			},
		},
		Edges: []workflow.Edge{{From: "n1", To: "n2"}},
	}
	badRes := s.RunWorkflowWithOptions(badWf, WorkflowRunOptions{
		ProjectID:     s.ProjectID,
		WorkspaceID:   s.Win.Workspace,
		TriggerSource: "manual",
		Async:         false,
	})
	if badRes.OK || badRes.Err == nil || !strings.Contains(badRes.Err.Error(), "违禁词") {
		t.Fatalf("expected Advertising Law guardrail to block banned copy, got ok=%v err=%v", badRes.OK, badRes.Err)
	}
}

func TestV3CheckpointResumeAndCostMetering(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()

	s := NewCleanState()
	s.OpenLocalProject(projDir)

	// Cost metering check
	prov := &Provider{
		ID: "custom",
		Models: []agent.ModelInfo{
			{ID: "m1", InputPer1M: 3.0, OutputPer1M: 15.0},
		},
	}
	cost := s.ResolveModelCostUSD(prov, "m1", 100_000, 20_000)
	if cost < 0.59 || cost > 0.61 {
		t.Fatalf("expected cost ~0.60 USD (0.30 + 0.30), got %.4f", cost)
	}

	// AllowedTools normalization check
	tools := agent.NormalizeNodeTools([]string{"读文件", "写文件", "剪辑", "合规", "Computer Use"})
	joined := strings.Join(tools, ",")
	if !strings.Contains(joined, "read_file") || !strings.Contains(joined, "ffmpeg_media") || !strings.Contains(joined, "check_ad_compliance") {
		t.Fatalf("unexpected normalized tools: %v", tools)
	}
	if strings.Contains(strings.ToLower(joined), "computer") {
		t.Fatalf("Computer Use must never appear in per-node normalized tool list: %v", tools)
	}

	// Checkpoint resume end-to-end
	wf := &workflow.Workflow{
		ID:   "wf_cp_state",
		Name: "断点续跑测试",
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{ID: "n2", Type: "agent", Label: "Step 1"},
			{ID: "n3", Type: "tool", Label: "Bad Publish", ToolCfg: &workflow.ToolConfig{Kind: "platform_publish", Platform: "doudian", PublishMode: "draft", Title: "全网第一违禁标题"}},
			{ID: "n4", Type: "output", Label: "End"},
		},
		Edges: []workflow.Edge{{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"}},
	}
	r1 := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{ProjectID: s.ProjectID, WorkspaceID: s.Win.Workspace, TriggerSource: "manual"})
	if r1.OK || r1.CheckpointPath == "" {
		t.Fatalf("expected initial run to fail at n3 and save checkpoint, got %+v", r1)
	}
	// Fix n3 title and resume from checkpoint
	wf.Nodes[2].ToolCfg.Title = "合规收纳盒标题"
	r2 := s.ResumeWorkflowFromCheckpoint(wf, r1.CheckpointPath)
	if !r2.OK || r2.Err != nil {
		t.Fatalf("ResumeWorkflowFromCheckpoint failed: %+v", r2)
	}
	snapsN2 := s.WfNodeSnapshots[wf.ID]["n2"]
	if len(snapsN2) == 0 || snapsN2[len(snapsN2)-1].Status != "cached" {
		t.Fatalf("expected n2 to be restored from checkpoint cache (status=cached), got %+v", snapsN2)
	}
}

func TestInteractiveStartInputAndMidFlowUserInputInThread(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()

	s := NewCleanState()
	s.OpenLocalProject(projDir)

	wf := &workflow.Workflow{
		ID:       "wf_thread_wait",
		Name:     "AI 短剧交互等待测试",
		Defaults: workflow.Defaults{Concurrency: 1},
		Nodes: []workflow.Node{
			{
				ID: "n1", Type: "trigger", Label: "故事题材输入", WaitForInput: true,
				InputSchema: []workflow.VarField{
					{Name: "topic", Type: "string", Required: true, Default: "默认旧故事", Description: "短剧故事梗概"},
					{Name: "episode_no", Type: "number", Default: "1", Description: "集数"},
				},
			},
			{ID: "n2", Type: "agent", Label: "大纲规划", Prompt: "根据故事：{{n1.topic}}（第{{n1.episode_no}}集）写大纲"},
			{ID: "n3", Type: "human", HumanKind: "user_input", Label: "补充结局反转", Detail: "请告诉我你想要的结局反转"},
			{ID: "n4", Type: "agent", Label: "终稿剧本", Prompt: "结合用户反转意见：{{n3.input}} 完成剧本"},
		},
		Edges: []workflow.Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
		},
	}
	s.Workflows = append([]*workflow.Workflow{wf}, s.Workflows...)

	// 1. Launch interactively -> opens Thread view immediately and pauses at n1 (start_input)
	initRes := s.StartWorkflowInteractive(wf, "", nil, "hub")
	if initRes.Err != nil || initRes.ThreadID == "" {
		t.Fatalf("StartWorkflowInteractive failed: %+v", initRes)
	}
	if s.View != "thread" || s.ThreadID != initRes.ThreadID {
		t.Fatalf("expected UI to focus new workflow thread %q, got view=%q tid=%q", initRes.ThreadID, s.View, s.ThreadID)
	}

	waitGate := func(wantNode, wantKind string) *WfPendingHumanGate {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if g := s.PendingWorkflowGateForThread(initRes.ThreadID); g != nil && g.NodeID == wantNode {
				if g.HumanKind != wantKind {
					t.Fatalf("expected HumanKind=%q on node %s, got %q", wantKind, wantNode, g.HumanKind)
				}
				return g
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for gate node=%s kind=%s on thread %s", wantNode, wantKind, initRes.ThreadID)
		return nil
	}

	gStart := waitGate("n1", "start_input")
	if gStart.PrimaryField != "topic" {
		t.Fatalf("expected PrimaryField=topic, got %q", gStart.PrimaryField)
	}
	// User replies in bottom Composer just like Claude!
	s.SubmitComposer("赛博修仙：程序员雨夜觉醒灵根")

	// 2. Workflow resumes through n2 and pauses at mid-flow user_input node n3
	_ = waitGate("n3", "user_input")
	s.SubmitComposer("结局加入AI反客为主的终极反转")

	// 3. Wait for workflow thread to complete
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		s.AgentMu.Lock()
		th := s.ActiveThread()
		done := th != nil && th.Status == "done"
		s.AgentMu.Unlock()
		if done {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.AgentMu.Lock()
	th := s.ActiveThread()
	thStatus := ""
	thID := ""
	if th != nil {
		thStatus = th.Status
		thID = th.ID
	}
	s.AgentMu.Unlock()
	if th == nil || thStatus != "done" {
		t.Fatalf("expected workflow thread to reach status=done, got status=%q", thStatus)
	}
	if s.PendingWorkflowGateForThread(thID) != nil {
		t.Fatalf("expected no leftover pending gate after completion")
	}

	// Verify both user inputs propagated cleanly into n2 and n4 snapshots!
	snapsN2 := s.WfNodeSnapshots[wf.ID]["n2"]
	snapsN4 := s.WfNodeSnapshots[wf.ID]["n4"]
	if len(snapsN2) == 0 || !strings.Contains(snapsN2[0].RawText, "赛博修仙：程序员雨夜觉醒灵根") {
		t.Fatalf("expected n2 to receive user story from start_input, got %+v", snapsN2)
	}
	if len(snapsN4) == 0 || !strings.Contains(snapsN4[0].RawText, "结局加入AI反客为主的终极反转") {
		t.Fatalf("expected n4 to receive mid-flow user_input reply, got %+v", snapsN4)
	}

	// 4. Cron trigger MUST NOT block even on a workflow with InputSchema!
	cronRes := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:        s.ProjectID,
		WorkspaceID:      s.Win.Workspace,
		InteractiveHuman: false,
		TriggerSource:    "cron",
		Async:            false,
	})
	if !cronRes.OK || cronRes.Err != nil {
		t.Fatalf("expected cron workflow run to succeed without blocking: %+v", cronRes)
	}

	// 5. Canceling a waiting start_input gate terminates cleanly without leaking gates
	cancelRes := s.StartWorkflowInteractive(wf, "", nil, "canvas")
	deadline = time.Now().Add(3 * time.Second)
	var gCancel *WfPendingHumanGate
	for time.Now().Before(deadline) {
		if g := s.PendingWorkflowGateForThread(cancelRes.ThreadID); g != nil {
			gCancel = g
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if gCancel == nil {
		t.Fatal("expected pending gate for cancel test")
	}
	if !s.SubmitWorkflowGateReply(gCancel.RunID, gCancel.NodeID, "", false, false, true) {
		t.Fatal("failed to cancel pending start_input gate")
	}
	time.Sleep(80 * time.Millisecond)
	if s.PendingWorkflowGateForThread(cancelRes.ThreadID) != nil {
		t.Fatal("expected canceled gate to be removed")
	}
}

func TestActiveAgentPrefsPersistenceAndWorkflowModelInheritance(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMNI_HOME", home)

	s := NewCleanState()
	s.Providers = []*Provider{
		{
			ID: "claude", Kind: "cli", Name: "Claude Code", Status: "ok",
			Models: []agent.ModelInfo{{ID: "claude-sonnet-4-6", Label: "Sonnet 4.6"}},
		},
		{
			ID: "antigravity", Kind: "cli", Name: "Antigravity CLI", Status: "ok",
			Models: []agent.ModelInfo{
				{ID: "gemini-4-neon", Label: "Gemini Neon"},
				{ID: "gemini-4-carbon", Label: "Gemini Carbon"},
			},
		},
	}
	s.LoadActiveAgentPrefs()
	s.SelectAgentProvider("antigravity")
	s.SelectModelForActiveAgent("gemini-4-neon")

	// 1. Fresh state reloads persisted ActiveProv/ActiveModel instead of resetting to claude-sonnet-4-6
	s2 := NewCleanState()
	s2.Providers = s.Providers
	s2.LoadActiveAgentPrefs()
	if s2.ActiveProv != "antigravity" || s2.ActiveModel != "gemini-4-neon" {
		t.Fatalf("expected persisted antigravity/gemini-4-neon, got %s/%s", s2.ActiveProv, s2.ActiveModel)
	}

	// 2. Newly created workflow follows global active model dynamically (no frozen sonnet!)
	wf := s2.CreateWorkflow("ai_short_drama")
	if wf.Defaults.Provider != "" || wf.Defaults.Model != "" {
		t.Fatalf("expected new workflow Defaults.Provider/Model blank to follow global default, got %q/%q", wf.Defaults.Provider, wf.Defaults.Model)
	}
	pID, mID := s2.ResolveWorkflowDefaultModel(wf, "", "")
	if pID != "antigravity" || mID != "gemini-4-neon" {
		t.Fatalf("expected resolved workflow default antigravity/gemini-4-neon, got %s/%s", pID, mID)
	}

	// 3. Legacy workflow with stale cross-provider Defaults.Model ("claude-sonnet-4-6") and blank Defaults.Provider
	// automatically falls back to active provider's model (antigravity/gemini-4-neon) instead of sending sonnet!
	wf.Defaults.Model = "claude-sonnet-4-6"
	pID, mID = s2.ResolveWorkflowDefaultModel(wf, "", "")
	if pID != "antigravity" || mID != "gemini-4-neon" {
		t.Fatalf("expected stale cross-provider default model ignored in favor of active antigravity/gemini-4-neon, got %s/%s", pID, mID)
	}

	// 4. Explicit workflow Defaults.Provider + Defaults.Model strictly overrides global active model
	wf.Defaults.Provider = "claude"
	wf.Defaults.Model = "claude-sonnet-4-6"
	pID, mID = s2.ResolveWorkflowDefaultModel(wf, "", "")
	if pID != "claude" || mID != "claude-sonnet-4-6" {
		t.Fatalf("expected explicit workflow default claude/claude-sonnet-4-6, got %s/%s", pID, mID)
	}

	// 5. Per-node explicit provider without explicit model does not leak workflow's cross-provider model
	node := workflow.Node{ID: "n2", Type: "agent", Provider: "antigravity"}
	np, nm := s2.ResolveWorkflowNodeModel(wf, node, "", "")
	if np != "antigravity" || nm != "gemini-4-neon" {
		t.Fatalf("expected node provider override to resolve antigravity/gemini-4-neon, got %s/%s", np, nm)
	}

	// 6. Settings models.route.chat syncs back into ActiveProv/ActiveModel
	s2.Settings.Set("models.route.chat", "claude|claude-sonnet-4-6")
	if s2.ActiveProv != "claude" || s2.ActiveModel != "claude-sonnet-4-6" {
		t.Fatalf("expected models.route.chat setting to switch active model, got %s/%s", s2.ActiveProv, s2.ActiveModel)
	}
}
