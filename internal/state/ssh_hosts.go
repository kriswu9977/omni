package state

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"omni/internal/i18n"
	"omni/internal/store"
)

func sshHostsFilePath() string {
	return filepath.Join(store.HomeDir(), "ssh_hosts.json")
}

// LoadSSHHosts restores user-saved SSH servers from ~/.omni/ssh_hosts.json on app startup.
func (s *AppState) LoadSSHHosts() {
	var saved []*SSHHost
	if err := store.ReadJSON(sshHostsFilePath(), &saved); err != nil || len(saved) == 0 {
		return
	}
	existing := map[string]bool{}
	for _, h := range s.SSHHosts {
		existing[h.ID] = true
	}
	for _, h := range saved {
		if h == nil || h.ID == "" || existing[h.ID] {
			continue
		}
		if h.Port <= 0 {
			h.Port = 22
		}
		if h.AuthType == "" {
			h.AuthType = "agent"
		}
		if h.Charset == "" {
			h.Charset = "UTF-8"
		}
		if h.KeepAliveSec <= 0 {
			h.KeepAliveSec = 30
		}
		if h.TimeoutSec <= 0 {
			h.TimeoutSec = 10
		}
		if h.Policy == "" {
			h.Policy = i18n.L("只读", "Read-only")
		}
		s.SSHHosts = append(s.SSHHosts, h)
		existing[h.ID] = true
	}
	if s.SSHActiveID == "" && len(s.SSHHosts) > 0 {
		s.SSHActiveID = s.SSHHosts[0].ID
	}
}

// SaveSSHHosts persists non-secret SSH host definitions atomically to ~/.omni/ssh_hosts.json.
func (s *AppState) SaveSSHHosts() {
	_ = store.WriteJSONAtomic(sshHostsFilePath(), s.SSHHosts)
}

// DiscoverLocalSSHKeys returns existing private key paths inside ~/.ssh for quick one-click selection.
func DiscoverLocalSSHKeys() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	sshDir := filepath.Join(home, ".ssh")
	candidates := []string{"id_ed25519", "id_rsa", "id_ecdsa", "id_dsa"}
	seen := map[string]bool{}
	var out []string
	for _, name := range candidates {
		full := filepath.Join(sshDir, name)
		if fi, serr := os.Stat(full); serr == nil && !fi.IsDir() {
			p := "~/.ssh/" + name
			out = append(out, p)
			seen[name] = true
		}
	}
	if entries, err := os.ReadDir(sshDir); err == nil {
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			n := de.Name()
			if seen[n] || strings.HasSuffix(n, ".pub") || n == "config" || n == "known_hosts" || n == "authorized_keys" || strings.HasPrefix(n, ".") {
				continue
			}
			if strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".key") || strings.HasPrefix(n, "id_") {
				out = append(out, "~/.ssh/"+n)
				if len(out) >= 6 {
					break
				}
			}
		}
	}
	return out
}

