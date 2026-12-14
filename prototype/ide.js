/* Omni 原型 —— 右侧 IDE 工具窗口：编辑器、变更、Git、调试、数据库、SSH、HTTP、终端 */
'use strict';

/* ================= 语法高亮 ================= */
const GO_KW = new Set('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var'.split(' '));
const GO_BI = new Set('string int int64 int32 float64 error bool any byte rune nil true false len make new append cap'.split(' '));
const SQL_KW = new Set('select from where join on and or as order by desc asc limit interval now group having insert update delete into values set left inner outer is not null in like between case when then else end with count sum avg distinct explain date_trunc'.split(' '));

function tokenize(src, rules) {
  let out = '', i = 0;
  outer: while (i < src.length) {
    const rest = src.slice(i);
    for (const [re, cls] of rules) {
      const m = rest.match(re);
      if (m && m[0].length) {
        const c = typeof cls === 'function' ? cls(m[0], src.slice(i + m[0].length), src.slice(0, i)) : cls;
        out += c ? `<span class="${c}">${esc(m[0])}</span>` : esc(m[0]);
        i += m[0].length; continue outer;
      }
    }
    out += esc(src[i]); i++;
  }
  return out;
}
const GO_RULES = [
  [/^\/\/.*/, 't-com'], [/^"(?:[^"\\]|\\.)*"?/, 't-str'], [/^`[^`]*`?/, 't-str'], [/^\d+(\.\d+)?/, 't-num'],
  [/^[A-Za-z_]\w*/, (w, after, prev) => GO_KW.has(w) ? 't-kw' : GO_BI.has(w) ? 't-bi'
    : /^\(/.test(after) && /func\s+(\([^)]*\)\s*)?$/.test(prev) ? 't-fnd' : /^\(/.test(after) ? 't-fn'
    : /\.$/.test(prev) ? 't-field' : /^[A-Z]/.test(w) ? 't-type' : ''],
];
const SQL_RULES = [[/^--.*/, 't-com'], [/^'[^']*'?/, 't-str'], [/^\d+(\.\d+)?/, 't-num'], [/^[A-Za-z_]\w*/, (w, after) => SQL_KW.has(w.toLowerCase()) ? 't-kw' : /^\(/.test(after) ? 't-fn' : '']];
const JSON_RULES = [[/^"(?:[^"\\]|\\.)*"(?=\s*:)/, 't-field'], [/^"(?:[^"\\]|\\.)*"/, 't-str'], [/^-?\d+(\.\d+)?/, 't-num'], [/^(true|false|null)\b/, 't-kw']];
const VAR_RULE = [/^\{\{\w+\}\}/, 't-var'];
// Java / Kotlin(.kts)、Python、TypeScript / JavaScript、Shell、YAML、TOML —— 语法高亮由内置 TextMate 语法提供，不依赖语言包
const JAVA_KW = new Set('abstract assert boolean break byte case catch char class continue default do double else enum extends final finally float for if implements import instanceof int interface long new package private protected public record return sealed short static super switch synchronized this throw throws try var void volatile while yield true false null val fun override object when'.split(' '));
const PY_KW = new Set('False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case'.split(' '));
const PY_BI = new Set('self cls print len range dict list set tuple str int float bool any all sum min max isinstance super field'.split(' '));
const TS_KW = new Set('abstract any as async await boolean break case catch class const constructor continue default delete do else enum export extends false finally for from function if implements import in instanceof interface let new null number of private protected public readonly return static string super switch this throw true try type typeof undefined unknown var void while yield'.split(' '));
const SH_KW = new Set('if then else elif fi for while do done case esac in function return exit set local export'.split(' '));
const C_STR = [[/^"(?:[^"\\]|\\.)*"?/, 't-str'], [/^'(?:[^'\\]|\\.)*'?/, 't-str']];
const C_COM = [[/^\/\/.*/, 't-com'], [/^\/\*.*?(?:\*\/|$)/, 't-com']];
const JAVA_RULES = [...C_COM, ...C_STR, [/^@\w+/, 't-ann'], [/^\d+(\.\d+)?[LlFfDd]?\b/, 't-num'],
  [/^[A-Za-z_$][\w$]*/, (w, after, prev) => JAVA_KW.has(w) ? 't-kw' : /^\s*\(/.test(after) && /[\w>\]]\s+$/.test(prev) && !/\b(new|return|throw)\s+$/.test(prev) ? 't-fnd'
    : /^\(/.test(after) ? 't-fn' : /\.$/.test(prev) ? 't-field' : /^[A-Z]/.test(w) ? 't-type' : '']];
const PY_RULES = [[/^#.*/, 't-com'], [/^[rbfu]{0,2}"""[^]*?(?:"""|$)/i, 't-str'], [/^[rbfu]{0,2}"(?:[^"\\]|\\.)*"?/i, 't-str'], [/^[rbfu]{0,2}'(?:[^'\\]|\\.)*'?/i, 't-str'],
  [/^@[\w.]+/, 't-ann'], [/^\d+(\.\d+)?/, 't-num'],
  [/^[A-Za-z_]\w*/, (w, after, prev) => PY_KW.has(w) ? 't-kw' : /\b(def|class)\s+$/.test(prev) ? 't-fnd' : PY_BI.has(w) ? 't-bi'
    : /^\(/.test(after) ? 't-fn' : /\.$/.test(prev) ? 't-field' : /^[A-Z]/.test(w) ? 't-type' : '']];
const TS_RULES = [...C_COM, ...C_STR, [/^`[^`]*`?/, 't-str'], [/^<\/?[A-Z][\w.]*/, 't-type'], [/^<\/?[a-z][\w-]*(?=[\s>\/])/, 't-kw'], [/^\d+(\.\d+)?/, 't-num'],
  [/^[A-Za-z_$][\w$]*/, (w, after, prev) => TS_KW.has(w) ? 't-kw' : /\bfunction\s+$/.test(prev) ? 't-fnd' : /^\s*\(/.test(after) ? 't-fn'
    : /\.$/.test(prev) ? 't-field' : /^[A-Z]/.test(w) ? 't-type' : '']];
const SH_RULES = [[/^#.*/, 't-com'], ...C_STR, [/^\$\{[^}]*\}|^\$\w+/, 't-var'], [/^--?[A-Za-z][\w-]*/, 't-field'], [/^\d+/, 't-num'],
  [/^[A-Za-z_][\w-]*/, (w, after, prev) => SH_KW.has(w) ? 't-kw' : /^\s*\(\)/.test(after) ? 't-fnd' : /(^|[;|&]\s*|^\s+)$/.test(prev) ? 't-fn' : '']];
const YAML_RULES = [[/^#.*/, 't-com'], [/^[\w.-]+(?=:(\s|$))/, (w, a, prev) => /^\s*(- )?$/.test(prev) ? 't-field' : ''], ...C_STR, [/^\$\{[^}]*\}/, 't-var'], [/^\d+(\.\d+)?\b/, 't-num'], [/^(true|false|null)\b/, 't-kw']];
const TOML_RULES = [[/^#.*/, 't-com'], [/^\[\[?[\w.-]+\]\]?/, 't-kw'], [/^[\w.-]+(?=\s*=)/, (w, a, prev) => /^\s*$/.test(prev) ? 't-field' : ''], ...C_STR, [/^\d+(\.\d+)?/, 't-num'], [/^(true|false)\b/, 't-kw']];
const LANG_RULES = { java: JAVA_RULES, py: PY_RULES, ts: TS_RULES, js: TS_RULES, sh: SH_RULES, yaml: YAML_RULES, toml: TOML_RULES };
function hlLine(line, lang) {
  switch (lang) {
    case 'go': return tokenize(line, GO_RULES);
    case 'sql': return tokenize(line, SQL_RULES);
    case 'json': return tokenize(line, JSON_RULES);
    case 'http': return httpHL(line);
    case 'md':
      if (/^#+ /.test(line)) return `<span class="t-kw b">${esc(line)}</span>`;
      return tokenize(line, [[/^`[^`]*`/, 't-str'], [/^- /, 't-kw']]);
    case 'gomod': return tokenize(line, [[/^(module|go|require)\b/, 't-kw'], [/^v\d[\w.\-]*/, 't-num'], [/^\d+(\.\d+)?/, 't-num']]);
    case 'mk':
      if (/^\w[\w-]*:/.test(line)) return line.replace(/^([\w-]+):/, (a, b) => `<span class="t-fnd">${esc(b)}</span>:`);
      return esc(line);
  }
  return LANG_RULES[lang] ? tokenize(line, LANG_RULES[lang]) : esc(line);
}
function langOf(p) {
  if (p.endsWith('.go')) return 'go'; if (p.endsWith('.http')) return 'http'; if (p.endsWith('.md')) return 'md';
  if (p.endsWith('.sql')) return 'sql'; if (p.endsWith('.mod')) return 'gomod'; if (/Makefile$/.test(p)) return 'mk';
  const ext = (p.match(/\.(\w+)$/) || [])[1];
  return { java: 'java', kt: 'java', kts: 'java', py: 'py', ts: 'ts', tsx: 'ts', js: 'js', mjs: 'js', jsx: 'js', sh: 'sh', yml: 'yaml', yaml: 'yaml', toml: 'toml', json: 'json' }[ext] || 'txt';
}

/* ================= 通用 ================= */
const IDE = {};
const DBG_FILE = 'internal/refund/calc.go';
const twHead = (icon, title, sub, right = '') => `<div class="tw-head">${ic(icon)}<span class="tw-title">${title}</span>${sub ? `<span class="tw-sub">${sub}</span>` : ''}<span class="sp"></span>${right}</div>`;
const agentStatus = p => DIFFS.find(d => d.file === p)?.status || '';
function vcsMarks(path) {
  const d = DIFFS.find(x => x.file === path); if (!d) return {};
  const marks = {}; let pend = 0;
  for (const r of parseDiff(d)) {
    if (r.k === 'd') pend++;
    else if (r.k === 'a') { marks[r.n] = d.status === 'A' ? 'add' : pend > 0 ? 'mod' : 'add'; if (pend > 0) pend--; }
    else if (r.k === ' ') { if (pend > 0) marks[r.n] = 'del'; pend = 0; }
  }
  return marks;
}
// refreshTool / paintTool / isShown：见 layout.js

/* ================= 编辑器 ================= */
function treeHTML(nodes, prefix, depth) {
  return nodes.map(n => {
    const path = n.path || n.dir || (prefix ? prefix + '/' : '') + n.name;
    const pad = `style="padding-left:${10 + depth * 14}px"`;
    if (n.children) {
      const open = S.openDirs.has(path);
      return `<div class="tr-row dir" data-act="treeToggle" data-dir="${path}" ${pad}>${ic(open ? 'chevron-down' : 'chevron-right', 'tr-chev')}${ic(open ? 'folder-open' : 'folder', 'tr-folder')}<span>${n.name}</span></div>${open ? treeHTML(n.children, path, depth + 1) : ''}`;
    }
    const st = agentStatus(n.path);
    return `<div class="tr-row file ${n.path === S.activeFile ? 'active' : ''} ${st ? 'vcs-' + st : ''}" data-act="openFile" data-path="${n.path}" ${pad}><span class="tr-sp"></span>${fileIcon(n.path)}<span>${n.name}</span>${st ? `<span class="tr-badge" data-tip="Agent ${st === 'A' ? '新增' : '修改'}">${ic('sparkles')}</span>` : ''}</div>`;
  }).join('');
}
function inlineValues() {
  const st = DEBUG_STEPS[S.debug.idx]; const out = { 19: 'o: {ID: 10293, …}   items: len: 1' };
  const seen = new Set(DEBUG_STEPS.slice(0, S.debug.idx).map(s => s.line));
  for (const [ln, name] of Object.entries(DEBUG_ASSIGN)) if (seen.has(+ln)) { const v = st.vars.find(x => x.n === name); if (v) out[ln] = `${name}: ${v.v}`; }
  return out;
}
function codeHTML(path, from = 1, to = Infinity) {
  const lang = langOf(path), lines = (FILES[path] ?? '').split('\n'), marks = vcsMarks(path), bps = S.bps[path] || new Set();
  const dbg = S.debug && path === DBG_FILE ? DEBUG_STEPS[S.debug.idx] : null;
  const inl = dbg ? inlineValues() : {}, ng = navGutterMap(path) || {};
  let out = '';
  lines.forEach((l, i) => {
    const n = i + 1; if (n < from || n > to) return;
    const run = gutterRunOf(lang, lines, i);
    out += `<div class="ln ${dbg && dbg.line === n ? 'exec' : ''} ${bps.has(n) ? 'has-bp' : ''} ${S.cursorLine === n && path === S.activeFile ? 'cur' : ''}" data-line="${n}"><span class="gut" data-act="toggleBpLine" data-path="${path}" data-line="${n}"><span class="lnum">${n}</span><span class="bp-dot"></span>${ng[n] ? navGutterHTML(ng[n], path, n, !!run) : ''}${run ? `<span class="run-ic ${run.kind}" data-act="runGutter" data-line="${n}" data-name="${esc(run.name)}" data-kind="${run.kind}" data-path="${esc(path)}" data-tip="${run.kind === 'main' ? '运行' : '运行测试'}">${ic(run.kind === 'class' ? 'fast-forward' : 'play')}</span>` : ''}</span><span class="vcs ${marks[n] || ''}"></span><span class="src">${hlLine(l, lang) || ' '}${inl[n] ? `<span class="inl">${esc(inl[n])}</span>` : ''}${blameSpan(path, n)}</span></div>`;
  });
  return out;
}
IDE.editor = function () {
  const p = curProject(), w = curWs(), f = S.activeFile, st = agentStatus(f), ff = foreignFile(f);
  const crumbs = [ff ? PROJECTS.find(q => q.id === ff.pid).name : p.name, ...relPath(f).split('/')].map((x, i, a) => `<span class="${i === a.length - 1 ? 'cur' : ''}">${esc(x)}</span>`).join(ic('chevron-right', 'cr-sep')) + (f.endsWith('calc.go') ? `${ic('chevron-right', 'cr-sep')}<span class="sym">${ic('square-function', 'c-func')}CalcRefund</span>` : '');
  const [a, d] = st ? diffCount(DIFFS.find(x => x.file === f)) : [0, 0];
  $('#tool-editor').innerHTML = twHead('folder-tree', '项目', `${esc(p.name)} · ${esc(p.lang)}`,
    `<button class="icon-btn sm" data-act="toggleTree" data-tip="显示 / 隐藏文件树">${ic('panel-left')}</button><button class="icon-btn sm" data-act="fileStructureBtn" data-tip="文件结构  ${fmtKey(keyOf('fileStructure'))}">${ic('list-tree')}</button><button class="icon-btn sm" data-act="trig" data-id="recentFiles" data-tip="最近的文件  ${fmtKey(keyOf('recentFiles'))}">${ic('history')}</button>`) + `
  <div class="ed-wrap ${S.treeOpen ? '' : 'no-tree'}">
    <div class="tree">${wsRootSwitchHTML()}<div class="tr-row root" data-tip="${esc(w.path)}">${ic('folder-git-2', 'tr-folder')}<b>${esc(p.name)}</b>${w.kind !== 'local' ? `<span class="tr-ws">${ic(WS_KIND[w.kind][1])}${esc(w.name)}</span>` : ''}<span class="muted sm">${ic('git-branch', 'tr-br')}${esc(w.branch)}</span></div>${treeHTML(projTree(), '', 0)}${wsAttRootsHTML()}</div>${rsHTML('editor.tree', 'v', 'prev', 140, 520)}
    <div class="ed-main">
      <div class="ed-tabs">${S.openFiles.map(x => `<div class="ed-tab ${x === f ? 'active' : ''}" data-act="openFile" data-path="${x}">${fileIcon(x)}<span>${base(x)}</span>${S.pinnedTabs?.has(x) ? ic('pin', 'tab-pin') : ''}${foreignFile(x) ? ic('eye', 'tab-ro') : ''}${agentStatus(x) ? '<span class="dot-mod"></span>' : ''}<button class="tab-x" data-act="closeTab" data-path="${x}">${ic('x')}</button></div>`).join('')}</div>
      <div class="ed-crumbs">${crumbs}</div>
      ${langBannerHTML(f)}${ff ? `<div class="agent-banner ro">${ic('eye')}<span>${ff.mode === 'rw' ? '来自附加的工作区（可写）' : '只读'}：<b>${wsFull(ff.ws)}</b> · 线程附加的其他项目</span></div>` : ''}${st ? `<div class="agent-banner">${ic('sparkles')}<span><b>Omni Agent</b> 在线程「${esc((THREADS.find(t => t.id === DIFFS.find(x => x.file === f)?.by) || THREADS.find(t => t.ws === S.ws) || THREADS[0]).title)}」中${st === 'A' ? '新增' : '修改'}了此文件</span>${diffStat(a, d)}<span class="sp"></span><button class="btn xs" data-act="openDiff" data-file="${f}">查看差异</button><button class="btn xs ghost" data-act="toast" data-msg="已接受 Agent 对 ${base(f)} 的修改">接受</button></div>` : ''}
      <div class="code ${blameCls()}" id="codeView" tabindex="0">${codeHTML(f)}</div>
      <div class="ed-hint">${kbdHtml(keyOf('gotoDecl'))} 转到声明 · ${kbdHtml(keyOf('gotoImpl'))} 转到实现 · ${kbdHtml(keyOf('findUsages'))} 查找用法 · ${kbdHtml(keyOf('askAgent'))} 带上选区问 Agent · ${kbdHtml(keyOf('intentions'))} 快速修复</div>
    </div>
  </div>`;
};
function rerenderCode(keepScroll = true) {
  const cv = $('#codeView'); if (!cv) return;
  const st = cv.scrollTop; cv.innerHTML = codeHTML(S.activeFile); if (keepScroll) cv.scrollTop = st; icons();
}
function scrollToLine(n, flash) {
  const cv = $('#codeView'); const ln = cv?.querySelector(`.ln[data-line="${n}"]`); if (!ln) return;
  cv.scrollTop += ln.getBoundingClientRect().top - cv.getBoundingClientRect().top - cv.clientHeight / 3;
  if (flash) { ln.classList.add('flash'); setTimeout(() => ln.classList.remove('flash'), 1200); }
}
function openFile(path, line) {
  if (!FILES[path]) return;
  if (path.endsWith('.http')) { httpOpen(path, line ? httpReqAtLine(path, line) : null); return; }
  if (S.activeFile !== path) S.navStack.push([S.activeFile, S.cursorLine]);
  if (!S.openFiles.includes(path)) S.openFiles.push(path);
  S.recent = [path, ...S.recent.filter(x => x !== path)];
  if (line || S.activeFile !== path) S.cursorCol = null;
  S.activeFile = path; if (line) S.cursorLine = line;
  setTool('editor', true); renderStatusbar();
  requestAnimationFrame(() => scrollToLine(line || S.cursorLine, !!line));
}
function openFileAt(path, line) { openFile(path, line); }
/* navBack / navForward / gotoDecl / findUsages …：见 nav.js（代码导航） */
function toggleBp(path, n) {
  if (!path || !n) return;
  const set = (S.bps[path] ||= new Set());
  set.has(n) ? set.delete(n) : set.add(n);
  rerenderCode(); refreshTool('debug');
}
function fileStructure() {
  const lines = (FILES[S.activeFile] || '').split('\n');
  const items = [];
  if (langOf(S.activeFile) !== 'go') langSymbols(S.activeFile).forEach(s => items.push({ icon: symIconName(s.kind), label: s.name, hint: `${s.kind} · 第 ${s.line} 行`, run: () => scrollToLine(s.line, true) }));
  else lines.forEach((l, i) => { const m = l.match(/^(func|type|var|const)\s+(?:\([^)]*\)\s*)?(\w+)/); if (m) items.push({ icon: { func: 'square-function', type: 'box', var: 'variable', const: 'variable' }[m[1]], label: m[2], hint: `${m[1]} · 第 ${i + 1} 行`, run: () => openFileAt(S.activeFile, i + 1) }); });
  openMenu($('#codeView') ? { left: $('#codeView').getBoundingClientRect().left + 40, right: 0, top: 0, bottom: $('#codeView').getBoundingClientRect().top + 10 } : null, items.length ? items : [{ label: '此文件没有结构信息', disabled: true }], { title: `文件结构 · ${base(S.activeFile)}`, search: '输入以筛选', width: 320 });
}
function editLine(kind) {
  if (!isShown('editor')) { toast('请先在编辑器中定位到一行', 'info'); return; }
  const lines = FILES[S.activeFile].split('\n'), i = S.cursorLine - 1; if (i < 0 || i >= lines.length) return;
  if (kind === 'comment') lines[i] = /^\s*\/\/ /.test(lines[i]) ? lines[i].replace(/^(\s*)\/\/ /, '$1') : lines[i].replace(/^(\s*)/, '$1// ');
  if (kind === 'dup') { lines.splice(i + 1, 0, lines[i]); S.cursorLine++; }
  if (kind === 'del') { lines.splice(i, 1); }
  FILES[S.activeFile] = lines.join('\n'); rerenderCode();
}
function showIntentions() {
  const ln = $(`#codeView .ln[data-line="${S.cursorLine}"]`);
  openMenu(ln || null, [
    { icon: 'sparkles', label: '让 Agent 修复 / 改进这一行', accent: true, run: () => askAgent() },
    { icon: 'sparkles', label: '让 Agent 解释这段代码', accent: true, run: () => { askAgent(); const ta = $('#main-input'); ta.value = '解释这段代码的作用与潜在风险'; autoGrow(ta); } },
    { icon: 'flask-conical', label: '为 CalcRefund 生成表驱动测试', run: () => toast('已通过技能 go-table-test 生成 3 个用例（原型）', 'ok', 'flask-conical') },
    { icon: 'lightbulb', label: '引入局部变量', run: () => toast('引入局部变量（原型）') },
    { icon: 'lightbulb', label: '添加 //nolint 注释', run: () => toast('已添加 //nolint（原型）') },
  ], { width: 340 });
}
function generateMenu() {
  const ln = $(`#codeView .ln[data-line="${S.cursorLine}"]`);
  openMenu(ln || null, [
    { icon: 'box', label: '构造函数' }, { icon: 'square-function', label: 'Getter / Setter' }, { icon: 'flask-conical', label: '测试…' },
    { sep: true }, { icon: 'sparkles', label: '让 Agent 为 CalcRefund 生成测试', accent: true, run: () => toast('已生成 3 个测试用例（原型）', 'ok', 'sparkles') },
  ], { title: '生成', width: 300 });
}
function renameDialog() {
  openDialog({ title: '重命名符号', icon: 'pencil', width: 440, body: `<label class="fld"><span>将 <code>CalcRefund</code> 重命名为</span><input class="inp mono" value="CalcPartialRefund"></label><label class="chk"><input type="checkbox" checked> 在注释与字符串中搜索</label><label class="chk"><input type="checkbox" checked> 同时更新测试名称</label>`, actions: [{ label: '取消', ghost: true }, { label: '预览', }, { label: '重构', primary: true, run: () => toast('已重命名 4 处引用（原型）', 'ok', 'pencil') }] });
}

