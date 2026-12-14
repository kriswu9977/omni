package workflow

import (
	"context"
	"errors"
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
		ran := 0
		if err := Execute(context.Background(), wf, func(ctx context.Context, n Node, iter int) (NodeResult, error) {
			ran++
			if n.Type == "cond" {
				return NodeResult{Branch: "yes", Output: "pass"}, nil
			}
			return NodeResult{Output: "ok", CostUSD: 0.05}, nil
		}, nil); err != nil {
			t.Fatalf("template %s Execute failed: %v", tpl.ID, err)
		}
		if ran != len(wf.Nodes) {
			t.Errorf("template %s: expected all %d nodes executed, got %d", tpl.ID, len(wf.Nodes), ran)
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
