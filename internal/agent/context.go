package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxInstructionBytes = 12 * 1024
	maxContextFileBytes = 24 * 1024
)

// BuildSystemPrompt constructs the Agent system instructions from workspace AGENTS.md / CLAUDE.md,
// user ~/.omni/AGENTS.md, active workspace path, and Plan / Read-only mode rules (§4.6.3).
func BuildSystemPrompt(workDir string, planMode, readOnly bool, activeSkills []string) string {
	var b strings.Builder
	b.WriteString("You are Omni Agent, an expert software engineering assistant embedded inside the Omni IDE.\n")
	if workDir != "" {
		b.WriteString("Active workspace directory: " + workDir + "\n")
	}
	b.WriteString("Guidelines:\n")
	b.WriteString("- Be concise, accurate, and ground every answer in actual workspace files and tool outputs.\n")
	b.WriteString("- Prefer targeted minimal edits with edit_file over rewriting whole files.\n")
	b.WriteString("- Never fabricate file paths, line numbers, or test results.\n")
	b.WriteString("- For complex or multi-step tasks (3+ distinct steps), call `update_plan` right at the start with the ordered steps (first step `active`, rest `todo`) and a concise `focus` phrase, update `update_plan` as each step finishes (`done` -> next `active`), and mark all steps `done` before the final reply. Skip `update_plan` for simple 1-2 step lookups or direct questions.\n")
	if readOnly {
		b.WriteString("- STRICT READ-ONLY MODE: Do NOT modify files or execute mutating commands. Only inspect, analyze, and explain.\n")
	} else if planMode {
		b.WriteString("- PLAN MODE ACTIVE: Do NOT modify files yet. First inspect relevant code, then produce a clear, numbered implementation plan with concrete file paths and verification steps for the user to approve.\n")
	}

	if len(activeSkills) > 0 {
		b.WriteString("\nActive Agent Skills: " + strings.Join(activeSkills, ", ") + "\n")
	}

	// Load project-level AGENTS.md / CLAUDE.md and global ~/.omni/AGENTS.md
	seen := map[string]bool{}
	loadDoc := func(label, fullPath string) {
		if fullPath == "" || seen[fullPath] {
			return
		}
		seen[fullPath] = true
		data, err := os.ReadFile(fullPath)
		if err != nil || len(data) == 0 {
			return
		}
		txt := strings.TrimSpace(string(data))
		if txt == "" {
			return
		}
		if len(txt) > maxInstructionBytes {
			txt = txt[:maxInstructionBytes] + "\n... (truncated)"
		}
		b.WriteString("\n<instructions source=\"" + label + "\">\n")
		b.WriteString(txt)
		b.WriteString("\n</instructions>\n")
	}

	if workDir != "" {
		loadDoc("AGENTS.md", filepath.Join(workDir, "AGENTS.md"))
		loadDoc("CLAUDE.md", filepath.Join(workDir, "CLAUDE.md"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		loadDoc("~/.omni/AGENTS.md", filepath.Join(home, ".omni", "AGENTS.md"))
	}

	return b.String()
}

// FormatUserPrompt expands attached @file and #IDE ContextRef chips into structured context
// blocks ahead of the user's message so both CLI and API Agents receive full IDE context (§4.6.4).
func FormatUserPrompt(turn UserTurn, workDir string) string {
	var b strings.Builder
	for _, ref := range turn.Contexts {
		snap := strings.TrimSpace(ref.Snapshot)
		if snap == "" && ref.Kind == "file" && workDir != "" {
			rel := ref.Ref
			if rel == "" {
				rel = ref.Label
			}
			full := rel
			if !filepath.IsAbs(full) {
				full = filepath.Join(workDir, filepath.FromSlash(rel))
			}
			if data, err := os.ReadFile(full); err == nil {
				if len(data) > maxContextFileBytes {
					snap = string(data[:maxContextFileBytes]) + "\n... (truncated)"
				} else {
					snap = string(data)
				}
			}
		}
		tag := ref.Kind
		if tag == "" {
			tag = "context"
		}
		label := ref.Label
		if label == "" {
			label = ref.Ref
		}
		if ref.Kind == "img" && ref.ImagePath != "" {
			if ref.Width > 0 && ref.Height > 0 {
				b.WriteString(fmt.Sprintf("<context kind=\"img\" name=%q path=%q size=\"%dx%d\" />\n", label, ref.ImagePath, ref.Width, ref.Height))
			} else {
				b.WriteString(fmt.Sprintf("<context kind=\"img\" name=%q path=%q />\n", label, ref.ImagePath))
			}
			continue
		}
		if snap != "" {
			b.WriteString(fmt.Sprintf("<context kind=%q name=%q>\n%s\n</context>\n\n", tag, label, snap))
		} else if label != "" {
			b.WriteString(fmt.Sprintf("<context kind=%q name=%q />\n", tag, label))
		}
	}
	if strings.TrimSpace(turn.ExtraHint) != "" {
		b.WriteString("<ide_context>\n")
		b.WriteString(strings.TrimSpace(turn.ExtraHint))
		b.WriteString("\n</ide_context>\n\n")
	}
	b.WriteString(strings.TrimSpace(turn.Text))
	return b.String()
}
