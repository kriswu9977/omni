package state

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"omni/internal/i18n"
	"omni/internal/runcfg"
	"omni/internal/view/dock"
	"omni/internal/workspace"
)

// ============================================================================
// IntelliJ IDEA Run Tool Window Execution Engine
// ============================================================================

var (
	goTestRunRe  = regexp.MustCompile(`^=== RUN\s+(\S+)`)
	goTestResRe  = regexp.MustCompile(`^\s*--- (PASS|FAIL|SKIP):\s+(\S+)\s+\(([0-9.]+)s\)`)
)

// ProjectRunSessions returns all RunSessions belonging to projectID (or all if projectID == "").
func (s *AppState) ProjectRunSessions(projectID string) []*RunSession {
	if projectID == "" {
		return s.RunSessions
	}
	var out []*RunSession
	for _, rs := range s.RunSessions {
		if rs.ProjectID == "" || rs.ProjectID == projectID {
			out = append(out, rs)
		}
	}
	return out
}

// OtherProjectsRunSessions returns currently running RunSessions from projects OTHER than s.ProjectID.
func (s *AppState) OtherProjectsRunSessions() []*RunSession {
	if s.ProjectID == "" {
		return nil
	}
	var out []*RunSession
	for _, rs := range s.RunSessions {
		if rs.ProjectID != "" && rs.ProjectID != s.ProjectID && rs.Running {
			out = append(out, rs)
		}
	}
	return out
}

// ActiveRunSession returns the currently selected Run tool window session scoped to the active project.
func (s *AppState) ActiveRunSession() *RunSession {
	scoped := s.ProjectRunSessions(s.ProjectID)
	for _, rs := range scoped {
		if rs.ID == s.RunActiveID {
			return rs
		}
	}
	if s.ProjectID != "" && s.RunActiveByProj != nil {
		if saved := s.RunActiveByProj[s.ProjectID]; saved != "" {
			for _, rs := range scoped {
				if rs.ID == saved {
					s.RunActiveID = rs.ID
					return rs
				}
			}
		}
	}
	if len(scoped) > 0 {
		last := scoped[len(scoped)-1]
		s.RunActiveID = last.ID
		return last
	}
	return nil
}

// SelectRunSession selects a Run session tab and remembers it per project.
func (s *AppState) SelectRunSession(id string) {
	s.RunActiveID = id
	for _, rs := range s.RunSessions {
		if rs.ID == id {
			if rs.ProjectID != "" {
				if s.RunActiveByProj == nil {
					s.RunActiveByProj = map[string]string{}
				}
				s.RunActiveByProj[rs.ProjectID] = id
			}
			return
		}
	}
}

// HasRunningRunSession reports whether any RunSession across all projects is currently executing.
func (s *AppState) HasRunningRunSession() bool {
	for _, rs := range s.RunSessions {
		if rs.Running {
			return true
		}
	}
	return false
}

// HasRunningRunSessionInProject reports whether projectID has any running RunSession.
func (s *AppState) HasRunningRunSessionInProject(projectID string) bool {
	for _, rs := range s.ProjectRunSessions(projectID) {
		if rs.Running {
			return true
		}
	}
	return false
}

// SwitchToProject switches the IDE cleanly to projectID's workspace if not already active.
func (s *AppState) SwitchToProject(projectID string) bool {
	if projectID == "" || projectID == s.ProjectID {
		return true
	}
	wsID := workspace.ID(projectID + "@main")
	if _, ok := s.Workspaces[wsID]; ok {
		s.SwitchWorkspace(wsID)
		return true
	}
	for id, ws := range s.Workspaces {
		if ws.Project == projectID {
			s.SwitchWorkspace(id)
			return true
		}
	}
	return false
}

// OpenFileInProject ensures projectID is active (if non-empty and different) and opens relPath at line.
func (s *AppState) OpenFileInProject(projectID, relPath string, line int) {
	if relPath == "" {
		return
	}
	if projectID != "" && projectID != s.ProjectID {
		s.SwitchToProject(projectID)
	}
	s.OpenFile(relPath, line)
}

func (s *AppState) projectNameByID(projectID string) string {
	if pr := s.ProjectByID(projectID); pr != nil && pr.Name != "" {
		return pr.Name
	}
	return projectID
}

