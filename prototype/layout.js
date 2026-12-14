/* Omni 原型 · 布局
 * - Agent 面板可完全收起（左侧保留 Agent 快捷栏）
 * - IDE 工具窗口可停靠到 主区域 / 底部 / 右侧，或变成浮动窗口；可最大化
 * - 拖动工具窗口标题栏或右侧工具条图标到停靠指示器上即可移动
 * - 所有分隔条（Agent | IDE、底部 / 右侧停靠区、工具窗口内部的面板）都可拖动，双击恢复默认
 */

const DOCKS = { main: ['主区域', 'panel-top'], bottom: ['底部', 'panel-bottom'], side: ['右侧', 'panel-right'], float: ['浮动窗口', 'picture-in-picture-2'] };
const DEFAULT_DOCK = { changes: 'main', git: 'bottom', debug: 'bottom', database: 'main', ssh: 'bottom', http: 'main', find: 'bottom', terminal: 'bottom' };
const DEFAULT_SIZES = { 'dock.bottom': 320, 'dock.side': 400 };
const DEFAULT_DBG = { orient: 'auto', frames: true, watchPane: false, consolePane: false, src: 'auto' };
const SRC_LABEL = { auto: '自动', show: '始终显示', hide: '隐藏' };
const painted = new Set();
Object.assign(S, {
  agentOpen: true, dock: { ...DEFAULT_DOCK }, sizes: { ...DEFAULT_SIZES }, dbgLayout: { ...DEFAULT_DBG },
  active: { main: null, bottom: null, side: null }, floats: {}, max: null, zTop: 1, lastBottom: null, hidden: null,
});

const toolLabel = id => TOOLS.find(t => t.id === id)?.label || id;
const dockOf = id => (id === 'editor' ? 'main' : S.dock[id]);
function isShown(id) {
  if (id === 'editor') return S.ideOpen && !S.active.main && (!S.max || S.max === 'editor');
  const d = S.dock[id];
  if (d === 'float') return !!S.floats[id]?.open;
  return S.ideOpen && S.active[d] === id && (!S.max || S.max === id);
}

/* ---------- 绘制 ---------- */
function paintTool(id) {
  const el = $('#tool-' + id); if (!el || !IDE[id]) return;
  IDE[id]();
  const head = el.querySelector(':scope > .tw-head');
  if (head) head.insertAdjacentHTML('beforeend', twCtlHTML(id));
  applyRs(el);
  painted.add(id);
  icons();
}
function refreshTool(id) { if (isShown(id)) paintTool(id); }
function repaintVisible() { painted.clear(); TOOLS.forEach(t => isShown(t.id) && paintTool(t.id)); }

function layoutIde() {
  const ide = $('#ide');
  ide.classList.toggle('collapsed', !S.ideOpen);
  $('#splitter').classList.toggle('hidden', !S.ideOpen || !S.agentOpen);
  if (S.max && !isShown(S.max)) S.max = null;
  for (const t of TOOLS) {
    const el = $('#tool-' + t.id), d = dockOf(t.id);
    const parent = d === 'float' ? $('#floatLayer') : $('#dock-' + d);
    if (el.parentElement !== parent) { parent.append(el); painted.delete(t.id); }
    el.classList.toggle('floating', d === 'float');
    el.classList.toggle('active', d === 'float' ? !!S.floats[t.id]?.open : t.id === 'editor' ? !S.active.main : S.active[d] === t.id);
    el.classList.toggle('focused', S.tool === t.id);
    if (d === 'float') placeFloat(t.id); else el.removeAttribute('style');
  }
  const hasB = !!S.active.bottom, hasS = !!S.active.side;
  $('#dock-bottom').classList.toggle('on', hasB); $('#rs-bottom').classList.toggle('on', hasB);
  $('#dock-side').classList.toggle('on', hasS); $('#rs-side').classList.toggle('on', hasS);
  // 没拖动过的底部停靠区按窗口高度取默认值（最多 320px，约占 IDE 高度的 42%），矮窗口里主区域不会被挤得只剩一条
  $('#dock-bottom').style.height = S.sizes['dock.bottom'] === DEFAULT_SIZES['dock.bottom'] ? `min(${DEFAULT_SIZES['dock.bottom']}px, 42%)` : S.sizes['dock.bottom'] + 'px';
  $('#dock-side').style.width = S.sizes['dock.side'] + 'px';
  const maxEl = S.max && dockOf(S.max) !== 'float' ? $('#tool-' + S.max) : null;
  ide.classList.toggle('maxed', !!maxEl);
  $$('.dock, .ide-col', ide).forEach(x => x.classList.toggle('has-max', !!maxEl && x.contains(maxEl)));
  for (const t of TOOLS) { if (isShown(t.id)) { if (!painted.has(t.id)) paintTool(t.id); } else painted.delete(t.id); }
  renderStripe(); renderLayoutCtl(); icons(); saveLayout();
  if (S.view === 'workflows') requestAnimationFrame(() => drawEdges());
}