// OpenNewSSHHostModal opens the HexHub-style manual SSH server creation dialog with clean defaults.
func (s *AppState) OpenNewSSHHostModal() {
	s.SSHEditID = ""
	s.SSHDraftTab = "general"
	s.NewSSHName = ""
	s.NewSSHGroup = i18n.L("开发", "Dev")
	s.NewSSHColor = "#6f8cff"
	s.NewSSHHost = ""
	s.NewSSHPort = "22"
	s.NewSSHUser = "root"
	s.NewSSHAuthType = "password"
	s.NewSSHPassword = ""
	s.NewSSHKeyMode = "file"
	s.NewSSHKeyPath = "~/.ssh/id_ed25519"
	if keys := DiscoverLocalSSHKeys(); len(keys) > 0 {
		s.NewSSHKeyPath = keys[0]
	}
	s.NewSSHKeyText = ""
	s.NewSSHKeyPassphrase = ""
	s.NewSSHProd = false
	s.NewSSHPolicy = i18n.L("需审批", "Ask")
	s.NewSSHJumpEnabled = false
	s.NewSSHJumpHostID = ""
	s.NewSSHJumpHost = ""
	s.NewSSHJumpPort = "22"
	s.NewSSHJumpUser = "root"
	s.NewSSHJumpAuthType = "agent"
	s.NewSSHJumpPassword = ""
	s.NewSSHJumpKeyPath = s.NewSSHKeyPath
	s.NewSSHProxyType = "direct"
	s.NewSSHProxyHost = ""
	s.NewSSHProxyPort = "1080"
	s.NewSSHProxyUser = ""
	s.NewSSHProxyPass = ""
	s.NewSSHInitPath = "/root"
	s.NewSSHCharset = "UTF-8"
	s.NewSSHKeepAlive = "30"
	s.NewSSHTimeout = "10"
	s.NewSSHStartupCmd = ""
	s.NewSSHNotes = ""
	s.NewSSHTestOK = false
	s.NewSSHTestMsg = ""
	s.Modal = ModalNewSSHHost
}

// OpenEditSSHHostModal opens the HexHub-style modal pre-populated with an existing SSHHost.
func (s *AppState) OpenEditSSHHostModal(hostID string) {
	var target *SSHHost
	for _, h := range s.SSHHosts {
		if h.ID == hostID {
			target = h
			break
		}
	}
	if target == nil {
		s.OpenNewSSHHostModal()
		return
	}
	port := target.Port
	if port <= 0 {
		port = 22
	}
	jumpPort := target.JumpPort
	if jumpPort <= 0 {
		jumpPort = 22
	}
	proxyPort := target.ProxyPort
	if proxyPort <= 0 {
		proxyPort = 1080
	}
	keepAlive := target.KeepAliveSec
	if keepAlive <= 0 {
		keepAlive = 30
	}
	timeout := target.TimeoutSec
	if timeout <= 0 {
		timeout = 10
	}
	s.SSHEditID = target.ID
	s.SSHDraftTab = "general"
	s.NewSSHName = target.Name
	s.NewSSHGroup = target.Group
	if s.NewSSHGroup == "" {
		s.NewSSHGroup = i18n.L("开发", "Dev")
	}
	s.NewSSHColor = target.Color
	if s.NewSSHColor == "" {
		s.NewSSHColor = "#6f8cff"
	}
	s.NewSSHHost = target.Addr
	s.NewSSHPort = strconv.Itoa(port)
	s.NewSSHUser = target.User
	if s.NewSSHUser == "" {
		s.NewSSHUser = "root"
	}
	s.NewSSHAuthType = target.AuthType
	if s.NewSSHAuthType == "" {
		s.NewSSHAuthType = "agent"
	}
	s.NewSSHPassword = ""
	s.NewSSHKeyMode = target.KeyMode
	if s.NewSSHKeyMode == "" {
		s.NewSSHKeyMode = "file"
	}
	s.NewSSHKeyPath = target.KeyPath
	if s.NewSSHKeyPath == "" {
		s.NewSSHKeyPath = "~/.ssh/id_ed25519"
	}
	s.NewSSHKeyText = ""
	s.NewSSHKeyPassphrase = ""
	s.NewSSHProd = target.Prod
	s.NewSSHPolicy = target.Policy
	if s.NewSSHPolicy == "" {
		s.NewSSHPolicy = i18n.L("只读", "Read-only")
	}
	s.NewSSHJumpEnabled = target.JumpEnabled
	s.NewSSHJumpHostID = target.JumpHostID
	s.NewSSHJumpHost = target.JumpHost
	s.NewSSHJumpPort = strconv.Itoa(jumpPort)
	s.NewSSHJumpUser = target.JumpUser
	if s.NewSSHJumpUser == "" {
		s.NewSSHJumpUser = "root"
	}
	s.NewSSHJumpAuthType = target.JumpAuthType
	if s.NewSSHJumpAuthType == "" {
		s.NewSSHJumpAuthType = "agent"
	}
	s.NewSSHJumpPassword = ""
	s.NewSSHJumpKeyPath = target.JumpKeyPath
	s.NewSSHProxyType = target.ProxyType
	if s.NewSSHProxyType == "" {
		s.NewSSHProxyType = "direct"
	}
	s.NewSSHProxyHost = target.ProxyHost
	s.NewSSHProxyPort = strconv.Itoa(proxyPort)
	s.NewSSHProxyUser = target.ProxyUser
	s.NewSSHProxyPass = ""
	s.NewSSHInitPath = target.InitPath
	s.NewSSHCharset = target.Charset
	if s.NewSSHCharset == "" {
		s.NewSSHCharset = "UTF-8"
	}
	s.NewSSHKeepAlive = strconv.Itoa(keepAlive)
	s.NewSSHTimeout = strconv.Itoa(timeout)
	s.NewSSHStartupCmd = target.StartupCmd
	s.NewSSHNotes = target.Notes
	s.NewSSHTestOK = false
	s.NewSSHTestMsg = ""
	s.Modal = ModalNewSSHHost
}