/* ================= 变更（Codex 式审查） ================= */
/* ---------- 变更：文件树（按目录分组 / 平铺），与 IDEA「提交」工具窗口一致 ---------- */
const CH_KEY = 'omni.changes.v1';
const CH_ST = { M: ['修改', 'mod'], A: ['新增', 'add'], D: ['删除', 'del'] };
S.chView = (() => {
  let g = 'dir'; try { g = JSON.parse(localStorage.getItem(CH_KEY) || '{}').group; } catch { /* 用默认 */ }
  return { group: g === 'flat' ? 'flat' : 'dir', collapsed: new Set(), sel: null, lock: 0 };
})();
function chTree() { // 目录树；只有一个子目录且没有文件的目录合并显示（如 internal/refund）
  const root = { name: '', path: '', dirs: new Map(), files: [] };
  for (const d of DIFFS) {
    const parts = d.file.split('/'); let n = root;
    parts.slice(0, -1).forEach((p, i) => { if (!n.dirs.has(p)) n.dirs.set(p, { name: p, path: parts.slice(0, i + 1).join('/'), dirs: new Map(), files: [] }); n = n.dirs.get(p); });
    n.files.push(d);
  }
  const compress = n => {
    for (const [k, c] of [...n.dirs]) {
      let x = c;
      while (!x.files.length && x.dirs.size === 1) { const only = [...x.dirs.values()][0]; x = { ...only, name: x.name + '/' + only.name }; }
      n.dirs.delete(k); n.dirs.set(x.name, x); compress(x);
    }
  };
  compress(root);
  return root;
}
const chCmp = (a, b) => { a = a.toLowerCase(); b = b.toLowerCase(); return a < b ? -1 : a > b ? 1 : 0; }; // 按码位排序：calc.go 在 calc_test.go 之前（与 IDE 一致）
const chSortDirs = n => [...n.dirs.values()].sort((a, b) => chCmp(a.name, b.name));
const chSortFiles = fs => fs.slice().sort((a, b) => chCmp(base(a.file), base(b.file)) || chCmp(a.file, b.file));
const chFilesOf = n => [...chSortDirs(n).flatMap(chFilesOf), ...chSortFiles(n.files)];
const chOrder = () => S.chView.group === 'flat' ? chSortFiles(DIFFS) : chFilesOf(chTree()); // 与文件树的显示顺序一致
function chCheck(files) {
  const n = files.filter(d => S.staged.has(d.file)).length, all = n === files.length;
  return `<span class="ch-chk ${all ? 'on' : n ? 'mixed' : ''}" data-act="chStage" data-files="${esc(files.map(d => d.file).join('|'))}" data-tip="${all ? '取消暂存' : '暂存'}">${all ? ic('check') : n ? ic('minus') : ''}</span>`;
}
function chFileRow(d, depth, flat) {
  const [a, x] = diffCount(d), st = CH_ST[d.status] || CH_ST.M;
  return `<div class="ch-row file st-${st[1]} ${S.chView.sel === d.file ? 'sel' : ''}" style="--d:${depth}" data-act="chSel" data-file="${esc(d.file)}">${chCheck([d])}${fileIcon(d.file)}<span class="ch-name">${esc(base(d.file))}</span>${flat && dir(d.file) ? `<span class="ch-dir">${esc(dir(d.file))}</span>` : ''}<span class="ch-st" data-tip="${st[0]}">${d.status}</span>${diffStat(a, x)}</div>`;
}
function chRowsHTML() {
  const v = S.chView, [a, x] = totalDiff(), out = [];
  const rootOpen = !v.collapsed.has('');
  out.push(`<div class="ch-row root" style="--d:0" data-act="chDir" data-path="">${ic(rootOpen ? 'chevron-down' : 'chevron-right', 'tr-chev')}${chCheck(DIFFS)}${ic('sparkles', 'ch-agent')}<span class="ch-name">Agent 工作区</span><span class="ch-cnt">${DIFFS.length} 个文件</span>${diffStat(a, x)}</div>`);
  if (!rootOpen) return out.join('');
  if (v.group === 'flat') { chSortFiles(DIFFS).forEach(d => out.push(chFileRow(d, 1, true))); return out.join(''); }
  const walk = (n, depth) => {
    chSortDirs(n).forEach(c => {
      const open = !v.collapsed.has(c.path), files = chFilesOf(c);
      out.push(`<div class="ch-row dir" style="--d:${depth}" data-act="chDir" data-path="${esc(c.path)}">${ic(open ? 'chevron-down' : 'chevron-right', 'tr-chev')}${chCheck(files)}${ic(open ? 'folder-open' : 'folder', 'tr-folder')}<span class="ch-name">${esc(c.name)}</span><span class="ch-cnt">${files.length}</span></div>`);
      if (open) walk(c, depth + 1);
    });
    chSortFiles(n.files).forEach(d => out.push(chFileRow(d, depth, false)));
  };
  walk(chTree(), 1);
  return out.join('');
}
function chSideHTML() {
  const v = S.chView;
  return `<div class="ch-side">
    <div class="ch-bar"><span>文件</span><span class="sp"></span>
      <div class="seg xs"><button class="${v.group === 'dir' ? 'active' : ''}" data-act="chGroup" data-g="dir" data-tip="按目录分组">${ic('folder-tree')}目录</button><button class="${v.group === 'flat' ? 'active' : ''}" data-act="chGroup" data-g="flat" data-tip="平铺：不分组，文件名后显示所在目录">${ic('list')}平铺</button></div>
      ${v.group === 'dir' ? `<button class="icon-btn xs" data-act="chExpand" data-tip="全部展开">${ic('chevrons-up-down')}</button><button class="icon-btn xs" data-act="chCollapse" data-tip="全部折叠">${ic('chevrons-down-up')}</button>` : ''}
    </div>
    <div class="ch-tree" id="chTree" tabindex="0">${chRowsHTML()}</div>
  </div>`;
}
function chReveal(file, smooth) { // 在右侧差异列表中定位到文件
  const sc = $('#tool-changes .diff-scroll'), el = $('#df-' + slug(file)); if (!sc || !el) return;
  S.chView.lock = Date.now();
  if (S.collapsedDiff.delete(file)) el.classList.remove('collapsed');
  sc.scrollTo({ top: sc.scrollTop + el.getBoundingClientRect().top - sc.getBoundingClientRect().top - 10, behavior: smooth ? 'smooth' : 'auto' });
  el.classList.add('flash'); setTimeout(() => el.classList.remove('flash'), 1000);
}
function chSelect(file, reveal = true) {
  S.chView.sel = file;
  $$('#chTree .ch-row.file').forEach(r => r.classList.toggle('sel', r.dataset.file === file));
  $(`#chTree .ch-row.file[data-file="${CSS.escape(file)}"]`)?.scrollIntoView({ block: 'nearest' });
  if (reveal) chReveal(file, true);
}
function chSyncScroll() { // 滚动差异列表时，文件树跟着选中当前文件
  const sc = $('#tool-changes .diff-scroll'); if (!sc) return;
  sc.addEventListener('scroll', () => {
    if (Date.now() - S.chView.lock < 700) return;
    const top = sc.getBoundingClientRect().top + 24;
    const cur = [...sc.querySelectorAll('.dfile')].find(el => el.getBoundingClientRect().bottom > top);
    const f = cur && DIFFS.find(d => 'df-' + slug(d.file) === cur.id)?.file;
    if (f && f !== S.chView.sel) chSelect(f, false);
  }, { passive: true });
}
// 变更：显示右侧当前工作区的未提交改动；多个线程共用一个工作区时可以按线程筛选；
// 线程附加了同一项目的其他工作区时，在顶部切换（每个工作区分别提交、各开一个 PR）
IDE.changes = function () {
  const w = curWs(), t = S.view === 'thread' ? curThread() : null;
  const bys = [...new Set(DIFFS.map(d => d.by).filter(Boolean))];
  if (S.chBy && !bys.includes(S.chBy)) S.chBy = '';
  const roots = wsOwns(t, S.ws) ? wsRoots(t) : [];
  const bar = roots.length > 1 ? `<div class="ch-wsbar">${ic('layers')}<span>本线程的 ${roots.length} 个工作区：</span>${roots.map(r => `<button class="chip ${r.id === S.ws ? 'on' : ''}" data-act="wsRoot" data-ws="${r.id}">${ic(WS_KIND[r.kind][1])}${esc(wsShort(r))}<b>${wsDiffs(r.id).length}</b></button>`).join('')}<span class="muted sm">每个工作区分别提交，各开一个 PR</span></div>` : '';
  const filter = bys.length > 1 ? `<select class="inp xs ch-bysel" data-change="chBy" data-tip="这个工作区有多个线程，按线程筛选改动"><option value="">全部线程（${bys.length}）</option>${bys.map(id => { const th = THREADS.find(x => x.id === id); return `<option value="${id}" ${S.chBy === id ? 'selected' : ''}>${esc(th?.title || id)}</option>`; }).join('')}</select>` : '';
  if (!DIFFS.length) {
    $('#tool-changes').innerHTML = twHead('git-compare', '变更', `${wsFull(w)} · ${esc(w.branch)}`) + bar + `<div class="empty-state"><div class="es-ic">${ic('git-compare')}</div><h3>没有未提交的改动</h3><p class="muted">${wsFull(w)} 的工作目录是干净的</p></div>`;
    icons(); return;
  }
  const all = DIFFS.slice();
  if (S.chBy) DIFFS.splice(0, DIFFS.length, ...all.filter(d => d.by === S.chBy));
  try { changesBody(); } finally { if (S.chBy) DIFFS.splice(0, DIFFS.length, ...all); }
  const head = $('#tool-changes .tw-head');
  if (filter) head?.querySelector('.sp')?.insertAdjacentHTML('afterend', filter);
  if (bar) head?.insertAdjacentHTML('afterend', bar);
  icons();
};
function changesBody() {
  const [a, d] = totalDiff();
  if (!S.chView.sel || !DIFFS.some(x => x.file === S.chView.sel)) S.chView.sel = chOrder()[0]?.file || null;
  $('#tool-changes').innerHTML = twHead('git-compare', '变更', `${esc(wsShort(curWs()))} · ${DIFFS.length} 个文件 ${diffStat(a, d)}`,
    `<div class="seg xs">${[['unified', '统一', 'rows-2'], ['split', '并排', 'columns-2']].map(([k, l, i]) => `<button class="${S.diffMode === k ? 'active' : ''}" data-act="diffMode" data-mode="${k}" data-tip="${k === 'split' ? '左右对照修改前后，行内改动高亮' : '单栏显示，+ / − 标记改动'}">${ic(i)}${l}</button>`).join('')}</div><button class="btn xs" data-act="stageAll">${ic('plus')}全部暂存</button><button class="btn xs ghost" data-act="toast" data-msg="已还原（原型不会真的还原）" data-kind="warn">${ic('undo-2')}还原</button>`) + `
  <div class="ch-wrap">${chSideHTML()}${rsHTML('changes.tree', 'v', 'prev', 180, 560)}<div class="diff-scroll">${diffNarrowHint()}${chOrder().map(diffFileHTML).join('')}</div></div>${rsHTML('changes.commit', 'h', 'next', 120, 600)}
  <div class="commit-box">
    <div class="cb-head">${ic('git-commit-horizontal')}<span>提交到 <b>${esc(curProject().branch)}</b></span><span class="muted sm">已暂存 ${S.staged.size}/${DIFFS.length}</span><span class="sp"></span><button class="btn xs ghost" data-act="genCommitMsg">${ic('sparkles')}生成提交信息</button></div>
    <textarea id="commitMsg" class="inp mono" rows="3" spellcheck="false">${esc(S.commitMsg)}</textarea>
    <div class="cb-foot"><label class="chk"><input type="checkbox" checked> 提交前运行 make test</label><label class="chk"><input type="checkbox" checked> Agent 预审</label><span class="sp"></span>
      <button class="btn sm" data-act="doCommit">提交 ${kbdHtml(keyOf('commit'))}</button><button class="btn sm primary" data-act="doCommitPush">提交并推送 ${kbdHtml(keyOf('push'))}</button></div>
  </div>`;
  chSyncScroll();
}
const DIFF_SPLIT_MIN = 640;
function diffNarrowHint() {
  const tw = $('#tool-changes')?.clientWidth || 0, w = tw > 640 ? tw - (S.sizes['changes.tree'] || 260) : tw; // 宽面板左侧有文件树
  S._diffNarrow = S.diffMode === 'split' && w > 0 && w < DIFF_SPLIT_MIN;
  if (!S._diffNarrow) return '';
  return `<div class="diff-narrow">${ic('columns-2')}<span>面板较窄（${w}px），并排对比会自动换行。加宽后阅读更舒服：</span><button class="btn xs" data-act="twMax" data-tool="changes">${ic('maximize-2')}最大化</button>${S.agentOpen ? `<button class="btn xs" data-act="toggleAgent">${ic('panel-left-close')}收起 Agent</button>` : ''}<button class="btn xs ghost" data-act="diffMode" data-mode="unified">改用统一视图</button></div>`;
}
/* 把相邻的「删除块 + 新增块」逐行配对：并排视图左右对齐，并标出行内改动 */
function pairChanges(rows, onPair) {
  let dels = [], adds = [];
  const flush = () => { const n = Math.max(dels.length, adds.length); for (let i = 0; i < n; i++) onPair(dels[i] || null, adds[i] || null); dels = []; adds = []; };
  for (const r of rows) {
    if (r.k === 'd') { if (adds.length) flush(); dels.push(r); }
    else if (r.k === 'a') adds.push(r);
    else { flush(); onPair(r, r, true); }
  }
  flush();
}
function inlineRange(a, b) {
  const max = Math.min(a.length, b.length), w = /\w/;
  let p = 0; while (p < max && a[p] === b[p]) p++;
  let q = 0; while (q < max - p && a[a.length - 1 - q] === b[b.length - 1 - q]) q++;
  while (p > 0 && w.test(a[p - 1]) && (w.test(a[p] || '') || w.test(b[p] || ''))) p--;
  while (q > 0 && w.test(a[a.length - q]) && (w.test(a[a.length - q - 1] || '') || w.test(b[b.length - q - 1] || ''))) q--;
  const changed = Math.max(a.length, b.length) - p - q;
  return p + q === 0 || changed > Math.max(a.length, b.length) * 0.8 ? null : [p, q];
}
// 评论挂到它上面那一行，避免把一组改动拆开（并排对齐、行内高亮都依赖成组配对）
function attachComments(rows) {
  const out = [];
  for (const r of rows) {
    const prev = out[out.length - 1];
    if (r.k === 'c' && prev && prev.k !== 'h') (prev.cm ||= []).push(r); else out.push(r);
  }
  return out;
}
function markInline(rows) {
  pairChanges(rows, (l, r, same) => { if (!same && l && r) { const m = inlineRange(l.text, r.text); if (m) l.mark = r.mark = m; } });
  return rows;
}
function codeOf(r, lang) {
  if (!r.mark) return hlLine(r.text, lang) || ' ';
  const [p, q] = r.mark, t = r.text, mid = t.slice(p, t.length - q);
  return hlLine(t.slice(0, p), lang) + (mid ? `<span class="dx">${hlLine(mid, lang)}</span>` : '') + hlLine(t.slice(t.length - q), lang);
}
const cmtBtn = (file, line) => `<button class="add-cmt" data-act="addComment" data-file="${file}" data-line="${line}" data-tip="评论此行（发给 Agent）">${ic('message-square-plus')}</button>`;
const cmtRow = (r, span) => `<tr class="dcm"><td colspan="${span}"><div class="rv-comment ${r.who === '你' ? 'me' : 'agent'}"><span class="rv-who">${r.who === '你' ? '你' : ic('sparkles') + esc(r.who)}</span><span>${esc(r.text)}</span></div></td></tr>`;
function unifiedRows(d, rows, lang) {
  return rows.map(r => {
    if (r.k === 'h') return `<tr class="dh"><td colspan="3">${esc(r.text)}</td></tr>`;
    if (r.k === 'c') return cmtRow(r, 3);
    const cls = r.k === 'a' ? 'add' : r.k === 'd' ? 'del' : '';
    return `<tr class="dl ${cls}"><td class="dn">${r.o ?? ''}</td><td class="dn">${r.n ?? ''}</td><td class="dcode"><span class="dsign">${r.k === 'a' ? '+' : r.k === 'd' ? '−' : ' '}</span>${codeOf(r, lang)}${cmtBtn(d.file, r.n ?? r.o)}</td></tr>${(r.cm || []).map(c => cmtRow(c, 3)).join('')}`;
  }).join('');
}
function splitRows(d, rows, lang) {
  const out = [];
  const cell = (r, side, kind) => {
    if (!r) return `<td class="dn ${side} gap"></td><td class="dcode gap"></td>`;
    const num = side === 'l' ? r.o : r.n;
    return `<td class="dn ${side} ${kind}">${num ?? ''}</td><td class="dcode ${kind}">${codeOf(r, lang)}${cmtBtn(d.file, num)}</td>`;
  };
  let block = [];
  const flushBlock = () => {
    block.forEach(([l, r, same]) => {
      out.push(`<tr class="dl2">${cell(l, 'l', same ? '' : 'del')}${cell(r, 'r', same ? '' : 'add')}</tr>`);
      [...(l?.cm || []), ...(!same && r?.cm ? r.cm : [])].forEach(c => out.push(cmtRow(c, 4)));
    });
    block = [];
  };
  const body = rows.filter(r => r.k !== 'h' && r.k !== 'c');
  // 逐段处理，保留 @@ 头与评论的位置
  let seg = [];
  const flushSeg = () => { pairChanges(seg, (l, r, same) => block.push([l, r, same])); flushBlock(); seg = []; };
  for (const r of rows) {
    if (r.k === 'h') { flushSeg(); out.push(`<tr class="dh"><td colspan="4">${esc(r.text)}</td></tr>`); }
    else if (r.k === 'c') { flushSeg(); out.push(cmtRow(r, 4)); }
    else seg.push(r);
  }
  flushSeg();
  return body.length ? out.join('') : '';
}
function diffFileHTML(d) {
  const rows = markInline(attachComments(parseDiff(d))), [a, x] = diffCount(d), lang = langOf(d.file);
  // 新增 / 删除的整个文件在并排模式下也按单栏显示（另一侧全是空白没有意义）
  const split = S.diffMode === 'split' && d.status !== 'A' && d.status !== 'D';
  return `<div class="dfile ${S.collapsedDiff.has(d.file) ? 'collapsed' : ''}" id="df-${slug(d.file)}">
    <div class="df-head" data-act="toggleDiffFile" data-file="${d.file}">${ic('chevron-down', 'df-chev')}${fileIcon(d.file)}<span class="path"><span class="muted">${dir(d.file)}/</span>${base(d.file)}</span><span class="tag ${d.status === 'A' ? 'ok' : d.status === 'D' ? 'del' : ''}">${d.status === 'A' ? '新增' : d.status === 'D' ? '删除' : '修改'}</span>${diffStat(a, x)}<span class="sp"></span>
      <button class="btn xs ${S.staged.has(d.file) ? 'on' : ''}" data-act="stageFile" data-file="${d.file}">${S.staged.has(d.file) ? ic('check') + '已暂存' : '暂存'}</button>${FILES[d.file] != null ? `<button class="icon-btn xs" data-act="openFile" data-path="${d.file}" data-tip="在编辑器中打开">${ic('external-link')}</button>` : ''}</div>
    ${split ? `<div class="df-cols"><span>${ic('history')}修改前 · HEAD</span><span>${ic('sparkles')}修改后 · Agent 工作区</span></div>` : ''}
    <div class="df-body">${split
      ? `<table class="dtable dsplit"><colgroup><col class="cn"><col><col class="cn"><col></colgroup>${splitRows(d, rows, lang)}</table>`
      : `<table class="dtable">${unifiedRows(d, rows, lang)}</table>`}</div></div>`;
}
function openDiffFile(file) {
  S.collapsedDiff.delete(file); setTool('changes', true);
  requestAnimationFrame(() => { const el = $('#df-' + slug(file)); if (el) { el.scrollIntoView({ block: 'start' }); el.classList.add('flash'); setTimeout(() => el.classList.remove('flash'), 1200); } });
}