// StartRunConfig launches rc (or ActiveRunConfig if nil) inside the IDEA Run tool window,
// streaming real stdout/stderr output and parsing Go test results when applicable.
func (s *AppState) StartRunConfig(rc *runcfg.RunConfig) *RunSession {
	if s.Layout.IDEDisabled || !s.Layout.IsToolEnabled(dock.ToolRun) {
		s.Toast("info", i18n.L("IDE 运行功能已关闭，可在「设置 › 窗口布局」重新开启", "Run is disabled while IDE module is off"))
		return nil
	}
	if rc == nil {
		rc = s.ActiveRunConfig()
	}
	if rc == nil {
		s.OpenRunConfigDialog()
		s.RunCfgAddOpen = true
		return nil
	}
	projID := rc.Project
	if projID == "" {
		projID = s.ProjectID
	}
	if projID != "" {
		if s.ActiveRunByProj == nil {
			s.ActiveRunByProj = map[string]string{}
		}
		s.ActiveRunByProj[projID] = rc.ID
	}
	if projID == "" || projID == s.ProjectID {
		s.ActiveRunID = rc.ID
	}

	// Compound configuration launches each child configuration in parallel.
	if rc.Type == "compound" {
		var childIDs []string
		if list, ok := rc.Params["configs"].([]string); ok {
			childIDs = list
		} else if listAny, ok := rc.Params["configs"].([]any); ok {
			for _, it := range listAny {
				if str, ok := it.(string); ok {
					childIDs = append(childIDs, str)
				}
			}
		}
		var last *RunSession
		for _, cid := range childIDs {
			for i := range s.RunConfigs {
				if s.RunConfigs[i].ID == cid {
					cp := runcfg.Clone(s.RunConfigs[i])
					last = s.StartRunConfig(&cp)
					break
				}
			}
		}
		if last == nil {
			s.Toast("warn", i18n.L("复合配置未包含可运行的子配置", "Compound configuration has no runnable child configs"))
		}
		return last
	}

	workDir := s.resolveRunWorkDir(*rc)
	directJava := runcfg.ShouldUseDirectJavaLaunch(*rc, workDir)
	var argv []string
	var extraEnv map[string]string
	var err error
	if !directJava {
		argv, extraEnv, err = runcfg.ResolveExecution(*rc, workDir, false, 0)
		if err != nil {
			s.Toast("err", err.Error())
			return nil
		}
	} else {
		extraEnv = map[string]string{}
	}
	jdkNote := ""
	if runcfg.IsJavaFamily(*rc) {
		// Honor explicit project-level JDK selected in Settings › 语言与框架 (when run config didn't override jdk)
		rc = s.applyProjectJavaSDK(s.ProjectByID(projID), rc)
		jdk, reqMajor := runcfg.SelectJDKForConfig(*rc, workDir)
		if jdk.Home != "" {
			extraEnv["JAVA_HOME"] = jdk.Home
			if reqMajor > 0 {
				jdkNote = fmt.Sprintf("[JDK] %s (matched project Java %d) · JAVA_HOME=%s", jdk.Label, reqMajor, ShortTermPath(jdk.Home))
			} else {
				jdkNote = fmt.Sprintf("[JDK] %s · JAVA_HOME=%s", jdk.Label, ShortTermPath(jdk.Home))
			}
		}
	}
	cmdPreview := strings.Join(argv, " ")
	if directJava {
		cmdPreview = runcfg.Preview(*rc)
	}

	// Reuse existing tab for same (config, project) unless AllowParallel is enabled (IDEA behavior).
	var sess *RunSession
	if !rc.AllowParallel {
		for _, existing := range s.RunSessions {
			if existing.ConfigID == rc.ID && existing.ProjectID == projID {
				if existing.Cancel != nil {
					existing.Cancel()
					existing.Cancel = nil
				}
				sess = existing
				break
			}
		}
	}
	if sess == nil {
		sess = &RunSession{
			ID:          fmt.Sprintf("run_%d", time.Now().UnixNano()%1_000_000),
			ProjectID:   projID,
			ProjectName: s.projectNameByID(projID),
			ConfigID:    rc.ID,
			SelTestIdx:  -1,
		}
		s.RunSessions = append(s.RunSessions, sess)
	}
	sess.ProjectID = projID
	sess.ProjectName = s.projectNameByID(projID)
	sess.ConfigName = rc.Name
	sess.ConfigType = rc.Type
	sess.CommandLine = cmdPreview
	sess.WorkDir = workDir
	sess.Target = rc.Target
	sess.Running = true
	sess.HasExit = false
	sess.ExitCode = 0
	sess.DurationMs = 0
	sess.StartedAt = time.Now()
	sess.Lines = []TermLine{}
	if jdkNote != "" {
		sess.Lines = append(sess.Lines, TermLine{Kind: "dim", Text: jdkNote})
	}
	if !directJava {
		sess.Lines = append(sess.Lines, TermLine{Kind: "dim", Text: fmt.Sprintf("$ %s   (cwd: %s)", cmdPreview, ShortTermPath(workDir))})
	}
	sess.Tests = nil
	sess.SelTestIdx = -1

	if projID != "" {
		if s.RunActiveByProj == nil {
			s.RunActiveByProj = map[string]string{}
		}
		s.RunActiveByProj[projID] = sess.ID
	}
	if projID == "" || projID == s.ProjectID {
		s.RunActiveID = sess.ID
		s.RunningProc = true
	}
	s.Layout.Activate(dock.ToolRun, false)

	ctx, cancel := context.WithCancel(context.Background())
	sess.Cancel = cancel
	runStamp := sess.StartedAt
	rcCopy := runcfg.Clone(*rc)
	env := s.buildRunEnvWithExtras(rcCopy, extraEnv)
	isGoTest := rc.Type == "gotest"

	runUI := func(fn func()) {
		if s.RunOnUI != nil {
			s.RunOnUI(fn)
		} else {
			fn()
			s.Notify()
		}
	}

	go func() {
		defer cancel()
		if directJava {
			prep, perr := runcfg.PrepareJavaDirectLaunch(ctx, rcCopy, workDir, env, false, 0, func(kind, line string) {
				runUI(func() {
					if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					sess.Lines = append(sess.Lines, TermLine{Kind: kind, Text: line})
				})
			})
			if perr != nil {
				elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
				runUI(func() {
					if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					sess.Running = false
					sess.Cancel = nil
					sess.HasExit = true
					sess.ExitCode = 1
					sess.DurationMs = elapsed
					sess.Lines = append(sess.Lines,
						TermLine{Kind: "err", Text: perr.Error()},
						TermLine{Kind: "err", Text: fmt.Sprintf("Process finished with exit code 1 (%d ms)", elapsed)},
					)
					s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
				})
				return
			}
			argv = prep.Argv
			if prep.WorkDir != "" {
				workDir = prep.WorkDir
			}
			env = s.buildRunEnvWithExtras(rcCopy, prep.ExtraEnv)
			runUI(func() {
				if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				sess.CommandLine = prep.DisplayCmd
				sess.Lines = append(sess.Lines, TermLine{Kind: "dim", Text: fmt.Sprintf("$ %s   (cwd: %s)", prep.DisplayCmd, ShortTermPath(workDir))})
			})
		}
		cmd := buildExecCommand(ctx, argv, workDir, env)

		stdoutPipe, errOut := cmd.StdoutPipe()
		stderrPipe, errErr := cmd.StderrPipe()
		if errOut != nil || errErr != nil {
			runUI(func() {
				if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				sess.Running = false
				sess.HasExit = true
				sess.ExitCode = 1
				sess.Lines = append(sess.Lines, TermLine{Kind: "err", Text: "failed to open process pipes"})
				s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
			})
			return
		}
		if err := cmd.Start(); err != nil {
			elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
			runUI(func() {
				if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				sess.Running = false
				sess.HasExit = true
				sess.ExitCode = 127
				sess.DurationMs = elapsed
				sess.Lines = append(sess.Lines,
					TermLine{Kind: "err", Text: fmt.Sprintf("Failed to launch %q: %v", argv[0], err)},
					TermLine{Kind: "err", Text: fmt.Sprintf("Process finished with exit code 127 (%d ms)", elapsed)},
				)
				s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
			})
			return
		}

		// Stream stdout & stderr concurrently (splitting on both \n and \r for live build/server logs)
		doneCh := make(chan struct{}, 2)
		streamReader := func(r io.Reader, isErr bool) {
			defer func() { doneCh <- struct{}{} }()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			sc.Split(scanLinesOrCR)
			for sc.Scan() {
				raw := ansiEscapeRe.ReplaceAllString(sc.Text(), "")
				if raw == "" {
					continue
				}
				kind := classifyRunLine(raw, isErr)
				runUI(func() {
					if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					sess.Lines = append(sess.Lines, TermLine{Kind: kind, Text: raw})
					if len(sess.Lines) > 1200 {
						sess.Lines = sess.Lines[len(sess.Lines)-1200:]
					}
					if isGoTest {
						ingestGoTestLine(sess, raw, kind)
					}
				})
			}
		}
		go streamReader(stdoutPipe, false)
		go streamReader(stderrPipe, true)
		<-doneCh
		<-doneCh

		waitErr := cmd.Wait()
		elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
		code := 0
		if waitErr != nil {
			code = 1
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if ctx.Err() == context.Canceled {
				code = 130
			}
		}
		runUI(func() {
			if !sess.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
				return
			}
			sess.Running = false
			sess.Cancel = nil
			sess.HasExit = true
			sess.ExitCode = code
			sess.DurationMs = elapsed
			endKind := "ok"
			if code != 0 {
				endKind = "err"
			}
			sess.Lines = append(sess.Lines, TermLine{
				Kind: endKind,
				Text: fmt.Sprintf("\nProcess finished with exit code %d (%d ms)", code, elapsed),
			})
			s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
		})
	}()

	return sess
}

// RerunSession restarts an existing RunSession using its saved RunConfig.
func (s *AppState) RerunSession(sessionID string) {
	for _, rs := range s.RunSessions {
		if rs.ID != sessionID {
			continue
		}
		for i := range s.RunConfigs {
			if s.RunConfigs[i].ID == rs.ConfigID {
				cp := runcfg.Clone(s.RunConfigs[i])
				s.StartRunConfig(&cp)
				return
			}
		}
		s.Toast("warn", i18n.L("未找到对应运行配置，可能已被删除", "Run configuration not found"))
		return
	}
}

// StopRunSession terminates a running RunSession.
func (s *AppState) StopRunSession(sessionID string) {
	for _, rs := range s.RunSessions {
		if rs.ID != sessionID {
			continue
		}
		if rs.Cancel != nil {
			rs.Cancel()
			rs.Cancel = nil
		}
		if rs.Running {
			rs.Running = false
			rs.HasExit = true
			rs.ExitCode = 130
			rs.DurationMs = time.Since(rs.StartedAt).Milliseconds()
			rs.Lines = append(rs.Lines, TermLine{Kind: "warn", Text: "Process terminated by user (exit code 130)"})
		}
		s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
		s.Toast("info", fmt.Sprintf(i18n.L("已停止「%s」", "Stopped %q"), rs.ConfigName))
		return
	}
}

// CloseRunSession stops and removes a RunSession tab.
func (s *AppState) CloseRunSession(sessionID string) {
	var kept []*RunSession
	for _, rs := range s.RunSessions {
		if rs.ID == sessionID {
			if rs.Cancel != nil {
				rs.Cancel()
				rs.Cancel = nil
			}
			continue
		}
		kept = append(kept, rs)
	}
	s.RunSessions = kept
	if s.RunActiveID == sessionID {
		s.RunActiveID = ""
		if scoped := s.ProjectRunSessions(s.ProjectID); len(scoped) > 0 {
			s.RunActiveID = scoped[len(scoped)-1].ID
		}
	}
	s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
}

