package adapters

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func one(t *testing.T, a Adapter, line string, ctx *Context) []Record {
	t.Helper()
	return a.ParseLine([]byte(line), ctx)
}

func TestClaudeAssistantUsage(t *testing.T) {
	a := NewClaude(t.TempDir())
	ctx := &Context{}
	line := `{"type":"assistant","timestamp":"2026-11-15T05:48:07.815Z","requestId":"req_1","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":12,"output_tokens":34,"cache_read_input_tokens":560,"cache_creation_input_tokens":7}}}`
	recs := one(t, a, line, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Model != "claude-opus-5-5" || r.Input != 12 || r.Output != 34 || r.CacheRead != 560 || r.CacheWrite != 7 {
		t.Fatalf("unexpected record %+v", r)
	}
	if r.Time.IsZero() {
		t.Fatal("timestamp not parsed")
	}
	// A repeated message id must not be counted twice.
	if got := one(t, a, line, ctx); len(got) != 0 {
		t.Fatalf("duplicate counted: %+v", got)
	}
}

func TestClaudeIgnoresNonAssistantAndSynthetic(t *testing.T) {
	a := NewClaude(t.TempDir())
	ctx := &Context{}
	user := `{"type":"user","timestamp":"2026-11-15T05:48:07.815Z","message":{"role":"user","content":"hi"}}`
	if got := one(t, a, user, ctx); len(got) != 0 {
		t.Fatalf("user line counted: %+v", got)
	}
	syn := `{"type":"assistant","timestamp":"2026-11-15T05:48:07.815Z","message":{"id":"m2","model":"<synthetic>","usage":{"input_tokens":1,"output_tokens":2}}}`
	if got := one(t, a, syn, ctx); len(got) != 0 {
		t.Fatalf("synthetic line counted: %+v", got)
	}
}

func TestCodexModelCarryOverAndCacheSplit(t *testing.T) {
	a := NewCodex(t.TempDir())
	ctx := &Context{}
	turn := `{"timestamp":"2026-11-15T08:38:09.251Z","type":"turn_context","payload":{"turn_id":"t1","model":"gpt-6.1-sol"}}`
	if got := one(t, a, turn, ctx); len(got) != 0 {
		t.Fatalf("turn_context should not emit: %+v", got)
	}
	if ctx.Model != "gpt-6.1-sol" {
		t.Fatalf("model not carried, got %q", ctx.Model)
	}
	usage := `{"timestamp":"2026-11-15T08:38:17.094Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":28403,"cached_input_tokens":14464,"cache_write_input_tokens":3,"output_tokens":157}}}}`
	recs := one(t, a, usage, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Input != 28403-14464 {
		t.Errorf("input should exclude cached: %d", r.Input)
	}
	if r.CacheRead != 14464 || r.Output != 157 || r.CacheWrite != 3 {
		t.Errorf("unexpected record %+v", r)
	}
	if r.Model != "gpt-6.1-sol" {
		t.Errorf("model not attached: %q", r.Model)
	}
}

func TestGrokInference(t *testing.T) {
	dir := t.TempDir()
	a := NewGrok(dir)
	ctx := &Context{}
	// No config.toml in the temp home: the model stays empty until changed.
	one(t, a, `{"ts":"2026-11-15T07:50:44.052Z","msg":"model changed","ctx":{"model":"magpie/auto/auto"}}`, ctx)
	if ctx.Model != "magpie/auto/auto" {
		t.Fatalf("model change missed: %q", ctx.Model)
	}
	recs := one(t, a, `{"ts":"2026-11-15T05:48:07.815Z","msg":"shell.turn.inference_done","ctx":{"prompt_tokens":200459,"cached_prompt_tokens":200192,"completion_tokens":980}}`, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Input != 200459-200192 || r.CacheRead != 200192 || r.Output != 980 {
		t.Fatalf("unexpected record %+v", r)
	}
}

func TestGrokDefaultModelFromConfig(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/.grok/config.toml", `[models]
default = "magpie/group/auto-auto"
default_reasoning_effort = "high"
`)
	a := NewGrok(dir)
	ctx := &Context{}
	recs := one(t, a, `{"ts":"2026-11-15T05:48:07.815Z","msg":"shell.turn.inference_done","ctx":{"prompt_tokens":10,"cached_prompt_tokens":4,"completion_tokens":2}}`, ctx)
	if len(recs) != 1 || recs[0].Model != "magpie/group/auto-auto" {
		t.Fatalf("default model not applied: %+v", recs)
	}
}

func TestGeminiModelSelectionAndUsage(t *testing.T) {
	a := NewGemini(t.TempDir())
	ctx := &Context{}
	user := `{"step_index":0,"type":"USER_INPUT","created_at":"2026-11-15T02:29:21Z","content":"<USER_SETTINGS_CHANGE>\nThe user changed setting ` + "`Model Selection`" + ` from None to Gemini 3.8 Flash (High). No need to comment.\n</USER_SETTINGS_CHANGE>"}`
	one(t, a, user, ctx)
	if ctx.Model != "Gemini 3.8 Flash (High)" {
		t.Fatalf("model selection not parsed: %q", ctx.Model)
	}
	plan := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-15T02:29:22Z","input_tokens":13927,"cache_read_tokens":0,"output_tokens":314}`
	recs := one(t, a, plan, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Input != 13927 || r.Output != 314 || r.CacheRead != 0 {
		t.Fatalf("unexpected record %+v", r)
	}
}

func TestGeminiCLIModelFieldAndThinkingStrip(t *testing.T) {
	a := NewGemini(t.TempDir())
	ctx := &Context{}
	// antigravity-cli records the model on the response line and appends the
	// thinking level, which must be stripped so sessions merge by model.
	plan := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-25T09:04:16Z","model":"gemini-4-hydrogen-high","input_tokens":18248,"cache_read_tokens":0,"output_tokens":1061}`
	recs := one(t, a, plan, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	if recs[0].Model != "gemini-4-hydrogen" {
		t.Fatalf("thinking level not stripped: %q", recs[0].Model)
	}
	if recs[0].Input != 18248 || recs[0].Output != 1061 {
		t.Fatalf("unexpected record %+v", recs[0])
	}
	// A real model variant ending in "-thinking" must be left intact.
	claude := `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-25T09:04:17Z","model":"claude-opus-4-6-thinking","input_tokens":10,"output_tokens":2}`
	recs = one(t, a, claude, ctx)
	if len(recs) != 1 || recs[0].Model != "claude-opus-4-6-thinking" {
		t.Fatalf("claude thinking variant mangled: %+v", recs)
	}
}

func TestGeminiOrchestratorPlanExecuteSplit(t *testing.T) {
	a := NewGemini(t.TempDir())
	ctx := &Context{}

	// 1. User selects Orchestrator (Neon); initial planner turn emits gemini-4-neon.
	selectNeon := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-11-29T08:29:25Z","content":"<USER_SETTINGS_CHANGE>\nThe user changed setting ` + "`Model Selection`" + ` from None to Orchestrator (Neon).\n</USER_SETTINGS_CHANGE>"}`
	if got := one(t, a, selectNeon, ctx); len(got) != 0 {
		t.Fatalf("USER_INPUT should not emit: %+v", got)
	}
	if ctx.Model != "Orchestrator (Neon)" {
		t.Fatalf("expected Orchestrator (Neon) in ctx, got %q", ctx.Model)
	}
	recs := one(t, a, `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:29:26Z","input_tokens":100,"output_tokens":20,"cache_read_tokens":50}`, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" {
		t.Fatalf("expected gemini-4-neon on initial plan turn, got %+v", recs)
	}

	// 2. Mentioning exit_plan_mode inside thinking without calling it must NOT switch to exec.
	mentionOnly := `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:29:30Z","thinking":"Considering calling exit_plan_mode later.","input_tokens":110,"output_tokens":30,"cache_read_tokens":0,"tool_calls":[{"name":"read_file","args":{"Path":"a.go"}}]}`
	recs = one(t, a, mentionOnly, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" || ctx.Model != "Orchestrator (Neon)" {
		t.Fatalf("thinking mention should stay in plan mode: recs=%+v ctx=%q", recs, ctx.Model)
	}

	// 3. Calling exit_plan_mode bills the handoff turn to gemini-4-neon and switches ctx to |exec.
	exitCall := `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:30:00Z","input_tokens":200,"output_tokens":400,"cache_read_tokens":1000,"tool_calls":[{"name":"exit_plan_mode","args":{"plan":"do work"}}]}`
	recs = one(t, a, exitCall, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" {
		t.Fatalf("exit_plan_mode turn should still bill planner: %+v", recs)
	}
	if ctx.Model != "Orchestrator (Neon)|exec" {
		t.Fatalf("expected |exec state after exit_plan_mode, got %q", ctx.Model)
	}

	// 4. Subsequent execution turn emits gemini-4-hydrogen.
	execTurn := `{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:30:10Z","input_tokens":500,"output_tokens":120,"cache_read_tokens":0}`
	recs = one(t, a, execTurn, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-hydrogen" {
		t.Fatalf("exec turn should emit gemini-4-hydrogen, got %+v", recs)
	}

	// 5. A GENERIC / MODEL tool result containing "[plan review]" must NOT flip back to plan.
	toolOut := `{"step_index":5,"source":"MODEL","type":"GENERIC","created_at":"2026-11-29T08:30:15Z","content":"[plan review] false positive from reading source file"}`
	one(t, a, toolOut, ctx)
	recs = one(t, a, execTurn, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-hydrogen" || ctx.Model != "Orchestrator (Neon)|exec" {
		t.Fatalf("GENERIC tool output falsely flipped phase: recs=%+v ctx=%q", recs, ctx.Model)
	}

	// 6. Incremental scan handoff preserves |exec phase via ctx.Model.
	newCtx := &Context{Model: ctx.Model}
	recs = one(t, a, execTurn, newCtx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-hydrogen" {
		t.Fatalf("incremental handoff lost exec phase: %+v", recs)
	}

	// 7. Hand-back [plan review] message (USER_INPUT and SYSTEM) flips back to planner.
	handbackSys := `{"step_index":6,"source":"SYSTEM","type":"SYSTEM_MESSAGE","created_at":"2026-11-29T08:31:00Z","content":"[plan review] due: please review progress"}`
	one(t, a, handbackSys, newCtx)
	if newCtx.Model != "Orchestrator (Neon)" {
		t.Fatalf("SYSTEM [plan review] did not exit exec phase: %q", newCtx.Model)
	}
	recs = one(t, a, `{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:31:05Z","input_tokens":50,"output_tokens":10,"cache_read_tokens":0}`, newCtx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" {
		t.Fatalf("expected gemini-4-neon after SYSTEM [plan review], got %+v", recs)
	}

	// Re-enter exec, then check USER_INPUT [plan review] also flips back to plan.
	one(t, a, exitCall, newCtx)
	if newCtx.Model != "Orchestrator (Neon)|exec" {
		t.Fatalf("failed to re-enter exec: %q", newCtx.Model)
	}
	handbackUser := `{"step_index":8,"source":"USER","type":"USER_INPUT","created_at":"2026-11-29T08:31:10Z","content":"[plan review] stop and rethink"}`
	one(t, a, handbackUser, newCtx)
	if newCtx.Model != "Orchestrator (Neon)" {
		t.Fatalf("USER_INPUT [plan review] did not exit exec phase: %q", newCtx.Model)
	}

	// 8. Regular follow-up USER_INPUT (no Model Selection) after exec flips back to planner.
	one(t, a, exitCall, newCtx)
	one(t, a, `{"step_index":9,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-11-29T08:32:00Z","content":"now check another thing"}`, newCtx)
	if newCtx.Model != "Orchestrator (Neon)" {
		t.Fatalf("follow-up USER_INPUT did not exit exec phase: %q", newCtx.Model)
	}
	recs = one(t, a, `{"step_index":10,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T08:32:05Z","input_tokens":80,"output_tokens":15,"cache_read_tokens":0}`, newCtx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" {
		t.Fatalf("expected gemini-4-neon after follow-up USER_INPUT, got %+v", recs)
	}

	// 9. Orchestrator (Carbon) plans as gemini-4-carbon and executes as gemini-4-hydrogen.
	selectCarbon := `{"step_index":11,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-11-29T08:33:00Z","content":"<USER_SETTINGS_CHANGE>\nThe user changed setting ` + "`Model Selection`" + ` from Orchestrator (Neon) to Orchestrator (Carbon).\n</USER_SETTINGS_CHANGE>"}`
	one(t, a, selectCarbon, newCtx)
	recs = one(t, a, exitCall, newCtx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-carbon" {
		t.Fatalf("expected gemini-4-carbon for Carbon planner, got %+v", recs)
	}
	recs = one(t, a, execTurn, newCtx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-hydrogen" {
		t.Fatalf("expected gemini-4-hydrogen for Carbon exec, got %+v", recs)
	}

	// 10. MatchesNeedles checks for Gemini prefilter.
	needles := Needles(a)
	for _, sample := range []string{
		`{"type":"PLANNER_RESPONSE","input_tokens":1}`,
		`{"type":"USER_INPUT","content":"hi"}`,
		`Model Selection from None to Orchestrator (Neon)`,
		`{"type":"SYSTEM_MESSAGE","content":"[plan review] due"}`,
		`{"type":"SYSTEM_MESSAGE","content":"[Message] sender=697cc145-6d63-476e-9e73-6d635469a253"}`,
	} {
		if !MatchesNeedles([]byte(sample), needles) {
			t.Errorf("Gemini prefilter missed %q", sample)
		}
	}
	if MatchesNeedles([]byte(`{"type":"GENERIC","content":"plain tool output"}`), needles) {
		t.Error("unrelated GENERIC line should be filtered out")
	}
}

func TestGeminiOrchestratorEnterPlanModeAndWrappedReview(t *testing.T) {
	a := NewGemini(t.TempDir())
	ctx := &Context{Model: "Orchestrator (Neon)|exec"}

	// enter_plan_mode bills the executor turn to gemini-4-hydrogen and returns to planner.
	enterCall := `{"step_index":222,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T09:16:29Z","input_tokens":300,"output_tokens":50,"cache_read_tokens":100,"tool_calls":[{"name":"enter_plan_mode","args":{"reason":"need decision"}}]}`
	recs := one(t, a, enterCall, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-hydrogen" {
		t.Fatalf("enter_plan_mode turn should bill executor: %+v", recs)
	}
	if ctx.Model != "Orchestrator (Neon)" {
		t.Fatalf("expected exit from |exec after enter_plan_mode, got %q", ctx.Model)
	}

	// Re-enter exec, then confirm wrapped <SYSTEM_MESSAGE>\n[plan review] exits |exec.
	ctx.Model = "Orchestrator (Neon)|exec"
	wrapped := `{"step_index":224,"source":"SYSTEM","type":"SYSTEM_MESSAGE","created_at":"2026-11-29T09:16:46Z","content":"The following is a <SYSTEM_MESSAGE> not actually sent by the user.\n\n<SYSTEM_MESSAGE>\n[plan review] Plan mode is on: handoff.\n</SYSTEM_MESSAGE>"}`
	one(t, a, wrapped, ctx)
	if ctx.Model != "Orchestrator (Neon)" {
		t.Fatalf("wrapped SYSTEM [plan review] did not exit exec phase: %q", ctx.Model)
	}
	recs = one(t, a, `{"step_index":225,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T09:16:50Z","input_tokens":40,"output_tokens":10,"cache_read_tokens":0}`, ctx)
	if len(recs) != 1 || recs[0].Model != "gemini-4-neon" {
		t.Fatalf("expected gemini-4-neon after wrapped [plan review], got %+v", recs)
	}
}

func TestGeminiSubagentInheritsParentModel(t *testing.T) {
	home := t.TempDir()
	a := NewGemini(home)
	parentID := "697cc145-6d63-476e-9e73-6d635469a253"
	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain")

	childTranscript := func(id string) string {
		return filepath.Join(brainDir, id, ".system_generated", "logs", "transcript_full.jsonl")
	}
	parentPath := childTranscript(parentID)
	if err := os.MkdirAll(filepath.Dir(parentPath), 0o755); err != nil {
		t.Fatal(err)
	}

	cInheritPlan := "11111111-1111-1111-1111-111111111111"
	cOmittedPlan := "22222222-2222-2222-2222-222222222222"
	cFlash := "33333333-3333-3333-3333-333333333333"
	cParallelInherit := "44444444-4444-4444-4444-444444444444"
	cInheritExec := "55555555-5555-5555-5555-555555555555"

	created := func(id string) string {
		return `{"type":"GENERIC","source":"MODEL","content":"Created the following subagent:\n{\n  \"conversationId\": \"` + id + `\"\n}"}`
	}
	parentLines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"<USER_SETTINGS_CHANGE>\nThe user changed setting ` + "`Model Selection`" + ` from None to Orchestrator (Neon).\n</USER_SETTINGS_CHANGE>"}`,
		// Single inherit + omitted Model in plan mode -> both gemini-4-neon.
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","input_tokens":10,"output_tokens":5,"tool_calls":[{"name":"invoke_subagent","args":{"Model":"inherit","TypeName":"research"}},{"name":"invoke_subagent","args":{"TypeName":"research"}}]}`,
		created(cInheritPlan),
		created(cOmittedPlan),
		// Failed invoke_subagent turn (no Created lines) must not misalign next turn.
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","input_tokens":10,"output_tokens":5,"tool_calls":[{"name":"invoke_subagent","args":{"Model":"pro","TypeName":"research"}}]}`,
		// Parallel turn: browser(flash) then research(inherit).
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","input_tokens":10,"output_tokens":5,"tool_calls":[{"name":"invoke_subagent","args":{"Model":"flash","TypeName":"browser"}},{"name":"invoke_subagent","args":{"Model":"inherit","TypeName":"research"}}]}`,
		created(cFlash),
		created(cParallelInherit),
		// Exit plan mode -> switch to exec, then spawn fixer(inherit) -> gemini-4-hydrogen.
		`{"step_index":8,"source":"MODEL","type":"PLANNER_RESPONSE","input_tokens":10,"output_tokens":5,"tool_calls":[{"name":"exit_plan_mode","args":{"plan":"go"}}]}`,
		`{"step_index":9,"source":"MODEL","type":"PLANNER_RESPONSE","input_tokens":10,"output_tokens":5,"tool_calls":[{"name":"invoke_subagent","args":{"Model":"inherit","TypeName":"fixer"}}]}`,
		created(cInheritExec),
	}
	if err := os.WriteFile(parentPath, []byte(joinLines(parentLines)), 0o644); err != nil {
		t.Fatal(err)
	}

	assertChildModel := func(cid, want string) {
		t.Helper()
		ctx := &Context{Path: childTranscript(cid)}
		// First check sender=system does not match.
		one(t, a, `{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","content":"[Message] sender=system content=ignore"}`, ctx)
		if ctx.Model != "" {
			t.Fatalf("sender=system should not resolve model, got %q", ctx.Model)
		}
		// Now parent message initializes child ctx.Model.
		one(t, a, `{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","content":"The following is a <SYSTEM_MESSAGE>\n\n<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T03:00:00Z sender=`+parentID+` priority=MESSAGE_PRIORITY_HIGH content=go\n</SYSTEM_MESSAGE>"}`, ctx)
		recs := one(t, a, `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-29T03:00:01Z","input_tokens":100,"output_tokens":20,"cache_read_tokens":50}`, ctx)
		if len(recs) != 1 || recs[0].Model != want {
			t.Fatalf("child %s model = %+v, want %q", cid, recs, want)
		}
	}

	assertChildModel(cInheritPlan, "gemini-4-neon")
	assertChildModel(cOmittedPlan, "gemini-4-neon")
	assertChildModel(cFlash, "gemini-4-hydrogen")
	assertChildModel(cParallelInherit, "gemini-4-neon")
	assertChildModel(cInheritExec, "gemini-4-hydrogen")
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}

func TestKimiWireStatusUpdate(t *testing.T) {
	a := NewKimi(t.TempDir())
	ctx := &Context{}
	line := `{"timestamp": 1776507198.6702769, "message": {"type": "StatusUpdate", "payload": {"context_tokens": 15893, "token_usage": {"input_other": 6677, "output": 89, "input_cache_read": 9216, "input_cache_creation": 5}}}}`
	recs := one(t, a, line, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Input != 6677 || r.Output != 89 || r.CacheRead != 9216 || r.CacheWrite != 5 {
		t.Fatalf("unexpected record %+v", r)
	}
	if r.Time.Unix() != 1776507198 {
		t.Fatalf("unix seconds not parsed: %v", r.Time)
	}
}

func TestZCodeModelIO(t *testing.T) {
	a := NewZCode(t.TempDir())
	ctx := &Context{}
	line := `{"completedAt":"2026-11-02T15:17:24.660Z","model":{"modelId":"GLM-5.3-Flash","providerId":"account:bigmodel-start-plan"},"response":{"usage":{"inputTokens":28241,"outputTokens":141,"cacheReadTokens":0,"cacheWriteTokens":2,"totalTokens":28384}}}`
	recs := one(t, a, line, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Model != "GLM-5.3-Flash" || r.Input != 28241 || r.Output != 141 || r.CacheWrite != 2 {
		t.Fatalf("unexpected record %+v", r)
	}
	if r.Time.IsZero() {
		t.Fatal("completedAt not parsed")
	}
}

func TestPiMessage(t *testing.T) {
	a := NewPi(t.TempDir())
	ctx := &Context{}
	line := `{"type":"message","id":"m1","timestamp":"2026-11-08T10:08:32.324Z","message":{"role":"assistant","provider":"magpie","model":"auto/auto","usage":{"input":120,"output":30,"cacheRead":400,"cacheWrite":8}}}`
	recs := one(t, a, line, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Input != 120 || r.Output != 30 || r.CacheRead != 400 || r.CacheWrite != 8 || r.Model != "auto/auto" {
		t.Fatalf("unexpected record %+v", r)
	}
}

func TestDSHMessageSource(t *testing.T) {
	a := NewDSH(t.TempDir())
	ctx := &Context{}
	line := `{"type":"assistant/message","seq":16,"time":1793004895952,"data":{"turn":1,"step":1,"message":{"role":"assistant","source":{"kind":"model","provider":"deepseek-account","model":"deepseek-flash"}},"usage":{"inputTokens":4441,"outputTokens":69,"cacheReadTokens":2944,"cacheWriteTokens":1,"totalTokens":7454}}}`
	recs := one(t, a, line, ctx)
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.Model != "deepseek-flash" || r.Input != 4441 || r.Output != 69 || r.CacheRead != 2944 || r.CacheWrite != 1 {
		t.Fatalf("unexpected record %+v", r)
	}
	if r.Time.UnixMilli() != 1793004895952 {
		t.Fatalf("millisecond time not parsed: %v", r.Time)
	}
	if r.Time.Before(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("implausible time %v", r.Time)
	}
}

func TestNeedlesMatchRealLines(t *testing.T) {
	cases := []struct {
		a     Adapter
		line  string
		match bool
	}{
		{NewGrok("."), `{"msg":"shell.turn.inference_done","ctx":{}}`, true},
		{NewClaude("."), `{"type":"assistant","message":{"usage":{}}}`, true},
		{NewCodex("."), `{"type":"event_msg","payload":{"type":"token_count"}}`, true},
	}
	for _, c := range cases {
		if got := MatchesNeedles([]byte(c.line), Needles(c.a)); got != c.match {
			t.Errorf("%s prefilter = %v, want %v", c.a.Name(), got, c.match)
		}
		if !MatchesNeedles([]byte(`{"nothing":1}`), Needles(c.a)) && len(Needles(c.a)) > 0 {
			continue
		}
	}
	if MatchesNeedles([]byte(`{"unrelated":true}`), Needles(NewGrok("."))) {
		t.Error("unrelated line should be filtered out")
	}
}
