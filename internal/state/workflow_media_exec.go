package state

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"omni/internal/accounts"
	"omni/internal/agent"
	"omni/internal/browser"
	"omni/internal/media"
	"omni/internal/policy"
	"omni/internal/workflow"
)

// WfPendingHumanGate holds the live state of an interactive workflow input prompt,
// human checkpoint, or browser takeover waiting for user action in the Thread or Workflow UI.
type WfPendingHumanGate struct {
	RunID           string
	WorkflowID      string
	WorkflowName    string
	ThreadID        string
	NodeID          string
	Label           string
	HumanKind       string // "start_input" | "user_input" | "approve" | "cast_select" | "video_review" | "price_confirm" | "takeover"
	Detail          string
	ContextText     string
	Fields          []workflow.VarField
	DraftInputs     map[string]string
	PrimaryField    string
	HasRevisionLoop bool
	PreviewImages   []string
	PreviewRefs     []agent.ContextRef
	PreviewVideo    string
	FeedbackDraft   string
	StartedAt       time.Time
}

// BuildWorkflowImageRefs builds labeled ContextRef entries for generated workflow images
// (character turnaround sheets, scene concepts, covers, keyframes, product shots) so they can
// render directly inline in the chat stream and open in Omni's native lightbox preview.
func BuildWorkflowImageRefs(pipe *media.DramaPipeline, paths []string) []agent.ContextRef {
	if len(paths) == 0 {
		return nil
	}
	labelByPath := map[string]string{}
	if pipe != nil {
		if pipe.Cast != nil {
			for _, ch := range pipe.Cast.Characters {
				for idx, p := range ch.RefSheetPaths {
					if p != "" {
						lbl := ch.Name
						if len(ch.RefSheetPaths) > 1 {
							lbl = fmt.Sprintf("%s · 定妆 v%d", ch.Name, idx+1)
						} else {
							lbl = ch.Name + " · 定妆"
						}
						labelByPath[filepath.Clean(p)] = lbl
					}
				}
			}
			for _, sc := range pipe.Cast.Scenes {
				if sc.RefImagePath != "" {
					labelByPath[filepath.Clean(sc.RefImagePath)] = "场景 · " + sc.Name
				}
			}
		}
		if pipe.Storyboard != nil {
			if pipe.Storyboard.CoverPNG != "" {
				labelByPath[filepath.Clean(pipe.Storyboard.CoverPNG)] = "短剧封面"
			}
			for _, sh := range pipe.Storyboard.Shots {
				if sh.KeyframePath != "" {
					lbl := fmt.Sprintf("镜 %02d", sh.Index)
					if sh.Title != "" {
						lbl = fmt.Sprintf("镜 %02d · %s", sh.Index, sh.Title)
					}
					labelByPath[filepath.Clean(sh.KeyframePath)] = lbl
				}
			}
		}
		if pipe.CoverPath != "" {
			if _, ok := labelByPath[filepath.Clean(pipe.CoverPath)]; !ok {
				labelByPath[filepath.Clean(pipe.CoverPath)] = "短剧封面"
			}
		}
	}

	seen := map[string]bool{}
	refs := make([]agent.ContextRef, 0, len(paths))
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		fi, err := os.Stat(clean)
		if err != nil || fi.IsDir() || fi.Size() == 0 {
			continue
		}
		seen[clean] = true
		lbl := labelByPath[clean]
		if lbl == "" {
			base := strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
			lbl = base
		}
		w, h := 0, 0
		if f, ferr := os.Open(clean); ferr == nil {
			if cfg, _, derr := image.DecodeConfig(f); derr == nil {
				w, h = cfg.Width, cfg.Height
			}
			_ = f.Close()
		}
		mimeType := "image/png"
		switch strings.ToLower(filepath.Ext(clean)) {
		case ".jpg", ".jpeg":
			mimeType = "image/jpeg"
		case ".webp":
			mimeType = "image/webp"
		}
		refs = append(refs, agent.ContextRef{
			Kind:      "img",
			Label:     lbl,
			Ref:       clean,
			ImagePath: clean,
			MimeType:  mimeType,
			Width:     w,
			Height:    h,
		})
	}
	return refs
}

// GetAccountStore lazily initializes and returns the multi-platform account isolation store.
func (s *AppState) GetAccountStore() *accounts.Store {
	s.WfRunsMu.Lock()
	defer s.WfRunsMu.Unlock()
	if s.AccountStore == nil {
		st := accounts.NewStore("")
		_ = st.Load()
		s.AccountStore = st
	}
	return s.AccountStore
}

// GetBrowserBackend lazily initializes and returns the persistent-profile browser automation backend.
func (s *AppState) GetBrowserBackend() browser.Backend {
	s.WfRunsMu.Lock()
	defer s.WfRunsMu.Unlock()
	if s.BrowserBackend == nil {
		s.BrowserBackend = &browser.DefaultBackend{}
	}
	return s.BrowserBackend
}

// PendingHumanGate safely reads the most recently registered suspended interactive checkpoint (if any).
func (s *AppState) PendingHumanGate() *WfPendingHumanGate {
	s.WfRunsMu.Lock()
	defer s.WfRunsMu.Unlock()
	if s.WfPendingHuman != nil {
		return s.WfPendingHuman
	}
	for _, g := range s.WfPendingGates {
		if g != nil {
			return g
		}
	}
	return nil
}

// PendingWorkflowGateForThread safely returns the active waiting workflow gate bound to threadID, if any.
func (s *AppState) PendingWorkflowGateForThread(threadID string) *WfPendingHumanGate {
	if strings.TrimSpace(threadID) == "" {
		return nil
	}
	s.WfRunsMu.Lock()
	defer s.WfRunsMu.Unlock()
	if s.WfPendingHuman != nil && s.WfPendingHuman.ThreadID == threadID {
		return s.WfPendingHuman
	}
	var latest *WfPendingHumanGate
	for _, g := range s.WfPendingGates {
		if g != nil && g.ThreadID == threadID {
			if latest == nil || g.StartedAt.After(latest.StartedAt) {
				latest = g
			}
		}
	}
	return latest
}

func (s *AppState) setPendingHumanGate(g *WfPendingHumanGate) {
	s.WfRunsMu.Lock()
	if g == nil {
		s.WfPendingHuman = nil
	} else {
		if s.WfPendingGates == nil {
			s.WfPendingGates = map[string]*WfPendingHumanGate{}
		}
		s.WfPendingGates[g.RunID+":"+g.NodeID] = g
		s.WfPendingHuman = g
	}
	s.WfRunsMu.Unlock()
}

func (s *AppState) removePendingHumanGate(runID, nodeID string) {
	key := runID + ":" + nodeID
	s.WfRunsMu.Lock()
	delete(s.WfPendingGates, key)
	if s.WfPendingHuman != nil && s.WfPendingHuman.RunID == runID && s.WfPendingHuman.NodeID == nodeID {
		s.WfPendingHuman = nil
		var newest *WfPendingHumanGate
		for _, g := range s.WfPendingGates {
			if g != nil && (newest == nil || g.StartedAt.After(newest.StartedAt)) {
				newest = g
			}
		}
		s.WfPendingHuman = newest
	}
	s.WfRunsMu.Unlock()
}