/* ================= Git ================= */
function graphSVG() {
  const RH = 28, X = l => 12 + l * 14, Y = r => r * RH + RH / 2;
  const idx = Object.fromEntries(GIT.commits.map((c, i) => [c.h, i]));
  const col = ['var(--accent)', 'var(--green)', 'var(--purple)'];
  let paths = '', dots = '';
  GIT.commits.forEach((c, i) => {
    (c.parents || []).forEach((ph, k) => {
      const j = idx[ph]; if (j == null) return; const p = GIT.commits[j];
      const x1 = X(c.lane), y1 = Y(i), x2 = X(p.lane), y2 = Y(j);
      let d;
      if (c.lane === p.lane) d = `M${x1} ${y1} L${x2} ${y2}`;
      else if (k > 0) d = `M${x1} ${y1} C${x1} ${y1 + RH * 0.6} ${x2} ${y1 + RH * 0.4} ${x2} ${y1 + RH} L${x2} ${y2}`;
      else d = `M${x1} ${y1} L${x1} ${y2 - RH} C${x1} ${y2 - RH * 0.4} ${x2} ${y2 - RH * 0.6} ${x2} ${y2}`;
      paths += `<path d="${d}" stroke="${col[k > 0 ? p.lane : c.lane]}"/>`;
    });
    const merge = (c.parents || []).length > 1;
    dots += `<circle cx="${X(c.lane)}" cy="${Y(i)}" r="${merge ? 4.5 : 4}" fill="${merge ? 'var(--bg-panel)' : col[c.lane]}" stroke="${col[c.lane]}" stroke-width="2"/>`;
  });
  return `<svg class="gl-graph" width="60" height="${GIT.commits.length * RH}" fill="none" stroke-width="2">${paths}${dots}</svg>`;
}
IDE.git = function () {
  const p = curProject(), sel = GIT.commits.find(c => c.h === S.selCommit) || GIT.commits[0];
  const bRow = (b, kind) => `<div class="gb-row ${b === p.branch ? 'cur' : ''}" data-act="branchCtx" data-branch="${b}" data-kind="${kind}">${ic(kind === 'remote' ? 'cloud' : 'git-branch')}<span>${esc(b)}</span>${b === p.branch ? '<span class="sp"></span><span class="star" data-tip="当前分支">●</span>' : ''}</div>`;
  const refs = c => (c.refs || []).map(r => `<span class="ref ${r === 'HEAD' ? 'head' : r.startsWith('origin/') ? 'remote' : r.startsWith('v') ? 'tag' : ''}">${esc(r)}</span>`).join('');
  $('#tool-git').innerHTML = twHead('git-branch', 'Git', '日志',
    `<button class="icon-btn sm" data-act="toast" data-msg="已获取 origin：无新提交" data-tip="获取">${ic('refresh-cw')}</button><button class="icon-btn sm" data-act="trig" data-id="update" data-tip="更新项目  ${fmtKey(keyOf('update'))}">${ic('arrow-down-to-line')}</button><button class="icon-btn sm" data-act="trig" data-id="push" data-tip="推送  ${fmtKey(keyOf('push'))}">${ic('arrow-up-from-line')}</button><button class="btn xs" data-act="newBranch">${ic('git-branch-plus')}新建分支</button>`) + `
  <div class="git-wrap">
    <div class="git-branches">
      <div class="input-ic sm">${ic('search')}<input placeholder="筛选分支"></div>
      <div class="gb-sec">HEAD（当前分支）</div><div class="gb-row cur">${ic('git-branch')}<span>${esc(p.branch)}</span><span class="sp"></span><span class="muted sm">↑2</span></div>
      <div class="gb-sec">本地</div>${GIT.local.map(b => bRow(b, 'local')).join('')}
      <div class="gb-sec">远程 · origin</div>${GIT.remote.map(b => bRow(b, 'remote')).join('')}
      <div class="gb-sec">Agent Worktree</div>${GIT.worktrees.filter(w => !w.main).map(w => `<div class="gb-row wt ${w.here ? 'cur' : ''}" data-act="${w.thread ? 'thread' : 'wsSwitch'}" data-thread="${w.thread || ''}" data-ws="${w.ws}" data-tip="${w.thread ? '打开对应的 Agent 线程' : '切换到这个工作区'}">${ic('git-fork')}<span>${w.name}</span><span class="sp"></span><span class="muted sm">${w.branch}</span></div>`).join('')}
      <div class="gb-sec">标签</div>${GIT.tags.map(t => `<div class="gb-row">${ic('tag')}<span>${t}</span></div>`).join('')}
    </div>${rsHTML('git.branches', 'v', 'prev', 120, 480)}
    <div class="git-log">
      <div class="gl-filters"><button class="pill">分支：全部${ic('chevron-down')}</button><button class="pill">作者：全部${ic('chevron-down')}</button><button class="pill accent">${ic('sparkles')}Agent 提交</button><span class="sp"></span><div class="input-ic sm">${ic('search')}<input placeholder="文本或哈希"></div></div>
      <div class="gl-list">${graphSVG()}${GIT.commits.map(c => `<div class="gl-row ${c.h === sel.h ? 'sel' : ''}" data-act="selCommit" data-h="${c.h}"><span class="gl-msg">${refs(c)}${esc(c.msg)}</span><span class="gl-author">${c.agent ? `<span class="agent-badge" data-tip="由 Agent 提交">${ic('sparkles')}</span>` : ''}${esc(c.author)}</span><span class="gl-date">${c.date}</span></div>`).join('')}</div>${rsHTML('git.detail', 'h', 'next', 70, 600)}
      <div class="gl-detail"><div class="gd-head"><b>${esc(sel.msg)}</b></div><div class="muted sm"><code>${sel.h}</code> · ${esc(sel.author)} · ${sel.date}</div>
        <div class="gd-files">${(sel.files.length ? sel.files : ['（合并提交）']).map(f => `<div class="gd-file">${fileIcon(f)}<span>${esc(f)}</span></div>`).join('')}</div>
        <div class="row gap"><button class="btn xs" data-act="toast" data-msg="已 Cherry-pick ${sel.h}">Cherry-pick</button><button class="btn xs" data-act="toast" data-msg="已创建还原提交" data-kind="warn">还原提交</button><button class="btn xs ghost accent-text" data-act="explainCommit">${ic('sparkles')}让 Agent 解释</button></div></div>
    </div>
  </div>`;
};

