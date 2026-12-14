/* ================= 设置（IDEA 的结构 + Codex 的样式） =================
   · 左侧：可搜索的分组树（Omni / Agent / 版本控制 / 编辑器 / 工具 / 数据）；搜索时只保留有匹配项的页面，并显示匹配数，右侧高亮命中的设置
   · 右侧：面包屑 + 「项目级」标记；Codex 式的分组卡片（标题 + 说明 + 右侧控件）
   · 底部：IDEA 式的「取消 / 应用 / 确定」，有未应用修改的页面在左侧标记；开关、主题、停靠位置等即时生效的设置不需要应用
   · 「在 settings.json 中编辑」：对应 Codex 的「打开 config.toml」 */
const SET_GROUPS = [['app', 'Omni'], ['agent', 'Agent'], ['vcs', '版本控制'], ['editor', '编辑器'], ['tools', '工具'], ['data', '数据与高级']];
// [id, 名称, 图标, 分组, 作用域（project = 项目级，保存在 .omni/settings.json）]
const SETTINGS_NAV = [
  ['general', '通用', 'settings', 'app'], ['appearance', '外观', 'palette', 'app'], ['layout', '窗口布局', 'layout-panel-left', 'app'], ['notify', '通知', 'bell', 'app'], ['keymap', '快捷键', 'keyboard', 'app'],
  ['models', '模型与接入', 'cpu', 'agent'], ['agent', '审批与沙箱', 'shield', 'agent'], ['personal', '个性化', 'user-round-pen', 'agent'], ['mcp', 'MCP 服务器', 'plug', 'agent'], ['usage', '用量与预算', 'gauge', 'agent'],
  ['git', 'Git', 'git-branch', 'vcs'], ['worktrees', 'Worktree', 'git-fork', 'vcs'], ['env', '环境', 'box', 'vcs', 'project'],
  ['editor', '常规', 'code-xml', 'editor'], ['font', '字体与配色', 'type', 'editor'], ['navigation', '代码导航', 'navigation', 'editor'], ['codestyle', '代码风格与保存', 'wand-sparkles', 'editor'],
  ['extensions', 'VS Code 扩展', 'puzzle', 'tools'], ['terminal', '终端', 'square-terminal', 'tools'], ['run', '运行与调试', 'bug-play', 'tools'], ['database', '数据库', 'database', 'tools'], ['http', 'HTTP 客户端', 'globe', 'tools'], ['ssh', 'SSH 与 SFTP', 'server', 'tools'],
  ['archived', '已归档线程', 'archive', 'data'], ['privacy', '数据与隐私', 'lock', 'data'], ['advanced', '高级设置', 'sliders-horizontal', 'data'],
];
const SETQ = { q: '', mod: new Set(), collapsed: new Set(), text: {}, raw: {} };
S.setPref = { dbJson: 'preview', sfDbl: 'preview', send: 'enter', detail: 'normal', density: 'normal', accent: '#6f8cff', notify: 'unfocused', branchPrefix: 'omni/', update: 'rebase', instr: '回复使用简体中文。改动前先说明计划；修改 Go 代码后运行 go vet 和相关单测。', commitInstr: '使用 Conventional Commits（feat / fix / chore …），标题不超过 72 个字符，正文说明原因。', prInstr: '说明背景、改动点、验证方式和风险；关联 Jira 单号。', envVars: [['GOFLAGS', '-mod=mod', false], ['DATABASE_URL', 'postgres://dev@localhost:5432/orders', false], ['SENTRY_DSN', '••••••••', true]] };

function openSettings(sec) {
  closeMenu(); closeOverlay('cheat');
  if (sec) S.setSec = sec === 'langs' || SETTINGS_NAV.some(n => n[0] === sec) ? sec : 'general';
  SETQ.q = ''; SETQ.mod.clear(); SETQ.text = {}; SETQ.raw = {};
  openOverlay('settings'); renderSettings();
}
const setNav = k => SETTINGS_NAV.find(n => n[0] === k) || SETTINGS_NAV[0];
function renderSettings() {
  $('#settingsOverlay').innerHTML = `<div class="settings">
    <nav class="set-nav">
      <div class="set-title">设置</div>
      <div class="input-ic sm set-search">${ic('search')}<input id="setSearch" data-input="setSearch" placeholder="搜索设置或设置 ID" spellcheck="false" value="${esc(SETQ.q)}"></div>
      <div class="set-filters" id="setFilters"></div>
      <div class="set-tree" id="setTree"></div>
    </nav>
    <div class="set-main">
      <div class="set-top" id="setTop"></div>
      <div class="set-content" id="setContent"></div>
      <div class="set-foot" id="setFoot"></div>
    </div></div>`;
  setChrome(); setShowPage(S.setSec);
}
function setChrome() {
  const n = setNav(S.setSec), g = SET_GROUPS.find(x => x[0] === n[3]), p = curProject();
  $('#setTree').innerHTML = setTreeHTML();
  requestAnimationFrame(() => $('#setTree .set-nav-i.active')?.scrollIntoView({ block: 'nearest' }));
  $('#setTop').innerHTML = `<span class="muted">${g[1]}</span>${ic('chevron-right', 'cr-sep')}<b>${n[1]}</b>${n[4] === 'project' ? `<span class="set-scope" data-tip="只对当前项目生效，保存在 .omni/settings.json，可以提交到仓库与团队共享">${ic('folder-git-2')}项目级 · ${esc(p.name)}</span>` : ''}<span class="sp"></span>${SETQ.mod.has(S.setSec) ? `<button class="btn xs ghost" data-act="setResetPage" data-tip="放弃这个页面未应用的修改">${ic('rotate-ccw')}重置</button>` : ''}<button class="icon-btn" data-act="setCancel" data-tip="关闭  Esc">${ic('x')}</button>`;
  $('#setFilters').innerHTML = [['@modified', '有改动', 'circle-dot'], ['@project', '项目级', 'folder-git-2']].map(([f, l, i]) => `<button class="${SETQ.q === f ? 'on' : ''}" data-act="setFilter" data-f="${f}" data-tip="${f === '@modified' ? '只看有未应用改动的设置' : '只看保存在项目 .omni/settings.json 中的设置'}">${ic(i)}${l}${f === '@modified' && SETQ.mod.size ? `<span class="st-hits">${SETQ.mod.size}</span>` : ''}</button>`).join('');
  $('#setFoot').innerHTML = `<button class="icon-btn" data-act="setMore" data-tip="导入 / 导出 / 恢复默认">${ic('ellipsis')}</button><button class="btn xs ghost" data-act="setJson">${ic('file-json')}在 settings.json 中编辑</button><span class="muted sm">应用级 ~/.omni/settings.json · 项目级 .omni/settings.json</span><span class="sp"></span>${SETQ.mod.size ? `<span class="set-dirty">${ic('circle-dot')}${SETQ.mod.size} 个页面有未应用的修改</span>` : ''}<button class="btn sm ghost" data-act="setCancel">取消</button><button class="btn sm" data-act="setApply" ${SETQ.mod.size ? '' : 'disabled'}>应用</button><button class="btn sm primary" data-act="setOk">确定</button>`;
  icons();
}
function setTreeHTML() {
  const q = SETQ.q, hits = q ? setHits(q) : null;
  const html = SET_GROUPS.map(([g, gl]) => {
    const items = SETTINGS_NAV.filter(n => n[3] === g && (!hits || hits[n[0]]));
    if (!items.length) return '';
    const open = !!q || !SETQ.collapsed.has(g);
    return `<div class="st-grp"><button class="st-gh" data-act="setGrp" data-g="${g}">${ic(open ? 'chevron-down' : 'chevron-right', 'st-chev')}<span>${gl}</span></button>${open ? items.map(([k, l, i, , scope]) => `<button class="set-nav-i ${k === S.setSec ? 'active' : ''} ${SETQ.mod.has(k) ? 'mod' : ''}" data-act="setSec" data-sec="${k}">${ic(i)}<span class="st-l">${l}</span>${scope === 'project' ? `<span class="st-proj" data-tip="项目级设置">${ic('folder-git-2')}</span>` : ''}${hits ? `<span class="st-hits">${hits[k]}</span>` : ''}${SETQ.mod.has(k) ? '<span class="st-mod" data-tip="有未应用的修改"></span>' : ''}</button>`).join('') : ''}</div>`;
  }).join('');
  return html || `<div class="st-empty">${q === '@modified' ? '没有未应用的改动' : `没有匹配「${esc(q)}」的设置`}${q.startsWith('@') ? '' : `<button class="btn xs" data-act="setAskAgent">${ic('sparkles')}让 Agent 帮我找或直接修改</button>`}</div>`;
}
const setPlain = html => html.replace(/<(script|style)[\s\S]*?<\/\1>/g, '').replace(/<[^>]+>/g, ' ').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&').replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/\s+/g, ' ').toLowerCase();
function setHits(q) { // 页面 → 命中次数（页面名称 + 页面中的文字 + 设置 ID）；@modified / @project 是筛选器
  q = q.toLowerCase(); const out = {};
  if (q === '@modified') { SETQ.mod.forEach(k => { out[k] = $(`#setContent .set-page[data-sec="${k}"]`)?.querySelectorAll('.set-row.dirty').length || 1; }); return out; }
  if (q === '@project') { for (const [k, , , , scope] of SETTINGS_NAV) { const n = scope === 'project' ? 1 : ((SETQ.raw[k] ??= (SET_RENDER[k] || (() => ''))()).match(/set-badge proj/g) || []).length; if (n) out[k] = n; } return out; }
  for (const [k, l] of SETTINGS_NAV) {
    const t = SETQ.text[k] ??= setPlain((SET_RENDER[k] || (() => ''))());
    const n = t.split(q).length - 1 + (l.toLowerCase().includes(q) ? 1 : 0);
    if (n) out[k] = n;
  }
  return out;
}
function setShowPage(sec, fresh) { // 每个页面渲染一次后保留在 DOM 中，切换页面时不丢失未应用的修改
  const c = $('#setContent'); if (!c) return;
  let pg = c.querySelector(`.set-page[data-sec="${sec}"]`);
  if (pg && fresh) { pg.remove(); pg = null; }
  if (!pg) { pg = frag(`<div class="set-page" data-sec="${sec}">${(SET_RENDER[sec] || (() => ''))()}</div>`); c.append(pg); icons(); setSnap(pg); }
  c.querySelectorAll('.set-page').forEach(x => { x.hidden = x !== pg; });
  setMark(pg);
}
function setMark(pg) { // 高亮搜索命中的文字，并滚动到第一处
  pg.querySelectorAll('mark.set-hit').forEach(m => m.replaceWith(m.textContent));
  pg.querySelectorAll('.hit').forEach(x => x.classList.remove('hit'));
  pg.normalize();
  const q = SETQ.q.toLowerCase(); if (!q) return;
  if (q.startsWith('@')) { // 筛选器：标出有改动 / 项目级的设置
    const rows = q === '@modified' ? [...pg.querySelectorAll('.set-row.dirty')] : [...pg.querySelectorAll('.set-badge.proj')].map(b => b.closest('.set-row, tr')).filter(Boolean);
    rows.forEach(r => r.classList.add('hit')); rows[0]?.scrollIntoView({ block: 'center' }); return;
  }
  const w = document.createTreeWalker(pg, NodeFilter.SHOW_TEXT), nodes = [];
  while (w.nextNode()) if (w.currentNode.nodeValue.toLowerCase().includes(q) && !w.currentNode.parentElement.closest('select, option, textarea, script')) nodes.push(w.currentNode);
  nodes.forEach(n => {
    const v = n.nodeValue, i = v.toLowerCase().indexOf(q), m = document.createElement('mark');
    m.className = 'set-hit'; m.textContent = v.slice(i, i + q.length);
    const rest = n.splitText(i); rest.nodeValue = rest.nodeValue.slice(q.length); rest.before(m);
    m.closest('.set-row, .perm-card, tr, .wt-row')?.classList.add('hit');
  });
  pg.querySelector('mark.set-hit')?.scrollIntoView({ block: 'center' });
}
function rerenderSettings() { if (!isOpen('settings')) return; const c = $('#setContent'); const st = c.scrollTop; setShowPage(S.setSec, true); c.scrollTop = st; }