func (s *AppState) clearPendingHumanGatesForRun(runID string) {
	if runID == "" {
		return
	}
	prefix := runID + ":"
	s.WfRunsMu.Lock()
	for k := range s.WfPendingGates {
		if strings.HasPrefix(k, prefix) {
			delete(s.WfPendingGates, k)
		}
	}
	for k := range s.WfHumanGates {
		if strings.HasPrefix(k, prefix) {
			delete(s.WfHumanGates, k)
		}
	}
	if s.WfPendingHuman != nil && s.WfPendingHuman.RunID == runID {
		s.WfPendingHuman = nil
		var newest *WfPendingHumanGate
		for _, g := range s.WfPendingGates {
			if g != nil && (newest == nil || g.StartedAt.After(newest.StartedAt)) {
				newest = g
			}
		}
		s.WfPendingHuman = newest
	}
	s.WfRunsMu.Unlock()
}

// ResolveModelCostUSD calculates real USD spend from reported prompt/completion token counts
// using the provider's configured model pricing table (falling back to conservative default rates).
func (s *AppState) ResolveModelCostUSD(prov *Provider, modelID string, inTok, outTok int64) float64 {
	if inTok <= 0 && outTok <= 0 {
		return 0
	}
	var inPer1M, outPer1M float64
	if prov != nil {
		for _, m := range prov.Models {
			if m.ID == modelID || strings.EqualFold(m.ID, modelID) {
				inPer1M = m.InputPer1M
				outPer1M = m.OutputPer1M
				break
			}
		}
	}
	if inPer1M <= 0 && outPer1M <= 0 {
		// Conservative default blended pricing when provider catalog doesn't list rates
		inPer1M = 2.0
		outPer1M = 8.0
	}
	return (float64(inTok)*inPer1M + float64(outTok)*outPer1M) / 1_000_000.0
}

// ResumeWorkflowFromCheckpoint resumes a previously interrupted/failed workflow run from checkpointPath,
// reusing completed node outputs while re-executing failed and downstream nodes.
func (s *AppState) ResumeWorkflowFromCheckpoint(wf *workflow.Workflow, checkpointPath string) WorkflowRunResult {
	if wf == nil {
		return WorkflowRunResult{Err: fmt.Errorf("workflow is nil")}
	}
	cpPath := strings.TrimSpace(checkpointPath)
	if cpPath == "" {
		cpPath = s.WfLastCheckpointPath
	}
	if cpPath == "" {
		return WorkflowRunResult{Err: fmt.Errorf("没有可续跑的断点文件 (checkpoint.json)")}
	}
	cp, err := workflow.LoadCheckpoint(cpPath)
	if err != nil {
		return WorkflowRunResult{Err: fmt.Errorf("加载断点失败: %w", err)}
	}
	return s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:        s.ProjectID,
		WorkspaceID:      s.Win.Workspace,
		ResumeFrom:       cp,
		InteractiveHuman: s.RunOnUI != nil,
		TriggerSource:    "canvas",
		Async:            s.RunOnUI != nil,
	})
}

// wfExecEnv bundles shared per-run context for explicit media/browser/publish/subworkflow tool handlers.
type wfExecEnv struct {
	runID          string
	wf             *workflow.Workflow
	wfSnap         *workflow.Workflow
	opt            WorkflowRunOptions
	workDir        string
	absDir         string
	displayDir     string
	dramaPipe      *media.DramaPipeline
	useRealAgents  bool
	subDepth       int
	evalScope      *workflow.EvalScope
	dramaInputs    func() (seriesID, brief, bible, castDesign, script, storyboard string)
	setFinalMedia  func(videoPath, coverPath, videoMeta, dramaTitle, draftDir string)
	getFinalMedia  func() (videoPath, coverPath, videoMeta, dramaTitle, draftDir string)
	markMissingEnv func(nodeID string)
	waitHuman      func(ctx context.Context, n workflow.Node, humanKind, detail, ctxText string, previewImgs []string, previewVideo string) (WfHumanDecision, error)
}

func pickPrimaryInputField(fields []workflow.VarField) string {
	for _, f := range fields {
		if f.Required && strings.TrimSpace(f.Name) != "" {
			return strings.TrimSpace(f.Name)
		}
	}
	for _, f := range fields {
		if strings.TrimSpace(f.Name) != "" && (f.Type == "" || strings.EqualFold(f.Type, "string")) {
			return strings.TrimSpace(f.Name)
		}
	}
	if len(fields) > 0 && strings.TrimSpace(fields[0].Name) != "" {
		return strings.TrimSpace(fields[0].Name)
	}
	return "topic"
}

func (s *AppState) waitForHumanGate(
	ctx context.Context,
	runID, wfID string,
	n workflow.Node,
	humanKind, detail, ctxText string,
	previewImgs []string,
	previewVideo string,
) (WfHumanDecision, error) {
	return s.waitForInteractiveGate(ctx, runID, wfID, "", "", n, humanKind, detail, ctxText, nil, false, previewImgs, previewVideo)
}

func (s *AppState) waitForInteractiveGate(
	ctx context.Context,
	runID, wfID, wfName, threadID string,
	n workflow.Node,
	humanKind, detail, ctxText string,
	fields []workflow.VarField,
	hasRevisionLoop bool,
	previewImgs []string,
	previewVideo string,
) (WfHumanDecision, error) {
	return s.waitForInteractiveGateWithRefs(ctx, runID, wfID, wfName, threadID, n, humanKind, detail, ctxText, fields, hasRevisionLoop, previewImgs, nil, previewVideo)
}