/* ================= 调试 ================= */
function varRows(vars, depth = 0, prefix = '') {
  const st = DEBUG_STEPS[S.debug.idx];
  return vars.map(v => {
    const path = prefix + v.n, open = S.debug.open.has(path), has = !!v.c;
    const changed = depth === 0 && (st.changed || []).includes(v.n);
    return `<div class="var-row ${changed ? 'changed' : ''}" style="padding-left:${8 + depth * 16}px" ${has ? `data-act="varToggle" data-path="${path}"` : ''}>${has ? ic(open ? 'chevron-down' : 'chevron-right', 'v-chev') : '<span class="v-chev"></span>'}<span class="v-ic">${has ? '{}' : '='}</span><span class="v-name">${esc(v.n)}</span><span class="v-val">${esc(v.v)}</span><span class="v-type">${esc(v.t)}</span></div>${has && open ? varRows(v.c, depth + 1, path + '.') : ''}`;
  }).join('');
}
const dbgBtn = (id, icon, label, extra = '') => `<button class="icon-btn sm ${extra}" data-act="trig" data-id="${id}" data-tip="${label}${keyOf(id) ? '  ' + fmtKey(keyOf(id)) : ''}">${ic(icon)}</button>`;
IDE.debug = function () {
  const box = $('#tool-debug');
  if (!S.debug) {
    const bps = Object.entries(S.bps).flatMap(([f, set]) => [...set].sort((a, b) => a - b).map(l => [f, l]));
    box.innerHTML = twHead('bug', '调试', '') + `<div class="empty-state"><div class="es-ic">${ic('bug')}</div><h3>未启动调试会话</h3>
      <p class="muted">使用 Delve 调试「${esc(S.runCfg || 'refund 单测')}」。断点命中后可以单步执行、查看变量，并把调试快照交给 Agent 分析。</p>
      <div class="row gap center"><button class="btn primary" data-act="trig" data-id="debug">${ic('bug')}开始调试 ${kbdHtml(keyOf('debug'))}</button><button class="btn" data-act="trig" data-id="run">${ic('play')}运行 ${kbdHtml(keyOf('run'))}</button></div>
      <div class="bp-list"><div class="sec-h">断点（${bps.length}）</div>${bps.map(([f, l]) => `<div class="bp-row" data-act="openAt" data-path="${f}" data-line="${l}"><span class="bp-dot on"></span><span>${base(f)}:${l}</span><span class="muted mono sm">${esc((FILES[f].split('\n')[l - 1] || '').trim())}</span></div>`).join('') || '<div class="muted sm">在编辑器中点击行号添加断点</div>'}</div>
      <div class="agent-hint">${ic('sparkles')}<span>也可以对 Agent 说：「在退款金额计算处打断点，复现 0.01 偏差」</span></div></div>`;
    return;
  }
  const L = S.dbgLayout, st = DEBUG_STEPS[S.debug.idx];
  const orient = dbgOrient(box); S._dbgOrient = orient;
  const tabs = ['变量', ...(L.watchPane ? [] : ['监视']), ...(L.consolePane ? [] : ['控制台'])];
  if (!tabs.includes(S.debug.tab)) S.debug.tab = '变量';
  const tab = S.debug.tab;
  const showSrc = L.src === 'show' || (L.src === 'auto' && !isShown('editor'));
  const ax = orient === 'h' ? 'v' : 'h', dim = orient === 'h' ? 'w' : 'h';
  const frames = [['CalcRefund', 'refund', 'calc.go', st.line], ['TestCalcRefund_Partial', 'refund', 'calc_test.go', 15], ['tRunner', 'testing', 'testing.go', 1792], ['goexit', 'runtime', 'asm_arm64.s', 1223]];
  const watches = S.debug.watches.map(([expr, val, needs]) => { const ok = !needs || st.vars.some(v => v.n === needs); return `<div class="var-row"><span class="v-chev"></span><span class="v-ic">◎</span><span class="v-name">${esc(expr)}</span><span class="v-val ${ok ? '' : 'err'}">${ok ? esc(val) : `无法计算：undefined: ${needs}`}</span></div>`; }).join('');
  const consoleOut = `<div class="tl dim">API server listening at: 127.0.0.1:52187</div><div class="tl dim">Type 'help' for list of commands.</div><div class="tl">=== RUN   TestCalcRefund_Partial</div><div class="tl warn">Breakpoint 1 at calc.go:${st.line} (goroutine 7)</div>`;
  const addW = `<button class="icon-btn xs" data-act="addWatch" data-tip="添加监视">${ic('plus')}</button>`;
  box.innerHTML = twHead('bug', '调试', `${esc(S.runCfg || 'refund 单测')} · Delve`, `<span class="chip warn sm">${ic('pause')}已暂停 · calc.go:${st.line}</span>`) + `
  <div class="dbg-toolbar">${dbgBtn('resume', 'play', '恢复程序', 'green')}${dbgBtn('stop', 'square', '停止', 'red')}<span class="tb-sep"></span>${dbgBtn('stepOver', 'redo-dot', '步过')}${dbgBtn('stepInto', 'arrow-down-to-dot', '步入')}${dbgBtn('stepOut', 'arrow-up-from-dot', '步出')}<span class="tb-sep"></span>${dbgBtn('evaluate', 'calculator', '计算表达式')}<button class="icon-btn sm" data-act="toast" data-msg="已静音全部断点" data-tip="静音断点">${ic('circle-slash')}</button><span class="tb-sep"></span><button class="icon-btn sm" data-act="dbgLayoutMenu" data-tip="调试面板布局：排列方式、显示哪些面板">${ic('layout-panel-left')}</button>
    <span class="sp"></span><button class="btn xs accent" data-act="askDebug" data-tip="让 Agent 分析当前调试状态">${ic('sparkles')}<span class="lbl">让 Agent 分析当前状态</span></button></div>
  ${showSrc ? `<div class="dbg-src code" data-act="openAt" data-path="${DBG_FILE}" data-line="${st.line}">${codeHTML(DBG_FILE, Math.max(1, st.line - 4), st.line + 4)}</div>${rsHTML('debug.src', 'h', 'prev', 60, 700)}` : ''}
  <div class="dbg-split ${orient}">
    ${L.frames ? `<div class="dbg-frames"><div class="sec-h"><span>帧</span><span class="sp"></span><select class="mini-sel"><option>Goroutine 7 · testing.tRunner</option><option>Goroutine 1 · main</option></select></div>${frames.map((f, i) => `<div class="frame ${i === 0 ? 'sel' : ''} ${i > 1 ? 'lib' : ''}">${ic(i === 0 ? 'arrow-right' : 'dot')}<span>${f[1]}.<b>${f[0]}</b></span><span class="muted sm">${f[2]}:${f[3]}</span></div>`).join('')}</div>${rsHTML('debug.frames.' + dim, ax, 'prev', 90, 900)}` : ''}
    <div class="dbg-vars"><div class="sub-tabs">${tabs.length > 1 ? tabs.map(t => `<button class="${tab === t ? 'active' : ''}" data-act="dbgTab" data-tab="${t}">${t}</button>`).join('') : `<span class="pane-t">${ic('variable')}变量</span>`}<span class="sp"></span>${tab === '监视' ? addW : ''}</div>
      <div class="dbg-tab-body ${tab === '控制台' ? 'term' : ''}">${tab === '变量' ? varRows(st.vars) : tab === '监视' ? watches : consoleOut}</div></div>
    ${L.watchPane ? `${rsHTML('debug.watch.' + dim, ax, 'next', 90, 900)}<div class="dbg-watch"><div class="sub-tabs"><span class="pane-t">${ic('eye')}监视</span><span class="sp"></span>${addW}</div><div class="dbg-tab-body">${watches}</div></div>` : ''}
  </div>
  ${L.consolePane ? `${rsHTML('debug.console', 'h', 'next', 60, 800)}<div class="dbg-console"><div class="sub-tabs"><span class="pane-t">${ic('square-terminal')}控制台</span></div><div class="dbg-tab-body term">${consoleOut}</div></div>` : ''}`;
};
function dbgOrient(box) { const o = S.dbgLayout.orient; if (o !== 'auto') return o; const w = box.clientWidth; return w && w < 560 ? 'v' : 'h'; }
function refreshDebug() {
  refreshTool('debug');
  if (isShown('editor')) { paintTool('editor'); if (S.debug) requestAnimationFrame(() => scrollToLine(DEBUG_STEPS[S.debug.idx].line)); }
  renderTitlebar(); renderStatusbar(); renderStripe(); icons();
}
function startDebug() {
  if (S.debug) { setTool('debug', true); toast('调试会话已在运行', 'info', 'bug'); return; }
  const bps = S.bps[DBG_FILE] || new Set();
  const idx = DEBUG_STEPS.findIndex(s => bps.has(s.line));
  if (idx < 0) { toast('没有命中断点，按运行处理', 'info', 'bug'); runConfig(); return; }
  S.debug = { idx, tab: '变量', open: new Set(['o']), watches: [['o.PaidAmount.Mul(ratio)', '13.7699999999999999862', 'ratio'], ['ratio.String()', '"0.3333333333333333"', 'ratio']] };
  if (S.activeFile !== DBG_FILE) { S.activeFile = DBG_FILE; if (!S.openFiles.includes(DBG_FILE)) S.openFiles.push(DBG_FILE); }
  setTool('debug', true); refreshDebug();
  toast(`断点命中 · calc.go:${DEBUG_STEPS[idx].line}`, 'warn', 'bug');
}
function dbgStep(kind) {
  if (!S.debug) { toast(`当前没有调试会话 · 按 ${fmtKey(keyOf('debug'))} 开始调试`, 'info', 'bug'); return; }
  if (kind === 'out' || S.debug.idx >= DEBUG_STEPS.length - 1) return finishDebug(kind === 'out' ? '步出 CalcRefund → 返回 13.77，测试通过' : null);
  S.debug.idx++; refreshDebug();
}
function dbgResume() {
  if (!S.debug) { toast('当前没有调试会话', 'info', 'bug'); return; }
  const bps = S.bps[DBG_FILE] || new Set();
  const next = DEBUG_STEPS.findIndex((s, i) => i > S.debug.idx && bps.has(s.line));
  if (next < 0) return finishDebug();
  S.debug.idx = next; refreshDebug();
}
function finishDebug(msg) { S.debug = null; refreshDebug(); toast(msg || '进程已结束：--- PASS: TestCalcRefund_Partial (0.00s)', 'ok', 'circle-check'); }
function stopDebug() {
  if (!S.debug && !S.running) { toast('没有正在运行的进程', 'info', 'square'); return; }
  if (S.running && S.runServing && TERMS.run) { TERMS.run.lines.push(['err', `进程已被停止 (SIGINT) · '${S.runName}'`]); if (isShown('terminal') && S.termTab === 'run') rerenderTerm('run'); }
  S.runServing = false;
  S.debug = null; S.running = false; refreshDebug(); toast('已停止', 'info', 'square');
}
function evaluateDialog() {
  const ok = S.debug && DEBUG_STEPS[S.debug.idx].vars.some(v => v.n === 'ratio');
  openDialog({ title: '计算表达式', icon: 'calculator', width: 520, body: `<label class="fld"><span>表达式</span><input class="inp mono" value="o.PaidAmount.Mul(ratio)"></label><div class="eval-res mono">${!S.debug ? '<span class="muted">需要先启动调试会话</span>' : ok ? 'decimal.Decimal = <b>13.7699999999999999862</b>' : '<span class="err">undefined: ratio</span>'}</div>`, actions: [{ label: '关闭', ghost: true }, { label: '添加到监视', primary: true, run: () => toast('已添加到监视', 'ok') }] });
}
function askDebug() {
  if (!S.debug) return;
  const line = DEBUG_STEPS[S.debug.idx].line;
  if (S.view !== 'thread') setView('thread');
  sendMessage('解释一下当前断点处的变量状态，金额对吗？', [['dbg', `调试快照 · calc.go:${line}`], ['bp', 'calc.go:27']], [
    { t: 'link', icon: 'bug', tool: 'debug', title: `读取调试快照 <b>calc.go:${line}</b>（${DEBUG_STEPS[S.debug.idx].vars.length} 个变量、4 个栈帧）`, result: '已读取' },
    { t: 'text', text: '当前 `ratio = 0.3333333333333333`（16 位精度），`o.PaidAmount × ratio = 13.7699999…`，`Round(2)` 后为 **13.77**，与预期一致。\n旧实现用 `math.Floor` 截断，才会得到 13.76。\n- 监视表达式 `o.PaidAmount.Mul(ratio)` 可以看到舍入前的值\n- 按 F8 步过一次即可看到 `refund` 的最终结果' },
  ]);
}