/* ---------- 打开 / 隐藏 / 移动 ---------- */
function activate(id) {
  if (S.tool !== id) S.lastTool = S.tool;
  S.tool = id;
  if (S.view === 'workflows') S.ideBeforeWf = false;
  if (dockOf(id) !== 'float') S.ideOpen = true;
  painted.delete(id);
  layoutIde();
}
function setTool(id, force) {
  if (id === 'editor') {
    if (isShown('editor') && !force) { setIde(false); return; }
    S.active.main = null;
  } else {
    const d = S.dock[id];
    if (isShown(id) && !force) { hideTool(id); return; }
    if (d === 'float') { const f = S.floats[id] ||= defaultFloat(); f.open = true; f.z = ++S.zTop; }
    else S.active[d] = id;
  }
  if (S.max && S.max !== id) S.max = null;
  activate(id);
}
function hideTool(id) {
  if (id === 'editor' || (!id)) { setIde(false); return; }
  const d = S.dock[id];
  if (d === 'float') { if (S.floats[id]) S.floats[id].open = false; }
  else if (S.active[d] === id) { S.active[d] = null; if (d === 'bottom') S.lastBottom = id; }
  if (S.max === id) S.max = null;
  if (S.tool === id) S.tool = S.active.bottom || S.active.side || S.active.main || 'editor';
  layoutIde();
}
function moveTool(id, dock, pos, quiet) {
  if (id === 'editor' || !DOCKS[dock]) return;
  const from = S.dock[id];
  const wasShown = isShown(id);
  if (from === 'float') { if (S.floats[id]) S.floats[id].open = false; }
  else if (S.active[from] === id) S.active[from] = null;
  S.dock[id] = dock;
  if (S.max === id) S.max = null;
  painted.delete(id);
  if (quiet && !wasShown) { layoutIde(); return; }
  if (dock === 'float') {
    const f = S.floats[id] ||= defaultFloat();
    if (pos) { f.x = Math.max(8, Math.min(pos.x, innerWidth - 200)); f.y = Math.max(46, Math.min(pos.y, innerHeight - 80)); }
    f.open = true; f.z = ++S.zTop; f.max = false;
  } else S.active[dock] = id;
  activate(id);
  if (!quiet) toast(`「${esc(toolLabel(id))}」已移动到${DOCKS[dock][0]}`, 'ok', DOCKS[dock][1]);
}
function setIde(open) {
  if (!open && !S.agentOpen) { S.agentOpen = true; applyAgent(); }
  S.ideOpen = open;
  layoutIde();
}
function toggleMax(id) {
  id = id || S.tool || 'editor';
  if (dockOf(id) === 'float') { const f = S.floats[id]; if (f) { f.max = !f.max; placeFloat(id); paintTool(id); } return; }
  if (!isShown(id) && S.max !== id) setTool(id, true);
  S.max = S.max === id ? null : id;
  S.tool = id;
  layoutIde();
  painted.delete(id); paintTool(id);
}
function toggleBottom() {
  if (S.ideOpen && S.active.bottom) { hideTool(S.active.bottom); return; }
  const cand = [S.lastBottom, 'terminal', 'debug', 'git', 'ssh'].find(x => x && S.dock[x] === 'bottom') || TOOLS.find(t => S.dock[t.id] === 'bottom')?.id;
  if (cand) setTool(cand, true); else toast('没有停靠在底部的工具窗口', 'info', 'panel-bottom');
}
function hideActive() {
  const id = S.tool;
  if (id && id !== 'editor' && isShown(id)) hideTool(id); else setIde(false);
}
function hideAll() {
  if (S.hidden) {
    const h = S.hidden; S.hidden = null;
    setSidebar(h.sb); S.agentOpen = h.agent; S.ideOpen = h.ide; S.active = h.active;
    h.floats.forEach(id => { if (S.floats[id]) S.floats[id].open = true; });
    applyAgent(); layoutIde(); return;
  }
  S.hidden = { sb: S.sidebarOpen, agent: S.agentOpen, ide: S.ideOpen, active: { ...S.active }, floats: Object.keys(S.floats).filter(k => S.floats[k].open) };
  Object.values(S.floats).forEach(f => { f.open = false; });
  if (S.agentOpen) { setSidebar(false); S.ideOpen = false; }
  else { S.active = { main: null, bottom: null, side: null }; S.max = null; }
  applyAgent(); layoutIde();
}

/* ---------- 浮动窗口 ---------- */
function defaultFloat() { const w = Math.min(640, innerWidth - 120), h = Math.min(420, innerHeight - 160); return { x: innerWidth - w - 80, y: 96, w, h, open: false, z: ++S.zTop }; }
function placeFloat(id) {
  const el = $('#tool-' + id), f = S.floats[id] ||= defaultFloat();
  if (f.max) Object.assign(el.style, { left: '8px', top: '50px', width: innerWidth - 16 + 'px', height: innerHeight - 84 + 'px' });
  else Object.assign(el.style, { left: f.x + 'px', top: f.y + 'px', width: f.w + 'px', height: f.h + 'px' });
  el.style.zIndex = 10 + (f.z % 400);
}