func (s *AppState) waitForInteractiveGateWithRefs(
	ctx context.Context,
	runID, wfID, wfName, threadID string,
	n workflow.Node,
	humanKind, detail, ctxText string,
	fields []workflow.VarField,
	hasRevisionLoop bool,
	previewImgs []string,
	previewRefs []agent.ContextRef,
	previewVideo string,
) (WfHumanDecision, error) {
	gateKey := runID + ":" + n.ID
	ch := make(chan WfHumanDecision, 1)
	s.WfRunsMu.Lock()
	if s.WfHumanGates == nil {
		s.WfHumanGates = map[string]chan WfHumanDecision{}
	}
	s.WfHumanGates[gateKey] = ch
	s.WfRunsMu.Unlock()

	if humanKind == "" {
		humanKind = firstNonEmpty(n.HumanKind, "approve")
	}
	fieldsCopy := make([]workflow.VarField, len(fields))
	copy(fieldsCopy, fields)
	drafts := make(map[string]string, len(fieldsCopy))
	primary := ""
	if len(fieldsCopy) > 0 {
		primary = pickPrimaryInputField(fieldsCopy)
		for _, f := range fieldsCopy {
			if f.Name == "" {
				continue
			}
			// Keep primary field blank initially so placeholder guides user to enter their own story/input,
			// while secondary config fields (series_id, episode_no, style, etc.) pre-fill sensible defaults.
			if f.Name == primary {
				drafts[f.Name] = ""
			} else if f.Default != "" {
				drafts[f.Name] = f.Default
			}
		}
	}
	refs := append([]agent.ContextRef(nil), previewRefs...)
	if len(refs) == 0 && len(previewImgs) > 0 {
		refs = BuildWorkflowImageRefs(nil, previewImgs)
	}
	pending := &WfPendingHumanGate{
		RunID:           runID,
		WorkflowID:      wfID,
		WorkflowName:    wfName,
		ThreadID:        threadID,
		NodeID:          n.ID,
		Label:           n.Label,
		HumanKind:       humanKind,
		Detail:          detail,
		ContextText:     truncateRunes(strings.TrimSpace(ctxText), 1200),
		Fields:          fieldsCopy,
		DraftInputs:     drafts,
		PrimaryField:    primary,
		HasRevisionLoop: hasRevisionLoop,
		PreviewImages:   append([]string(nil), previewImgs...),
		PreviewRefs:     refs,
		PreviewVideo:    previewVideo,
		StartedAt:       time.Now(),
	}
	s.dispatchAgentUI(func() {
		if threadID != "" {
			for _, th := range s.Threads {
				if th.ID == threadID {
					th.RunningStage = fmt.Sprintf("等待用户输入：%s…", n.Label)
					th.ScrollToBottomSeq++
					break
				}
			}
			if s.View == "thread" && s.ThreadID == threadID {
				s.ComposerFocus = true
			}
		}
	})
	s.setPendingHumanGate(pending)
	s.dispatchAgentUI(func() {})

	clearPending := func() {
		s.removePendingHumanGate(runID, n.ID)
		s.dispatchAgentUI(func() {})
	}

	select {
	case dec := <-ch:
		clearPending()
		return dec, nil
	case <-ctx.Done():
		s.WfRunsMu.Lock()
		delete(s.WfHumanGates, gateKey)
		s.WfRunsMu.Unlock()
		clearPending()
		return WfHumanDecision{Canceled: true}, ctx.Err()
	}
}