/* ================= 运行 / 终端 ================= */
const TERMS = {
  local: { prompt: '~/work/order-service ❯ ', lines: [['cmd', 'git status -sb'], ['', '## fix/refund-precision...origin/fix/refund-precision [ahead 2]'], ['', ' M go.mod'], ['', ' M internal/refund/calc.go'], ['', '?? internal/refund/calc_test.go']] },
  wt: { prompt: '~/.omni/worktrees/omni-wt-refund ❯ ', lines: [['dim', '# 这是 Agent 线程「修复部分退款少退 0.01 元」使用的 Worktree，你可以随时接管'], ['cmd', 'make test'], ['', 'go test ./... -race -cover'], ['ok', 'ok  \tgithub.com/acme/order-service/internal/refund\t0.388s\tcoverage: 96.4% of statements']] },
};
function termHTML(id) {
  const t = TERMS[id];
  return `<div class="term" data-term="${id}">${t.lines.map(([c, s]) => `<div class="tl ${c}">${c === 'cmd' ? `<span class="tp">${esc(t.prompt)}</span>` : ''}${esc(s)}</div>`).join('')}${t.noInput ? '' : `<div class="tl in"><span class="tp">${esc(t.prompt)}</span><input class="term-input" data-term="${id}" spellcheck="false" autocomplete="off"></div>`}</div>`;
}
function rerenderTerm(id, focus) {
  const el = $(`.term[data-term="${id}"]`); if (!el) return;
  el.outerHTML = termHTML(id);
  const nel = $(`.term[data-term="${id}"]`); nel.scrollTop = nel.scrollHeight;
  if (focus) nel.querySelector('.term-input')?.focus();
}
function execTerm(id, cmd) {
  const t = TERMS[id], ssh = id.startsWith('ssh:');
  t.lines.push(['cmd', cmd]);
  const c = cmd.trim(), out = [];
  const files = projFiles().map(f => f.split('/')[0]).filter((x, i, a) => a.indexOf(x) === i);
  if (!c) { } else if (c === 'clear') t.lines = [];
  else if (c === 'help') out.push(['dim', ssh ? '可用演示命令：ls  pwd  whoami  uptime  df -h  tail app.log  systemctl status order-service  clear' : '可用演示命令：ls  pwd  git status  git branch  git log  make test  go test ./...  omni threads  omni run <工作流>  clear']);
  else if (ssh && /^(rm|mv|kill|systemctl (restart|stop)|reboot|sudo)\b/.test(c)) out.push(['err', `Omni：主机策略为「只读命令白名单」，已拦截「${c.split(' ')[0]}」。如需执行请发起审批。`]);
  else if (c === 'ls') out.push(['', ssh ? 'app.log  config.yaml  order-service  releases/' : files.join('  ')]);
  else if (c === 'pwd') out.push(['', ssh ? '/home/deploy' : '/Users/me/work/order-service']);
  else if (c === 'whoami') out.push(['', ssh ? 'deploy' : 'me']);
  else if (c === 'uptime') out.push(['', ' 10:49:02 up 41 days,  3:12,  1 user,  load average: 0.42, 0.37, 0.35']);
  else if (c === 'df -h') out.push(['', 'Filesystem      Size  Used Avail Use% Mounted on'], ['', '/dev/nvme0n1p1   80G   31G   49G  39% /']);
  else if (/^tail/.test(c)) SSH_LOG.slice(3).forEach(l => out.push(l));
  else if (/^systemctl status/.test(c)) out.push(['ok', '● order-service.service - Order Service'], ['', '     Active: active (running) since Thu 2026-11-26 07:02:11 CST; 1 week 4 days ago']);
  else if (c === 'git status') out.push(['', 'On branch ' + curProject().branch], ['', 'Changes not staged for commit:'], ['warn', '\tmodified:   go.mod'], ['warn', '\tmodified:   internal/refund/calc.go'], ['', 'Untracked files:'], ['err', '\tinternal/refund/calc_test.go']);
  else if (c === 'git branch') GIT.local.forEach(b => out.push([b === curProject().branch ? 'ok' : '', (b === curProject().branch ? '* ' : '  ') + b]));
  else if (/^git log/.test(c)) GIT.commits.slice(0, 5).forEach(x => out.push(['', `${x.h} ${x.msg}`]));
  else if (/^(make test|go test)/.test(c)) out.push(['', 'go test ./... -race -cover'], ['ok', 'ok  \tgithub.com/acme/order-service/internal/order\t0.912s\tcoverage: 84.1%'], ['ok', 'ok  \tgithub.com/acme/order-service/internal/refund\t0.388s\tcoverage: 96.4%']);
  else if (c === 'omni threads') THREADS.forEach(x => out.push(['', `${x.status.padEnd(9)} ${x.project.padEnd(16)} ${x.title}`]));
  else if (/^omni run/.test(c)) out.push(['ok', `已触发工作流「${c.replace(/^omni run\s*/, '').replace(/"/g, '') || 'PR 多模型审查'}」，可在工作流画布中查看进度`]);
  else out.push(['err', `zsh: command not found: ${c.split(' ')[0]}（原型终端只支持少量演示命令，输入 help 查看）`]);
  t.lines.push(...out);
  rerenderTerm(id, true);
}
IDE.terminal = function () {
  if (!TERMS[S.termTab]) S.termTab = 'local';
  $('#tool-terminal').innerHTML = `<div class="tw-head">${ic('square-terminal')}<span class="tw-title">终端</span><div class="term-tabs">${S.termTabs.map(t => `<button class="tt ${t.id === S.termTab ? 'active' : ''}" data-act="termTab" data-id="${t.id}">${ic(t.icon)}${esc(t.label)}</button>`).join('')}<button class="icon-btn xs" data-act="termNew" data-tip="新建会话">${ic('plus')}</button></div><span class="sp"></span><button class="btn xs ghost" data-act="termAgent">${ic('sparkles')}交给 Agent</button></div>
  <div class="term-wrap">${termHTML(S.termTab)}</div>`;
  requestAnimationFrame(() => { const t = $('#tool-terminal .term'); if (t) { t.scrollTop = t.scrollHeight; t.querySelector('.term-input')?.focus({ preventScroll: true }); } });
};
/* runConfig：见 runcfg.js（按当前运行配置生成命令与输出） */

