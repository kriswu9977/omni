package state

import (
	"context"
	"fmt"
	"strings"
	"time"

	"omni/internal/computeruse"
	"omni/internal/i18n"
)

// EnsureComputerUse lazily initializes the Computer Use controller with safe defaults.
func (s *AppState) EnsureComputerUse() *computeruse.Controller {
	if s.ComputerUse == nil {
		s.ComputerUse = computeruse.NewController(nil, computeruse.DefaultConfig(), s.Policy)
		s.ComputerUse.OnStateChange = func() {
			s.dispatchAgentUI(func() {})
		}
	}
	if s.ComputerUseCLISynced == nil {
		s.ComputerUseCLISynced = map[string]bool{}
	}
	if s.ComputerUseCLIMsg == nil {
		s.ComputerUseCLIMsg = map[string]string{}
	}
	return s.ComputerUse
}

// LoadComputerUse loads ~/.omni/computer_use.json into the Controller and syncs Settings.
func (s *AppState) LoadComputerUse() {
	cfg := computeruse.LoadConfig()
	ctrl := s.EnsureComputerUse()
	ctrl.SetConfig(cfg)
	s.ComputerUseSessionOn = cfg.Enabled
	if s.Settings != nil {
		s.Settings.Set("computerUse.enabled", cfg.Enabled)
		s.Settings.Set("computerUse.requireApproval", cfg.RequireApprovalForAct)
	}
}

// SetComputerUseEnabled toggles Computer Use globally, persists ~/.omni/computer_use.json, and updates session state.
func (s *AppState) SetComputerUseEnabled(enabled bool) {
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()
	cfg.Enabled = enabled
	ctrl.SetConfig(cfg)
	s.ComputerUseSessionOn = enabled
	_ = computeruse.SaveConfig(cfg)
	if s.Settings != nil {
		if cur, ok := s.Settings.Get("computerUse.enabled").(bool); !ok || cur != enabled {
			s.Settings.Set("computerUse.enabled", enabled)
		}
	}
	if enabled {
		s.ProbeComputerUsePermissionsAsync(false)
	}
}

// SetComputerUseRequireApproval sets whether every desktop click/type/key forces manual confirmation even in Auto mode.
func (s *AppState) SetComputerUseRequireApproval(req bool) {
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()
	cfg.RequireApprovalForAct = req
	ctrl.SetConfig(cfg)
	_ = computeruse.SaveConfig(cfg)
	if s.Settings != nil {
		if cur, ok := s.Settings.Get("computerUse.requireApproval").(bool); !ok || cur != req {
			s.Settings.Set("computerUse.requireApproval", req)
		}
	}
}

// SetComputerUseMaxDim updates the screenshot scaling cap (960 / 1280 / 1600).
func (s *AppState) SetComputerUseMaxDim(dim int) {
	if dim < 640 || dim > 2560 {
		dim = 1280
	}
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()
	cfg.MaxImageDim = dim
	ctrl.SetConfig(cfg)
	_ = computeruse.SaveConfig(cfg)
}

// AddComputerUseBlockedApp adds a custom sensitive application name or Bundle ID to the blacklist.
func (s *AppState) AddComputerUseBlockedApp(rule string) {
	rule = strings.TrimSpace(rule)
	if rule == "" {
		return
	}
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()
	for _, existing := range cfg.BlockedApps {
		if strings.EqualFold(strings.TrimSpace(existing), rule) {
			return
		}
	}
	cfg.BlockedApps = append(cfg.BlockedApps, rule)
	ctrl.SetConfig(cfg)
	_ = computeruse.SaveConfig(cfg)
}

// RemoveComputerUseBlockedApp removes a user-added entry from the sensitive app blacklist.
func (s *AppState) RemoveComputerUseBlockedApp(rule string) {
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()
	out := make([]string, 0, len(cfg.BlockedApps))
	for _, existing := range cfg.BlockedApps {
		if strings.EqualFold(strings.TrimSpace(existing), strings.TrimSpace(rule)) {
			continue
		}
		out = append(out, existing)
	}
	cfg.BlockedApps = out
	ctrl.SetConfig(cfg)
	_ = computeruse.SaveConfig(cfg)
}

