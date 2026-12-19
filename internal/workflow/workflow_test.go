package workflow

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestExecuteBoundedRetryLoop(t *testing.T) {
	wf := &Workflow{
		ID:       "wf_retry",
		Defaults: Defaults{Concurrency: 2, CostCapUSD: 10},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{ID: "n2", Type: "agent", Label: "Fix"},
			{ID: "n3", Type: "cond", Label: "Pass?"},
			{ID: "n4", Type: "output", Label: "Done"},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4", Branch: "yes"},
			{From: "n3", To: "n2", Branch: "no", Loop: true, MaxIterations: 2},
		},
	}

	// Succeeds on 2nd attempt
	runs := 0
	err := Execute(context.Background(), wf, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		if n.ID == "n2" {
			runs++
		}
		if n.ID == "n3" {
			if iter == 1 {
				return NodeResult{Branch: "no"}, nil
			}
			return NodeResult{Branch: "yes"}, nil
		}
		return NodeResult{Output: "ok", CostUSD: 0.1}, nil
	}, nil)
	if err != nil || runs != 2 {
		t.Fatalf("err=%v runs=%d", err, runs)
	}

	// Exceeding MaxIterations terminates cleanly with ErrMaxIterations
	err = Execute(context.Background(), wf, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		if n.ID == "n3" {
			return NodeResult{Branch: "no"}, nil
		}
		return NodeResult{Output: "ok"}, nil
	}, nil)
	if !errors.Is(err, ErrMaxIterations) {
		t.Fatalf("expected ErrMaxIterations, got %v", err)
	}
}

func TestPresetTemplatesDAGValidationAndAIShortDrama(t *testing.T) {
	templates := PresetTemplates()
	if len(templates) < 8 {
		t.Fatalf("expected at least 8 preset templates, got %d", len(templates))
	}
	foundDrama := false
	for _, tpl := range templates {
		wf := InstantiateTemplate(tpl.ID, "wf_"+tpl.ID, "antigravity", "gemini-4-neon", "高")
		if len(wf.Nodes) != tpl.NodeCount {
			t.Errorf("template %s: expected NodeCount=%d, got %d", tpl.ID, tpl.NodeCount, len(wf.Nodes))
		}
		// YAML serialization round-trip
		raw, err := wf.MarshalYAML()
		if err != nil {
			t.Fatalf("template %s MarshalYAML failed: %v", tpl.ID, err)
		}
		parsed, err := ParseYAML(raw)
		if err != nil || len(parsed.Nodes) != len(wf.Nodes) {
			t.Fatalf("template %s ParseYAML round-trip failed: err=%v", tpl.ID, err)
		}
		// Execute DAG cleanly (zero cycle errors!)
		var ran atomic.Int32
		if err := Execute(context.Background(), wf, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
			ran.Add(1)
			if n.Type == "cond" {
				return NodeResult{Branch: "yes", Output: "pass"}, nil
			}
			return NodeResult{Output: "ok", CostUSD: 0.05}, nil
		}, nil); err != nil {
			t.Fatalf("template %s Execute failed: %v", tpl.ID, err)
		}
		if int(ran.Load()) != len(wf.Nodes) {
			t.Errorf("template %s: expected all %d nodes executed, got %d", tpl.ID, len(wf.Nodes), ran.Load())
		}
		if tpl.ID == "ai_short_drama" {
			foundDrama = true
			if wf.Defaults.Concurrency < 3 {
				t.Errorf("expected AI short drama concurrency >= 3 for parallel visual/video/audio tier, got %d", wf.Defaults.Concurrency)
			}
		}
	}
	if !foundDrama {
		t.Fatalf("expected ai_short_drama preset template")
	}
}

func TestExecuteMultiBranchDiamondDeadPathElimination(t *testing.T) {
	wf := &Workflow{
		ID:       "wf_diamond",
		Defaults: Defaults{Concurrency: 2},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{
				ID: "n2", Type: "cond", Label: "Router",
				Branches: []ConditionBranch{
					{ID: "if", Label: "High", Conditions: []ConditionRule{{LeftVar: "n1.score", Op: "gte", RightVal: "90"}}},
					{ID: "elif_1", Label: "Mid", Conditions: []ConditionRule{{LeftVar: "n1.score", Op: "gte", RightVal: "60"}}},
					{ID: "else", Label: "Low", IsElse: true},
				},
			},
			{ID: "a", Type: "agent", Label: "Branch A"},
			{ID: "b", Type: "agent", Label: "Branch B"},
			{ID: "c", Type: "agent", Label: "Branch C"},
			{ID: "m", Type: "output", Label: "Merge"},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "a", Branch: "if"},
			{From: "n2", To: "b", Branch: "elif_1"},
			{From: "n2", To: "c", Branch: "else"},
			{From: "a", To: "m"},
			{From: "b", To: "m"},
			{From: "c", To: "m"},
		},
	}

	var mu sync.Mutex
	ran := map[string]int{}
	skipped := map[string]bool{}
	err := ExecuteWithOptions(context.Background(), wf, RunOptions{
		InitialInputs: map[string]any{"score": 75},
	}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		mu.Lock()
		ran[n.ID]++
		mu.Unlock()
		return NodeResult{Output: "ok-" + n.ID}, nil
	}, func(ev Event) {
		if ev.Status == "skipped" {
			mu.Lock()
			skipped[ev.NodeID] = true
			mu.Unlock()
		}
	})
	if err != nil {
		t.Fatalf("ExecuteWithOptions failed: %v", err)
	}
	if ran["b"] != 1 || ran["a"] != 0 || ran["c"] != 0 || ran["m"] != 1 {
		t.Fatalf("unexpected diamond execution counts: %+v", ran)
	}
	if !skipped["a"] || !skipped["c"] {
		t.Fatalf("expected branches a and c to be marked skipped, got %+v", skipped)
	}
}

