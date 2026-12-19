# Workflow Interactive In-Thread Input & Human-in-the-Loop Design

Date: 2026-12-18
Status: Approved

## 1. Problem Statement

When users run workflows in Omni (such as the built-in **AI Short Drama** pipeline), four UX and runtime defects prevent providing custom input naturally:

1. **Legacy workflows skip input completely**: Saved v1 workflows in `~/.omni/workflows.json` (e.g., `创意与题材输入 (n1)` without `InputSchema`) bypass `renderRunModal` entirely and execute immediately using their static `Detail` description string.
2. **Inconsistent entry points**: Clicking "试运行" on Workflow Hub cards (`internal/view/workflow/workflow.go`) or running `/workflow <name>` (`internal/state/state.go`) invokes `s.RunWorkflow(wf)` directly without requesting inputs or passing trailing prompt text.
3. **Disconnected modal vs. thread experience**: Workflow runs create a live Thread view, yet existing `human` checkpoints (`cast_select`, `video_review`, `approve`, `price_confirm`, `takeover`) only render a modal inside `wfview.View`. When the user views the execution thread, the pause is invisible and typing into the bottom Composer queues a normal chat turn instead of answering the workflow.
4. **Stale `drama/` workspace files override new stories**: `LoadOrParseCastDesign` (`internal/media/assets.go`), `LoadOrParseStoryboard` (`internal/media/storyboard.go`), and `ensureDramaTextFile` (`internal/state/workflow_runtime.go`) prioritize pre-existing disk files in `<workDir>/drama/` over freshly generated Agent outputs from the current run, causing repeated runs to replay old stories.

## 2. Design Goals

- **Claude-style conversational waiting**: Launching an interactive workflow opens its execution Thread immediately. Whenever the workflow reaches a node requiring user input—either at Start (`trigger`) or mid-flow (`human` / `user_input`)—it pauses cleanly inside the Thread, renders a clear prompt card, and lets the user reply directly in the bottom chat Composer (or click card quick actions) to resume execution.
- **Zero disruption to automated runs**: Cron schedules, webhooks, sub-workflows, single-node tests, and programmatic runs that already pass `InitialInputs` or `PromptOverride` never block.
- **Seamless legacy compatibility**: Existing saved v1 short-drama workflows in `~/.omni/workflows.json` automatically gain `topic` input support without forcing the user to rebuild from the template gallery.
- **Fresh per-run drama artifacts**: New stories are never shadowed by leftover `drama/bible.md`, `drama/cast_design.json`, or `drama/ep01_storyboard.json` files from prior runs.

## 3. Architecture & Components

### 3.1 Workflow Schema & Legacy Normalization (`internal/workflow/`)

- **`workflow.Node`**:
  - Add `WaitForInput bool` (`yaml:"waitForInput,omitempty" json:"waitForInput,omitempty"`) for `trigger` nodes to explicitly request user input even without a multi-field `InputSchema`.
  - Extend `HumanKind` values to include `"user_input"` alongside `"approve" | "cast_select" | "video_review" | "price_confirm" | "takeover"`.
- **`NormalizeWorkflow(wf)`**:
  - When `isDrama` is true and the first `trigger` node has empty `InputSchema`, synthesize a required `topic` field (`Default: "悬疑反转：外卖员意外撞见总裁秘密"`, `Description: "短剧核心题材与剧情设定"`) and set `WaitForInput = true`.
  - Add `InputSchema` / `WaitForInput` to manual-input templates (`content_repurpose`, `feature_delivery`, `deep_research`) so all user-brief templates behave consistently.
- **Inspector & Node Palette (`internal/view/workflow/`)**:
  - In `renderStartSchemaEditor`: add a toggle switch for `WaitForInput` ("运行前在线程内等待用户输入").
  - In `renderInspector` (`human` node): add `"user_input"` ("等待用户输入") to the `HumanKind` dropdown.
  - In `renderPalette`: add a one-click "等待用户输入" (`human`, `HumanKind: "user_input"`) palette item.

### 3.2 Thread-Bound Interactive Gate (`internal/state/`)

- **Extended Gate Types**:
  - `WfHumanDecision`: add `Canceled bool` and `Inputs map[string]any`.
  - `WfPendingHumanGate`: add `WorkflowName`, `ThreadID`, `Fields []workflow.VarField`, `DraftInputs map[string]string`, `PrimaryField string`, `HasRevisionLoop bool`.
  - `AppState`: add `WfPendingGates map[string]*WfPendingHumanGate` alongside existing `WfPendingHuman` (kept synchronized to the most recent gate for backward compatibility).