// ============================================================================
// IntelliJ IDEA Debug Tool Window Engine & Breakpoints
// ============================================================================

// BreakpointEntry represents one user breakpoint with its real source line preview.
type BreakpointEntry struct {
	File     string
	Line     int
	LineText string
}

// IsDebuggableFile reports whether path is an executable source code file
// that can hold breakpoints and appear in debugger call stacks (excluding docs/configs like .md).
func IsDebuggableFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	switch ext {
	case ".go", ".java", ".kt", ".kts", ".scala",
		".py", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts",
		".rs", ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp",
		".cs", ".rb", ".php", ".swift", ".m", ".mm",
		".sh", ".bash", ".zsh", ".lua", ".dart", ".ex", ".exs", ".zig":
		return true
	default:
		return false
	}
}

// AllBreakpoints collects all executable source breakpoints in the active workspace sorted by file & line.
func (s *AppState) AllBreakpoints() []BreakpointEntry {
	return s.BreakpointsForProject(s.ProjectID)
}

// BreakpointsForProject collects all executable source breakpoints belonging to projectID.
func (s *AppState) BreakpointsForProject(projectID string) []BreakpointEntry {
	var ws *workspace.Workspace
	if cur := s.ActiveWorkspace(); cur != nil && (projectID == "" || cur.Project == projectID) {
		ws = cur
	} else if projectID != "" {
		if mainWS := s.Workspaces[workspace.ID(projectID+"@main")]; mainWS != nil {
			ws = mainWS
		} else {
			for _, cand := range s.Workspaces {
				if cand.Project == projectID {
					ws = cand
					break
				}
			}
		}
	}
	if ws == nil || ws.IDE == nil || len(ws.IDE.Breakpoints) == 0 {
		return nil
	}
	proj := s.ProjectByID(projectID)
	if proj == nil {
		proj = s.ActiveProject()
	}
	files := make([]string, 0, len(ws.IDE.Breakpoints))
	for f := range ws.IDE.Breakpoints {
		if !IsDebuggableFile(f) {
			continue
		}
		files = append(files, f)
	}
	sort.Strings(files)
	var out []BreakpointEntry
	for _, f := range files {
		lines := append([]int(nil), ws.IDE.Breakpoints[f]...)
		sort.Ints(lines)
		var fileLines []string
		if proj != nil {
			if content, ok := proj.ReadFile(f); ok {
				fileLines = strings.Split(content, "\n")
			}
		}
		for _, ln := range lines {
			txt := ""
			if ln >= 1 && ln <= len(fileLines) {
				txt = strings.TrimSpace(fileLines[ln-1])
			}
			out = append(out, BreakpointEntry{File: f, Line: ln, LineText: txt})
		}
	}
	return out
}

// RemoveBreakpoint removes a specific breakpoint from the active workspace.
func (s *AppState) RemoveBreakpoint(file string, line int) {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil {
		return
	}
	cur := ws.IDE.Breakpoints[file]
	var kept []int
	for _, ln := range cur {
		if ln != line {
			kept = append(kept, ln)
		}
	}
	if len(kept) == 0 {
		delete(ws.IDE.Breakpoints, file)
	} else {
		ws.IDE.Breakpoints[file] = kept
	}
}

// ClearAllBreakpoints removes every breakpoint in the active workspace.
func (s *AppState) ClearAllBreakpoints() {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil {
		return
	}
	ws.IDE.Breakpoints = map[string][]int{}
}

// ProjectDebugSessions returns all DebugSessions belonging to projectID (or all if projectID == "").
func (s *AppState) ProjectDebugSessions(projectID string) []*DebugSession {
	if projectID == "" {
		return s.DebugSessions
	}
	var out []*DebugSession
	for _, ds := range s.DebugSessions {
		if ds.ProjectID == "" || ds.ProjectID == projectID {
			out = append(out, ds)
		}
	}
	return out
}

// OtherProjectsDebugSessions returns active/running DebugSessions belonging to projects OTHER than s.ProjectID.
func (s *AppState) OtherProjectsDebugSessions() []*DebugSession {
	if s.ProjectID == "" {
		return nil
	}
	var out []*DebugSession
	for _, ds := range s.DebugSessions {
		if ds.ProjectID != "" && ds.ProjectID != s.ProjectID && (ds.Active || ds.Running || ds.Paused) {
			out = append(out, ds)
		}
	}
	return out
}

// HasActiveDebugSessionInProject reports whether projectID has any running or paused DebugSession.
func (s *AppState) HasActiveDebugSessionInProject(projectID string) bool {
	for _, ds := range s.ProjectDebugSessions(projectID) {
		if ds.Active || ds.Running || ds.Paused {
			return true
		}
	}
	return false
}

// ActiveDebugSession returns the selected DebugSession scoped to the active project.
func (s *AppState) ActiveDebugSession() *DebugSession {
	scoped := s.ProjectDebugSessions(s.ProjectID)
	for _, ds := range scoped {
		if ds.ID == s.DebugActiveID {
			return ds
		}
	}
	if s.ProjectID != "" && s.DebugActiveByProj != nil {
		if saved := s.DebugActiveByProj[s.ProjectID]; saved != "" {
			for _, ds := range scoped {
				if ds.ID == saved {
					s.DebugActiveID = ds.ID
					return ds
				}
			}
		}
	}
	if len(scoped) > 0 {
		last := scoped[len(scoped)-1]
		s.DebugActiveID = last.ID
		return last
	}
	return nil
}

// RerunDebugSession restarts a specific DebugSession using its exact saved RunConfig (never mixing projects).
func (s *AppState) RerunDebugSession(sessionID string) {
	for _, ds := range s.DebugSessions {
		if ds.ID != sessionID {
			continue
		}
		for i := range s.RunConfigs {
			if s.RunConfigs[i].ID == ds.ConfigID {
				cp := runcfg.Clone(s.RunConfigs[i])
				s.StartDebugConfig(&cp)
				return
			}
		}
		s.Toast("warn", i18n.L("未找到对应调试配置，可能已被删除", "Debug configuration not found"))
		return
	}
	s.StartDebugConfig(nil)
}