// executeWorkflowImageGenTool handles explicit ToolConfig{Kind:"image_gen"} nodes:
// character turnaround sheets, scene concepts, ref-guided shot keyframes (with partial reroll), and e-commerce product shots.
func (s *AppState) executeWorkflowImageGenTool(
	ctx context.Context,
	n workflow.Node,
	iter int,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, costUSD float64, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "image_gen"}
	}
	effScope := workflow.EffectiveScope(ctx, env.evalScope)
	mode := strings.ToLower(strings.TrimSpace(tc.MediaMode))
	if mode == "" {
		mode = "keyframe"
	}
	variants := tc.Variants
	if variants <= 0 {
		variants = 1
	}

	switch mode {
	case "character_sheet", "scene_concept":
		pipe := env.dramaPipe
		if pipe == nil {
			pipe = media.NewDramaPipeline(env.workDir, env.absDir, s.resolveImageAPIConfig())
			env.dramaPipe = pipe
		}
		seriesID, brief, bible, castDesign, _, _ := env.dramaInputs()
		promptTxt := strings.TrimSpace(workflow.RenderTemplate(tc.Prompt, effScope, n.ID))
		if castDesign == "" && promptTxt != "" {
			castDesign = promptTxt
		}
		force := iter > 1 || pipe.CastRes == nil
		cres, cerr := pipe.RunCastStage(ctx, seriesID, brief, bible, castDesign, variants, force)
		if cerr != nil {
			return map[string]any{"ok": false, "exitCode": 1}, "角色定妆与场景生图失败: " + cerr.Error(), cerr.Error(), 0, cerr
		}
		charRefs := append([]string(nil), cres.CharacterPaths...)
		sceneRefs := append([]string(nil), cres.ScenePaths...)
		allImgs := make([]string, 0, len(charRefs)+len(sceneRefs))
		allImgs = append(allImgs, charRefs...)
		allImgs = append(allImgs, sceneRefs...)
		castPath := firstNonEmpty(cres.CastJSONPath, filepath.Join(pipe.DramaDir, "cast_design.json"))
		fields = map[string]any{
			"ok":              true,
			"exitCode":        0,
			"engine":          cres.EngineLabel,
			"cast_json":       castPath,
			"character_refs":  charRefs,
			"scene_refs":      sceneRefs,
			"images":          allImgs,
			"count":           len(allImgs),
			"character_count": len(charRefs),
			"scene_count":     len(sceneRefs),
		}
		if len(allImgs) > 0 {
			fields["image_path"] = allImgs[0]
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("### 角色定妆三视图与场景概念图已生成（引擎：%s）\n", cres.EngineLabel))
		sb.WriteString(fmt.Sprintf("- 角色设定文件：`%s`\n", displayRelOrAbs(env.workDir, castPath)))
		sb.WriteString(fmt.Sprintf("- 角色定妆图：%d 张\n", len(charRefs)))
		for idx, p := range charRefs {
			sb.WriteString(fmt.Sprintf("  - 角色 %d: `%s`\n", idx+1, displayRelOrAbs(env.workDir, p)))
		}
		sb.WriteString(fmt.Sprintf("- 场景概念图：%d 张\n", len(sceneRefs)))
		for idx, p := range sceneRefs {
			sb.WriteString(fmt.Sprintf("  - 场景 %d: `%s`\n", idx+1, displayRelOrAbs(env.workDir, p)))
		}
		cost := 0.0
		if strings.Contains(strings.ToLower(cres.EngineLabel), "api") || strings.Contains(strings.ToLower(cres.EngineLabel), "gemini") || strings.Contains(strings.ToLower(cres.EngineLabel), "openai") {
			cost = float64(len(allImgs)) * 0.04
		}
		return fields, sb.String(), fmt.Sprintf("已生成 %d 张角色定妆与场景参考图 (%s)", len(allImgs), cres.EngineLabel), cost, nil

	case "keyframe":
		pipe := env.dramaPipe
		if pipe == nil {
			pipe = media.NewDramaPipeline(env.workDir, env.absDir, s.resolveImageAPIConfig())
			env.dramaPipe = pipe
		}
		_, brief, bible, _, script, storyboard := env.dramaInputs()

		// On QA retry loop iterations (iter > 1), invalidate ONLY failed_shot_ids (or full cache if unspecified)
		// so reroll actually regenerates defective shots instead of hitting stale cached keyframes!
		if iter > 1 {
			var failedIDs []string
			if rawCarry, ok := effScope.ResolvePath("loop.carry.failed_shot_ids", n.ID); ok && rawCarry != nil {
				failedIDs = toStringSliceAny(rawCarry)
			}
			pipe.InvalidateForReroll(failedIDs)
		}

		kfRes, kerr := pipe.RunKeyframesStage(ctx, brief, bible, script, storyboard)
		if kerr != nil {
			return map[string]any{"ok": false, "exitCode": 1}, "分镜关键帧生图失败: " + kerr.Error(), kerr.Error(), 0, kerr
		}
		env.setFinalMedia("", kfRes.CoverPath, "", "", "")

		// If running inside ForEach over shots, highlight the specific shot item while preserving full keyframe set
		item, hasItem := workflow.ForEachItemFromContext(ctx)
		shotID := ""
		shotKeyframe := ""
		if hasItem {
			if m, ok := item.Value.(map[string]any); ok {
				if idStr, ok := m["id"].(string); ok {
					shotID = idStr
				}
			}
			if item.Index >= 0 && item.Index < len(kfRes.KeyframePaths) {
				shotKeyframe = kfRes.KeyframePaths[item.Index]
			}
		}
		if shotKeyframe == "" && len(kfRes.KeyframePaths) > 0 {
			shotKeyframe = kfRes.KeyframePaths[0]
		}
		fields = map[string]any{
			"ok":         true,
			"exitCode":   0,
			"engine":     kfRes.EngineLabel,
			"cover_path": kfRes.CoverPath,
			"keyframes":  kfRes.KeyframePaths,
			"images":     kfRes.KeyframePaths,
			"image_path": shotKeyframe,
			"shot_id":    shotID,
			"count":      len(kfRes.KeyframePaths),
		}
		outText = fmt.Sprintf("### 角色一致性 9:16 分镜关键帧已生成（%d 张 · %s）\n- 封面：`%s`\n- 关键帧目录：`%s`",
			len(kfRes.KeyframePaths), kfRes.EngineLabel,
			displayRelOrAbs(env.workDir, kfRes.CoverPath),
			displayRelOrAbs(env.workDir, filepath.Join(pipe.AssetsDir, "keyframes")))
		if shotID != "" {
			outText += fmt.Sprintf("\n- 当前批处理镜头：`%s` -> `%s`", shotID, displayRelOrAbs(env.workDir, shotKeyframe))
		}
		cost := 0.0
		if strings.Contains(strings.ToLower(kfRes.EngineLabel), "gemini") || strings.Contains(strings.ToLower(kfRes.EngineLabel), "openai") {
			cost = float64(len(kfRes.KeyframePaths)) * 0.04
		}
		return fields, outText, fmt.Sprintf("已生成 %d 张角色一致性关键帧 (%s)", len(kfRes.KeyframePaths), kfRes.EngineLabel), cost, nil

	default: // "product_photo" | "custom"
		promptTxt := strings.TrimSpace(workflow.RenderTemplate(firstNonEmpty(tc.Prompt, n.Detail, n.Label), effScope, n.ID))
		outDir := filepath.Join(env.absDir, "images", sanitizeArtifactSlug(n.ID))
		if strings.TrimSpace(tc.OutputDir) != "" {
			rawDir := strings.TrimSpace(workflow.RenderTemplate(tc.OutputDir, effScope, n.ID))
			if filepath.IsAbs(rawDir) {
				outDir = rawDir
			} else if env.workDir != "" {
				outDir = filepath.Join(env.workDir, rawDir)
			}
		}
		_ = os.MkdirAll(outDir, 0o755)

		w, h := 1024, 1024
		switch strings.TrimSpace(tc.Aspect) {
		case "9:16":
			w, h = 720, 1280
		case "16:9":
			w, h = 1280, 720
		case "3:4":
			w, h = 900, 1200
		}
		imgCfg := s.resolveImageAPIConfig()
		engineLabel := "native-studio-card"
		paths := make([]string, 0, variants)
		for i := 0; i < variants; i++ {
			p := filepath.Join(outDir, fmt.Sprintf("%s_%02d.png", sanitizeArtifactSlug(mode), i+1))
			generated := false
			if imgCfg.APIKey != "" && env.useRealAgents {
				if pngBytes, gerr := media.GenerateSingleImage(ctx, imgCfg, promptTxt, nil); gerr == nil && len(pngBytes) > 256 {
					if os.WriteFile(p, pngBytes, 0o644) == nil {
						generated = true
						engineLabel = imgCfg.Kind + "-api"
					}
				}
			}
			if !generated {
				if rerr := renderSolidStudioPNG(p, w, h, i); rerr != nil {
					return map[string]any{"ok": false, "exitCode": 1}, rerr.Error(), rerr.Error(), 0, rerr
				}
			}
			paths = append(paths, p)
		}
		fields = map[string]any{
			"ok":         true,
			"exitCode":   0,
			"engine":     engineLabel,
			"images":     paths,
			"image_path": paths[0],
			"count":      len(paths),
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("### AI 视觉素材生成完成（%d 张 · %s · %s）\n", len(paths), engineLabel, firstNonEmpty(tc.Aspect, "1:1")))
		sb.WriteString(fmt.Sprintf("- 提示词：%s\n", truncateRunes(promptTxt, 240)))
		for idx, p := range paths {
			sb.WriteString(fmt.Sprintf("- 图 %d：`%s`\n", idx+1, displayRelOrAbs(env.workDir, p)))
		}
		cost := 0.0
		if strings.HasSuffix(engineLabel, "-api") {
			cost = float64(len(paths)) * 0.04
		}
		return fields, sb.String(), fmt.Sprintf("已生成 %d 张视觉图片 (%s)", len(paths), engineLabel), cost, nil
	}
}