- **Thread Lookup & Resolution APIs**:
  - `PendingWorkflowGateForThread(threadID string) *WfPendingHumanGate`: thread-safe lookup of the active waiting gate for a given Thread.
  - `SubmitWorkflowGateReply(runID, nodeID, replyText string, useDefaults, approved, canceled bool) bool`: merges `DraftInputs` + `replyText` (binding `replyText` to `PrimaryField` on `start_input`, or `Feedback` on `user_input` / approval gates), coerces typed values, clears the gate, and signals the waiting goroutine channel.
  - `ResolveThreadWorkflowInput(th *Thread, text string) bool`: called at the top of `submitComposerWithMode` (after empty check, before busy-queueing). If `th` has a pending gate:
    - Records the user's message bubble in `th.Messages` and clears `DraftText` / `DraftCtx`.
    - For `start_input` / `user_input`: submits with `approved = true`, passing `text`.
    - For approval/review gates (`approve` / `cast_select` / `video_review` / `price_confirm` / `takeover`): interprets explicit approval replies (`同意/批准/通过/确认/继续/可以/ok/yes/lgtm/approve`) as `approved = true`; explicit rejection/revision replies or detailed feedback when `HasRevisionLoop == true` as `approved = false` with `feedback = text`; otherwise `approved = true` with `feedback = text`.
- **Trigger Waiting Rules (`executeWorkflowDAG`)**:
  - A `trigger` node pauses in `waitForHumanGate(..., "start_input", ...)` iff:
    1. `opt.InteractiveHuman` is `true`;
    2. `opt.TriggerSource` is manual (`canvas`, `manual`, `chat`, `hub`)—never `cron`, `single_node`, `subworkflow`, or `webhook`;
    3. `len(opt.InitialInputs) == 0` and `strings.TrimSpace(opt.PromptOverride) == ""`;
    4. `len(n.InputSchema) > 0 || n.WaitForInput` and the trigger is not a scheduled Cron/Webhook trigger unless `n.WaitForInput` is explicitly true.
  - On resume:
    - If `dec.Canceled`: return `context.Canceled` so the run stops cleanly without invoking downstream nodes.
    - Otherwise populate `res.Outputs` with coerced `dec.Inputs` + schema defaults, set `res.Outputs["brief"]` and `res.Outputs["input"]`, propagate `topic` / `brief` into `evalScope` AND update `dramaPipe.EpisodeNo` if `episode_no` was supplied, and update `nodeOutputs[n.ID]` so downstream nodes (including legacy `n2` prompts without `{{n1.topic}}`) always receive the user's story in `## 上游节点输出` and `## 任务输入`.
- **Mid-Flow `human` (`user_input` & approvals)**:
  - For `HumanKind == "user_input"`: sets `res.Outputs["input"] = dec.Feedback`, `res.Outputs["text"] = dec.Feedback`, `res.Outputs["feedback"] = dec.Feedback`, `res.Outputs["approved"] = true`, and `res.Output = firstLineSummary(dec.Feedback, 120)`.
  - For all interactive gates, set `th.Status = "running"` (with `th.RunningStage = "等待用户输入：..."` while suspended) and emit/update a `wf_wait` block (or update the node step status to `"wait"`), clearing the wait status once resolved.
- **Unified Entry Points**:
  - Add `OpenThread bool` to `WorkflowRunOptions` and helper `s.StartWorkflowInteractive(wf *workflow.Workflow, promptOverride string, initialInputs map[string]any, source string)`.
  - Canvas "试运行", Hub card "试运行", Copilot "试运行", and `/workflow <name> [optional story text]` all route through `StartWorkflowInteractive`:
    - If `/workflow <name>` has trailing text, pass it as `PromptOverride` (and `InitialInputs["topic"]` when schema has `topic`) so it starts immediately without re-prompting.
    - Otherwise switch `s.View = "thread"`, `s.ThreadID = th.ID`, `s.ComposerFocus = true` so the user lands directly in the conversation waiting for their input.

### 3.3 In-Thread Waiting UI & Composer Wiring (`internal/view/thread/`, `internal/view/workflow/`)

- **In-Thread Interactive Card (`internal/view/thread/thread.go`)**:
  - When `gate := s.PendingWorkflowGateForThread(th.ID)` is non-nil, render a prominent Claude-style interactive card at the bottom of the message stream (above the Composer) with:
    - Header icon & title (e.g., `等待输入 · 创意与系列参数输入 (n1)` or `导演成片审片确认 (n14)`);
    - Clear instruction (`gate.Detail`), upstream summary/media preview buttons (`Play Video`, `Open Folder`, image previews) when present;
    - Optional auxiliary parameter inputs when `start_input` has multiple fields (primary field highlighted as directly answerable via bottom Composer);
    - Action buttons:
      - `start_input`: **"使用默认值继续"** (if defaults exist) / **"确认提交"** (if card fields edited) / **"取消运行"**;
      - `user_input`: **"跳过继续"** / **"取消运行"**;
      - `approve` / `cast_select` / `video_review` / `price_confirm` / `takeover`: **"批准并继续"** / **"带反馈打回"** / **"取消运行"**.