// StartDebugConfig starts an IDEA-style debug session for rc (or ActiveRunConfig if nil).
func (s *AppState) StartDebugConfig(rc *runcfg.RunConfig) *DebugSession {
	if s.Layout.IDEDisabled || !s.Layout.IsToolEnabled(dock.ToolDebug) {
		s.Toast("info", i18n.L("IDE 调试功能已关闭，可在「设置 › 窗口布局」重新开启", "Debug is disabled while IDE module is off"))
		return nil
	}
	if rc == nil {
		rc = s.ActiveRunConfig()
	}
	if rc == nil {
		s.OpenRunConfigDialog()
		s.RunCfgAddOpen = true
		return nil
	}
	projID := rc.Project
	if projID == "" {
		projID = s.ProjectID
	}
	if projID != "" {
		if s.ActiveRunByProj == nil {
			s.ActiveRunByProj = map[string]string{}
		}
		s.ActiveRunByProj[projID] = rc.ID
	}
	if projID == "" || projID == s.ProjectID {
		s.ActiveRunID = rc.ID
	}

	workDir := s.resolveRunWorkDir(*rc)
	isJava := runcfg.IsJavaFamily(*rc)
	directJava := runcfg.ShouldUseDirectJavaLaunch(*rc, workDir)
	debugPort := 0
	if isJava {
		prefPort := 5005
		if rc.Params != nil {
			if ps, ok := rc.Params["debugPort"].(string); ok {
				if parsed, perr := strconv.Atoi(strings.TrimSpace(ps)); perr == nil && parsed > 0 {
					prefPort = parsed
				}
			}
		}
		debugPort = runcfg.AllocateDebugPort(prefPort)
	}
	var argv []string
	var extraEnv map[string]string
	var err error
	if !directJava {
		argv, extraEnv, err = runcfg.ResolveExecution(*rc, workDir, true, debugPort)
		if err != nil {
			s.Toast("err", err.Error())
			return nil
		}
	} else {
		extraEnv = map[string]string{}
	}
	engine := runcfg.DebuggerEngine(rc.Type)
	if isJava && engine == "Omni Runner" {
		engine = "JDWP"
	}
	jdkNote := ""
	missingJDK := false
	if isJava {
		// Honor explicit project-level JDK selected in Settings › 语言与框架 (when run config didn't override jdk)
		rc = s.applyProjectJavaSDK(s.ProjectByID(projID), rc)
		jdk, reqMajor := runcfg.SelectJDKForConfig(*rc, workDir)
		if jdk.Home != "" {
			extraEnv["JAVA_HOME"] = jdk.Home
			if reqMajor > 0 {
				jdkNote = fmt.Sprintf("[%s] %s (matched project Java %d) · JAVA_HOME=%s · JDWP 127.0.0.1:%d",
					engine, jdk.Label, reqMajor, ShortTermPath(jdk.Home), debugPort)
			} else {
				jdkNote = fmt.Sprintf("[%s] %s · JAVA_HOME=%s · JDWP 127.0.0.1:%d",
					engine, jdk.Label, ShortTermPath(jdk.Home), debugPort)
			}
		} else {
			missingJDK = true
			jdkNote = fmt.Sprintf("[%s] No local JDK found (set JAVA_HOME or install JDK in /Library/Java/JavaVirtualMachines)", engine)
		}
	}
	cmdPreview := strings.Join(argv, " ")
	if directJava {
		cmdPreview = runcfg.Preview(*rc)
	}

	// Only pause synthetically before launch for non-Java configs when a breakpoint is set;
	// for Java/Maven/Gradle/JUnit, ALWAYS launch the real JVM with JDWP so Spring Boot / tests actually start!
	targetFile := ""
	targetLine := 0
	bps := s.BreakpointsForProject(projID)
	hitBP := len(bps) > 0 && !s.DebugMuted && !isJava
	if hitBP {
		targetFile = bps[0].File
		targetLine = bps[0].Line
	}

	// Reuse existing debug tab ONLY for same (config, project)
	var ds *DebugSession
	for _, existing := range s.DebugSessions {
		if existing.ConfigID == rc.ID && existing.ProjectID == projID {
			if existing.Cancel != nil {
				existing.Cancel()
				existing.Cancel = nil
			}
			ds = existing
			break
		}
	}
	if ds == nil {
		ds = &DebugSession{
			ID:          fmt.Sprintf("dbg_%d", time.Now().UnixNano()%1_000_000),
			ProjectID:   projID,
			ProjectName: s.projectNameByID(projID),
			ConfigID:    rc.ID,
		}
		s.DebugSessions = append(s.DebugSessions, ds)
	}

	// Check if native debugger binary is installed locally
	dbgNote := ""
	switch {
	case isJava:
		dbgNote = jdkNote
	case rc.Type == "gobuild" || rc.Type == "gotest" || rc.Type == "remote":
		if _, p := findCLIBinary([]string{"dlv"}, cliSearchDirs()); p != "" {
			dbgNote = fmt.Sprintf("[%s] detected %s", engine, p)
		} else {
			dbgNote = fmt.Sprintf("[%s] dlv not in PATH (install via: go install github.com/go-delve/delve/cmd/dlv@latest)", engine)
		}
	default:
		dbgNote = fmt.Sprintf("[%s] attached to %s", engine, rc.Name)
	}

	ds.ProjectID = projID
	ds.ProjectName = s.projectNameByID(projID)
	ds.ConfigName = rc.Name
	ds.ConfigType = rc.Type
	ds.Engine = engine
	ds.CommandLine = cmdPreview
	ds.WorkDir = workDir
	ds.Active = true
	ds.Running = true
	ds.HasExit = false
	ds.ExitCode = 0
	ds.StartedAt = time.Now()
	ds.File = targetFile
	ds.Line = targetLine
	ds.Goroutine = "Main Thread #1"
	if rc.Type == "gobuild" || rc.Type == "gotest" || rc.Type == "remote" {
		ds.Goroutine = "Goroutine #1 (main)"
	}
	noteKind := "dim"
	if missingJDK {
		noteKind = "err"
	}
	ds.Console = []TermLine{
		{Kind: noteKind, Text: dbgNote},
	}
	if !directJava {
		ds.Console = append(ds.Console, TermLine{Kind: "dim", Text: fmt.Sprintf("$ %s   (cwd: %s)", cmdPreview, ShortTermPath(workDir))})
	}
	if isJava && len(bps) > 0 && !s.DebugMuted {
		ds.Console = append(ds.Console, TermLine{
			Kind: "ok",
			Text: fmt.Sprintf("[JDWP] Listening on 127.0.0.1:%d · %d breakpoint(s) registered", debugPort, len(bps)),
		})
	}

	// Only populate stack frames and variables when suspended at a real code breakpoint in THIS project.
	ds.Paused = hitBP
	if ds.Paused {
		ds.Frames = buildProjectDebugFrames(s, rc, projID, targetFile, targetLine)
		ds.SelFrame = 0
		ds.Vars = buildProjectDebugVars(rc, workDir, targetFile, targetLine, len(bps))
		ds.Console = append(ds.Console, TermLine{
			Kind: "warn",
			Text: fmt.Sprintf("[%s] Paused at breakpoint %s:%d", engine, targetFile, targetLine),
		})
	} else {
		ds.Frames = nil
		ds.SelFrame = 0
		ds.Vars = nil
	}

	if projID != "" {
		if s.DebugActiveByProj == nil {
			s.DebugActiveByProj = map[string]string{}
		}
		s.DebugActiveByProj[projID] = ds.ID
	}
	if projID == "" || projID == s.ProjectID {
		s.DebugActiveID = ds.ID
		if ds.Paused {
			s.DebugTopTab = "debugger"
		} else {
			s.DebugTopTab = "console"
		}
		s.syncActiveDebugFields(ds)
	}
	s.Layout.Activate(dock.ToolDebug, false)

	// Launch real debug process (always for Java/Maven/Gradle/JUnit, and whenever not synthetically paused)
	if !ds.Paused && rc.Type != "remote" && rc.Type != "compound" {
		s.launchDebugProcess(ds, *rc, argv, workDir, extraEnv, directJava, debugPort)
	}
	return ds
}