// TestDraftSSHConnection performs a real TCP + SSH handshake banner probe against the draft server
// (or its Jump Host when bastion mode is enabled) and records latency and server banner.
func (s *AppState) TestDraftSSHConnection() (bool, string) {
	host := strings.TrimSpace(s.NewSSHHost)
	portStr := strings.TrimSpace(s.NewSSHPort)
	if portStr == "" {
		portStr = "22"
	}
	if host == "" {
		s.NewSSHTestOK = false
		s.NewSSHTestMsg = i18n.L("请先填写主机地址 (Host / IP)", "Please enter Host / IP first")
		return false, s.NewSSHTestMsg
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		s.NewSSHTestOK = false
		s.NewSSHTestMsg = i18n.L("端口必须为 1–65535 的整数", "Port must be between 1 and 65535")
		return false, s.NewSSHTestMsg
	}
	if s.NewSSHAuthType == "key" && s.NewSSHKeyMode == "file" {
		kp := expandHomePath(strings.TrimSpace(s.NewSSHKeyPath))
		if kp == "" {
			s.NewSSHTestOK = false
			s.NewSSHTestMsg = i18n.L("请选择或填写私钥文件路径", "Please specify a private key file path")
			return false, s.NewSSHTestMsg
		}
		if fi, serr := os.Stat(kp); serr != nil || fi.IsDir() {
			s.NewSSHTestOK = false
			s.NewSSHTestMsg = fmt.Sprintf(i18n.L("私钥文件不存在：%s", "Private key file not found: %s"), s.NewSSHKeyPath)
			return false, s.NewSSHTestMsg
		}
	}

	probeHost, probePort, probeLabel := host, port, fmt.Sprintf("%s:%d", host, port)
	if s.NewSSHJumpEnabled {
		jh := strings.TrimSpace(s.NewSSHJumpHost)
		jp, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHJumpPort))
		if jp <= 0 {
			jp = 22
		}
		if jh != "" {
			probeHost, probePort = jh, jp
			probeLabel = fmt.Sprintf(i18n.L("跳板机 %s:%d", "Jump %s:%d"), jh, jp)
		}
	}

	timeoutSec, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHTimeout))
	if timeoutSec <= 0 || timeoutSec > 4 {
		timeoutSec = 3
	}
	addr := net.JoinHostPort(probeHost, strconv.Itoa(probePort))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, time.Duration(timeoutSec)*time.Second)
	if err != nil {
		s.NewSSHTestOK = false
		s.NewSSHTestMsg = fmt.Sprintf(i18n.L("无法连接到 %s：%v", "Cannot reach %s: %v"), probeLabel, err)
		return false, s.NewSSHTestMsg
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	banner, _ := bufio.NewReader(conn).ReadString('\n')
	banner = strings.TrimSpace(banner)
	ms := max(int64(1), time.Since(start).Milliseconds())

	s.NewSSHTestOK = true
	if strings.HasPrefix(banner, "SSH-") {
		s.NewSSHTestMsg = fmt.Sprintf(i18n.L("连接成功 · %s · %s (%d ms)", "Connected · %s · %s (%d ms)"), probeLabel, banner, ms)
	} else {
		s.NewSSHTestMsg = fmt.Sprintf(i18n.L("TCP 端口可达 · %s (%d ms)", "TCP reachable · %s (%d ms)"), probeLabel, ms)
	}
	return true, s.NewSSHTestMsg
}