/* ---------- 构件 ---------- */
const sw = (on = true, attrs = '') => `<label class="switch"><input type="checkbox" ${on ? 'checked' : ''} ${attrs}><span></span></label>`;
// key：设置 ID（settings.json 中的键），显示在说明下方，可以搜索、复制
const setRow = (label, desc, ctrl, key) => `<div class="set-row"${key ? ` data-key="${key}"` : ''}><div class="set-rl"><div class="set-rt">${label}<button class="set-gear" data-act="setRowMenu" data-tip="撤销修改 / 复制设置 ID">${ic('ellipsis')}</button></div>${desc ? `<div class="muted sm">${desc}</div>` : ''}${key ? `<code class="set-key">${key}</code>` : ''}</div><div class="set-ctrl">${ctrl}</div></div>`;
const PROJ = '<span class="set-badge proj" data-tip="项目级：只对当前项目生效，保存在 .omni/settings.json">项目</span>';
const ALWAYS = '<span class="chip sm">始终</span>';
/* ---------- 未应用的改动：逐项标记，可以单独撤销 ---------- */
const SET_ORIG = new WeakMap();
const setCtrls = root => [...root.querySelectorAll('input, select, textarea')].filter(x => !x.dataset.change && !x.dataset.input && x.id !== 'kmSearch');
const setVal = x => x.type === 'checkbox' || x.type === 'radio' ? x.checked : x.value;
const setIsDirty = x => SET_ORIG.has(x) && SET_ORIG.get(x) !== setVal(x);
function setSnap(pg) { setCtrls(pg).forEach(x => SET_ORIG.set(x, setVal(x))); pg.querySelectorAll('.set-row.dirty').forEach(r => r.classList.remove('dirty')); }
function setRecalc(pg) {
  pg.querySelectorAll('.set-row').forEach(r => r.classList.toggle('dirty', setCtrls(r).some(setIsDirty)));
  const any = setCtrls(pg).some(setIsDirty), had = SETQ.mod.has(pg.dataset.sec);
  any ? SETQ.mod.add(pg.dataset.sec) : SETQ.mod.delete(pg.dataset.sec);
  if (had !== any || SETQ.q === '@modified') setChrome();
}
function setRowJson(row) {
  const x = row.querySelector('input, select, textarea'), seg = row.querySelector('.seg .active');
  const v = x ? setVal(x) : seg ? seg.dataset.v : null;
  return typeof v === 'string' && /^-?\d+(\.\d+)?$/.test(v) ? +v : v;
}
const setPage = (title, desc = '') => `<div class="set-ph"><h2>${title}</h2>${desc ? `<p class="muted">${desc}</p>` : ''}</div>`;
const setCard = (title, body, desc = '', extra = '') => `<section class="set-group">${title ? `<div class="set-gh"><h3>${title}</h3>${desc ? `<span class="muted sm">${desc}</span>` : ''}<span class="sp"></span>${extra}</div>` : ''}<div class="set-card">${body}</div></section>`;
const setSeg = (name, cur, opts, attrs = '') => `<div class="seg">${opts.map(([v, l]) => `<button class="${cur === v ? 'active' : ''}" data-act="setPref" data-k="${name}" data-v="${v}" ${attrs}>${l}</button>`).join('')}</div>`;
const setSel = (opts, cur, attrs = '') => `<select class="inp" ${attrs}>${opts.map(o => { const [v, l] = Array.isArray(o) ? o : [o, o]; return `<option value="${esc(v)}" ${v === cur ? 'selected' : ''}>${esc(l)}</option>`; }).join('')}</select>`;
const setChips = (list, cls = '') => `<div class="chips">${list.map(x => `<span class="tag mono ${cls}">${esc(x)}</span>`).join('')}<button class="tag add">+ 添加</button></div>`;

function modelOptions(pid, mid) {
  return [['cli', '官方 CLI'], ['api', '自定义 API']].map(([k, h]) => `<optgroup label="${h}">${PROVIDERS.filter(p => p.kind === k).map(p => p.models.map(m => `<option value="${p.id}|${m.id}" ${p.id === pid && m.id === mid ? 'selected' : ''} ${p.status === 'missing' ? 'disabled' : ''}>${esc(p.name)} · ${esc(m.label)}</option>`).join('')).join('')}</optgroup>`).join('');
}
function cliCard(p) {
  const st = p.status === 'ok' ? `<span class="chip ok sm">${ic('circle-check')}已连接</span>` : `<span class="chip sm">${ic('circle-dashed')}未安装</span>`;
  return `<div class="cli-card ${p.status}"><div class="cc-head">${pvDot(p, 'lg')}<div><b>${esc(p.name)}</b><div class="muted sm mono">${p.cmd}${p.version ? ' · v' + p.version : ''}</div></div><span class="sp"></span>${st}</div>
    <div class="cc-rows"><div><span class="muted">路径</span><code>${esc(p.path)}</code></div><div><span class="muted">认证</span><span>${esc(p.auth)}</span></div><div><span class="muted">协议</span><span>${esc(p.protocol)}</span></div><div><span class="muted">模型</span><span>${p.models.map(m => `<span class="tag">${esc(m.label)}</span>`).join(' ')}</span></div></div>
    <div class="cc-actions">${p.status === 'missing' ? `<code class="sm">${esc(p.install)}</code><span class="sp"></span><button class="btn xs primary" data-act="installCli" data-id="${p.id}">${ic('download')}一键安装</button>` : `<button class="btn xs" data-act="toast" data-msg="${esc(p.name)} 的配置（原型）">配置</button><button class="btn xs ghost" data-act="toast" data-msg="已在终端中打开 ${p.cmd} 登录流程">重新登录</button><span class="sp"></span><span class="muted sm">${S.provider === p.id ? '当前默认' : ''}</span>`}</div></div>`;
}
function apiFormHTML() {
  return `<div class="api-form"><div class="form-grid">
    <label class="fld"><span>显示名称 <em>*</em></span><input id="af-name" class="inp" placeholder="例如：公司网关 · Claude / 我的 DeepSeek"><small>完全自定义，会显示在模型选择器、工作流节点和自动化里</small></label>
    <label class="fld"><span>协议</span><select id="af-proto" class="inp"><option>OpenAI 兼容 (Chat Completions)</option><option>OpenAI Responses</option><option>Anthropic Messages</option><option>Google Gemini</option><option>Azure OpenAI</option><option>AWS Bedrock</option></select></label>
    <label class="fld"><span>Base URL</span><input id="af-url" class="inp mono" placeholder="https://api.example.com/v1"></label>
    <label class="fld"><span>API Key</span><input id="af-key" type="password" class="inp mono" placeholder="sk-…" autocomplete="off"><small>保存到系统钥匙串</small></label>
    <label class="fld"><span>模型 ID（逗号分隔）</span><input id="af-models" class="inp mono" placeholder="model-a, model-b"></label>
    <label class="fld"><span>标识颜色</span><input id="af-color" type="color" value="#3fb6a8"></label>
    <div class="fld wide"><span>能力</span><div class="chip-toggles">${['工具调用', '视觉', '推理 / thinking', '1M 上下文', '提示词缓存'].map((x, i) => `<button class="ct ${i < 2 ? 'on' : ''}" data-act="toggleOn">${x}</button>`).join('')}</div></div>
  </div><div class="form-actions"><span class="test-res" id="af-test"></span><span class="sp"></span><button class="btn sm" data-act="testApi">测试连接</button><button class="btn sm ghost" data-act="cancelApi">取消</button><button class="btn sm primary" data-act="saveApi">保存</button></div></div>`;
}