/* ---------- Agent 面板 ---------- */
function applyAgent() {
  $('.app').classList.toggle('agent-off', !S.agentOpen);
  renderAgentRail(); renderLayoutCtl(); saveLayout();
}
function setAgent(open) {
  if (open === S.agentOpen) return;
  if (!open) { S.ideOpen = true; if (S.view === 'workflows') S.ideBeforeWf = false; }
  S.agentOpen = open;
  applyAgent(); layoutIde();
  if (open && S.view === 'thread') renderThread();
}
function setSidebar(open) { S.sidebarOpen = open; $('#sidebar').classList.toggle('collapsed', !open); saveLayout(); }
function toggleSidebar() {
  if (!S.agentOpen) { setSidebar(true); setAgent(true); return; }
  setSidebar(!S.sidebarOpen); renderLayoutCtl();
  if (S.view === 'workflows') requestAnimationFrame(drawEdges);
}
function renderAgentRail() {
  const r = $('#agentRail'); if (!r || S.agentOpen) return;
  const live = THREADS.filter(t => !t.archived && (t.status === 'running' || t.status === 'approval')).slice(0, 6);
  const unread = INBOX.filter(i => i.unread).length;
  const b = (act, icon, tip, extra = '', attrs = '') => `<button class="rail-btn ${extra}" data-act="${act}" ${attrs} data-tip="${tip}" data-tip-pos="right">${ic(icon)}</button>`;
  r.innerHTML = b('toggleAgent', 'panel-left-open', `展开 Agent 面板  ${fmtKey(keyOf('toggleAgent'))}`, 'primary')
    + '<span class="rail-sep"></span>'
    + b('railGo', 'square-pen', '新建线程', '', 'data-view="newthread"')
    + `<button class="rail-btn" data-act="railGo" data-view="automations" data-tip="自动化" data-tip-pos="right">${ic('calendar-clock')}${unread ? `<span class="sb-badge">${unread}</span>` : ''}</button>`
    + b('railGo', 'workflow', '工作流', '', 'data-view="workflows"')
    + b('railGo', 'puzzle', '技能与扩展', '', 'data-view="extensions"')
    + (live.length ? '<span class="rail-sep"></span>' : '')
    + live.map(t => { const p = PROJECTS.find(x => x.id === t.project); return `<button class="rail-btn thread" data-act="railThread" data-thread="${t.id}" data-tip="${esc(t.title)}\n${p.name} · ${t.status === 'approval' ? '等待批准' : '运行中'}" data-tip-pos="right">${projTile(p, 'xs')}<span class="rail-st ${t.status}"></span></button>`; }).join('')
    + '<span class="sp"></span>'
    + b('openSettings', 'settings', '设置', '', 'data-sec="general"');
  icons();
}