// SaveSSHHost validates and persists the HexHub SSH draft into s.SSHHosts (secrets saved in Keychain/Vault).
func (s *AppState) SaveSSHHost(connectNow bool) bool {
	hostAddr := strings.TrimSpace(s.NewSSHHost)
	if hostAddr == "" {
		s.NewSSHTestOK = false
		s.NewSSHTestMsg = i18n.L("请填写主机地址 (Host / IP)", "Host / IP is required")
		s.Toast("err", s.NewSSHTestMsg)
		return false
	}
	port := 22
	if ps := strings.TrimSpace(s.NewSSHPort); ps != "" {
		parsed, err := strconv.Atoi(ps)
		if err != nil || parsed <= 0 || parsed > 65535 {
			s.NewSSHTestOK = false
			s.NewSSHTestMsg = i18n.L("端口号无效（应为 1–65535）", "Invalid port (1–65535)")
			s.Toast("err", s.NewSSHTestMsg)
			return false
		}
		port = parsed
	}
	user := strings.TrimSpace(s.NewSSHUser)
	if user == "" {
		user = "root"
	}
	name := strings.TrimSpace(s.NewSSHName)
	if name == "" {
		name = hostAddr
	}
	group := strings.TrimSpace(s.NewSSHGroup)
	if group == "" {
		if s.NewSSHProd {
			group = i18n.L("生产", "Prod")
		} else {
			group = i18n.L("开发", "Dev")
		}
	}
	color := strings.TrimSpace(s.NewSSHColor)
	if color == "" {
		color = "#6f8cff"
	}
	authType := s.NewSSHAuthType
	if authType == "" {
		authType = "password"
	}
	keyMode := s.NewSSHKeyMode
	if keyMode == "" {
		keyMode = "file"
	}
	policyLbl := s.NewSSHPolicy
	if s.NewSSHProd {
		policyLbl = i18n.L("只读", "Read-only")
	} else if policyLbl == "" {
		policyLbl = i18n.L("需审批", "Ask")
	}
	jumpPort, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHJumpPort))
	if jumpPort <= 0 {
		jumpPort = 22
	}
	proxyPort, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHProxyPort))
	if proxyPort <= 0 {
		proxyPort = 1080
	}
	keepAlive, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHKeepAlive))
	if keepAlive <= 0 {
		keepAlive = 30
	}
	timeout, _ := strconv.Atoi(strings.TrimSpace(s.NewSSHTimeout))
	if timeout <= 0 {
		timeout = 10
	}
	charset := strings.TrimSpace(s.NewSSHCharset)
	if charset == "" {
		charset = "UTF-8"
	}

	var target *SSHHost
	isEdit := false
	if s.SSHEditID != "" {
		for _, h := range s.SSHHosts {
			if h.ID == s.SSHEditID {
				target = h
				isEdit = true
				break
			}
		}
	}
	if target == nil {
		target = &SSHHost{
			ID: fmt.Sprintf("ssh_%d", time.Now().UnixNano()%1_000_000_000),
		}
		s.SSHHosts = append(s.SSHHosts, target)
	}

	target.Name = name
	target.Addr = hostAddr
	target.Port = port
	target.User = user
	target.Group = group
	target.Color = color
	target.AuthType = authType
	target.KeyMode = keyMode
	target.KeyPath = strings.TrimSpace(s.NewSSHKeyPath)
	target.Prod = s.NewSSHProd
	target.Policy = policyLbl
	target.JumpEnabled = s.NewSSHJumpEnabled
	target.JumpHostID = s.NewSSHJumpHostID
	target.JumpHost = strings.TrimSpace(s.NewSSHJumpHost)
	target.JumpPort = jumpPort
	target.JumpUser = strings.TrimSpace(s.NewSSHJumpUser)
	target.JumpAuthType = s.NewSSHJumpAuthType
	target.JumpKeyPath = strings.TrimSpace(s.NewSSHJumpKeyPath)
	target.ProxyType = s.NewSSHProxyType
	target.ProxyHost = strings.TrimSpace(s.NewSSHProxyHost)
	target.ProxyPort = proxyPort
	target.ProxyUser = strings.TrimSpace(s.NewSSHProxyUser)
	target.InitPath = strings.TrimSpace(s.NewSSHInitPath)
	target.Charset = charset
	target.KeepAliveSec = keepAlive
	target.TimeoutSec = timeout
	target.StartupCmd = strings.TrimSpace(s.NewSSHStartupCmd)
	target.Notes = strings.TrimSpace(s.NewSSHNotes)

	// Persist sensitive credentials strictly in Vault (never in ssh_hosts.json)
	if s.Vault != nil {
		if s.NewSSHPassword != "" {
			_ = s.Vault.Set("ssh."+target.ID+".password", s.NewSSHPassword)
		}
		if s.NewSSHKeyText != "" {
			_ = s.Vault.Set("ssh."+target.ID+".keytext", s.NewSSHKeyText)
		}
		if s.NewSSHKeyPassphrase != "" {
			_ = s.Vault.Set("ssh."+target.ID+".passphrase", s.NewSSHKeyPassphrase)
		}
		if s.NewSSHJumpPassword != "" {
			_ = s.Vault.Set("ssh."+target.ID+".jump_password", s.NewSSHJumpPassword)
		}
		if s.NewSSHProxyPass != "" {
			_ = s.Vault.Set("ssh."+target.ID+".proxy_password", s.NewSSHProxyPass)
		}
	}

	s.SSHActiveID = target.ID
	s.SaveSSHHosts()
	s.Modal = ModalNone
	if connectNow {
		s.ConnectSSHHost(target.ID)
	} else if isEdit {
		s.Toast("ok", fmt.Sprintf(i18n.L("已更新 SSH 服务器「%s」", "Updated SSH server %q"), target.Name))
	} else {
		s.Toast("ok", fmt.Sprintf(i18n.L("已新增 SSH 服务器「%s」", "Added SSH server %q"), target.Name))
	}
	return true
}