const SET_RENDER = {
  general: () => setPage('通用') + setCard('启动', `
      ${setRow('启动时恢复上次的项目与线程', '包括打开的文件、工具窗口布局与 Agent 会话', sw())}
      ${setRow('默认项目目录', '「打开」与「克隆」时默认使用的位置', '<input class="inp mono" value="~/work">')}`) +
    setCard('界面', `
      ${setRow('界面语言', '', setSel(['简体中文', 'English'], '简体中文'))}
      ${setRow('打开文件的方式', '点击线程中的文件或 Diff 时', setSel([['omni', '在 Omni 编辑器中打开'], ['goland', 'GoLand'], ['vscode', 'VS Code'], ['cursor', 'Cursor']], 'omni'))}
      ${setRow('发送消息', '多行输入时可以改为 ⌘⏎ 发送，避免误发', setSeg('send', S.setPref.send, [['enter', '⏎ 发送'], ['cmd', '⌘⏎ 发送']]))}`) +
    setCard('系统', `
      ${setRow('保持唤醒', '有 Agent 或自动化运行时阻止系统休眠', sw(false))}
      ${setRow('在菜单栏显示 Omni', '显示运行中的线程数量，可以快速批准请求', sw())}
      ${setRow('更新通道', '', setSel(['稳定版', '预览版'], '稳定版'))}`),
  appearance: () => setPage('外观') + setCard('主题', `
      <div class="set-pad"><div class="theme-cards">${[['dark', '深色'], ['light', '浅色'], ['system', '跟随系统']].map(([k, l]) => `<button class="theme-card t-${k} ${(S.themePref || document.documentElement.dataset.theme || 'dark') === k ? 'active' : ''}" data-act="setTheme" data-theme="${k}"><span class="tc-prev"><i></i><i></i><i></i></span>${l}</button>`).join('')}</div></div>
      ${setRow('强调色', '', `<div class="row gap">${['#6f8cff', '#4cc38a', '#e6b450', '#f2646a', '#a98bff'].map(c => `<button class="acc-dot ${S.setPref.accent === c ? 'on' : ''}" style="--c:${c}" data-act="setPref" data-k="accent" data-v="${c}"></button>`).join('')}</div>`)}
      ${setRow('代码配色', '编辑器、Diff 与终端', setSel(['Omni Dark', 'Darcula', 'GitHub Light', 'One Dark'], 'Omni Dark'))}`) +
    setCard('密度与排版', `
      ${setRow('界面密度', '紧凑模式缩小行高与间距，接近 GoLand 的密度', setSeg('density', S.setPref.density, [['normal', '标准'], ['compact', '紧凑']]))}
      ${setRow('界面字号', '', setSel(['12', '13', '14'], '13'))}
      ${setRow('对话区最大宽度', '', setSel(['760px', '960px', '全宽'], '760px'))}`) +
    setCard('线程', `
      ${setRow('线程详细程度', '工具调用、命令输出在对话中的展示方式', setSeg('detail', S.setPref.detail, [['brief', '只看摘要'], ['normal', '标准'], ['full', '全部展开']]))}
      ${setRow('显示 Agent 的推理过程', '默认折叠，点击展开', sw())}`),
  layout: () => setPage('窗口布局', '标题栏右侧的布局按钮可以快速切换；拖动工具窗口标题栏或右侧图标也能移动位置。布局会自动保存在本机。') +
    setCard('面板', `
      ${setRow('Agent 面板', '收起后 IDE 占满窗口，左侧保留一条 Agent 快捷栏', `<div class="seg"><button class="${S.agentOpen ? 'active' : ''}" data-act="setAgentOpen" data-v="1">展开</button><button class="${S.agentOpen ? '' : 'active'}" data-act="setAgentOpen" data-v="0">收起</button></div>`)}
      ${setRow('线程侧栏', '', sw(S.agentOpen && S.sidebarOpen, 'data-change="sidebarChk"'))}
      ${setRow('布局预设', '', `<div class="row gap">${Object.entries(PRESETS).map(([k, p]) => `<button class="btn sm" data-act="applyPreset" data-preset="${k}">${ic(p.icon)}${p.label}</button>`).join('')}</div>`)}`) +
    setCard('右侧与线程的联动', `
      ${setRow('切换线程时', '右侧 IDE 切到线程所在的工作区（项目 + Worktree），并恢复该工作区的标签和文件树', setSel([['follow', '跟随线程的工作区'], ['lock', '不跟随（相当于一直锁定）'], ['ask', '每次询问']], 'follow'))}
      ${setRow('后台线程完成或请求批准时', '不切换右侧，只在侧栏和状态栏提示', '<span class="chip sm">不切换</span>')}
      ${setRow('在侧栏用键盘浏览线程时', '停留片刻或按回车后才切换右侧，避免频繁切换', setSel(['停留 300 毫秒后', '只在按回车时'], '停留 300 毫秒后'))}`) +
    setCard('工具窗口位置', `<table class="tbl dock-tbl"><tbody>${TOOLS.map(t => `<tr><td><div class="row">${ic(t.icon)}<span>${t.label}</span></div></td><td>${t.id === 'editor' ? '<span class="muted sm">固定在主区域</span>' : `<div class="seg xs">${Object.entries(DOCKS).map(([k, [l, i]]) => `<button class="${S.dock[t.id] === k ? 'active' : ''}" data-act="dockSet" data-tool="${t.id}" data-dock="${k}">${ic(i)}${l}</button>`).join('')}</div>`}</td><td class="muted sm">${fmtKey(keyOf('tw.' + t.id))}</td></tr>`).join('')}</tbody></table>`) +
    setCard('调试面板', `
      ${setRow('帧 / 变量排列', '自动：面板宽度小于 560px 时改为上下排列', `<select class="inp" data-change="dbgOrient">${[['auto', '自动'], ['h', '左右'], ['v', '上下']].map(([k, l]) => `<option value="${k}" ${S.dbgLayout.orient === k ? 'selected' : ''}>${l}</option>`).join('')}</select>`)}
      ${setRow('源码预览', '自动：编辑器不可见时（例如调试窗口最大化或浮动）显示', `<select class="inp" data-change="dbgSrc">${Object.entries(SRC_LABEL).map(([k, l]) => `<option value="${k}" ${S.dbgLayout.src === k ? 'selected' : ''}>${l}</option>`).join('')}</select>`)}
      ${setRow('监视单独一栏', '', sw(S.dbgLayout.watchPane, 'data-change="dbgWatch"'))}
      ${setRow('控制台单独一栏', '', sw(S.dbgLayout.consolePane, 'data-change="dbgConsole"'))}`) +
    setCard('', setRow('恢复默认布局', '一键还原停靠位置、面板尺寸与调试面板排列', `<button class="btn sm" data-act="resetLayout">${ic('rotate-ccw')}恢复默认</button>`)),
  notify: () => setPage('通知', '系统通知在 Omni 不在前台时发送；应用内的提示始终显示。') + setCard('何时通知', `
      ${setRow('发送系统通知', '', setSeg('notify', S.setPref.notify, [['unfocused', '仅在 Omni 不在前台时'], ['always', '总是'], ['never', '从不']]))}
      ${setRow('Agent 完成任务', '', sw())}
      ${setRow('Agent 需要批准', '包括命令执行、网络访问与生产资源操作', sw())}
      ${setRow('自动化运行失败', '定时任务、事件触发的运行出错时', sw())}
      ${setRow('有新的审查评论', 'PR 上的评论与 @omni 提及', sw(false))}`) +
    setCard('提示音', `${setRow('播放提示音', '', sw(false))}${setRow('勿扰时段', '这段时间内只记录到收件箱', '<div class="row gap"><input class="inp sm mono" value="22:00"><span class="muted">至</span><input class="inp sm mono" value="08:00"></div>')}`),
  keymap: () => {
    const q = (S.kmQuery || '').toLowerCase(), conf = keyConflicts(), cats = [...new Set(KEYMAP.map(a => a.cat))];
    return `<h2>快捷键</h2><p class="muted">默认采用 GoLand 键位，并为 Agent 能力补充了专属快捷键。点击快捷键即可重新录制。</p>
    <div class="km-bar"><select class="inp" data-change="kmSelect"><option value="mac" ${S.keymap === 'mac' ? 'selected' : ''}>GoLand (macOS)</option><option value="win" ${S.keymap === 'win' ? 'selected' : ''}>GoLand (Windows / Linux)</option><option disabled>VS Code（导入中…）</option><option disabled>Codex</option></select>
      <div class="input-ic">${ic('search')}<input id="kmSearch" placeholder="按名称搜索操作" value="${esc(S.kmQuery || '')}"></div><span class="sp"></span><button class="btn sm" data-act="kmReset">${ic('rotate-ccw')}恢复默认</button></div>
    <div class="note">${ic('info')}原型运行在浏览器中：⌘N / ⌘T / ⌘W 等组合会被浏览器保留，桌面版（Electron / Tauri）可完整接管。</div>
    <table class="tbl km">${cats.map(c => { const rows = KEYMAP.filter(a => a.cat === c && (!q || a.label.toLowerCase().includes(q))); if (!rows.length) return ''; return `<tr class="grp"><td colspan="3">${c}</td></tr>` + rows.map(a => { const k = keyOf(a); const cf = k ? (conf[normCombo(k)] || []).filter(id => id !== a.id) : []; return `<tr><td>${esc(a.label)}${a.note ? `<div class="muted sm">${esc(a.note)}</div>` : ''}</td><td><button class="kbd-edit ${S.capture === a.id ? 'rec' : ''}" data-act="editKey" data-id="${a.id}">${S.capture === a.id ? '按下新的快捷键…（Esc 取消）' : k ? kbdHtml(k) : '<span class="muted">未绑定</span>'}</button></td><td>${cf.length ? `<span class="chip warn sm" data-tip="与「${esc(cf.map(id => KEYMAP.find(x => x.id === id).label).join('、'))}」冲突">${ic('triangle-alert')}冲突</span>` : S.customKeys[a.id] ? '<span class="chip sm">已自定义</span>' : ''}</td></tr>`; }).join(''); }).join('')}</table>`;
  },
  models: () => {
    const cli = PROVIDERS.filter(p => p.kind === 'cli'), api = PROVIDERS.filter(p => p.kind === 'api');
    return `<h2>模型与接入</h2><p class="muted">Omni 不绑定任何模型厂商：可以直接驱动本机已登录的<b>官方 CLI Agent</b>，也可以用<b>自己的 API Key</b> 接入任何兼容服务，并为每个接入起一个自己的名字。线程、工作流节点、自动化都可以分别选择。</p>
    <div class="set-sec"><div class="set-sec-h"><h3>官方 CLI</h3><span class="muted sm">自动检测 PATH 中的 CLI，复用其登录态、工具与权限体系；通过 ACP / 结构化流式输出与 IDE 通信</span><span class="sp"></span><button class="btn sm" data-act="rescanCli">${ic('refresh-cw')}重新检测</button></div>
      <div class="cli-grid">${cli.map(cliCard).join('')}<button class="add-tile" data-act="addCli">${ic('plus')}<b>添加自定义 CLI Agent</b><span class="muted sm">任意支持 ACP（Agent Client Protocol）的命令</span></button></div></div>
    <div class="set-sec"><div class="set-sec-h"><h3>自定义 API</h3><span class="muted sm">名称完全自定义；API Key 保存在系统钥匙串，不写入项目文件</span><span class="sp"></span><button class="btn sm primary" data-act="addApi">${ic('plus')}添加 API 接入</button></div>
      <div id="apiForm"></div>
      <table class="tbl"><thead><tr><th>名称</th><th>协议</th><th>Base URL</th><th>模型</th><th>API Key</th><th>状态</th><th></th></tr></thead><tbody>${api.map(p => `<tr><td><div class="row">${pvDot(p, 'sm')}<b>${esc(p.name)}</b></div></td><td>${esc(p.protocol)}</td><td class="mono sm">${esc(p.baseUrl)}</td><td>${p.models.map(m => `<span class="tag">${esc(m.id)}</span>`).join(' ')}</td><td class="mono sm">${esc(p.key)}</td><td>${p.status === 'ok' ? `<span class="chip ok sm">${ic('circle-check')}可用</span>` : `<span class="chip warn sm">${ic('triangle-alert')}未运行</span>`}</td><td><button class="icon-btn xs" data-act="toast" data-msg="编辑 ${esc(p.name)}（原型）">${ic('pencil')}</button></td></tr>`).join('')}</tbody></table></div>
    <div class="set-sec"><div class="set-sec-h"><h3>默认路由</h3><span class="muted sm">新线程默认使用的 Agent；工作流节点与自动化可以单独覆盖</span></div>
      ${[['对话 / 编码', 'claude', 'claude-opus-5-5'], ['规划与方案', 'claude', 'claude-opus-5-5'], ['代码审查', 'gemini', 'gemini-2.5-pro'], ['提交信息 / 摘要', 'corp', 'claude-haiku-5-5'], ['行内补全', 'ollama', 'qwen2.5-coder:32b']].map(([l, p, m]) => setRow(l, '', `<select class="inp">${modelOptions(p, m)}</select>`)).join('')}</div>`;
  },
  agent: () => setPage('审批与沙箱', '决定 Agent 什么时候需要你批准，以及它能访问哪些文件、命令和网络。生产资源的限制始终生效，不能在这里关闭。') +
    setCard('审批策略', `<div class="set-pad"><div class="perm-cards">${Object.entries(PERMS).map(([k, p]) => `<button class="perm-card ${S.perm === k ? 'active' : ''}" data-act="setPerm" data-perm="${k}">${ic(p.icon)}<b>${p.label}</b><span class="muted sm">${p.hint}</span></button>`).join('')}</div></div>`, '新线程默认使用；每个线程可以在输入框中单独切换') +
    setCard('沙箱', `
      ${setRow('隔离方式', 'Agent 执行命令时使用', setSel(['macOS Seatbelt', 'Docker 容器', '无'], 'macOS Seatbelt'))}
      ${setRow('允许访问网络', '关闭时，需要联网的命令（go mod download、npm install…）会请求批准', sw(false))}
      ${setRow('可写目录', '工作区之外，Agent 还可以写入的目录', setChips(['/tmp', '~/.cache/go-build']))}`) +
    setCard('命令规则', `
      ${setRow('受保护路径', 'Agent 不可写', setChips(['.env*', '**/secrets/**', 'deploy/prod/**', 'go.sum']))}
      ${setRow('无需批准的命令', '', setChips(['go test', 'make test', 'make lint', 'git status', 'git diff', 'go vet'], 'ok'))}
      ${setRow('始终拒绝', '', setChips(['rm -rf /', 'git push --force', 'kubectl delete', 'DROP TABLE'], 'err'))}`) +
    `<div class="note">${ic('lock')}生产数据源与生产主机：Agent 只能执行只读操作，任何写操作都需要人工审批（不可关闭）。</div>`,
  personal: () => setPage('个性化', '对所有项目生效的偏好。项目自己的约定写在项目根目录的 AGENTS.md 中，两者都会提供给 Agent。') +
    setCard('自定义指令', `<div class="set-pad"><textarea class="inp set-ta" rows="5" spellcheck="false">${esc(S.setPref.instr)}</textarea><div class="muted sm">保存在 ~/.omni/AGENTS.md；每个线程开始时提供给 Agent</div></div>`) +
    setCard('回复', `
      ${setRow('回复语言', '', setSel(['跟随界面语言', '简体中文', 'English'], '跟随界面语言'))}
      ${setRow('回复风格', '', setSel(['简洁', '均衡', '详细'], '均衡'))}
      ${setRow('记住我的偏好', 'Agent 从对话中总结偏好（如命名风格、常用命令），下次直接使用', sw())}
      ${setRow('已记住的偏好', '共 6 条', `<button class="btn sm" data-act="toast" data-msg="记忆管理（原型）">管理…</button>`)}`) +
    setCard('项目指令', setRow(`<code>AGENTS.md</code> · ${esc(curProject().name)}`, '项目的构建命令、代码约定、目录说明；也会读取子目录中的 AGENTS.md / CLAUDE.md', `<button class="btn sm" data-act="trig" data-id="openAgentsMd">${ic('file-text')}打开</button>`)),
  mcp: () => setPage('MCP 服务器', '为 Agent 提供 GitHub、Jira、Sentry 等外部工具。全局服务器对所有项目可用，项目级的只在对应项目中加载。') +
    setCard('', `<table class="tbl mcp-tbl"><thead><tr><th>名称</th><th>类型</th><th>作用域</th><th>工具</th><th>状态</th><th>启用</th></tr></thead><tbody>${MCPS.map((m, i) => `<tr><td><b>${esc(m.name)}</b></td><td class="mono sm">${m.type}</td><td>${m.scope === '全局' ? '<span class="chip sm">全局</span>' : `<span class="chip sm">${ic('folder-git-2')}${esc(m.scope)}</span>`}</td><td>${m.tools}</td><td>${m.status === 'connected' ? `<span class="chip ok sm">${ic('circle-check')}已连接</span>` : m.status === 'auth' ? `<button class="chip warn sm" data-act="toast" data-msg="已在浏览器中打开 ${esc(m.name)} 的授权页">${ic('key-round')}需要授权</button>` : `<span class="chip sm">${ic('circle-pause')}已停止</span>`}</td><td>${sw(m.status !== 'stopped', `data-change="mcpToggle" data-i="${i}"`)}</td></tr>`).join('')}</tbody></table>`, '', `<button class="btn sm" data-act="setJson">${ic('file-json')}从 JSON 导入</button><button class="btn sm primary" data-act="gotoMcp">${ic('plus')}添加服务器</button>`) +
    setCard('', setRow('Agent 调用 MCP 工具前需要批准', '只读工具（列表、查询）除外', sw())),
  git: () => setPage('Git', 'Omni 用系统的 Git（2.47.1）。这里的设置对 Agent 和你自己的 Git 操作都生效。') +
    setCard('分支', `
      ${setRow('Agent 分支前缀', 'Agent 新建分支和 Worktree 时使用，例如 omni/refund-precision', `<input class="inp mono" value="${esc(S.setPref.branchPrefix)}">`)}
      ${setRow('签出时有未提交的改动', '在分支弹窗中签出其他分支时', `<select class="inp" data-change="gitCoMode">${[['ask', '每次询问'], ['smart', '智能签出（储藏后恢复）'], ['wt', '在新 Worktree 中签出'], ['force', '强制签出（丢弃改动）']].map(([v, l]) => `<option value="${v}" ${BR.coMode === v ? 'selected' : ''}>${l}</option>`).join('')}</select>`)}
      ${setRow('更新项目的方式', '「更新项目」（⌘T）时', setSeg('update', S.setPref.update, [['merge', '合并'], ['rebase', '变基']]))}
      ${setRow('自动获取（fetch）', '后台更新远程分支，分支弹窗中的 ↓ 传入提交数更及时', setSel(['关闭', '每 5 分钟', '每 15 分钟'], '每 15 分钟'))}`) +
    setCard('提交与 PR', `
      <div class="set-pad"><div class="set-lbl">提交信息指令 <span class="muted sm">Agent 生成提交信息时遵循</span></div><textarea class="inp set-ta" rows="2" spellcheck="false">${esc(S.setPref.commitInstr)}</textarea>
      <div class="set-lbl">PR 说明指令</div><textarea class="inp set-ta" rows="2" spellcheck="false">${esc(S.setPref.prInstr)}</textarea></div>
      ${setRow('提交前检查', '提交前运行 go vet / make lint，失败时阻止提交', sw())}
      ${setRow('推送后创建草稿 PR', '', sw())}
      ${setRow('允许 Agent 强制推送', '受「审批与沙箱 › 始终拒绝」约束', '<span class="chip sm">始终拒绝</span>')}`) +
    `<section class="set-group loose">${blameSettingsHTML()}</section>`,
  worktrees: () => {
    const live = id => THREADS.find(t => t.id === id);
    return setPage('Worktree', '每个 Worktree 是一个独立的目录和分支，Agent 线程可以在里面并行修改代码，互不干扰。') +
      setCard('', `
        ${setRow('位置', '', '<input class="inp mono" value="~/.omni/worktrees">')}
        ${setRow('分支合并后自动清理', '删除 Worktree 目录，保留分支', sw())}
        ${setRow('闲置多久后提示清理', '', setSel(['7 天', '14 天', '30 天', '从不'], '14 天'))}
        ${setRow('同时存在的 Worktree 上限', '达到上限时，新线程优先复用已合并的 Worktree', '<input class="inp sm" value="8">')}
        ${setRow('复用已合并的 Worktree', '重置到新分支后给下一个线程使用，保留依赖和构建缓存（node_modules、.venv、Go 构建缓存）', sw())}
        ${setRow('同一工作区有线程在写入时', '新线程或新消息要修改同一个工作区时', setSel([['ask', '每次询问'], ['wt', '自动在新 Worktree 中运行'], ['queue', '排队']], 'ask'))}`) +
      setCard('现有的工作区', PROJECTS.map(p => { const list = WORKSPACES.filter(w => w.project === p.id && w.kind !== 'cloud'); return list.length > 1 || list.some(w => wsThreads(w.id).length) ? `<div class="wt-proj">${projTile(p, 'xs')}<b>${esc(p.name)}</b><span class="muted sm">${list.length} 个</span></div>` + list.map(w => { const ths = wsThreads(w.id), here = w.id === S.ws, main = w.kind === 'local', tier = WS_MRU.includes(w.id) ? wsTier(w.id) : 'cold'; return `<div class="wt-row">${ic(WS_KIND[w.kind][1])}<div class="wt-main"><div><b>${esc(wsShort(w))}</b>${here ? '<span class="mi-badge">右侧正在显示</span>' : ''}<span class="mi-badge ${tier === 'cold' ? 'wsr-cold' : 'wsr-warm'}">${tier === 'cold' ? '语言服务休眠' : '语言服务运行中'}</span></div><div class="muted sm mono">${esc(w.path)} · ${esc(w.branch)}</div></div>${ths.length ? ths.map(t => `<button class="chip sm" data-act="wtThread" data-thread="${t.id}">${STATUS_DOT[t.status] || ''}${esc(t.title)}</button>`).join('') : '<span class="muted sm">没有线程</span>'}<button class="icon-btn xs" data-act="wtReveal" data-ws="${w.id}" data-tip="在访达中显示">${ic('folder-open')}</button><button class="icon-btn xs" data-act="wtRemove" data-ws="${w.id}" data-tip="${main ? '主工作树不能删除' : here ? '右侧正在显示的工作区不能删除' : '删除'}" ${main || here ? 'disabled' : ''}>${ic('trash-2')}</button></div>`; }).join('') : ''; }).join(''), `${WORKSPACES.filter(w => w.kind === 'worktree').length} 个 Worktree`, `<button class="btn sm" data-act="wtNew">${ic('plus')}新建…</button>`);
  },
  env: () => {
    const p = curProject();
    return setPage('环境', `创建 Worktree 或云端环境时，为 <b>${esc(p.name)}</b> 准备依赖和环境变量。保存在 <code>.omni/environment.json</code>，可以提交到仓库与团队共享。`) +
      setCard('初始化脚本', `<div class="set-pad"><textarea class="inp set-ta mono" rows="4" spellcheck="false">${esc(ENV_SCRIPT[p.id] || '')}${p.id === 'order-service' ? '\ncp .env.sample .env\nmake tools' : ''}</textarea><div class="muted sm">在新 Worktree 的根目录执行；失败时线程会显示日志并暂停</div></div>`) +
      setCard('环境变量', `<table class="tbl"><tbody>${S.setPref.envVars.map(([k, v, secret]) => `<tr><td class="mono">${esc(k)}</td><td class="mono sm">${esc(v)}</td><td>${secret ? `<span class="chip sm">${ic('key-round')}钥匙串</span>` : ''}</td></tr>`).join('')}</tbody></table>`, '机密变量保存在系统钥匙串，不写入项目文件', `<button class="btn sm" data-act="toast" data-msg="添加环境变量（原型）">${ic('plus')}添加</button>`) +
      setCard('默认运行环境', `
        ${setRow('新线程默认在哪里运行', '', setSel([['local', '本地工作区'], ['worktree', '新 Worktree'], ['cloud', '云端（预览）']], S.env || 'local'))}
        ${setRow('Worktree 线程完成后', '', setSel(['保留，等待审查', '审查通过后自动合并到当前分支'], '保留，等待审查'))}`);
  },
  editor: () => setPage('编辑器 · 常规') + setCard('编辑', `
      ${setRow('Agent 行内补全', '按 Tab 接受，⌥] 下一条建议', sw())}
      ${setRow('补全模型', '低延迟优先，可选本地模型', `<select class="inp">${modelOptions('ollama', 'qwen2.5-coder:32b')}</select>`)}
      ${setRow('保存时运行 gofmt / goimports', '其他语言使用对应的格式化工具（prettier、ruff…）', sw())}
      ${setRow('自动保存', '', setSel(['切换窗口时', '延迟 1 秒', '关闭'], '切换窗口时'))}`) +
    setCard('显示', `
      ${setRow('显示 Agent 修改标记', '在装订区用颜色区分 Agent 与你自己的改动', sw())}
      ${setRow('调试时显示行内变量值', '', sw())}
      ${setRow('显示空白字符', '', sw(false))}
      ${setRow('语言服务', 'gopls、tsserver 等通过 LSP 接入；可复用 VS Code 扩展中的语言服务器', '<button class="btn sm" data-act="setSec" data-sec="langs">语言与框架…</button>')}`),
  font: () => setPage('字体与配色') + setCard('编辑器字体', `
      ${setRow('字体', '', setSel(['JetBrains Mono', 'SF Mono', 'Fira Code'], 'JetBrains Mono'))}
      ${setRow('字号 / 行高', '', '<div class="row"><input class="inp sm" value="13"><input class="inp sm" value="1.6"></div>')}
      ${setRow('连字', '例如 != 显示为 ≠', sw(false))}`) +
    setCard('配色方案', `
      ${setRow('编辑器配色', '与界面主题分开设置', setSel(['跟随界面主题', 'Darcula', 'GitHub Light', 'One Dark'], '跟随界面主题'))}
      ${setRow('语义高亮', '按 LSP 的语义区分参数、字段和局部变量', sw())}`),
  navigation: () => setPage('代码导航', '转到实现、查找用法等的行为（快捷键在「快捷键 › 导航」中修改）。') + setCard('查找用法', `
      ${setRow('在实现方法上查找时按基方法查找', '例如在 (*service).Refund 上查找，改为查找接口方法 Service.Refund', sw())}
      ${setRow('默认显示测试中的用法', '', sw())}
      ${setRow('默认显示注释和字符串中的用法', '只做文本匹配，结果可能不是同一个符号', sw())}`) +
    setCard('编辑器', `
      ${setRow('装订区显示实现图标', '接口方法旁的 ↓「有实现」，实现方法旁的 ↑「实现了」', sw())}
      ${setRow('按住 ⌘ 悬停时显示浮层', '签名、所在位置和实现数量', sw())}
      ${setRow('光标停在符号上时高亮文件中的用法', '', sw())}`) +
    setCard('测试代码识别', setRow('额外的测试目录', `<span class="set-scope sm">${ic('folder-git-2')}项目级 · ${esc(curProject().name)}</span> 在 _test.go、tests/、*.test.ts 等默认约定之外`, setChips(['integration/', 'e2e/']))),
  extensions: () => setPage('VS Code 扩展', '语言服务器、调试适配器和测试适配器通过 VS Code 扩展接入。') + setCard('', `
      ${setRow('扩展来源', '微软官方市场的使用条款限定在微软产品内，默认使用 Open VSX；也可配置企业私有市场', setSel(['Open VSX Registry', '企业私有市场…', '仅本地 VSIX'], 'Open VSX Registry'))}
      ${setRow('扩展宿主', '独立 Node.js 进程运行，崩溃自动重启，不影响 Agent', setSel(['独立进程', '每个窗口一个进程'], '独立进程'))}
      ${setRow('VS Code API 兼容版本', '支持语言服务器、调试适配器 (DAP)、任务、树视图；不支持 Webview、自定义编辑器和 Notebook', '<span class="chip sm">1.95</span>')}
      ${setRow('把扩展贡献的命令暴露给 Agent', 'Agent 可调用扩展命令（如 Go: Generate Tests），默认需批准', sw())}
      ${setRow('已安装的扩展', '', `<button class="btn sm" data-act="trig" data-id="extensions">管理…</button>`)}`),
  terminal: () => setPage('终端') + setCard('', `
      ${setRow('Shell', '', setSel(['/bin/zsh', '/bin/bash', '/opt/homebrew/bin/fish'], '/bin/zsh'))}
      ${setRow('启动目录', '', setSel(['项目根目录', '当前文件所在目录', '当前线程的 Worktree'], '项目根目录'))}
      ${setRow('字号', '', '<input class="inp sm" value="12.5">')}
      ${setRow('Agent 可以读取终端输出', '把最近的输出作为上下文（@终端），不会自动执行命令', sw())}`),
  archived: () => {
    const list = THREADS.filter(t => t.archived);
    return setPage('已归档线程', '归档的线程不在侧栏中显示，对话记录和 Worktree 保留；恢复后回到原来的项目下。') +
      setCard('', list.map(t => { const p = PROJECTS.find(x => x.id === t.project); return `<div class="wt-row">${projTile(p, 'xs')}<div class="wt-main"><div><b>${esc(t.title)}</b></div><div class="muted sm">${esc(p.name)} · ${esc(t.branch || p.branch)} · ${esc(t.time)}</div></div><button class="btn xs" data-act="unarchive" data-thread="${t.id}">${ic('archive-restore')}恢复</button><button class="icon-btn xs" data-act="delArchived" data-thread="${t.id}" data-tip="删除">${ic('trash-2')}</button></div>`; }).join('') || `<div class="set-empty">${ic('archive')}<div>还没有归档的线程</div><div class="muted sm">在侧栏中右键线程（或悬停后点「⋯」），选择「归档」</div></div>`, list.length ? `${list.length} 个` : '');
  },
  privacy: () => setPage('数据与隐私') + setCard('', `
      ${setRow('使用统计', '仅匿名功能使用次数，不含代码与提示词', sw(false))}
      ${setRow('代码只发送给你配置的模型接入', 'Omni 自身没有云端中转', '<span class="chip ok sm">始终</span>')}
      ${setRow('API Key 存储', '', '<span class="chip sm">macOS 钥匙串</span>')}
      ${setRow('线程记录保留', '', setSel(['30 天', '90 天', '永久'], '90 天'))}
      ${setRow('导出 / 清除本地数据', '', '<div class="row"><button class="btn sm">导出</button><button class="btn sm ghost">清除…</button></div>')}`),
  advanced: () => setPage('高级设置', '不常用的选项。修改后可能需要重启 Omni。') + setCard('编辑器与索引', `
      ${setRow('可以打开的最大文件', '超过后以只读、无高亮的方式打开', '<div class="row"><input class="inp sm" value="20"><span class="muted">MB</span></div>')}
      ${setRow('索引时排除的目录', '', setChips(['node_modules', 'vendor', '.venv', 'dist']))}
      ${setRow('后台索引使用的 CPU 核数', '', setSel(['自动', '2', '4', '8'], '自动'))}`) +
    setCard('工作区与语言服务', `
      ${setRow('保持运行的语言服务', '当前工作区始终运行；其余工作区的语言服务休眠，只用缓存的索引支持搜索和跳转', setSel([['1', '当前 + 最近 1 个工作区'], ['2', '当前 + 最近 2 个工作区'], ['4', '当前 + 最近 4 个工作区']], '2'))}
      ${setRow('语言服务内存预算', '超出时先停掉最久没用的工作区', setSel(['2 GB', '3 GB', '4 GB', '不限'], '3 GB'))}
      ${setRow('同一项目的 Worktree 共用基础索引', '按文件内容哈希缓存；每个 Worktree 只额外索引与 main 不同的文件', sw())}
      ${setRow('后台工作区的诊断', '', setSel(['Agent 需要时再计算', '实时计算'], 'Agent 需要时再计算'))}`) +
    setCard('Agent', `
      ${setRow('单个线程的上下文预算', '超过后自动压缩较早的对话', setSel(['自动', '200K tokens', '1M tokens'], '自动'))}
      ${setRow('同时运行的 Agent 线程上限', '', '<input class="inp sm" value="4">')}
      ${setRow('记录完整的工具调用日志', '用于排查问题，日志保存在 ~/.omni/logs', sw(false))}`) +
    setCard('实验性功能', `
      ${setRow('多 Agent 协作（工作流画布中的并行节点）', '', sw())}
      ${setRow('云端运行环境', '在云端 Worktree 中运行线程，关闭电脑后继续', sw(false))}`),
};