/* ---------- 标题栏布局按钮 / 布局预设 ---------- */
function renderLayoutCtl() {
  const set = (id, on, tip) => { const el = $('#' + id); if (!el) return; el.classList.toggle('on', on); if (tip) el.dataset.tip = tip; };
  set('lcSidebar', S.agentOpen && S.sidebarOpen, '线程侧栏');
  set('lcAgent', S.agentOpen, `Agent 面板  ${fmtKey(keyOf('toggleAgent'))}`);
  set('lcBottom', S.ideOpen && !!S.active.bottom, '底部工具窗口');
  set('lcIde', S.ideOpen, 'IDE 面板');
}
const PRESETS = {
  agent: { label: 'Agent 优先', icon: 'bot-message-square', hint: '对话 + 右侧 IDE', apply() { S.agentOpen = true; S.ideOpen = true; setSidebar(true); ideWidth(null); S.max = null; } },
  balanced: { label: '均衡', icon: 'columns-2', hint: '对话与 IDE 各一半', apply() { S.agentOpen = true; S.ideOpen = true; setSidebar(false); ideWidth(Math.round(($('.body').clientWidth - 42) / 2)); S.max = null; } },
  ide: { label: 'IDE 优先', icon: 'panel-left-close', hint: '收起 Agent', apply() { S.agentOpen = false; S.ideOpen = true; S.max = null; } },
  debug: { label: '调试', icon: 'bug', hint: '编辑器 + 底部调试', apply() { S.agentOpen = false; S.ideOpen = true; S.max = null; if (!['bottom', 'side'].includes(S.dock.debug)) S.dock.debug = 'bottom'; S.active.main = null; S.active[S.dock.debug] = 'debug'; S.tool = 'debug'; painted.delete('debug'); } },
  chat: { label: '专注对话', icon: 'message-square', hint: '隐藏 IDE', apply() { S.agentOpen = true; S.ideOpen = false; setSidebar(true); } },
};
function ideWidth(px) { $('#ide').style.width = px ? px + 'px' : ''; saveLayout(); }
function applyPreset(k) {
  const p = PRESETS[k]; if (!p) return;
  if (S.view === 'workflows' && k !== 'chat') setView('thread');
  p.apply(); S.hidden = null;
  applyAgent(); layoutIde();
  toast(`已切换到「${p.label}」布局`, 'ok', p.icon);
}
function resetLayout() {
  S.dock = { ...DEFAULT_DOCK }; S.sizes = { ...DEFAULT_SIZES }; S.dbgLayout = { ...DEFAULT_DBG };
  S.active = { main: null, bottom: null, side: null }; S.floats = {}; S.max = null; S.hidden = null;
  S.agentOpen = true; S.ideOpen = true; setSidebar(innerWidth >= 1100); ideWidth(null);
  painted.clear(); applyAgent(); layoutIde(); rerenderSettings();
  toast('已恢复默认布局', 'ok', 'rotate-ccw');
}
function resetTool(id) {
  Object.keys(S.sizes).forEach(k => k.startsWith(id + '.') && delete S.sizes[k]);
  if (id === 'debug') S.dbgLayout = { ...DEFAULT_DBG };
  if (id !== 'editor' && S.dock[id] !== DEFAULT_DOCK[id]) moveTool(id, DEFAULT_DOCK[id], null, true);
  delete S.floats[id];
  setTool(id, true);
  toast(`已恢复「${esc(toolLabel(id))}」的默认布局`, 'ok', 'rotate-ccw');
}
function layoutMenu(anchor) {
  openMenu(anchor, [
    { header: '布局预设' },
    ...Object.entries(PRESETS).map(([k, p]) => ({ icon: p.icon, label: p.label, hint: p.hint, run: () => applyPreset(k) })),
    { sep: true },
    { header: '显示' },
    { icon: 'panel-left', label: '线程侧栏', checked: S.agentOpen && S.sidebarOpen, run: () => toggleSidebar() },
    { icon: 'bot-message-square', label: 'Agent 面板', kbd: keyOf('toggleAgent'), checked: S.agentOpen, run: () => setAgent(!S.agentOpen) },
    { icon: 'panel-bottom', label: '底部工具窗口', checked: S.ideOpen && !!S.active.bottom, run: () => toggleBottom() },
    { icon: 'panel-right', label: 'IDE 面板', checked: S.ideOpen, run: () => setIde(!S.ideOpen) },
    { sep: true },
    { icon: 'rotate-ccw', label: '恢复默认布局', run: () => resetLayout() },
    { icon: 'settings-2', label: '布局设置…', run: () => openSettings('layout') },
  ], { align: 'right', width: 280 });
}

/* ---------- 工具窗口标题栏按钮与菜单 ---------- */
function twCtlHTML(id) {
  const maxed = dockOf(id) === 'float' ? !!S.floats[id]?.max : S.max === id;
  return `<span class="tw-ctl"><button class="icon-btn sm" data-act="twMenu" data-tool="${id}" data-tip="选项 · 移动到…">${ic('ellipsis-vertical')}</button><button class="icon-btn sm" data-act="twMax" data-tool="${id}" data-tip="${maxed ? '还原' : '最大化'}  ${fmtKey(keyOf('maxTool'))}">${ic(maxed ? 'minimize-2' : 'maximize-2')}</button><button class="icon-btn sm" data-act="twHide" data-tool="${id}" data-tip="隐藏  ${fmtKey(keyOf('hideActive'))}">${ic('minus')}</button></span>`;
}
function dbgLayoutItems() {
  const L = S.dbgLayout, nextSrc = { auto: 'show', show: 'hide', hide: 'auto' }[L.src];
  return [
    { icon: 'wand-sparkles', label: '自动排列（按面板宽度）', checked: L.orient === 'auto', run: () => setDbg({ orient: 'auto' }) },
    { icon: 'columns-2', label: '帧 | 变量 左右排列', checked: L.orient === 'h', run: () => setDbg({ orient: 'h' }) },
    { icon: 'rows-2', label: '帧 / 变量 上下排列', checked: L.orient === 'v', run: () => setDbg({ orient: 'v' }) },
    { sep: true },
    { icon: 'layers', label: '显示帧', checked: L.frames, run: () => setDbg({ frames: !L.frames }) },
    { icon: 'eye', label: '监视单独一栏', checked: L.watchPane, run: () => setDbg({ watchPane: !L.watchPane }) },
    { icon: 'square-terminal', label: '控制台单独一栏', checked: L.consolePane, run: () => setDbg({ consolePane: !L.consolePane }) },
    { icon: 'file-code', label: `源码预览：${SRC_LABEL[L.src]}`, hint: `点击切换为「${SRC_LABEL[nextSrc]}」`, run: () => setDbg({ src: nextSrc }) },
  ];
}
function setDbg(patch) { Object.assign(S.dbgLayout, patch); refreshTool('debug'); rerenderSettings(); saveLayout(); }
function twMenu(anchor, id) {
  id = id || S.tool || 'editor';
  const d = dockOf(id), maxed = d === 'float' ? !!S.floats[id]?.max : S.max === id, items = [];
  if (id !== 'editor') items.push({ header: '移动到' }, ...Object.entries(DOCKS).map(([k, [l, i]]) => ({ icon: i, label: k === 'main' ? '主区域（替换编辑器）' : l, checked: d === k, run: () => d !== k && moveTool(id, k) })), { sep: true });
  items.push({ icon: maxed ? 'minimize-2' : 'maximize-2', label: maxed ? '还原' : '最大化', kbd: keyOf('maxTool'), run: () => toggleMax(id) });
  items.push({ icon: 'minus', label: '隐藏', kbd: keyOf('hideActive'), run: () => hideTool(id) });
  if (id === 'editor') items.push({ icon: 'panel-left', label: S.treeOpen ? '隐藏文件树' : '显示文件树', run: () => ACT.toggleTree() });
  if (id === 'debug') items.push({ sep: true }, { header: '调试面板布局' }, ...dbgLayoutItems());
  items.push({ sep: true }, { icon: 'rotate-ccw', label: '恢复此窗口的默认布局', run: () => resetTool(id) });
  openMenu(anchor, items, { align: 'right', width: 270, title: anchor ? '' : toolLabel(id) });
}