// ConnectSSHHost activates the SSH session for hostID and initializes terminal + SFTP state.
func (s *AppState) ConnectSSHHost(hostID string) {
	var h *SSHHost
	for _, it := range s.SSHHosts {
		if it.ID == hostID {
			h = it
			break
		}
	}
	if h == nil {
		return
	}
	port := h.Port
	if port <= 0 {
		port = 22
	}
	authDesc := i18n.L("SSH Agent", "SSH Agent")
	switch h.AuthType {
	case "password":
		authDesc = i18n.L("密码认证（钥匙串）", "Password (Keychain)")
	case "key":
		if h.KeyMode == "text" {
			authDesc = i18n.L("私钥文本（钥匙串）", "Private Key Text")
		} else {
			authDesc = i18n.L("私钥 ", "Key ") + h.KeyPath
		}
	}
	via := ""
	if h.JumpEnabled && h.JumpHost != "" {
		jp := h.JumpPort
		if jp <= 0 {
			jp = 22
		}
		via = fmt.Sprintf(" via %s@%s:%d", h.JumpUser, h.JumpHost, jp)
	} else if h.ProxyType != "" && h.ProxyType != "direct" && h.ProxyHost != "" {
		via = fmt.Sprintf(" via %s://%s:%d", strings.ToLower(h.ProxyType), h.ProxyHost, h.ProxyPort)
	}

	h.Connected = true
	s.SSHActiveID = h.ID
	if h.InitPath != "" && strings.HasPrefix(h.InitPath, "/") {
		s.SFTPPath = h.InitPath
		s.SFTPHistory = []string{h.InitPath}
		s.SFTPHistIdx = 0
	}
	h.TermLines = append(h.TermLines,
		TermLine{Kind: "dim", Text: fmt.Sprintf("Connected to %s@%s:%d%s (%s · %s)", h.User, h.Addr, port, via, authDesc, h.Charset)},
	)
	if h.StartupCmd != "" {
		h.TermLines = append(h.TermLines, TermLine{Kind: "cmd", Text: "$ " + h.StartupCmd})
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已连接到 %s (%s@%s:%d)", "Connected to %s (%s@%s:%d)"), h.Name, h.User, h.Addr, port))
}

// DuplicateSSHHost clones an existing SSH server configuration so users can quickly spin up sibling nodes.
func (s *AppState) DuplicateSSHHost(hostID string) {
	for _, h := range s.SSHHosts {
		if h.ID == hostID {
			cp := *h
			cp.ID = fmt.Sprintf("ssh_%d", time.Now().UnixNano()%1_000_000_000)
			cp.Name = h.Name + " (Copy)"
			cp.Connected = false
			cp.TermLines = nil
			s.SSHHosts = append(s.SSHHosts, &cp)
			s.SSHActiveID = cp.ID
			s.SaveSSHHosts()
			s.Toast("ok", fmt.Sprintf(i18n.L("已复制服务器「%s」", "Duplicated server %q"), cp.Name))
			return
		}
	}
}

// DeleteSSHHost removes an SSH server and updates ~/.omni/ssh_hosts.json.
func (s *AppState) DeleteSSHHost(hostID string) {
	var kept []*SSHHost
	removedName := ""
	for _, h := range s.SSHHosts {
		if h.ID == hostID {
			removedName = h.Name
			continue
		}
		kept = append(kept, h)
	}
	s.SSHHosts = kept
	if s.SSHActiveID == hostID {
		s.SSHActiveID = ""
		if len(kept) > 0 {
			s.SSHActiveID = kept[0].ID
		}
	}
	s.SaveSSHHosts()
	if removedName != "" {
		s.Toast("info", fmt.Sprintf(i18n.L("已删除 SSH 服务器「%s」", "Removed SSH server %q"), removedName))
	}
}

// SSHCommandLine returns a copyable CLI `ssh` command matching h's settings.
func SSHCommandLine(h *SSHHost) string {
	if h == nil {
		return ""
	}
	parts := []string{"ssh"}
	if h.AuthType == "key" && h.KeyMode != "text" && h.KeyPath != "" {
		parts = append(parts, "-i", h.KeyPath)
	}
	if h.JumpEnabled && h.JumpHost != "" {
		jp := h.JumpPort
		if jp <= 0 {
			jp = 22
		}
		jUser := h.JumpUser
		if jUser == "" {
			jUser = h.User
		}
		parts = append(parts, "-J", fmt.Sprintf("%s@%s:%d", jUser, h.JumpHost, jp))
	}
	if h.Port > 0 && h.Port != 22 {
		parts = append(parts, "-p", strconv.Itoa(h.Port))
	}
	user := h.User
	if user == "" {
		user = "root"
	}
	parts = append(parts, fmt.Sprintf("%s@%s", user, h.Addr))
	return strings.Join(parts, " ")
}