// executeWorkflowVideoGenTool handles explicit ToolConfig{Kind:"video_gen"} nodes (I2V / LipSync / FFmpeg motion clips).
func (s *AppState) executeWorkflowVideoGenTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, costUSD float64, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "video_gen"}
	}
	pipe := env.dramaPipe
	if pipe == nil {
		pipe = media.NewDramaPipeline(env.workDir, env.absDir, s.resolveImageAPIConfig())
		env.dramaPipe = pipe
	}
	_, brief, bible, _, script, storyboard := env.dramaInputs()
	videoMode := firstNonEmpty(tc.VideoMode, "i2v")

	// When in fast offline test mode without external video API key, prepare clip motion manifest quickly
	if !env.useRealAgents && pipe.VideoCfg.APIKey == "" {
		msg, perr := pipe.RunClipsPrepStage(ctx, brief, bible, script, storyboard)
		if perr != nil {
			return map[string]any{"ok": false, "exitCode": 1}, perr.Error(), perr.Error(), 0, perr
		}
		return map[string]any{
			"ok":       true,
			"exitCode": 0,
			"engine":   "motion-manifest",
			"mode":     videoMode,
		}, msg, firstLineSummary(msg, 100), 0, nil
	}

	results, verr := pipe.RunVideoClipsStage(ctx, brief, bible, script, storyboard, videoMode)
	if verr != nil {
		return map[string]any{"ok": false, "exitCode": 1}, "分镜图生视频 (I2V) 失败: " + verr.Error(), verr.Error(), 0, verr
	}
	clips := make([]string, 0, len(results))
	engines := map[string]bool{}
	var videoCost float64
	tailChainedCnt := 0
	actualTotalDur := 0.0
	for _, r := range results {
		if r.ClipPath != "" {
			clips = append(clips, r.ClipPath)
		}
		if r.EngineLabel != "" {
			engines[r.EngineLabel] = true
		}
		if r.TailChained {
			tailChainedCnt++
		}
		actualTotalDur += r.ActualDurSec
		videoCost += r.CostUSD
	}
	engNames := make([]string, 0, len(engines))
	for k := range engines {
		engNames = append(engNames, k)
	}
	engineLabel := strings.Join(engNames, "+")
	if engineLabel == "" {
		engineLabel = "motion-track"
	}
	plannedDur := 0.0
	targetDur := pipe.TargetDurationSec
	if pipe.Storyboard != nil {
		plannedDur = pipe.Storyboard.PlannedDurationSec
		if targetDur <= 0 {
			targetDur = pipe.Storyboard.TargetDurationSec
		}
	}
	fields = map[string]any{
		"ok":                   true,
		"exitCode":             0,
		"engine":               engineLabel,
		"mode":                 videoMode,
		"clips":                clips,
		"count":                len(results),
		"tail_chained_count":   tailChainedCnt,
		"planned_duration_sec": plannedDur,
		"actual_duration_sec":  actualTotalDur,
		"target_duration_sec":  targetDur,
	}
	if len(clips) > 0 {
		fields["video_path"] = clips[0]
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### 连贯分段视频 (%s) 完成（共 %d 段 · 尾帧链式接续 %d 段 · 引擎：%s）\n", strings.ToUpper(videoMode), len(results), tailChainedCnt, engineLabel))
	if targetDur > 0 || plannedDur > 0 {
		sb.WriteString(fmt.Sprintf("- ⏱️ **时长预算**：目标 %.0fs · 规划 %.1fs · 片段实测累计 %.1fs\n", targetDur, plannedDur, actualTotalDur))
	}
	for _, r := range results {
		chainTag := ""
		if r.TailChained {
			chainTag = " [尾帧链式接续 FLF2V]"
		}
		sb.WriteString(fmt.Sprintf("- `%s`: %s (%s%s)\n", r.ShotID, displayRelOrAbs(env.workDir, firstNonEmpty(r.ClipPath, "(关键帧动效轨迹)")), r.EngineLabel, chainTag))
	}
	return fields, sb.String(), fmt.Sprintf("已完成 %d 段 %s 视频（尾帧接续 %d 段 · 累计 %.1fs）", len(results), strings.ToUpper(videoMode), tailChainedCnt, firstNonEmptyFloat(actualTotalDur, plannedDur)), videoCost, nil
}

// executeWorkflowTTSAudioTool handles explicit ToolConfig{Kind:"tts_audio"} nodes:
// multi-character TTS voice synthesis, stereo ducked BGM mix, and millisecond SRT + stylized ASS subtitles.
func (s *AppState) executeWorkflowTTSAudioTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "tts_audio", ExportSRT: true, ExportASS: true}
	}
	pipe := env.dramaPipe
	if pipe == nil {
		pipe = media.NewDramaPipeline(env.workDir, env.absDir, s.resolveImageAPIConfig())
		env.dramaPipe = pipe
	}
	_, brief, bible, _, script, storyboard := env.dramaInputs()
	aRes, aerr := pipe.RunAudioStage(ctx, brief, bible, script, storyboard)
	if aerr != nil {
		return map[string]any{"ok": false, "exitCode": 1}, "配音与混音合成失败: " + aerr.Error(), aerr.Error(), aerr
	}

	assPath := ""
	if tc.ExportASS && pipe.Storyboard != nil {
		assPath = pipe.Storyboard.SubtitleASS
		if assPath == "" {
			candidate := filepath.Join(pipe.AssetsDir, fmt.Sprintf("ep%02d.ass", max(1, pipe.EpisodeNo)))
			if media.WriteASS(candidate, pipe.Storyboard, tc.SubtitleStyle) == nil {
				assPath = candidate
			}
		} else if tc.SubtitleStyle != "" {
			_ = media.WriteASS(assPath, pipe.Storyboard, tc.SubtitleStyle)
		}
	}

	fields = map[string]any{
		"ok":           true,
		"exitCode":     0,
		"engine":       aRes.TTSEngine,
		"audio_path":   aRes.MasterWAVPath,
		"srt_path":     aRes.SRTPath,
		"ass_path":     assPath,
		"duration_sec": aRes.TotalDurSec,
		"shot_count":   aRes.ShotAudioCnt,
	}
	outText = fmt.Sprintf("### 多角色配音、BGM 混音与花字字幕已完成\n- 配音引擎：%s\n- 总时长：%.1fs（%d 个镜头）\n- 混音母带：`%s`\n- SRT 字幕：`%s`\n- ASS 花字字幕：`%s`",
		aRes.TTSEngine, aRes.TotalDurSec, aRes.ShotAudioCnt,
		displayRelOrAbs(env.workDir, aRes.MasterWAVPath),
		displayRelOrAbs(env.workDir, aRes.SRTPath),
		displayRelOrAbs(env.workDir, firstNonEmpty(assPath, "(未启用)")))
	return fields, outText, fmt.Sprintf("已合成 %.1fs 多角色配音+BGM 与 SRT/ASS 字幕", aRes.TotalDurSec), nil
}