/* ---------- 事件 ---------- */
Object.assign(ACT, {
  setSec: el => { S.setSec = el.dataset.sec; S.capture = null; setChrome(); setShowPage(S.setSec); $('#setContent').scrollTop = 0; setMark($(`#setContent .set-page[data-sec="${S.setSec}"]`)); },
  setGrp: el => { const g = el.dataset.g; SETQ.collapsed.has(g) ? SETQ.collapsed.delete(g) : SETQ.collapsed.add(g); setChrome(); },
  setPref: el => { S.setPref[el.dataset.k] = el.dataset.v;
    if (el.dataset.k === 'dbJson') refreshTool('database');
    if (el.dataset.k === 'httpTree') { S.httpTreeSt.mode = el.dataset.v; refreshTool('http'); } el.parentElement.querySelectorAll('button').forEach(b => b.classList.toggle('active', b === el)); if (el.classList.contains('acc-dot')) { el.parentElement.querySelectorAll('.acc-dot').forEach(b => b.classList.toggle('on', b === el)); document.documentElement.style.setProperty('--accent', el.dataset.v); } },
  setApply: () => { const n = SETQ.mod.size; if (!n) return; SETQ.mod.clear(); $$('#setContent .set-page').forEach(setSnap); setChrome(); toast(`已应用 ${n} 个页面的修改`, 'ok', 'check'); },
  setOk: () => { if (SETQ.mod.size) toast(`已应用 ${SETQ.mod.size} 个页面的修改`, 'ok', 'check'); SETQ.mod.clear(); closeOverlay('settings'); },
  setCancel: () => { if (SETQ.mod.size) toast('已放弃未应用的修改', 'info', 'rotate-ccw'); SETQ.mod.clear(); closeOverlay('settings'); },
  closeSettings: () => ACT.setCancel(),
  setFilter: el => { const f = el.dataset.f, i = $('#setSearch'); i.value = SETQ.q === f ? '' : f; INPUTS.setSearch(i); },
  setAskAgent: () => { const q = SETQ.q; ACT.setCancel(); agentAsk(`帮我修改 Omni 的设置：${q}`); },
  setRowMenu: el => {
    const row = el.closest('.set-row'), pg = row.closest('.set-page'), key = row.dataset.key, ctrls = setCtrls(row), dirty = ctrls.some(setIsDirty);
    openMenu(el, [
      { icon: 'rotate-ccw', label: '撤销这一项的修改', disabled: !dirty, run: () => { ctrls.forEach(x => { if (!SET_ORIG.has(x)) return; const v = SET_ORIG.get(x); typeof v === 'boolean' ? (x.checked = v) : (x.value = v); }); setRecalc(pg); } },
      { sep: true },
      { icon: 'copy', label: '复制设置 ID', hint: key || '', disabled: !key, run: () => copyText(key, '设置 ID') },
      { icon: 'braces', label: '复制为 JSON', disabled: !key, run: () => copyText(`"${key}": ${JSON.stringify(setRowJson(row))}`, '') },
      { icon: 'file-json', label: '在 settings.json 中编辑', run: () => ACT.setJson() },
    ], { width: 250 });
  },
  setMore: el => openMenu(el, [
    { icon: 'download', label: '导出设置…', run: () => toast('已导出到 ~/Downloads/omni-settings-2026-12-07.json（不含 API Key、Token 和机密变量）', 'ok', 'download') },
    { icon: 'upload', label: '导入设置…', run: () => openDialog({ title: '导入设置', icon: 'upload', width: 480, body: `<div class="muted sm">从 <code>omni-settings-2026-12-01.json</code> 导入；选择要覆盖的分组：</div><div class="sf-cands">${SET_GROUPS.map(([g, l]) => `<label class="sf-cand"><input type="checkbox" ${g !== 'data' ? 'checked' : ''}><span>${l}</span><span class="sp"></span><span class="muted sm">${SETTINGS_NAV.filter(n => n[3] === g).length} 个页面</span></label>`).join('')}</div><label class="row gap sm"><input type="checkbox" checked><span>导入前备份当前设置</span></label>`, actions: [{ label: '取消', ghost: true }, { label: '导入', primary: true, run: () => toast('已导入设置，原设置备份在 ~/.omni/settings.backup.json', 'ok', 'upload') }] }) },
    { icon: 'refresh-cw', label: '在设备间同步设置…', run: () => toast('设置同步：登录 Omni 账号后，在多台电脑间同步应用级设置（项目级设置随仓库提交）', 'info', 'refresh-cw') },
    { sep: true },
    { icon: 'rotate-ccw', label: '恢复全部默认值…', danger: true, run: () => openDialog({ title: '恢复全部默认值', icon: 'rotate-ccw', width: 460, body: '<p>把应用级设置全部恢复为默认值？项目级设置（.omni/settings.json）、模型接入和 API Key 不受影响。</p><p class="muted sm">当前设置会先备份到 ~/.omni/settings.backup.json。</p>', actions: [{ label: '取消', ghost: true }, { label: '恢复默认值', cls: 'danger', run: () => { SETQ.mod.clear(); $$('#setContent .set-page').forEach(p => p.remove()); setShowPage(S.setSec); setChrome(); toast('已恢复默认设置，备份在 ~/.omni/settings.backup.json', 'ok', 'rotate-ccw'); } }] }) },
  ], { width: 240 }),
  setResetPage: () => { SETQ.mod.delete(S.setSec); setShowPage(S.setSec, true); setChrome(); },
  setJson: () => {
    const json = JSON.stringify({ 'workbench.theme': S.themePref || document.documentElement.dataset.theme || 'dark', keymap: S.keymap === 'mac' ? 'goland-mac' : 'goland-win', 'agent.defaultProvider': S.provider, 'agent.approval': S.perm, 'agent.sandbox': 'seatbelt', 'agent.network': false, 'git.agentBranchPrefix': S.setPref.branchPrefix, 'git.checkoutWithChanges': BR.coMode, 'git.update': S.setPref.update, 'editor.inlineBlame': S.blame.on, 'notifications.system': S.setPref.notify, 'composer.send': S.setPref.send, 'database.result.jsonCell': S.setPref.dbJson, 'http.tree.groupBy': S.httpTreeSt.mode, 'sftp.doubleClick': S.setPref.sfDbl }, null, 2);
    openDialog({ title: 'settings.json', icon: 'file-json', width: 620, body: `<div class="muted sm">~/.omni/settings.json · 保存后立即生效；格式错误时不会保存</div><textarea class="inp mono set-json" rows="16" spellcheck="false">${esc(json)}</textarea>`, actions: [{ label: '在外部编辑器中打开', left: true, ghost: true, run: () => toast('已在 VS Code 中打开 ~/.omni/settings.json', 'ok', 'app-window') }, { label: '取消', ghost: true }, { label: '保存', primary: true, run: ov => { try { JSON.parse(ov.querySelector('.set-json').value); toast('已保存 settings.json', 'ok', 'file-json'); } catch (e) { toast('JSON 格式错误：' + esc(e.message), 'warn', 'file-json'); return false; } } }] });
  },
  wtThread: el => { closeOverlay('settings'); openThread(el.dataset.thread); },
  wtReveal: el => revealOS(wsById(el.dataset.ws)?.path || ''),
  wtNew: () => newWorktreeDialog(curProject().branch),
  wtRemove: el => { const w = wsById(el.dataset.ws); if (!w || w.kind === 'local' || w.id === S.ws) return; const ths = wsThreads(w.id); openDialog({ title: '删除 Worktree', icon: 'trash-2', width: 460, body: `<p>删除 <code>${esc(w.path)}</code>？分支 <code>${esc(w.branch)}</code> 会保留。</p>${ths.length ? `<div class="note warn">${ic('triangle-alert')}<span>${ths.length} 个线程在用这个 Worktree，删除后它们只能查看对话，不能继续修改代码。</span></div>` : ''}`, actions: [{ label: '取消', ghost: true }, { label: '删除', cls: 'danger', run: () => { removeWs(w.id); rerenderSettings(); toast(`已删除 Worktree ${esc(w.name)}`, 'ok', 'trash-2'); } }] }); },
});
Object.assign(CHG, {
  gitCoMode: el => { BR.coMode = el.value; },
  mcpToggle: el => { const m = MCPS[+el.dataset.i]; m.status = el.checked ? 'connected' : 'stopped'; rerenderSettings(); toast(`${esc(m.name)} 已${el.checked ? '启动' : '停止'}`, 'ok', 'plug'); },
});
INPUTS.setSearch = el => {
  SETQ.q = el.value.trim();
  const hits = SETQ.q ? setHits(SETQ.q) : null;
  if (hits && !hits[S.setSec]) { const first = SETTINGS_NAV.find(n => hits[n[0]]); if (first) S.setSec = first[0]; }
  setChrome(); setShowPage(S.setSec);
};
// 修改了需要「应用」的设置（没有 data-change 的输入框、下拉框、开关）→ 左侧标记，底部启用「应用」
['input', 'change'].forEach(type => document.addEventListener(type, e => {
  const t = e.target, pg = t.closest?.('#setContent .set-page');
  if (!pg || t.dataset.change || t.dataset.input || t.id === 'kmSearch') return;
  setRecalc(pg);
}));
document.addEventListener('keydown', e => { // ⌘⏎ / Ctrl+Enter = 确定
  if (isOpen('settings') && e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); ACT.setOk(); }
});