func (s *AppState) launchDebugProcess(ds *DebugSession, rc runcfg.RunConfig, argv []string, workDir string, extraEnv map[string]string, directJava bool, debugPort int) {
	ctx, cancel := context.WithCancel(context.Background())
	ds.Cancel = cancel
	runStamp := ds.StartedAt
	rcCopy := runcfg.Clone(rc)
	env := s.buildRunEnvWithExtras(rcCopy, extraEnv)
	runUI := func(fn func()) {
		if s.RunOnUI != nil {
			s.RunOnUI(fn)
		} else {
			fn()
			s.Notify()
		}
	}
	go func() {
		defer cancel()
		if directJava {
			prep, perr := runcfg.PrepareJavaDirectLaunch(ctx, rcCopy, workDir, env, true, debugPort, func(kind, line string) {
				runUI(func() {
					if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					ds.Console = append(ds.Console, TermLine{Kind: kind, Text: line})
					if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
						s.DebugConsole = append(s.DebugConsole, line)
					}
				})
			})
			if perr != nil {
				elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
				runUI(func() {
					if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					ds.Running = false
					ds.Paused = false
					ds.HasExit = true
					ds.ExitCode = 1
					ds.DurationMs = elapsed
					ds.Cancel = nil
					ds.Console = append(ds.Console,
						TermLine{Kind: "err", Text: perr.Error()},
						TermLine{Kind: "err", Text: fmt.Sprintf("Debug session finished with exit code 1 (%d ms)", elapsed)},
					)
					if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
						s.syncActiveDebugFields(ds)
					}
				})
				return
			}
			argv = prep.Argv
			if prep.WorkDir != "" {
				workDir = prep.WorkDir
			}
			env = s.buildRunEnvWithExtras(rcCopy, prep.ExtraEnv)
			runUI(func() {
				if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				ds.CommandLine = prep.DisplayCmd
				cmdLine := fmt.Sprintf("$ %s   (cwd: %s)", prep.DisplayCmd, ShortTermPath(workDir))
				ds.Console = append(ds.Console, TermLine{Kind: "dim", Text: cmdLine})
				if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
					s.DebugConsole = append(s.DebugConsole, cmdLine)
				}
			})
		}
		cmd := buildExecCommand(ctx, argv, workDir, env)
		stdoutPipe, errOut := cmd.StdoutPipe()
		stderrPipe, errErr := cmd.StderrPipe()
		if errOut != nil || errErr != nil {
			runUI(func() {
				if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				ds.Running = false
				ds.Paused = false
				ds.HasExit = true
				ds.ExitCode = 1
				ds.Cancel = nil
				ds.Console = append(ds.Console, TermLine{Kind: "err", Text: "failed to open debug process pipes"})
				if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
					s.syncActiveDebugFields(ds)
				}
			})
			return
		}
		if err := cmd.Start(); err != nil {
			elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
			runUI(func() {
				if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
					return
				}
				ds.Running = false
				ds.Paused = false
				ds.HasExit = true
				ds.ExitCode = 127
				ds.DurationMs = elapsed
				ds.Cancel = nil
				ds.Frames = nil
				ds.Vars = nil
				ds.File = ""
				ds.Line = 0
				ds.Console = append(ds.Console,
					TermLine{Kind: "err", Text: fmt.Sprintf("Failed to launch %q: %v", argv[0], err)},
					TermLine{Kind: "err", Text: fmt.Sprintf("Debug session finished with exit code 127 (%d ms)", elapsed)},
				)
				if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
					s.syncActiveDebugFields(ds)
				}
			})
			return
		}

		// Live concurrent stdout + stderr streaming into Debug Console
		doneCh := make(chan struct{}, 2)
		streamReader := func(r io.Reader, isErr bool) {
			defer func() { doneCh <- struct{}{} }()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			sc.Split(scanLinesOrCR)
			for sc.Scan() {
				raw := ansiEscapeRe.ReplaceAllString(sc.Text(), "")
				if raw == "" {
					continue
				}
				kind := classifyRunLine(raw, isErr)
				runUI(func() {
					if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
						return
					}
					ds.Console = append(ds.Console, TermLine{Kind: kind, Text: raw})
					if len(ds.Console) > 1200 {
						ds.Console = ds.Console[len(ds.Console)-1200:]
					}
					if s.DebugActiveID == ds.ID && (ds.ProjectID == "" || ds.ProjectID == s.ProjectID) {
						s.DebugConsole = append(s.DebugConsole, raw)
						if len(s.DebugConsole) > 1200 {
							s.DebugConsole = s.DebugConsole[len(s.DebugConsole)-1200:]
						}
					}
				})
			}
		}
		go streamReader(stdoutPipe, false)
		go streamReader(stderrPipe, true)
		<-doneCh
		<-doneCh

		waitErr := cmd.Wait()
		elapsed := max(int64(1), time.Since(runStamp).Milliseconds())
		code := 0
		if waitErr != nil {
			code = 1
			if ee, ok := waitErr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if ctx.Err() == context.Canceled {
				code = 130
			}
		}
		runUI(func() {
			if !ds.StartedAt.Equal(runStamp) || ctx.Err() == context.Canceled {
				return
			}
			ds.Running = false
			ds.Paused = false
			ds.HasExit = true
			ds.ExitCode = code
			ds.DurationMs = elapsed
			ds.Cancel = nil
			ds.Frames = nil
			ds.Vars = nil
			ds.File = ""
			ds.Line = 0
			endKind := "ok"
			if code != 0 {
				endKind = "err"
			}
			ds.Console = append(ds.Console, TermLine{
				Kind: endKind,
				Text: fmt.Sprintf("Debug session finished with exit code %d (%d ms)", code, elapsed),
			})
			if s.DebugActiveID == ds.ID {
				s.syncActiveDebugFields(ds)
			}
		})
	}()
}

// DebugPause suspends an active running debug session at a valid executable source location if available.
func (s *AppState) DebugPause() {
	ds := s.ActiveDebugSession()
	if ds == nil {
		s.DebugPaused = true
		return
	}
	if !ds.Active || ds.HasExit {
		s.Toast("info", i18n.L("调试会话已结束，无法暂停", "Debug session has already ended"))
		return
	}
	ds.Paused = true
	if ds.File == "" || !IsDebuggableFile(ds.File) {
		if f, ln := s.resolveDebugPauseTarget(ds); f != "" {
			ds.File = f
			ds.Line = ln
		} else {
			ds.File = ""
			ds.Line = 0
		}
	}
	if ds.File != "" {
		var rc runcfg.RunConfig
		rc.Type = ds.ConfigType
		rc.Name = ds.ConfigName
		for i := range s.RunConfigs {
			if s.RunConfigs[i].ID == ds.ConfigID {
				rc = s.RunConfigs[i]
				break
			}
		}
		ds.Frames = buildProjectDebugFrames(s, &rc, ds.ProjectID, ds.File, max(1, ds.Line))
		ds.SelFrame = 0
		ds.Vars = buildProjectDebugVars(&rc, ds.WorkDir, ds.File, max(1, ds.Line), len(s.BreakpointsForProject(ds.ProjectID)))
		ds.Console = append(ds.Console, TermLine{
			Kind: "warn",
			Text: fmt.Sprintf("[%s] Paused at %s:%d", ds.Engine, ds.File, ds.Line),
		})
	} else {
		ds.Frames = nil
		ds.Vars = nil
	}
	s.DebugTopTab = "debugger"
	s.syncActiveDebugFields(ds)
}