/* ---------- 右侧工具条（按停靠位置分组，图标可拖动） ---------- */
function renderStripe() {
  const badge = { changes: DIFFS.length, debug: S.debug ? '●' : '' };
  const btn = t => {
    const k = keyOf('tw.' + t.id), d = dockOf(t.id);
    const tip = `${t.label} · ${t.id === 'editor' ? '主区域' : DOCKS[d][0]}${k ? '  ' + fmtKey(k) : ''}${t.id !== 'editor' ? '\n拖动图标或标题栏可移动位置' : ''}`;
    return `<button class="stripe-btn ${isShown(t.id) ? 'active' : ''} ${t.id === 'debug' && S.debug ? 'live' : ''}" data-act="tool" data-tool="${t.id}" data-tip="${tip}" data-tip-pos="left">${ic(t.icon)}${badge[t.id] ? `<span class="sb-badge">${badge[t.id]}</span>` : ''}${d === 'float' ? '<span class="sb-float"></span>' : ''}</button>`;
  };
  const grp = f => TOOLS.filter(t => f(dockOf(t.id))).map(btn).join('');
  const side = grp(d => d === 'side' || d === 'float');
  $('#stripe').innerHTML = `<div class="stripe-grp" data-grp="main">${grp(d => d === 'main')}</div>`
    + (side ? `<span class="stripe-sep"></span><div class="stripe-grp" data-grp="side">${side}</div>` : '')
    + '<span class="sp"></span>'
    + `<div class="stripe-grp" data-grp="bottom">${grp(d => d === 'bottom')}</div>`
    + `<span class="stripe-sep"></span><button class="stripe-btn" data-act="view" data-view="extensions" data-tip="扩展（VS Code 插件）" data-tip-pos="left">${ic('blocks')}</button><button class="stripe-btn" data-act="openCheat" data-tip="快捷键速查  ?" data-tip-pos="left">${ic('keyboard')}</button>`;
  icons();
}