/* ================= 数据库 ================= */
function dbTile(s) { return `<span class="db-tile" style="--c:${s.color}">${s.kind}</span>`; }
function resultHTML() {
  if (S.dbRunning) return `<div class="db-res-head"><span class="spinner xs"></span>执行中…</div>`;
  const r = S.dbResult;
  if (!r) return `<div class="db-res-empty muted">${ic('table')}按 ${kbdHtml(S.keymap === 'mac' ? 'Meta+Enter' : 'Ctrl+Enter')} 执行查询，结果会显示在这里；也可以在线程中用 #orders@prod-ro 让 Agent 查询</div>`;
  return `<div class="db-res-head">${ic('table')}<b>结果</b><span class="muted sm">${r.rows.length} 行 · ${r.ms} ms · 只读事务</span><span class="sp"></span><button class="btn xs ghost" data-act="toast" data-msg="已导出 CSV">${ic('download')}导出</button><button class="btn xs ghost accent-text" data-act="dbExplain">${ic('sparkles')}让 Agent 解读</button></div>
  <div class="grid-wrap"><table class="grid"><thead><tr><th class="rn"></th>${r.cols.map((c, j) => `<th>${esc(c)}${r.types?.[j] ? `<span class="th-t ${/json/i.test(r.types[j]) ? 'json' : ''}">${esc(r.types[j])}</span>` : ''}</th>`).join('')}</tr></thead><tbody>${r.rows.map((row, i) => `<tr><td class="rn">${i + 1}</td>${row.map((v, j) => gridCell(v, i, j, r)).join('')}</tr>`).join('')}</tbody></table></div>`;
}
// 单元格：NULL 灰显；json / jsonb 显示类型徽标 + 紧凑预览，点击在 JSON 查看器中格式化展开
function gridCell(v, i, j, r) {
  if (v === null || v === undefined) return '<td class="null">NULL</td>';
  const o = jsonOf(v);
  if (o !== undefined) return S.setPref.dbJson === 'raw'
    ? `<td class="json raw" data-act="jsonCell" data-r="${i}" data-c="${j}" data-tip="点击格式化展开">${esc(JSON.stringify(o))}</td>`
    : `<td class="json" data-act="jsonCell" data-r="${i}" data-c="${j}" data-tip="点击格式化展开（树 / 表格 / 文本）"><span class="jc-b ${Array.isArray(o) ? 'arr' : ''}">${jvBadge(o)}</span><span class="jc-p">${esc(jvPreview(o, 44))}</span>${ic('maximize-2', 'jc-x')}</td>`;
  return `<td class="${typeof v === 'number' || /^-?\d+(\.\d+)?$/.test(v) ? 'num' : ''} ${r.cols[j] === 'diff' && String(v).startsWith('-') ? 'neg' : ''}">${esc(v)}</td>`;
}
IDE.database = function () {
  const src = DB.sources.find(s => s.id === S.dbSrc) || DB.sources[0];
  $('#tool-database').innerHTML = twHead('database', '数据库', '', `<button class="icon-btn sm" data-act="addDs" data-tip="新建数据源">${ic('plus')}</button><button class="icon-btn sm" data-act="toast" data-msg="已刷新 Schema" data-tip="刷新">${ic('refresh-cw')}</button>`) + `
  <div class="db-wrap">
    <div class="db-tree">${DB.sources.map(s => { const open = S.dbOpen.has(s.id); return `<div class="tr-row ${s.id === S.dbSrc ? 'active' : ''}" data-act="dbSrc" data-id="${s.id}" style="padding-left:6px">${ic(open ? 'chevron-down' : 'chevron-right', 'tr-chev')}${dbTile(s)}<span class="ell">${esc(s.name)}</span><span class="sp"></span>${s.env === 'prod' ? '<span class="env prod">prod</span>' : `<span class="env">${s.env}</span>`}</div>${open ? s.schemas.map(sc => { const k = s.id + '/' + sc.name, o = S.dbOpen.has(k); return `<div class="tr-row" data-act="dbSchema" data-k="${k}" style="padding-left:22px">${ic(o ? 'chevron-down' : 'chevron-right', 'tr-chev')}${ic('layers', 'tr-folder')}<span>${sc.name}</span></div>${o ? sc.tables.map(t => `<div class="tr-row" data-act="dbTable" data-src="${s.id}" data-t="${t}" style="padding-left:40px"><span class="tr-sp"></span>${ic('table', 'fi fi-tbl')}<span>${esc(t)}</span></div>`).join('') : ''}`; }).join('') : ''}`; }).join('')}</div>${rsHTML('database.tree', 'v', 'prev', 130, 520)}
    <div class="db-console">
      <div class="db-tabs"><div class="db-tab active">${dbTile(src)}<span>${esc(src.name)}</span><span class="muted sm">console</span></div><span class="sp"></span>${src.ro ? `<span class="chip warn sm">${ic('lock')}只读连接</span>` : ''}<span class="chip sm" data-tip="Agent 对此数据源的访问级别">${ic('bot')}Agent：${src.agent}</span></div>
      <div class="db-toolbar"><button class="btn xs primary" data-act="runSql">${ic('play')}执行 ${kbdHtml(S.keymap === 'mac' ? 'Meta+Enter' : 'Ctrl+Enter')}</button><button class="btn xs ghost" data-act="toast" data-msg="EXPLAIN：Index Scan using refunds_created_at_idx (cost=0.43..812.20)">EXPLAIN</button><select class="mini-sel"><option>事务：自动</option><option>事务：手动</option></select><span class="sp"></span><span class="muted sm db-src" data-tip="${esc(src.type)} · ${esc(src.host)}">${esc(src.type)} · ${esc(src.host)}</span></div>
      <div class="nl2sql">${ic('sparkles')}<input id="nlInput" placeholder="用自然语言描述查询，例如：最近 7 天每天的退款金额与笔数"><button class="btn xs" data-act="nl2sql">生成 SQL</button></div>
      <pre class="sql-editor" id="sqlEditor" contenteditable="true" spellcheck="false">${S.sql.split('\n').map(l => hlLine(l, 'sql')).join('\n')}</pre>${rsHTML('database.sql', 'h', 'prev', 60, 700)}
      <div class="db-result">${resultHTML()}</div>
    </div>
  </div>`;
};
function runSql() {
  const ed = $('#sqlEditor'); if (ed) S.sql = ed.innerText;
  S.dbRunning = true; refreshTool('database');
  setTimeout(() => {
    S.dbRunning = false;
    const m = S.sql.match(/from\s+(\w+)/i), t = m ? m[1].toLowerCase() : '';
    if (/refunds r|diff/i.test(S.sql) || !t) S.dbResult = { cols: DB.columns, types: DB.types, rows: DB.rows, ms: 38 };
    else if (/date_trunc|group by/i.test(S.sql)) S.dbResult = { cols: ['day', 'refund_count', 'refund_amount'], rows: [['2026-12-07', 41, '612.40'], ['2026-12-06', 57, '833.15'], ['2026-12-05', 49, '701.90'], ['2026-12-04', 62, '920.33'], ['2026-12-03', 38, '540.10']], ms: 64 };
    else S.dbResult = { cols: ['id', 'store_id', 'status', 'amount', 'meta', 'created_at'], types: ['bigint', 'text', 'text', 'numeric', 'jsonb', 'timestamptz'], rows: Array.from({ length: 6 }, (_, i) => [10293 - i * 3, 'st_' + (812 + i), i % 3 ? 'PAID' : 'PARTIALLY_REFUNDED', (45.9 - i * 3.1).toFixed(2), i === 4 ? null : JSON.stringify({ source: ['mini_program', 'app', 'pos'][i % 3], device: { os: ['iOS 18.2', 'Android 15', 'Windows'][i % 3], app_version: '6.12.' + i }, delivery: i % 2 ? { type: 'rider', eta_min: 28 + i } : { type: 'pickup' }, flags: i % 3 ? [] : ['first_order'] }), `2026-12-07 10:${40 - i * 4}:0${i}`]), ms: 21 };
    // 「按此值筛选」加上的 JSON 条件：仍在 SQL 中的才生效
    const fs = (S.dbFilters || []).filter(f => S.sql.includes(f.expr) && S.dbResult.cols[f.c] === f.col);
    if (fs.length) S.dbResult = { ...S.dbResult, rows: S.dbResult.rows.filter(row => fs.every(f => { const o = jsonOf(row[f.c]); const v = o && f.segs.reduce((x, k) => x?.[k], o); return v !== undefined && String(v) === String(f.v); })) };
    refreshTool('database');
  }, 650);
}
function addDataSourceDialog() {
  openDialog({ title: '新建数据源', icon: 'database', width: 560, body: `
    <div class="ds-types">${[['PostgreSQL', '#5b8cff'], ['MySQL', '#f08c4a'], ['Redis', '#f2646a'], ['ClickHouse', '#e6b450'], ['MongoDB', '#4cc38a'], ['SQLite', '#9aa0a6']].map(([n, c], i) => `<button class="ds-type ${i === 0 ? 'on' : ''}" data-act="pickOne" style="--c:${c}"><span class="db-tile" style="--c:${c}">${n.slice(0, 2)}</span>${n}</button>`).join('')}</div>
    <div class="form-grid"><label class="fld"><span>名称</span><input class="inp" id="dsName" placeholder="orders@staging"></label><label class="fld"><span>主机 / 端口</span><input class="inp mono" placeholder="10.2.0.21:5432"></label>
    <label class="fld"><span>用户</span><input class="inp mono" placeholder="readonly"></label><label class="fld"><span>密码</span><input class="inp" type="password" placeholder="保存到系统钥匙串" autocomplete="off"></label>
    <label class="fld"><span>数据库</span><input class="inp mono" placeholder="orders"></label><label class="fld"><span>SSH 隧道</span><select class="inp"><option>不使用</option>${SSH_GROUPS.flatMap(g => g.hosts).map(h => `<option>经 ${h.name}</option>`).join('')}</select></label>
    <label class="fld"><span>环境标记</span><select class="inp"><option>local</option><option>staging</option><option>prod</option></select></label><label class="fld"><span>Agent 访问级别</span><select class="inp"><option>只读查询</option><option>仅 Schema</option><option>读写（需审批）</option><option>禁止</option></select></label></div>
    <div class="test-res" id="dsTest"></div>`,
    actions: [{ label: '测试连接', left: true, run: () => { const r = $('#dsTest'); r.innerHTML = '<span class="spinner xs"></span> 正在连接…'; setTimeout(() => { r.innerHTML = `<span class="ok">${ic('circle-check')}连接成功 · PostgreSQL 16.4 · 23 ms</span>`; icons(); }, 700); return false; } }, { label: '取消', ghost: true },
      { label: '保存', primary: true, run: () => { const n = $('#dsName').value.trim() || 'orders@staging'; DB.sources.push({ id: 'ds' + Date.now(), name: n, kind: 'PG', color: '#5b8cff', type: 'PostgreSQL 16', env: 'staging', host: '10.2.0.21:5432', agent: '只读查询', schemas: [{ name: 'public', tables: ['orders', 'refunds'] }] }); setTool('database', true); toast(`已添加数据源 <b>${esc(n)}</b>`, 'ok', 'database'); } }] });
}

