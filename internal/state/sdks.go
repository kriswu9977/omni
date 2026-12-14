package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"omni/internal/i18n"
	"omni/internal/runcfg"
	"omni/internal/store"
)

func projectSDKsFilePath() string {
	return filepath.Join(store.HomeDir(), "project_sdks.json")
}

func customSDKsFilePath() string {
	return filepath.Join(store.HomeDir(), "custom_sdks.json")
}

// EnsureLocalSDKsDiscovered lazily discovers all local multi-version SDKs on the host once.
func (s *AppState) EnsureLocalSDKsDiscovered() {
	if len(s.DiscoveredSDKs) > 0 {
		return
	}
	projDir := ""
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked {
		projDir = pr.Path
	}
	s.DiscoveredSDKs = runcfg.DiscoverAllLocalSDKs(projDir)
}

// RefreshLocalSDKs rescans the host for all installed JDK / Go / Node / Python / Rust SDK versions.
func (s *AppState) RefreshLocalSDKs() {
	projDir := ""
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked {
		projDir = pr.Path
	}
	s.DiscoveredSDKs = runcfg.DiscoverAllLocalSDKs(projDir)
	s.DetectedLangsCache = map[string][]runcfg.DetectedProjectLang{}
	total := 0
	for _, list := range s.DiscoveredSDKs {
		total += len(list)
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已重新扫描本机 SDK：共发现 %d 个可用版本", "Rescanned local SDKs: found %d installed version(s)"), total))
}

// SDKOptionsForLang merges host-discovered SDKs, project-local venvs (for Python), and user custom SDKs.
func (s *AppState) SDKOptionsForLang(proj *Project, langID string) []runcfg.SDKOption {
	s.EnsureLocalSDKsDiscovered()
	seen := map[string]bool{}
	var out []runcfg.SDKOption
	add := func(o runcfg.SDKOption) {
		if o.ID == "" || seen[o.ID] {
			return
		}
		seen[o.ID] = true
		out = append(out, o)
	}
	// Project-local Python venv takes priority for that project
	if langID == "python" && proj != nil && proj.DiskBacked && proj.Path != "" {
		for _, venv := range []string{".venv", "venv"} {
			for _, bin := range []string{"python3", "python"} {
				cand := filepath.Join(proj.Path, venv, "bin", bin)
				if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
					add(runcfg.SDKOption{
						LangID: "python",
						ID:     cand,
						Label:  venv + " · Python (" + proj.Name + ")",
						Path:   cand,
						Source: "venv",
					})
					break
				}
			}
		}
	}
	for _, o := range s.CustomSDKs[langID] {
		add(o)
	}
	for _, o := range s.DiscoveredSDKs[langID] {
		add(o)
	}
	return out
}

// DetectedLanguagesForProject returns all languages detected in proj (including multi-module workspaces)
// PLUS any extra languages the user explicitly bound SDKs for on this project.
func (s *AppState) DetectedLanguagesForProject(proj *Project) []runcfg.DetectedProjectLang {
	if proj == nil {
		return nil
	}
	s.EnsureLocalSDKsDiscovered()
	if s.DetectedLangsCache == nil {
		s.DetectedLangsCache = map[string][]runcfg.DetectedProjectLang{}
	}
	base, ok := s.DetectedLangsCache[proj.ID]
	if !ok {
		projDir := ""
		if proj.DiskBacked {
			projDir = proj.Path
		}
		base = runcfg.DetectProjectLanguages(projDir, proj.Files, s.DiscoveredSDKs)
		s.DetectedLangsCache[proj.ID] = base
	}
	// Merge any explicitly bound extra language SDKs for this project
	seen := map[string]bool{}
	out := make([]runcfg.DetectedProjectLang, 0, len(base))
	for _, d := range base {
		seen[d.LangID] = true
		out = append(out, d)
	}
	if bound := s.ProjectSDKs[proj.ID]; len(bound) > 0 {
		for _, langID := range []string{"java", "go", "ts", "python", "rust"} {
			sdkID := bound[langID]
			if seen[langID] || sdkID == "" {
				continue
			}
			nm, title := runcfg.LangSDKMeta(langID)
			out = append(out, runcfg.DetectedProjectLang{
				LangID:      langID,
				Name:        nm,
				SDKTitle:    title,
				Marker:      i18n.L("手动绑定", "Manually bound"),
				PreferredID: sdkID,
			})
			seen[langID] = true
		}
	}
	return out
}

