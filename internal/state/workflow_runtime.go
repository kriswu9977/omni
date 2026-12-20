package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"omni/internal/agent"
	"omni/internal/computeruse"
	"omni/internal/i18n"
	"omni/internal/mcp"
	"omni/internal/media"
	"omni/internal/policy"
	"omni/internal/store"
	"omni/internal/view/dock"
	"omni/internal/workflow"
	"omni/internal/workspace"
)

// WorkflowNodeArtifact records the persisted output file and status of one executed DAG node.
type WorkflowNodeArtifact struct {
	Seq         int
	NodeID      string
	Label       string
	Type        string
	Subagent    string
	Status      string // "done" | "warn" | "failed"
	DurationSec float64
	FilePath    string // absolute path on disk
	DisplayPath string // project-relative (when inside project) or absolute path
	Summary     string
}

// WorkflowRunOptions configures an execution of a visual Workflow DAG.
type WorkflowRunOptions struct {
	Thread           *Thread
	MsgID            string
	ProjectID        string
	WorkspaceID      workspace.ID
	ProviderID       string
	Model            string
	PromptOverride   string
	InitialInputs    map[string]any
	PreSeedScope     *workflow.EvalScope
	ResumeFrom       *workflow.Checkpoint
	InteractiveHuman bool
	OpenThread       bool
	TriggerSource    string // "canvas" | "manual" | "cron" | "chat" | "single_node" | "subworkflow"
	Async            bool
	SubDepth         int
	OnSnapshot       func(workflow.NodeRunSnapshot)
	OnFinished       func(res WorkflowRunResult)
}

// WorkflowRunResult holds complete metadata and on-disk artifact paths for a workflow run.
type WorkflowRunResult struct {
	OK               bool
	Err              error
	DurationMs       int64
	OutputDir        string
	DisplayDir       string
	ReportPath       string
	DisplayReport    string
	CheckpointPath   string
	VideoPath        string
	CoverPath        string
	JianyingDraftDir string
	VideoMeta        string
	ThreadID         string
	NodeCount        int
	NodeFiles        []WorkflowNodeArtifact
	EditedFiles      []ChangeFileRef
	SummaryText      string
	MarkdownBody     string
}

// StopWorkflow cancels an actively running Workflow DAG execution if any.
func (s *AppState) StopWorkflow() {
	if s.WfCancel != nil {
		cancel := s.WfCancel
		s.WfCancel = nil
		cancel()
		s.WfRunning = false
		s.Toast("warn", i18n.L("已中断当前工作流执行", "Stopped workflow execution"))
		s.Notify()
	}
}

// OpenArtifactFile opens an on-disk workflow report, markdown link, or generated artifact
// directly inside Omni's Editor content pane without forcing the optional Project File Tree open.
func (s *AppState) OpenArtifactFile(rawPath string, line int) {
	p := strings.TrimSpace(strings.TrimPrefix(rawPath, "file://"))
	if p == "" {
		return
	}
	if line <= 0 {
		line = 1
	}
	// Resolve relative path against active project if needed
	proj := s.ActiveProject()
	absPath := p
	if !filepath.IsAbs(absPath) && proj != nil && proj.Path != "" {
		absPath = filepath.Join(proj.Path, filepath.FromSlash(p))
	}
	if fi, err := os.Stat(absPath); err == nil && fi.IsDir() {
		s.RevealInFinder(absPath)
		return
	}

	openContentOnlyIfEditorClosed := func() {
		if !s.Layout.IsToolVisible(dock.ToolEditor) {
			s.EditorTreeOpen = false
		}
	}

	// If file belongs to an open project on disk, switch/open it as a native workspace file.
	for _, pr := range s.Projects {
		if pr == nil || pr.Path == "" {
			continue
		}
		rel, err := filepath.Rel(pr.Path, absPath)
		if err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			cleanRel := filepath.ToSlash(rel)
			if pr.DiskBacked {
				pr.InvalidateDirCache()
				if raw, rerr := os.ReadFile(absPath); rerr == nil {
					if pr.Files == nil {
						pr.Files = map[string]string{}
					}
					pr.Files[cleanRel] = string(raw)
					delete(s.EditorStates, pr.ID+":"+cleanRel)
				}
			}
			if !s.Layout.IsToolEnabled(dock.ToolEditor) {
				s.Toast("info", absPath)
				return
			}
			openContentOnlyIfEditorClosed()
			if pr.ID != s.ProjectID {
				s.OpenFileInProject(pr.ID, cleanRel, line)
			} else {
				s.OpenFile(cleanRel, line)
			}
			return
		}
	}

	// In-memory / non-disk-backed project file fallback
	if proj != nil && proj.Files != nil {
		cleanRel := filepath.ToSlash(p)
		if _, ok := proj.Files[cleanRel]; ok {
			if !s.Layout.IsToolEnabled(dock.ToolEditor) {
				s.Toast("info", cleanRel)
				return
			}
			openContentOnlyIfEditorClosed()
			s.OpenFile(cleanRel, line)
			return
		}
	}

	// External file (e.g. ~/.omni/workflow-runs/.../SUMMARY.md): load into ExternalFiles and open in Editor.
	if raw, err := os.ReadFile(absPath); err == nil {
		if s.ExternalFiles == nil {
			s.ExternalFiles = map[string]ExternalFile{}
		}
		s.ExternalFiles[absPath] = ExternalFile{
			Path:    absPath,
			Badge:   i18n.L("工作流产物", "Workflow Artifact"),
			Kind:    "artifact",
			Content: string(raw),
		}
		delete(s.EditorStates, s.ProjectID+":"+absPath)
		if !s.Layout.IsToolEnabled(dock.ToolEditor) {
			s.Toast("info", absPath)
			return
		}
		openContentOnlyIfEditorClosed()
		s.OpenFile(absPath, line)
		return
	}
	s.Toast("warn", i18n.L("未找到文件：", "File not found: ")+rawPath)
}

// StartWorkflowInteractive launches wf in Claude-style conversational mode: validates blocking
// errors, switches immediately to the execution thread, and pauses in-thread whenever a start
// trigger or mid-flow human/user_input node requires user input or confirmation.
func (s *AppState) StartWorkflowInteractive(wf *workflow.Workflow, promptOverride string, initialInputs map[string]any, source string) WorkflowRunResult {
	if wf == nil {
		return WorkflowRunResult{Err: fmt.Errorf("workflow is nil")}
	}
	issues := s.CachedWorkflowValidation(wf)
	if workflow.HasBlockingErrors(issues) {
		s.Toast("err", i18n.L("工作流存在阻断性配置错误，请先修复标红节点", "Workflow has blocking validation errors; fix red nodes first"))
		return WorkflowRunResult{Err: fmt.Errorf("workflow has blocking validation errors")}
	}
	return s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:        s.ProjectID,
		WorkspaceID:      s.Win.Workspace,
		PromptOverride:   strings.TrimSpace(promptOverride),
		InitialInputs:    initialInputs,
		InteractiveHuman: true,
		OpenThread:       true,
		TriggerSource:    firstNonEmpty(source, "canvas"),
		Async:            true,
	})
}

// RunWorkflow executes wf topologically, creating a linked run thread if launched from the canvas,
// persisting per-node outputs & SUMMARY.md to disk, and streaming live progress into the UI.
func (s *AppState) RunWorkflow(wf *workflow.Workflow) error {
	if wf == nil {
		return fmt.Errorf("workflow is nil")
	}
	res := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:        s.ProjectID,
		WorkspaceID:      s.Win.Workspace,
		InteractiveHuman: s.RunOnUI != nil,
		TriggerSource:    "canvas",
		Async:            s.RunOnUI != nil,
	})
	return res.Err
}

// ProviderOwnsModel reports whether modelID appears in provID's known model catalog (including effort variants).
func (s *AppState) ProviderOwnsModel(provID, modelID string) bool {
	modelID = strings.TrimSpace(modelID)
	if provID == "" || modelID == "" {
		return false
	}
	p := s.ProviderByID(provID)
	if p == nil {
		return false
	}
	for _, m := range p.Models {
		if m.ID == modelID {
			return true
		}
		for _, v := range m.EffortVariants {
			if v == modelID {
				return true
			}
		}
	}
	return false
}

func (s *AppState) defaultModelForProvider(provID string) string {
	if provID == "" {
		return s.ActiveModel
	}
	if provID == s.ActiveProv && s.ActiveModel != "" {
		return s.ActiveModel
	}
	if s.ProvLastModel != nil && s.ProvLastModel[provID] != "" {
		return s.ProvLastModel[provID]
	}
	if p := s.ProviderByID(provID); p != nil && len(p.Models) > 0 {
		return p.Models[0].ID
	}
	return ""
}

// ResolveWorkflowDefaultModel resolves the workflow-level effective (providerID, modelID),
// honoring explicit workflow Defaults over run-level fallback and active global selection,
// while skipping stale cross-provider model IDs when Defaults.Provider is unset.
func (s *AppState) ResolveWorkflowDefaultModel(wf *workflow.Workflow, optProv, optModel string) (provID, modelID string) {
	defProv := ""
	defModel := ""
	if wf != nil {
		defProv = strings.TrimSpace(wf.Defaults.Provider)
		defModel = strings.TrimSpace(wf.Defaults.Model)
	}
	provID = firstNonEmpty(defProv, strings.TrimSpace(optProv), s.ActiveProv)

	if defModel != "" {
		if defProv != "" {
			return provID, defModel
		}
		p := s.ProviderByID(provID)
		if p == nil || p.Kind == "api" || len(p.Models) == 0 || s.ProviderOwnsModel(provID, defModel) {
			return provID, defModel
		}
	}
	if strings.TrimSpace(optModel) != "" && (strings.TrimSpace(optProv) == "" || strings.TrimSpace(optProv) == provID) {
		p := s.ProviderByID(provID)
		if p == nil || p.Kind == "api" || len(p.Models) == 0 || s.ProviderOwnsModel(provID, optModel) {
			return provID, strings.TrimSpace(optModel)
		}
	}
	return provID, s.defaultModelForProvider(provID)
}

// ResolveWorkflowNodeModel resolves the effective (providerID, modelID) for an Agent node.
// Precedence: Node explicit > Workflow Defaults > Run fallback > Active global selection.
func (s *AppState) ResolveWorkflowNodeModel(wf *workflow.Workflow, n workflow.Node, optProv, optModel string) (provID, modelID string) {
	wfProv, wfModel := s.ResolveWorkflowDefaultModel(wf, optProv, optModel)
	nProv := strings.TrimSpace(n.Provider)
	nModel := strings.TrimSpace(n.Model)

	provID = firstNonEmpty(nProv, wfProv)
	if nModel != "" {
		return provID, nModel
	}
	if nProv == "" || nProv == wfProv {
		if wfModel != "" {
			return provID, wfModel
		}
	}
	return provID, s.defaultModelForProvider(provID)
}

func resolveNodeModelFromSnap(n workflow.Node, wfProv, wfModel string, providers map[string]Provider) (provID, modelID string) {
	nProv := strings.TrimSpace(n.Provider)
	nModel := strings.TrimSpace(n.Model)
	provID = firstNonEmpty(nProv, wfProv)
	if nModel != "" {
		return provID, nModel
	}
	if nProv == "" || nProv == wfProv {
		if wfModel != "" {
			return provID, wfModel
		}
	}
	if p, ok := providers[provID]; ok && len(p.Models) > 0 {
		return provID, p.Models[0].ID
	}
	return provID, wfModel
}