/* ---------- 可拖动分隔条 ---------- */
const rsHTML = (key, axis, side = 'prev', min = 80, max = 4000) => `<div class="rs ${axis}" data-rs="${key}" data-side="${side}" data-min="${min}" data-max="${max}"></div>`;
function setPaneSize(t, prop, v) {
  if (v == null) { t.style[prop] = ''; t.style.flex = ''; t.style[prop === 'width' ? 'maxWidth' : 'maxHeight'] = ''; return; }
  // 可收缩 + 上限留给相邻面板（宽 140 / 高 72），窗口变小时不会把另一侧挤成 0 或盖住它
  t.style[prop] = v + 'px'; t.style.flex = '0 1 auto';
  t.style[prop === 'width' ? 'maxWidth' : 'maxHeight'] = `calc(100% - ${prop === 'width' ? 140 : 72}px)`;
}
function rsTarget(h) { return h.dataset.side === 'next' ? h.nextElementSibling : h.previousElementSibling; }
function applyRs(root) {
  $$('.rs[data-rs]', root).forEach(h => {
    if (h.classList.contains('dock-rs')) return;
    const v = S.sizes[h.dataset.rs], t = rsTarget(h);
    if (t && v != null) setPaneSize(t, h.classList.contains('v') ? 'width' : 'height', v);
  });
}
function initRs() {
  document.addEventListener('mousedown', e => {
    const h = e.target.closest('.rs'); if (!h || e.button !== 0) return;
    e.preventDefault(); e.stopPropagation();
    const vert = h.classList.contains('v'), next = h.dataset.side === 'next', t = rsTarget(h); if (!t) return;
    const prop = vert ? 'width' : 'height', start = t.getBoundingClientRect()[prop], s0 = vert ? e.clientX : e.clientY;
    const room = h.parentElement.getBoundingClientRect()[prop];
    const min = +h.dataset.min || 60, max = Math.max(min, Math.min(+h.dataset.max || 4000, room - (h.classList.contains('dock-rs') ? (vert ? 300 : 130) : 90)));
    document.body.classList.add(vert ? 'resizing' : 'resizing-v'); h.classList.add('drag');
    const mv = ev => {
      const d = (vert ? ev.clientX : ev.clientY) - s0;
      const v = Math.round(Math.max(min, Math.min(max, start + (next ? -d : d))));
      setPaneSize(t, prop, v); S.sizes[h.dataset.rs] = v;
      if (S.view === 'workflows') drawEdges();
    };
    const up = () => { removeEventListener('mousemove', mv); removeEventListener('mouseup', up); document.body.classList.remove('resizing', 'resizing-v'); h.classList.remove('drag'); saveLayout(); };
    addEventListener('mousemove', mv); addEventListener('mouseup', up);
  }, true);
  document.addEventListener('dblclick', e => {
    const h = e.target.closest('.rs'); if (!h) return;
    const k = h.dataset.rs, t = rsTarget(h);
    if (DEFAULT_SIZES[k] != null) { S.sizes[k] = DEFAULT_SIZES[k]; layoutIde(); }
    else { delete S.sizes[k]; if (t) setPaneSize(t, h.classList.contains('v') ? 'width' : 'height', null); saveLayout(); }
  });
}
function initSplitter() {
  const sp = $('#splitter');
  sp.addEventListener('mousedown', e => {
    e.preventDefault();
    const sx = e.clientX, sw = $('#ide').offsetWidth;
    document.body.classList.add('resizing');
    const mv = ev => { const w = Math.min(Math.max(sw - (ev.clientX - sx), 340), innerWidth - 560); ideWidth(w); if (S.view === 'workflows') drawEdges(); };
    const up = () => { removeEventListener('mousemove', mv); removeEventListener('mouseup', up); document.body.classList.remove('resizing'); saveLayout(); };
    addEventListener('mousemove', mv); addEventListener('mouseup', up);
  });
  sp.addEventListener('dblclick', () => ideWidth(null));
}

