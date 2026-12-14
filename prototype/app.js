/* Omni · Agent-first IDE 原型 —— 核心：状态、布局、线程、菜单、快捷键、搜索、设置 */
'use strict';

/* ================= 基础工具 ================= */
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => Array.from(r.querySelectorAll(s));
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const ic = (n, c = '') => `<i data-lucide="${n}" class="ic ${c}"></i>`;
const sleep = ms => new Promise(r => setTimeout(r, ms));
const IS_MAC = /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent);
const frag = html => { const t = document.createElement('template'); t.innerHTML = html.trim(); return t.content.firstElementChild; };
const base = p => p.split('/').pop();
const dir = p => p.split('/').slice(0, -1).join('/');
const slug = p => p.replace(/[^\w]+/g, '-');
const isTyping = t => !!t && (['INPUT', 'TEXTAREA', 'SELECT'].includes(t.tagName) || t.isContentEditable);

let iconRaf = 0;
function icons() {
  if (iconRaf) return;
  iconRaf = requestAnimationFrame(() => {
    iconRaf = 0;
    if (!window.lucide) return;
    lucide.createIcons({ attrs: { 'stroke-width': 1.75 } });
    document.querySelectorAll('svg[data-lucide]').forEach(s => s.removeAttribute('data-lucide'));
  });
}

function fuzzy(q, s) {
  q = String(q).toLowerCase(); s = String(s).toLowerCase();
  if (!q) return true;
  let i = 0;
  for (const ch of s) { if (ch === q[i]) i++; if (i === q.length) return true; }
  return false;
}
function hlMatch(label, q) {
  if (!q) return esc(label);
  q = q.toLowerCase(); let i = 0, out = '';
  for (const ch of label) { if (i < q.length && ch.toLowerCase() === q[i]) { out += `<b>${esc(ch)}</b>`; i++; } else out += esc(ch); }
  return out;
}

/* ================= 状态 ================= */
const S = {
  project: 'order-service', view: 'thread', thread: 't1',
  ws: 'order-service@omni-wt-refund', wsLock: false, chBy: '',   // 右侧 IDE 当前的工作区；锁定后切换线程时不跟随（见 workspace.js）
  tool: 'editor', lastTool: 'changes', ideOpen: true, sidebarOpen: true,
  keymap: IS_MAC ? 'mac' : 'win', customKeys: {},
  provider: 'claude', model: 'claude-opus-5-5', effort: '高', perm: 'ask', env: 'worktree',
  expanded: new Set(['order-service', 'admin-web']),
  ctx: { main: [], nt: [] },
  menu: null, se: null, sw: null, capture: null, setSec: 'models',
  // 编辑器
  openFiles: ['internal/refund/calc.go', 'internal/refund/calc_test.go', 'internal/refund/handler.go'],
  activeFile: 'internal/refund/calc.go', cursorLine: 27, treeOpen: true,
  openDirs: new Set(['internal', 'internal/refund']),
  recent: ['internal/refund/calc.go', 'internal/refund/calc_test.go', 'internal/refund/handler.go', 'AGENTS.md', 'api/orders.http', 'go.mod'],
  navStack: [],
  bps: { 'internal/refund/calc.go': new Set([20, 27]) },
  debug: null, running: false,
  staged: new Set(), collapsedDiff: new Set(), diffMode: 'unified',
  commitMsg: 'fix(refund): 使用 decimal 按比例分摊部分退款金额\n\n- CalcRefund 改用 shopspring/decimal，比例保留 16 位并 Round(2)\n- 新增部分退款 / 全额 / 多件 / 优惠券分摊用例',
  // 数据库 / SSH / HTTP / 终端
  dbSrc: 'pg', dbOpen: new Set(['pg', 'pg/public']), sql: DB.query, dbResult: null, dbRunning: false,
  sshHost: 'p1', sshTab: '终端',
  httpEnv: 'dev', httpResp: null, httpLoading: -1, httpTab: '响应体',
  termTab: 'local', termTabs: [{ id: 'local', label: 'Local', icon: 'laptop' }, { id: 'wt', label: 'omni-wt-refund', icon: 'git-fork' }],
  selCommit: 'a3f91c2',
  // 视图
  autoTab: 'sched', extTab: 'vscode', extSel: 'golang.go', extQ: '',
  wf: { id: 'wf1', sel: null, z: 0.9, px: 30, py: 16, running: false, status: {}, edgeState: {}, logs: [], logOpen: false, fitted: false, counts: {} },
};
const curProject = () => PROJECTS.find(p => p.id === S.project);
const curThread = () => THREADS.find(t => t.id === S.thread);

/* ================= 模型 / 通用片段 ================= */
const prov = id => PROVIDERS.find(p => p.id === id) || PROVIDERS[0];
const modelLabel = (pid, mid) => { const m = prov(pid).models.find(x => x.id === mid); return m ? m.label : mid; };
const pvDot = (p, cls = '') => `<span class="pv-dot ${cls}" style="--c:${p.color}">${esc(p.letter)}</span>`;
const modelChip = (pid, mid) => { const p = prov(pid); return `<span class="model-chip">${pvDot(p, 'xs')}<span>${esc(p.name)}</span><b>${esc(modelLabel(pid, mid))}</b></span>`; };
const diffStat = (a, d) => `<span class="diffstat"><b class="add">+${a}</b><b class="del">−${d}</b></span>`;
const projTile = (p, cls = '') => `<span class="proj-tile ${cls}" style="--c:${p.color}">${p.abbr}</span>`;
const PERMS = {
  ro: { label: '只读', icon: 'eye', hint: '只能读取文件、执行只读命令' },
  ask: { label: '需批准', icon: 'shield', hint: '编辑文件自动；命令、网络与推送需批准' },
  auto: { label: '自动', icon: 'shield-check', hint: 'Worktree 内全部自动，推送与生产资源仍需批准' },
  full: { label: '完全访问', icon: 'shield-off', hint: '不再询问（谨慎使用）' },
};
const ENVS = { local: ['本地', 'laptop'], worktree: ['Worktree', 'git-fork'], cloud: ['云端', 'cloud'] };
const CTX_ICON = { file: 'file-code', db: 'database', ssh: 'server', http: 'globe', bp: 'circle-dot', sel: 'text-cursor', git: 'git-branch', term: 'square-terminal', dbg: 'bug', wf: 'workflow', img: 'image' };

function fileIcon(p) {
  const e = p.endsWith('.go') ? ['file-code', 'fi-go'] : p.endsWith('.http') ? ['globe', 'fi-http'] : p.endsWith('.md') ? ['file-text', 'fi-md']
    : p.endsWith('.mod') ? ['package', 'fi-mod'] : /Makefile$/.test(p) ? ['hammer', 'fi-mk'] : /\.tsx?$/.test(p) ? ['file-code', 'fi-ts']
    : p.endsWith('.java') ? ['coffee', 'fi-java'] : /\.kts?$/.test(p) ? ['file-code', 'fi-kt'] : p.endsWith('.py') ? ['file-code', 'fi-py'] : /\.m?jsx?$/.test(p) ? ['file-code', 'fi-js']
    : p.endsWith('.sh') ? ['square-terminal', 'fi-sh'] : /\.(ya?ml|toml)$/.test(p) ? ['file-cog', 'fi-cfg'] : p.endsWith('.json') ? ['braces', 'fi-json'] : ['file', ''];
  return ic(e[0], 'fi ' + e[1]);
}

function parseDiff(d) {
  const rows = []; let o = 0, n = 0;
  for (const raw of d.text.split('\n')) {
    if (raw.startsWith('@@')) { const m = raw.match(/-(\d+)(?:,\d+)? \+(\d+)/); o = +m[1]; n = +m[2]; rows.push({ k: 'h', text: raw }); continue; }
    if (raw.startsWith('!')) { const [who, txt] = raw.slice(1).split('|'); rows.push({ k: 'c', who, text: txt }); continue; }
    const k = raw[0] === '+' ? 'a' : raw[0] === '-' ? 'd' : ' ';
    const text = tabify(raw.slice(1));
    if (k === 'a') rows.push({ k, n: n++, text });
    else if (k === 'd') rows.push({ k, o: o++, text });
    else rows.push({ k, o: o++, n: n++, text });
  }
  return rows;
}
function diffCount(d) { let a = 0, x = 0; parseDiff(d).forEach(r => { if (r.k === 'a') a++; if (r.k === 'd') x++; }); return [a, x]; }
function totalDiff() { return DIFFS.reduce((s, d) => { const [a, x] = diffCount(d); return [s[0] + a, s[1] + x]; }, [0, 0]); }
function editStat(b) { if (b.add != null) return [b.add, b.del]; const d = DIFFS.find(x => x.file === b.file); return d ? diffCount(d) : [0, 0]; }