// SelectedProjectSDK returns the effective SDK path for (proj, langID):
// explicit project-level selection first, then project-requirement auto-matched SDK, then first host SDK.
func (s *AppState) SelectedProjectSDK(proj *Project, langID string) string {
	if proj != nil {
		if m := s.ProjectSDKs[proj.ID]; m != nil {
			if v := strings.TrimSpace(m[langID]); v != "" {
				return v
			}
		}
		for _, d := range s.DetectedLanguagesForProject(proj) {
			if d.LangID == langID && d.PreferredID != "" {
				return d.PreferredID
			}
		}
	}
	opts := s.SDKOptionsForLang(proj, langID)
	if len(opts) > 0 {
		return opts[0].ID
	}
	return ""
}

// SelectedProjectSDKLabel returns the concise human label of the bound SDK for (proj, langID).
func (s *AppState) SelectedProjectSDKLabel(proj *Project, langID string) string {
	sel := s.SelectedProjectSDK(proj, langID)
	if sel == "" {
		return ""
	}
	for _, o := range s.SDKOptionsForLang(proj, langID) {
		if o.ID == sel {
			return o.Label
		}
	}
	return filepath.Base(sel)
}

// SetProjectSDK sets a project-level SDK choice for one specific language and persists it
// to both `<project>/.omni/settings.json` (when disk-backed) and `~/.omni/project_sdks.json`.
func (s *AppState) SetProjectSDK(proj *Project, langID, sdkPath string) {
	if proj == nil || langID == "" {
		return
	}
	if s.ProjectSDKs == nil {
		s.ProjectSDKs = map[string]map[string]string{}
	}
	if s.ProjectSDKs[proj.ID] == nil {
		s.ProjectSDKs[proj.ID] = map[string]string{}
	}
	if strings.TrimSpace(sdkPath) == "" {
		delete(s.ProjectSDKs[proj.ID], langID)
	} else {
		s.ProjectSDKs[proj.ID][langID] = strings.TrimSpace(sdkPath)
	}
	// Keep legacy single-string field updated for primary lang compatibility
	if s.LangSDKByProj == nil {
		s.LangSDKByProj = map[string]string{}
	}
	s.LangSDKByProj[proj.ID] = s.SelectedProjectSDKLabel(proj, langID)

	s.SaveProjectSDKs(proj)
}

// RemoveProjectLangSDK unbinds a manually-added language SDK from a project.
func (s *AppState) RemoveProjectLangSDK(proj *Project, langID string) {
	if proj == nil || s.ProjectSDKs == nil || s.ProjectSDKs[proj.ID] == nil {
		return
	}
	delete(s.ProjectSDKs[proj.ID], langID)
	s.SaveProjectSDKs(proj)
}