/* ---------- 拖动停靠（标题栏 / 工具条图标 → 停靠指示器） ---------- */
function initDockDrag() {
  document.addEventListener('mousedown', e => {
    if (e.button !== 0) return;
    const head = e.target.closest('.tool > .tw-head'), sbtn = e.target.closest('.stripe-btn[data-tool]');
    let id, src;
    if (head && !e.target.closest('button, input, select, textarea, a, [data-act], .term-tabs')) { id = head.parentElement.dataset.tool; src = 'head'; }
    else if (sbtn) { id = sbtn.dataset.tool; src = 'stripe'; }
    else return;
    if (id === 'editor') return;
    if (src === 'head') e.preventDefault();
    const sx = e.clientX, sy = e.clientY; let drag = null;
    const mv = ev => {
      if (!drag) { if (Math.hypot(ev.clientX - sx, ev.clientY - sy) < 6) return; drag = beginDockDrag(id, src, sx, sy); }
      updateDockDrag(drag, ev);
    };
    const up = ev => {
      removeEventListener('mousemove', mv, true); removeEventListener('mouseup', up, true);
      if (!drag) return;
      const eat = x => { x.stopPropagation(); x.preventDefault(); };
      addEventListener('click', eat, true); setTimeout(() => removeEventListener('click', eat, true), 0);
      endDockDrag(drag, ev);
    };
    addEventListener('mousemove', mv, true); addEventListener('mouseup', up, true);
  });
}
function beginDockDrag(id, src, sx, sy) {
  closeMenu();
  const floating = S.dock[id] === 'float', t = TOOLS.find(x => x.id === id);
  if (!S.ideOpen) setIde(true);
  document.body.classList.add('dragging-tool');
  const g = $('#dockGuide');
  const cur = dockOf(id);
  g.innerHTML = `<div class="dg-preview"></div><div class="dg-hint">${ic('move')}拖到图标上停靠${src === 'head' ? ' · 松开到其他位置变为浮动窗口' : ''}</div>`
    + [['main', '主区域', 'panel-top', 'left:50%;top:42%'], ['bottom', '底部', 'panel-bottom', 'left:50%;top:calc(100% - 52px)'], ['side', '右侧', 'panel-right', 'left:calc(100% - 52px);top:50%']]
      .map(([k, l, i, pos]) => `<div class="dg-pad ${cur === k ? 'cur' : ''}" data-dock="${k}" style="${pos}">${ic(i)}<span>${l}</span></div>`).join('');
  g.classList.add('show'); icons();
  const drag = { id, src, floating, target: null };
  if (floating && src === 'head') { const f = S.floats[id]; f.max = false; drag.off = { x: sx - f.x, y: sy - f.y }; $('#tool-' + id).classList.add('dragging'); }
  else { drag.ghost = frag(`<div class="dock-ghost">${ic(t.icon)}<span>${t.label}</span></div>`); document.body.append(drag.ghost); icons(); }
  return drag;
}
function dockPreviewRect(k) {
  const ide = $('#ide').getBoundingClientRect(), col = $('.ide-col').getBoundingClientRect();
  const r = k === 'main' ? (S.active.bottom ? $('#dock-main').getBoundingClientRect() : col)
    : k === 'bottom' ? (S.active.bottom ? $('#dock-bottom').getBoundingClientRect() : { left: col.left, right: col.right, top: col.bottom - Math.min(S.sizes['dock.bottom'], col.height * .45), bottom: col.bottom })
    : (S.active.side ? $('#dock-side').getBoundingClientRect() : { left: ide.right - Math.min(S.sizes['dock.side'], ide.width * .45), right: ide.right, top: ide.top, bottom: ide.bottom });
  return { left: r.left - ide.left + 4, top: r.top - ide.top + 4, width: r.right - r.left - 8, height: r.bottom - r.top - 8 };
}
function updateDockDrag(drag, ev) {
  const x = ev.clientX, y = ev.clientY;
  if (drag.ghost) Object.assign(drag.ghost.style, { left: x + 14 + 'px', top: y + 10 + 'px' });
  if (drag.off) { const f = S.floats[drag.id]; f.x = x - drag.off.x; f.y = Math.max(44, y - drag.off.y); placeFloat(drag.id); }
  let hit = null;
  $$('#dockGuide .dg-pad').forEach(p => { const r = p.getBoundingClientRect(); const on = x >= r.left - 6 && x <= r.right + 6 && y >= r.top - 6 && y <= r.bottom + 6; p.classList.toggle('hot', on); if (on) hit = p.dataset.dock; });
  drag.target = hit;
  const pv = $('#dockGuide .dg-preview');
  pv.classList.toggle('show', !!hit);
  if (hit) { const r = dockPreviewRect(hit); Object.assign(pv.style, { left: r.left + 'px', top: r.top + 'px', width: r.width + 'px', height: r.height + 'px' }); }
}
function endDockDrag(drag, ev) {
  document.body.classList.remove('dragging-tool');
  $('#dockGuide').classList.remove('show');
  drag.ghost?.remove();
  $('#tool-' + drag.id).classList.remove('dragging');
  const { id, target } = drag;
  if (target) { if (target !== S.dock[id]) moveTool(id, target); else setTool(id, true); return; }
  if (drag.floating) { layoutIde(); return; }
  if (drag.src === 'head') moveTool(id, 'float', { x: ev.clientX - 140, y: ev.clientY - 18 });
}

/* ---------- 保存 / 恢复（localStorage；桌面版对应 .omni/workspace.json） ---------- */
const LAYOUT_KEY = 'omni.layout.v1';
let saveTimer = 0, restoring = false;
function saveLayout() {
  if (restoring) return;
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    const data = {
      v: 1, agentOpen: S.agentOpen, sidebarOpen: S.sidebarOpen,
      // 工作流画布会临时隐藏 IDE，保存的是离开画布后要恢复的状态
      ideOpen: S.ideOpen || (S.view === 'workflows' && !!S.ideBeforeWf),
      ideW: $('#ide').style.width || '', dock: S.dock, sizes: S.sizes, dbgLayout: S.dbgLayout,
      active: S.active, max: S.max, lastBottom: S.lastBottom, hidden: S.hidden, floats: S.floats,
      theme: S.themePref || document.documentElement.dataset.theme, diffMode: S.diffMode,
    };
    try { localStorage.setItem(LAYOUT_KEY, JSON.stringify(data)); } catch (e) { /* 隐私模式等无法写入时忽略 */ }
  }, 200);
}
function cleanActive(a) {
  const out = { main: null, bottom: null, side: null };
  ['main', 'bottom', 'side'].forEach(k => { const id = a?.[k]; if (id && S.dock[id] === k) out[k] = id; });
  return out;
}
function restoreLayout() {
  let d = null;
  try { d = JSON.parse(localStorage.getItem(LAYOUT_KEY) || 'null'); } catch (e) { d = null; }
  if (!d || d.v !== 1) return false;
  restoring = true;
  try {
    const ids = TOOLS.map(t => t.id).filter(id => id !== 'editor');
    ids.forEach(id => { if (DOCKS[d.dock?.[id]]) S.dock[id] = d.dock[id]; });
    Object.entries(d.sizes || {}).forEach(([k, v]) => { if (typeof v === 'number' && v > 0) S.sizes[k] = v; });
    Object.keys(DEFAULT_DBG).forEach(k => { if (typeof d.dbgLayout?.[k] === typeof DEFAULT_DBG[k]) S.dbgLayout[k] = d.dbgLayout[k]; });
    S.active = cleanActive(d.active);
    Object.entries(d.floats || {}).forEach(([id, f]) => {
      if (!ids.includes(id) || !['x', 'y', 'w', 'h'].every(k => typeof f?.[k] === 'number')) return;
      S.floats[id] = { x: Math.max(8, Math.min(f.x, innerWidth - 200)), y: Math.max(46, Math.min(f.y, innerHeight - 80)), w: f.w, h: f.h, open: !!f.open && S.dock[id] === 'float', max: !!f.max, z: ++S.zTop };
    });
    S.max = [...ids, 'editor'].includes(d.max) ? d.max : null;
    S.lastBottom = ids.includes(d.lastBottom) ? d.lastBottom : null;
    S.hidden = d.hidden?.active ? { ...d.hidden, active: cleanActive(d.hidden.active), floats: (d.hidden.floats || []).filter(id => ids.includes(id)) } : null;
    S.agentOpen = d.agentOpen !== false;
    S.ideOpen = d.ideOpen !== false || !S.agentOpen;
    setSidebar(d.sidebarOpen !== false);
    const w = parseInt(d.ideW, 10);
    if (w > 0) $('#ide').style.width = Math.max(340, Math.min(w, innerWidth - 560)) + 'px';
    if (['dark', 'light', 'system'].includes(d.theme)) setTheme(d.theme);
    if (['unified', 'split'].includes(d.diffMode)) S.diffMode = d.diffMode;
  } finally { restoring = false; }
  return true;
}