/* ---------- 工具与编辑器的更多页面（v0.7） ---------- */
const setTbl = (head, rows) => `<table class="tbl set-tbl"><thead><tr>${head.map(h => `<th>${h}</th>`).join('')}</tr></thead><tbody>${rows.map(r => `<tr>${r.map(c => `<td>${c}</td>`).join('')}</tr>`).join('')}</tbody></table>`;
const setUsage = (name, sub, used, cap, unit, color) => { const pct = cap ? Math.min(100, Math.round(used / cap * 100)) : 0; return `<div class="use-row"><div class="use-l"><b>${name}</b><span class="muted sm">${sub}</span></div><div class="use-bar ${pct >= 80 ? 'warn' : ''}"><i style="width:${pct}%;--c:${color}"></i></div><span class="use-v">${cap ? `${unit}${used.toLocaleString()} / ${unit}${cap.toLocaleString()}` : '本地 · 不计费'}</span><span class="muted sm use-p">${cap ? pct + '%' : ''}</span></div>`; };
Object.assign(SET_RENDER, {
  usage: () => setPage('用量与预算', '各模型接入本月的用量。预算只对按量计费的 API 接入生效；官方 CLI 的订阅额度以 CLI 显示为准。') +
    setCard('本月用量', `<div class="set-pad use-list">
        ${setUsage('Claude Code', '订阅 · 本周额度', 62, 100, '', '#d97757')}
        ${setUsage('公司网关 · Claude', 'API · 按量计费', 1284, 3000, '¥', '#6f8cff')}
        ${setUsage('DeepSeek', 'API · 按量计费', 172, 200, '¥', '#4cc38a')}
        ${setUsage('Ollama · qwen2.5-coder', '本地模型', 0, 0, '', '#8a8f98')}</div>`, '12 月 1 日 – 今天', `<button class="btn xs ghost" data-act="toast" data-msg="已导出本月用量明细 CSV（按线程、按模型）">${ic('download')}导出明细</button>`) +
    setCard('预算与提醒', `
      ${setRow('每月预算上限', '所有按量计费的接入合计', '<div class="row"><input class="inp sm" value="3000"><span class="muted">元</span></div>', 'usage.monthlyBudget')}
      ${setRow('达到预算的多少时提醒', '', setSel(['50%', '80%', '90%'], '80%'), 'usage.alertAt')}
      ${setRow('超出预算后', '', setSel([['warn', '提醒，继续运行'], ['pause', '暂停新线程和自动化'], ['local', '切换到本地模型']], 'warn'), 'usage.overBudget')}
      ${setRow('单个线程的 token 上限', '超过时暂停并询问是否继续，避免 Agent 陷入循环', setSel(['不限', '200K', '1M', '5M'], '1M'), 'usage.threadTokenLimit')}
      ${setRow('自动化每天的花费上限', '定时任务和工作流单独计算', '<div class="row"><input class="inp sm" value="50"><span class="muted">元</span></div>', 'usage.automationDailyLimit')}`),
  codestyle: () => setPage('代码风格与保存', '保存文件时自动执行的动作。格式化工具来自语言服务或项目配置（.editorconfig、pyproject.toml、.prettierrc），与团队的 CI 保持一致。') +
    setCard('保存时', `
      ${setRow('格式化代码', '', sw(), 'editor.formatOnSave')}
      ${setRow('只格式化修改过的行', '避免在老文件上产生大量无关的格式化改动', sw(false), 'editor.formatOnSave.modifiedOnly')}
      ${setRow('整理导入', '删除未使用的导入，按分组排序', sw(), 'editor.organizeImportsOnSave')}
      ${setRow('删除行尾空格', '', sw(), 'files.trimTrailingWhitespace')}
      ${setRow('文件末尾保留一个空行', '', sw(), 'files.insertFinalNewline')}
      ${setRow('自动保存', '', setSel([['off', '关闭'], ['focus', '切换窗口或标签时'], ['delay', '停止输入 1 秒后']], 'focus'), 'files.autoSave')}`) +
    setCard('各语言的工具', setTbl(['语言', '格式化', '导入', '检查', '来源'], [
      ['Go', setSel(['gofmt', 'gofumpt'], 'gofmt'), setSel(['goimports', 'gopls'], 'goimports'), setSel(['go vet', 'golangci-lint'], 'golangci-lint'), `<span class="muted sm">gopls</span> ${PROJ}`],
      ['Java', setSel(['google-java-format', 'IDE 内置'], 'google-java-format'), setSel(['IDE 内置'], 'IDE 内置'), setSel(['Checkstyle', '无'], 'Checkstyle'), '<span class="muted sm">.editorconfig</span>'],
      ['Python', setSel(['ruff format', 'black'], 'ruff format'), setSel(['ruff (isort)', 'isort'], 'ruff (isort)'), setSel(['ruff', 'mypy', '无'], 'ruff'), '<span class="muted sm">pyproject.toml</span>'],
      ['TypeScript', setSel(['prettier', 'eslint --fix'], 'prettier'), setSel(['eslint --fix', 'IDE 内置'], 'eslint --fix'), setSel(['eslint', 'tsc --noEmit'], 'eslint'), '<span class="muted sm">.prettierrc</span>'],
    ]), '工具不存在时在状态栏提示安装') +
    setCard('Agent', `
      ${setRow('Agent 修改代码后也执行保存动作', 'Agent 的改动和手写代码风格一致，Diff 中不会出现格式噪音', sw(), 'agent.applySaveActions')}
      ${setRow('格式化或检查失败时', '', setSel([['warn', '保存，并在问题面板提示'], ['block', '阻止保存']], 'warn'), 'editor.saveActions.onError')}`),
  run: () => setPage('运行与调试', '运行、构建、调试和测试的行为。具体的运行配置在标题栏的运行配置菜单中编辑。') +
    setCard('运行', `
      ${setRow('运行前保存所有文件', '', sw(), 'run.saveBeforeRun')}
      ${setRow('运行前构建', '', setSel([['always', '总是'], ['changed', '只在有改动时'], ['never', '从不']], 'changed'), 'run.buildBeforeRun')}
      ${setRow('再次运行同一个配置时', '', setSel([['restart', '先停止正在运行的进程'], ['parallel', '同时运行'], ['ask', '每次询问']], 'restart'), 'run.rerunPolicy')}
      ${setRow('进程退出后', '', setSel([['keep', '保留输出'], ['close', '关闭运行窗口']], 'keep'), 'run.onExit')}
      ${setRow('服务启动后打开浏览器', '运行配置检测到 HTTP 端口时', sw(false), 'run.openBrowser')}`) +
    setCard('调试', `
      ${setRow('调试器', 'Go 使用 Delve；Java、Python、Node 使用 VS Code 扩展中的调试适配器', setSel(['自动选择', 'Delve (dlv dap)', 'Delve (旧版协议)'], '自动选择'), 'debug.adapter')}
      ${setRow('在程序入口暂停', '', sw(false), 'debug.stopOnEntry')}
      ${setRow('在代码行内显示变量值', '', sw(), 'debug.inlineValues')}
      ${setRow('未捕获的异常 / panic 时暂停', '', sw(), 'debug.breakOnPanic')}
      ${setRow('Agent 可以读取调试状态', '调用栈、变量和断点可以作为上下文（# 引用断点）；Agent 不能自行继续执行', sw(), 'agent.debugContext')}`) +
    setCard('测试', `
      ${setRow('保存后运行相关测试', '只运行修改的文件所在包的测试', sw(false), 'test.runOnSave')}
      ${setRow('测试失败时', '', setSel([['notify', '只提示'], ['agent', '让 Agent 分析失败原因']], 'notify'), 'test.onFailure')}
      ${setRow('显示覆盖率', '在编辑器行号旁标出未覆盖的行', sw(), 'test.coverageGutter')}`),
  database: () => setPage('数据库', '数据库工具窗口中查询结果的显示、执行安全和 Agent 的访问权限。数据源在数据库工具窗口中管理。') +
    setCard('查询结果', `
      ${setRow('JSON / JSONB 列', '「预览」显示类型徽标和紧凑预览，点击在 JSON 查看器中按树 / 表格 / 文本展开', setSeg('dbJson', S.setPref.dbJson, [['preview', '预览 + 展开'], ['raw', '原始文本']]), 'database.result.jsonCell')}
      ${setRow('JSON 查看器默认视图', '对象数组适合「表格」', setSel([['tree', '树'], ['table', '表格'], ['text', '文本']], 'tree'), 'database.jsonViewer.defaultView')}
      ${setRow('每次获取的行数', '滚动到底部时继续加载', '<input class="inp sm" value="500">', 'database.result.pageSize')}
      ${setRow('NULL 显示为', '', '<input class="inp sm mono" value="NULL">', 'database.result.nullText')}
      ${setRow('时间显示', '', setSel(['数据库原值', '本地时区（Asia/Shanghai）', 'UTC'], '数据库原值'), 'database.result.timezone')}
      ${setRow('数字使用千位分隔符', '', sw(false), 'database.result.thousandsSeparator')}`) +
    setCard('执行与安全', `
      ${setRow('没有 LIMIT 的 SELECT 自动加上', '只影响控制台中的查询，不改 SQL 文件', setSel(['LIMIT 500', 'LIMIT 1000', '不加'], 'LIMIT 500'), 'database.autoLimit')}
      ${setRow('默认事务模式', '', setSel(['自动提交', '手动提交'], '自动提交'), 'database.transactionMode')}
      ${setRow('执行 UPDATE / DELETE 前确认', '显示预计影响的行数；没有 WHERE 时始终确认', sw(), 'database.confirmDml')}
      ${setRow('查询超时', '', setSel(['30 秒', '60 秒', '5 分钟', '不限'], '60 秒'), 'database.queryTimeout')}
      ${setRow('生产数据源只读', '环境标记为 prod 的数据源强制使用只读连接', ALWAYS)}`) +
    setCard('Agent 访问', setTbl(['环境', '默认访问级别', '查询结果发给模型前'], [
      ['<span class="env prod">prod</span>', setSel(['只读查询', '仅 Schema', '禁止'], '只读查询'), setSel(['脱敏后发送', '只发送行数和列名', '原样发送'], '脱敏后发送')],
      ['<span class="env">staging</span>', setSel(['读写（需审批）', '只读查询', '仅 Schema'], '读写（需审批）'), setSel(['原样发送', '脱敏后发送'], '原样发送')],
      ['<span class="env">local</span>', setSel(['读写', '读写（需审批）', '只读查询'], '读写'), setSel(['原样发送', '脱敏后发送'], '原样发送')],
    ]) + setRow(`脱敏的列 ${PROJ}`, '结果中这些列的值在发给模型前替换为 ***；支持通配符', setChips(['phone', 'id_card', 'email', 'address', '*_token', '*_secret']), 'database.agent.maskColumns'), '每个数据源可以在数据源设置中单独覆盖'),
  http: () => setPage('HTTP 客户端', '.http 请求文件、环境与网络。环境保存在项目的 http-client.env.json，机密变量的值在系统钥匙串中。') +
    setCard('请求文件', `
      ${setRow('文件树默认分组', 'HTTP 客户端左侧的请求文件树', setSeg('httpTree', S.httpTreeSt.mode, [['dir', '按目录'], ['file', '按文件']]), 'http.tree.groupBy')}
      ${setRow(`扫描范围 ${PROJ}`, '在这些位置查找 .http / .rest 文件', setChips(['api/**', 'test/http/**', '**/*.rest']), 'http.scan.include')}
      ${setRow('在文件树中显示请求的最近状态', '', sw(), 'http.tree.showStatus')}`) +
    setCard('环境', `
      ${setRow(`默认环境 ${PROJ}`, '打开项目时使用', setSel(HTTP.envs.map(e => [e.id, e.name]), HTTP.env), 'http.defaultEnv')}
      ${setRow('环境文件', '<code>http-client.env.json</code>（公共）· <code>http-client.private.env.json</code>（机密，不提交）', `<button class="btn sm" data-act="httpVars">${ic('braces')}管理环境与变量…</button>`)}
      ${setRow('向生产环境发送写请求前确认', 'Agent 在生产环境只能发送 GET 请求', ALWAYS)}`) +
    setCard('网络', `
      ${setRow('请求超时', '', setSel(['10 秒', '30 秒', '60 秒'], '30 秒'), 'http.timeout')}
      ${setRow('跟随重定向', '', sw(), 'http.followRedirects')}
      ${setRow('校验 SSL 证书', '使用自签名证书的内部服务可以关闭', sw(), 'http.verifySsl')}
      ${setRow('代理', '', setSel(['跟随系统', '不使用', '自定义…'], '跟随系统'), 'http.proxy')}
      ${setRow('保存 Cookie', '同一环境的请求之间共享 Cookie', sw(), 'http.cookies')}`) +
    setCard('响应', `
      ${setRow('响应历史', '保存在 ~/.omni/http-history', setSel(['最近 50 次', '最近 200 次', '不保存'], '最近 50 次'), 'http.history')}
      ${setRow('JSON 响应自动格式化', '', sw(), 'http.response.formatJson')}
      ${setRow('响应体超过多大时折叠', '', setSel(['1 MB', '5 MB', '20 MB'], '5 MB'), 'http.response.foldSize')}`),
  ssh: () => setPage('SSH 与 SFTP', '远程主机的连接、SFTP 文件浏览和 Agent 在主机上的权限。主机列表可以从 ~/.ssh/config 导入。') +
    setCard('连接', `
      ${setRow('配置来源', '<code>~/.ssh/config</code> · 6 台主机', `<button class="btn sm" data-act="toast" data-msg="已从 ~/.ssh/config 导入 6 台主机">${ic('download')}重新导入</button>`)}
      ${setRow('认证方式', '', setSel(['SSH Agent（推荐）', '密钥文件', '密码（保存在钥匙串）'], 'SSH Agent（推荐）'), 'ssh.auth')}
      ${setRow('保持连接', '每 30 秒发送一次 keepalive', sw(), 'ssh.keepAlive')}
      ${setRow('断线后自动重连', '', sw(), 'ssh.reconnect')}`) +
    setCard('SFTP', `
      ${setRow('双击文件时', '双击目录总是进入目录', setSeg('sfDbl', S.setPref.sfDbl, [['preview', '只读预览'], ['download', '下载']]), 'sftp.doubleClick')}
      ${setRow('默认显示隐藏文件', '以 . 开头的文件和目录', sw(false), 'sftp.showHidden')}
      ${setRow('下载位置', '', '<input class="inp mono" value="~/Downloads">', 'sftp.downloadDir')}
      ${setRow('遇到同名文件', '上传或下载时', setSel([['ask', '每次询问'], ['keep', '保留两者（自动改名）'], ['overwrite', '覆盖']], 'keep'), 'sftp.conflict')}
      ${setRow('同时传输的文件数', '', setSel(['1', '2', '4'], '2'), 'sftp.parallel')}
      ${setRow('下载目录时', '', setSel([['tar', '在服务器上打包为 .tar.gz 再下载'], ['each', '逐个文件下载']], 'tar'), 'sftp.downloadFolder')}`) +
    setCard('安全', `
      ${setRow('生产主机上的写操作需要确认', '上传、删除、重命名、修改权限；每次确认并记录审计日志', ALWAYS)}
      ${setRow('新主机的 Agent 策略', '每台主机可以单独设置', setSel(['只读命令白名单', '需审批', '仅端口转发', '禁止'], '需审批'), 'ssh.agentPolicy')}
      ${setRow('记录操作审计日志', '保存在 ~/.omni/logs/ssh-audit.log', sw(), 'ssh.audit')}`),
});