// AddCustomSDK validates a user-picked local SDK directory/binary, saves it globally,
// and immediately assigns it to (proj, langID).
func (s *AppState) AddCustomSDK(proj *Project, langID, dirPath string) (runcfg.SDKOption, error) {
	opt, err := runcfg.InspectCustomSDK(langID, dirPath)
	if err != nil {
		s.Toast("err", err.Error())
		return runcfg.SDKOption{}, err
	}
	if s.CustomSDKs == nil {
		s.CustomSDKs = map[string][]runcfg.SDKOption{}
	}
	exists := false
	for i, existing := range s.CustomSDKs[langID] {
		if existing.ID == opt.ID {
			s.CustomSDKs[langID][i] = opt
			exists = true
			break
		}
	}
	if !exists {
		s.CustomSDKs[langID] = append([]runcfg.SDKOption{opt}, s.CustomSDKs[langID]...)
	}
	_ = store.WriteJSONAtomic(customSDKsFilePath(), s.CustomSDKs)
	if proj != nil {
		s.SetProjectSDK(proj, langID, opt.ID)
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已添加并切换为 %s", "Added and selected %s"), opt.Label))
	return opt, nil
}

type projectSDKFile struct {
	SDKs map[string]string `json:"sdks"`
}

// SaveProjectSDKs persists per-project per-language SDK choices to `<project>/.omni/settings.json`
// and `~/.omni/project_sdks.json` (keyed by project path).
func (s *AppState) SaveProjectSDKs(proj *Project) {
	if proj == nil {
		return
	}
	sdkMap := s.ProjectSDKs[proj.ID]
	if proj.DiskBacked && proj.Path != "" {
		// Merge into <project>/.omni/settings.json without clobbering other project settings
		projSettingsPath := filepath.Join(proj.Path, ".omni", "settings.json")
		rawObj := map[string]any{}
		_ = store.ReadJSON(projSettingsPath, &rawObj)
		if rawObj == nil {
			rawObj = map[string]any{}
		}
		rawObj["sdks"] = sdkMap
		_ = store.WriteJSONAtomic(projSettingsPath, rawObj)
	}

	// Also persist global project-path -> lang -> sdk map in ~/.omni/project_sdks.json
	globalMap := map[string]map[string]string{}
	_ = store.ReadJSON(projectSDKsFilePath(), &globalMap)
	if globalMap == nil {
		globalMap = map[string]map[string]string{}
	}
	key := proj.Path
	if key == "" {
		key = proj.ID
	}
	if len(sdkMap) == 0 {
		delete(globalMap, key)
	} else {
		cp := make(map[string]string, len(sdkMap))
		for k, v := range sdkMap {
			cp[k] = v
		}
		globalMap[key] = cp
	}
	_ = store.WriteJSONAtomic(projectSDKsFilePath(), globalMap)
}

// LoadProjectSDKsFor loads persisted per-language SDK selections for a single project (called on OpenLocalProject).
func (s *AppState) LoadProjectSDKsFor(proj *Project) {
	if proj == nil {
		return
	}
	if s.ProjectSDKs == nil {
		s.ProjectSDKs = map[string]map[string]string{}
	}
	loaded := map[string]string{}
	// 1. Global fallback ~/.omni/project_sdks.json
	globalMap := map[string]map[string]string{}
	if err := store.ReadJSON(projectSDKsFilePath(), &globalMap); err == nil {
		key := proj.Path
		if key == "" {
			key = proj.ID
		}
		for k, v := range globalMap[key] {
			if strings.TrimSpace(v) != "" {
				loaded[k] = v
			}
		}
	}
	// 2. Project-local <project>/.omni/settings.json takes highest precedence!
	if proj.DiskBacked && proj.Path != "" {
		var pf projectSDKFile
		if err := store.ReadJSON(filepath.Join(proj.Path, ".omni", "settings.json"), &pf); err == nil {
			for k, v := range pf.SDKs {
				if strings.TrimSpace(v) != "" {
					loaded[k] = v
				}
			}
		}
	}
	if len(loaded) > 0 {
		s.ProjectSDKs[proj.ID] = loaded
	}
}

// LoadAllPersistedSDKs loads user custom SDKs and restores per-project SDK bindings for all open projects.
func (s *AppState) LoadAllPersistedSDKs() {
	var custom map[string][]runcfg.SDKOption
	if err := store.ReadJSON(customSDKsFilePath(), &custom); err == nil && len(custom) > 0 {
		s.CustomSDKs = custom
	}
	for _, pr := range s.Projects {
		s.LoadProjectSDKsFor(pr)
	}
}

// applyProjectJavaSDK clones rc with Params["jdk"] populated from the project's bound Java SDK
// whenever the run config itself has no explicit "jdk" override.
func (s *AppState) applyProjectJavaSDK(proj *Project, rc *runcfg.RunConfig) *runcfg.RunConfig {
	if proj == nil || rc == nil {
		return rc
	}
	if rc.Params != nil {
		if raw, ok := rc.Params["jdk"].(string); ok && strings.TrimSpace(raw) != "" {
			return rc
		}
	}
	selJDK := strings.TrimSpace(s.ProjectSDKs[proj.ID]["java"])
	if selJDK == "" {
		return rc
	}
	rcCopy := *rc
	paramsCopy := make(map[string]any, len(rc.Params)+1)
	for k, v := range rc.Params {
		paramsCopy[k] = v
	}
	paramsCopy["jdk"] = selJDK
	rcCopy.Params = paramsCopy
	return &rcCopy
}