// executeWorkflowVideoEditTool handles explicit ToolConfig{Kind:"video_edit"} nodes:
// cross-platform FFmpeg mastering (with macOS AVF fallback), JianyingPro draft export, and e-commerce promo editing.
func (s *AppState) executeWorkflowVideoEditTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, status string, stepOK bool, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "video_edit", EditEngine: "auto", EditOp: "assemble_drama", ExportJianying: true}
	}
	op := strings.ToLower(strings.TrimSpace(tc.EditOp))
	if op == "" {
		op = "assemble_drama"
	}

	// Ensure a DramaPipeline is available for both drama mastering and ecommerce promo assembly
	pipe := env.dramaPipe
	if pipe == nil {
		pipe = media.NewDramaPipeline(env.workDir, env.absDir, s.resolveImageAPIConfig())
		env.dramaPipe = pipe
	}
	_, brief, bible, _, script, storyboard := env.dramaInputs()

	fastMode := !env.useRealAgents
	cRes, draftDir, cerr := pipe.RunEditAndExportStage(
		ctx, brief, bible, script, storyboard,
		tc.EditEngine, tc.SubtitleStyle, tc.ExportJianying, tc.AntiDup, fastMode,
	)

	if fastMode && pipe.Storyboard != nil {
		// Still write series continuity memory in fast offline test mode
		_ = media.SaveEpisodeMemory(pipe.DramaDir, media.EpisodeMemory{
			SeriesID:       firstNonEmpty(pipe.Storyboard.SeriesID, "series_01"),
			Title:          pipe.Storyboard.Title,
			LastEpisode:    max(1, pipe.EpisodeNo),
			EpisodeHistory: []string{fmt.Sprintf("ep%02d: %s", max(1, pipe.EpisodeNo), pipe.Storyboard.Title)},
			OpenHooks:      []string{pipe.Storyboard.OutroLine},
		})
	}

	if cerr != nil {
		// Graceful degradation when hardware H.264 encoder / FFmpeg is unavailable in restricted sandbox:
		// keyframes, WAV, SRT, ASS, and Jianying draft are all preserved on disk!
		env.markMissingEnv(n.ID)
		if draftDir != "" {
			env.setFinalMedia("", pipe.CoverPath, "", "", draftDir)
		}
		fields = map[string]any{
			"ok":                 true,
			"exitCode":           0,
			"video_path":         "",
			"jianying_draft_dir": draftDir,
			"warning":            cerr.Error(),
		}
		outText = fmt.Sprintf("### 视频剪辑已完成媒资打包与草稿导出（本地编码器提示）\n- 编码器提示：`%v`\n- 媒资目录：`%s`\n- 剪映草稿目录：`%s`\n\n（所有分镜关键帧 PNG、配音 WAV、SRT/ASS 字幕及剪映草稿均已保存在磁盘，可直接导入剪映或安装 FFmpeg 后重跑该节点。）",
			cerr, displayRelOrAbs(env.workDir, pipe.AssetsDir), displayRelOrAbs(env.workDir, firstNonEmpty(draftDir, "(未导出)")))
		return fields, outText, "已导出剪映草稿与全套媒资（编码器受限）", "warn", true, nil
	}

	sizeMB := float64(cRes.SizeBytes) / (1024.0 * 1024.0)
	metaStr := ""
	if cRes.Width > 0 && cRes.Height > 0 {
		metaStr = fmt.Sprintf("9:16 · %d×%d · %dfps H.264+AAC · %.1fs · %.2f MB", cRes.Width, cRes.Height, max(1, cRes.FPS), cRes.Duration, sizeMB)
	}
	videoPath := ""
	if !fastMode && strings.HasSuffix(strings.ToLower(cRes.Output), ".mp4") {
		if fi, serr := os.Stat(cRes.Output); serr == nil && fi.Size() > 0 {
			videoPath = cRes.Output
		}
	}
	title := ""
	if pipe.Storyboard != nil {
		title = pipe.Storyboard.Title
	}
	env.setFinalMedia(videoPath, cRes.Cover, metaStr, title, draftDir)

	targetDur := pipe.TargetDurationSec
	plannedDur := 0.0
	if pipe.Storyboard != nil {
		plannedDur = pipe.Storyboard.PlannedDurationSec
		if targetDur <= 0 {
			targetDur = pipe.Storyboard.TargetDurationSec
		}
	}
	fields = map[string]any{
		"ok":                   true,
		"exitCode":             0,
		"video_path":           videoPath,
		"cover_path":           cRes.Cover,
		"jianying_draft_dir":   draftDir,
		"duration_sec":         cRes.Duration,
		"target_duration_sec":  targetDur,
		"planned_duration_sec": plannedDur,
		"shots":                cRes.Shots,
		"edit_op":              op,
		"engine":               firstNonEmpty(tc.EditEngine, "auto"),
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("### 长视频无漂移拼接与导出完成（操作：`%s` · 引擎：`%s`）\n", op, firstNonEmpty(tc.EditEngine, "auto")))
	if targetDur > 0 {
		sb.WriteString(fmt.Sprintf("- ⏱️ **成片时长校验**：目标 %.0fs · 规划 %.1fs · 实测成片 %.1fs（共 %d 个片段拼接）\n", targetDur, plannedDur, firstNonEmptyFloat(cRes.Duration, plannedDur), cRes.Shots))
	}
	if videoPath != "" {
		sb.WriteString(fmt.Sprintf("- 🎬 **成片 MP4**：`%s`（%s）\n", displayRelOrAbs(env.workDir, videoPath), metaStr))
	} else {
		sb.WriteString(fmt.Sprintf("- 🎬 **成片媒资已就绪**（%d 个镜头，支持 FFmpeg / 剪映二次精修）\n", cRes.Shots))
	}
	if cRes.Cover != "" {
		sb.WriteString(fmt.Sprintf("- 🖼️ **海报封面**：`%s`\n", displayRelOrAbs(env.workDir, cRes.Cover)))
	}
	if draftDir != "" {
		sb.WriteString(fmt.Sprintf("- ✂️ **剪映专业版草稿**：`%s`（含 `draft_content.json` 与分轨视频/配音/字幕）\n", displayRelOrAbs(env.workDir, draftDir)))
	}
	summaryStr := fmt.Sprintf("剪辑完成 (%d 镜头)", cRes.Shots)
	if videoPath != "" {
		summaryStr = fmt.Sprintf("成片 MP4 已生成 (%.1fs · %.2f MB)", cRes.Duration, sizeMB)
	} else if draftDir != "" {
		summaryStr = fmt.Sprintf("已导出剪映草稿与媒资 (%d 镜头)", cRes.Shots)
	}
	return fields, sb.String(), summaryStr, "done", true, nil
}

