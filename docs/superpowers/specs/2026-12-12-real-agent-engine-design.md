# Omni Real Agent Execution Engine Design (Plan A)

**Date**: 2026-12-12  
**Status**: Approved by user ("按方案A")  
**Scope**: Real CLI Agent + Custom API / Ollama dual-engine execution, streaming thread UI, workspace tool loop, policy/approval gating, and live IDE editor/diff sync.

---

## 1. Architecture Overview

All Agent execution flows through a single event-driven abstraction in `internal/agent`, consumed by `internal/state/agent_runtime.go` and rendered natively by `internal/view/thread/thread.go`.

```text
Composer / Slash Commands
        │
        ▼
AppState.SubmitComposer ──► AppState.StartAgentTurn (internal/state/agent_runtime.go)
        │                          │
        │                          ├─► CLI Driver (internal/agent/cli_driver.go)
        │                          │      • Claude Code (`claude -p --output-format stream-json --verbose --include-partial-messages [--resume]`)
        │                          │      • Codex CLI (`codex exec --json [resume]`)
        │                          │      • Antigravity CLI (`agy -p --output-format stream-json [--mode ...]`)
        │                          │      • Generic CLI (`qwen` / `glm` / `kimi` / `opencode` — NDJSON with plain-text streaming fallback)
        │                          │
        │                          └─► API / Ollama Driver (internal/agent/api_driver.go)
        │                                 • Anthropic Messages SSE (`/v1/messages`, streaming text + thinking + tool_use)
        │                                 • OpenAI-Compatible Chat Completions SSE (`/v1/chat/completions`, streaming text + tool_calls)
        │                                 • Ollama Local (`http://127.0.0.1:11434/v1` / `$OLLAMA_HOST`, reuses OpenAI SSE)
        │                                 • Built-in multi-step Tool Loop (internal/agent/tools.go)
        │                                       └─ read_file, edit_file, write_file, list_files, search_code, run_command
        │                                       └─ policy.Policy.Decide + blocking Approval Gate + Audit log
        │
        ▼ (via RunOnUI / Notify on main UI thread)
ThreadMessage.Blocks live updates (thinking, explore, cmd, edit, plan, approval, text, error, changes)
        │
        ▼ (on file edit / turn end)
Reload affected open Editor buffers + Refresh Git Changes/Diff + Record Token Usage + Release WriteLock
```

---

## 2. Package & File Responsibilities

1. **`internal/agent/agent.go`** (Core Types & Driver Contract):
   - Extend `Event` with structured tool metadata (`Title`, `Path`, `Command`, `Output`, `Added`, `Removed`, `Result`, `ResultOK`, `SessionID`, `Error`, `ActionKind`, `Items`, `PlanSteps`).
   - Add `TurnMessage` history carrier (`Role`, `Text`) so API multi-turn conversations maintain full thread memory across user turns.
   - Add `StartOptions` fields: `SystemPrompt`, `History`, `ExtraPATH`, `BinPath`, `ProviderID`, `PlanMode`, `MaxSteps`.

2. **`internal/agent/context.go`** (Prompt & Context Assembly):
   - `BuildSystemPrompt(workDir, planMode, extraSkills)`: loads `<workDir>/AGENTS.md`, `<workDir>/CLAUDE.md`, and `~/.omni/AGENTS.md` (truncated safely), appends workspace path and Plan Mode / tool-use instructions.
   - `FormatUserPrompt(text, contexts, workDir, extraHint)`: renders attached `@file`, `#db`, `#term`, `#git`, `#http`, `#dbg`, `#ssh` `ContextRef` snapshots into clean XML-tagged blocks ahead of the user prompt (reads live file snippet if `Snapshot` is empty for `@file`).

3. **`internal/agent/tools.go`** (API/Ollama Workspace Tool Executor):
   - Six native tools: `read_file`, `edit_file`, `write_file`, `list_files`, `search_code`, `run_command`.
   - Strict workspace boundary check (`filepath.Rel` rejecting `..` escapes for writes; protected-path check via `policy.Policy`).
   - Every tool checks `policy.Policy.Decide(mode, action)`:
     - `Deny` -> immediately return refusal message to model + audit entry.
     - `Ask` -> emit `EvApprovalRequested`, block on per-approval channel until `Session.Resolve` or `ctx.Done()`.
     - `Allow` -> execute, emit `EvItemStarted` + `EvItemCompleted` (`explore` / `edit` with accurate `+added/-removed` line diff / `cmd` with exit code & output), track modified files.

4. **`internal/agent/api_driver.go`** (Anthropic + OpenAI + Ollama Streaming Engine):
   - Full SSE parsers for both OpenAI Chat Completions (including chunked `delta.content`, `delta.reasoning_content`, `delta.tool_calls`, `usage`) and Anthropic Messages (`content_block_start`/`delta`/`stop` for `text`, `thinking`, `tool_use`, `message_start`/`message_delta` usage).
   - Multi-step tool execution loop (up to `MaxSteps`, default 16) with cancellation, real-time streaming deltas, and graceful handling of non-tool models (single-turn streaming fallback if provider rejects `tools` parameter).
   - `TestConnection` upgraded to support both Anthropic and OpenAI-compatible endpoints cleanly and return real latency / error details.

