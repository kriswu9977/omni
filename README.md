# Omni

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](go.mod)

**Omni** 是一款以 **Agent 为核心（Agent-first）** 的原生桌面端 IDE，使用 Go（`CGO_ENABLED=0`）与 `mygo` 原生 GPU（Metal）界面引擎构建，零 WebView、轻快流畅。

[English README](README.en.md)

## 核心特性

- **多 Agent & 模型统一接入**：原生支持 Antigravity CLI、Claude Code、Codex、Qwen Code、GLM、Kimi 等 CLI Agent 及自定义 API 网关，支持自动检测、一键安装/更新、独立切换 Agent 与模型、子代理（Subagent）分发及多轮上下文连贯。
- **可视化工作流（DAG）与自动化**：支持节点拖拽编排、并行执行、受限返修循环、人工审批、定时任务（Cron）联动及单次/复用会话历史记录；内置「AI 短剧全流程制作」等模板，可在 macOS 上零外部依赖生成 9:16 关键帧、多角色配音/BGM/字幕与真实 H.264+AAC MP4 成片。
- **桌面自动化（Computer Use）**：内置原生屏幕感知与桌面操作控制，支持任务中实时截图预览与权限审批。
- **原生 IDE 工具体系（可按需开关）**：
  - 文件目录树（支持排除规则、Java 包折叠/平铺、定位文件）与代码编辑器（语法高亮、语法补全、IDEA/GoLand 风格符号跳转与 Usages 面板）
  - Git 多仓库变更分组、提交历史、分支管理与 Diff 审查
  - Run / Debug 工具窗口、多语言 SDK 管理、内联终端、数据库客户端（DataGrip 风格）、HTTP 客户端、SSH/SFTP
  - 支持在设置中关闭重型 IDE 模块，仅保留目录树、文件内容查看与 Git

## 环境要求

- **macOS**（Apple Silicon / Intel，支持 Metal GPU 与 AVFoundation）
- **Go 1.27+**（`CGO_ENABLED=0`）

## 快速开始

```bash
# 克隆仓库
git clone https://gitee.com/krisewu9977/omni.git
cd omni

# 编译运行
CGO_ENABLED=0 go build -o omni .
./omni
```

### 运行测试

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./internal/...
```

## 目录结构

```text
.
├── main.go                 # 应用入口
├── mygo.json               # 窗口与原生应用元数据
├── internal/
│   ├── agent/              # CLI / API Agent 驱动、子代理调度与上下文协议
│   ├── app/                # 主应用装配与端到端 UI 测试
│   ├── computeruse/        # 桌面屏幕感知与控制
│   ├── db/                 # 数据库连接与查询执行
│   ├── editorx/            # 代码高亮与补全引擎
│   ├── gitx/               # Git 多仓库操作与历史解析
│   ├── httpc/              # HTTP 客户端与环境变量
│   ├── media/              # 短剧分镜、多角色 TTS/BGM 与原生 MP4 合成引擎
│   ├── nav/                # 代码符号索引、跳转与 Usages
│   ├── runcfg/             # 运行与调试配置检测
│   ├── ssh/                # SSH / SFTP 客户端
│   ├── state/              # 全局状态、工作流运行时与持久化
│   ├── view/               # 原生 GPU UI 视图层（Shell/Thread/Workflow/Tools/Settings）
│   └── workflow/           # DAG 工作流引擎与预置模板
├── locales/                # 中英文国际化文案
├── docs/                   # 技术设计文档
└── prototype/              # PRD 与交互原型
```

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