func (s *AppState) resolveDebugPauseTarget(ds *DebugSession) (string, int) {
	projID := s.ProjectID
	if ds != nil && ds.ProjectID != "" {
		projID = ds.ProjectID
	}
	bps := s.BreakpointsForProject(projID)
	if len(bps) > 0 && !s.DebugMuted {
		return bps[0].File, bps[0].Line
	}
	if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && (projID == "" || ws.Project == projID) && IsDebuggableFile(ws.IDE.ActiveFile) {
		return ws.IDE.ActiveFile, max(1, ws.IDE.CursorLine)
	}
	proj := s.ProjectByID(projID)
	if proj == nil {
		proj = s.ActiveProject()
	}
	if proj == nil {
		return "", 0
	}
	var paths []string
	for p := range proj.Files {
		if IsDebuggableFile(p) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	if len(paths) > 0 {
		return paths[0], 1
	}
	return "", 0
}

// DebugStep advances the active debug session by delta lines within the real file.
func (s *AppState) DebugStep(delta int, actionName string) {
	ds := s.ActiveDebugSession()
	if ds != nil {
		if !ds.Paused || ds.File == "" || !IsDebuggableFile(ds.File) {
			s.Toast("info", i18n.L("当前未暂停在代码断点处", "Debugger is not paused at a source breakpoint"))
			return
		}
		maxLine := 9999
		proj := s.ProjectByID(ds.ProjectID)
		if proj == nil {
			proj = s.ActiveProject()
		}
		if proj != nil && ds.File != "" {
			if content, ok := proj.ReadFile(ds.File); ok {
				maxLine = max(1, strings.Count(content, "\n")+1)
			}
		}
		next := ds.Line + delta
		if next < 1 {
			next = 1
		}
		if next > maxLine {
			next = maxLine
		}
		ds.Line = next
		ds.Paused = true
		if len(ds.Frames) > 0 {
			ds.Frames[0].Line = next
			if proj != nil {
				if content, ok := proj.ReadFile(ds.File); ok {
					if fn := enclosingFuncName(content, next); fn != "" {
						ds.Frames[0].Func = fn
					}
				}
			}
		}
		for i := range ds.Vars {
			if ds.Vars[i].Name == "location" {
				ds.Vars[i].Value = fmt.Sprintf("%s:%d", ds.File, next)
				ds.Vars[i].Changed = true
			}
		}
		ds.Console = append(ds.Console, TermLine{
			Kind: "dim",
			Text: fmt.Sprintf("[%s] %s → %s:%d", ds.Engine, actionName, filepath.Base(ds.File), next),
		})
		s.syncActiveDebugFields(ds)
		if ds.File != "" {
			s.OpenFileInProject(ds.ProjectID, ds.File, next)
		}
		return
	}
	// Seeded fallback when no DebugSession wrapper exists yet
	next := s.DebugLine + delta
	if next < 1 {
		next = 1
	}
	s.DebugLine = next
	s.DebugPaused = true
	if len(s.DebugFrames) > 0 {
		s.DebugFrames[0].Line = next
	}
}

// DebugResume resumes a paused debug session (jumping to the next breakpoint or running the process).
func (s *AppState) DebugResume() {
	ds := s.ActiveDebugSession()
	if ds == nil {
		s.DebugPaused = false
		s.Toast("ok", i18n.L("继续执行至下一个断点", "Resumed program"))
		return
	}
	bps := s.BreakpointsForProject(ds.ProjectID)
	if !s.DebugMuted {
		for _, bp := range bps {
			if bp.File != ds.File || bp.Line > ds.Line {
				ds.File = bp.File
				ds.Line = bp.Line
				ds.Paused = true
				var rc runcfg.RunConfig
				rc.Type = ds.ConfigType
				rc.Name = ds.ConfigName
				for i := range s.RunConfigs {
					if s.RunConfigs[i].ID == ds.ConfigID {
						rc = s.RunConfigs[i]
						break
					}
				}
				ds.Frames = buildProjectDebugFrames(s, &rc, ds.ProjectID, bp.File, bp.Line)
				ds.SelFrame = 0
				ds.Vars = buildProjectDebugVars(&rc, ds.WorkDir, bp.File, bp.Line, len(bps))
				ds.Console = append(ds.Console, TermLine{
					Kind: "warn",
					Text: fmt.Sprintf("[%s] Hit next breakpoint %s:%d", ds.Engine, bp.File, bp.Line),
				})
				s.syncActiveDebugFields(ds)
				s.OpenFileInProject(ds.ProjectID, bp.File, bp.Line)
				return
			}
		}
	}
	ds.Paused = false
	ds.Frames = nil
	ds.Vars = nil
	ds.File = ""
	ds.Line = 0
	s.syncActiveDebugFields(ds)
	// Execute target to completion if it wasn't launched yet
	for i := range s.RunConfigs {
		if s.RunConfigs[i].ID == ds.ConfigID {
			rc := runcfg.Clone(s.RunConfigs[i])
			if !ds.HasExit && ds.Cancel == nil && rc.Type != "remote" {
				port := 0
				if runcfg.IsJavaFamily(rc) {
					port = runcfg.AllocateDebugPort(5005)
				}
				if argv, extraEnv, err := runcfg.ResolveExecution(rc, ds.WorkDir, true, port); err == nil {
					if runcfg.IsJavaFamily(rc) {
						if jdk, _ := runcfg.SelectJDKForConfig(rc, ds.WorkDir); jdk.Home != "" {
							extraEnv["JAVA_HOME"] = jdk.Home
						}
					}
					s.launchDebugProcess(ds, rc, argv, ds.WorkDir, extraEnv, runcfg.ShouldUseDirectJavaLaunch(rc, ds.WorkDir), port)
					return
				}
			}
		}
	}
	s.Toast("ok", i18n.L("程序已恢复运行", "Program resumed"))
}

// DebugStop stops the active debug session cleanly.
func (s *AppState) DebugStop() {
	if ds := s.ActiveDebugSession(); ds != nil {
		if ds.Cancel != nil {
			ds.Cancel()
			ds.Cancel = nil
		}
		ds.Active = false
		ds.Running = false
		ds.Paused = false
		ds.HasExit = true
		ds.ExitCode = 130
		ds.Frames = nil
		ds.Vars = nil
		ds.File = ""
		ds.Line = 0
		ds.Console = append(ds.Console, TermLine{Kind: "warn", Text: "Disconnected from target VM / debugger"})
		s.syncActiveDebugFields(ds)
		return
	}
	s.DebugActive = false
	s.DebugPaused = false
	s.DebugFrames = nil
	s.DebugVars = nil
}

// CloseDebugSession closes and removes a debug session tab.
func (s *AppState) CloseDebugSession(id string) {
	var kept []*DebugSession
	for _, ds := range s.DebugSessions {
		if ds.ID == id {
			if ds.Cancel != nil {
				ds.Cancel()
				ds.Cancel = nil
			}
			continue
		}
		kept = append(kept, ds)
	}
	s.DebugSessions = kept
	if s.DebugActiveID == id {
		s.DebugActiveID = ""
		if scoped := s.ProjectDebugSessions(s.ProjectID); len(scoped) > 0 {
			next := scoped[len(scoped)-1]
			s.DebugActiveID = next.ID
			s.syncActiveDebugFields(next)
		} else {
			s.syncActiveDebugFields(nil)
		}
	}
}

// StopActiveProjectRunAndDebug terminates Run and Debug sessions belonging ONLY to the active project
// so stopping a process in Project B never accidentally kills a background server in Project A.
func (s *AppState) StopActiveProjectRunAndDebug() {
	stopped := 0
	for _, rs := range s.ProjectRunSessions(s.ProjectID) {
		if rs.Running {
			s.StopRunSession(rs.ID)
			stopped++
		}
	}
	for _, ds := range s.ProjectDebugSessions(s.ProjectID) {
		if ds.Active || ds.Running || ds.Paused {
			if ds.Cancel != nil {
				ds.Cancel()
				ds.Cancel = nil
			}
			ds.Active = false
			ds.Running = false
			ds.Paused = false
			ds.HasExit = true
			ds.Frames = nil
			ds.Vars = nil
			ds.File = ""
			ds.Line = 0
			stopped++
		}
	}
	if s.DebugActive {
		s.syncActiveDebugFields(s.ActiveDebugSession())
		if s.DebugActive {
			s.DebugActive = false
			s.DebugPaused = false
			s.DebugFrames = nil
			s.DebugVars = nil
		}
		stopped++
	}
	s.RunningProc = s.HasRunningRunSessionInProject(s.ProjectID)
	if stopped > 0 {
		s.Toast("info", i18n.L("已停止当前项目的运行/调试进程", "Stopped active project run/debug process"))
	}
}

// StopAllRunAndDebug terminates every active Run and Debug session across all projects.
func (s *AppState) StopAllRunAndDebug() {
	stopped := 0
	for _, rs := range s.RunSessions {
		if rs.Running {
			s.StopRunSession(rs.ID)
			stopped++
		}
	}
	for _, ds := range s.DebugSessions {
		if ds.Active || ds.Running || ds.Paused {
			if ds.Cancel != nil {
				ds.Cancel()
				ds.Cancel = nil
			}
			ds.Active = false
			ds.Running = false
			ds.Paused = false
			ds.HasExit = true
			ds.Frames = nil
			ds.Vars = nil
			ds.File = ""
			ds.Line = 0
			stopped++
		}
	}
	if s.DebugActive {
		s.DebugActive = false
		s.DebugPaused = false
		s.DebugFrames = nil
		s.DebugVars = nil
		stopped++
	}
	s.RunningProc = false
	if stopped > 0 {
		s.Toast("info", i18n.L("已停止运行/调试进程", "Stopped running/debugging process"))
	}
}

// SelectDebugSession switches the active Debug tab and syncs its frames/vars/console fields.
func (s *AppState) SelectDebugSession(id string) {
	s.DebugActiveID = id
	for _, ds := range s.DebugSessions {
		if ds.ID == id {
			if ds.ProjectID != "" {
				if s.DebugActiveByProj == nil {
					s.DebugActiveByProj = map[string]string{}
				}
				s.DebugActiveByProj[ds.ProjectID] = id
			}
			s.syncActiveDebugFields(ds)
			return
		}
	}
}

func (s *AppState) syncActiveDebugFields(ds *DebugSession) {
	if ds == nil {
		s.DebugActive = false
		s.DebugPaused = false
		s.DebugFile = ""
		s.DebugLine = 0
		s.DebugFrames = nil
		s.DebugSelFrame = 0
		s.DebugVars = nil
		s.DebugConsole = nil
		return
	}
	s.DebugActive = ds.Active
	s.DebugPaused = ds.Paused
	s.DebugFile = ds.File
	s.DebugLine = ds.Line
	s.DebugEngine = ds.Engine
	s.DebugFrames = ds.Frames
	s.DebugSelFrame = ds.SelFrame
	s.DebugVars = ds.Vars
	var flat []string
	for _, ln := range ds.Console {
		flat = append(flat, ln.Text)
	}
	s.DebugConsole = flat
}

// SourceLineAt returns the 1-based line text for relPath in the active project.
func (s *AppState) SourceLineAt(relPath string, line int) string {
	return s.SourceLineInProject(s.ProjectID, relPath, line)
}

// SourceLineInProject returns the 1-based line text for relPath in projectID.
func (s *AppState) SourceLineInProject(projectID, relPath string, line int) string {
	proj := s.ProjectByID(projectID)
	if proj == nil {
		proj = s.ActiveProject()
	}
	if proj == nil || relPath == "" || line < 1 {
		return ""
	}
	content, ok := proj.ReadFile(relPath)
	if !ok {
		return ""
	}
	lines := strings.Split(content, "\n")
	if line > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}

func buildProjectDebugFrames(s *AppState, rc *runcfg.RunConfig, projectID, file string, line int) []DebugFrame {
	if file == "" || !IsDebuggableFile(file) {
		return nil
	}
	fnName := filepath.Base(file)
	proj := s.ProjectByID(projectID)
	if proj == nil {
		proj = s.ActiveProject()
	}
	if proj != nil {
		if content, ok := proj.ReadFile(file); ok {
			if fn := enclosingFuncName(content, line); fn != "" {
				fnName = fn
			}
		}
	}
	frames := []DebugFrame{{Func: fnName, File: file, Line: max(1, line)}}
	switch rc.Type {
	case "gobuild", "gotest":
		frames = append(frames,
			DebugFrame{Func: "runtime.main", File: "runtime/proc.go", Line: 272, Lib: true},
			DebugFrame{Func: "runtime.goexit", File: "runtime/asm_arm64.s", Line: 1223, Lib: true},
		)
	case "node", "vitest", "npm":
		frames = append(frames,
			DebugFrame{Func: "Module._compile", File: "node:internal/modules/cjs/loader", Line: 1469, Lib: true},
		)
	case "python", "pytest":
		frames = append(frames,
			DebugFrame{Func: "<module>", File: "runpy.py", Line: 88, Lib: true},
		)
	case "java", "maven", "junit", "gradle":
		frames = append(frames,
			DebugFrame{Func: "Thread.run", File: "java.base/java.lang.Thread", Line: 1583, Lib: true},
		)
	}
	return frames
}

func buildProjectDebugVars(rc *runcfg.RunConfig, workDir, file string, line, bpCount int) []DebugVar {
	cmdStr := runcfg.Preview(*rc)
	var envChildren []DebugVar
	for _, ev := range rc.Env {
		val := ev.Value
		if ev.Secret {
			val = "•••••••• (Keychain)"
		}
		envChildren = append(envChildren, DebugVar{Name: ev.Name, Type: "string", Value: fmt.Sprintf("%q", val)})
	}
	vars := []DebugVar{
		{Name: "config", Type: rc.Type, Value: fmt.Sprintf("%q", rc.Name), Expanded: true, Children: []DebugVar{
			{Name: "command", Type: "string", Value: fmt.Sprintf("%q", cmdStr)},
			{Name: "workDir", Type: "string", Value: fmt.Sprintf("%q", ShortTermPath(workDir))},
			{Name: "target", Type: "string", Value: fmt.Sprintf("%q", rc.Target)},
		}},
		{Name: "breakpoints", Type: "int", Value: fmt.Sprint(bpCount)},
	}
	if file != "" {
		vars = append(vars, DebugVar{Name: "location", Type: "frame", Value: fmt.Sprintf("%s:%d", file, line), Changed: true})
	}
	if len(envChildren) > 0 {
		vars = append(vars, DebugVar{Name: "env", Type: fmt.Sprintf("map[%d]", len(envChildren)), Value: fmt.Sprintf("{%d vars}", len(envChildren)), Children: envChildren})
	}
	return vars
}

func enclosingFuncName(content string, targetLine int) string {
	lines := strings.Split(content, "\n")
	if targetLine > len(lines) {
		targetLine = len(lines)
	}
	for i := targetLine - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "func ") ||
			strings.HasPrefix(t, "def ") || strings.HasPrefix(t, "async def ") ||
			strings.HasPrefix(t, "function ") || strings.HasPrefix(t, "async function ") ||
			strings.HasPrefix(t, "fn ") || strings.HasPrefix(t, "pub fn ") || strings.HasPrefix(t, "async fn ") ||
			strings.HasPrefix(t, "fun ") {
			if idx := strings.IndexByte(t, '('); idx > 0 {
				return strings.TrimSpace(t[:idx])
			}
		}
		if (strings.HasPrefix(t, "public ") || strings.HasPrefix(t, "private ") || strings.HasPrefix(t, "protected ") || strings.HasPrefix(t, "static ")) &&
			strings.Contains(t, "(") && !strings.Contains(t, ";") {
			if idx := strings.IndexByte(t, '('); idx > 0 {
				fields := strings.Fields(t[:idx])
				if len(fields) > 0 {
					return fields[len(fields)-1] + "()"
				}
			}
		}
	}
	return ""
}