5. **`internal/agent/cli_driver.go`** (Official CLI Subprocess Streaming Engine):
   - Per-CLI command builders (`claude`, `codex`, `agy`/`antigravity`, generic fallback) mapping Omni `Model`, `Permission` (`ro`/`ask`/`auto`/`full`), `PlanMode`, and `Resume` session ID to real CLI flags.
   - Inherits user login-shell `PATH` (`ExtraPATH`) so node/nvm/fnm/homebrew binaries work reliably when launched from macOS `.app` / Finder.
   - Unified NDJSON event parser handling:
     - Claude `stream-json` (`system.init` session_id, `stream_event` text/thinking/tool deltas, `assistant` tool_use blocks, `user` tool_result blocks, `result` usage & error).
     - Codex `--json` (`thread.started`, `item.started`/`item.updated`/`item.completed` for `agent_message`, `reasoning`, `command_execution`, `file_change`, `turn.completed` usage).
     - Antigravity / Gemini `stream-json` (`init` session_id, `message` assistant delta, `tool_use`, `tool_result`, `result` usage/error).
     - Automatic plain-text fallback when a CLI emits non-JSON streaming output.
   - Graceful `Interrupt()` (process group kill / `ctx.Cancel`) + stderr capture for clear error diagnostics.

6. **`internal/state/agent_runtime.go`** (State Orchestration & IDE Sync):
   - Stores live per-thread runtime handles (`Thread.CLISessionID`, `Thread.Cancel`, `Thread.PendingApprovals`, `Thread.ModifiedFiles`, `Thread.LastError`, `Thread.TokensIn`, `Thread.TokensOut`).
   - Replaces hardcoded mock replies in `SubmitComposer` with `StartAgentTurn`:
     - Handles `/review` (injects live git diff summary) and `/test` (injects active test config / command context).
     - Checks provider readiness: if CLI not installed or Custom API has no BaseURL/Key -> renders an actionable `error` block with 1-click Install / Login / Settings buttons (no fake mock responses!).
     - Launches goroutine executing selected `agent.Driver` (supports injectable `s.AgentDriverFactory` hook for deterministic unit/UI tests!).
     - Applies every `agent.Event` safely via `s.RunOnUI` (falling back to mutex-safe direct apply in headless tests when `RunOnUI == nil`).
     - `ResolveApproval` unblocks waiting API tool loops AND records audit entries.
     - `StopThread(threadID)` interrupts active session/subprocess immediately (wired to `⌘.` shortcut and red Stop button in Composer).
     - On `EvItemCompleted` (`edit`) and `EvTurnEnded`: reloads modified files into `proj.Files` & open `editor.State` buffers, refreshes Git changes (`RefreshGitChanges`), appends `changes` summary block, records usage stats, and releases `WriteLocks`.
   - Persists custom API providers metadata in `~/.omni/providers.json` (keys remain in `Vault`).

7. **`internal/view/thread/thread.go` & `internal/view/settings/pages_core.go`**:
   - Composer Send button transforms into red Stop button (`■`, tooltip `停止生成 (⌘.)`) while active thread is `running`.
   - New `error` `MessageBlock` card with actionable recovery buttons (`一键安装 CLI` / `终端登录` / `打开模型设置` / `重试`).
   - Streaming indicator at bottom of active running Agent message (`生成中…` / `思考中…` / `等待审批…`) and compact token usage footer when completed.
   - Settings › Models › Add Custom API: wire `Test Connection` button to async real `agent.TestConnection` and persist saved custom API providers via `SaveCustomProviders`.

---

## 3. Verification Plan

- **`internal/agent/agent_test.go`**:
  - Context assembly (`AGENTS.md` loading + `@file` snapshot injection).
  - OpenAI SSE streaming + multi-step `tool_calls` (`read_file` + `edit_file` + `run_command`) against local `httptest.Server`, including `policy.AskMode` blocking approval & resume (`Approved=true` and `Approved=false`), `policy.ReadOnly` write refusal, and protected `.env` refusal.
  - Anthropic Messages SSE streaming + `tool_use` loop against local `httptest.Server`.
  - CLI NDJSON drivers against real local shell scripts mimicking Claude `stream-json`, Codex `--json` (including session_id + `resume`), Antigravity `agy` `stream-json`, plain-text CLI fallback, and live `Interrupt()` cancellation.
- **`internal/app/app_test.go`**:
  - End-to-end UI integration + PNG snapshots via `OMNI_SNAPSHOT=1` verifying:
    - Live streaming Agent response + real file edit + right-hand Editor buffer sync & Changes summary block.
    - Real interactive Approval card blocking a tool call until clicked (`允许一次`) and resuming to completion.
    - Missing CLI / error diagnostic card with 1-click Install & Settings buttons.
    - Running state red Stop button (`⌘.`) cancelling execution cleanly.