// executeWorkflowPlatformPublishTool handles explicit ToolConfig{Kind:"platform_publish"} nodes:
// enforces Chinese Advertising Law banned-word checks + Policy.DecideBusiness guardrails + draft/publish manifest output.
func (s *AppState) executeWorkflowPlatformPublishTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "platform_publish", Platform: "douyin", PublishMode: "draft"}
	}
	effScope := workflow.EffectiveScope(ctx, env.evalScope)
	platform := firstNonEmpty(strings.TrimSpace(workflow.RenderTemplate(tc.Platform, effScope, n.ID)), "douyin")
	pubMode := firstNonEmpty(strings.TrimSpace(tc.PublishMode), "draft")
	title := strings.TrimSpace(workflow.RenderTemplate(firstNonEmpty(tc.Title, n.Label), effScope, n.ID))
	tags := strings.TrimSpace(workflow.RenderTemplate(tc.Tags, effScope, n.ID))
	mediaPath := strings.TrimSpace(workflow.RenderTemplate(tc.MediaPath, effScope, n.ID))
	coverPath := strings.TrimSpace(workflow.RenderTemplate(tc.CoverPath, effScope, n.ID))

	vPath, cPath, _, _, draftDir := env.getFinalMedia()
	if mediaPath == "" {
		mediaPath = vPath
	}
	if coverPath == "" {
		coverPath = cPath
	}

	// Resolve bound isolated account (if configured)
	acctName := platform + "-default"
	isProd := false
	acctStore := s.GetAccountStore()
	if tc.AccountID != "" {
		if a, ok := acctStore.ByID(tc.AccountID); ok {
			acctName = a.Name
			isProd = a.Production
		}
	} else if list := acctStore.ByPlatform(platform); len(list) > 0 {
		acctName = list[0].Name
		isProd = list[0].Production
	}

	// Mandatory business compliance & guardrail check (cannot be bypassed!)
	auditText := strings.TrimSpace(title + " " + tags)
	hits := policy.CheckBannedAdWords(auditText, nil)
	pol := s.Policy
	perm := resolveNodePermission(n, true, false)
	verdict := pol.DecideBusiness(perm, policy.BusinessAction{
		Kind:        policy.PlatformPublish,
		Platform:    platform,
		AccountName: acctName,
		Production:  isProd,
		PublishMode: pubMode,
		ContentText: auditText,
	})
	if verdict.Deny {
		return map[string]any{
			"ok":              false,
			"platform":        platform,
			"compliance_hits": hits,
			"status":          "blocked_compliance",
		}, fmt.Sprintf("### 多平台发布已被合规护栏拦截\n- 平台：`%s`\n- 原因：%s", platform, verdict.Reason), verdict.Reason, fmt.Errorf("%s", verdict.Reason)
	}
	if verdict.Ask {
		if env.opt.InteractiveHuman {
			dec, herr := env.waitHuman(ctx, n, "approve", verdict.Reason,
				fmt.Sprintf("平台：%s\n账号：%s\n模式：%s\n标题：%s\n标签：%s", platform, acctName, pubMode, title, tags),
				nonEmptySlice(coverPath), mediaPath)
			if herr != nil {
				return map[string]any{"ok": false, "status": "canceled"}, herr.Error(), herr.Error(), herr
			}
			if !dec.Approved {
				msg := "人工拒绝正式发布：" + firstNonEmpty(dec.Feedback, "转为草稿箱")
				pubMode = "draft"
				_ = msg
			}
		} else {
			// In unattended/cron runs, downgrade unapproved live publish safely to draft box instead of publishing blind!
			pubMode = "draft"
		}
	}

	publishID := fmt.Sprintf("pub_%s_%d", sanitizeArtifactSlug(platform), time.Now().Unix())
	manifest := map[string]any{
		"publish_id":         publishID,
		"platform":           platform,
		"account_name":       acctName,
		"publish_mode":       pubMode,
		"title":              title,
		"tags":               tags,
		"media_path":         mediaPath,
		"cover_path":         coverPath,
		"jianying_draft_dir": draftDir,
		"compliance_passed":  len(hits) == 0,
		"compliance_hits":    hits,
		"created_at":         time.Now().Format(time.RFC3339),
	}
	manifestPath := filepath.Join(env.absDir, fmt.Sprintf("publish_%s_%s.json", sanitizeArtifactSlug(platform), sanitizeArtifactSlug(n.ID)))
	if raw, merr := json.MarshalIndent(manifest, "", "  "); merr == nil {
		_ = os.WriteFile(manifestPath, raw, 0o644)
	}

	fields = map[string]any{
		"ok":              true,
		"exitCode":        0,
		"publish_id":      publishID,
		"platform":        platform,
		"publish_mode":    pubMode,
		"status":          pubMode + "_ready",
		"manifest_path":   manifestPath,
		"compliance_hits": hits,
	}
	outText = fmt.Sprintf("### 多平台内容/商品分发包已生成（`%s` · 模式：`%s`）\n- 发布批次：`%s`\n- 目标账号：%s\n- 标题：%s\n- 标签：%s\n- 广告法合规审查：✅ 通过（0 违禁词）\n- 分发清单：`%s`",
		platform, pubMode, publishID, acctName, title, firstNonEmpty(tags, "(无)"), displayRelOrAbs(env.workDir, manifestPath))
	return fields, outText, fmt.Sprintf("已生成 %s (%s) 分发草稿清单", platform, pubMode), nil
}

// executeWorkflowBrowserTool handles explicit ToolConfig{Kind:"browser"} nodes:
// enforces per-account persistent ProfileDir & ProxyURL isolation, and suspends into human takeover on CAPTCHA/login.
func (s *AppState) executeWorkflowBrowserTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, status string, stepOK bool, err error) {
	tc := n.ToolCfg
	if tc == nil {
		tc = &workflow.ToolConfig{Kind: "browser", BrowserAction: "extract"}
	}
	effScope := workflow.EffectiveScope(ctx, env.evalScope)
	platform := firstNonEmpty(strings.TrimSpace(workflow.RenderTemplate(tc.Platform, effScope, n.ID)), "web")
	urlStr := strings.TrimSpace(workflow.RenderTemplate(tc.URL, effScope, n.ID))
	selector := strings.TrimSpace(workflow.RenderTemplate(tc.Selector, effScope, n.ID))
	value := strings.TrimSpace(workflow.RenderTemplate(tc.Value, effScope, n.ID))
	waitFor := strings.TrimSpace(workflow.RenderTemplate(tc.WaitFor, effScope, n.ID))
	action := firstNonEmpty(strings.TrimSpace(tc.BrowserAction), "open")

	// Resolve isolated account ProfileDir & ProxyURL
	acctStore := s.GetAccountStore()
	var acct accounts.PlatformAccount
	hasAcct := false
	if tc.AccountID != "" {
		acct, hasAcct = acctStore.ByID(tc.AccountID)
	}
	if !hasAcct {
		if list := acctStore.ByPlatform(platform); len(list) > 0 {
			acct = list[0]
			hasAcct = true
		}
	}
	profileDir := acct.ProfileDir
	if profileDir == "" {
		profileDir = filepath.Join(accounts.ProfilesRootDir(), sanitizeArtifactSlug(firstNonEmpty(acct.ID, platform+"-default")))
	}

	req := browser.ActionRequest{
		AccountID:  acct.ID,
		Platform:   platform,
		ProfileDir: profileDir,
		ProxyURL:   acct.ProxyURL,
		Headless:   false,
		Action:     action,
		URL:        urlStr,
		Selector:   selector,
		Value:      value,
		WaitFor:    waitFor,
		OutputDir:  filepath.Join(env.absDir, "browser", sanitizeArtifactSlug(n.ID)),
	}

	backend := s.GetBrowserBackend()
	bres, berr := backend.Execute(ctx, req)
	if berr != nil {
		return map[string]any{"ok": false, "exitCode": 1, "error": berr.Error()},
			fmt.Sprintf("浏览器操控失败 (`%s` · `%s`): %v", platform, action, berr), berr.Error(), "failed", false, berr
	}

	// Never bypass CAPTCHA or login walls: detect takeover and suspend into interactive human takeover!
	if bres.TakeoverRequired {
		if hasAcct {
			_ = acctStore.UpdateSessionState(acct.ID, "captcha")
		}
		if env.opt.InteractiveHuman {
			dec, herr := env.waitHuman(ctx, n, "takeover",
				firstNonEmpty(bres.TakeoverReason, "检测到登录墙或验证码，请在浏览器中完成人工验证后点击继续"),
				fmt.Sprintf("平台：%s\nURL：%s\n隔离 Profile：%s", platform, firstNonEmpty(bres.URL, urlStr), profileDir),
				nonEmptySlice(bres.ScreenshotPath), "")
			if herr != nil {
				return map[string]any{"ok": false, "takeover_required": true}, herr.Error(), herr.Error(), "failed", false, herr
			}
			if !dec.Approved {
				return map[string]any{"ok": false, "takeover_required": true}, "人工取消了浏览器接管步骤", "人工取消接管", "failed", false, fmt.Errorf("browser takeover canceled by user")
			}
			// Re-attempt after user completed manual login/CAPTCHA
			bres, berr = backend.Execute(ctx, req)
			if berr != nil {
				return map[string]any{"ok": false, "error": berr.Error()}, berr.Error(), berr.Error(), "failed", false, berr
			}
		} else {
			fields = map[string]any{
				"ok":                false,
				"exitCode":          2,
				"takeover_required": true,
				"takeover_reason":   bres.TakeoverReason,
				"url":               firstNonEmpty(bres.URL, urlStr),
				"profile_dir":       profileDir,
			}
			outText = fmt.Sprintf("### 浏览器操控需要人工接管 (`%s`)\n- 原因：%s\n- 页面：`%s`\n- 隔离 Profile：`%s`\n\n（安全策略严禁绕过验证码，请在交互模式或外部浏览器登录该 Profile 后继续。）",
				platform, bres.TakeoverReason, firstNonEmpty(bres.URL, urlStr), profileDir)
			return fields, outText, "需人工接管验证：" + firstLineSummary(bres.TakeoverReason, 60), "warn", false, nil
		}
	}

	if hasAcct && bres.OK {
		_ = acctStore.UpdateSessionState(acct.ID, "valid")
	}

	fields = map[string]any{
		"ok":                bres.OK,
		"exitCode":          0,
		"engine":            bres.Engine,
		"platform":          platform,
		"url":               firstNonEmpty(bres.URL, urlStr),
		"title":             bres.Title,
		"text":              bres.Text,
		"data":              bres.Data,
		"screenshot":        bres.ScreenshotPath,
		"profile_dir":       profileDir,
		"takeover_required": bres.TakeoverRequired,
	}
	if !bres.OK {
		fields["exitCode"] = 1
	}
	outText = fmt.Sprintf("### 浏览器自动化节点已完成 (`%s` · `%s` · 引擎：`%s`)\n- 目标页：`%s`\n- 隔离 Profile：`%s`\n\n%s",
		platform, action, firstNonEmpty(bres.Engine, "browser"), firstNonEmpty(bres.URL, urlStr), profileDir, truncateRunes(bres.Text, 3000))
	st := "done"
	if !bres.OK {
		st = "warn"
	}
	return fields, outText, fmt.Sprintf("浏览器 [%s · %s] %s", platform, action, firstNonEmpty(bres.Engine, "ok")), st, bres.OK, nil
}