// EnsureRunnableConfig creates (or reuses an existing matching) RunConfig for an editor gutter
// RunnableEntry, registers it into s.RunConfigs for the active project, and selects it as ActiveRunID.
func (s *AppState) EnsureRunnableConfig(entry runcfg.RunnableEntry) (runcfg.RunConfig, bool) {
	projID := s.ProjectID
	projDir := s.DefaultTerminalDir()
	if pr := s.ActiveProject(); pr != nil {
		projID = pr.ID
		if pr.Path != "" {
			projDir = pr.Path
		}
	}
	if entry.BuildConfig == nil {
		return runcfg.RunConfig{}, false
	}
	rc := entry.BuildConfig(projID, projDir)
	wantPreview := runcfg.Preview(rc)
	for i := range s.RunConfigs {
		ex := s.RunConfigs[i]
		if ex.Project == projID && (ex.ID == rc.ID || (ex.Type == rc.Type && runcfg.Preview(ex) == wantPreview)) {
			s.ActiveRunID = ex.ID
			return runcfg.Clone(ex), false
		}
	}
	s.RunConfigs = append(s.RunConfigs, rc)
	s.ActiveRunID = rc.ID
	return runcfg.Clone(rc), true
}

// RunOrDebugEntry executes a runnable method from the editor gutter and automatically saves
// its RunConfig into the project's Run Configurations list (IDEA/GoLand gutter behavior).
func (s *AppState) RunOrDebugEntry(entry runcfg.RunnableEntry, debug bool) {
	if debug && (s.Layout.IDEDisabled || !s.Layout.IsToolEnabled(dock.ToolDebug)) {
		return
	}
	if !debug && (s.Layout.IDEDisabled || !s.Layout.IsToolEnabled(dock.ToolRun)) {
		return
	}
	rc, created := s.EnsureRunnableConfig(entry)
	if rc.ID == "" {
		return
	}
	if created {
		s.Toast("ok", fmt.Sprintf(i18n.L("已自动添加运行配置「%s」", "Auto-saved run configuration %q"), rc.Name))
	}
	if debug {
		s.StartDebugConfig(&rc)
	} else {
		s.StartRunConfig(&rc)
	}
}