/* ================= SSH ================= */
const sshHost = id => SSH_GROUPS.flatMap(g => g.hosts).find(h => h.id === id);
function sshBody(h) {
  if (S.sshTab === '终端') {
    if (h.status !== 'connected') return `<div class="empty-state sm"><div class="es-ic">${ic('plug')}</div><p class="muted">${esc(h.name)} 未连接</p><button class="btn primary sm" data-act="sshToggle">${ic('plug')}连接</button></div>`;
    const id = 'ssh:' + h.id;
    if (!TERMS[id]) TERMS[id] = { prompt: `${h.addr.split('@')[0]}@${h.name}:~$ `, lines: h.id === 'p1' ? SSH_LOG.map(x => x.slice()) : [['dim', `Connected to ${h.addr}`]] };
    return termHTML(id);
  }
  if (S.sshTab === 'SFTP') return sftpHTML(h); // 见 sftp.js
  return `<div class="sftp"><table class="grid"><thead><tr><th>类型</th><th>本地</th><th></th><th>远程</th><th>状态</th></tr></thead><tbody><tr><td>L</td><td class="mono">localhost:15432</td><td>→</td><td class="mono">pg-ro.internal:5432</td><td><span class="chip ok sm">活动</span></td></tr><tr><td>L</td><td class="mono">localhost:16379</td><td>→</td><td class="mono">redis.internal:6379</td><td><span class="chip sm">未启动</span></td></tr></tbody></table><button class="btn xs" style="margin-top:10px">${ic('plus')}添加端口转发</button></div>`;
}
IDE.ssh = function () {
  const h = sshHost(S.sshHost);
  $('#tool-ssh').innerHTML = twHead('server', 'SSH', '远程主机', `<button class="btn xs ghost" data-act="toast" data-msg="已从 ~/.ssh/config 导入 6 台主机">${ic('download')}导入 ~/.ssh/config</button><button class="icon-btn sm" data-act="toast" data-msg="添加主机（原型）" data-tip="添加主机">${ic('plus')}</button>`) + `
  <div class="ssh-wrap">
    <div class="ssh-hosts">${SSH_GROUPS.map(g => `<div class="gb-sec">${g.name}</div>${g.hosts.map(x => `<div class="ssh-host ${x.id === S.sshHost ? 'active' : ''}" data-act="sshSel" data-id="${x.id}"><span class="st-dot ${x.status}"></span><div class="sh-txt"><b>${x.name}</b><span class="muted sm mono">${x.addr}</span></div></div>`).join('')}`).join('')}</div>${rsHTML('ssh.hosts', 'v', 'prev', 130, 480)}
    <div class="ssh-main">
      <div class="ssh-head"><span class="st-dot ${h.status}"></span><b>${h.name}</b><span class="muted mono sm">${h.addr}</span><span class="chip sm" data-tip="Agent 在此主机上的执行策略">${ic('shield')}Agent：${h.policy}</span><span class="sp"></span>${h.status === 'connected' ? `<button class="btn xs ghost" data-act="sshToggle">${ic('unplug')}断开</button>` : `<button class="btn xs primary" data-act="sshToggle">${ic('plug')}连接</button>`}<button class="btn xs accent" data-act="sshAgent">${ic('sparkles')}让 Agent 排查</button></div>
      <div class="sub-tabs">${['终端', 'SFTP', '端口转发'].map(t => `<button class="${S.sshTab === t ? 'active' : ''}" data-act="sshTab" data-tab="${t}">${t}</button>`).join('')}</div>
      <div class="ssh-body">${sshBody(h)}</div>
    </div>
  </div>`;
  requestAnimationFrame(() => { const t = $('#tool-ssh .term'); if (t) t.scrollTop = t.scrollHeight; });
};

/* ================= HTTP 客户端：见 http.js ================= */