// RunWorkflowWithOptions executes a Workflow DAG with full artifact persistence, real Agent/Shell node execution
// (when running in live GUI or when a test injects AgentDriverFactory), and live Thread progress cards.
func (s *AppState) RunWorkflowWithOptions(wf *workflow.Workflow, opt WorkflowRunOptions) WorkflowRunResult {
	if wf == nil {
		return WorkflowRunResult{Err: fmt.Errorf("workflow is nil")}
	}
	startedAt := time.Now()
	runID := fmt.Sprintf("wfrun_%d", startedAt.UnixNano())
	isSingleNode := opt.TriggerSource == "single_node" || opt.TriggerSource == "subworkflow"
	isCanvas := opt.TriggerSource == "canvas"

	// Only cancel a previous canvas run when launching a new canvas run (never kill unrelated cron/chat runs).
	if isCanvas && s.WfCancel != nil {
		s.WfCancel()
		s.WfCancel = nil
	}

	// Capture read-only snapshots of Workflow + AppState catalogs on caller/UI thread before launching goroutine.
	wfSnap := wf.CloneForRun()
	workflow.NormalizeWorkflow(wfSnap)
	cfgSnap := s.captureWorkflowRunSnapshot(wfSnap)

	// Resolve target project, workspace, and disk working directory
	projID := firstNonEmpty(opt.ProjectID, s.ProjectID)
	if projID == "" && len(s.Projects) > 0 {
		projID = s.Projects[0].ID
	}
	wsID := opt.WorkspaceID
	if wsID == "" {
		wsID = s.Win.Workspace
	}
	workDir := ""
	branch := "main"
	if ws := s.Workspaces[wsID]; ws != nil {
		if ws.Dir != "" {
			workDir = ws.Dir
		}
		if ws.Branch != "" {
			branch = ws.Branch
		}
	}
	var proj *Project
	if projID != "" {
		proj = s.ProjectByID(projID)
		if proj != nil {
			if workDir == "" && proj.DiskBacked && proj.Path != "" {
				workDir = proj.Path
			}
			if branch == "" && proj.Branch != "" {
				branch = proj.Branch
			}
		}
	}

	absDir, displayDir := createWorkflowRunDir(workDir, wf, startedAt)
	reportPath := filepath.Join(absDir, "SUMMARY.md")
	displayReport := filepath.ToSlash(filepath.Join(displayDir, "SUMMARY.md"))

	provID, modelID := s.ResolveWorkflowDefaultModel(wfSnap, opt.ProviderID, opt.Model)
	effort := firstNonEmpty(s.ActiveEffort, "高")

	// Ensure a Thread exists when triggered from Canvas / interactive UI (or reuse caller-supplied Thread from Automation)
	th := opt.Thread
	msgID := opt.MsgID
	if !isSingleNode && th == nil && (opt.OpenThread || opt.TriggerSource == "canvas" || s.RunOnUI != nil || s.AgentDriverFactory != nil) {
		th = &Thread{
			ID:        fmt.Sprintf("th_wf_%d", startedAt.UnixNano()),
			Project:   projID,
			Title:     fmt.Sprintf("[%s] %s · %s", i18n.L("工作流", "Workflow"), wf.Name, startedAt.Format("01-02 15:04:05")),
			Status:    "running",
			Provider:  provID,
			Model:     modelID,
			Effort:    effort,
			Perm:      policy.Auto,
			Env:       "local",
			Workspace: wsID,
			Branch:    branch,
			TimeLabel: i18n.L("运行中", "Running"),
			Unread:    true,
			From:      i18n.L("工作流 · ", "Workflow · ") + wf.Name,
		}
		brief := strings.TrimSpace(firstNonEmpty(opt.PromptOverride, wf.Desc, wf.Name))
		th.Messages = append(th.Messages, ThreadMessage{
			ID:   fmt.Sprintf("m_u_%d", startedAt.UnixNano()),
			Role: "user",
			Text: fmt.Sprintf("[%s · %s]\n%s", startedAt.Format("2006-01-02 15:04:05"), i18n.L("工作流试运行", "Workflow Run"), brief),
		})
		s.Threads = append([]*Thread{th}, s.Threads...)
		if opt.OpenThread {
			s.ActiveWfID = wf.ID
			s.ThreadID = th.ID
			s.View = "thread"
			s.ComposerFocus = true
		}
	}

	if th != nil {
		if msgID == "" {
			msgID = fmt.Sprintf("m_wf_%d", time.Now().UnixNano())
			th.Messages = append(th.Messages, ThreadMessage{
				ID:        msgID,
				Role:      "agent",
				Provider:  provID,
				Model:     modelID,
				Meta:      fmt.Sprintf("%s · %s", i18n.L("工作流执行", "Workflow Run"), wf.Name),
				StartedAt: startedAt,
			})
		}
		th.Status = "running"
		th.RunningStage = fmt.Sprintf(i18n.L("正在执行工作流「%s」…", "Running workflow %q…"), wf.Name)
		th.TimeLabel = i18n.L("运行中", "Running")
		th.RunSeq++
	}

	runCtx, cancel := context.WithCancel(context.Background())
	s.WfRunsMu.Lock()
	if s.WfActiveRuns == nil {
		s.WfActiveRuns = map[string]context.CancelFunc{}
	}
	s.WfActiveRuns[runID] = cancel
	s.WfRunsMu.Unlock()
	if !isSingleNode {
		s.WfCancel = cancel
	}
	if th != nil {
		th.CancelTurn = cancel
	}

	if !isSingleNode {
		s.WfLogOpen = true
		s.WfRunning = true
		s.WfLastRunDir = absDir
		s.WfLastReportPath = reportPath
		s.WfLastVideoPath = ""
		s.WfLastDraftDir = ""
		s.WfLastCheckpointPath = filepath.Join(absDir, "checkpoint.json")
		s.WfLoopEdgeStatus = map[string]string{}
		if s.WfNodeSnapshots == nil {
			s.WfNodeSnapshots = map[string]map[string][]workflow.NodeRunSnapshot{}
		}
		s.WfNodeSnapshots[wf.ID] = map[string][]workflow.NodeRunSnapshot{}
		if th != nil {
			s.WfLastThreadID = th.ID
		}
		ts := startedAt.Format("15:04:05")
		s.WfLogs = []string{
			fmt.Sprintf("[%s] 开始按拓扑顺序运行工作流「%s」(%d 个节点)…", ts, wf.Name, len(wf.Nodes)),
			fmt.Sprintf("[%s] 产物输出目录：%s", ts, displayDir),
		}
		for i := range wf.Nodes {
			wf.Nodes[i].Status = ""
		}
	}
	s.Notify()

	useRealAgents := s.RunOnUI != nil || s.AgentDriverFactory != nil

	execFn := func() WorkflowRunResult {
		defer func() {
			cancel()
			s.WfRunsMu.Lock()
			delete(s.WfActiveRuns, runID)
			s.WfRunsMu.Unlock()
		}()
		return s.executeWorkflowDAG(runCtx, runID, wf, wfSnap, cfgSnap, opt, th, msgID, proj, workDir, absDir, displayDir, reportPath, displayReport, provID, modelID, effort, startedAt, useRealAgents)
	}

	if opt.Async {
		go func() {
			res := execFn()
			if opt.OnFinished != nil {
				s.dispatchAgentUI(func() {
					opt.OnFinished(res)
				})
			}
		}()
		return WorkflowRunResult{
			OK:            true,
			OutputDir:     absDir,
			DisplayDir:    displayDir,
			ReportPath:    reportPath,
			DisplayReport: displayReport,
			ThreadID:      threadIDOf(th),
			NodeCount:     len(wf.Nodes),
		}
	}

	res := execFn()
	if opt.OnFinished != nil {
		opt.OnFinished(res)
	}
	return res
}

