package workflow

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestForEachConcurrentAndFilterExpr(t *testing.T) {
	wf := &Workflow{
		ID:       "wf_foreach",
		Defaults: Defaults{Concurrency: 2},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{
				ID: "n2", Type: "tool", Label: "Batch Keyframes",
				ToolCfg: &ToolConfig{Kind: "image_gen", MediaMode: "keyframe"},
				ForEach: &ForEachConfig{
					Enabled:     true,
					ItemsExpr:   "{{n1.shots}}",
					FilterExpr:  "{{shot.needs_reroll}} == true",
					ItemVar:     "shot",
					Concurrency: 3,
				},
			},
			{ID: "n3", Type: "output", Label: "Done"},
		},
		Edges: []Edge{{From: "n1", To: "n2"}, {From: "n2", To: "n3"}},
	}

	shots := []any{
		map[string]any{"id": "shot_01", "needs_reroll": true},
		map[string]any{"id": "shot_02", "needs_reroll": false},
		map[string]any{"id": "shot_03", "needs_reroll": true},
	}

	var mu sync.Mutex
	seen := []string{}
	scope := NewEvalScope()
	err := ExecuteWithOptions(context.Background(), wf, RunOptions{
		Scope:         scope,
		InitialInputs: map[string]any{"shots": shots},
	}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		if n.ID == "n2" {
			eff := EffectiveScope(ctx, scope)
			idVal, ok := eff.ResolvePath("shot.id", n.ID)
			if !ok {
				t.Errorf("expected shot.id resolved in ForEach local scope")
			}
			idStr, _ := idVal.(string)
			mu.Lock()
			seen = append(seen, idStr)
			mu.Unlock()
			return NodeResult{Output: "rendered:" + idStr, Outputs: map[string]any{"shot_id": idStr}}, nil
		}
		return NodeResult{Output: "ok"}, nil
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteWithOptions failed: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("expected FilterExpr to run only 2 reroll shots, ran %v", seen)
	}
	cnt, ok := scope.ResolvePath("n2.count", "n3")
	if !ok || cnt != 2 {
		t.Fatalf("expected n2.count == 2, got %v (ok=%v)", cnt, ok)
	}
}

func TestCheckpointSaveLoadAndResume(t *testing.T) {
	cpPath := filepath.Join(t.TempDir(), "checkpoint.json")
	wf := &Workflow{
		ID:       "wf_resume",
		Defaults: Defaults{Concurrency: 1},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{ID: "n2", Type: "agent", Label: "Expensive Step"},
			{ID: "n3", Type: "tool", Label: "Flaky Step"},
			{ID: "n4", Type: "output", Label: "Done"},
		},
		Edges: []Edge{{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"}},
	}

	var n2Runs, n3Runs, n4Runs atomic.Int32
	// Run 1: n3 fails -> checkpoint records n1, n2 completed and n3 failed
	err := ExecuteWithOptions(context.Background(), wf, RunOptions{
		CheckpointPath: cpPath,
	}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		switch n.ID {
		case "n2":
			n2Runs.Add(1)
			return NodeResult{Output: "expensive-val", Outputs: map[string]any{"answer": "42"}, CostUSD: 0.25}, nil
		case "n3":
			n3Runs.Add(1)
			return NodeResult{}, errors.New("network timeout")
		case "n4":
			n4Runs.Add(1)
		}
		return NodeResult{Output: "ok"}, nil
	}, nil)
	if err == nil {
		t.Fatal("expected run 1 to fail at n3")
	}
	if n2Runs.Load() != 1 || n3Runs.Load() != 1 || n4Runs.Load() != 0 {
		t.Fatalf("unexpected run 1 counts: n2=%d n3=%d n4=%d", n2Runs.Load(), n3Runs.Load(), n4Runs.Load())
	}

	// Load checkpoint and resume -> n2 must NOT re-execute, while n3 & n4 execute using n2's cached output!
	cp, err := LoadCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("LoadCheckpoint failed: %v", err)
	}
	scope2 := NewEvalScope()
	var n3SawAnswer any
	err = ExecuteWithOptions(context.Background(), wf, RunOptions{
		Scope:          scope2,
		CheckpointPath: cpPath,
		ResumeFrom:     cp,
	}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		switch n.ID {
		case "n2":
			n2Runs.Add(1)
		case "n3":
			n3Runs.Add(1)
			n3SawAnswer, _ = scope2.ResolvePath("n2.answer", n.ID)
			return NodeResult{Output: "recovered"}, nil
		case "n4":
			n4Runs.Add(1)
		}
		return NodeResult{Output: "ok"}, nil
	}, nil)
	if err != nil {
		t.Fatalf("resumed run failed: %v", err)
	}
	if n2Runs.Load() != 1 {
		t.Fatalf("expected n2 to be skipped from checkpoint cache (runs=1), got %d", n2Runs.Load())
	}
	if n3Runs.Load() != 2 || n4Runs.Load() != 1 {
		t.Fatalf("expected n3 re-run and n4 run, got n3=%d n4=%d", n3Runs.Load(), n4Runs.Load())
	}
	if n3SawAnswer != "42" {
		t.Fatalf("expected n3 to see cached n2.answer='42', got %v", n3SawAnswer)
	}
}