// EditRunnableEntryConfig ensures a RunConfig exists for entry and opens the Edit Configurations dialog on it.
func (s *AppState) EditRunnableEntryConfig(entry runcfg.RunnableEntry) {
	rc, _ := s.EnsureRunnableConfig(entry)
	s.OpenRunConfigDialog()
	if rc.ID != "" {
		s.RunCfgSelID = rc.ID
	}
}

func (s *AppState) resolveRunWorkDir(rc runcfg.RunConfig) string {
	base := ""
	if rc.Project != "" {
		if pr := s.ProjectByID(rc.Project); pr != nil && pr.Path != "" {
			base = pr.Path
		}
	}
	if base == "" {
		if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
			base = pr.Path
		}
	}
	if base == "" {
		base = s.DefaultTerminalDir()
	}
	if rc.Params != nil {
		if wd, ok := rc.Params["workDir"].(string); ok {
			wd = strings.TrimSpace(wd)
			if wd != "" && wd != "." {
				if filepath.IsAbs(wd) {
					return wd
				}
				return filepath.Join(base, wd)
			}
		}
	}
	if rc.Folder != "" && rc.Folder != "." {
		return filepath.Join(base, rc.Folder)
	}
	return base
}

// buildExecCommand resolves binaries across macOS login-shell PATH and JAVA_HOME (so java/mvn/npm/go/python
// work even when Omni is launched as a GUI app), runs in its own process group so Stop kills forked JVMs cleanly.
func buildExecCommand(ctx context.Context, argv []string, workDir string, env []string) *exec.Cmd {
	dirs := cliSearchDirs()
	javaHome := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "JAVA_HOME=") {
			javaHome = strings.TrimPrefix(kv, "JAVA_HOME=")
			break
		}
	}
	if javaHome != "" {
		dirs = append([]string{filepath.Join(javaHome, "bin")}, dirs...)
	}
	mergedPath := strings.Join(dirs, string(os.PathListSeparator))
	var cmd *exec.Cmd
	if len(argv) >= 3 && (argv[0] == "sh" || argv[0] == "/bin/sh") && argv[1] == "-c" {
		prefix := fmt.Sprintf("export PATH=%q:\"$PATH\"; ", mergedPath)
		if javaHome != "" {
			prefix = fmt.Sprintf("export JAVA_HOME=%q; %s", javaHome, prefix)
		}
		cmd = exec.CommandContext(ctx, "/bin/zsh", "-lc", prefix+argv[2])
	} else {
		bin := argv[0]
		if !filepath.IsAbs(bin) && !strings.HasPrefix(bin, "./") && !strings.HasPrefix(bin, "../") {
			if _, resolved := findCLIBinary([]string{bin}, dirs); resolved != "" {
				bin = resolved
			}
		}
		cmd = exec.CommandContext(ctx, bin, argv[1:]...)
	}
	if fi, serr := os.Stat(workDir); serr == nil && fi.IsDir() {
		cmd.Dir = workDir
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			time.AfterFunc(250*time.Millisecond, func() {
				if cmd.Process != nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
			})
		}
		return nil
	}
	cmd.WaitDelay = 400 * time.Millisecond
	return cmd
}

// scanLinesOrCR is a bufio.SplitFunc that flushes on either \n or standalone \r so live server/build
// progress output streams immediately into the Run/Debug/Terminal console.
func scanLinesOrCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			end := i
			if end > 0 && data[end-1] == '\r' {
				end--
			}
			return i + 1, data[:end], nil
		}
		if data[i] == '\r' {
			if i+1 < len(data) && data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			if i+1 < len(data) || atEOF {
				return i + 1, data[:i], nil
			}
			return 0, nil, nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func (s *AppState) buildRunEnv(rc runcfg.RunConfig) []string {
	return s.buildRunEnvWithExtras(rc, nil)
}

func (s *AppState) buildRunEnvWithExtras(rc runcfg.RunConfig, extras map[string]string) []string {
	var env []string
	if rc.IncludeSysEnv || len(rc.Env) == 0 {
		env = append(env, os.Environ()...)
	}
	dirs := cliSearchDirs()
	if jh := strings.TrimSpace(extras["JAVA_HOME"]); jh != "" {
		dirs = append([]string{filepath.Join(jh, "bin")}, dirs...)
	}
	mergedPath := strings.Join(dirs, string(os.PathListSeparator))
	env = replaceEnvKey(env, "PATH", mergedPath)
	env = replaceEnvKey(env, "PYTHONUNBUFFERED", "1")
	env = replaceEnvKey(env, "NO_COLOR", "1")
	env = replaceEnvKey(env, "FORCE_COLOR", "0")
	for k, v := range extras {
		if strings.TrimSpace(k) != "" && v != "" {
			env = replaceEnvKey(env, k, v)
		}
	}
	for _, ev := range rc.Env {
		if strings.TrimSpace(ev.Name) == "" {
			continue
		}
		val := ev.Value
		if ev.Secret && s.Vault != nil {
			if sec, err := s.Vault.Get("runcfg." + rc.ID + "." + ev.Name); err == nil {
				val = sec
			}
		}
		env = replaceEnvKey(env, ev.Name, val)
		if ev.Name == "JAVA_HOME" && val != "" {
			env = replaceEnvKey(env, "PATH", filepath.Join(val, "bin")+string(os.PathListSeparator)+mergedPath)
		}
	}
	return env
}

func classifyRunLine(line string, isErr bool) string {
	trimmed := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(trimmed, "--- PASS") || strings.HasPrefix(trimmed, "PASS") || strings.HasPrefix(trimmed, "ok  "):
		return "ok"
	case strings.HasPrefix(trimmed, "--- FAIL") || strings.HasPrefix(trimmed, "FAIL") || strings.Contains(trimmed, "ERROR") || isErr:
		return "err"
	case strings.HasPrefix(trimmed, "--- SKIP") || strings.Contains(trimmed, "WARN"):
		return "warn"
	case strings.HasPrefix(trimmed, "=== RUN"):
		return "dim"
	default:
		return ""
	}
}

func ingestGoTestLine(sess *RunSession, line, kind string) {
	if m := goTestRunRe.FindStringSubmatch(line); len(m) == 2 {
		sess.Tests = append(sess.Tests, TestCaseResult{
			Name:   m[1],
			Status: "running",
			Output: []TermLine{{Kind: "dim", Text: line}},
		})
		return
	}
	if m := goTestResRe.FindStringSubmatch(line); len(m) == 4 {
		st := strings.ToLower(m[1])
		name := m[2]
		secs, _ := strconv.ParseFloat(m[3], 64)
		ms := int64(secs * 1000)
		for i := len(sess.Tests) - 1; i >= 0; i-- {
			if sess.Tests[i].Name == name {
				sess.Tests[i].Status = st
				sess.Tests[i].DurationMs = ms
				sess.Tests[i].Output = append(sess.Tests[i].Output, TermLine{Kind: kind, Text: line})
				return
			}
		}
		sess.Tests = append(sess.Tests, TestCaseResult{
			Name: name, Status: st, DurationMs: ms, Output: []TermLine{{Kind: kind, Text: line}},
		})
		return
	}
	if len(sess.Tests) > 0 && sess.Tests[len(sess.Tests)-1].Status == "running" {
		sess.Tests[len(sess.Tests)-1].Output = append(sess.Tests[len(sess.Tests)-1].Output, TermLine{Kind: kind, Text: line})
	}
}