func TestExecuteConditionalLoopSubgraphExternalEdgeAndCarry(t *testing.T) {
	// External node "ext" feeds "b" inside loop subgraph S = {a, b}.
	// On retry, "b" must NOT deadlock waiting for "ext" to re-run!
	wf := &Workflow{
		ID:       "wf_loop_sub",
		Defaults: Defaults{Concurrency: 2},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{ID: "ext", Type: "agent", Label: "External Context"},
			{ID: "a", Type: "agent", Label: "Draft"},
			{ID: "b", Type: "agent", Label: "Score"},
			{ID: "out", Type: "output", Label: "Done"},
		},
		Edges: []Edge{
			{From: "n1", To: "ext"},
			{From: "n1", To: "a"},
			{From: "ext", To: "b"},
			{From: "a", To: "b"},
			{From: "b", To: "out"},
			{
				From: "b", To: "a", Loop: true,
				LoopCfg: &LoopConfig{
					Enabled:       true,
					Mode:          "until",
					MaxIterations: 3,
					OnMaxReached:  "continue",
					Conditions:    []ConditionRule{{LeftVar: "b.score", Op: "gte", RightVal: "85"}},
					CarryFields:   []InputBinding{{Name: "feedback", Mode: "ref", Ref: "b.note"}},
				},
			},
		},
	}

	sc := NewEvalScope()
	var mu sync.Mutex
	counts := map[string]int{}
	var seenCarry string
	err := ExecuteWithOptions(context.Background(), wf, RunOptions{Scope: sc}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		mu.Lock()
		counts[n.ID]++
		mu.Unlock()
		if n.ID == "a" && iter == 2 {
			if v, ok := sc.ResolvePath("loop.carry.feedback", "a"); ok {
				mu.Lock()
				seenCarry, _ = v.(string)
				mu.Unlock()
			}
		}
		if n.ID == "b" {
			if iter == 1 {
				return NodeResult{Output: "score=70", Outputs: map[string]any{"score": 70, "note": "need sharper hook"}}, nil
			}
			return NodeResult{Output: "score=92", Outputs: map[string]any{"score": 92, "note": "great"}}, nil
		}
		return NodeResult{Output: "ok"}, nil
	}, nil)
	if err != nil {
		t.Fatalf("subgraph loop failed: %v", err)
	}
	if counts["ext"] != 1 || counts["a"] != 2 || counts["b"] != 2 || counts["out"] != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
	if seenCarry != "need sharper hook" {
		t.Fatalf("expected loop.carry.feedback='need sharper hook', got %q", seenCarry)
	}
}

func TestExecuteErrorPolicyRetryAndErrorBranch(t *testing.T) {
	wf := &Workflow{
		ID:       "wf_err",
		Defaults: Defaults{Concurrency: 1},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{
				ID: "n2", Type: "tool", Label: "Flaky",
				ErrorPolicy: &ErrorPolicy{RetryCount: 1, RetryDelayMs: 5, OnError: "error_branch"},
			},
			{ID: "ok_next", Type: "output", Label: "Success Path"},
			{ID: "err_next", Type: "output", Label: "Error Recovery"},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "ok_next"},
			{From: "n2", To: "err_next", Branch: "error"},
		},
	}

	attempts := 0
	ran := map[string]int{}
	err := ExecuteWithOptions(context.Background(), wf, RunOptions{}, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
		ran[n.ID]++
		if n.ID == "n2" {
			attempts++
			return NodeResult{}, errors.New("boom")
		}
		return NodeResult{Output: "recovered"}, nil
	}, nil)
	if err != nil {
		t.Fatalf("error_branch should handle error cleanly, got %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected 1 initial + 1 retry = 2 attempts, got %d", attempts)
	}
	if ran["ok_next"] != 0 || ran["err_next"] != 1 {
		t.Fatalf("expected err_next to run and ok_next skipped, got %+v", ran)
	}
}