/* ---------- 初始化 ---------- */
function initLayout() {
  initSplitter(); initRs(); initDockDrag();
  // 焦点：点击工具窗口时记为当前工具窗口；浮动窗口置顶
  document.addEventListener('mousedown', e => {
    const t = e.target.closest('.tool'); if (!t) return;
    const id = t.dataset.tool;
    if (S.tool !== id) { S.lastTool = S.tool; S.tool = id; $$('.tool').forEach(x => x.classList.toggle('focused', x === t)); }
    if (t.classList.contains('floating')) { const f = S.floats[id]; if (f) { f.z = ++S.zTop; t.style.zIndex = 10 + (f.z % 400); } }
  });
  // 浮动窗口尺寸、调试面板自动排列
  const ro = new ResizeObserver(entries => entries.forEach(en => {
    const el = en.target, id = el.dataset.tool;
    if (el.classList.contains('floating') && el.offsetWidth && S.floats[id] && !S.floats[id].max && !el.classList.contains('dragging')) { S.floats[id].w = el.offsetWidth; S.floats[id].h = el.offsetHeight; saveLayout(); }
    if (id === 'debug' && S.debug && S.dbgLayout.orient === 'auto' && isShown('debug') && el.offsetWidth && dbgOrient(el) !== S._dbgOrient) paintTool('debug');
    if (id === 'changes' && S.diffMode === 'split' && isShown('changes') && el.offsetWidth && (el.clientWidth < DIFF_SPLIT_MIN) !== !!S._diffNarrow) { const sc = el.querySelector('.diff-scroll')?.scrollTop || 0; paintTool('changes'); const n = el.querySelector('.diff-scroll'); if (n) n.scrollTop = sc; }
  }));
  $$('.tool').forEach(el => ro.observe(el));
  addEventListener('resize', () => Object.keys(S.floats).forEach(id => S.floats[id].open && placeFloat(id)));
}

Object.assign(ACT, {
  toggleAgent: () => setAgent(!S.agentOpen),
  toggleBottom: () => toggleBottom(),
  layoutMenu: el => layoutMenu(el),
  applyPreset: el => applyPreset(el.dataset.preset),
  resetLayout: () => resetLayout(),
  twMenu: el => twMenu(el, el.dataset.tool),
  twMax: el => toggleMax(el.dataset.tool),
  twHide: el => hideTool(el.dataset.tool),
  dbgLayoutMenu: el => openMenu(el, [{ header: '调试面板布局' }, ...dbgLayoutItems()], { align: 'right', width: 270 }),
  railGo: el => { setAgent(true); el.dataset.view === 'newthread' ? newThread() : setView(el.dataset.view); },
  railThread: el => { setAgent(true); openThread(el.dataset.thread); },
  setAgentOpen: el => { setAgent(el.dataset.v === '1'); rerenderSettings(); },
  dockSet: el => { moveTool(el.dataset.tool, el.dataset.dock, null, true); rerenderSettings(); },
});
Object.assign(CHG, {
  dbgOrient: el => setDbg({ orient: el.value }),
  dbgSrc: el => setDbg({ src: el.value }),
  dbgWatch: el => setDbg({ watchPane: el.checked }),
  dbgConsole: el => setDbg({ consolePane: el.checked }),
  sidebarChk: el => { if (!S.agentOpen) setAgent(true); setSidebar(el.checked); renderLayoutCtl(); },
});
