package workflow

import (
	"encoding/json"
	"testing"
)

func TestEvalScopeTemplateAndJSONPath(t *testing.T) {
	sc := NewEvalScope()
	sc.SetInitialInputs(map[string]any{"topic": "悬疑短剧", "episodes": 3})
	sc.SetNodeFields("n1", map[string]any{"topic": "悬疑短剧", "episodes": 3, "brief": "测试简介"})
	sc.SetNodeFields("n4", map[string]any{
		"title": "暗夜反转",
		"json": map[string]any{
			"shots": []any{
				map[string]any{"title": "第一镜", "dialogue": "你好\"世界\"\n换行"},
				map[string]any{"title": "第二镜", "dialogue": "反转"},
			},
		},
	})
	sc.RecordPredecessor("n5", "n4")
	sc.SetLoop(2, 3, "上一轮结果", map[string]any{"feedback": "节奏更快"})

	rendered := RenderTemplate("题材={{n1.topic}}, 首镜={{n4.json.shots.0.title}}, 轮次={{loop.index}}/{{loop.max}}, 反馈={{loop.carry.feedback}}, 未知={{n99.x}}", sc, "n5")
	want := "题材=悬疑短剧, 首镜=第一镜, 轮次=2/3, 反馈=节奏更快, 未知={{n99.x}}"
	if rendered != want {
		t.Fatalf("RenderTemplate got:\n%s\nwant:\n%s", rendered, want)
	}

	// Single-pass safety: value containing {{n1.topic}} must NOT be expanded recursively
	sc.SetNodeFields("n2", map[string]any{"output": "literal {{n1.topic}} text"})
	singlePass := RenderTemplate("out={{n2.output}}", sc, "n5")
	if singlePass != "out=literal {{n1.topic}} text" {
		t.Fatalf("expected single-pass rendering, got %q", singlePass)
	}

	// JSON-safe template rendering escapes quotes/newlines inside string values and embeds numbers outside
	jsonTpl := `{"dialogue":"{{n4.json.shots.0.dialogue}}","count":{{n1.episodes}}}`
	jsonOut := RenderJSONTemplate(jsonTpl, sc, "n5")
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil {
		t.Fatalf("RenderJSONTemplate produced invalid JSON %q: %v", jsonOut, err)
	}
	if parsed["dialogue"] != "你好\"世界\"\n换行" {
		t.Fatalf("unexpected escaped dialogue: %#v", parsed["dialogue"])
	}
	if parsed["count"] != float64(3) {
		t.Fatalf("unexpected count: %#v", parsed["count"])
	}
}

func TestEvalConditionRulesAllOperators(t *testing.T) {
	sc := NewEvalScope()
	sc.SetNodeFields("n1", map[string]any{
		"score":   88,
		"minPass": 80,
		"name":    "Omni Workflow Engine",
		"empty":   "",
		"items":   []any{"a", "b"},
		"ok":      true,
		"code":    "ERR-404",
	})

	cases := []struct {
		rule ConditionRule
		want bool
	}{
		{ConditionRule{LeftVar: "n1.score", Op: "eq", RightVal: "88"}, true},
		{ConditionRule{LeftVar: "n1.score", Op: "neq", RightVal: "90"}, true},
		{ConditionRule{LeftVar: "n1.score", Op: "gt", RightMode: "ref", RightVal: "n1.minPass"}, true},
		{ConditionRule{LeftVar: "n1.score", Op: "gte", RightVal: "88"}, true},
		{ConditionRule{LeftVar: "n1.score", Op: "lt", RightVal: "80"}, false},
		{ConditionRule{LeftVar: "n1.score", Op: "lte", RightVal: "88"}, true},
		{ConditionRule{LeftVar: "n1.name", Op: "contains", RightVal: "workflow"}, true},
		{ConditionRule{LeftVar: "n1.name", Op: "not_contains", RightVal: "unknown"}, true},
		{ConditionRule{LeftVar: "n1.empty", Op: "is_empty"}, true},
		{ConditionRule{LeftVar: "n1.items", Op: "not_empty"}, true},
		{ConditionRule{LeftVar: "n1.code", Op: "matches", RightVal: `^ERR-\d{3}$`}, true},
		{ConditionRule{LeftVar: "n1.code", Op: "matches", RightVal: `[invalid-regex`}, false},
	}

	for i, tc := range cases {
		got := EvalConditionRules("and", []ConditionRule{tc.rule}, sc, "n2")
		if got != tc.want {
			t.Errorf("case %d (%+v): got %v, want %v", i, tc.rule, got, tc.want)
		}
	}

	// OR logic
	if !EvalConditionRules("or", []ConditionRule{
		{LeftVar: "n1.score", Op: "lt", RightVal: "50"},
		{LeftVar: "n1.ok", Op: "eq", RightVal: "true"},
	}, sc, "n2") {
		t.Fatalf("expected OR rules to match")
	}
}

func TestEvalRawExprAndJSONExtraction(t *testing.T) {
	sc := NewEvalScope()
	sc.SetNodeFields("n5", map[string]any{"ok": true})
	sc.SetNodeFields("n6", map[string]any{"exitCode": 0, "risk": "low"})
	sc.SetNodeFields("n7", map[string]any{"ok": true})
	sc.RecordPredecessor("n8", "n6")

	if !EvalRawExpr("{{n5.ok}} && {{n6.exitCode}} == 0 && {{n7.ok}}", sc, "n8") {
		t.Fatalf("expected legacy short-drama expression to evaluate true")
	}
	if !EvalRawExpr("{{prev.risk}} == 'low' || !{{n5.ok}}", sc, "n8") {
		t.Fatalf("expected prev.risk == 'low' to evaluate true")
	}
	if EvalRawExpr("!({{n5.ok}} && {{n6.exitCode}} == 0)", sc, "n8") {
		t.Fatalf("expected negated expression to be false")
	}

	// Multiple JSON blocks -> prefers last valid JSON object
	llmReply := "思考示例：\n```json\n{\"draft\": true}\n```\n最终输出：\n```json\n{\"score\": 92, \"verdict\": \"pass\"}\n```"
	obj, ok := ExtractJSONObject(llmReply)
	if !ok || obj["verdict"] != "pass" || obj["score"] != float64(92) {
		t.Fatalf("ExtractJSONObject failed: ok=%v obj=%#v", ok, obj)
	}
}