func TestPollAsyncJobSuccessAndCancel(t *testing.T) {
	polls := 0
	var progresses []int
	st, err := PollAsyncJob(context.Background(), AsyncPollOptions{
		Interval: 5 * time.Millisecond,
		MaxWait:  2 * time.Second,
		OnProgress: func(s AsyncJobState) {
			progresses = append(progresses, s.ProgressPct)
		},
	}, func(ctx context.Context) (AsyncJobState, error) {
		polls++
		if polls < 3 {
			return AsyncJobState{JobID: "job_1", Status: "running", ProgressPct: polls * 30}, nil
		}
		return AsyncJobState{JobID: "job_1", Status: "succeeded", ProgressPct: 100, ResultURL: "https://cdn.example.com/clip.mp4"}, nil
	})
	if err != nil || st.Status != "succeeded" || st.ResultURL == "" || len(progresses) < 3 {
		t.Fatalf("unexpected PollAsyncJob result: st=%+v err=%v progresses=%v", st, err, progresses)
	}

	// Cancellation test
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = PollAsyncJob(cctx, AsyncPollOptions{Interval: 10 * time.Millisecond, MaxWait: time.Second}, func(ctx context.Context) (AsyncJobState, error) {
		return AsyncJobState{Status: "running"}, nil
	})
	if err == nil {
		t.Fatal("expected canceled PollAsyncJob to return error")
	}
}

func TestAllPresetTemplatesZeroBlockingValidationErrors(t *testing.T) {
	tpls := PresetTemplates()
	if len(tpls) < 13 {
		t.Fatalf("expected at least 13 built-in templates (including 5 e-commerce), got %d", len(tpls))
	}
	ecomCount := 0
	for _, tpl := range tpls {
		if tpl.Category == "ecommerce" {
			ecomCount++
		}
		wf := InstantiateTemplate(tpl.ID, "wf_val_"+tpl.ID, "antigravity", "gemini-4-neon", "高")
		issues := ValidateWorkflow(wf, nil)
		if HasBlockingErrors(issues) {
			t.Errorf("template %s has blocking validation errors: %+v", tpl.ID, issues)
		}
	}
	if ecomCount < 5 {
		t.Fatalf("expected at least 5 ecommerce templates, got %d", ecomCount)
	}
}

func TestNormalizeLegacyShortDramaAddsStartInputSchema(t *testing.T) {
	legacy := &Workflow{
		ID:       "wf_legacy_drama",
		Name:     "AI 短剧全流程制作",
		Desc:     "创意题材 → 世界观与角色人设 → 分集剧本",
		Template: "ai_short_drama",
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "创意与题材输入", Detail: "输入题材（悬疑反转/都市甜宠/古风）、目标集数与 9:16 竖屏规格"},
			{ID: "n2", Type: "agent", Label: "故事大纲与角色人设", Prompt: "根据输入题材设计完整短剧世界观"},
		},
		Edges: []Edge{{From: "n1", To: "n2"}},
	}
	NormalizeWorkflow(legacy)
	if !legacy.Nodes[0].WaitForInput {
		t.Fatalf("expected legacy short-drama trigger to enable WaitForInput")
	}
	if len(legacy.Nodes[0].InputSchema) == 0 || legacy.Nodes[0].InputSchema[0].Name != "topic" {
		t.Fatalf("expected legacy short-drama trigger to gain topic InputSchema, got %+v", legacy.Nodes[0].InputSchema)
	}
	if !NodeNeedsStartInput(legacy.Nodes[0]) {
		t.Fatalf("expected NodeNeedsStartInput=true for upgraded legacy short-drama trigger")
	}
	cronNode := Node{ID: "c1", Type: "trigger", Label: "定时触发", Icon: "calendar-clock", Detail: "0 9 * * 1-5", InputSchema: []VarField{{Name: "threshold", Type: "number", Default: "10"}}}
	if NodeNeedsStartInput(cronNode) {
		t.Fatalf("scheduled cron trigger with optional default fields must NOT block for manual start input")
	}

	// Verify upgraded short-drama trigger also gained target_duration, clip_duration_range, continuity_mode
	wantFields := map[string]bool{"topic": false, "target_duration": false, "clip_duration_range": false, "continuity_mode": false}
	for _, f := range legacy.Nodes[0].InputSchema {
		if _, ok := wantFields[f.Name]; ok {
			wantFields[f.Name] = true
		}
	}
	for k, ok := range wantFields {
		if !ok {
			t.Fatalf("expected upgraded legacy short-drama trigger to include %q, got %+v", k, legacy.Nodes[0].InputSchema)
		}
	}

	// Verify fresh ai_short_drama preset template exposes duration/continuity schema and FLF2V video node
	wf := InstantiateTemplate("ai_short_drama", "wf_drama_v2", "", "", "高")
	if wf == nil || len(wf.Nodes) != 16 {
		t.Fatalf("expected 16-node ai_short_drama template, got %+v", wf)
	}
	foundVideoFLF := false
	for _, nd := range wf.Nodes {
		if nd.ID == "n10" && nd.ToolCfg != nil && nd.ToolCfg.Kind == "video_gen" && nd.ToolCfg.VideoMode == "flf2v" {
			foundVideoFLF = true
		}
	}
	if !foundVideoFLF {
		t.Fatalf("expected n10 in ai_short_drama template to default to flf2v tail-chained mode")
	}
}
