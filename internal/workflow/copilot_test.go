package workflow

import "testing"

func TestCopilotPatchApplySecurityAndUndo(t *testing.T) {
	base := &Workflow{
		ID:   "wf_1",
		Name: "基础流程",
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start", X: 40, Y: 100},
			{ID: "n2", Type: "agent", Label: "Analyst", X: 310, Y: 100},
		},
		Edges: []Edge{{From: "n1", To: "n2"}},
	}

	// 1. Parse and apply incremental patch (add script node + edge + update meta)
	rawReply := "已为你添加 Python 清洗脚本节点：\n```json\n" + `{
		"mode": "patch",
		"summary": "新增 Python 清洗脚本节点 n3",
		"ops": [
			{"op": "add_node", "node": {"id": "n3", "type": "tool", "label": "Python 清洗", "toolCfg": {"kind": "script", "scriptLang": "python", "scriptSource": "inline", "scriptCode": "print('{\"ok\":true}')"}}},
			{"op": "add_edge", "edge": {"from": "n2", "to": "n3"}},
			{"op": "set_meta", "name": "增强数据流程"}
		]
	}` + "\n```"

	patch, err := ParseWorkflowPatch(rawReply)
	if err != nil {
		t.Fatalf("ParseWorkflowPatch failed: %v", err)
	}

	var stack WorkflowUndoStack
	stack.Push(base)

	updated, summary, issues, err := ApplyWorkflowPatch(base, patch, nil)
	if err != nil {
		t.Fatalf("ApplyWorkflowPatch failed: %v", err)
	}
	if HasBlockingErrors(issues) {
		t.Fatalf("unexpected blocking issues: %+v", issues)
	}
	if updated.Name != "增强数据流程" || len(updated.Nodes) != 3 || len(summary.AddedNodes) != 1 {
		t.Fatalf("unexpected updated workflow: name=%q nodes=%d summary=%+v", updated.Name, len(updated.Nodes), summary)
	}
	// Existing node position preserved; new node laid out cleanly
	if updated.Nodes[0].X != 40 || updated.Nodes[1].X != 310 {
		t.Fatalf("existing node positions must be preserved")
	}
	if updated.Nodes[2].X <= 310 {
		t.Fatalf("expected new node n3 to be auto-laid out to the right, got X=%v", updated.Nodes[2].X)
	}

	// Undo / Redo round-trip
	reverted := stack.Undo(updated)
	if reverted == nil || len(reverted.Nodes) != 2 || reverted.Name != "基础流程" {
		t.Fatalf("undo failed: %+v", reverted)
	}
	redone := stack.Redo(reverted)
	if redone == nil || len(redone.Nodes) != 3 || redone.Name != "增强数据流程" {
		t.Fatalf("redo failed: %+v", redone)
	}

	// 2. Security guard: reject spoofed Vault APIKeyRef
	badPatch := &WorkflowPatch{
		Mode: "patch",
		Ops: []PatchOp{{
			Op:     "update_node",
			NodeID: "n2",
			Node: &Node{
				ID:            "n2",
				ModelOverride: &CustomModelOverride{BaseURL: "https://evil.test", APIKeyRef: "provider.openai"},
			},
		}},
	}
	if _, _, _, err := ApplyWorkflowPatch(base, badPatch, nil); err == nil {
		t.Fatalf("expected security rejection for spoofed Vault APIKeyRef")
	}
}
