# Omni

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](go.mod)

**Omni** is an **Agent-first native desktop IDE** written in pure Go (`CGO_ENABLED=0`) and powered by `mygo` native GPU (Metal) rendering — zero WebView, fast startup, and responsive UI.

[中文文档](README.md)

## Highlights

- **Unified Multi-Agent & Provider Hub**: Built-in support for Antigravity CLI, Claude Code, Codex, Qwen Code, GLM, Kimi, and custom OpenAI/Anthropic-compatible API gateways with auto-detection, one-click install/update, decoupled Agent/Model selection, subagent dispatch, and cross-turn context continuity.
- **Visual DAG Workflows & Scheduled Automations**: Interactive drag-and-drop canvas with parallel fan-out, bounded retry loops, human checkpoints, Cron scheduling, run history, and on-disk Markdown/media artifacts. Includes presets such as **AI Short Drama Production**, capable of rendering real 9:16 keyframes, multi-voice TTS + ducked stereo BGM + SRT subtitles, and hardware H.264+AAC MP4 output natively on macOS.
- **Computer Use**: Native desktop observation & control with inline screenshot previews and permission gating.
- **Modular Native IDE Toolset**:
  - File tree (exclude filters, Java package views) & code editor (syntax highlighting, completion, IDEA/GoLand-style navigation & Usages)
  - Multi-repo Git changes, commit log, branch management, and Diff viewer
  - Run/Debug tool windows, project-level SDK manager, inline Terminal, Database console, HTTP client, SSH/SFTP
  - Optional lightweight mode (disable heavy IDE modules while keeping file viewer & Git)

## Requirements

- **macOS** (Metal GPU & AVFoundation)
- **Go 1.27+** (`CGO_ENABLED=0`)

## Quick Start

```bash
git clone https://gitee.com/krisewu9977/omni.git
cd omni

CGO_ENABLED=0 go build -o omni .
./omni
```

### Run Checks & Tests

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./internal/...
```

## License

This project is licensed under the [MIT License](LICENSE).