/* ================= 快捷键 ================= */
const MOD_ORDER = ['Ctrl', 'Alt', 'Shift', 'Meta'];
const MAC_SYM = { Ctrl: '⌃', Alt: '⌥', Shift: '⇧', Meta: '⌘' };
const KEY_MAC = { Enter: '⏎', Backspace: '⌫', Escape: '⎋', ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→', Slash: '/', Comma: ',', Period: '.', BracketLeft: '[', BracketRight: ']', Backquote: '`', Semicolon: ';', Tab: '⇥', Space: '␣', Backslash: '\\', Delete: '⌦', Quote: "'" };
const KEY_WIN = { Enter: 'Enter', Backspace: 'Backspace', Escape: 'Esc', ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→', Slash: '/', Comma: ',', Period: '.', BracketLeft: '[', BracketRight: ']', Backquote: '`', Semicolon: ';', Tab: 'Tab', Space: 'Space', Backslash: '\\', Quote: "'" };

function normCombo(c) {
  if (!c || c === 'Shift Shift') return c;
  const parts = c.split('+'); const key = parts.pop();
  return [...MOD_ORDER.filter(m => parts.includes(m)), key].join('+');
}
function fmtKey(combo, km = S.keymap) {
  if (!combo) return '';
  if (combo === 'Shift Shift') return km === 'mac' ? '⇧⇧' : 'Shift Shift';
  const parts = combo.split('+'); const key = parts.pop();
  if (km === 'mac') return MOD_ORDER.filter(m => parts.includes(m)).map(m => MAC_SYM[m]).join('') + (KEY_MAC[key] ?? key);
  return [...MOD_ORDER.filter(m => parts.includes(m)).map(m => m === 'Meta' ? 'Win' : m), KEY_WIN[key] ?? key].join('+');
}
const kbdHtml = (combo, km) => combo ? `<kbd>${esc(fmtKey(combo, km))}</kbd>` : '';

const KEYMAP = [
  // 导航
  { id: 'searchEverywhere', cat: '导航', label: '随处搜索', mac: 'Shift Shift', win: 'Shift Shift', run: () => openSearch('all', $('#seInput')?.value || '') },
  { id: 'findAction', cat: '导航', label: '查找操作', mac: 'Meta+Shift+A', win: 'Ctrl+Shift+A', run: () => openSearch('actions') },
  { id: 'recentFiles', cat: '导航', label: '最近的文件', mac: 'Meta+E', win: 'Ctrl+E', run: () => openSwitcher() },
  { id: 'gotoClass', cat: '导航', label: '转到类型', mac: 'Meta+O', win: 'Ctrl+N', run: () => openSearch('classes') },
  { id: 'gotoFile', cat: '导航', label: '转到文件', mac: 'Meta+Shift+O', win: 'Ctrl+Shift+N', run: () => openSearch('files') },
  { id: 'gotoSymbol', cat: '导航', label: '转到符号', mac: 'Meta+Alt+O', win: 'Ctrl+Alt+Shift+N', run: () => openSearch('symbols') },
  { id: 'findInFiles', cat: '导航', label: '在文件中查找', mac: 'Meta+Shift+F', win: 'Ctrl+Shift+F', run: () => openSearch('text') },
  { id: 'fileStructure', cat: '导航', label: '文件结构', mac: 'Meta+F12', win: 'Ctrl+F12', run: () => fileStructure() },
  { id: 'gotoDecl', cat: '导航', label: '转到声明或用法', mac: 'Meta+B', win: 'Ctrl+B', run: () => gotoDecl() },
  { id: 'gotoImpl', cat: '导航', label: '转到实现', mac: 'Meta+Alt+B', win: 'Ctrl+Alt+B', run: () => gotoImpl() },
  { id: 'gotoSuper', cat: '导航', label: '转到超方法 / 接口方法', mac: 'Meta+U', win: 'Ctrl+U', run: () => gotoSuper() },
  { id: 'gotoTypeDecl', cat: '导航', label: '转到类型声明', mac: 'Meta+Shift+B', win: 'Ctrl+Shift+B', run: () => gotoTypeDecl() },
  { id: 'quickDef', cat: '导航', label: '快速定义', mac: 'Alt+Space', win: 'Ctrl+Shift+I', run: () => quickDef() },
  { id: 'findUsages', cat: '导航', label: '查找用法（查找工具窗口）', mac: 'Alt+F7', win: 'Alt+F7', run: () => findUsages() },
  { id: 'showUsages', cat: '导航', label: '显示用法（弹出列表）', mac: 'Meta+Alt+F7', win: 'Ctrl+Alt+F7', run: () => showUsages() },
  { id: 'highlightUsages', cat: '导航', label: '高亮文件中的用法', mac: 'Meta+Shift+F7', win: 'Ctrl+Shift+F7', run: () => highlightUsages() },
  { id: 'fdNext', cat: '导航', label: '下一处用法', mac: 'Meta+Alt+ArrowDown', win: 'Ctrl+Alt+ArrowDown', run: () => fdStep(1, true) },
  { id: 'fdPrev', cat: '导航', label: '上一处用法', mac: 'Meta+Alt+ArrowUp', win: 'Ctrl+Alt+ArrowUp', run: () => fdStep(-1, true) },
  { id: 'navBack', cat: '导航', label: '后退', mac: 'Meta+BracketLeft', win: 'Ctrl+Alt+ArrowLeft', run: () => navBack() },
  { id: 'navForward', cat: '导航', label: '前进', mac: 'Meta+BracketRight', win: 'Ctrl+Alt+ArrowRight', run: () => navForward() },
  // 编辑
  { id: 'commentLine', cat: '编辑', label: '使用行注释进行注释', mac: 'Meta+Slash', win: 'Ctrl+Slash', run: () => editLine('comment') },
  { id: 'dupLine', cat: '编辑', label: '复制行', mac: 'Meta+D', win: 'Ctrl+D', run: () => editLine('dup') },
  { id: 'deleteLine', cat: '编辑', label: '删除行', mac: 'Meta+Backspace', win: 'Ctrl+Y', run: () => editLine('del') },
  { id: 'reformat', cat: '编辑', label: '重新格式化代码 (gofmt)', mac: 'Meta+Alt+L', win: 'Ctrl+Alt+L', run: () => toast(`已使用 gofmt 重新格式化 ${base(S.activeFile)}`, 'ok', 'wand-sparkles') },
  { id: 'intentions', cat: '编辑', label: '显示意图操作 / 快速修复', mac: 'Alt+Enter', win: 'Alt+Enter', run: () => showIntentions() },
  { id: 'rename', cat: '编辑', label: '重命名…', mac: 'Shift+F6', win: 'Shift+F6', run: () => renameDialog() },
  // 运行与调试
  { id: 'run', cat: '运行与调试', label: '运行', mac: 'Ctrl+R', win: 'Shift+F10', run: () => runConfig() },
  { id: 'debug', cat: '运行与调试', label: '调试', mac: 'Ctrl+D', win: 'Shift+F9', run: () => debugConfig() },
  { id: 'runPopup', cat: '运行与调试', label: '运行…（选择配置）', mac: 'Ctrl+Alt+R', win: 'Alt+Shift+F10', run: () => runMenu($('#runConfig')) },
  { id: 'editRunCfg', cat: '运行与调试', label: '编辑运行 / 调试配置…', mac: '', win: '', run: () => openRunConfigs() },
  { id: 'stop', cat: '运行与调试', label: '停止', mac: 'Meta+F2', win: 'Ctrl+F2', run: () => stopDebug() },
  { id: 'stepOver', cat: '运行与调试', label: '步过', mac: 'F8', win: 'F8', run: () => dbgStep('over') },
  { id: 'stepInto', cat: '运行与调试', label: '步入', mac: 'F7', win: 'F7', run: () => dbgStep('into') },
  { id: 'stepOut', cat: '运行与调试', label: '步出', mac: 'Shift+F8', win: 'Shift+F8', run: () => dbgStep('out') },
  { id: 'resume', cat: '运行与调试', label: '恢复程序', mac: 'Meta+Alt+R', win: 'F9', run: () => dbgResume() },
  { id: 'toggleBp', cat: '运行与调试', label: '切换行断点', mac: 'Meta+F8', win: 'Ctrl+F8', run: () => toggleBp(S.activeFile, S.cursorLine) },
  { id: 'evaluate', cat: '运行与调试', label: '计算表达式…', mac: 'Alt+F8', win: 'Alt+F8', run: () => evaluateDialog() },
  // 版本控制
  { id: 'commit', cat: '版本控制', label: '提交…', mac: 'Meta+K', win: 'Ctrl+K', run: () => { setTool('changes', true); setTimeout(() => $('#commitMsg')?.focus(), 60); } },
  { id: 'push', cat: '版本控制', label: '推送…', mac: 'Meta+Shift+K', win: 'Ctrl+Shift+K', run: () => pushDialog() },
  { id: 'update', cat: '版本控制', label: '更新项目', mac: 'Meta+T', win: 'Ctrl+T', run: () => updateProject() },
  { id: 'vcsPopup', cat: '版本控制', label: 'VCS 操作弹窗', mac: 'Ctrl+V', win: 'Alt+Backquote', run: () => vcsPopup() },
  { id: 'branches', cat: '版本控制', label: '分支…', mac: '', win: '', run: () => branchMenu($('#branchWidget')) },
  // 工具窗口
  { id: 'tw.editor', cat: '工具窗口', label: '项目 / 编辑器', mac: 'Meta+1', win: 'Alt+1', run: () => setTool('editor') },
  { id: 'tw.changes', cat: '工具窗口', label: '变更 / 提交', mac: 'Meta+0', win: 'Alt+0', run: () => setTool('changes') },
  { id: 'tw.git', cat: '工具窗口', label: 'Git', mac: 'Meta+9', win: 'Alt+9', run: () => setTool('git') },
  { id: 'tw.debug', cat: '工具窗口', label: '调试', mac: 'Meta+5', win: 'Alt+5', run: () => setTool('debug') },
  { id: 'tw.database', cat: '工具窗口', label: '数据库', mac: '', win: '', run: () => setTool('database') },
  { id: 'tw.ssh', cat: '工具窗口', label: 'SSH 远程主机', mac: '', win: '', run: () => setTool('ssh') },
  { id: 'tw.http', cat: '工具窗口', label: 'HTTP 客户端', mac: '', win: '', run: () => setTool('http') },
  { id: 'tw.find', cat: '工具窗口', label: '查找（用法）', mac: 'Meta+3', win: 'Alt+3', run: () => setTool('find') },
  { id: 'tw.terminal', cat: '工具窗口', label: '终端', mac: 'Alt+F12', win: 'Alt+F12', run: () => setTool('terminal') },
  { id: 'hideAll', cat: '工具窗口', label: '隐藏所有工具窗口（专注模式）', mac: 'Meta+Shift+F12', win: 'Ctrl+Shift+F12', run: () => hideAll() },
  { id: 'hideActive', cat: '工具窗口', label: '隐藏活动工具窗口', mac: 'Shift+Escape', win: 'Shift+Escape', run: () => hideActive() },
  { id: 'maxTool', cat: '工具窗口', label: '最大化 / 还原工具窗口', mac: 'Meta+Shift+Quote', win: 'Ctrl+Shift+Quote', run: () => toggleMax(S.tool) },
  { id: 'toggleBottom', cat: '工具窗口', label: '显示 / 隐藏底部工具窗口', mac: '', win: '', run: () => toggleBottom() },
  { id: 'moveTool', cat: '工具窗口', label: '移动当前工具窗口到…（底部 / 右侧 / 浮动）', mac: '', win: '', run: () => twMenu(null, S.tool) },
  { id: 'resetLayout', cat: '工具窗口', label: '恢复默认布局', mac: '', win: '', run: () => resetLayout() },
  { id: 'preset.ide', cat: '工具窗口', label: '布局：IDE 优先（收起 Agent）', mac: '', win: '', run: () => applyPreset('ide') },
  { id: 'preset.debug', cat: '工具窗口', label: '布局：调试（编辑器 + 底部调试）', mac: '', win: '', run: () => applyPreset('debug') },
  { id: 'preset.balanced', cat: '工具窗口', label: '布局：均衡', mac: '', win: '', run: () => applyPreset('balanced') },
  { id: 'lastTool', cat: '工具窗口', label: '跳转到上一个工具窗口', mac: 'F12', win: 'F12', run: () => setTool(S.lastTool || 'editor', true) },
  // Agent
  { id: 'newThread', cat: 'Agent', label: '新建 Agent 线程', mac: 'Meta+N', win: 'Ctrl+Alt+N', note: '编辑器获得焦点时为「生成…」', run: () => newThread(true) },
  { id: 'askAgent', cat: 'Agent', label: '向 Agent 提问（附带选区 / 光标上下文）', mac: 'Meta+I', win: 'Ctrl+I', run: () => askAgent() },
  { id: 'switchModel', cat: 'Agent', label: '切换 Agent / 模型', mac: 'Ctrl+Alt+M', win: 'Ctrl+Alt+Shift+M', run: () => modelMenu($('.composer .cmp-model')) },
  { id: 'approve', cat: 'Agent', label: '批准 Agent 的待处理请求', mac: 'Meta+Shift+Enter', win: 'Ctrl+Shift+Enter', run: () => approvePending() },
  { id: 'interrupt', cat: 'Agent', label: '中断正在运行的 Agent', mac: 'Meta+Period', win: 'Ctrl+Period', run: () => interruptAgent() },
  { id: 'openWorkflows', cat: 'Agent', label: '打开工作流画布', mac: 'Ctrl+Alt+W', win: 'Ctrl+Alt+W', run: () => setView('workflows') },
  { id: 'openAutomations', cat: 'Agent', label: '打开自动化', mac: 'Ctrl+Alt+A', win: 'Ctrl+Alt+Shift+A', run: () => setView('automations') },
  { id: 'toggleSidebar', cat: 'Agent', label: '显示 / 隐藏线程侧栏', mac: 'Ctrl+Alt+S', win: 'Ctrl+Alt+Shift+B', run: () => toggleSidebar() },
  { id: 'toggleAgent', cat: 'Agent', label: '收起 / 展开 Agent 面板', mac: 'Ctrl+Alt+P', win: 'Ctrl+Alt+Shift+P', run: () => setAgent(!S.agentOpen) },
  { id: 'openAgentsMd', cat: 'Agent', label: '打开 AGENTS.md（项目指令）', mac: '', win: '', run: () => openFile('AGENTS.md') },
  { id: 'newWorkflow', cat: 'Agent', label: '新建工作流', mac: '', win: '', run: () => { setView('workflows'); newWorkflow(); } },
  { id: 'newAutomation', cat: 'Agent', label: '新建自动化…', mac: '', win: '', run: () => { setView('automations'); newAutomationDialog(); } },
  // 通用
  { id: 'settings', cat: '通用', label: '设置…', mac: 'Meta+Comma', win: 'Ctrl+Alt+S', run: () => openSettings() },
  { id: 'cheat', cat: '通用', label: '快捷键速查', mac: 'Shift+Slash', win: 'Shift+Slash', run: () => openCheat() },
  { id: 'switchProject', cat: '通用', label: '切换项目…', mac: '', win: '', run: () => wsMenu($('#projectWidget')) },
  { id: 'manageModels', cat: '通用', label: '管理模型接入（CLI / API Key）…', mac: '', win: '', run: () => openSettings('models') },
  { id: 'extensions', cat: '通用', label: '安装 VS Code 扩展…', mac: '', win: '', run: () => setView('extensions') },
  { id: 'addDataSource', cat: '通用', label: '添加数据源…', mac: '', win: '', run: () => addDataSourceDialog() },
  { id: 'toggleTheme', cat: '通用', label: '切换浅色 / 深色主题', mac: '', win: '', run: () => toggleTheme() },
  { id: 'appearance', cat: '通用', label: '外观与布局设置…', mac: '', win: '', run: () => openSettings('appearance') },
];
const TOOLS = [
  { id: 'editor', icon: 'folder-tree', label: '项目 / 编辑器' },
  { id: 'changes', icon: 'git-compare', label: '变更 / 审查' },
  { id: 'git', icon: 'git-branch', label: 'Git' },
  { id: 'debug', icon: 'bug', label: '调试' },
  { id: 'database', icon: 'database', label: '数据库' },
  { id: 'ssh', icon: 'server', label: 'SSH 远程主机' },
  { id: 'http', icon: 'globe', label: 'HTTP 客户端' },
  { id: 'find', icon: 'search-code', label: '查找' },
  { id: 'terminal', icon: 'square-terminal', label: '终端' },
];

function keyOf(x) {
  const a = typeof x === 'string' ? KEYMAP.find(k => k.id === x) : x;
  if (!a) return '';
  const c = S.customKeys[a.id]?.[S.keymap];
  return c !== undefined ? c : (a[S.keymap] || '');
}
function findAction(combo) { return KEYMAP.find(a => { const k = keyOf(a); return k && k !== 'Shift Shift' && normCombo(k) === combo; }); }
function keyConflicts() {
  const m = {};
  KEYMAP.forEach(a => { const k = keyOf(a); if (k) (m[normCombo(k)] ||= []).push(a.id); });
  return m;
}
const PUNCT = { '/': 'Slash', '?': 'Slash', ',': 'Comma', '<': 'Comma', '.': 'Period', '>': 'Period', '[': 'BracketLeft', '{': 'BracketLeft', ']': 'BracketRight', '}': 'BracketRight', '`': 'Backquote', '~': 'Backquote', ';': 'Semicolon', ':': 'Semicolon', '\\': 'Backslash', '|': 'Backslash', ' ': 'Space', "'": 'Quote', '"': 'Quote' };
function keyName(e) {
  const c = e.code || '';
  if (/^Key[A-Z]$/.test(c)) return c.slice(3);
  if (/^Digit\d$/.test(c)) return c.slice(5);
  if (/^Numpad\d$/.test(c)) return c.slice(6);
  if (/^F\d{1,2}$/.test(c)) return c;
  if (/^(Shift|Control|Alt|Meta|OS)(Left|Right)?$/.test(c) || c === 'CapsLock' || ['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) return null;
  if (c === 'NumpadEnter') return 'Enter';
  if (!c) { const k = e.key || ''; return PUNCT[k] || (k.length === 1 ? k.toUpperCase() : k) || null; }
  return c;
}
function comboOf(e) {
  const k = keyName(e); if (!k) return null;
  const m = []; if (e.ctrlKey) m.push('Ctrl'); if (e.altKey) m.push('Alt'); if (e.shiftKey) m.push('Shift'); if (e.metaKey) m.push('Meta');
  return [...m, k].join('+');
}
function trigger(id, fromKey) {
  const a = KEYMAP.find(x => x.id === id); if (!a) return;
  if (fromKey) showHud(a.label, keyOf(a));
  try { a.run && a.run(); } catch (err) { console.error(err); }
}

/* ================= 提示 / HUD / Tooltip ================= */
function toast(msg, kind = 'info', icon) {
  const ico = icon || { ok: 'circle-check', warn: 'triangle-alert', err: 'circle-x', info: 'info' }[kind];
  const t = frag(`<div class="toast ${kind}">${ic(ico)}<div class="toast-msg">${msg}</div></div>`);
  $('#toasts').append(t); icons();
  setTimeout(() => t.classList.add('out'), 3400); setTimeout(() => t.remove(), 3800);
}
let hudTimer;
function showHud(label, combo) {
  const h = $('#hud');
  h.innerHTML = `<span>${esc(label)}</span>${combo ? kbdHtml(combo) : ''}`;
  h.classList.add('show'); clearTimeout(hudTimer);
  hudTimer = setTimeout(() => h.classList.remove('show'), 1500);
}
function initTooltips() {
  const tip = $('#tip'); let cur = null, timer;
  document.addEventListener('mouseover', e => {
    const el = e.target.closest('[data-tip]');
    if (el === cur) return; cur = el; clearTimeout(timer); tip.classList.remove('show');
    if (!el) return;
    timer = setTimeout(() => {
      if (!document.body.contains(el)) return;
      tip.textContent = el.dataset.tip; tip.classList.add('show');
      const r = el.getBoundingClientRect(), tw = tip.offsetWidth, th = tip.offsetHeight;
      let x, y;
      if (el.dataset.tipPos === 'left') { x = r.left - tw - 8; y = r.top + r.height / 2 - th / 2; }
      else if (el.dataset.tipPos === 'right') { x = r.right + 8; y = r.top + r.height / 2 - th / 2; }
      else { x = r.left + r.width / 2 - tw / 2; y = r.bottom + 6; if (y + th > innerHeight - 4) y = r.top - th - 6; }
      tip.style.left = Math.max(4, Math.min(x, innerWidth - tw - 4)) + 'px'; tip.style.top = Math.max(4, y) + 'px';
    }, 380);
  });
  document.addEventListener('mousedown', () => { clearTimeout(timer); tip.classList.remove('show'); cur = null; });
}

/* ================= 菜单 / 弹出层 ================= */
/* 菜单项：{ icon, label, text, hint, kbd, checked, disabled, danger, accent, run }
   · sub：二级菜单（数组或返回数组的函数），悬停 / 单击 / → 打开，← 返回
   · { group, label }：可折叠的分组标题；条目用 grp 指明所属分组（嵌套写成 'local>feat'）；搜索时自动展开有匹配项的分组
   · star / onStar：行首的收藏星标；keep：执行后不关闭菜单；indent：缩进层级
   · opt.match(q, text)：自定义匹配（默认模糊匹配）；opt.tools：搜索框右侧的图标按钮 [{ icon, tip, run(st, btn) }]；opt.groups：折叠状态（Set，可跨次打开保留）；opt.onClose */
function openMenu(anchor, items, opt = {}) {
  closeMenu();
  const st = menuBuild(items, opt, null);
  document.body.append(st.el);
  placeMenu(st.el, anchor, opt);
  S.menu = st;
  if (st.inp) setTimeout(() => st.inp.focus(), 0);
  return st;
}
const menuGrpPath = g => g.split('>').map((_, i, a) => a.slice(0, i + 1).join('>'));
function menuBuild(items, opt, parent) {
  const m = frag(`<div class="menu ${opt.cls || ''}${parent ? ' sub' : ''}" role="menu"></div>`);
  if (opt.width) m.style.width = opt.width + 'px';
  if (opt.title) m.append(frag(`<div class="menu-title">${opt.title}</div>`));
  const st = { el: m, idx: -1, rows: [], keepFocus: !!opt.keepFocus, parent, child: null, opt, q: '', groups: opt.groups || new Set(), timer: 0 };
  if (opt.search) {
    const box = frag(`<div class="menu-search">${ic('search')}<input placeholder="${esc(opt.search)}" spellcheck="false">${(opt.tools || []).map((t, i) => `<button class="icon-btn xs mi-tool" data-i="${i}" data-tip="${esc(t.tip)}">${ic(t.icon)}</button>`).join('')}</div>`);
    box.querySelectorAll('.mi-tool').forEach(btn => {
      btn.addEventListener('mousedown', e => e.preventDefault());
      btn.addEventListener('click', e => { e.stopPropagation(); opt.tools[+btn.dataset.i].run(st, btn); });
    });
    m.append(box); st.inp = box.querySelector('input');
    st.inp.addEventListener('input', () => st.build(st.inp.value.trim()));
  }
  const list = frag('<div class="menu-list"></div>'); m.append(list);
  const setIdx = i => { st.idx = i; st.rows.forEach((r, j) => r.classList.toggle('sel', j === i)); st.rows[i]?.scrollIntoView({ block: 'nearest' }); };
  st.setIdx = setIdx;
  const hidden = g => !!g && menuGrpPath(g).some(x => st.groups.has(x));
  st.toggleGroup = (g, open) => { const i = st.idx; (open ?? st.groups.has(g)) ? st.groups.delete(g) : st.groups.add(g); st.build(st.q, i); };
  st.build = (q = '', keepIdx, keepChild) => {
    st.q = q; if (!keepChild) menuCloseSub(st);
    const all = (typeof items === 'function' ? items() : items).filter(Boolean);
    let vis;
    if (q) {
      const hit = new Set(all.filter(it => !it.header && !it.sep && !it.group && (opt.match || fuzzy)(q, (it.text || it.label.replace(/<[^>]+>/g, '')) + ' ' + (it.hint || '').replace(/<[^>]+>/g, ''))));
      const gs = new Set([...hit].flatMap(it => it.grp ? menuGrpPath(it.grp) : []));
      vis = all.filter(it => hit.has(it) || (it.group && gs.has(it.group)));
    } else vis = all.filter(it => !hidden(it.grp));
    list.innerHTML = ''; st.rows = [];
    vis.forEach((it, k) => {
      if (it.header) { list.append(frag(`<div class="menu-h">${it.header}</div>`)); return; }
      if (it.sep) { if (k && k < vis.length - 1 && !vis[k - 1].sep) list.append(frag('<div class="menu-sep"></div>')); return; }
      const pad = it.indent ? ` style="padding-left:${10 + it.indent * 16}px"` : '';
      let r;
      if (it.group) {
        const open = !!q || !st.groups.has(it.group);
        r = frag(`<div class="menu-i mi-group"${pad}>${ic(open ? 'chevron-down' : 'chevron-right', 'mi-chev')}${it.icon ? ic(it.icon) : ''}<span class="mi-label">${it.label}</span>${it.hint ? `<span class="mi-hint">${it.hint}</span>` : ''}</div>`);
      } else {
        const label = q && it.hl && it.text ? hlMatch(it.text, q) + (it.after || '') : it.label;
        const lead = it.star != null ? `<span class="mi-star ${it.star ? 'on' : ''}" data-tip="${it.star ? '取消收藏' : '收藏'}">${ic('star', 'mi-star-ic')}${it.icon ? ic(it.icon, 'mi-ico') : ''}</span>`
          : it.num != null ? `<span class="mi-num">${it.num}</span>` : it.dot ? `<span class="pv-dot xs" style="--c:${it.dot}">${esc(it.letter || '')}</span>` : it.icon ? ic(it.icon, it.iconCls || '') : '';
        r = frag(`<div class="menu-i ${it.disabled ? 'disabled' : ''} ${it.danger ? 'danger' : ''} ${it.accent ? 'accent' : ''} ${it.cur ? 'cur' : ''} ${it.sub ? 'has-sub' : ''}"${pad}>${lead}<span class="mi-label">${label}</span>${it.hint ? `<span class="mi-hint">${it.hint}</span>` : ''}${it.kbd ? kbdHtml(it.kbd) : ''}${it.checked ? ic('check', 'mi-check') : ''}${it.sub ? ic('chevron-right', 'mi-sub') : ''}</div>`);
      }
      r._it = it;
      if (!it.disabled) {
        r.addEventListener('mousemove', () => {
          const i = st.rows.indexOf(r); if (i !== st.idx) setIdx(i);
          if (st.child) st.child.focused = false;
          clearTimeout(st.timer);
          if (it.sub) { if (st.child?.row !== r) st.timer = setTimeout(() => menuOpenSub(st, r), 160); }
          else if (st.child && st.child.row) st.timer = setTimeout(() => menuCloseSub(st), 260);
        });
        r.addEventListener('mousedown', e => e.preventDefault());
        r.addEventListener('click', e => {
          e.stopPropagation(); clearTimeout(st.timer);
          if (it.group) { st.setIdx(st.rows.indexOf(r)); st.toggleGroup(it.group); return; }
          if (it.onStar && e.target.closest('.mi-star')) { it.onStar(); st.build(st.q, st.rows.indexOf(r)); return; }
          if (it.sub) { menuOpenSub(st, r); return; }
          if (it.keep) { it.run && it.run(st); return; }
          closeMenu(); it.run && it.run();
        });
        st.rows.push(r);
      }
      list.append(r);
    });
    if (!st.rows.length) list.append(frag('<div class="menu-empty">无匹配项</div>'));
    const first = q ? Math.max(0, st.rows.findIndex(r => !r._it.group)) : 0; // 搜索时跳过分组标题，选中第一个匹配项
    setIdx(keepIdx != null ? Math.min(keepIdx, st.rows.length - 1) : opt.search || opt.keepFocus || q ? first : -1);
    icons();
  };
  if (parent) m.addEventListener('mouseenter', () => { clearTimeout(parent.timer); st.focused = true; if (st.row) parent.setIdx(parent.rows.indexOf(st.row)); });
  st.build();
  return st;
}
function menuOpenSub(st, anchor, kb, items, subOpt = {}) { // 二级菜单：行的右侧（放不下就放左侧）；锚点不是菜单行时放在锚点下方
  const it = anchor._it;
  if (st.child && st.child.row === anchor) { if (kb) { st.child.focused = true; st.child.setIdx(0); } return st.child; }
  menuCloseSub(st);
  const c = menuBuild(items || it.sub, { width: subOpt.width || it?.subWidth || 260 }, st);
  c.row = anchor; st.child = c; anchor.classList.add('open');
  document.body.append(c.el);
  const pr = st.el.getBoundingClientRect(), ar = anchor.getBoundingClientRect(), w = c.el.offsetWidth, h = c.el.offsetHeight;
  let x, y;
  if (it) { x = pr.right - 3; if (x + w > innerWidth - 8) x = Math.max(8, pr.left - w + 3); y = ar.top - 5; }
  else { x = ar.right - w; y = ar.bottom + 4; }
  x = Math.max(8, Math.min(x, innerWidth - w - 8)); y = Math.max(8, Math.min(y, innerHeight - h - 8));
  c.el.style.left = x + 'px'; c.el.style.top = y + 'px';
  if (kb) { c.focused = true; c.setIdx(0); }
  return c;
}
function menuCloseSub(st) {
  if (!st || !st.child) return;
  menuCloseSub(st.child); clearTimeout(st.child.timer);
  st.child.el.remove(); st.child.row?.classList.remove('open'); st.child = null;
}
const menuContains = t => { for (let st = S.menu; st; st = st.child) if (st.el.contains(t)) return true; return false; };
function placeMenu(m, anchor, opt) {
  let r;
  if (anchor && anchor.getBoundingClientRect) r = anchor.getBoundingClientRect();
  else if (anchor && anchor.left != null) r = anchor;
  else r = { left: innerWidth / 2 - m.offsetWidth / 2, right: innerWidth / 2 + m.offsetWidth / 2, top: innerHeight * 0.18, bottom: innerHeight * 0.18 };
  const mw = m.offsetWidth, mh = m.offsetHeight;
  let x = opt.align === 'right' ? r.right - mw : r.left;
  let y = opt.above ? r.top - mh - 6 : r.bottom + 4;
  if (!opt.above && y + mh > innerHeight - 8) y = Math.max(8, r.top - mh - 4);
  if (opt.above && y < 8) y = Math.min(r.bottom + 4, innerHeight - mh - 8);
  x = Math.max(8, Math.min(x, innerWidth - mw - 8));
  m.style.left = x + 'px'; m.style.top = y + 'px';
}
function closeMenu() { if (S.menu) { const st = S.menu; S.menu = null; menuCloseSub(st); clearTimeout(st.timer); st.el.remove(); st.opt?.onClose?.(); } }
function menuKey(e) {
  if (!S.menu) return false;
  let st = S.menu; while (st.child && st.child.focused) st = st.child;
  const stop = () => { e.preventDefault(); e.stopPropagation(); return true; };
  const r = st.rows[st.idx], it = r?._it;
  if (e.key === 'ArrowDown') { st.setIdx(Math.min(st.rows.length - 1, st.idx + 1)); return stop(); }
  if (e.key === 'ArrowUp') { st.setIdx(Math.max(0, st.idx - 1)); return stop(); }
  if (e.key === 'ArrowRight' && it && (it.sub || it.group)) {
    if (it.sub) menuOpenSub(st, r, true); else if (st.groups.has(it.group)) st.toggleGroup(it.group, true);
    return stop();
  }
  if (e.key === 'ArrowLeft') {
    if (it?.group && !st.q && !st.groups.has(it.group)) { st.toggleGroup(it.group, false); return stop(); }
    if (st.parent) { menuCloseSub(st.parent); return stop(); }
  }
  if (e.key === 'Enter' || (e.key === 'Tab' && st.keepFocus)) {
    if (r) { if (it.sub) menuOpenSub(st, r, true); else r.click(); return stop(); }
    if (st.keepFocus) { closeMenu(); return false; }
    return stop();
  }
  if (e.key === 'Escape') { if (st.parent) menuCloseSub(st.parent); else closeMenu(); return stop(); }
  if (/^[1-9]$/.test(e.key) && !st.keepFocus && !isTyping(e.target)) {
    const x = st.rows.find(y => String(y._it.num) === e.key);
    if (x) { x.click(); return stop(); }
  }
  // 菜单项上标注的快捷键（如 F2、⌥⌘N）在菜单打开时直接生效
  const c = !st.keepFocus && comboOf(e);
  if (c && (/\+/.test(c) || /^F\d+$/.test(c))) {
    const x = st.rows.find(y => y._it.kbd && normCombo(y._it.kbd) === normCombo(c));
    if (x) { x.click(); return stop(); }
  }
  return false;
}

const OVERLAYS = ['dialog', 'runcfg', 'se', 'switcher', 'cheat', 'settings'];
const isOpen = id => $('#' + id + 'Overlay').classList.contains('open');
function openOverlay(id) { $('#' + id + 'Overlay').classList.add('open'); }
function closeOverlay(id) {
  const el = $('#' + id + 'Overlay'); if (!el) return;
  el.classList.remove('open');
  if (id === 'se') S.se = null; if (id === 'switcher') S.sw = null; if (id === 'settings') S.capture = null; if (id === 'runcfg') S.rc = null;
}
function closeTop() {
  if (S.menu) { closeMenu(); return true; }
  for (const id of OVERLAYS) if (isOpen(id)) { closeOverlay(id); return true; }
  return false;
}
function openDialog({ title, body, actions = [], width = 520, icon }) {
  const ov = $('#dialogOverlay');
  ov.innerHTML = `<div class="dialog" style="width:${width}px"><div class="dlg-head">${icon ? ic(icon) : ''}<h3>${title}</h3><span class="sp"></span><button class="icon-btn" data-act="closeDialog">${ic('x')}</button></div><div class="dlg-body">${body}</div>${actions.length ? `<div class="dlg-foot">${actions.map((a, i) => `${a.left ? '' : ''}<button class="btn ${a.primary ? 'primary' : ''} ${a.ghost ? 'ghost' : ''} ${a.left ? 'left' : ''} ${a.cls || ''}" data-dlg="${i}">${a.label}</button>`).join('')}</div>` : ''}</div>`;
  openOverlay('dialog');
  ov.querySelectorAll('[data-dlg]').forEach(b => b.addEventListener('click', () => {
    const a = actions[+b.dataset.dlg];
    const keep = a.run ? a.run(ov) === false : false;
    if (!keep) closeOverlay('dialog');
  }));
  icons();
  setTimeout(() => ov.querySelector('.dlg-body input:not([type=checkbox]), .dlg-body textarea')?.focus(), 40);
}

/* ================= 布局 ================= */
function setView(v) {
  closeMenu();
  if (!S.agentOpen) setAgent(true);
  if (S.view === 'workflows' && v !== 'workflows' && S.ideBeforeWf) { S.ideBeforeWf = false; setIde(true); }
  S.view = v;
  $$('.view').forEach(x => x.classList.toggle('active', x.dataset.view === v));
  $$('.nav-item[data-view]').forEach(x => x.classList.toggle('active', x.dataset.view === v));
  if (v === 'workflows') { if (S.ideOpen) { S.ideBeforeWf = true; setIde(false); } renderWorkflows(); }
  if (v === 'automations') renderAutomations();
  if (v === 'extensions') renderExtensions();
  if (v === 'newthread') renderNewThread();
  if (v === 'thread') renderThread();
  renderSidebar(); icons();
}
/* setIde / setTool / 侧栏 / 分隔条 / 工具条：见 layout.js */

/* ================= 标题栏 / 状态栏 ================= */
function renderTitlebar() {
  const p = curProject();
  const w = curWs();
  $('#projectWidget').innerHTML = `${projTile(p)}<b>${p.name}</b>${w && w.kind !== 'local' ? `<span class="tb-ws">${ic(WS_KIND[w.kind][1])}${esc(w.name)}</span>` : ''}${S.wsLock ? ic('lock', 'tb-lock') : ''}${ic('chevron-down', 'chev')}`;
  $('#projectWidget').dataset.tip = S.wsLock ? '右侧锁定在这个工作区：切换线程时不跟随' : '切换项目和工作区';
  $('#branchWidget').innerHTML = `${ic('git-branch')}<span>${esc(p.branch)}</span>${ic('chevron-down', 'chev')}`;
  const cfgs = runCfgs();
  if (!cfgs.some(c => c.name === S.runCfg)) S.runCfg = (cfgs.find(c => c.name === RCSEL[p.id]) || cfgs[0])?.name || '';
  const rc = curRunCfg();
  $('#runConfig').innerHTML = `${ic(S.debug ? 'bug' : cfgIcon(rc))}<span class="${rc?.temp ? 'rc-temp' : ''}">${esc(S.runCfg || '添加配置…')}</span>${ic('chevron-down', 'chev')}`;
  $('#btnStop').classList.toggle('on', !!(S.debug || S.running));
  $('#btnRun').dataset.tip = `运行 '${S.runCfg}'  ${fmtKey(keyOf('run'))}`;
  $('#btnDebug').dataset.tip = `调试 '${S.runCfg}'  ${fmtKey(keyOf('debug'))}`;
  $('#btnStop').dataset.tip = `停止  ${fmtKey(keyOf('stop'))}`;
  $('#tbSearchKbd').innerHTML = kbdHtml('Shift Shift');
  icons();
}
function renderStatusbar() {
  const p = curProject(), pv = prov(S.provider);
  const running = THREADS.filter(t => t.status === 'running').length, appr = THREADS.filter(t => t.status === 'approval').length;
  $('#statusbar').innerHTML = `
    <button class="sb-i" data-act="tool" data-tool="editor">${projTile(p, 'xs')}${p.name}<span class="muted">› ${esc(dir(relPath(S.activeFile)).replace(/\//g, ' › '))} ›</span> ${esc(base(S.activeFile))}</button>
    ${running ? `<button class="sb-i" data-act="filterRunning"><span class="spinner xs"></span>${running} 个 Agent 运行中</button>` : ''}
    ${appr ? `<button class="sb-i warn" data-act="openApproval">${ic('shield-alert')}${appr} 个请求待批准</button>` : ''}
    ${wsBgHTML()}
    <button class="sb-i sb-auto" data-act="view" data-view="automations" data-tip="下次自动化 11:00 · 线上错误日志巡检">${ic('calendar-clock')}<span class="sb-t">下次自动化 11:00 · 线上错误日志巡检</span></button>
    <span class="sp"></span>
    ${S.debug ? `<button class="sb-i dbg" data-act="tool" data-tool="debug">${ic('bug')}调试中 · calc.go:${DEBUG_STEPS[S.debug.idx].line}</button>` : ''}
    <button class="sb-i sb-model" data-act="pickModel" data-tip="${esc(pv.name)} · ${esc(modelLabel(S.provider, S.model))}">${pvDot(pv, 'xs')}<span class="sb-t">${esc(pv.name)} · </span>${esc(modelLabel(S.provider, S.model))}</button>
    <span class="sb-i">${S.cursorLine}:${(S.cursorCol ?? 4) + 1}</span><span class="sb-i sb-enc">LF</span><span class="sb-i sb-enc">UTF-8</span><span class="sb-i sb-enc">Tab</span>${wsStatusHTML()}${langStatusHTML(p)}
    <button class="sb-i sb-br" data-act="branchMenu" data-tip="${esc(p.branch)}">${ic('git-branch')}<span class="sb-t">${esc(p.branch)}</span></button>
    <button class="sb-i sb-km" data-act="openCheat" data-tip="快捷键方案">${ic('keyboard')}<span class="sb-t">${S.keymap === 'mac' ? 'GoLand (macOS)' : 'GoLand (Win/Linux)'}</span></button>
    <button class="sb-i" data-act="notifications" data-tip="通知">${ic('bell')}</button>`;
  icons();
}

/* 标题栏的项目与工作区切换：见 workspace.js · wsMenu */
function switchProject(id, silent) {
  const ws = WS_LAST[id] && wsById(WS_LAST[id]) ? WS_LAST[id] : wsMain(id)?.id;
  if (!ws) return;
  if (silent) { setWorkspace(ws, { quiet: true }); return; }
  wsOpen(ws);
  toast(`已切换到 <b>${wsFull(wsById(ws))}</b>`, 'ok', 'folder-git-2');
}
/* branchMenu / newBranchDialog：见 menus.js（IDEA 风格的分支弹窗） */
function checkout(b) {
  const p = curProject(); if (p.branch === b) return;
  p.branch = b; if (!GIT.local.includes(b)) GIT.local.push(b);
  const w = curWs(); if (w) w.branch = b;
  THREADS.filter(t => t.ws === S.ws).forEach(t => { t.branch = b; });
  renderTitlebar(); renderStatusbar(); renderSidebar();
  refreshTool('git');
  toast(`已签出 <b>${esc(b)}</b>`, 'ok', 'git-branch');
}
/* runMenu / runConfig / debugConfig：见 runcfg.js */

/* ================= 侧栏 ================= */
const STATUS_DOT = { running: '<span class="st st-run"></span>', approval: '<span class="st st-warn"></span>', done: '<span class="st st-done"></span>', idle: '<span class="st st-idle"></span>', queued: '<span class="st st-queue"></span>' };
function threadDiff(t) { // 线程在自己工作区里的未提交改动；没有时用线程记录的统计
  if (t.diff) return t.diff;
  const ds = wsDiffs(t.ws).filter(d => !d.by || d.by === t.id);
  return ds.length ? ds.reduce((s, d) => { const [a, x] = diffCount(d); return [s[0] + a, s[1] + x]; }, [0, 0]) : null;
}
function renderSidebar() {
  $('#projList').innerHTML = PROJECTS.map(p => {
    const ths = THREADS.filter(t => t.project === p.id && !t.archived && !t.parent).sort((a, b) => !!b.pinned - !!a.pinned);
    const kids = t => THREADS.filter(c => c.parent === t.id && !c.archived).map(c => threadItem(c, true)).join('');
    const open = S.expanded.has(p.id);
    const hasRun = ths.some(t => t.status === 'running' || t.status === 'approval');
    return `<div class="proj ${p.id === S.project ? 'current' : ''}" data-proj="${p.id}">
      <div class="proj-head" data-act="toggleProj">${ic(open ? 'chevron-down' : 'chevron-right', 'chev')}${projTile(p)}<span class="proj-name">${p.name}</span>${!open && hasRun ? '<span class="st st-run"></span>' : ''}<span class="sp"></span><button class="icon-btn xs ghost-hover" data-act="newThreadIn" data-tip="在 ${p.name} 中新建线程">${ic('square-pen')}</button></div>
      ${open ? `<div class="proj-threads">${ths.map(t => threadItem(t) + kids(t)).join('') || '<div class="empty-sm">暂无线程</div>'}</div>` : ''}
    </div>`;
  }).join('');
  const unread = INBOX.filter(i => i.unread).length;
  $('#navAutoCount').textContent = unread || '';
  $('#navNewKbd').innerHTML = kbdHtml(keyOf('newThread'));
  renderAgentRail();
  icons();
}
function threadItem(t, child) {
  const d = threadDiff(t), w = wsOfThread(t);
  const active = S.view === 'thread' && S.thread === t.id;
  const here = w?.id === S.ws && S.ideOpen; // 右侧正在显示这个线程的工作区
  return `<div class="thread-item ${active ? 'active' : ''} ${t.unread ? 'unread' : ''} ${here ? 'ws-here' : ''} ${child ? 'child' : ''}" data-act="thread" data-thread="${t.id}" data-tip="${w ? `${wsFull(w)} · ${esc(t.branch || w.branch)}${here ? '（右侧正在显示）' : ''}` : ''}">${STATUS_DOT[t.status]}${t.pinned ? ic('pin', 't-pin') : ''}<span class="t-title">${esc(t.title)}</span>${t.status === 'approval' ? '<span class="badge warn">待批准</span>' : d ? `<span class="t-diff">${diffStat(d[0], d[1])}</span>` : ''}<span class="t-time">${t.time}</span><button class="icon-btn xs t-more" data-act="threadMore" data-thread="${t.id}" data-tip="更多操作（也可以右键）">${ic('ellipsis')}</button></div>`;
}

/* ================= 线程 ================= */
function md(s) {
  const inline = x => x.replace(/`([^`]+)`/g, '<code>$1</code>').replace(/\*\*([^*]+)\*\*/g, '<b>$1</b>').replace(/_([^_]+)_/g, '<i>$1</i>').replace(/#([A-Za-z][\w@.\-]*\w)/g, '<span class="ref-chip">#$1</span>');
  let out = '', inList = false;
  for (const ln of esc(s).split('\n')) {
    if (/^- /.test(ln)) { if (!inList) { out += '<ul>'; inList = true; } out += `<li>${inline(ln.slice(2))}</li>`; }
    else { if (inList) { out += '</ul>'; inList = false; } if (ln.trim()) out += `<p>${inline(ln)}</p>`; }
  }
  return out + (inList ? '</ul>' : '');
}
function ctxChip(c, cmp, i) {
  return `<span class="ctx-chip c-${c[0]}">${ic(CTX_ICON[c[0]] || 'paperclip')}<span>${esc(c[1])}</span>${cmp ? `<button data-act="rmCtx" data-cmp="${cmp}" data-i="${i}">${ic('x')}</button>` : ''}</span>`;
}
function blockHTML(b) {
  switch (b.t) {
    case 'text': return `<div class="blk-text">${md(b.text)}</div>`;
    case 'thinking': return `<div class="blk-thinking"><span class="spinner sm"></span><span class="shimmer">${esc(b.text)}</span></div>`;
    case 'explore': return `<details class="blk-row"><summary>${ic('telescope')}<span class="br-title">${esc(b.title)}</span>${ic('chevron-right', 'chev')}</summary><div class="br-detail">${b.items.map(([i, t]) => `<div class="mini">${ic(i)}<span>${esc(t)}</span></div>`).join('')}</div></details>`;
    case 'cmd': return `<details class="blk-row"><summary>${ic('square-terminal')}<span class="br-title">已运行 <code>${esc(b.cmd)}</code></span><span class="br-res ${b.status}">${ic(b.status === 'ok' ? 'check' : 'x')}${esc(b.result)}</span>${ic('chevron-right', 'chev')}</summary><pre class="br-out">${esc(b.output || '')}</pre></details>`;
    case 'link': return `<div class="blk-row link" data-act="openTool" data-tool="${b.tool}">${ic(b.icon)}<span class="br-title">${b.title}</span><span class="br-res ok">${esc(b.result)}</span>${ic('arrow-up-right', 'chev')}</div>`;
    case 'edit': { const [a, d] = editStat(b); return `<div class="blk-row link" data-act="openDiff" data-file="${b.file}" ${b.nodiff ? 'data-nodiff="1"' : ''}>${ic('file-pen')}<span class="br-title">已编辑 <span class="path">${esc(b.file)}</span></span>${diffStat(a, d)}${ic('arrow-up-right', 'chev')}</div>`; }
    case 'plan': {
      const done = b.items.filter(i => i[1] === 'done').length;
      return `<div class="blk-plan"><div class="plan-head">${ic('list-checks')}<b>计划</b><span class="muted">${done}/${b.items.length}</span></div>${b.items.map(([t, s]) => `<div class="plan-i ${s}">${s === 'done' ? ic('circle-check') : s === 'active' ? '<span class="spinner sm"></span>' : ic('circle')}<span>${esc(t)}</span></div>`).join('')}</div>`;
    }
    case 'approval':
      if (b.state === 'approved') return `<div class="blk-row approved">${ic('shield-check')}<span class="br-title">已批准 · <code>${esc(b.cmd)}</code></span><span class="br-res ok">${b.always ? '本线程始终允许' : '允许一次'}</span></div>`;
      if (b.state === 'denied') return `<div class="blk-row denied">${ic('shield-x')}<span class="br-title">已拒绝 · <code>${esc(b.cmd)}</code></span></div>`;
      return `<div class="blk-approval"><div class="ap-head">${ic('shield-alert')}<b>Agent 请求执行命令</b><span class="ap-reason">${esc(b.reason)}</span></div><pre class="ap-cmd"><span class="muted">$</span> ${esc(b.cmd)}</pre><div class="ap-actions"><button class="btn primary sm" data-act="approve" data-id="${b.id}">允许一次 ${kbdHtml(keyOf('approve'))}</button><button class="btn sm" data-act="approve" data-id="${b.id}" data-always="1">本线程始终允许</button><span class="sp"></span><button class="btn ghost sm" data-act="deny" data-id="${b.id}">拒绝并说明…</button></div></div>`;
    case 'attempts': return attemptsHTML(b);
    case 'changes': {
      const [a, d] = totalDiff();
      return `<div class="blk-changes"><div class="ch-head">${ic('git-compare')}<b>${DIFFS.length} 个文件已更改</b>${diffStat(a, d)}<span class="sp"></span><button class="btn sm" data-act="openTool" data-tool="changes">审查</button><button class="btn sm primary" data-act="createPR">${ic('git-pull-request')}创建 PR</button></div>${DIFFS.map(f => { const [x, y] = diffCount(f); return `<div class="ch-file" data-act="openDiff" data-file="${f.file}">${fileIcon(f.file)}<span class="path">${esc(f.file)}</span>${diffStat(x, y)}</div>`; }).join('')}</div>`;
    }
  }
  return '';
}
function msgHTML(m) {
  if (m.role === 'user') return `<div class="msg user"><div class="bubble">${m.ctx ? `<div class="ctx-row">${m.ctx.map(c => ctxChip(c)).join('')}</div>` : ''}${md(m.text)}</div></div>`;
  if (m.role === 'origin') return `<div class="msg origin">${ic('calendar-clock')}<span>${esc(m.text)}</span></div>`;
  const p = prov(m.provider);
  return `<div class="msg agent"><div class="agent-meta">${pvDot(p, 'sm')}<b>${esc(p.name)}</b><span class="muted">${esc(modelLabel(m.provider, m.model))}</span>${m.meta ? `<span class="muted">· ${esc(m.meta)}</span>` : ''}</div><div class="agent-body">${m.blocks.map(blockHTML).join('')}</div></div>`;
}
function threadHeadHTML(t) {
  const p = PROJECTS.find(x => x.id === t.project), w = wsOfThread(t), cw = curWs();
  const par = t.parent && THREADS.find(x => x.id === t.parent);
  const att = (t.attach || []).map(a => { const aw = wsById(a.ws); return aw ? `<button class="chip att ${a.mode}" data-act="wsAttMenu" data-thread="${t.id}" data-ws="${a.ws}" data-tip="附加的工作区 · ${a.mode === 'rw' ? '可写' : '只读'}">${ic(a.mode === 'rw' ? 'pencil' : 'eye')}${wsFull(aw)}</button>` : ''; }).join('');
  const off = w && !wsOwns(t, S.ws);
  return `<div class="th-left"><div class="th-title">${esc(t.title)}</div>
    <div class="th-meta"><span class="chip">${projTile(p, 'xs')}${p.name}</span><span class="chip">${ic('git-branch')}${esc(t.branch || w?.branch || p.branch)}</span><span class="chip ${w?.id === S.ws ? 'ws-on' : ''}" data-tip="${esc(w?.path || '')}${w?.id === S.ws ? ' · 右侧正在显示' : ''}">${ic(WS_KIND[w?.kind || 'local'][1])}${esc(w ? wsShort(w) : '')}</span>${att}${t.readonly ? `<span class="chip">${ic('eye')}只读运行</span>` : ''}${t.status === 'queued' ? `<span class="chip warn">${ic('hourglass')}排队中</span>` : ''}${par ? `<button class="chip" data-act="thread" data-thread="${par.id}">${ic('split')}方案 ${esc(t.letter)} · 来自「${esc(par.title)}」</button>` : ''}${t.from ? `<span class="chip">${ic('calendar-clock')}${esc(t.from)}</span>` : ''}</div>
    ${off ? `<div class="th-note">${ic(S.wsLock ? 'lock' : 'arrow-left-right')}<span>右侧${S.wsLock ? '锁定在' : '显示的是'} <b>${wsFull(cw)}</b>，这个线程在 <b>${wsFull(w)}</b></span><button class="btn xs" data-act="wsFollowThread">切换右侧</button>${S.wsLock ? '<button class="btn xs ghost" data-act="wsLock">解除锁定</button>' : ''}</div>` : ''}</div>
    <button class="icon-btn" data-act="threadMore" data-tip="更多">${ic('ellipsis')}</button>
    <button class="icon-btn" data-act="toggleAgent" data-tip="收起 Agent 面板  ${fmtKey(keyOf('toggleAgent'))}">${ic('panel-left-close')}</button>`;
}
function renderThread() {
  const t = curThread(); if (!t) return;
  $('#threadHead').innerHTML = threadHeadHTML(t);
  const box = $('#messages');
  const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 120;
  const opened = new Set($$('details[open]', box).map(d => d.dataset.k));
  const msgs = MSGS[t.id] || [];
  box.innerHTML = `<div class="msgs-inner">${msgs.map(msgHTML).join('')}${!msgs.length ? `<div class="empty-sm center">发送第一条消息开始这个线程</div>` : ''}</div>`;
  $$('details', box).forEach((d, i) => { d.dataset.k = i; if (opened.has(String(i))) d.open = true; });
  if (atBottom || S.forceScroll) box.scrollTop = box.scrollHeight;
  S.forceScroll = false;
  syncComposer(); icons();
}
function openThread(id) {
  const t = THREADS.find(x => x.id === id); if (!t) return;
  if (S.thread !== id) S.prevThread = S.thread;
  S.thread = id; S.forceScroll = true; S.expanded.add(t.project);
  wsFollow(t); // 右侧跟随到线程的工作区（锁定时不跟随）
  setView('thread');
}
function findApproval(id) {
  for (const t of THREADS) for (const m of MSGS[t.id] || []) for (const b of m.blocks || []) if (b.t === 'approval' && b.id === id) return { thread: t, msg: m, block: b };
  return {};
}
const rerenderIfShown = t => { if (S.view === 'thread' && S.thread === t.id) renderThread(); };
async function streamBlocks(thread, msg, blocks) {
  for (const b of blocks) {
    if (thread.interrupted) break;
    msg.blocks.push({ t: 'thinking', text: b.t === 'cmd' ? `正在运行 ${b.cmd}…` : b.t === 'link' ? '正在读取 IDE 资源…' : '思考中…' });
    rerenderIfShown(thread);
    await sleep(650 + Math.random() * 450);
    msg.blocks.pop();
    if (thread.interrupted) break;
    msg.blocks.push(b); rerenderIfShown(thread);
    await sleep(140);
  }
  if (thread.interrupted) { msg.blocks.push({ t: 'text', text: '_已被你中断。可以补充说明后继续。_' }); thread.interrupted = false; }
}
async function approve(id, always) {
  const { thread, msg, block } = findApproval(id); if (!block || block.state) return;
  block.state = 'approved'; block.always = always;
  thread.status = 'running'; renderSidebar(); renderStatusbar(); rerenderIfShown(thread);
  toast('已批准：<code>' + esc(block.cmd) + '</code>', 'ok', 'shield-check');
  await streamBlocks(thread, msg, T1_AFTER);
  const plan = msg.blocks.find(b => b.t === 'plan'); if (plan) plan.items.forEach(i => { i[1] = 'done'; });
  thread.status = 'done'; thread.time = '刚刚'; msg.meta = '思考 14 秒 · 用时 5 分 02 秒';
  renderSidebar(); renderStatusbar(); rerenderIfShown(thread);
}
function deny(id) {
  const { thread, msg, block } = findApproval(id); if (!block || block.state) return;
  block.state = 'denied';
  msg.blocks.push({ t: 'text', text: '好的，不推送。改动保留在 Worktree `omni-wt-refund` 中，你可以在右侧「变更」里审查后自行提交，或告诉我改为生成补丁文件。' });
  thread.status = 'done'; renderSidebar(); renderStatusbar(); rerenderIfShown(thread);
  setTimeout(() => $('#main-input')?.focus(), 50);
}
function approvePending() {
  const t = curThread();
  const ids = [t, ...THREADS].flatMap(th => (MSGS[th.id] || []).flatMap(m => (m.blocks || []).filter(b => b.t === 'approval' && !b.state).map(b => b.id)));
  if (!ids.length) { toast('没有待批准的请求', 'info', 'shield'); return; }
  const { thread } = findApproval(ids[0]);
  if (S.view !== 'thread' || S.thread !== thread.id) openThread(thread.id);
  approve(ids[0], false);
}
function interruptAgent() {
  const t = THREADS.find(x => x.status === 'running' && x.id === S.thread) || THREADS.find(x => x.status === 'running');
  if (!t) { toast('当前没有正在运行的 Agent', 'info'); return; }
  t.interrupted = true; toast(`已中断「${esc(t.title)}」`, 'warn', 'circle-stop');
}
function cannedReply(text, ctx) {
  const envName = ENVS[S.env][0];
  const has = k => ctx.some(c => c[0] === k);
  const out = [{ t: 'explore', title: '已探索 · 读取 3 个文件，搜索 1 次', items: [['file-text', '读取 ' + S.activeFile], ['search', '搜索相关符号与调用方'], ['file-text', '读取 AGENTS.md']] }];
  if (has('db') || /sql|数据|查询/i.test(text)) out.push({ t: 'link', icon: 'database', tool: 'database', title: '查询 <b>orders@prod-ro</b>（只读）', result: '5 行' });
  if (has('ssh') || /日志|log|ssh|5xx/i.test(text)) out.push({ t: 'link', icon: 'server', tool: 'ssh', title: '在 <b>prod-api-01</b> 执行只读命令 <code>journalctl -u order-service --since -30m</code>', result: '42 行' });
  if (has('http') || /接口|http|请求/i.test(text)) out.push({ t: 'link', icon: 'globe', tool: 'http', title: '发送 <b>POST /refund</b>（dev 环境）', result: '200 OK' });
  if (has('bp') || has('dbg') || /断点|调试|debug/i.test(text)) out.push({ t: 'link', icon: 'bug', tool: 'debug', title: '读取调试快照 <b>calc.go:27</b>', result: '6 个变量' });
  if (/测试|test/i.test(text)) out.push({ t: 'cmd', cmd: 'make test', status: 'ok', result: '128 通过', output: 'ok  \tgithub.com/acme/order-service/internal/refund\t0.388s\tcoverage: 96.4% of statements' });
  out.push({ t: 'text', text: `收到，我会在 **${envName}** 中处理「${text.length > 40 ? text.slice(0, 40) + '…' : text}」。\n这是原型中的模拟回复——真实环境里这里会流式展示 ${prov(S.provider).name} 的推理、工具调用、文件改动与审批请求。` });
  return out;
}
async function sendMessage(text, ctx, reply, th) {
  const t = th || curThread();
  (MSGS[t.id] ||= []).push({ role: 'user', text: text || '（见附带的上下文）', ctx: ctx.length ? ctx : null });
  const msg = { role: 'agent', provider: S.provider, model: S.model, meta: '运行中', blocks: [] };
  MSGS[t.id].push(msg);
  t.status = 'running'; t.provider = S.provider; t.model = S.model; t.time = '刚刚'; t.interrupted = false;
  S.forceScroll = true; renderSidebar(); renderStatusbar(); rerenderIfShown(t);
  await streamBlocks(t, msg, reply || cannedReply(text, ctx));
  msg.meta = `用时 ${4 + Math.floor(Math.random() * 9)} 秒`;
  t.status = 'done'; renderSidebar(); renderStatusbar(); rerenderIfShown(t);
}
function newThread(fromKey) {
  if (fromKey && document.activeElement?.closest?.('#codeView')) { generateMenu(); return; }
  S.ctx.nt = []; setView('newthread');
}
function createThreadAndSend(text, ctx, mode = 'go') {
  const p = curProject();
  const id = 't' + Date.now(), short = id.slice(-5);
  const title = (text || '新线程').replace(/[#@\/`*]/g, '').trim().slice(0, 22) || '新线程';
  const env = mode === 'wt' ? 'worktree' : S.env;
  // 本地 = 右侧当前的工作区；Worktree = 新建一个；云端 = 新建云端环境
  const w = env === 'worktree' ? addWorktree(p.id, `omni-wt-${short}`, `omni/${short}`)
    : env === 'cloud' ? (WORKSPACES.push({ id: `${p.id}@cloud-${short}`, project: p.id, kind: 'cloud', name: `cloud-${short}`, branch: curWs()?.branch || p.branch, path: `cloud://omni/${p.id}/${short}` }), WORKSPACES.at(-1))
    : curWs()?.kind === 'cloud' ? wsMain(p.id) : curWs();
  THREADS.unshift({ id, project: p.id, title, status: 'running', provider: S.provider, model: S.model, env, ws: w.id, branch: w.branch, time: '刚刚', readonly: mode === 'ro' || undefined });
  const nt = THREADS[0]; MSGS[id] = [];
  openThread(id);
  if (mode === 'queue') wsQueue(nt, text, ctx); else sendMessage(text, ctx, null, nt).then(() => { nt.readonly = false; rerenderIfShown(nt); });
}
function askAgent() {
  const sel = window.getSelection();
  let chip;
  const code = $('#codeView');
  if (code && sel && !sel.isCollapsed && code.contains(sel.anchorNode)) {
    const ln = n => +(n?.parentElement?.closest('.ln')?.dataset.line || 0);
    const a = ln(sel.anchorNode), b = ln(sel.focusNode);
    chip = ['sel', `${base(S.activeFile)}:${Math.min(a, b)}-${Math.max(a, b)}`];
  } else chip = ['file', `${base(S.activeFile)}:${S.cursorLine}`];
  if (!S.agentOpen) setAgent(true);
  if (S.view !== 'thread') setView('thread');
  if (!S.ctx.main.some(c => c[1] === chip[1])) S.ctx.main.push(chip);
  syncComposer();
  setTimeout(() => $('#main-input')?.focus(), 30);
}