- **Composer Mode Adaptation**:
  - When `gate != nil` on the active thread:
    - Border highlights in warm accent/orange;
    - Top strip inside Composer shows `等待回复工作流节点「<Label>」` with a quick hint;
    - Placeholder dynamically tells the user what to type (e.g. `输入「短剧核心题材与剧情设定」，按 Enter 发送并继续执行…`);
    - Right action button becomes a primary **Send** button (alongside Stop) instead of "Queue Message", so pressing Enter or clicking Send immediately wakes the workflow.
- **Canvas View Sync (`internal/view/workflow/human_modal.go`, `workflow.go`)**:
  - When the user is viewing the Workflow Canvas while a gate is pending, `renderHumanApprovalModal` supports `start_input` and `user_input` too AND offers a **"前往执行线程输入"** button to jump straight to the Thread.

### 3.4 Fixing Stale `drama/` Workspace Files (`internal/media/`, `internal/state/`)

- **`LoadOrParseCastDesign` (`internal/media/assets.go`)**:
  - Reverse lookup priority: **parse `designText` and `bibleText` from the current run FIRST**; only fall back to `<workDir>/drama/cast_design.json` if the current run's Agent outputs contain no parseable cast JSON.
- **`LoadOrParseStoryboard` (`internal/media/storyboard.go`)**:
  - Reverse lookup priority: **parse `storyboardText` and `scriptText` JSON from the current run FIRST**; if not JSON, check if `diskPath` (`<workDir>/drama/ep01_storyboard.json`) was freshly written during the current run (via optional `runStartedAt` freshness check or only when current run outputs have no structured shots), then Markdown parsing, and only fallback shots as last resort.
- **`ensureDramaTextFile` (`internal/state/workflow_runtime.go`)**:
  - Accept `runStartedAt time.Time`: only skip overwriting an existing file on disk if `fi.ModTime().After(runStartedAt.Add(-time.Second)) && fi.Size() > 80` (meaning the Agent freshly wrote it during *this* run). Otherwise overwrite with the current run's fresh `outText`.
- **`DramaPipeline` asset cache**:
  - Pass `runStartedAt` into `DramaPipeline` so `EnsureCastDesign` / `EnsureStoryboard` ignore pre-run stale JSON files on disk from previous stories.

## 4. Error Handling & Edge Cases

- **Canceling while waiting**: Clicking Stop or "取消运行" cancels the run context, removes the gate from `WfHumanGates` / `WfPendingGates`, marks the thread status cleanly, and never leaks goroutines.
- **Empty submission on required field**: Clicking Enter on an empty Composer does nothing; clicking "使用默认值继续" uses `Default` values and warns if a required field has no default.
- **Multiple concurrent workflow threads**: Gates are keyed by `runID:nodeID` and matched by `ThreadID`, so replying in Thread A only wakes Thread A's workflow.
- **Headless / non-interactive tests**: `RunWorkflowWithOptions` with `InteractiveHuman: false` (default) remains completely non-blocking.

## 5. Verification Plan

1. Unit tests in `internal/workflow/`:
   - Legacy v1 short-drama workflow normalization auto-adds `topic` `InputSchema` and `WaitForInput`.
2. Unit tests in `internal/state/`:
   - Manual interactive workflow pauses at `trigger` (`start_input`), Composer reply in Thread wakes it and propagates `topic`/`brief` to downstream nodes;
   - Mid-flow `human` (`HumanKind: "user_input"`) pauses and passes user reply to downstream `{{nX.input}}`;
   - Cron/automated runs and pre-supplied `InitialInputs` / `/workflow <name> <story>` do NOT pause;
   - Canceling a waiting gate cleanly terminates the workflow without leaking gates.
3. Unit tests in `internal/media/`:
   - Fresh `designText` / `storyboardText` always takes precedence over stale `<workDir>/drama/*.json` written before the run started.
4. UI tests in `internal/app/`:
   - Clicking "试运行" switches into the execution Thread, displays the Claude-style waiting prompt card & Composer waiting state, and submitting text via Composer completes the workflow.
5. Full `go test ./...` and rebuild `./omni`.