/* ================= 动作注册 ================= */
Object.assign(ACT, {
  openFile: el => openFile(el.dataset.path),
  openAt: el => openFileAt(el.dataset.path, +el.dataset.line),
  closeTab: el => { const p = el.dataset.path; S.openFiles = S.openFiles.filter(x => x !== p); if (!S.openFiles.length) S.openFiles = ['AGENTS.md']; if (S.activeFile === p) S.activeFile = S.openFiles[S.openFiles.length - 1]; refreshTool('editor'); },
  treeToggle: el => { const d = el.dataset.dir; S.openDirs.has(d) ? S.openDirs.delete(d) : S.openDirs.add(d); refreshTool('editor'); },
  toggleTree: () => { S.treeOpen = !S.treeOpen; refreshTool('editor'); },
  fileStructureBtn: () => fileStructure(),
  toggleBpLine: el => toggleBp(el.dataset.path, +el.dataset.line),
  runGutter: el => {
    const { name, kind, path } = el.dataset, isMain = kind === 'main', what = kind === 'class' ? `'${name}' 中的所有测试` : `'${name}'`;
    const cov = { go: '覆盖率：refund 包 96.4%', java: 'JaCoCo 覆盖率：PointsService 91.2%（行）', py: 'coverage.py：app/rules/velocity.py 100%', ts: 'V8 覆盖率：calc.ts 100%', js: 'V8 覆盖率：100%' }[langOf(path || S.activeFile)] || '覆盖率：92.0%';
    openMenu(el, [
      { icon: 'play', label: `运行 ${what}`, kbd: keyOf('run'), run: () => { if (gutterCfg(name, kind, path)) runConfig(); } },
      { icon: 'bug', label: `调试 ${what}`, kbd: keyOf('debug'), run: () => { if (gutterCfg(name, kind, path)) debugConfig(); } },
      { icon: 'settings-2', label: `修改运行配置…`, run: () => openRunConfigs(gutterCfg(name, kind, path)?.id) },
      ...(isMain ? [] : [{ icon: 'shield-check', label: '带覆盖率运行', run: () => toast(cov, 'ok') }]),
      { sep: true }, { icon: 'sparkles', label: isMain ? '让 Agent 解释启动流程' : '让 Agent 修复这个测试', accent: true, run: () => askAgent() },
    ], { width: 320 });
  },
  diffMode: el => { if (S.diffMode === el.dataset.mode) return; S.diffMode = el.dataset.mode; const sc = $('#tool-changes .diff-scroll')?.scrollTop || 0; refreshTool('changes'); const n = $('#tool-changes .diff-scroll'); if (n) n.scrollTop = sc; saveLayout(); },
  toggleDiffFile: el => { const f = el.dataset.file; S.collapsedDiff.has(f) ? S.collapsedDiff.delete(f) : S.collapsedDiff.add(f); el.closest('.dfile').classList.toggle('collapsed'); },
  stageFile: el => { const f = el.dataset.file; S.staged.has(f) ? S.staged.delete(f) : S.staged.add(f); refreshTool('changes'); },
  stageAll: () => { DIFFS.forEach(d => S.staged.add(d.file)); refreshTool('changes'); },
  chGroup: el => { S.chView.group = el.dataset.g; try { localStorage.setItem(CH_KEY, JSON.stringify({ group: S.chView.group })); } catch { /* 忽略 */ } refreshTool('changes'); },
  chDir: el => { const p = el.dataset.path, c = S.chView.collapsed; c.has(p) ? c.delete(p) : c.add(p); const t = $('#chTree'); if (t) { t.innerHTML = chRowsHTML(); icons(); } },
  chExpand: () => { S.chView.collapsed.clear(); const t = $('#chTree'); if (t) { t.innerHTML = chRowsHTML(); icons(); } },
  chCollapse: () => { const add = n => chSortDirs(n).forEach(c => { S.chView.collapsed.add(c.path); add(c); }); add(chTree()); const t = $('#chTree'); if (t) { t.innerHTML = chRowsHTML(); icons(); } },
  chSel: el => chSelect(el.dataset.file),
  chStage: el => { const fs = el.dataset.files.split('|').filter(Boolean), on = fs.every(f => S.staged.has(f)); fs.forEach(f => on ? S.staged.delete(f) : S.staged.add(f)); refreshTool('changes'); },
  genCommitMsg: () => { const ta = $('#commitMsg'); ta.value = '…'; setTimeout(() => { ta.value = S.commitMsg; toast(`已由 ${esc(prov('corp').name)} · Haiku 5.5 生成提交信息`, 'ok', 'sparkles'); }, 600); },
  doCommit: () => { S.commitMsg = $('#commitMsg').value; if (!S.staged.size) DIFFS.forEach(d => S.staged.add(d.file)); toast(`已提交 ${S.staged.size} 个文件：${esc(S.commitMsg.split('\n')[0])}`, 'ok', 'git-commit-horizontal'); refreshTool('changes'); },
  doCommitPush: () => { S.commitMsg = $('#commitMsg').value; pushDialog(); },
  addComment: el => openDialog({ title: `评论 ${base(el.dataset.file)}:${el.dataset.line}`, icon: 'message-square-plus', width: 480, body: `<textarea class="inp" id="cmtText" rows="4" placeholder="写给 Agent 的评论，例如：这里需要处理 Subtotal 为 0 的情况"></textarea><small class="muted">评论会作为上下文发送到当前线程，Agent 会据此修改代码。</small>`,
    actions: [{ label: '取消', ghost: true }, { label: '发送给 Agent', primary: true, run: () => { const txt = $('#cmtText').value.trim() || '请检查这一行'; S.thread = 't1'; setView('thread'); sendMessage(txt, [['file', `${base(el.dataset.file)}:${el.dataset.line}`]]); } }] }),
  newBranch: () => newBranchDialog(),
  branchCtx: el => { const b = el.dataset.branch, cur = curProject().branch, remote = el.dataset.kind === 'remote'; openMenu(el, [
    { icon: 'git-branch', label: '签出', disabled: b === cur, run: () => checkout(remote ? b.replace('origin/', '') : b) },
    { icon: 'git-branch-plus', label: `从 '${esc(b)}' 新建分支…`, run: () => newBranchDialog() },
    { icon: 'git-compare', label: '与当前分支比较', run: () => toast(`${esc(b)} 与 ${esc(cur)} 相差 2 个提交`, 'info', 'git-compare') },
    { icon: 'git-pull-request-arrow', label: `将 '${esc(cur)}' 变基到 '${esc(b)}'`, run: () => toast('变基成功（原型）', 'ok') },
    { icon: 'git-merge', label: `将 '${esc(b)}' 合并到 '${esc(cur)}'`, run: () => toast('合并成功，无冲突（原型）', 'ok', 'git-merge') },
    { sep: true },
    { icon: 'sparkles', label: `让 Agent 解决与 '${esc(b)}' 的冲突`, accent: true, run: () => toast('Agent 已在 Worktree 中开始处理冲突（原型）', 'ok', 'sparkles') },
    { sep: true },
    { icon: 'pencil', label: '重命名…', disabled: remote }, { icon: 'trash-2', label: '删除', danger: true, disabled: b === cur, run: () => toast('原型中不会真的删除分支', 'warn') },
  ], { width: 320 }); },
  selCommit: el => { S.selCommit = el.dataset.h; refreshTool('git'); },
  explainCommit: () => { setView('thread'); sendMessage(`解释提交 ${S.selCommit} 做了什么`, [['git', S.selCommit]]); },
  dbgTab: el => { S.debug.tab = el.dataset.tab; refreshTool('debug'); },
  varToggle: el => { const p = el.dataset.path; S.debug.open.has(p) ? S.debug.open.delete(p) : S.debug.open.add(p); refreshTool('debug'); },
  addWatch: () => { S.debug.watches.push(['o.Subtotal.Sub(total)', '30.60']); refreshTool('debug'); },
  askDebug: () => askDebug(),
  termTab: el => { S.termTab = el.dataset.id; refreshTool('terminal'); },
  termNew: () => { const id = 'sh' + (S.termTabs.length + 1); TERMS[id] = { prompt: '~/work/order-service ❯ ', lines: [] }; S.termTabs.push({ id, label: 'Local (' + S.termTabs.length + ')', icon: 'laptop' }); S.termTab = id; refreshTool('terminal'); },
  termAgent: () => { if (S.view !== 'thread') setView('thread'); S.ctx.main.push(['term', '终端输出（最近 50 行）']); syncComposer(); $('#main-input').focus(); },
  addDs: () => addDataSourceDialog(),
  dbSrc: el => { const id = el.dataset.id; S.dbSrc = id; S.dbOpen.has(id) ? S.dbOpen.delete(id) : S.dbOpen.add(id); refreshTool('database'); },
  dbSchema: el => { const k = el.dataset.k; S.dbOpen.has(k) ? S.dbOpen.delete(k) : S.dbOpen.add(k); refreshTool('database'); },
  dbTable: el => { S.dbSrc = el.dataset.src; S.sql = `SELECT * FROM ${el.dataset.t} ORDER BY id DESC LIMIT 100;`; runSql(); },
  runSql: () => runSql(),
  nl2sql: () => {
    const q = $('#nlInput').value.trim() || '最近 7 天每天的退款金额与笔数';
    S.sql = /每天|按天|趋势/.test(q) ? `-- ${q}\nSELECT date_trunc('day', created_at)::date AS day,\n       count(*) AS refund_count,\n       sum(amount) AS refund_amount\nFROM refunds\nWHERE created_at >= now() - interval '7 days'\nGROUP BY 1\nORDER BY 1 DESC;` : `-- ${q}\nSELECT id, store_id, status, paid_amount, created_at\nFROM orders\nWHERE created_at >= now() - interval '1 day'\nORDER BY id DESC\nLIMIT 100;`;
    refreshTool('database'); toast(`已由 ${esc(prov(S.provider).name)} 生成 SQL，执行前请确认（只读连接）`, 'ok', 'sparkles');
  },
  dbExplain: () => { setView('thread'); sendMessage('解读一下这个查询结果', [['db', 'orders@prod-ro · 查询结果 5 行']]); },
  pickOne: el => { el.parentElement.querySelectorAll('.on').forEach(x => x.classList.remove('on')); el.classList.add('on'); },
  sshSel: el => { S.sshHost = el.dataset.id; refreshTool('ssh'); },
  sshTab: el => { S.sshTab = el.dataset.tab; refreshTool('ssh'); },
  sshToggle: () => { const h = sshHost(S.sshHost); h.status = h.status === 'connected' ? 'idle' : 'connected'; refreshTool('ssh'); toast(h.status === 'connected' ? `已连接 ${h.name}` : `已断开 ${h.name}`, 'ok', h.status === 'connected' ? 'plug' : 'unplug'); },
  sshAgent: () => { const h = sshHost(S.sshHost); setView('thread'); sendMessage(`排查 ${h.name} 最近 30 分钟的错误日志`, [['ssh', h.name]]); },
  httpToTest: () => { setView('thread'); sendMessage('根据这个响应为退款接口生成接口测试', [['http', 'POST /orders/10293/refund · 200']]); },
});

function initIde() {
  // 光标行
  document.addEventListener('mousedown', e => {
    const ln = e.target.closest('#codeView .ln');
    if (ln && !e.target.closest('.gut')) { S.cursorLine = +ln.dataset.line; $$('#codeView .ln.cur').forEach(x => x.classList.remove('cur')); ln.classList.add('cur'); renderStatusbar(); }
  });
  document.addEventListener('keydown', e => {
    if (e.target.classList?.contains('term-input') && e.key === 'Enter') { e.preventDefault(); execTerm(e.target.dataset.term, e.target.value); }
    if (e.target.id === 'sqlEditor' && e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); runSql(); }
    if (e.target.id === 'nlInput' && e.key === 'Enter') { e.preventDefault(); ACT.nl2sql(); }
  });
  document.addEventListener('keydown', e => {
    if (e.target.id !== 'chTree' || e.metaKey || e.ctrlKey || e.altKey) return;
    const files = $$('#chTree .ch-row.file').map(r => r.dataset.file), i = files.indexOf(S.chView.sel);
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); const f = files[Math.max(0, Math.min(files.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))]; if (f) chSelect(f); }
    else if (e.key === ' ' && S.chView.sel) { e.preventDefault(); ACT.chStage({ dataset: { files: S.chView.sel } }); $('#chTree')?.focus(); }
    else if (e.key === 'Enter' && S.chView.sel && FILES[S.chView.sel] != null) { e.preventDefault(); openFile(S.chView.sel); }
  });
  document.addEventListener('dblclick', e => { const r = e.target.closest('#chTree .ch-row.file'); if (r && FILES[r.dataset.file] != null) openFile(r.dataset.file); });
  document.addEventListener('click', e => { const t = e.target.closest('.term'); if (t && !window.getSelection().toString()) t.querySelector('.term-input')?.focus(); });
}