/* ================= 输入框 ================= */
function composerHTML(id, ph) {
  return `<div class="composer" data-composer="${id}">
    <div class="cmp-ctx"></div>
    <textarea id="${id}-input" class="cmp-input" rows="1" placeholder="${esc(ph)}" spellcheck="false"></textarea>
    <div class="cmp-bar">
      <button class="icon-btn" data-act="attach" data-tip="添加上下文：图片、文件、终端输出、调试快照…">${ic('plus')}</button>
      <button class="cmp-pill cmp-model" data-act="pickModel" data-tip="切换 Agent / 模型  ${fmtKey(keyOf('switchModel'))}"></button>
      <button class="cmp-pill cmp-effort" data-act="pickEffort" data-tip="推理强度"></button>
      <span class="sp"></span>
      <button class="cmp-pill ghost cmp-perm" data-act="pickPerm" data-tip="权限模式"></button>
      <button class="send-btn" data-act="send" data-cmp="${id}" data-tip="发送 ⏎ · 换行 ⇧⏎">${ic('arrow-up')}</button>
    </div>
  </div>
  <div class="cmp-foot" data-foot="${id}">
    <div class="seg xs">${Object.entries(ENVS).map(([k, [l, i]]) => `<button data-act="setEnv" data-env="${k}" class="${S.env === k ? 'active' : ''}" data-tip="${{ local: '在右侧当前的工作区中运行', worktree: '新建 Worktree，与其他线程互不影响', cloud: '在云端环境中运行，关闭电脑后继续' }[k]}">${ic(i)}${l}</button>`).join('')}</div>
    <span class="cf-branch">${ic('git-branch')}<span class="cf-bn"></span></span>
    <span class="sp"></span>
    <span class="ctx-meter" data-tip="上下文窗口已使用 38%（含 AGENTS.md 与 3 个附件）"><span class="cm-bar"><i style="width:38%"></i></span>38%</span>
  </div>`;
}
function syncComposer() {
  const p = prov(S.provider), pr = curProject(), t = curThread();
  $$('[data-composer]').forEach(c => {
    const id = c.dataset.composer;
    c.querySelector('.cmp-model').innerHTML = `${pvDot(p, 'xs')}<span>${esc(p.name)}</span><span class="mc-model">${esc(modelLabel(S.provider, S.model))}</span>${ic('chevron-down', 'chev')}`;
    c.querySelector('.cmp-effort').innerHTML = `${ic('brain')}<span>${S.effort}</span>`;
    c.querySelector('.cmp-perm').innerHTML = `${ic(PERMS[S.perm].icon)}<span>${PERMS[S.perm].label}</span>${ic('chevron-down', 'chev')}`;
    c.querySelector('.cmp-ctx').innerHTML = S.ctx[id].map((x, i) => ctxChip(x, id, i)).join('');
    const foot = $(`[data-foot="${id}"]`);
    if (foot) {
      foot.querySelectorAll('[data-env]').forEach(b => b.classList.toggle('active', b.dataset.env === S.env));
      foot.querySelector('.cf-bn').textContent = id === 'main' && t ? (t.branch || pr.branch) : S.env === 'worktree' ? `新 Worktree ← ${pr.branch}` : S.env === 'cloud' ? `云端 ← ${pr.branch}` : `${curWs() ? wsShort(curWs()) + ' · ' : ''}${pr.branch}`;
    }
  });
  icons();
}
function autoGrow(ta) { ta.style.height = 'auto'; ta.style.height = Math.min(ta.scrollHeight, 220) + 'px'; }
function submitComposer(id) {
  const ta = $('#' + id + '-input'); if (!ta) return;
  const text = ta.value.trim(), ctx = S.ctx[id];
  if (!text && !ctx.length) { const c = ta.closest('.composer'); c.classList.add('shake'); setTimeout(() => c.classList.remove('shake'), 400); return; }
  closeMenu();
  // 先检查目标工作区有没有其他线程在写（见 workspace.js · wsGuard）；取消时保留输入
  wsSubmit(id, text, ctx, () => { ta.value = ''; autoGrow(ta); S.ctx[id] = []; syncComposer(); });
}
const SLASH = [
  ['plan', '先制定计划，确认后再执行'], ['review', '审查当前分支的改动'], ['test', '运行测试并修复失败用例'], ['commit', '生成提交信息并提交'],
  ['workflow', '把任务交给一个工作流运行'], ['schedule', '把这个任务设为定时自动化'], ['model', '切换 Agent / 模型'], ['init', '生成或更新 AGENTS.md'], ['compact', '压缩上下文'],
];
function suggest(ta) {
  const pos = ta.selectionStart, before = ta.value.slice(0, pos);
  const m = before.match(/(^|\s)([\/@#])([^\s\/@#]*)$/);
  if (!m || (m[2] === '/' && before.trim() !== '/' + m[3])) { if (S.menu?.keepFocus) closeMenu(); return; }
  const trig = m[2], q = m[3], start = pos - q.length - 1;
  const cmp = ta.closest('[data-composer]').dataset.composer;
  const take = chip => { ta.value = ta.value.slice(0, start) + ta.value.slice(pos); ta.setSelectionRange(start, start); if (!S.ctx[cmp].some(c => c[1] === chip[1])) S.ctx[cmp].push(chip); syncComposer(); ta.focus(); };
  let items = [];
  if (trig === '/') items = SLASH.filter(([c]) => fuzzy(q, c)).map(([c, h]) => ({ icon: 'slash', label: '/' + c, hint: h, run: () => {
    ta.value = ta.value.slice(0, start) + '/' + c + ' ' + ta.value.slice(pos); ta.focus();
    if (c === 'model') { ta.value = ''; modelMenu(ta.closest('.composer').querySelector('.cmp-model')); }
    if (c === 'schedule') { const v = ta.value.replace('/schedule', '').trim(); ta.value = ''; newAutomationDialog(v); }
    if (c === 'workflow') { ta.value = ''; openMenu(ta.closest('.composer'), WORKFLOWS.map(w => ({ icon: 'workflow', label: esc(w.name), text: w.name, hint: w.ver, run: () => { S.ctx[cmp].push(['wf', w.name]); syncComposer(); ta.focus(); } })), { above: true, width: 360, title: '选择工作流' }); }
  } }));
  if (trig === '@') items = [...projFiles().map(f => ({ f, l: base(f), h: dir(relPath(f)) })), ...projSymbols().map(s => ({ f: s.file, l: s.name, h: `${s.kind} · ${base(s.file)}:${s.line}`, sym: true }))]
    .filter(x => fuzzy(q, x.l + x.h)).slice(0, 12)
    .map(x => ({ icon: x.sym ? 'braces' : 'file-code', label: esc(x.l), text: x.l, hint: esc(x.h), run: () => take(['file', x.sym ? `${x.l}()` : x.f]) }));
  if (trig === '#') {
    const res = [
      ...DB.sources.map(s => ({ icon: 'database', l: s.name, h: s.type + (s.ro ? ' · 只读' : ''), c: ['db', s.name] })),
      ...SSH_GROUPS.flatMap(g => g.hosts).map(h => ({ icon: 'server', l: h.name, h: h.addr, c: ['ssh', h.name] })),
      { icon: 'globe', l: 'POST 部分退款', h: 'api/orders.http', c: ['http', 'POST /orders/10293/refund'] },
      { icon: 'globe', l: 'GET 查询订单', h: 'api/orders.http', c: ['http', 'GET /orders/10293'] },
      ...Object.entries(S.bps).flatMap(([f, set]) => [...set].map(l => ({ icon: 'circle-dot', l: `断点 ${base(f)}:${l}`, h: '行断点', c: ['bp', `${base(f)}:${l}`] }))),
      ...(S.debug ? [{ icon: 'bug', l: '调试快照', h: `calc.go:${DEBUG_STEPS[S.debug.idx].line} · 变量与调用栈`, c: ['dbg', `调试快照 · calc.go:${DEBUG_STEPS[S.debug.idx].line}`] }] : []),
      { icon: 'square-terminal', l: '终端输出', h: '最近 50 行', c: ['term', '终端输出（最近 50 行）'] },
      ...GIT.local.map(b => ({ icon: 'git-branch', l: '分支 ' + b, h: 'Git', c: ['git', b] })),
    ];
    items = res.filter(x => fuzzy(q, x.l + x.h)).slice(0, 14).map(x => ({ icon: x.icon, label: esc(x.l), text: x.l, hint: esc(x.h), run: () => take(x.c) }));
  }
  if (!items.length) { closeMenu(); return; }
  openMenu(ta.closest('.composer'), items, { above: true, keepFocus: true, width: 440, cls: 'sugg', title: { '/': '命令', '@': '文件与符号', '#': 'IDE 资源 · 数据库 / SSH / HTTP / 断点 / Git' }[trig] });
}
function modelMenu(anchor, onPick, cur) {
  const sel = (cur || [S.provider, S.model]).join('|');
  const items = [];
  [['cli', '官方 CLI Agent'], ['api', '自定义 API']].forEach(([k, h]) => {
    items.push({ header: h });
    PROVIDERS.filter(p => p.kind === k).forEach(p => p.models.forEach(m => items.push({
      dot: p.color, letter: p.letter, text: p.name + ' ' + m.label, label: `${esc(p.name)} <span class="muted">· ${esc(m.label)}</span>`,
      hint: p.status === 'missing' ? '未安装' : p.kind === 'api' ? esc(p.protocol) : '', disabled: p.status === 'missing',
      checked: sel === p.id + '|' + m.id, run: () => onPick ? onPick(p.id, m.id) : setModel(p.id, m.id) })));
  });
  items.push({ sep: true }, { icon: 'settings-2', label: '管理模型接入…', hint: 'CLI / API Key / 自定义名称', run: () => openSettings('models') });
  openMenu(anchor, items, { search: '搜索模型或接入名称', width: 360, above: !!anchor?.closest?.('.composer') });
}
function setModel(pid, mid) { S.provider = pid; S.model = mid; syncComposer(); renderStatusbar(); toast(`已切换到 <b>${esc(prov(pid).name)}</b> · ${esc(modelLabel(pid, mid))}`, 'ok', 'cpu'); }
function effortMenu(anchor) {
  openMenu(anchor, [['低', '最快，适合简单修改'], ['中', '平衡'], ['高', '复杂任务（默认）'], ['极高', '架构级改动，耗时更长']].map(([l, h]) => ({ icon: 'brain', label: l, hint: h, checked: S.effort === l, run: () => { S.effort = l; syncComposer(); } })), { title: '推理强度', width: 280, above: true });
}
function permMenu(anchor) {
  openMenu(anchor, Object.entries(PERMS).map(([k, p]) => ({ icon: p.icon, label: p.label, hint: p.hint, checked: S.perm === k, danger: k === 'full', run: () => { S.perm = k; syncComposer(); } })), { title: '权限模式（本线程）', width: 400, above: true, align: 'right' });
}
function attachMenu(anchor) {
  const cmp = anchor.closest('[data-composer]').dataset.composer;
  const add = c => { S.ctx[cmp].push(c); syncComposer(); };
  openMenu(anchor, [
    { icon: 'image', label: '图片或截图…', run: () => add(['img', '截图 2026-12-07 10.48.png']) },
    { icon: 'file-code', label: '当前文件', hint: base(S.activeFile), run: () => add(['file', S.activeFile]) },
    { icon: 'text-cursor', label: '当前光标所在函数', hint: 'CalcRefund', run: () => add(['sel', 'CalcRefund()']) },
    { icon: 'square-terminal', label: '终端输出', run: () => add(['term', '终端输出（最近 50 行）']) },
    { icon: 'bug', label: '调试快照', disabled: !S.debug, hint: S.debug ? '' : '无调试会话', run: () => add(['dbg', '调试快照 · calc.go']) },
    { icon: 'git-compare', label: '当前分支 Diff', run: () => add(['git', 'fix/refund-precision 的 Diff']) },
  ], { width: 300, above: true });
}

/* ================= 随处搜索 / 最近文件 / 速查 ================= */
const SE_TABS = [['all', '全部'], ['classes', '类型'], ['files', '文件'], ['symbols', '符号'], ['actions', '操作'], ['threads', '线程'], ['text', '文本']];
const SE_PH = { all: '搜索文件、类型、符号、操作与线程', classes: '输入类型名称', files: '输入文件名', symbols: '输入符号名称', actions: '输入操作名称，例如「提交」「调试」「模型」', threads: '搜索 Agent 线程', text: '在文件中查找文本' };
function openSearch(tab = 'all', q = '') {
  closeMenu(); closeOverlay('switcher');
  S.se = { tab, idx: 0, rows: [] };
  $('#seOverlay').innerHTML = `<div class="se">
    <div class="se-tabs" id="seTabs"></div>
    <div class="se-input">${ic('search')}<input id="seInput" autocomplete="off" spellcheck="false"></div>
    <div class="se-results" id="seResults"></div>
    <div class="se-foot"><span>${kbdHtml('ArrowUp')}${kbdHtml('ArrowDown')} 选择</span><span>${kbdHtml('Enter')} 打开</span><span>${kbdHtml('Tab')} 切换分类</span><span class="sp"></span><span>${kbdHtml(keyOf('searchEverywhere'))} 随处搜索</span><span>${kbdHtml(keyOf('findAction'))} 查找操作</span></div></div>`;
  openOverlay('se');
  const inp = $('#seInput'); inp.value = q;
  inp.addEventListener('input', () => { S.se.idx = 0; seRender(); });
  seTabs(); seRender();
  setTimeout(() => { inp.focus(); inp.select(); }, 0);
}
function seTabs() {
  $('#seTabs').innerHTML = SE_TABS.map(([k, l]) => `<button class="se-tab ${k === S.se.tab ? 'active' : ''}" data-act="seTab" data-tab="${k}">${l}</button>`).join('') + `<span class="sp"></span><label class="se-opt"><input type="checkbox"> 包含非项目条目</label>`;
  $('#seInput').placeholder = SE_PH[S.se.tab];
}
function seGroups(tab, q) {
  const F = (arr, key) => q ? arr.filter(x => fuzzy(q, key(x))) : arr;
  const g = [];
  const symIcon = k => ic(symIconName(k), 'c-' + ({ class: 'struct', record: 'struct', method: 'func' }[k] || k));
  if (tab === 'all' || tab === 'classes') g.push(['类型', F(projSymbols().filter(s => ['struct', 'interface', 'type', 'class', 'record'].includes(s.kind)), s => s.name).map(s => ({ icon: symIcon(s.kind), label: s.name, sub: `${s.file}:${s.line}`, run: () => openFileAt(s.file, s.line) }))]);
  if (tab === 'all' || tab === 'files') g.push(['文件', F(projFiles(), f => relPath(f)).map(f => ({ icon: fileIcon(f), label: base(f), sub: dir(relPath(f)) || '/', run: () => openFile(f) }))]);
  if (tab === 'all' || tab === 'symbols') g.push(['符号', F(projSymbols(), s => s.name).map(s => ({ icon: symIcon(s.kind), label: s.name, sub: `${s.kind} · ${base(s.file)}:${s.line}`, run: () => openFileAt(s.file, s.line) }))]);
  if (tab === 'all' || tab === 'actions') g.push(['操作', F(KEYMAP, a => a.label + a.cat).map(a => ({ icon: ic('zap', 'c-act'), label: a.label, sub: a.cat, kbd: keyOf(a), run: () => trigger(a.id) }))]);
  if (tab === 'all' || tab === 'threads') g.push(['Agent 线程', F(THREADS, t => t.title + t.project).map(t => ({ icon: STATUS_DOT[t.status], label: t.title, sub: t.project, run: () => openThread(t.id) }))]);
  if (tab === 'text' && q) {
    const hits = [];
    for (const f of projFiles()) FILES[f].split('\n').forEach((l, i) => { if (l.toLowerCase().includes(q.toLowerCase())) hits.push({ icon: fileIcon(f), label: l.trim(), sub: `${base(f)}:${i + 1}`, run: () => openFileAt(f, i + 1), plain: true }); });
    g.push(['匹配', hits.slice(0, 40)]);
  }
  return g.map(([h, items]) => [h, tab === 'all' ? items.slice(0, q ? 5 : 3) : items]).filter(x => x[1].length);
}
function seRender() {
  const q = $('#seInput').value.trim();
  const groups = seGroups(S.se.tab, q);
  const box = $('#seResults'); S.se.rows = [];
  if (!groups.length) {
    box.innerHTML = q ? `<div class="se-empty">${ic('sparkles')}<div>没有找到「${esc(q)}」</div><div class="muted">按 ${kbdHtml('Enter')} 让 Agent 在整个项目中查找并解释</div></div>` : `<div class="se-empty muted">输入以搜索</div>`;
    S.se.fallback = q; icons(); return;
  }
  S.se.fallback = null;
  let html = '';
  groups.forEach(([h, items]) => {
    html += `<div class="se-h">${h}</div>`;
    items.forEach(it => { const i = S.se.rows.length; S.se.rows.push(it); html += `<div class="se-row ${i === S.se.idx ? 'sel' : ''}" data-i="${i}">${it.icon}<span class="se-label ${it.plain ? 'mono' : ''}">${it.plain ? esc(it.label) : hlMatch(it.label, q)}</span>${it.sub ? `<span class="se-sub">${esc(it.sub)}</span>` : ''}<span class="sp"></span>${it.kbd ? kbdHtml(it.kbd) : ''}</div>`; });
  });
  box.innerHTML = html;
  box.querySelectorAll('.se-row').forEach(r => { r.addEventListener('mousemove', () => seSel(+r.dataset.i)); r.addEventListener('click', () => seRun(+r.dataset.i)); });
  icons();
}
function seSel(i) { if (!S.se || i === S.se.idx) return; S.se.idx = i; $$('#seResults .se-row').forEach(r => r.classList.toggle('sel', +r.dataset.i === i)); $(`#seResults .se-row[data-i="${i}"]`)?.scrollIntoView({ block: 'nearest' }); }
function seRun(i) {
  const it = S.se.rows[i];
  if (!it) { const q = S.se.fallback; closeOverlay('se'); if (q) { setView('thread'); const ta = $('#main-input'); ta.value = `在项目中查找「${q}」，说明它在哪里、做什么用`; autoGrow(ta); ta.focus(); } return; }
  closeOverlay('se'); it.run();
}
function openSwitcher() {
  closeMenu(); closeOverlay('se');
  if (S.sw) { S.sw.idx = (S.sw.idx + 1) % S.sw.files.length; swRender(); return; }
  const files = S.recent.filter(f => FILES[f]);
  S.sw = { idx: Math.min(1, files.length - 1), files };
  $('#switcherOverlay').innerHTML = `<div class="switcher"><div class="sw-head"><b>最近的文件</b><span class="sp"></span><span class="muted sm">再次按 ${kbdHtml(keyOf('recentFiles'))} 向下切换 · ${kbdHtml('Enter')} 打开</span></div>
    <div class="sw-body"><div class="sw-col sw-tools">${TOOLS.map(t => `<div class="sw-row" data-act="tool" data-tool="${t.id}">${ic(t.icon)}<span>${t.label}</span><span class="sp"></span>${kbdHtml(keyOf('tw.' + t.id))}</div>`).join('')}</div><div class="sw-col sw-files" id="swFiles"></div></div></div>`;
  openOverlay('switcher'); swRender();
}
function swRender() {
  $('#swFiles').innerHTML = S.sw.files.map((f, i) => `<div class="sw-row ${i === S.sw.idx ? 'sel' : ''}" data-act="swOpen" data-path="${f}">${fileIcon(f)}<span>${base(f)}</span><span class="muted sm">${dir(f)}</span>${DIFFS.some(d => d.file === f) ? '<span class="dot-mod"></span>' : ''}</div>`).join('');
  icons();
}
function openCheat() {
  closeMenu();
  const cats = [...new Set(KEYMAP.map(a => a.cat))];
  $('#cheatOverlay').innerHTML = `<div class="cheat"><div class="dlg-head">${ic('keyboard')}<h3>快捷键速查 · ${S.keymap === 'mac' ? 'GoLand (macOS)' : 'GoLand (Windows / Linux)'}</h3><span class="sp"></span><button class="btn sm" data-act="openSettings" data-sec="keymap">自定义…</button><button class="icon-btn" data-act="closeCheat">${ic('x')}</button></div>
    <div class="cheat-body">${cats.map(c => `<div class="cheat-col"><h4>${c}</h4>${KEYMAP.filter(a => a.cat === c && keyOf(a)).map(a => `<div class="cheat-row" data-act="cheatRun" data-id="${a.id}"><span>${esc(a.label)}</span>${kbdHtml(keyOf(a))}</div>`).join('')}</div>`).join('')}</div>
    <div class="cheat-foot muted">${ic('info')}原型运行在浏览器里：⌘N、⌘T、⌘W、⌘1–9 等组合可能被浏览器保留；桌面版（Electron / Tauri）会完整接管。点击任一行可直接执行。</div></div>`;
  openOverlay('cheat'); icons();
}

/* ================= 设置：见 settings.js ================= */
function handleCapture(e) {
  e.preventDefault(); e.stopPropagation();
  if (e.key === 'Escape') { S.capture = null; rerenderSettings(); return; }
  const c = comboOf(e); if (!c) return;
  const a = KEYMAP.find(x => x.id === S.capture);
  S.customKeys[a.id] = { ...(S.customKeys[a.id] || {}), [S.keymap]: normCombo(c) };
  S.capture = null; rerenderSettings(); renderStripe();
  toast(`已将「${esc(a.label)}」绑定到 ${kbdHtml(c)}`, 'ok', 'keyboard');
}
function toggleTheme() { setTheme(document.documentElement.dataset.theme === 'light' ? 'dark' : 'light'); }
function setTheme(t) {
  S.themePref = t;
  const real = t === 'system' ? (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark') : t;
  document.documentElement.dataset.theme = real;
  rerenderSettings(); saveLayout();
}

/* ================= 事件分发 ================= */
const ACT = {
  view: el => setView(el.dataset.view),
  newThread: () => newThread(),
  thread: el => { closeOverlay('switcher'); openThread(el.dataset.thread); },
  toggleProj: el => { const id = el.closest('[data-proj]').dataset.proj; S.expanded.has(id) ? S.expanded.delete(id) : S.expanded.add(id); renderSidebar(); },
  newThreadIn: el => { const id = el.closest('[data-proj]').dataset.proj; if (id !== S.project) switchProject(id, true); newThread(); },
  tool: el => { closeOverlay('switcher'); setTool(el.dataset.tool); },
  openTool: el => setTool(el.dataset.tool, true),
  openDiff: el => { if (el.dataset.nodiff) { toast('原型中只有 order-service「修复部分退款」线程带完整 Diff', 'info', 'git-compare'); return; } openDiffFile(el.dataset.file); },
  approve: el => approve(el.dataset.id, !!el.dataset.always),
  deny: el => deny(el.dataset.id),
  send: el => submitComposer(el.dataset.cmp),
  pickModel: el => modelMenu(el),
  pickEffort: el => effortMenu(el),
  pickPerm: el => permMenu(el),
  setEnv: el => { S.env = el.dataset.env; syncComposer(); },
  rmCtx: el => { S.ctx[el.dataset.cmp].splice(+el.dataset.i, 1); syncComposer(); },
  attach: el => attachMenu(el),
  projectMenu: el => wsMenu(el),
  branchMenu: el => branchMenu(el.id === 'branchWidget' ? el : $('#branchWidget')),
  runMenu: el => runMenu(el),
  run: () => trigger('run'), debug: () => trigger('debug'), stop: () => trigger('stop'),
  trig: el => trigger(el.dataset.id),
  toggleSidebar: () => toggleSidebar(),
  toggleIde: () => setIde(!S.ideOpen),
  search: () => openSearch('all'),
  seTab: el => { S.se.tab = el.dataset.tab; S.se.idx = 0; seTabs(); seRender(); $('#seInput').focus(); },
  swOpen: el => { closeOverlay('switcher'); openFile(el.dataset.path); },
  openSettings: el => openSettings(el.dataset.sec),
  setSec: el => { S.setSec = el.dataset.sec; S.capture = null; renderSettings(); },
  closeSettings: () => closeOverlay('settings'),
  closeDialog: () => closeOverlay('dialog'),
  closeCheat: () => closeOverlay('cheat'),
  openCheat: () => openCheat(),
  cheatRun: el => { closeOverlay('cheat'); trigger(el.dataset.id); },
  editKey: el => { S.capture = el.dataset.id; rerenderSettings(); },
  kmReset: () => { S.customKeys = {}; rerenderSettings(); renderStripe(); toast('已恢复默认 GoLand 键位', 'ok', 'keyboard'); },
  setPerm: el => { S.perm = el.dataset.perm; rerenderSettings(); syncComposer(); },
  setTheme: el => setTheme(el.dataset.theme),
  gotoMcp: () => { closeOverlay('settings'); S.extTab = 'mcp'; setView('extensions'); },
  toast: el => toast(esc(el.dataset.msg), el.dataset.kind || 'info'),
  toggleOn: el => el.classList.toggle('on'),
  addApi: () => { $('#apiForm').innerHTML = apiFormHTML(); icons(); $('#af-name').focus(); },
  cancelApi: () => { $('#apiForm').innerHTML = ''; },
  testApi: () => {
    const r = $('#af-test'); const url = $('#af-url').value.trim();
    if (!url) { r.innerHTML = `<span class="err">${ic('circle-x')}请先填写 Base URL</span>`; icons(); return; }
    r.innerHTML = '<span class="spinner xs"></span> 正在测试…';
    setTimeout(() => { r.innerHTML = `<span class="ok">${ic('circle-check')}连接成功 · 返回 ${($('#af-models').value.split(',').filter(Boolean).length || 3)} 个模型 · 312 ms</span>`; icons(); }, 800);
  },
  saveApi: () => {
    const name = $('#af-name').value.trim();
    if (!name) { $('#af-name').classList.add('invalid'); $('#af-name').focus(); return; }
    const models = $('#af-models').value.split(',').map(s => s.trim()).filter(Boolean);
    const key = $('#af-key').value;
    PROVIDERS.push({ id: 'api' + Date.now(), kind: 'api', name, protocol: $('#af-proto').value.replace(/ \(.*\)/, ''), baseUrl: $('#af-url').value.trim() || '—', key: key ? key.slice(0, 3) + '••••••••' + key.slice(-4) : '—', color: $('#af-color').value, letter: [...name][0].toUpperCase(), status: 'ok', models: (models.length ? models : ['default']).map(m => ({ id: m, label: m })) });
    rerenderSettings(); syncComposer();
    toast(`已添加「${esc(name)}」，可在模型选择器、工作流节点和自动化中使用`, 'ok', 'plug');
  },
  addCli: () => openDialog({ title: '添加自定义 CLI Agent', icon: 'terminal', body: `<label class="fld"><span>显示名称</span><input class="inp" placeholder="例如：内部 Agent"></label><label class="fld"><span>启动命令</span><input class="inp mono" placeholder="my-agent --acp"></label><label class="fld"><span>通信协议</span><select class="inp"><option>ACP（Agent Client Protocol）</option><option>stream-json（stdin / stdout）</option><option>PTY（仅终端模式）</option></select></label><small class="muted">支持 ACP 的 CLI 可获得完整的工具调用、Diff 与审批展示；PTY 模式会在终端中运行。</small>`, actions: [{ label: '取消', ghost: true }, { label: '添加', primary: true, run: () => toast('已添加自定义 CLI Agent（原型）', 'ok', 'terminal') }] }),
  installCli: el => { const p = prov(el.dataset.id); el.innerHTML = '<span class="spinner xs"></span>安装中…'; setTimeout(() => { p.status = 'ok'; p.version = '0.4.2'; p.path = '/opt/homebrew/bin/' + p.cmd; p.auth = '需要登录'; rerenderSettings(); toast(`${esc(p.name)} 已安装`, 'ok', 'download'); }, 1200); },
  rescanCli: () => toast('已重新检测：4 个 CLI，3 个可用', 'ok', 'refresh-cw'),
  createPR: () => createPR(),
  threadMore: el => openMenu(el, [
    { icon: 'pencil', label: '重命名', run: () => toast('重命名线程（原型）') },
    { icon: 'cloud-upload', label: '移到云端继续运行', run: () => toast('线程已交给云端 Agent，可关闭本机', 'ok', 'cloud') },
    { icon: 'workflow', label: '转为工作流…', run: () => { setView('workflows'); toast('已根据线程步骤生成工作流草稿（原型）', 'ok', 'workflow'); } },
    { icon: 'calendar-clock', label: '设为定时自动化…', run: () => newAutomationDialog(curThread().title) },
    { sep: true },
    { icon: 'archive', label: '归档', run: () => toast('已归档（原型）') },
  ], { align: 'right', width: 240 }),
  filterRunning: () => { const t = THREADS.find(x => x.status === 'running'); if (t) openThread(t.id); },
  openApproval: () => { const t = THREADS.find(x => x.status === 'approval'); if (t) openThread(t.id); },
  notifications: el => openMenu(el, [{ header: '通知' }, ...INBOX.map(i => ({ icon: i.ok ? 'circle-check' : 'triangle-alert', label: esc(i.title), text: i.title, hint: i.time, run: () => i.thread ? openThread(i.thread) : setView('automations') }))], { align: 'right', above: true, width: 420 }),
  useSugg: el => { const ta = $('#nt-input'); ta.value = el.dataset.text; autoGrow(ta); ta.focus(); },
};
const CHG = {
  kmSelect: el => { S.keymap = el.value; rerenderSettings(); renderStripe(); renderTitlebar(); renderStatusbar(); syncComposer(); },
};

function createPR() {
  openDialog({ title: '创建 Pull Request', icon: 'git-pull-request', width: 600, body: `
    <div class="row gap sm muted">${ic('git-branch')}<code>fix/refund-precision</code> → <code>main</code><span class="sp"></span>${diffStat(...totalDiff())}</div>
    <label class="fld"><span>标题</span><input class="inp" value="fix(refund): 部分退款金额按 decimal 分摊，修复少退 0.01 元"></label>
    <label class="fld"><span>描述 <button class="btn xs ghost" data-act="toast" data-msg="已重新生成描述">${ic('sparkles')}重新生成</button></span><textarea class="inp" rows="7">## 问题\nCalcRefund 使用 float64 计算比例并用 math.Floor 截断，部分退款会少退 0.01 元（线上 7 天 5 笔）。\n\n## 修改\n- 改用 shopspring/decimal，比例保留 16 位，最终 Round(2)\n- 新增 4 个用例\n\n## 测试\nmake test：128 通过，refund 覆盖率 96.4%</textarea></label>
    <div class="row gap"><label class="fld grow"><span>审查者</span><input class="inp" value="zhang.wei, li.na"></label><label class="fld"><span>AI 预审</span><select class="inp"><option>工作流：PR 多模型审查</option><option>不预审</option></select></label></div>`,
    actions: [{ label: '取消', ghost: true }, { label: '创建草稿', }, { label: '创建 PR', primary: true, run: () => toast('已创建 PR <b>#491</b>，「PR 多模型审查」工作流已开始运行', 'ok', 'git-pull-request') }] });
}
function pushDialog() {
  openDialog({ title: '推送提交', icon: 'arrow-up-from-line', width: 540, body: `<div class="row gap sm">${ic('git-branch')}<code>${esc(curProject().branch)}</code> → <code>origin/${esc(curProject().branch)}</code></div>
    <div class="push-list">${GIT.commits.slice(0, 2).map(c => `<div class="push-row"><code class="muted">${c.h}</code><span>${esc(c.msg)}</span><span class="sp"></span><span class="muted sm">${c.author}</span></div>`).join('')}</div>
    <label class="chk"><input type="checkbox" checked> 推送后创建 PR</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '推送', primary: true, run: () => toast(`已推送 2 个提交到 origin/${esc(curProject().branch)}`, 'ok', 'arrow-up-from-line') }] });
}
function cloneDialog() {
  openDialog({ title: '从 Git 克隆', icon: 'git-fork', width: 520, body: `<label class="fld"><span>仓库 URL</span><input class="inp mono" placeholder="git@github.com:acme/repo.git"></label><label class="fld"><span>目录</span><input class="inp mono" value="~/work/"></label><label class="chk"><input type="checkbox" checked> 克隆完成后让 Agent 阅读代码库并生成 AGENTS.md</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '克隆', primary: true, run: () => toast('开始克隆（原型）', 'info', 'git-fork') }] });
}
function updateProject() {
  toast('<span class="spinner xs"></span> 正在拉取 origin…', 'info', 'arrow-down-to-line');
  setTimeout(() => toast(`已更新 <b>${esc(curProject().branch)}</b>：拉取 3 个提交（rebase），无冲突`, 'ok', 'arrow-down-to-line'), 1100);
}
function vcsPopup() {
  openMenu(null, [
    { num: 1, icon: 'git-commit-horizontal', label: '提交…', kbd: keyOf('commit'), run: () => trigger('commit') },
    { num: 2, icon: 'arrow-up-from-line', label: '推送…', kbd: keyOf('push'), run: () => pushDialog() },
    { num: 3, icon: 'arrow-down-to-line', label: '更新项目…', kbd: keyOf('update'), run: () => updateProject() },
    { num: 4, icon: 'git-branch', label: '分支…', run: () => branchMenu($('#branchWidget')) },
    { num: 5, icon: 'history', label: '显示历史', run: () => setTool('git', true) },
    { num: 6, icon: 'archive', label: '储藏更改…', run: () => toast('已储藏 3 个文件的更改', 'ok', 'archive') },
    { num: 7, icon: 'sparkles', label: '让 Agent 写提交信息', accent: true, run: () => { setTool('changes', true); toast('已生成提交信息', 'ok', 'sparkles'); } },
    { num: 8, icon: 'sparkles', label: '让 Agent 解决合并冲突…', accent: true, run: () => toast('当前没有冲突', 'info') },
  ], { title: 'VCS 操作', width: 320 });
}

/* ================= 键盘 ================= */
let lastShift = 0;
function overlayKey(e) {
  const stop = () => { e.preventDefault(); e.stopPropagation(); return true; };
  if (isOpen('dialog')) {
    if (e.key === 'Escape') { closeOverlay('dialog'); return stop(); }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { $('#dialogOverlay .btn.primary')?.click(); return stop(); }
    return false;
  }
  if (S.se) {
    if (e.key === 'ArrowDown') { seSel(Math.min(S.se.rows.length - 1, S.se.idx + 1)); return stop(); }
    if (e.key === 'ArrowUp') { seSel(Math.max(0, S.se.idx - 1)); return stop(); }
    if (e.key === 'Enter') { seRun(S.se.idx); return stop(); }
    if (e.key === 'Tab') { const i = SE_TABS.findIndex(t => t[0] === S.se.tab); S.se.tab = SE_TABS[(i + (e.shiftKey ? SE_TABS.length - 1 : 1)) % SE_TABS.length][0]; S.se.idx = 0; seTabs(); seRender(); return stop(); }
    if (e.key === 'Escape') { closeOverlay('se'); return stop(); }
    return false;
  }
  if (S.sw) {
    const n = S.sw.files.length;
    if (e.key === 'ArrowDown') { S.sw.idx = (S.sw.idx + 1) % n; swRender(); return stop(); }
    if (e.key === 'ArrowUp') { S.sw.idx = (S.sw.idx + n - 1) % n; swRender(); return stop(); }
    if (e.key === 'Enter') { const f = S.sw.files[S.sw.idx]; closeOverlay('switcher'); openFile(f); return stop(); }
    if (e.key === 'Escape') { closeOverlay('switcher'); return stop(); }
    return false;
  }
  if (isOpen('runcfg')) {
    if (e.key === 'Escape') { closeOverlay('runcfg'); return stop(); }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { ACT.rcOk(); return stop(); }
    return false;
  }
  if (e.key === 'Escape' && (isOpen('cheat') || isOpen('settings'))) { closeOverlay(isOpen('cheat') ? 'cheat' : 'settings'); return stop(); }
  return false;
}
function onKeyDown(e) {
  if (e.isComposing || e.keyCode === 229) return;
  if (S.capture) { handleCapture(e); return; }
  if (e.key === 'Shift') {
    if (!e.repeat && !e.ctrlKey && !e.altKey && !e.metaKey) {
      const now = performance.now();
      if (now - lastShift < 400) { lastShift = 0; trigger('searchEverywhere', true); }
      else lastShift = now;
    }
    return;
  }
  lastShift = 0;
  if (menuKey(e)) return;
  if (overlayKey(e)) return;
  const combo = comboOf(e); if (!combo) return;
  const typing = isTyping(e.target);
  const hasMod = e.ctrlKey || e.altKey || e.metaKey;
  if (typing && !hasMod && !/^(Shift\+)?(F\d+|Escape)$/.test(combo)) return;
  if (!typing && !hasMod && (e.key === 'Delete' || e.key === 'Backspace') && S.view === 'workflows' && S.wf.sel) { deleteSelectedNode(); e.preventDefault(); return; }
  const a = findAction(combo);
  if (a) { e.preventDefault(); e.stopPropagation(); trigger(a.id, true); return; }
  if (e.key === 'Escape' && closeTop()) e.preventDefault();
}

/* ================= 启动 ================= */
function boot() {
  $('#mainComposer').innerHTML = composerHTML('main', '继续对话：描述任务，@ 引用文件，# 引用数据库 / SSH / HTTP / 断点，/ 使用命令');
  document.addEventListener('click', e => {
    const el = e.target.closest('[data-act]');
    if (!el || el.disabled) return;
    const fn = ACT[el.dataset.act]; if (!fn) return;
    if (!['INPUT', 'LABEL', 'SELECT'].includes(el.tagName)) e.preventDefault();
    fn(el, e);
  });
  document.addEventListener('change', e => { const el = e.target.closest('[data-change]'); if (el && CHG[el.dataset.change]) CHG[el.dataset.change](el, e); });
  document.addEventListener('input', e => {
    const t = e.target;
    if (t.classList.contains('cmp-input')) { autoGrow(t); suggest(t); }
    if (t.id === 'kmSearch') { S.kmQuery = t.value; rerenderSettings(); const k = $('#kmSearch'); k.focus(); k.setSelectionRange(k.value.length, k.value.length); }
    if (t.dataset.input && INPUTS[t.dataset.input]) INPUTS[t.dataset.input](t);
  });
  document.addEventListener('keydown', e => {
    const t = e.target;
    if (t.classList?.contains('cmp-input') && e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault(); submitComposer(t.closest('[data-composer]').dataset.composer);
    }
    if (t.classList?.contains('cmp-input') && e.key === 'Escape') t.blur();
  });
  window.addEventListener('keydown', onKeyDown, true);
  document.addEventListener('mousedown', e => {
    if (S.menu && !menuContains(e.target)) closeMenu();
    const ov = e.target.classList?.contains('overlay') ? e.target : null;
    if (ov) closeOverlay(ov.id.replace('Overlay', ''));
  });
  initTooltips(); initLayout(); initIde();
  const restored = restoreLayout();   // 恢复上次的窗口布局与主题
  if (!restored && innerWidth < 1100) setSidebar(false);
  renderTitlebar(); renderSidebar(); renderStatusbar(); renderStripe();
  S.forceScroll = true; renderThread();
  applyAgent(); layoutIde();
  icons();
  wsBoot(); // 「在新窗口中打开」：#ws=… 打开指定的工作区并锁定
  setTimeout(() => showHud('提示：按两下 Shift 随处搜索，按 ? 查看全部快捷键', ''), 900);
}
const INPUTS = {};