// ProbeComputerUsePermissionsAsync checks macOS TCC permissions and CLI MCP registration in the background.
func (s *AppState) ProbeComputerUsePermissionsAsync(prompt bool) {
	ctrl := s.EnsureComputerUse()
	if s.ComputerUseProbing {
		return
	}
	s.ComputerUseProbing = true
	s.Notify()

	// Snapshot CLI binary paths before spawning goroutine
	cliBins := map[string]string{}
	for _, pid := range []string{"antigravity", "claude"} {
		if pv := s.ProviderByID(pid); pv != nil {
			cliBins[pid] = provBinPath(pv)
		}
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		perms, err := ctrl.CheckPermissions(ctx, prompt)
		if err != nil && perms.Error == "" {
			perms.Error = err.Error()
		}
		synced := map[string]bool{}
		for pid, bin := range cliBins {
			if bin != "" {
				synced[pid] = computeruse.CheckCLIMCPRegistered(ctx, pid, bin)
			}
		}
		s.dispatchAgentUI(func() {
			s.ComputerUseProbing = false
			s.ComputerUsePerms = perms
			if s.ComputerUseCLISynced == nil {
				s.ComputerUseCLISynced = map[string]bool{}
			}
			for pid, ok := range synced {
				s.ComputerUseCLISynced[pid] = ok
			}
		})
	}()
}

// RunComputerUseTestScreenshotAsync captures a test desktop screenshot for Settings verification.
func (s *AppState) RunComputerUseTestScreenshotAsync() {
	ctrl := s.EnsureComputerUse()
	s.ComputerUseTestErr = ""
	s.ComputerUseTestMeta = i18n.L("正在截取桌面画面…", "Capturing desktop…")
	s.Notify()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := ctrl.Screenshot(ctx, "settings-test", ctrl.Config().MaxImageDim)
		s.dispatchAgentUI(func() {
			if err != nil {
				s.ComputerUseTestPNG = nil
				s.ComputerUseTestMeta = ""
				s.ComputerUseTestErr = err.Error()
				s.Toast("err", err.Error())
				return
			}
			s.ComputerUseTestPNG = res.PNG
			s.ComputerUseTestErr = ""
			s.ComputerUseTestMeta = fmt.Sprintf("%dx%d px · %s %.0f×%.0f · %s",
				res.Width, res.Height, i18n.L("逻辑坐标", "Logical"), res.LogicalWidth, res.LogicalHeight, res.AppName)
			s.ComputerUsePerms.ScreenRecording = true
			s.ComputerUsePerms.HelperReady = true
			s.Toast("ok", i18n.L("截屏验证成功", "Test screenshot succeeded"))
		})
	}()
}

// SyncComputerUseCLIMCPAsync registers or unregisters `omni mcp` in Antigravity (`agy`) or Claude Code (`claude`).
func (s *AppState) SyncComputerUseCLIMCPAsync(providerID string, enable bool) {
	pv := s.ProviderByID(providerID)
	bin := provBinPath(pv)
	if bin == "" && pv != nil {
		bin = findCLIBinaryPath(pv.Cmd, pv.AltCmds)
	}
	if s.ComputerUseCLIMsg == nil {
		s.ComputerUseCLIMsg = map[string]string{}
	}
	s.ComputerUseCLIMsg[providerID] = i18n.L("同步中…", "Syncing…")
	s.Notify()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res := computeruse.SyncCLIMCP(ctx, providerID, bin, enable)
		s.dispatchAgentUI(func() {
			if s.ComputerUseCLISynced == nil {
				s.ComputerUseCLISynced = map[string]bool{}
			}
			if s.ComputerUseCLIMsg == nil {
				s.ComputerUseCLIMsg = map[string]string{}
			}
			s.ComputerUseCLISynced[providerID] = res.Registered
			s.ComputerUseCLIMsg[providerID] = res.Message
			if res.Registered == enable && res.Installed {
				s.Toast("ok", res.Message)
			} else {
				s.Toast("warn", res.Message)
			}
		})
	}()
}

// EmergencyStopComputerUse immediately halts any active Computer Use operation and stops the active Agent turn.
func (s *AppState) EmergencyStopComputerUse() {
	if s.ComputerUse != nil {
		s.ComputerUse.EmergencyStop()
	}
	if th := s.ActiveThread(); th != nil && (th.Status == "running" || th.Status == "approval") {
		s.stopThreadLocked(th, false)
	}
	s.Toast("warn", i18n.L("已紧急接管桌面并停止 Agent 操控", "Emergency stop: reclaimed desktop control"))
	s.Notify()
}

// IsComputerUseActiveForTurn reports whether the active turn should receive Computer Use tools.
func (s *AppState) IsComputerUseActiveForTurn() bool {
	return s.ComputerUse != nil && s.ComputerUse.Config().Enabled && s.ComputerUseSessionOn
}