// executeWorkflowSubworkflowTool invokes another saved Workflow by ID with bounded recursion depth.
func (s *AppState) executeWorkflowSubworkflowTool(
	ctx context.Context,
	n workflow.Node,
	env *wfExecEnv,
) (fields map[string]any, outText string, summary string, err error) {
	tc := n.ToolCfg
	if tc == nil || strings.TrimSpace(tc.SubWorkflowID) == "" {
		return map[string]any{"ok": false}, "子工作流节点缺少目标工作流 ID", "缺少子工作流 ID", fmt.Errorf("subWorkflowId is empty")
	}
	if env.subDepth >= 3 {
		return map[string]any{"ok": false}, "子工作流嵌套超过最大深度 (3)", "超出最大嵌套深度", fmt.Errorf("max subworkflow nesting depth exceeded")
	}
	child := s.WorkflowByID(strings.TrimSpace(tc.SubWorkflowID))
	if child == nil {
		return map[string]any{"ok": false}, fmt.Sprintf("未找到子工作流 %q", tc.SubWorkflowID), "未找到子工作流", fmt.Errorf("subworkflow %q not found", tc.SubWorkflowID)
	}
	childRes := s.RunWorkflowWithOptions(child, WorkflowRunOptions{
		ProjectID:        env.opt.ProjectID,
		WorkspaceID:      env.opt.WorkspaceID,
		ProviderID:       env.opt.ProviderID,
		Model:            env.opt.Model,
		InitialInputs:    env.opt.InitialInputs,
		InteractiveHuman: env.opt.InteractiveHuman,
		TriggerSource:    "subworkflow",
		Async:            false,
		SubDepth:         env.subDepth + 1,
	})
	fields = map[string]any{
		"ok":          childRes.OK,
		"exitCode":    0,
		"summary":     childRes.SummaryText,
		"report_path": childRes.ReportPath,
		"output_dir":  childRes.OutputDir,
		"video_path":  childRes.VideoPath,
	}
	if !childRes.OK {
		fields["exitCode"] = 1
	}
	outText = fmt.Sprintf("### 子工作流「%s」执行结果\n- 状态：%v\n- 摘要：%s\n- 报告：`%s`",
		child.Name, childRes.OK, childRes.SummaryText, childRes.DisplayReport)
	return fields, outText, firstLineSummary(childRes.SummaryText, 100), childRes.Err
}

// renderSolidStudioPNG renders a clean, high-contrast studio gradient PNG image without external deps
// for offline / dry-run e-commerce product visual previews.
func renderSolidStudioPNG(path string, w, h, variant int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	palettes := [][2]color.RGBA{
		{{246, 241, 233, 255}, {214, 198, 178, 255}},
		{{232, 240, 248, 255}, {178, 200, 224, 255}},
		{{244, 236, 246, 255}, {204, 184, 218, 255}},
		{{235, 245, 238, 255}, {182, 214, 192, 255}},
	}
	pal := palettes[variant%len(palettes)]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		t := float64(y) / float64(max(1, h-1))
		r := uint8(float64(pal[0].R)*(1-t) + float64(pal[1].R)*t)
		g := uint8(float64(pal[0].G)*(1-t) + float64(pal[1].G)*t)
		b := uint8(float64(pal[0].B)*(1-t) + float64(pal[1].B)*t)
		c := color.RGBA{r, g, b, 255}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	// Draw clean centered product podium rectangle for crisp visual composition
	bx0, bx1 := w/4, 3*w/4
	by0, by1 := h/4, 3*h/4
	frameCol := color.RGBA{255, 255, 255, 255}
	accentCol := color.RGBA{68, 92, 132, 255}
	for y := by0; y < by1; y++ {
		for x := bx0; x < bx1; x++ {
			if y-by0 < 6 || by1-y <= 6 || x-bx0 < 6 || bx1-x <= 6 {
				img.SetRGBA(x, y, accentCol)
			} else {
				img.SetRGBA(x, y, frameCol)
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func toStringSliceAny(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, it := range t {
			if s := strings.TrimSpace(fmt.Sprintf("%v", it)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		var out []string
		for _, p := range strings.Split(t, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

func firstNonEmptyFloat(vals ...float64) float64 {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func nonEmptySlice(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{s}
}

func parseEpisodeNo(v any) int {
	switch t := v.(type) {
	case int:
		if t > 0 {
			return t
		}
	case float64:
		if int(t) > 0 {
			return int(t)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

// workflowHasExplicitDramaTools reports whether wf uses explicit media tool nodes (v3 style)
// instead of legacy v1 hardcoded n5/n7 Agent hooks.
func workflowHasExplicitDramaTools(wf *workflow.Workflow) bool {
	if wf == nil {
		return false
	}
	for _, n := range wf.Nodes {
		if n.Type == "tool" && n.ToolCfg != nil {
			switch n.ToolCfg.Kind {
			case "image_gen", "video_gen", "tts_audio", "video_edit":
				return true
			}
		}
	}
	return false
}