func (s *AppState) executeWorkflowDAG(
	ctx context.Context,
	runID string,
	wf *workflow.Workflow,
	wfSnap *workflow.Workflow,
	cfgSnap wfRunConfigSnapshot,
	opt WorkflowRunOptions,
	th *Thread,
	msgID string,
	proj *Project,
	workDir, absDir, displayDir, reportPath, displayReport, provID, modelID, effort string,
	startedAt time.Time,
	useRealAgents bool,
) WorkflowRunResult {
	var (
		mu              sync.Mutex
		nodeSeq         int
		nodeOutputs     = map[string]string{}
		nodeOK          = map[string]bool{}
		nodeMissingEnv  = map[string]bool{}
		nodeArtifacts   = make([]WorkflowNodeArtifact, 0, len(wfSnap.Nodes))
		editedFiles     []ChangeFileRef
		inTokTotal      int64
		outTokTotal     int64
		finalVideoPath  string
		finalCoverPath  string
		finalVideoMeta  string
		finalDramaTitle string
		finalDraftDir   string
		runtimeBrief    = strings.TrimSpace(opt.PromptOverride)
	)
	curMsgID := msgID
	checkpointPath := filepath.Join(absDir, "checkpoint.json")

	evalScope := opt.PreSeedScope
	if evalScope == nil {
		evalScope = workflow.NewEvalScope()
	}
	mcpPool := mcp.NewClientPool()
	defer mcpPool.Close()

	hasExplicitMedia := workflowHasExplicitDramaTools(wfSnap)
	var dramaPipe *media.DramaPipeline
	if isShortDramaWorkflow(wfSnap) {
		dramaPipe = media.NewDramaPipeline(workDir, absDir, s.resolveImageAPIConfig())
		dramaPipe.RunStartedAt = startedAt
		if ep := parseEpisodeNo(opt.InitialInputs["episode_no"]); ep > 0 {
			dramaPipe.EpisodeNo = ep
		}
	}
	dramaInputs := func() (brief, bible, script, storyboard string) {
		mu.Lock()
		defer mu.Unlock()
		brief = firstNonEmpty(runtimeBrief, opt.PromptOverride, nodeOutputs["n1"], wf.Desc)
		bible = nodeOutputs["n2"]
		if hasExplicitMedia {
			script = firstNonEmpty(nodeOutputs["n6"], nodeOutputs["n3"])
			storyboard = firstNonEmpty(nodeOutputs["n7"], nodeOutputs["n4"])
		} else {
			script = nodeOutputs["n3"]
			storyboard = nodeOutputs["n4"]
		}
		return
	}
	dramaInputsFull := func() (seriesID, brief, bible, castDesign, script, storyboard string) {
		mu.Lock()
		defer mu.Unlock()
		if v, ok := opt.InitialInputs["series_id"].(string); ok && strings.TrimSpace(v) != "" {
			seriesID = strings.TrimSpace(v)
		}
		if seriesID == "" {
			if v, ok := evalScope.ResolvePath("n1.series_id", ""); ok && v != nil {
				seriesID = strings.TrimSpace(fmt.Sprintf("%v", v))
			}
		}
		if seriesID == "" {
			seriesID = "series_01"
		}
		brief = firstNonEmpty(runtimeBrief, opt.PromptOverride, nodeOutputs["n1"], wf.Desc)
		bible = nodeOutputs["n2"]
		if hasExplicitMedia {
			castDesign = nodeOutputs["n3"]
			script = firstNonEmpty(nodeOutputs["n6"], nodeOutputs["n3"])
			storyboard = firstNonEmpty(nodeOutputs["n7"], nodeOutputs["n4"])
		} else {
			script = nodeOutputs["n3"]
			storyboard = nodeOutputs["n4"]
		}
		return
	}
	hasRevisionLoop := func(nodeID string) bool {
		for _, e := range wfSnap.Edges {
			if e.From == nodeID && e.IsLoop() {
				return true
			}
		}
		return false
	}

	execEnv := &wfExecEnv{
		runID:         runID,
		wf:            wf,
		wfSnap:        wfSnap,
		opt:           opt,
		workDir:       workDir,
		absDir:        absDir,
		displayDir:    displayDir,
		dramaPipe:     dramaPipe,
		useRealAgents: useRealAgents,
		subDepth:      opt.SubDepth,
		evalScope:     evalScope,
		dramaInputs:   dramaInputsFull,
		setFinalMedia: func(vPath, cPath, vMeta, dTitle, dDir string) {
			mu.Lock()
			if vPath != "" {
				finalVideoPath = vPath
			}
			if cPath != "" {
				finalCoverPath = cPath
			}
			if vMeta != "" {
				finalVideoMeta = vMeta
			}
			if dTitle != "" {
				finalDramaTitle = dTitle
			}
			if dDir != "" {
				finalDraftDir = dDir
			}
			mu.Unlock()
		},
		getFinalMedia: func() (string, string, string, string, string) {
			mu.Lock()
			defer mu.Unlock()
			return finalVideoPath, finalCoverPath, finalVideoMeta, finalDramaTitle, finalDraftDir
		},
		markMissingEnv: func(nodeID string) {
			mu.Lock()
			nodeMissingEnv[nodeID] = true
			mu.Unlock()
		},
		waitHuman: func(hctx context.Context, n workflow.Node, humanKind, detail, ctxText string, previewImgs []string, previewVideo string) (WfHumanDecision, error) {
			return s.waitForInteractiveGate(hctx, runID, wf.ID, wf.Name, threadIDOf(th), n, humanKind, detail, ctxText, nil, hasRevisionLoop(n.ID), previewImgs, previewVideo)
		},
	}

	appendLog := func(line string) {
		s.dispatchAgentUI(func() {
			s.WfLogs = append(s.WfLogs, line)
		})
	}

	upsertThreadStep := func(n workflow.Node, status, roleBadge, resultBadge, outputPreview, filePath string, ok bool, durSec float64, inTok, outTok int64) {
		if th == nil || curMsgID == "" {
			return
		}
		itemID := "wf_node_" + n.ID
		s.dispatchAgentUI(func() {
			var msg *ThreadMessage
			// If a user reply bubble was appended at the end of the thread (after pausing for input),
			// start subsequent new workflow steps in a fresh agent message BELOW the user's bubble (Claude style),
			// while still updating the already-waiting node's own block cleanly in place.
			if status == "running" && len(th.Messages) > 0 && th.Messages[len(th.Messages)-1].Role == "user" {
				newID := fmt.Sprintf("m_wf_%d", time.Now().UnixNano())
				th.Messages = append(th.Messages, ThreadMessage{
					ID:        newID,
					Role:      "agent",
					Provider:  provID,
					Model:     modelID,
					Meta:      fmt.Sprintf("%s · %s", i18n.L("工作流执行", "Workflow Run"), wf.Name),
					StartedAt: time.Now(),
				})
				curMsgID = newID
				th.ScrollToBottomSeq++
			}
			msg = s.findThreadMsg(th, curMsgID)
			if msg == nil {
				return
			}
			blk := s.findOrAppendBlock(msg, itemID, "subagent")
			blk.Title = n.Label
			blk.SubagentType = roleBadge
			blk.SubagentStatus = status
			blk.Result = resultBadge
			blk.ResultOK = ok
			if outputPreview != "" {
				blk.Output = outputPreview
			}
			if filePath != "" {
				blk.Path = filePath
			}
			if durSec > 0 {
				blk.DurationSec = durSec
			}
			if inTok > 0 {
				blk.SubagentTokensIn = inTok
			}
			if outTok > 0 {
				blk.SubagentTokensOut = outTok
			}
			if status == "running" {
				th.RunningStage = fmt.Sprintf(i18n.L("工作流节点：%s…", "Workflow step: %s…"), n.Label)
			} else if status == "wait" {
				th.RunningStage = fmt.Sprintf(i18n.L("等待用户输入：%s…", "Waiting for input: %s…"), n.Label)
			}
		})
	}

	attachThreadStepImages := func(n workflow.Node, refs []agent.ContextRef, folderPath string) {
		if th == nil || curMsgID == "" || len(refs) == 0 {
			return
		}
		itemID := "wf_node_" + n.ID
		refsCopy := append([]agent.ContextRef(nil), refs...)
		s.dispatchAgentUI(func() {
			msg := s.findThreadMsg(th, curMsgID)
			if msg == nil {
				return
			}
			blk := s.findOrAppendBlock(msg, itemID, "subagent")
			blk.MediaImages = refsCopy
			if folderPath != "" {
				blk.FolderPath = folderPath
			}
			th.ScrollToBottomSeq++
		})
	}

	collectUpstreamContext := func(nodeID string) string {
		mu.Lock()
		defer mu.Unlock()
		var parts []string
		for _, e := range wfSnap.Edges {
			if e.To != nodeID || e.IsLoop() {
				continue
			}
			if out, ok := nodeOutputs[e.From]; ok && strings.TrimSpace(out) != "" {
				lbl := e.From
				for _, nd := range wfSnap.Nodes {
					if nd.ID == e.From {
						lbl = fmt.Sprintf("%s (%s)", nd.Label, nd.ID)
						break
					}
				}
				snippet := strings.TrimSpace(out)
				if r := []rune(snippet); len(r) > 2500 {
					snippet = string(r[:2500]) + "\n…[已截断，完整内容见对应节点产物文件]"
				}
				parts = append(parts, fmt.Sprintf("### 来自上游节点：%s\n%s", lbl, snippet))
			}
		}
		return strings.Join(parts, "\n\n")
	}

	writeNodeFile := func(n workflow.Node, seq int, status string, durSec float64, content string) (absFile, dispFile string) {
		slug := sanitizeArtifactSlug(n.ID + "-" + n.Label)
		fileName := fmt.Sprintf("%02d-%s.md", seq, slug)
		absFile = filepath.Join(absDir, fileName)
		dispFile = filepath.ToSlash(filepath.Join(displayDir, fileName))
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("# %02d. %s (`%s`)\n\n", seq, n.Label, n.ID))
		sb.WriteString(fmt.Sprintf("- **工作流**：%s\n", wf.Name))
		sb.WriteString(fmt.Sprintf("- **节点类型**：%s", n.Type))
		if n.SubagentType != "" {
			sb.WriteString(fmt.Sprintf("（子代理角色：`%s`）", n.SubagentType))
		}
		sb.WriteString("\n")
		sb.WriteString(fmt.Sprintf("- **执行状态**：%s · 耗时 %.2fs\n", status, durSec))
		sb.WriteString(fmt.Sprintf("- **记录时间**：%s\n\n", time.Now().Format("2006-01-02 15:04:05")))
		if strings.TrimSpace(n.Prompt) != "" {
			sb.WriteString("## 节点提示词\n\n")
			sb.WriteString(strings.TrimSpace(n.Prompt) + "\n\n")
		} else if strings.TrimSpace(n.Detail) != "" {
			sb.WriteString("## 节点配置 / 命令\n\n```text\n" + strings.TrimSpace(n.Detail) + "\n```\n\n")
		}
		sb.WriteString("## 执行输出\n\n")
		sb.WriteString(strings.TrimSpace(content) + "\n")
		_ = os.WriteFile(absFile, []byte(sb.String()), 0o644)
		return absFile, dispFile
	}

	runOpts := workflow.RunOptions{
		Scope:          evalScope,
		InitialInputs:  opt.InitialInputs,
		CheckpointPath: checkpointPath,
		ResumeFrom:     opt.ResumeFrom,
		OnSnapshot: func(snap workflow.NodeRunSnapshot) {
			// Truncate rawText in memory for 60fps UI safety (full output lives on disk in artifact file)
			uiSnap := snap
			uiSnap.RawText = truncateRunes(uiSnap.RawText, 16000)
			if opt.OnSnapshot != nil {
				opt.OnSnapshot(uiSnap)
			}
			s.dispatchAgentUI(func() {
				if s.WfNodeSnapshots == nil {
					s.WfNodeSnapshots = map[string]map[string][]workflow.NodeRunSnapshot{}
				}
				if s.WfNodeSnapshots[wf.ID] == nil {
					s.WfNodeSnapshots[wf.ID] = map[string][]workflow.NodeRunSnapshot{}
				}
				s.WfNodeSnapshots[wf.ID][uiSnap.NodeID] = append(s.WfNodeSnapshots[wf.ID][uiSnap.NodeID], uiSnap)
			})
		},
	}

	runErr := workflow.ExecuteWithOptions(ctx, wfSnap, runOpts, func(nctx context.Context, n workflow.Node, iter int) (workflow.NodeResult, error) {
		nodeStart := time.Now()
		roleBadge := workflowNodeBadge(n)
		upsertThreadStep(n, "running", roleBadge, "", "", "", true, 0, 0, 0)

		mu.Lock()
		nodeSeq++
		seq := nodeSeq
		mu.Unlock()

		effScope := workflow.EffectiveScope(nctx, evalScope)
		resolvedInputs := workflow.ResolveBindings(n.Inputs, effScope, n.ID)

		var (
			res        = workflow.NodeResult{CostUSD: 0, Inputs: resolvedInputs, Outputs: map[string]any{}}
			outText    string
			stepStatus = "done"
			stepOK     = true
			stepInTok  int64
			stepOutTok int64
		)

		switch n.Type {
		case "trigger":
			brief := strings.TrimSpace(firstNonEmpty(opt.PromptOverride, n.Detail, wfSnap.Desc, wfSnap.Name))
			for _, f := range n.InputSchema {
				if f.Name != "" && f.Default != "" {
					res.Outputs[f.Name] = coerceGateFieldValue(f.Type, f.Default)
				}
			}
			for k, v := range opt.InitialInputs {
				res.Outputs[k] = v
			}
			primaryField := pickPrimaryInputField(n.InputSchema)
			if strings.TrimSpace(opt.PromptOverride) != "" && len(n.InputSchema) > 0 {
				if _, exists := opt.InitialInputs[primaryField]; !exists {
					res.Outputs[primaryField] = strings.TrimSpace(opt.PromptOverride)
				}
			}

			shouldWaitStart := opt.InteractiveHuman &&
				opt.TriggerSource != "cron" && opt.TriggerSource != "single_node" && opt.TriggerSource != "subworkflow" && opt.TriggerSource != "webhook" &&
				len(opt.InitialInputs) == 0 && strings.TrimSpace(opt.PromptOverride) == "" &&
				workflow.NodeNeedsStartInput(n)

			userRawInput := strings.TrimSpace(opt.PromptOverride)
			if shouldWaitStart {
				waitDetail := firstNonEmpty(n.Detail, wfSnap.Desc, i18n.L("请在下方输入框输入本次任务内容，按 Enter 发送后继续执行", "Enter your input below and press Enter to continue"))
				upsertThreadStep(n, "wait", roleBadge, i18n.L("等待输入", "Waiting"), waitDetail, "", true, 0, 0, 0)
				dec, herr := s.waitForInteractiveGate(nctx, runID, wf.ID, wf.Name, threadIDOf(th), n, "start_input", waitDetail, "", n.InputSchema, false, nil, "")
				if herr != nil {
					return res, herr
				}
				if dec.Canceled {
					return res, context.Canceled
				}
				for k, v := range dec.Inputs {
					res.Outputs[k] = v
				}
				if dec.Feedback != "" {
					userRawInput = strings.TrimSpace(dec.Feedback)
					if len(n.InputSchema) > 0 && primaryField != "" {
						if curVal, ok := res.Outputs[primaryField]; !ok || strings.TrimSpace(fmt.Sprintf("%v", curVal)) == "" {
							res.Outputs[primaryField] = userRawInput
						}
					}
				}
				if len(dec.Inputs) > 0 {
					evalScope.SetInitialInputs(dec.Inputs)
					if dramaPipe != nil {
						if ep := parseEpisodeNo(dec.Inputs["episode_no"]); ep > 0 {
							dramaPipe.EpisodeNo = ep
						}
					}
				}
			}

			if len(n.InputSchema) > 0 && primaryField != "" {
				if v, ok := res.Outputs[primaryField]; ok && v != nil {
					if sVal := strings.TrimSpace(fmt.Sprintf("%v", v)); sVal != "" {
						brief = sVal
					}
				}
			} else if userRawInput != "" {
				brief = userRawInput
			}
			if t, ok := res.Outputs["topic"].(string); ok && strings.TrimSpace(t) != "" && opt.PromptOverride == "" {
				brief = strings.TrimSpace(t)
			}
			if userRawInput == "" {
				userRawInput = brief
			}
			res.Outputs["brief"] = brief
			res.Outputs["input"] = userRawInput
			// Sync short-drama duration budget, single-clip range (1-15s), and continuity mode into DramaPipeline
			durSummary := ""
			if dramaPipe != nil {
				if ep := parseEpisodeNo(res.Outputs["episode_no"]); ep > 0 {
					dramaPipe.EpisodeNo = ep
				}
				if td, ok := res.Outputs["target_duration"]; ok && td != nil {
					if secs := media.ParseDurationSeconds(fmt.Sprintf("%v", td), 0); secs > 0 {
						dramaPipe.TargetDurationSec = secs
						res.Outputs["target_duration_sec"] = secs
					}
				}
				if cr, ok := res.Outputs["clip_duration_range"]; ok && cr != nil {
					lo, hi := media.ParseClipDurationRange(fmt.Sprintf("%v", cr), 5.0, 10.0)
					dramaPipe.ClipMinSec = lo
					dramaPipe.ClipMaxSec = hi
					res.Outputs["clip_min_sec"] = lo
					res.Outputs["clip_max_sec"] = hi
				}
				if cm, ok := res.Outputs["continuity_mode"]; ok && cm != nil {
					if sMode := strings.TrimSpace(fmt.Sprintf("%v", cm)); sMode != "" {
						dramaPipe.ContinuityMode = sMode
					}
				}
				if dramaPipe.TargetDurationSec > 0 {
					durSummary = fmt.Sprintf("\n目标总时长：%.0fs（单段 %.0f–%.0fs · 连贯模式：%s）",
						dramaPipe.TargetDurationSec, dramaPipe.ClipMinSec, dramaPipe.ClipMaxSec, firstNonEmpty(dramaPipe.ContinuityMode, "tail_chain"))
				}
			}
			mu.Lock()
			if strings.TrimSpace(brief) != "" {
				runtimeBrief = brief
			}
			mu.Unlock()
			outText = fmt.Sprintf("触发方式：%s\n任务输入：%s%s\n工作目录：%s\n产物输出目录：%s",
				firstNonEmpty(opt.TriggerSource, "manual"), brief, durSummary, firstNonEmpty(workDir, "(无本地目录)"), displayDir)
			res.Output = firstNonEmpty(firstLineSummary(brief, 120), fmt.Sprintf("触发器「%s」已启动", n.Label))

		case "agent":
			renderedPrompt := workflow.RenderTemplate(firstNonEmpty(n.Prompt, n.Detail, n.Label), effScope, n.ID)
			if !useRealAgents {
				// Fast deterministic mode for headless unit tests without an injected driver
				outText = fmt.Sprintf("节点「%s」(%s) 已按指令完成：\n%s", n.Label, roleBadge, firstNonEmpty(renderedPrompt, wfSnap.Desc))
				res.Output = fmt.Sprintf("Agent 节点「%s」执行完成", n.Label)
				res.CostUSD = 0.02
			} else {
				nodeProvID, nodeModel := resolveNodeModelFromSnap(n, provID, modelID, cfgSnap.Providers)
				nodeEffort := firstNonEmpty(n.Effort, effort, "高")

				var prov *Provider
				var overrideKey string
				if n.ModelOverride != nil && strings.TrimSpace(n.ModelOverride.BaseURL) != "" {
					proto := firstNonEmpty(n.ModelOverride.Protocol, "openai")
					ephemeral := Provider{
						ID:       "wf_custom_" + n.ID,
						Name:     fmt.Sprintf("Custom (%s)", firstNonEmpty(nodeModel, n.Label)),
						Kind:     "api",
						Protocol: proto,
						BaseURL:  strings.TrimSpace(n.ModelOverride.BaseURL),
						Models:   []agent.ModelInfo{{ID: nodeModel, Label: nodeModel}},
					}
					prov = &ephemeral
					overrideKey = cfgSnap.NodeAPIKeys[n.ID]
					nodeProvID = ephemeral.ID
				} else if p, ok := cfgSnap.Providers[nodeProvID]; ok {
					cp := p
					prov = &cp
				} else {
					prov = s.ProviderByID(nodeProvID)
				}

				drv, _, diagTitle, diagDetail := s.buildAgentDriverWithKey(prov, overrideKey)
				if drv == nil {
					err := fmt.Errorf("%s: %s", diagTitle, diagDetail)
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, err.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), err.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type, Subagent: n.SubagentType,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: err.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					return res, err
				}

				subDef, hasSub := agent.FindSubagentDef(s.AvailableSubagents(), n.SubagentType)
				needsWrite := workflowNodeNeedsWrite(n)
				perm := resolveNodePermission(n, needsWrite, hasSub && subDef.ReadOnly)
				planMode := !needsWrite && n.SubagentType == "plan"

				upstream := collectUpstreamContext(n.ID)
				var promptSB strings.Builder
				promptSB.WriteString(fmt.Sprintf("# 工作流节点：%s (%s)\n", n.Label, n.ID))
				promptSB.WriteString(fmt.Sprintf("- 所属工作流：%s\n", wfSnap.Name))
				promptSB.WriteString(fmt.Sprintf("- 工作目录：%s\n", firstNonEmpty(workDir, ".")))
				promptSB.WriteString(fmt.Sprintf("- 本次运行产物目录：%s（绝对路径：%s）\n", displayDir, absDir))
				mu.Lock()
				effectiveBrief := runtimeBrief
				mu.Unlock()
				if strings.TrimSpace(effectiveBrief) != "" {
					promptSB.WriteString("\n## 任务输入\n" + strings.TrimSpace(effectiveBrief) + "\n")
				}
				if len(resolvedInputs) > 0 {
					if ib, err := json.MarshalIndent(resolvedInputs, "", "  "); err == nil {
						promptSB.WriteString("\n## 绑定入参 (Inputs)\n```json\n" + string(ib) + "\n```\n")
					}
				}
				if upstream != "" {
					promptSB.WriteString("\n## 上游节点输出\n" + upstream + "\n")
				}
				promptSB.WriteString("\n## 本节点具体指令\n")
				promptSB.WriteString(renderedPrompt + "\n")
				if schemaBlock := buildNodeOutputSchemaPrompt(n.OutputSchema); schemaBlock != "" {
					promptSB.WriteString(schemaBlock)
				}
				promptSB.WriteString(fmt.Sprintf("\n## 交付要求\n1. 若本节点要求生成文档/脚本/JSON/字幕等文件，请直接创建写入到项目目录或 `%s/` 中。\n2. 你的最终文字输出也会自动归档为该节点的 Markdown 产物文件，请给出完整可直接使用的内容，并在末尾列出本次新增或修改的文件路径。\n", displayDir))

				rolePrompt := strings.TrimSpace(workflow.RenderTemplate(n.SystemPrompt, effScope, n.ID))
				if hasSub && strings.TrimSpace(subDef.SystemPrompt) != "" {
					if rolePrompt != "" {
						rolePrompt = strings.TrimSpace(subDef.SystemPrompt) + "\n\n" + rolePrompt
					} else {
						rolePrompt = strings.TrimSpace(subDef.SystemPrompt)
					}
				}
				sysPrompt := agent.BuildSystemPrompt(workDir, planMode, perm == policy.ReadOnly, nil)
				if rolePrompt != "" {
					sysPrompt = rolePrompt + "\n\n" + sysPrompt
				}

				// Global Computer Use inheritance (zero per-node toggle!)
				var activeCU *computeruse.Controller
				if cfgSnap.ComputerUseActive {
					activeCU = s.ComputerUse
					sysPrompt = agent.AppendComputerUsePrompt(sysPrompt, perm == policy.ReadOnly || planMode)
				}

				// Per-node MCP binding injection
				var extTools []agent.ExternalTool
				var mcpCfgPath string
				cleanupMCPCfg := func() {}
				if len(n.MCPBindings) > 0 {
					if prov != nil && prov.Kind == "api" {
						var note string
						extTools, note = cfgSnap.buildNodeMCPExternalTools(nctx, mcpPool, n.MCPBindings)
						sysPrompt += note
					} else if strings.EqualFold(nodeProvID, "claude") {
						mcpCfgPath, cleanupMCPCfg = cfgSnap.writeScopedClaudeMCPConfig(n.MCPBindings)
					} else {
						_, note := cfgSnap.buildNodeMCPExternalTools(nctx, mcpPool, n.MCPBindings)
						sysPrompt += note
					}
				}
				defer cleanupMCPCfg()

				effectiveModel := nodeModel
				if prov != nil && prov.Kind != "api" {
					effectiveModel = s.ResolveEffectiveModelID(nodeProvID, nodeModel, nodeEffort)
				}

				var tempOverride *float64
				var maxTokOverride int
				if n.ModelOverride != nil {
					tempOverride = n.ModelOverride.Temperature
					maxTokOverride = n.ModelOverride.MaxTokens
				}

				var textBuf strings.Builder
				var localEdited []ChangeFileRef
				sessOpts := agent.StartOptions{
					ThreadID:      threadIDOf(th),
					ProviderID:    nodeProvID,
					BinPath:       provBinPath(prov),
					ExtraPATH:     cfgSnap.ExtraPATH,
					Workdir:       workDir,
					Model:         effectiveModel,
					Effort:        agent.Effort(nodeEffort),
					Temperature:   tempOverride,
					MaxTokens:     maxTokOverride,
					Permission:    perm,
					PlanMode:      planMode,
					AllowedTools:  agent.NormalizeNodeTools(n.Tools),
					ComputerUse:   activeCU,
					SubagentDepth: 1,
					ExternalTools: extTools,
					MCPConfigPath: mcpCfgPath,
					SystemPrompt:  sysPrompt,
					RolePrompt:    rolePrompt,
					Policy:        s.Policy,
					MaxSteps:      12,
					OnEvent: func(ev agent.Event) {
						switch ev.Kind {
						case agent.EvItemDelta:
							if ev.ItemKind == "" || ev.ItemKind == "text" {
								textBuf.WriteString(ev.Text)
							}
						case agent.EvItemCompleted:
							if (ev.ItemKind == "" || ev.ItemKind == "text") && textBuf.Len() == 0 && ev.Text != "" {
								textBuf.WriteString(ev.Text)
							}
							if ev.ItemKind == "edit" && ev.Path != "" {
								localEdited = mergeChangeFileRef(localEdited, ChangeFileRef{
									Path: ev.Path, Added: ev.Added, Removed: ev.Removed,
								})
							}
						case agent.EvUsageReported:
							stepInTok += ev.InputTok
							stepOutTok += ev.OutputTok
						}
					},
				}

				sess, serr := drv.Start(nctx, sessOpts)
				if serr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, serr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), serr.Error(), absF, false, dur, stepInTok, stepOutTok)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type, Subagent: n.SubagentType,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: serr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					return res, serr
				}
				sendErr := sess.Send(nctx, agent.UserTurn{Text: promptSB.String()})
				_ = sess.Close()
				if sendErr != nil {
					dur := time.Since(nodeStart).Seconds()
					errTxt := sendErr.Error()
					if strings.TrimSpace(textBuf.String()) != "" {
						errTxt = strings.TrimSpace(textBuf.String()) + "\n\n[Error] " + errTxt
					}
					absF, dispF := writeNodeFile(n, seq, "failed", dur, errTxt)
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), errTxt, absF, false, dur, stepInTok, stepOutTok)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type, Subagent: n.SubagentType,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: sendErr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					return res, sendErr
				}

				outText = strings.TrimSpace(textBuf.String())
				if outText == "" {
					outText = fmt.Sprintf("Agent 节点「%s」已完成执行（无额外文本输出）。", n.Label)
				}
				// Extract structured JSON object fields into EvalScope (nX.<key> + nX.json)
				if obj, ok := workflow.ExtractJSONObject(outText); ok {
					res.Outputs["json"] = obj
					for k, v := range obj {
						res.Outputs[k] = v
					}
				}
				res.Output = firstLineSummary(outText, 120)
				res.CostUSD = s.ResolveModelCostUSD(prov, effectiveModel, stepInTok, stepOutTok)
				res.TokensIn = stepInTok
				res.TokensOut = stepOutTok
				mu.Lock()
				for _, ef := range localEdited {
					editedFiles = mergeChangeFileRef(editedFiles, ef)
				}
				inTokTotal += stepInTok
				outTokTotal += stepOutTok
				mu.Unlock()
			}

			// Persist drama text deliverables cleanly; legacy v1 workflows (without explicit media tools) keep backward-compatible hooks.
			if dramaPipe != nil {
				if hasExplicitMedia {
					switch n.ID {
					case "n2":
						_ = ensureDramaTextFile(filepath.Join(dramaPipe.DramaDir, "bible.md"), outText, startedAt)
					case "n3":
						seriesID, brief, bible, _, _, _ := dramaInputsFull()
						cd := dramaPipe.EnsureCastDesign(seriesID, brief, bible, outText)
						if cd != nil {
							res.Outputs["character_count"] = len(cd.Characters)
							res.Outputs["scene_count"] = len(cd.Scenes)
						}
					case "n6":
						_ = ensureDramaTextFile(filepath.Join(dramaPipe.DramaDir, "ep01_script.md"), outText, startedAt)
					case "n7":
						brief, bible, script, _ := dramaInputs()
						sb := dramaPipe.EnsureStoryboard(brief, bible, script, outText)
						mu.Lock()
						finalDramaTitle = sb.Title
						mu.Unlock()
						res.Outputs["title"] = sb.Title
						res.Outputs["episode"] = sb.Episode
					}
				} else {
					switch n.ID {
					case "n2":
						_ = ensureDramaTextFile(filepath.Join(dramaPipe.DramaDir, "bible.md"), outText, startedAt)
					case "n3":
						_ = ensureDramaTextFile(filepath.Join(dramaPipe.DramaDir, "ep01_script.md"), outText, startedAt)
					case "n4":
						brief, bible, script, _ := dramaInputs()
						sb := dramaPipe.EnsureStoryboard(brief, bible, script, outText)
						mu.Lock()
						finalDramaTitle = sb.Title
						mu.Unlock()
					case "n5":
						brief, bible, script, storyboard := dramaInputs()
						if kfRes, kerr := dramaPipe.RunKeyframesStage(nctx, brief, bible, script, storyboard); kerr == nil {
							mu.Lock()
							finalCoverPath = kfRes.CoverPath
							mu.Unlock()
							kfDir := filepath.Join(dramaPipe.AssetsDir, "keyframes")
							if len(kfRes.KeyframePaths) > 0 {
								kfDir = filepath.Dir(kfRes.KeyframePaths[0])
							}
							outText += fmt.Sprintf("\n\n---\n### 已自动渲染 9:16 分镜关键帧图（%d 张）\n- 渲染引擎：%s\n- 关键帧目录：`%s`\n- 短剧海报封面：`%s`\n",
								len(kfRes.KeyframePaths), kfRes.EngineLabel, displayRelOrAbs(workDir, kfDir), displayRelOrAbs(workDir, kfRes.CoverPath))
							res.Output = fmt.Sprintf("已生成 %d 张 9:16 关键帧图 (%s)", len(kfRes.KeyframePaths), kfRes.EngineLabel)
							var imgPaths []string
							if kfRes.CoverPath != "" {
								imgPaths = append(imgPaths, kfRes.CoverPath)
							}
							imgPaths = append(imgPaths, kfRes.KeyframePaths...)
							attachThreadStepImages(n, BuildWorkflowImageRefs(dramaPipe, imgPaths), kfDir)
						}
					case "n7":
						brief, bible, script, storyboard := dramaInputs()
						if aRes, aerr := dramaPipe.RunAudioStage(nctx, brief, bible, script, storyboard); aerr == nil {
							outText += fmt.Sprintf("\n\n---\n### 已自动合成配音、BGM 与字幕\n- 配音引擎：%s\n- 总时长：%.1fs（%d 个镜头）\n- 混音音轨：`%s`\n- 字幕文件：`%s`\n",
								aRes.TTSEngine, aRes.TotalDurSec, aRes.ShotAudioCnt, displayRelOrAbs(workDir, aRes.MasterWAVPath), displayRelOrAbs(workDir, aRes.SRTPath))
							res.Output = fmt.Sprintf("已合成 %.1fs 配音+BGM 与 SRT 字幕", aRes.TotalDurSec)
						}
					}
				}
			}

		case "tool":
			tc := n.ToolCfg
			kind := "shell"
			if tc != nil && tc.Kind != "" {
				kind = tc.Kind
			}
			cmdStr := strings.TrimSpace(n.Detail)
			if tc != nil && strings.TrimSpace(tc.Command) != "" {
				cmdStr = strings.TrimSpace(tc.Command)
			}

			switch {
			case kind == "image_gen":
				fields, tOut, tSum, tCost, terr := s.executeWorkflowImageGenTool(nctx, n, iter, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				res.CostUSD += tCost
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}
				if imgPaths := toStringSliceAny(fields["images"]); len(imgPaths) > 0 {
					folder := filepath.Dir(imgPaths[0])
					if execEnv.dramaPipe != nil && n.ToolCfg != nil && (n.ToolCfg.MediaMode == "character_sheet" || n.ToolCfg.MediaMode == "scene_concept") {
						folder = execEnv.dramaPipe.AssetsDir
					}
					attachThreadStepImages(n, BuildWorkflowImageRefs(execEnv.dramaPipe, imgPaths), folder)
				} else if pStr, ok := fields["image_path"].(string); ok && strings.TrimSpace(pStr) != "" {
					attachThreadStepImages(n, BuildWorkflowImageRefs(execEnv.dramaPipe, []string{pStr}), filepath.Dir(pStr))
				}

			case kind == "video_gen":
				fields, tOut, tSum, tCost, terr := s.executeWorkflowVideoGenTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				res.CostUSD += tCost
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "tts_audio":
				fields, tOut, tSum, terr := s.executeWorkflowTTSAudioTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "video_edit":
				fields, tOut, tSum, tStatus, tOK, terr := s.executeWorkflowVideoEditTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if tStatus != "" {
					stepStatus = tStatus
				}
				stepOK = tOK
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "platform_publish":
				fields, tOut, tSum, terr := s.executeWorkflowPlatformPublishTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "browser":
				fields, tOut, tSum, tStatus, tOK, terr := s.executeWorkflowBrowserTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if tStatus != "" {
					stepStatus = tStatus
				}
				stepOK = tOK
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "subworkflow":
				fields, tOut, tSum, terr := s.executeWorkflowSubworkflowTool(nctx, n, execEnv)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(tOut, n.Label)
				res.Output = firstNonEmpty(tSum, n.Label)
				if terr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+terr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), terr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: terr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, terr
				}

			case kind == "drama" || (!hasExplicitMedia && dramaPipe != nil && (isDramaClipsTool(workDir, n, cmdStr) || isDramaMasterTool(workDir, n, cmdStr))):
				if dramaPipe != nil && isDramaClipsTool(workDir, n, cmdStr) {
					brief, bible, script, storyboard := dramaInputs()
					msg, perr := dramaPipe.RunClipsPrepStage(nctx, brief, bible, script, storyboard)
					if perr != nil {
						stepOK = false
						stepStatus = "warn"
						res.Outputs["exitCode"] = 1
						outText = "分镜视觉与运镜轨道准备提示：" + perr.Error()
						res.Output = perr.Error()
					} else {
						res.Outputs["exitCode"] = 0
						outText = msg
						res.Output = firstLineSummary(msg, 100)
					}
				} else if dramaPipe != nil && isDramaMasterTool(workDir, n, cmdStr) {
					brief, bible, script, storyboard := dramaInputs()
					if !useRealAgents {
						_, _ = dramaPipe.RunKeyframesStage(nctx, brief, bible, script, storyboard)
						aRes, _ := dramaPipe.RunAudioStage(nctx, brief, bible, script, storyboard)
						res.Outputs["exitCode"] = 0
						outText = fmt.Sprintf("短剧媒资已就绪（离线单测快速模式）：混音 `%s`、字幕 `%s`。", displayRelOrAbs(workDir, aRes.MasterWAVPath), displayRelOrAbs(workDir, aRes.SRTPath))
						res.Output = "短剧媒资与字幕准备完成"
					} else {
						cRes, cerr := dramaPipe.RunMasterMP4Stage(nctx, brief, bible, script, storyboard)
						if cerr != nil {
							stepOK = false
							stepStatus = "warn"
							res.Outputs["exitCode"] = 1
							mu.Lock()
							nodeMissingEnv[n.ID] = true
							mu.Unlock()
							outText = fmt.Sprintf("原生视频编码提示：`%v`\n\n（所有分镜关键帧 PNG、配音 WAV 与 SRT 字幕均已成功保存在 `%s`。）", cerr, displayRelOrAbs(workDir, dramaPipe.AssetsDir))
							res.Output = "视频编码提示：" + firstLineSummary(cerr.Error(), 80)
						} else {
							sizeMB := float64(cRes.SizeBytes) / (1024.0 * 1024.0)
							metaStr := fmt.Sprintf("9:16 · %d×%d · %dfps H.264+AAC · %.1fs · %.2f MB", cRes.Width, cRes.Height, cRes.FPS, cRes.Duration, sizeMB)
							mu.Lock()
							finalVideoPath = dramaPipe.FinalMP4Path
							if cRes.Cover != "" {
								finalCoverPath = cRes.Cover
							}
							finalVideoMeta = metaStr
							if dramaPipe.Storyboard != nil && dramaPipe.Storyboard.Title != "" {
								finalDramaTitle = dramaPipe.Storyboard.Title
							}
							mu.Unlock()
							res.Outputs["exitCode"] = 0
							outText = fmt.Sprintf("### 短剧成片封装完成（真实可播放 MP4）\n- 成片路径：`%s`\n- 运行目录备份：`%s`\n- 海报封面：`%s`\n- 规格参数：%s\n- 镜头数量：%d 个（含运镜动画 + 多角色配音 + 立体声 BGM + 烧录字幕）",
								displayRelOrAbs(workDir, dramaPipe.FinalMP4Path),
								displayRelOrAbs(workDir, dramaPipe.RunMP4Path),
								displayRelOrAbs(workDir, cRes.Cover),
								metaStr, cRes.Shots)
							res.Output = fmt.Sprintf("成片 MP4 已生成 (%.1fs · %.2f MB)", cRes.Duration, sizeMB)
						}
					}
				} else {
					res.Outputs["exitCode"] = 0
					outText = fmt.Sprintf("短剧工具节点「%s」：%s", n.Label, firstNonEmpty(cmdStr, "完成"))
					res.Output = outText
				}

			case kind == "script":
				timeoutSec := 30
				if n.ErrorPolicy != nil && n.ErrorPolicy.TimeoutSec > 0 {
					timeoutSec = n.ErrorPolicy.TimeoutSec
				}
				perm := resolveNodePermission(n, true, false)
				sres, serr := s.ExecuteWorkflowScript(nctx, tc, workDir, resolvedInputs, effScope, n.ID, timeoutSec, perm)
				res.Outputs["exitCode"] = sres.ExitCode
				res.Outputs["stdout"] = sres.Stdout
				res.Outputs["stderr"] = sres.Stderr
				res.Outputs["ok"] = sres.OK
				if sres.JSON != nil {
					res.Outputs["json"] = sres.JSON
				}
				for k, v := range sres.Fields {
					res.Outputs[k] = v
				}
				outText = fmt.Sprintf("自定义脚本 (%s/%s · exit %d)：\n```text\n%s\n```",
					firstNonEmpty(tc.ScriptLang, "python"), firstNonEmpty(tc.ScriptSource, "inline"), sres.ExitCode, truncateRunes(firstNonEmpty(sres.Output, sres.Stderr), 4000))
				res.Output = firstLineSummary(firstNonEmpty(sres.Output, sres.Stderr, "(exit 0)"), 120)
				if serr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+serr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), serr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: serr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, serr
				}

			case kind == "http":
				timeoutSec := 30
				if n.ErrorPolicy != nil && n.ErrorPolicy.TimeoutSec > 0 {
					timeoutSec = n.ErrorPolicy.TimeoutSec
				}
				fields, hText, herr := executeWorkflowHTTPTool(nctx, tc, effScope, n.ID, timeoutSec, cfgSnap.HTTPClient)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(hText, fmt.Sprintf("HTTP %s %s", tc.Method, tc.URL))
				res.Output = firstLineSummary(outText, 120)
				if herr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+herr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), herr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: herr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, herr
				}

			case kind == "sql":
				fields, sqlOut, serr := executeWorkflowSQLTool(nctx, tc, cfgSnap, effScope, n.ID)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(sqlOut, tc.SQL)
				res.Output = firstLineSummary(outText, 120)
				if serr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+serr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), serr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: serr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, serr
				}

			case kind == "mcp":
				fields, mcpOut, merr := executeWorkflowMCPTool(nctx, tc, cfgSnap, mcpPool, effScope, n.ID)
				for k, v := range fields {
					res.Outputs[k] = v
				}
				outText = firstNonEmpty(mcpOut, tc.MCPToolName)
				res.Output = firstLineSummary(outText, 120)
				if merr != nil {
					dur := time.Since(nodeStart).Seconds()
					absF, dispF := writeNodeFile(n, seq, "failed", dur, outText+"\n\nError: "+merr.Error())
					upsertThreadStep(n, "failed", roleBadge, i18n.L("失败", "Failed"), merr.Error(), absF, false, dur, 0, 0)
					mu.Lock()
					nodeOK[n.ID] = false
					nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
						Seq: seq, NodeID: n.ID, Label: n.Label, Type: n.Type,
						Status: "failed", DurationSec: dur, FilePath: absF, DisplayPath: dispF, Summary: merr.Error(),
					})
					mu.Unlock()
					res.ArtifactPath = absF
					res.RawText = outText
					return res, merr
				}

			default: // shell
				renderedCmd := strings.TrimSpace(workflow.RenderTemplate(cmdStr, effScope, n.ID))
				if !useRealAgents || renderedCmd == "" || !looksLikeShellCommand(renderedCmd) {
					res.Outputs["exitCode"] = 0
					res.Outputs["stdout"] = renderedCmd
					res.Outputs["stderr"] = ""
					outText = fmt.Sprintf("工具节点「%s」：%s", n.Label, firstNonEmpty(renderedCmd, "完成"))
					res.Output = outText
				} else {
					timeout := 60 * time.Second
					if n.ErrorPolicy != nil && n.ErrorPolicy.TimeoutSec > 0 {
						timeout = time.Duration(n.ErrorPolicy.TimeoutSec) * time.Second
					}
					tctx, tcancel := context.WithTimeout(nctx, timeout)
					var cmd *exec.Cmd
					if runtime.GOOS == "windows" {
						cmd = exec.CommandContext(tctx, "cmd.exe", "/C", renderedCmd)
					} else {
						cmd = exec.CommandContext(tctx, "sh", "-c", renderedCmd)
					}
					configureProcessGroup(cmd)
					targetDir := workDir
					if tc != nil && strings.TrimSpace(tc.WorkDir) != "" {
						wd := strings.TrimSpace(workflow.RenderTemplate(tc.WorkDir, effScope, n.ID))
						if filepath.IsAbs(wd) {
							targetDir = wd
						} else if workDir != "" {
							targetDir = filepath.Join(workDir, wd)
						}
					}
					if targetDir != "" {
						if fi, serr := os.Stat(targetDir); serr == nil && fi.IsDir() {
							cmd.Dir = targetDir
						}
					}
					stdoutBuf := &cappedBuffer{maxBytes: 2 * 1024 * 1024}
					stderrBuf := &cappedBuffer{maxBytes: 2 * 1024 * 1024}
					cmd.Stdout = stdoutBuf
					cmd.Stderr = stderrBuf
					cerr := cmd.Run()
					tcancel()
					stdoutStr := strings.TrimSpace(stdoutBuf.String())
					stderrStr := strings.TrimSpace(stderrBuf.String())
					combined := strings.TrimSpace(stdoutStr + "\n" + stderrStr)
					exitCode := 0
					if cerr != nil {
						var exitErr *exec.ExitError
						if errors.As(cerr, &exitErr) {
							exitCode = exitErr.ExitCode()
						} else {
							exitCode = 1
						}
					}
					res.Outputs["exitCode"] = exitCode
					res.Outputs["stdout"] = stdoutStr
					res.Outputs["stderr"] = stderrStr
					if cerr != nil {
						stepOK = false
						res.Outputs["ok"] = false
						missingEnv := isMissingToolOrScriptErr(combined)
						if missingEnv {
							stepStatus = "warn"
							outText = fmt.Sprintf("命令：`%s`\n\n**跳过 / 本地缺少依赖脚本或命令**：\n```text\n%s\n```\n（需先在项目中配置对应脚本或安装本地工具后再执行此渲染步骤）", renderedCmd, firstNonEmpty(combined, cerr.Error()))
							res.Output = fmt.Sprintf("缺少本地脚本/工具，已记录跳过 (%s)", firstLineSummary(firstNonEmpty(combined, cerr.Error()), 80))
						} else {
							stepStatus = "warn"
							outText = fmt.Sprintf("命令：`%s`\n\n**执行返回非零退出码** (`%d`)：\n```text\n%s\n```", renderedCmd, exitCode, firstNonEmpty(combined, cerr.Error()))
							res.Output = fmt.Sprintf("命令退出失败 (%d)：%s", exitCode, firstLineSummary(firstNonEmpty(combined, cerr.Error()), 80))
						}
						mu.Lock()
						nodeMissingEnv[n.ID] = missingEnv
						mu.Unlock()
					} else {
						res.Outputs["ok"] = true
						outText = fmt.Sprintf("命令：`%s`\n\n```text\n%s\n```", renderedCmd, firstNonEmpty(combined, "(exit 0, no output)"))
						res.Output = fmt.Sprintf("命令执行成功：%s", firstLineSummary(firstNonEmpty(combined, renderedCmd), 90))
					}
				}
			}

		case "cond":
			hasLoop := false
			for _, e := range wfSnap.Edges {
				if e.From == n.ID && e.IsLoop() {
					hasLoop = true
					break
				}
			}
			// Check if any non-ELSE branch has real structured Conditions or RawExpr to evaluate
			hasRealRules := false
			for _, br := range n.Branches {
				if !br.IsElse && (len(br.Conditions) > 0 || strings.TrimSpace(br.RawExpr) != "") {
					hasRealRules = true
					break
				}
			}
			hasMissingEnvUpstream := false
			mu.Lock()
			for _, e := range wfSnap.Edges {
				if e.To == n.ID && !e.IsLoop() && nodeMissingEnv[e.From] {
					hasMissingEnvUpstream = true
					break
				}
			}
			mu.Unlock()

			if hasRealRules && !hasMissingEnvUpstream {
				res.Branch = workflow.EvalConditionBranches(n.Branches, effScope, n.ID)
				res.Output = fmt.Sprintf("命中分支「%s」", res.Branch)
			} else if !useRealAgents {
				if hasLoop && iter == 1 {
					res.Branch = "no"
					res.Output = "首次条件未满足 → 沿重试回边再次执行"
				} else {
					res.Branch = "yes"
					res.Output = "条件判定通过 → 继续下游分支"
				}
			} else {
				upstreamFailed := false
				mu.Lock()
				for _, e := range wfSnap.Edges {
					if e.To == n.ID && !e.IsLoop() {
						if okVal, known := nodeOK[e.From]; known && !okVal && !nodeMissingEnv[e.From] {
							upstreamFailed = true
							break
						}
					}
				}
				mu.Unlock()
				if upstreamFailed && hasLoop {
					res.Branch = "no"
					res.Output = "检测到上游节点失败 → 触发受限返修循环"
				} else {
					res.Branch = "yes"
					res.Output = "上游节点检查通过 → 继续下游分支"
				}
			}
			outText = fmt.Sprintf("表达式：`%s`\n判定分支：`%s`\n说明：%s", firstNonEmpty(n.Expr, "(branches)"), res.Branch, res.Output)

		case "human":
			upstream := collectUpstreamContext(n.ID)
			isUserInput := n.HumanKind == "user_input"
			if opt.InteractiveHuman {
				var previewImgs []string
				previewVideo := ""
				if dramaPipe != nil {
					if n.HumanKind == "cast_select" && dramaPipe.CastRes != nil {
						previewImgs = append(previewImgs, dramaPipe.CastRes.CharacterPaths...)
						previewImgs = append(previewImgs, dramaPipe.CastRes.ScenePaths...)
					} else if n.HumanKind == "video_review" {
						vPath, cPath, _, _, _ := execEnv.getFinalMedia()
						previewVideo = vPath
						if cPath != "" {
							previewImgs = append(previewImgs, cPath)
						}
					}
				}
				waitBadge := i18n.L("待审批", "Waiting")
				waitHint := firstNonEmpty(n.Detail, "请审阅上游产物后决定批准继续或打回返修")
				if isUserInput {
					waitBadge = i18n.L("等待输入", "Waiting")
					waitHint = firstNonEmpty(n.Detail, "请在下方输入框回复你的内容后继续执行")
				}
				upsertThreadStep(n, "wait", roleBadge, waitBadge, waitHint, "", true, 0, 0, 0)
				previewRefs := BuildWorkflowImageRefs(dramaPipe, previewImgs)
				dec, herr := s.waitForInteractiveGateWithRefs(nctx, runID, wf.ID, wf.Name, threadIDOf(th), n, firstNonEmpty(n.HumanKind, "approve"), waitHint, upstream, n.InputSchema, hasRevisionLoop(n.ID), previewImgs, previewRefs, previewVideo)
				if herr != nil {
					return res, herr
				}
				if dec.Canceled {
					return res, context.Canceled
				}
				if isUserInput {
					res.Outputs["input"] = dec.Feedback
					res.Outputs["text"] = dec.Feedback
					res.Outputs["feedback"] = dec.Feedback
					res.Outputs["approved"] = true
					res.Outputs["ok"] = true
					for k, v := range dec.Inputs {
						res.Outputs[k] = v
					}
					res.Output = firstNonEmpty(firstLineSummary(dec.Feedback, 120), "已收到用户输入")
					outText = fmt.Sprintf("等待用户输入节点「%s」已收到回复：\n\n%s", n.Label, firstNonEmpty(dec.Feedback, "(跳过)"))
				} else {
					res.Outputs["approved"] = dec.Approved
					res.Outputs["feedback"] = dec.Feedback
					res.Outputs["input"] = dec.Feedback
					if dec.Approved {
						res.Output = "人工已批准继续"
						outText = fmt.Sprintf("人工检查点「%s」：已批准继续。\n备注：%s", n.Label, firstNonEmpty(dec.Feedback, "(无)"))
					} else {
						stepOK = false
						res.Outputs["ok"] = false
						res.Output = "人工打回：" + firstNonEmpty(dec.Feedback, "要求返修")
						outText = fmt.Sprintf("人工检查点「%s」：已带反馈打回。\n反馈：%s", n.Label, firstNonEmpty(dec.Feedback, "要求返修"))
					}
				}
			} else {
				res.Outputs["approved"] = true
				res.Outputs["input"] = ""
				outText = fmt.Sprintf("人工检查点「%s」：%s\n\n已归档上游全部产物至 `%s/` 供人工审阅，流水线继续完成最终打包汇总。",
					n.Label, firstNonEmpty(n.Detail, "人工审阅确认"), displayDir)
				if upstream != "" {
					outText += "\n\n（上游节点均已输出独立 Markdown 产物文件）"
				}
				res.Output = "人工检查点已记录，产物待审阅"
			}

		case "output":
			mu.Lock()
			artCount := len(nodeArtifacts)
			vPath := finalVideoPath
			vMeta := finalVideoMeta
			cPath := finalCoverPath
			dDir := finalDraftDir
			mu.Unlock()
			var outSB strings.Builder
			outSB.WriteString(fmt.Sprintf("交付节点「%s」：%s\n\n", n.Label, firstNonEmpty(n.Detail, "结果汇总与归档")))
			if len(resolvedInputs) > 0 {
				for k, v := range resolvedInputs {
					res.Outputs[k] = v
				}
				if b, err := json.MarshalIndent(resolvedInputs, "", "  "); err == nil {
					outSB.WriteString("### 结构化输出字段\n```json\n" + string(b) + "\n```\n\n")
				}
			}
			if vPath != "" {
				outSB.WriteString(fmt.Sprintf("- 🎬 **短剧成片 MP4**：`%s`（%s）\n", displayRelOrAbs(workDir, vPath), vMeta))
				if cPath != "" {
					outSB.WriteString(fmt.Sprintf("- 🖼️ **9:16 海报封面**：`%s`\n", displayRelOrAbs(workDir, cPath)))
				}
			}
			if dDir != "" {
				outSB.WriteString(fmt.Sprintf("- ✂️ **剪映专业版草稿**：`%s`\n", displayRelOrAbs(workDir, dDir)))
			}
			outSB.WriteString(fmt.Sprintf("- 累计完成上游节点：%d 个\n- 总执行报告：`%s`\n- 断点续跑文件：`%s`\n- 全部节点产物目录：`%s/`", artCount, displayReport, displayRelOrAbs(workDir, checkpointPath), displayDir))
			outText = outSB.String()
			if vPath != "" {
				res.Output = fmt.Sprintf("短剧成片已交付：%s", filepath.Base(vPath))
			} else if dDir != "" {
				res.Output = fmt.Sprintf("已交付剪映草稿与全套产物至 %s", displayDir)
			} else {
				res.Output = fmt.Sprintf("产物已归档至 %s", displayDir)
			}
		}

		durSec := time.Since(nodeStart).Seconds()
		absF, dispF := writeNodeFile(n, seq, stepStatus, durSec, outText)
		res.ArtifactPath = absF
		res.RawText = outText
		res.Status = stepStatus

		resultBadge := fmt.Sprintf("%.1fs", durSec)
		if durSec < 0.1 {
			resultBadge = fmt.Sprintf("%dms", max(int64(1), time.Since(nodeStart).Milliseconds()))
		}
		if stepStatus == "warn" {
			resultBadge = i18n.L("提示 · ", "Warn · ") + resultBadge
		}
		upsertThreadStep(n, stepStatus, roleBadge, resultBadge, outText, absF, stepOK, durSec, stepInTok, stepOutTok)

		mu.Lock()
		nodeOutputs[n.ID] = outText
		nodeOK[n.ID] = stepOK
		nodeArtifacts = append(nodeArtifacts, WorkflowNodeArtifact{
			Seq:         seq,
			NodeID:      n.ID,
			Label:       n.Label,
			Type:        n.Type,
			Subagent:    n.SubagentType,
			Status:      stepStatus,
			DurationSec: durSec,
			FilePath:    absF,
			DisplayPath: dispF,
			Summary:     firstLineSummary(outText, 140),
		})
		mu.Unlock()
		return res, nil
	}, func(ev workflow.Event) {
		s.dispatchAgentUI(func() {
			for i := range wf.Nodes {
				if wf.Nodes[i].ID == ev.NodeID {
					wf.Nodes[i].Status = ev.Status
				}
			}
			if ev.Status == "loop" && ev.EdgeKey != "" {
				if s.WfLoopEdgeStatus == nil {
					s.WfLoopEdgeStatus = map[string]string{}
				}
				s.WfLoopEdgeStatus[ev.EdgeKey] = ev.Message
			}
			s.WfLogs = append(s.WfLogs, fmt.Sprintf("[%s] %s (%s): %s", time.Now().Format("15:04:05"), ev.NodeID, ev.Status, ev.Message))
		})
	})

	finishedAt := time.Now()
	durMs := finishedAt.Sub(startedAt).Milliseconds()
	if durMs < 1 {
		durMs = 1
	}

	// Sort node artifacts by sequence and write master SUMMARY.md
	mu.Lock()
	sort.Slice(nodeArtifacts, func(i, j int) bool { return nodeArtifacts[i].Seq < nodeArtifacts[j].Seq })
	artsCopy := append([]WorkflowNodeArtifact(nil), nodeArtifacts...)
	editedCopy := append([]ChangeFileRef(nil), editedFiles...)
	mu.Unlock()

	ok := runErr == nil
	writeWorkflowSummaryReport(wf, reportPath, absDir, displayDir, finalVideoPath, finalVideoMeta, startedAt, finishedAt, durMs, ok, runErr, artsCopy, editedCopy, nodeOutputs)
	mdReply := buildWorkflowThreadMarkdown(wf, workDir, absDir, displayDir, reportPath, displayReport, finalVideoPath, finalVideoMeta, durMs, ok, runErr, artsCopy, editedCopy)

	shortSummary := fmt.Sprintf(i18n.L("工作流「%s」执行完成（%d 节点）· 产物目录：%s", "Workflow %q succeeded (%d nodes) · Output: %s"), wf.Name, len(wf.Nodes), displayDir)
	if ok && finalVideoPath != "" {
		shortSummary = fmt.Sprintf(i18n.L("短剧成片已生成：%s（%s）", "Short drama MP4 rendered: %s (%s)"), displayRelOrAbs(workDir, finalVideoPath), finalVideoMeta)
	} else if !ok {
		shortSummary = fmt.Sprintf(i18n.L("工作流「%s」执行失败：%s · 已保存部分产物至 %s", "Workflow %q failed: %s · Partial output: %s"), wf.Name, runErr.Error(), displayDir)
	}

	var coverBytes []byte
	if finalCoverPath != "" {
		coverBytes, _ = os.ReadFile(finalCoverPath)
	}

	s.dispatchAgentUI(func() {
		s.WfRunning = false
		s.WfCancel = nil
		s.clearPendingHumanGatesForRun(runID)
		s.WfLastVideoPath = finalVideoPath
		s.WfLastDraftDir = finalDraftDir
		s.WfLastCheckpointPath = checkpointPath
		if proj != nil && proj.DiskBacked {
			proj.InvalidateDirCache()
		}
		wasCanceled := errors.Is(runErr, context.Canceled)
		if !ok && wasCanceled {
			s.WfLogs = append(s.WfLogs, "[warn] "+i18n.L("工作流已取消", "Workflow canceled"))
			wf.LastRun = finishedAt.Format("15:04") + " · 已取消"
			s.Toast("warn", i18n.L("已取消工作流执行", "Workflow run canceled"))
		} else if !ok {
			s.WfLogs = append(s.WfLogs, "[error] "+runErr.Error())
			s.WfLogs = append(s.WfLogs, fmt.Sprintf("[%s] 部分产物与报告已保存至：%s", finishedAt.Format("15:04:05"), displayReport))
			wf.LastRun = finishedAt.Format("15:04") + " · 失败"
			s.Toast("err", i18n.L("工作流运行失败: ", "Workflow run failed: ")+runErr.Error())
		} else if finalVideoPath != "" {
			s.WfLogs = append(s.WfLogs, fmt.Sprintf("[%s] 成片 MP4 已生成 (%s)：%s", finishedAt.Format("15:04:05"), finalVideoMeta, displayRelOrAbs(workDir, finalVideoPath)))
			wf.LastRun = finishedAt.Format("15:04") + " · 成功"
			s.Toast("ok", fmt.Sprintf(i18n.L("短剧成片已生成：%s（点击可直接播放）", "Short drama ready: %s"), displayRelOrAbs(workDir, finalVideoPath)))
		} else {
			s.WfLogs = append(s.WfLogs, fmt.Sprintf("[%s] 全部完成 (%dms) · 总报告：%s", finishedAt.Format("15:04:05"), durMs, displayReport))
			wf.LastRun = finishedAt.Format("15:04") + " · 成功"
			s.Toast("ok", fmt.Sprintf(i18n.L("工作流「%s」运行完成，产物已保存至 %s", "Workflow %q completed, saved to %s"), wf.Name, displayDir))
		}

		if th != nil {
			th.CancelTurn = nil
			th.RunningStage = ""
			th.TimeLabel = finishedAt.Format("15:04")
			th.Unread = true
			if ok {
				th.Status = "done"
			} else if wasCanceled {
				th.Status = "idle"
				th.TimeLabel = i18n.L("已取消", "Canceled")
			} else {
				th.Status = "failed"
				th.LastError = runErr.Error()
			}
			if len(th.Messages) > 0 && th.Messages[len(th.Messages)-1].Role == "user" {
				newID := fmt.Sprintf("m_wf_end_%d", time.Now().UnixNano())
				th.Messages = append(th.Messages, ThreadMessage{
					ID:        newID,
					Role:      "agent",
					Provider:  provID,
					Model:     modelID,
					StartedAt: finishedAt,
				})
				curMsgID = newID
			}
			if msg := s.findThreadMsg(th, curMsgID); msg != nil {
				msg.DurationSec = float64(durMs) / 1000.0
				msg.TokensIn += inTokTotal
				msg.TokensOut += outTokTotal
				if durMs >= 1000 {
					msg.Meta = fmt.Sprintf("%s · %.1fs", finishedAt.Format("15:04:05"), float64(durMs)/1000.0)
				} else {
					msg.Meta = fmt.Sprintf("%s · %dms", finishedAt.Format("15:04:05"), durMs)
				}
				// Prepend clickable master report card (and rich Video Deliverable Card when MP4 was produced!)
				var topCards []MessageBlock
				if finalVideoPath != "" {
					titleStr := firstNonEmpty(finalDramaTitle, wf.Name)
					topCards = append(topCards, MessageBlock{
						ItemID:     "wf_video_" + wf.ID,
						Kind:       "video",
						Icon:       "clapperboard",
						Title:      titleStr,
						Text:       displayRelOrAbs(workDir, finalVideoPath),
						VideoPath:  finalVideoPath,
						VideoMeta:  finalVideoMeta,
						Path:       reportPath,
						FolderPath: filepath.Dir(finalVideoPath),
						ImagePNG:   coverBytes,
						ResultOK:   true,
					})
				}
				topCards = append(topCards, MessageBlock{
					ItemID:     "wf_report_" + wf.ID,
					Kind:       "link",
					Icon:       "file-text",
					Title:      i18n.L("产物总报告：", "Workflow Report: ") + displayReport,
					Result:     i18n.L("打开报告", "Open Report"),
					ResultOK:   ok,
					Path:       reportPath,
					FolderPath: absDir,
					ToolTarget: dock.ToolEditor,
				})
				msg.Blocks = append(topCards, msg.Blocks...)
				if len(editedCopy) > 0 {
					msg.Blocks = append(msg.Blocks, MessageBlock{
						ItemID:      "wf_edits_" + wf.ID,
						Kind:        "changes",
						ChangeFiles: editedCopy,
					})
				}
				msg.Blocks = append(msg.Blocks, MessageBlock{
					ItemID:   "wf_summary_" + wf.ID,
					Kind:     "text",
					Text:     mdReply,
					ResultOK: ok,
				})
			}
			// Reset CLI session message count only if none; leave CLISessionID untouched so next follow-up sees DeltaHistory / full History!
		}
		if len(editedCopy) > 0 || finalVideoPath != "" {
			s.RefreshGitAsync(true)
		}
	})

	_ = appendLog
	return WorkflowRunResult{
		OK:               ok,
		Err:              runErr,
		DurationMs:       durMs,
		OutputDir:        absDir,
		DisplayDir:       displayDir,
		ReportPath:       reportPath,
		DisplayReport:    displayReport,
		CheckpointPath:   checkpointPath,
		VideoPath:        finalVideoPath,
		CoverPath:        finalCoverPath,
		JianyingDraftDir: finalDraftDir,
		VideoMeta:        finalVideoMeta,
		ThreadID:         threadIDOf(th),
		NodeCount:        len(wf.Nodes),
		NodeFiles:        artsCopy,
		EditedFiles:      editedCopy,
		SummaryText:      shortSummary,
		MarkdownBody:     mdReply,
	}
}

func createWorkflowRunDir(workDir string, wf *workflow.Workflow, startedAt time.Time) (absDir, displayDir string) {
	slug := sanitizeArtifactSlug(firstNonEmpty(wf.Template, wf.ID, wf.Name))
	folder := fmt.Sprintf("%s-%s", slug, startedAt.Format("20060102-150405"))
	if workDir != "" {
		if fi, err := os.Stat(workDir); err == nil && fi.IsDir() {
			absDir = filepath.Join(workDir, ".omni", "workflow-runs", folder)
			if err := os.MkdirAll(absDir, 0o755); err == nil {
				return absDir, filepath.ToSlash(filepath.Join(".omni", "workflow-runs", folder))
			}
		}
	}
	absDir = filepath.Join(store.HomeDir(), "workflow-runs", folder)
	_ = os.MkdirAll(absDir, 0o755)
	return absDir, absDir
}

func writeWorkflowSummaryReport(
	wf *workflow.Workflow,
	reportPath, absDir, displayDir, finalVideoPath, finalVideoMeta string,
	startedAt, finishedAt time.Time,
	durMs int64,
	ok bool,
	runErr error,
	arts []WorkflowNodeArtifact,
	edited []ChangeFileRef,
	outputs map[string]string,
) {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# 工作流执行报告：%s\n\n", wf.Name))
	statusText := "成功"
	if !ok {
		statusText = "失败（" + runErr.Error() + "）"
	}
	sb.WriteString(fmt.Sprintf("- **状态**：%s\n", statusText))
	sb.WriteString(fmt.Sprintf("- **开始时间**：%s\n", startedAt.Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("- **完成时间**：%s（总耗时 %s）\n", finishedAt.Format("2006-01-02 15:04:05"), formatRunDur(durMs)))
	sb.WriteString(fmt.Sprintf("- **产物目录**：`%s` (`%s`)\n", displayDir, absDir))
	if finalVideoPath != "" {
		sb.WriteString(fmt.Sprintf("- **短剧成片 MP4**：[%s](file://%s)（%s）\n", filepath.Base(finalVideoPath), finalVideoPath, finalVideoMeta))
	}
	sb.WriteString("\n")

	sb.WriteString("## 节点执行清单与产物文件\n\n")
	sb.WriteString("| # | 节点 | 类型/角色 | 状态 | 耗时 | 产物文件 |\n")
	sb.WriteString("|---|------|-----------|------|------|----------|\n")
	for _, a := range arts {
		role := a.Type
		if a.Subagent != "" {
			role = a.Type + "/" + a.Subagent
		}
		base := filepath.Base(a.FilePath)
		sb.WriteString(fmt.Sprintf("| %02d | %s | `%s` | %s | %.2fs | [%s](file://%s) |\n",
			a.Seq, a.Label, role, a.Status, a.DurationSec, base, a.FilePath))
	}
	sb.WriteString("\n")

	if len(edited) > 0 {
		sb.WriteString("## 工作区新增 / 修改文件\n\n")
		for _, ef := range edited {
			sb.WriteString(fmt.Sprintf("- `%s` (+%d / -%d)\n", ef.Path, ef.Added, ef.Removed))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## 各节点详细输出\n\n")
	for _, a := range arts {
		sb.WriteString(fmt.Sprintf("### %02d. %s (`%s`)\n\n", a.Seq, a.Label, a.NodeID))
		body := strings.TrimSpace(outputs[a.NodeID])
		if body == "" {
			body = a.Summary
		}
		sb.WriteString(body + "\n\n")
	}
	_ = os.WriteFile(reportPath, []byte(sb.String()), 0o644)
}

func buildWorkflowThreadMarkdown(
	wf *workflow.Workflow,
	workDir, absDir, displayDir, reportPath, displayReport, finalVideoPath, finalVideoMeta string,
	durMs int64,
	ok bool,
	runErr error,
	arts []WorkflowNodeArtifact,
	edited []ChangeFileRef,
) string {
	var sb strings.Builder
	if ok {
		sb.WriteString(fmt.Sprintf("### 工作流「%s」执行完成（%d 节点 · %s）\n\n", wf.Name, len(arts), formatRunDur(durMs)))
	} else {
		sb.WriteString(fmt.Sprintf("### 工作流「%s」执行中断/失败（已完成 %d 节点 · %s）\n\n> 错误：`%s`\n\n", wf.Name, len(arts), formatRunDur(durMs), runErr.Error()))
	}
	sb.WriteString("**结果存放位置**\n")
	if finalVideoPath != "" {
		sb.WriteString(fmt.Sprintf("- 🎬 **短剧成片 MP4**：[%s](file://%s)（`%s`）\n", displayRelOrAbs(workDir, finalVideoPath), finalVideoPath, finalVideoMeta))
	}
	sb.WriteString(fmt.Sprintf("- 产物目录：`%s`（绝对路径：`%s`）\n", displayDir, absDir))
	sb.WriteString(fmt.Sprintf("- 总执行报告：[%s](file://%s)\n\n", displayReport, reportPath))

	if len(edited) > 0 {
		sb.WriteString("**工作区新增 / 修改文件**\n")
		for _, ef := range edited {
			sb.WriteString(fmt.Sprintf("- [`%s`](file://%s) (+%d/-%d)\n", ef.Path, ef.Path, ef.Added, ef.Removed))
		}
		sb.WriteString("\n")
	}

	if len(arts) > 0 {
		sb.WriteString("**各节点产出文件**\n")
		for _, a := range arts {
			icon := "✅"
			if a.Status == "warn" {
				icon = "⚠️"
			} else if a.Status == "failed" {
				icon = "❌"
			}
			sb.WriteString(fmt.Sprintf("- %s **%02d. %s**：[%s](file://%s)", icon, a.Seq, a.Label, filepath.Base(a.FilePath), a.FilePath))
			if a.Summary != "" {
				sb.WriteString(" — " + a.Summary)
			}
			sb.WriteString("\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

// isShortDramaWorkflow detects both newly created AI Short Drama workflows and previously saved
// instances in ~/.omni/workflows.json so they automatically upgrade to real MP4 generation.
func isShortDramaWorkflow(wf *workflow.Workflow) bool {
	if wf == nil {
		return false
	}
	if wf.Template == "ai_short_drama" {
		return true
	}
	low := strings.ToLower(wf.Name + " " + wf.Desc)
	if strings.Contains(low, "短剧") || strings.Contains(low, "short drama") {
		return true
	}
	for _, n := range wf.Nodes {
		d := strings.ToLower(n.Detail)
		if strings.Contains(d, "@omni:drama-") || strings.Contains(d, "ep01_final_9x16.mp4") || strings.Contains(d, "render_shots.py") {
			return true
		}
	}
	return false
}

// resolveImageAPIConfig checks process env, Settings > Environment variables, and Settings > Custom API
// providers for an optional Gemini or OpenAI-compatible image generation key.
func (s *AppState) resolveImageAPIConfig() media.ImageAPIConfig {
	cfg := media.DetectImageAPIFromEnv()
	if cfg.APIKey != "" {
		return cfg
	}
	// Check Settings > Environment vars configured in Omni
	envMap := map[string]string{}
	for _, ev := range s.SettingsEnvVars {
		k := strings.TrimSpace(ev.Key)
		v := strings.TrimSpace(ev.Value)
		if k != "" && v != "" {
			envMap[k] = v
		}
	}
	for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"} {
		if v := envMap[k]; v != "" {
			return media.ImageAPIConfig{
				Kind:    "gemini",
				BaseURL: "https://generativelanguage.googleapis.com",
				APIKey:  v,
				Model:   firstNonEmpty(envMap["OMNI_IMAGE_MODEL"], "gemini-2.5-flash-image"),
			}
		}
	}
	if v := envMap["OPENAI_API_KEY"]; v != "" {
		return media.ImageAPIConfig{
			Kind:    "openai",
			APIKey:  v,
			BaseURL: firstNonEmpty(envMap["OPENAI_BASE_URL"], "https://api.openai.com/v1"),
			Model:   firstNonEmpty(envMap["OMNI_IMAGE_MODEL"], "gpt-image-1"),
		}
	}
	// Check custom API providers saved in Vault
	if s.Vault != nil {
		for _, p := range s.Providers {
			if p.Kind != "api" {
				continue
			}
			key, err := s.Vault.Get("provider." + p.ID)
			if err != nil || strings.TrimSpace(key) == "" {
				continue
			}
			lowURL := strings.ToLower(p.BaseURL + " " + p.Name)
			if strings.Contains(lowURL, "generativelanguage.googleapis.com") || strings.Contains(lowURL, "gemini") {
				return media.ImageAPIConfig{
					Kind:    "gemini",
					APIKey:  strings.TrimSpace(key),
					BaseURL: firstNonEmpty(strings.TrimSpace(p.BaseURL), "https://generativelanguage.googleapis.com"),
					Model:   "gemini-2.5-flash-image",
				}
			}
			if strings.Contains(strings.ToLower(p.Protocol), "openai") || strings.Contains(lowURL, "openai") {
				return media.ImageAPIConfig{
					Kind:    "openai",
					APIKey:  strings.TrimSpace(key),
					BaseURL: firstNonEmpty(strings.TrimSpace(p.BaseURL), "https://api.openai.com/v1"),
					Model:   "gpt-image-1",
				}
			}
		}
	}
	return media.ImageAPIConfig{}
}

func isDramaClipsTool(workDir string, n workflow.Node, cmdStr string) bool {
	if strings.HasPrefix(cmdStr, "@omni:drama-render-clips") {
		return true
	}
	if n.ID == "n6" || strings.Contains(cmdStr, "render_shots.py") {
		if workDir == "" {
			return true
		}
		if _, err := os.Stat(filepath.Join(workDir, "scripts", "render_shots.py")); err != nil {
			return true
		}
	}
	return false
}

func isDramaMasterTool(workDir string, n workflow.Node, cmdStr string) bool {
	if strings.HasPrefix(cmdStr, "@omni:drama-master-mp4") {
		return true
	}
	if n.ID == "n10" || (strings.Contains(cmdStr, "ffmpeg") && strings.Contains(cmdStr, "ep01_final_9x16.mp4")) {
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			return true
		}
		if workDir == "" {
			return true
		}
		if _, err := os.Stat(filepath.Join(workDir, "drama", "clips", "list.txt")); err != nil {
			return true
		}
	}
	return false
}

func ensureDramaTextFile(path, content string, runStartedAt time.Time) error {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > 80 {
		// Only keep existing file if the Agent freshly wrote it during THIS workflow run;
		// overwrite stale files left over from earlier stories so new runs never replay old scripts.
		if !runStartedAt.IsZero() && !fi.ModTime().Before(runStartedAt.Add(-time.Second)) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.TrimSpace(content)+"\n"), 0o644)
}

func displayRelOrAbs(workDir, absPath string) string {
	if absPath == "" {
		return ""
	}
	if workDir != "" {
		if rel, err := filepath.Rel(workDir, absPath); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(absPath)
}

func workflowNodeBadge(n workflow.Node) string {
	if n.Type == "agent" {
		if n.SubagentType != "" {
			return n.SubagentType
		}
		return "agent"
	}
	return n.Type
}

func workflowNodeNeedsWrite(n workflow.Node) bool {
	for _, t := range n.Tools {
		l := strings.ToLower(strings.TrimSpace(t))
		if strings.Contains(l, "写") || strings.Contains(l, "write") || strings.Contains(l, "edit") ||
			strings.Contains(l, "shell") || strings.Contains(l, "bash") || strings.Contains(l, "http") ||
			strings.Contains(l, "computer") {
			return true
		}
	}
	return false
}

func looksLikeShellCommand(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	// If the first token contains non-ASCII runes (e.g. Chinese prose description), it's not a shell command.
	firstTok := strings.Fields(s)[0]
	for _, r := range firstTok {
		if r > 127 {
			return false
		}
	}
	return true
}

func isMissingToolOrScriptErr(output string) bool {
	l := strings.ToLower(output)
	return strings.Contains(l, "command not found") ||
		strings.Contains(l, "no such file or directory") ||
		strings.Contains(l, "can't open file") ||
		strings.Contains(l, "not found")
}

func sanitizeArtifactSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == '.' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "run"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func firstLineSummary(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#*- >"))
		if line != "" {
			r := []rune(line)
			if len(r) > maxRunes {
				return string(r[:maxRunes]) + "…"
			}
			return line
		}
	}
	return ""
}

func formatRunDur(ms int64) string {
	if ms >= 60000 {
		return fmt.Sprintf("%.1fmin", float64(ms)/60000.0)
	}
	if ms >= 1000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	}
	return fmt.Sprintf("%dms", ms)
}

func threadIDOf(th *Thread) string {
	if th == nil {
		return ""
	}
	return th.ID
}

// runAutomationPrompt executes a real Agent turn for a prompt-mode scheduled Automation,
// streaming events live into th and invoking onDone on the UI thread when finished.
func (s *AppState) runAutomationPrompt(
	th *Thread,
	provID, modelID, userPrompt string,
	async bool,
	onDone func(ok bool, summary, errMsg string, durMs int64),
) {
	startedAt := time.Now()
	prov := s.ProviderByID(provID)
	drv, actionKind, diagTitle, diagDetail := s.buildAgentDriver(prov)
	msgID := fmt.Sprintf("m_a_%d", startedAt.UnixNano())
	if drv == nil {
		th.Messages = append(th.Messages, ThreadMessage{
			ID:        msgID,
			Role:      "agent",
			Provider:  provID,
			Model:     modelID,
			Meta:      startedAt.Format("15:04:05"),
			StartedAt: startedAt,
			Blocks: []MessageBlock{{
				Kind:        "error",
				Title:       diagTitle,
				Text:        diagDetail,
				ErrorAction: actionKind,
				ProviderID:  provID,
			}},
		})
		th.Status = "failed"
		th.LastError = diagDetail
		th.TimeLabel = startedAt.Format("15:04")
		if onDone != nil {
			onDone(false, diagTitle+": "+diagDetail, diagDetail, 1)
		}
		return
	}

	workDir := ""
	if ws := s.Workspaces[th.Workspace]; ws != nil && ws.Dir != "" {
		workDir = ws.Dir
	}
	if workDir == "" {
		if pr := s.ProjectByID(th.Project); pr != nil && pr.Path != "" {
			workDir = pr.Path
		}
	}

	priorEnd := len(th.Messages) - 1
	if priorEnd < 0 {
		priorEnd = 0
	}
	history := buildThreadHistoryRange(th.Messages, 0, priorEnd)
	resumeID := ""
	var deltaHistory []agent.HistoryMessage
	if th.CLISessionID != "" &&
		(th.CLISessionProvider == "" || th.CLISessionProvider == provID) &&
		agent.CLISupportsResume(provID) {
		resumeID = th.CLISessionID
		if th.CLISessionMsgCount > 0 && th.CLISessionMsgCount < priorEnd {
			deltaHistory = buildThreadHistoryRange(th.Messages, th.CLISessionMsgCount, priorEnd)
		}
	}

	th.RunSeq++
	seq := th.RunSeq
	th.Provider = provID
	th.Model = modelID
	th.LastPrompt = userPrompt
	th.Status = "running"
	th.RunningStage = i18n.L("定时任务执行中…", "Running scheduled task…")
	th.TimeLabel = i18n.L("运行中", "Running")
	th.Messages = append(th.Messages, ThreadMessage{
		ID:        msgID,
		Role:      "agent",
		Provider:  provID,
		Model:     modelID,
		Meta:      i18n.L("定时任务", "Scheduled"),
		StartedAt: startedAt,
	})

	turnCtx, cancel := context.WithCancel(context.Background())
	th.CancelTurn = cancel
	effectiveModel := s.ResolveEffectiveModelID(provID, modelID, firstNonEmpty(th.Effort, s.ActiveEffort, "中"))
	sysPrompt := agent.BuildSystemPrompt(workDir, false, th.Perm == policy.ReadOnly, nil)
	extraPATH := strings.Join(cliSearchDirs(), string(os.PathListSeparator))

	var textBuf strings.Builder
	opts := agent.StartOptions{
		ThreadID:      th.ID,
		ProviderID:    provID,
		BinPath:       provBinPath(prov),
		ExtraPATH:     extraPATH,
		Resume:        resumeID,
		Workdir:       workDir,
		InWorktree:    th.Env == "worktree",
		Model:         effectiveModel,
		Effort:        agent.Effort(firstNonEmpty(th.Effort, "中")),
		Permission:    th.Perm,
		SubagentDepth: 0,
		Subagents:     s.AvailableSubagents(),
		RunSubagent:   s.RunSubagent,
		SystemPrompt:  sysPrompt,
		History:       history,
		DeltaHistory:  deltaHistory,
		Policy:        s.Policy,
		MaxSteps:      16,
		OnEvent: func(ev agent.Event) {
			if ev.Kind == agent.EvItemDelta && (ev.ItemKind == "" || ev.ItemKind == "text") {
				textBuf.WriteString(ev.Text)
			} else if ev.Kind == agent.EvItemCompleted && (ev.ItemKind == "" || ev.ItemKind == "text") && textBuf.Len() == 0 && ev.Text != "" {
				textBuf.WriteString(ev.Text)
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
		th.LastError = err.Error()
		s.appendErrorBlock(th, msgID, i18n.L("定时任务启动失败", "Scheduled task failed to start"), err.Error(), classifyAgentErrorAction(prov, err.Error()), provID)
		if onDone != nil {
			onDone(false, err.Error(), err.Error(), 1)
		}
		return
	}
	th.ActiveSession = sess
	s.Notify()

	execTurn := func() {
		defer func() {
			_ = sess.Close()
			cancel()
		}()
		sendErr := sess.Send(turnCtx, agent.UserTurn{Text: userPrompt})
		durMs := max(int64(1), time.Since(startedAt).Milliseconds())
		ok := sendErr == nil
		errMsg := ""
		st := "done"
		if sendErr != nil {
			if turnCtx.Err() != nil {
				st = "canceled"
				errMsg = i18n.L("已中断", "Canceled")
			} else {
				st = "failed"
				errMsg = sendErr.Error()
			}
		}
		summary := firstLineSummary(textBuf.String(), 140)
		if summary == "" {
			if ok {
				summary = i18n.L("定时 Agent 任务执行完成", "Scheduled Agent task completed")
			} else {
				summary = errMsg
			}
		}
		s.dispatchAgentUI(func() {
			if th.RunSeq == seq && th.ActiveSession != nil {
				s.applyAgentEvent(th, msgID, seq, agent.Event{Kind: agent.EvTurnEnded, Status: st, Error: errMsg})
			}
			if onDone != nil {
				onDone(ok, summary, errMsg, durMs)
			}
		})
	}

	if async {
		go execTurn()
	} else {
		execTurn()
	}
}
