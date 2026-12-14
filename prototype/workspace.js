/* ================= 工作区：项目 + 工作目录（主工作树 / Worktree / 云端环境） =================
   · 右侧 IDE 一次显示一个工作区，默认跟随当前线程；可以锁定，或在新窗口中打开另一个工作区
   · 打开的标签、文件树、未提交的改动、运行 / 调试会话按工作区分别保存（lang.js · syncWorkspace），切走后进程在后台继续
   · 语言服务分三档：当前工作区常驻、最近用过的保持运行、其余休眠；同一项目的多个 Worktree 共用一份基础索引
   · 同一个工作区同一时间只允许一个线程写入；一个线程只有一个可写的主工作区，其他工作区以只读或可写方式附加
   · 并行尝试多个方案 → 子线程，每个子线程一个 Worktree，在父线程里对比后采用一个 */

const WS_KIND = { local: ['主工作树', 'laptop'], worktree: ['Worktree', 'git-fork'], cloud: ['云端', 'cloud'] };
const WS_LIVE = ['running', 'approval'];
const wsById = id => WORKSPACES.find(w => w.id === id);
const curWs = () => wsById(S.ws);
const wsMain = pid => WORKSPACES.find(w => w.project === pid && w.kind === 'local');
const wsOfThread = t => wsById(t.ws) || wsMain(t.project);
const wsProj = w => PROJECTS.find(p => p.id === w.project);
const wsShort = w => w.kind === 'local' ? '主工作树' : w.kind === 'cloud' ? `云端 ${w.name}` : w.name;
const wsFull = w => w ? `${esc(wsProj(w).name)} › ${esc(wsShort(w))}` : '';
const wsThreads = id => THREADS.filter(t => t.ws === id && !t.archived);
const wsWriters = (id, except) => wsThreads(id).filter(t => t.id !== except && !t.readonly && WS_LIVE.includes(t.status));
// 同一项目里与线程绑定的工作区（主工作区 + 同项目的附加工作区）：在它们之间切换，右侧不再跟随回主工作区
const wsRoots = t => t ? [wsOfThread(t), ...(t.attach || []).map(a => wsById(a.ws)).filter(w => w && w.project === t.project)].filter(Boolean) : [];
const wsOwns = (t, id) => wsRoots(t).some(w => w.id === id);
const attOf = (t, id) => (t?.attach || []).find(a => a.ws === id);

const WS_LAST = { 'order-service': 'order-service@omni-wt-refund' };   // 每个项目上次打开的工作区
const WS_MRU = ['order-service@omni-wt-refund'];                       // 最近使用顺序，决定语言服务的档位
const WS_SLEEP = new Set();
const WS_LAST_THREAD = {};                                            // 每个工作区上次打开的线程
const WS_RES = { keep: 2, budget: 3072 };
const LSP_MB = { go: 640, ts: 520, python: 380, java: 900, shell: 60 };

// Git 工具窗口、分支弹窗、设置用到的 Worktree 列表：由工作区派生
Object.defineProperty(GIT, 'worktrees', {
  get: () => WORKSPACES.filter(w => w.project === S.project && w.kind !== 'cloud')
    .map(w => ({ name: w.kind === 'local' ? '主工作树' : w.name, branch: w.branch, here: w.id === S.ws, main: w.kind === 'local', thread: wsThreads(w.id)[0]?.id, ws: w.id })),
});
function addWorktree(pid, name, branch) {
  const id = `${pid}@${name}`;
  if (!wsById(id)) WORKSPACES.push({ id, project: pid, kind: 'worktree', name, branch, path: `~/.omni/worktrees/${name}` });
  if (pid === 'order-service' && !GIT.local.includes(branch)) GIT.local.push(branch);
  return wsById(id);
}
function removeWs(id) {
  const i = WORKSPACES.findIndex(w => w.id === id); if (i >= 0) WORKSPACES.splice(i, 1);
  const j = WS_MRU.indexOf(id); if (j >= 0) WS_MRU.splice(j, 1);
  delete WS[id]; delete WS_DIFFS[id];
}

/* ---------- 每个工作区的未提交改动与文件内容（原型只模拟少数文件） ---------- */
const WS_DIFFS = {}, WS_FILES = {}, FILE_BASE = {};
(function wsInitData() {
  DIFFS.forEach(d => { d.by ||= 't1'; }); // omni-wt-refund 中的改动都来自线程 t1
  WS_DIFFS['order-service@main'] = [
    { file: 'internal/order/export.go', status: 'M', by: 't2', text: `@@ -3,6 +3,11 @@
 import "context"

-// Exporter 按页码分页导出订单。
+// Exporter 按游标分页导出订单。
 type Exporter interface {
-    Export(ctx context.Context, page, size int) ([]Order, error)
+    Export(ctx context.Context, cursor string, limit int) (Page, error)
 }
+
+type Page struct {
+    Items      []Order
+    NextCursor string
+}` },
    { file: 'api/orders.http', status: 'M', by: 't7', text: `@@ -28,3 +28,7 @@

 ### 支付网关健康检查（完整地址，不拼接请求前缀）
 GET {{paymentHost}}/healthz
+
+### 游标分页导出订单（cursor 取上一页响应的 nextCursor）
+GET /api/{{apiVersion}}/orders/export?limit=100&cursor={{nextCursor}}
+Authorization: Bearer {{token}}` },
  ];
  WS_FILES['order-service@main'] = { 'api/orders.http': FILES['api/orders.http'] + '\n\n### 游标分页导出订单（cursor 取上一页响应的 nextCursor）\nGET /api/{{apiVersion}}/orders/export?limit=100&cursor={{nextCursor}}\nAuthorization: Bearer {{token}}' };
  WS_DIFFS['order-service@omni-wt-grpc'] = [{ file: 'go.mod', status: 'M', by: 't3', text: `@@ -4,5 +4,5 @@

 require (
     github.com/go-chi/chi/v5 v5.1.0
-    google.golang.org/grpc v1.66.2
+    google.golang.org/grpc v1.67.1
 )` }];
  WS_FILES['order-service@omni-wt-grpc'] = { 'go.mod': FILES['go.mod'].replace(/\n\s*github\.com\/shopspring\/decimal v1\.4\.0/, '') };
  const added = (f, by) => { const t = FILES[f].split('\n'); return { file: f, status: 'A', by, text: `@@ -0,0 +1,${t.length} @@\n` + t.map(l => '+' + l).join('\n') }; };
  WS_DIFFS['admin-web@omni-wt-dialog'] = ['admin-web/src/features/refund/calc.ts', 'admin-web/src/features/refund/calc.test.ts'].filter(f => FILES[f]).map(f => added(f, 't5'));
})();
// 由 syncWorkspace 在切换时调用：保存旧工作区的改动和文件，换入新工作区的
function wsSwapData(oldId, newId) {
  WS_DIFFS[oldId] = DIFFS.slice();
  DIFFS.splice(0, DIFFS.length, ...(WS_DIFFS[newId] || []));
  for (const f of Object.keys(WS_FILES[oldId] || {})) { WS_FILES[oldId][f] = FILES[f]; FILES[f] = FILE_BASE[f]; }
  for (const f of Object.keys(WS_FILES[newId] || {})) { if (!(f in FILE_BASE)) FILE_BASE[f] = FILES[f]; FILES[f] = WS_FILES[newId][f]; }
}
const wsDiffs = id => id === S.ws ? DIFFS : (WS_DIFFS[id] || []);

/* ---------- 切换 ---------- */
function setWorkspace(id, opt = {}) {
  const w = wsById(id); if (!w || id === S.ws) return false;
  const cold = !WS_MRU.includes(id) || WS_SLEEP.has(id) || WS_MRU.indexOf(id) > WS_RES.keep;
  S.wsBack = S.ws;
  S.project = w.project; S.ws = id; S.expanded.add(w.project);
  WS_LAST[w.project] = id; WS_SLEEP.delete(id);
  WS_MRU.splice(0, WS_MRU.length, id, ...WS_MRU.filter(x => x !== id));
  syncWorkspace();
  curProject().branch = w.branch;
  S.chView.sel = null; S.chBy = '';
  if (cold && w.kind !== 'cloud') wsWarmUp(w);
  renderTitlebar(); renderStatusbar(); renderSidebar(); repaintVisible();
  if (S.view === 'thread') $('#threadHead').innerHTML = threadHeadHTML(curThread());
  if (!opt.quiet) wsToast(w);
  return true;
}
function wsToast(w) {
  $$('#toasts .ws-toast').forEach(x => x.remove());
  toast(`右侧已切换到 <b>${wsFull(w)}</b><span class="muted"> · ${esc(w.branch)}</span>${S.wsBack ? ' <button class="btn xs" data-act="wsBack">返回</button>' : ''}`, 'info', 'arrow-left-right');
  $('#toasts').lastElementChild?.classList.add('ws-toast');
}
// 休眠或第一次打开的工作区：先用缓存的索引，语言服务在后台启动
function wsWarmUp(w) {
  const l = projLang(w.project); if (!l || !l.lsp || l.lsp === '—') return;
  S.lspWarm = `${l.lsp} 启动中 · 跳转先用缓存的索引`;
  clearTimeout(S.lspWarmT); S.lspWarmT = setTimeout(() => { S.lspWarm = ''; renderStatusbar(); }, 1800);
}
// 打开线程时，右侧跟随到线程的工作区（锁定时不跟随）
function wsFollow(t) {
  if (t?.ws) WS_LAST_THREAD[t.ws] = t.id;
  if (!t?.ws || wsOwns(t, S.ws) || S.wsLock) return;
  setWorkspace(t.ws);
}
// 在标题栏或状态栏主动切换：左侧也换成这个工作区的线程，让两边保持一致
function wsOpen(id) {
  setWorkspace(id, { quiet: true });
  if (S.view === 'newthread') { renderNewThread(); return; } // 新建线程时只换项目和工作区
  const t = curThread();
  if (S.view === 'thread' && t && wsOwns(t, id)) return;
  const th = wsThreads(id).find(x => x.id === WS_LAST_THREAD[id]) || wsThreads(id).find(x => !x.parent) || wsThreads(id)[0];
  if (th) openThread(th.id); else { S.env = 'local'; S.ctx.nt = []; setView('newthread'); }
}
function wsNewWindow(id) {
  const w = wsById(id);
  window.open(`${location.pathname}#ws=${encodeURIComponent(id)}`, '_blank');
  toast(`已在新窗口中打开 <b>${wsFull(w)}</b>（新窗口锁定在这个工作区）`, 'ok', 'app-window');
}
function wsBoot() {
  const m = location.hash.match(/ws=([^&]+)/); if (!m) return;
  const id = decodeURIComponent(m[1]); if (!wsById(id)) return;
  wsOpen(id); S.wsLock = true; renderTitlebar();
  $$('#toasts .toast').forEach(x => x.remove());
}
function toggleLock() {
  S.wsLock = !S.wsLock; renderTitlebar();
  if (!S.wsLock) wsFollow(curThread());
  if (S.view === 'thread') $('#threadHead').innerHTML = threadHeadHTML(curThread());
  icons();
  toast(S.wsLock ? `右侧已锁定在 <b>${wsFull(curWs())}</b>：切换线程时不再跟随` : '已解除锁定：右侧跟随当前线程的工作区', 'info', S.wsLock ? 'lock' : 'lock-open');
}

/* ---------- 标题栏：项目与工作区切换 ---------- */
function wsRow(w, grp) {
  const ths = wsThreads(w.id), p = wsProj(w);
  const st = ths.some(t => t.status === 'approval') ? 'approval' : ths.some(t => t.status === 'running') ? 'running' : '';
  const after = `${ths.length ? `<span class="ws-ths">${st ? STATUS_DOT[st] : ''}${ths.length} 个线程</span>` : ''}${w.id === S.ws ? '<span class="mi-badge">右侧</span>' : ''}`;
  return {
    icon: WS_KIND[w.kind][1], label: esc(wsShort(w)) + after, after, grp, indent: 1, checked: w.id === S.ws,
    text: `${p.name} ${wsShort(w)} ${w.branch} ${ths.map(t => t.title).join(' ')}`,
    hint: `${ic('git-branch')}${esc(w.branch)}`, run: () => wsOpen(w.id),
  };
}
function wsMenu(anchor) {
  const collapsed = new Set(PROJECTS.map(p => p.id).filter(id => id !== S.project));
  openMenu(anchor, () => [
    { header: '项目与工作区' },
    ...PROJECTS.flatMap(p => {
      const list = WORKSPACES.filter(w => w.project === p.id);
      const live = THREADS.filter(t => t.project === p.id && !t.archived && WS_LIVE.includes(t.status)).length;
      return [{ group: p.id, label: `${projTile(p, 'sm')}<span>${esc(p.name)}</span>`, text: p.name, hint: `${live ? '<span class="st st-run"></span>' : ''}<span class="bm-cnt">${list.length}</span>` }, ...list.map(w => wsRow(w, p.id))];
    }),
    { sep: true },
    { icon: S.wsLock ? 'lock-open' : 'lock', label: S.wsLock ? '解除锁定' : '锁定右侧的工作区', hint: '切换线程时右侧不跟随', run: () => toggleLock() },
    { icon: 'app-window', label: '在新窗口中打开当前工作区', run: () => wsNewWindow(S.ws) },
    { icon: 'git-fork', label: '新建 Worktree…', run: () => newWorktreeDialog(curProject().branch) },
    { sep: true },
    { icon: 'folder-open', label: '打开…', run: () => toast('打开本地文件夹（原型）', 'info', 'folder-open') },
    { icon: 'git-fork', label: '从 Git 克隆…', run: () => cloneDialog() },
    { icon: 'folder-plus', label: '新建项目…', run: () => toast('新建项目向导（原型）', 'info', 'folder-plus') },
  ], { search: '搜索项目、工作区、分支和线程', width: 440, cls: 'ws-menu', groups: collapsed });
}

/* ---------- 状态栏：后台进程、工作区与语言服务 ---------- */
function wsBgHTML() {
  return Object.entries(WS).filter(([k, v]) => k !== S.ws && v.bg && wsById(k)).map(([k, v]) =>
    `<button class="sb-i dbg" data-act="wsSwitch" data-ws="${k}" data-tip="进程在后台继续运行，点击切换回去">${ic(v.bg.debug ? 'bug' : 'play')}后台：${wsFull(wsById(k))} · ${v.bg.debug ? '调试中' : '运行中'}</button>`).join('');
}
function wsStatusHTML() {
  const n = WS_MRU.length;
  return `${S.lspWarm ? `<span class="sb-i"><span class="spinner xs"></span>${esc(S.lspWarm)}</span>` : ''}<button class="sb-i" data-act="wsResources" data-tip="已打开的工作区与语言服务">${ic('layers')}${n} 个工作区</button>`;
}
const wsTier = id => WS_SLEEP.has(id) ? 'cold' : WS_MRU.indexOf(id) === 0 ? 'hot' : WS_MRU.indexOf(id) > 0 && WS_MRU.indexOf(id) <= WS_RES.keep ? 'warm' : 'cold';
function wsMem() { // 同一项目的第二个及以后的工作区共用基础索引和 gopls 的缓存，只多占一部分
  const seen = new Set(), out = {};
  WS_MRU.filter(id => wsTier(id) !== 'cold').forEach(id => {
    const w = wsById(id); if (!w || w.kind === 'cloud') return;
    const l = projLang(w.project), base = LSP_MB[l?.id] || 400;
    out[id] = seen.has(w.project) ? Math.round(base * 0.3) : base; seen.add(w.project);
  });
  return out;
}
function wsResourcesMenu(anchor) {
  openMenu(anchor, () => {
    const mem = wsMem(), total = Object.values(mem).reduce((a, b) => a + b, 0);
    const ids = [...WS_MRU, ...WORKSPACES.filter(w => !WS_MRU.includes(w.id) && wsWriters(w.id).length).map(w => w.id)];
    const shared = PROJECTS.map(p => [p, ids.filter(id => wsById(id)?.project === p.id && wsById(id).kind !== 'cloud').length]).filter(([, c]) => c > 1);
    return [
      { header: '工作区与语言服务' },
      ...ids.map(id => {
        const w = wsById(id); if (!w) return null;
        const tier = WS_MRU.includes(id) ? wsTier(id) : 'cold', l = projLang(w.project), agent = wsWriters(id).length;
        const badge = { hot: '<span class="mi-badge">当前</span>', warm: '<span class="mi-badge wsr-warm">保持运行</span>', cold: '<span class="mi-badge wsr-cold">休眠</span>' }[tier];
        return {
          icon: { hot: 'circle-dot', warm: 'circle', cold: 'moon' }[tier], label: wsFull(w) + badge + (agent ? '<span class="mi-badge wt">后台 Agent</span>' : ''),
          hint: w.kind === 'cloud' ? '云端运行' : tier === 'cold' ? '语言服务已停止 · 只用缓存的索引' : `${esc(l?.lsp || '语言服务')} · ${mem[id] || 0} MB${mem[id] && mem[id] < (LSP_MB[l?.id] || 400) ? '（共享缓存）' : ''}`,
          sub: [
            id !== S.ws && { icon: 'arrow-left-right', label: '切换到这个工作区', run: () => wsOpen(id) },
            { icon: 'app-window', label: '在新窗口中打开', run: () => wsNewWindow(id) },
            tier === 'warm' && { icon: 'moon', label: '让语言服务休眠', run: () => { WS_SLEEP.add(id); renderStatusbar(); toast(`已停止 ${esc(l?.lsp || '语言服务')}（${wsFull(w)}），切换回来时自动启动`, 'info', 'moon'); } },
            id !== S.ws && WS_MRU.includes(id) && { icon: 'x', label: '关闭工作区', hint: WS[id]?.bg ? '会停止后台进程' : '', run: () => { WS_MRU.splice(WS_MRU.indexOf(id), 1); delete WS[id]; renderStatusbar(); toast(`已关闭 ${wsFull(w)}，标签和布局已保存`, 'info', 'x'); } },
          ], subWidth: 260,
        };
      }),
      { sep: true },
      ...shared.map(([p, c]) => ({ icon: 'database', label: `${esc(p.name)} 的 ${c} 个工作区共用一份基础索引`, hint: '各自只索引与 main 不同的文件', disabled: true })),
      { icon: 'memory-stick', label: `语言服务约 ${(total / 1024).toFixed(1)} GB / 预算 ${WS_RES.budget / 1024} GB`, hint: `保持运行：当前 + 最近 ${WS_RES.keep} 个`, disabled: true },
      { icon: 'settings-2', label: '工作区与语言服务设置…', run: () => openSettings('advanced') },
    ];
  }, { width: 460, cls: 'wsr-menu' });
}

/* ---------- 写入保护：同一个工作区同一时间只允许一个线程写入 ---------- */
function wsGuard(id, selfId, go) {
  const busy = wsWriters(id, selfId); if (!busy.length) { go('go'); return; }
  const w = wsById(id);
  const opt = (v, title, desc) => `<label class="co-opt"><input type="radio" name="wgMode" value="${v}" ${v === 'wt' ? 'checked' : ''}><div><b>${title}</b><span class="muted sm">${desc}</span></div></label>`;
  openDialog({
    title: '这个工作区正在被其他线程修改', icon: 'git-fork', width: 520,
    body: `${busy.map(t => `<div class="note warn">${ic('triangle-alert')}<span>线程「${esc(t.title)}」正在 <b>${wsFull(w)}</b> 中${t.status === 'approval' ? '等待批准' : '运行'}。两个线程同时修改同一个工作区，容易互相覆盖改动、打乱测试结果。</span></div>`).join('')}
      <div class="co-opts">
        ${opt('wt', '在新 Worktree 中运行（推荐）', `从 ${esc(w.branch)} 新建分支和 Worktree，与正在运行的线程互不影响`)}
        ${opt('queue', '排队', '等上面的线程完成或停止后自动开始')}
        ${opt('ro', '只读运行', '这一轮只能读文件、搜索和运行只读命令，不修改文件')}
      </div>`,
    actions: [{ label: '取消', ghost: true }, { label: '继续', primary: true, run: ov => { go(ov.querySelector('input[name=wgMode]:checked').value); } }],
  });
}
function wsNewWt(t) { // 为线程新建 Worktree（分支基于线程当前的分支）
  const short = String(Date.now()).slice(-5);
  return addWorktree(t.project, `omni-wt-${short}`, `omni/${short}`);
}
function wsMoveToNewWt(t) {
  const w = wsNewWt(t);
  t.ws = w.id; t.env = 'worktree'; t.branch = w.branch;
  renderSidebar(); if (S.thread === t.id) wsFollow(t); rerenderIfShown(t);
  toast(`已为「${esc(t.title)}」创建 Worktree <code>${esc(w.name)}</code>，后续改动不再影响原来的工作区`, 'ok', 'git-fork');
}
function wsQueue(t, text, ctx) {
  (MSGS[t.id] ||= []).push({ role: 'user', text: text || '（见附带的上下文）', ctx: ctx.length ? ctx : null });
  t.status = 'queued'; t.time = '刚刚'; renderSidebar(); rerenderIfShown(t);
  const iv = setInterval(() => {
    if (t.archived || t.status !== 'queued') return clearInterval(iv);
    if (wsWriters(t.ws, t.id).length) return;
    clearInterval(iv); MSGS[t.id].pop(); sendMessage(text, ctx, null, t);
    toast(`「${esc(t.title)}」已开始运行（前一个线程已结束）`, 'info', 'play');
  }, 1000);
}
// 输入框发送：先检查目标工作区是否有其他线程在写
function wsSubmit(id, text, ctx, clear) {
  if (id === 'nt') {
    const target = S.env === 'local' ? (curWs()?.kind === 'cloud' ? wsMain(S.project).id : S.ws) : null;
    if (!target) { clear(); createThreadAndSend(text, ctx, 'go'); return; }
    wsGuard(target, null, mode => { clear(); createThreadAndSend(text, ctx, mode); });
    return;
  }
  const t = curThread();
  wsGuard(t.ws, t.id, mode => {
    clear();
    if (mode === 'wt') wsMoveToNewWt(t);
    if (mode === 'queue') { wsQueue(t, text, ctx); return; }
    if (mode === 'ro') { t.readonly = true; rerenderIfShown(t); }
    sendMessage(text, ctx).then(() => { if (t.readonly) { t.readonly = false; rerenderIfShown(t); } });
  });
}

/* ---------- 附加工作区：一个线程只有一个可写的主工作区，其他工作区以只读或可写方式附加 ---------- */
function wsAttachDialog(tid) {
  const t = THREADS.find(x => x.id === tid); if (!t) return;
  const cur = new Map((t.attach || []).map(a => [a.ws, a.mode]));
  const others = WORKSPACES.filter(w => w.id !== t.ws && w.kind !== 'cloud');
  const free = t.project === 'order-service' ? GIT.local.filter(b => !WORKSPACES.some(w => w.project === t.project && w.branch === b)) : [];
  const row = w => `<div class="att-row"><span class="att-name">${projTile(wsProj(w), 'xs')}<span>${wsFull(w)}</span><span class="muted sm mono">${esc(w.branch)}</span></span>
    <select class="inp sm" data-att="${w.id}"><option value="">不附加</option><option value="ro" ${cur.get(w.id) === 'ro' ? 'selected' : ''}>只读</option><option value="rw" ${cur.get(w.id) === 'rw' ? 'selected' : ''}>可写</option></select></div>`;
  openDialog({
    title: `附加工作区 · ${esc(t.title)}`, icon: 'link', width: 600,
    body: `<p class="muted sm">线程的主工作区是 <b>${wsFull(wsOfThread(t))}</b>。附加其他工作区后，Agent 可以读取（只读）或修改（可写）它们；同一项目的工作区在文件树顶部切换，其他项目作为额外的根目录显示。</p>
      <div class="att-list">${others.map(row).join('')}</div>
      ${free.length ? `<div class="att-new">${ic('git-branch-plus')}<span>从分支新建 Worktree 并附加</span><select class="inp sm" id="attBranch"><option value="">—</option>${free.map(b => `<option ${b.startsWith('release/') ? 'selected' : ''}>${esc(b)}</option>`).join('')}</select><select class="inp sm" id="attMode"><option value="rw">可写</option><option value="ro">只读</option></select></div>` : ''}
      <div class="note">${ic('shield-check')}<span>可写附加相当于授权 Agent 修改这个工作区，对话中的每条命令和编辑都会标出所在的工作区。Agent 也可以自己请求附加，由你批准。</span></div>`,
    actions: [{ label: '取消', ghost: true }, { label: '保存', primary: true, run: ov => {
      const list = [...ov.querySelectorAll('[data-att]')].filter(s => s.value).map(s => ({ ws: s.dataset.att, mode: s.value }));
      const nb = ov.querySelector('#attBranch')?.value;
      if (nb) list.push({ ws: addWorktree(t.project, `omni-wt-${slug(nb)}`, nb).id, mode: ov.querySelector('#attMode').value });
      t.attach = list;
      renderSidebar(); rerenderIfShown(t); repaintVisible();
      toast(list.length ? `已附加 ${list.length} 个工作区到「${esc(t.title)}」` : '已取消全部附加', 'ok', 'link');
    } }],
  });
}
function wsAttMenu(el) {
  const t = THREADS.find(x => x.id === el.dataset.thread), id = el.dataset.ws, a = attOf(t, id), w = wsById(id);
  if (!t || !a || !w) return;
  const same = w.project === t.project;
  openMenu(el, [
    { header: `${wsFull(w)} · ${a.mode === 'rw' ? '可写' : '只读'}` },
    same ? { icon: 'arrow-left-right', label: '在右侧切换到这个工作区', run: () => setWorkspace(id) }
      : { icon: 'folder-tree', label: '在文件树中展开', run: () => { (S.attOpen ||= new Set()).add(id); setTool('editor', true); paintTool?.('editor'); } },
    { icon: 'app-window', label: '在新窗口中打开', run: () => wsNewWindow(id) },
    { icon: a.mode === 'rw' ? 'eye' : 'pencil', label: a.mode === 'rw' ? '改为只读' : '改为可写', run: () => { a.mode = a.mode === 'rw' ? 'ro' : 'rw'; rerenderIfShown(t); repaintVisible(); } },
    { sep: true },
    { icon: 'unlink', label: '取消附加', danger: true, run: () => { t.attach = t.attach.filter(x => x !== a); if (S.ws === id) setWorkspace(t.ws); rerenderIfShown(t); repaintVisible(); } },
  ], { width: 300 });
}
// 文件树顶部：同一项目的多个工作区（主工作区 + 附加的）一次显示一个，在这里切换
function wsRootSwitchHTML() {
  const t = S.view === 'thread' ? curThread() : null, roots = wsRoots(t);
  if (roots.length < 2 || !wsOwns(t, S.ws)) return '';
  return `<div class="tr-wsseg">${roots.map((w, i) => { const a = attOf(t, w.id); return `<button class="${w.id === S.ws ? 'active' : ''}" data-act="wsRoot" data-ws="${w.id}" data-tip="${i ? (a.mode === 'rw' ? '附加 · 可写' : '附加 · 只读') : '线程的主工作区'} · ${esc(w.branch)}">${ic(i ? (a.mode === 'rw' ? 'pencil' : 'eye') : WS_KIND[w.kind][1])}${esc(wsShort(w))}<span class="tr-n">${wsDiffs(w.id).length}</span></button>`; }).join('')}</div>`;
}
// 其他项目的附加工作区：作为额外的根目录
function wsAttRootsHTML() {
  const t = S.view === 'thread' ? curThread() : null; if (!t || !wsOwns(t, S.ws)) return '';
  return (t.attach || []).map(a => {
    const w = wsById(a.ws); if (!w || w.project === S.project) return '';
    const p = wsProj(w), open = S.attOpen?.has(w.id);
    return `<div class="tr-row root att" data-act="attRoot" data-ws="${w.id}" data-tip="${esc(w.path)} · ${esc(w.branch)}">${ic(open ? 'chevron-down' : 'chevron-right', 'tr-chev')}${projTile(p, 'xs')}<b>${esc(p.name)}</b><span class="tr-ws ${a.mode}">${ic(a.mode === 'rw' ? 'pencil' : 'eye')}${esc(wsShort(w))} · ${a.mode === 'rw' ? '可写' : '只读'}</span></div>${open ? treeHTML(projTree(p.id), '', 1) : ''}`;
  }).join('');
}
// 文件属于哪个项目（其他项目的文件以「项目/」为前缀）
const fileProject = path => Object.keys(PROJECT_FILES).find(pid => path.startsWith(pid + '/')) || 'order-service';
function foreignFile(path) {
  const pid = fileProject(path); if (pid === S.project) return null;
  const t = curThread(), a = (t?.attach || []).find(x => wsById(x.ws)?.project === pid);
  return { pid, ws: a ? wsById(a.ws) : wsMain(pid), mode: a?.mode || 'ro' };
}

/* ---------- 并行尝试多个方案：每个方案一个子线程、一个 Worktree ---------- */
const PA_PRESET = {
  t1: ['shopspring/decimal 按实付比例分摊，Round(2) 四舍五入', '全部换算成分（int64）整数运算，最后一个商品兜底差额', '保持 float64，比较时使用容差（作为对照）', '按商品行先分摊优惠再求和'],
};
function attemptsDialog(tid) {
  const t = THREADS.find(x => x.id === tid); if (!t) return;
  const ideas = PA_PRESET[t.id] || ['', '', '', ''];
  const models = [[t.provider, t.model], ['codex', 'gpt-5-codex'], ['gemini', 'gemini-2.5-pro'], ['deepseek', 'deepseek-reasoner']];
  openDialog({
    title: '并行尝试多个方案', icon: 'split', width: 580,
    body: `<p class="muted sm">每个方案作为一个子线程，在独立的 Worktree 中运行，互不影响。全部完成后在「${esc(t.title)}」里对比测试结果和改动，采用其中一个；其余的自动归档，Worktree 回收后留给下一个线程复用。</p>
      <label class="fld"><span>方案数</span><select class="inp sm" id="paN" data-change="paN">${[2, 3, 4].map(n => `<option ${n === 3 ? 'selected' : ''}>${n}</option>`).join('')}</select></label>
      <div class="pa-specs">${'ABCD'.split('').map((L, i) => `<div class="pa-spec" data-i="${i}" ${i >= 3 ? 'hidden' : ''}><span class="pa-l">${L}</span><input class="inp sm" value="${esc(ideas[i])}" placeholder="方案 ${L} 的思路"><span class="muted sm pa-model">${pvDot(prov(models[i][0]), 'xs')}${esc(modelLabel(...models[i]))}</span></div>`).join('')}</div>
      <label class="chk"><input type="checkbox" id="paModels" checked data-change="paModels"> 每个方案使用不同的模型</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '开始', primary: true, run: ov => {
      const n = +ov.querySelector('#paN').value, diff = ov.querySelector('#paModels').checked;
      const specs = [...ov.querySelectorAll('.pa-spec')].slice(0, n).map((r, i) => ({ idea: r.querySelector('input').value.trim() || `方案 ${'ABCD'[i]}`, model: diff ? models[i] : models[0] }));
      startAttempts(t, specs);
    } }],
  });
}
Object.assign(CHG, {
  paN: el => document.querySelectorAll('.pa-spec').forEach(r => { r.hidden = +r.dataset.i >= +el.value; }),
  paModels: el => document.querySelectorAll('.pa-model').forEach((m, i) => { m.style.visibility = el.checked || !i ? '' : 'hidden'; }),
  chBy: el => { S.chBy = el.value; refreshTool('changes'); },
});
const PA_HUNK = {
  A: `@@ -24,4 +24,5 @@
-    ratio := o.PaidAmount / o.Subtotal
-    refund := math.Floor(total*ratio*100) / 100
+    ratio := o.PaidAmount.Div(o.Subtotal)
+    // 比例保留 16 位，最后四舍五入到分
+    refund := total.Mul(ratio).Round(2)`,
  B: `@@ -24,4 +24,7 @@
-    ratio := o.PaidAmount / o.Subtotal
-    refund := math.Floor(total*ratio*100) / 100
+    paid, sub := toCents(o.PaidAmount), toCents(o.Subtotal)
+    // 整数运算：先乘后除，余数四舍五入
+    cents := (toCents(total)*paid*2 + sub) / (sub * 2)
+    refund := float64(cents) / 100
+    // 多件商品时由最后一件兜底差额，保证总额等于实付`,
  C: `@@ -24,4 +24,4 @@
     ratio := o.PaidAmount / o.Subtotal
-    refund := math.Floor(total*ratio*100) / 100
+    refund := math.Floor(total*ratio*100+1e-9) / 100`,
  D: `@@ -20,6 +20,9 @@
-    for _, it := range items {
-        total += it.UnitPrice * float64(it.Qty)
-    }
+    for _, it := range items {
+        // 先按商品行分摊优惠
+        line := decimal.NewFromFloat(it.UnitPrice).Mul(decimal.NewFromInt(int64(it.Qty)))
+        total = total.Add(line.Mul(ratio).Round(2))
+    }`,
};
function startAttempts(t, specs) {
  const base = wsOfThread(t), stamp = String(Date.now()).slice(-4);
  const kids = specs.map((s, i) => {
    const L = 'ABCD'[i], l = L.toLowerCase();
    const w = addWorktree(t.project, `${base.kind === 'local' ? t.project : base.name}-${l}`, `${t.branch}-${l}`);
    const c = { id: `${t.id}-${l}${stamp}`, parent: t.id, letter: L, idea: s.idea, project: t.project, title: `方案 ${L} · ${s.idea.length > 16 ? s.idea.slice(0, 16) + '…' : s.idea}`, status: 'running', provider: s.model[0], model: s.model[1], env: 'worktree', ws: w.id, branch: w.branch, time: '刚刚' };
    THREADS.splice(THREADS.indexOf(t) + 1 + i, 0, c);
    MSGS[c.id] = [
      { role: 'origin', text: `由「${t.title}」并行尝试创建 · Worktree ${w.name}` },
      { role: 'user', text: `按这个思路实现，并运行测试：${s.idea}` },
      { role: 'agent', provider: c.provider, model: c.model, meta: '运行中', blocks: [{ t: 'thinking', text: '正在实现…' }] },
    ];
    return c;
  });
  (MSGS[t.id] ||= []).push({ role: 'agent', provider: t.provider, model: t.model, meta: '并行尝试', blocks: [
    { t: 'text', text: `已在 ${kids.length} 个独立的 Worktree 中并行尝试。它们在后台运行，不会切换你右侧的工作区；完成后在这里对比，并采用其中一个。` },
    { t: 'attempts', ids: kids.map(k => k.id) },
  ] });
  S.forceScroll = true; renderSidebar(); renderStatusbar(); rerenderIfShown(t);
  kids.forEach((c, i) => setTimeout(() => finishAttempt(c, t), 2400 + i * 1500 + Math.random() * 600));
}
function finishAttempt(c, parent) {
  if (c.archived || c.status !== 'running') return;
  const ok = c.letter !== 'C', hunk = PA_HUNK[c.letter];
  const d = { file: 'internal/refund/calc.go', status: 'M', by: c.id, text: hunk };
  if (c.ws === S.ws) DIFFS.push(d); else (WS_DIFFS[c.ws] ||= []).push(d);
  const [a, x] = diffCount(d);
  c.status = 'done'; c.time = '刚刚'; c.tests = ok ? '128 通过' : '1 失败'; c.testsOk = ok;
  const m = MSGS[c.id][2];
  m.meta = `用时 ${3 + Math.floor(Math.random() * 4)} 分 ${10 + Math.floor(Math.random() * 40)} 秒`;
  m.blocks = [
    { t: 'edit', file: 'internal/refund/calc.go', add: a, del: x },
    { t: 'cmd', cmd: 'make test', status: ok ? 'ok' : 'fail', result: c.tests, output: ok ? 'ok  \tgithub.com/acme/order-service/internal/refund\t0.402s\tcoverage: 95.8% of statements' : '--- FAIL: TestCalcRefund_Partial (0.00s)\n    calc_test.go:20: want 13.77, got 13.76' },
    { t: 'text', text: ok ? '实现完成，测试全部通过。' : '作为对照：加容差只掩盖了个别用例，部分退款仍然少退 0.01 元。不建议采用。' },
  ];
  renderSidebar(); renderStatusbar(); rerenderIfShown(parent); rerenderIfShown(c);
  if (S.thread !== parent.id && S.thread !== c.id) toast(`后台：${esc(c.title)} 已完成（${esc(c.tests)}） <button class="btn xs" data-act="thread" data-thread="${c.id}">查看</button>`, ok ? 'ok' : 'warn', ok ? 'circle-check' : 'circle-x');
}
function attemptsHTML(b) {
  const kids = b.ids.map(id => THREADS.find(t => t.id === id)).filter(Boolean);
  const done = kids.filter(k => k.status === 'done').length, adopted = kids.find(k => k.id === b.adopted);
  return `<div class="blk-pa"><div class="pa-head">${ic('split')}<b>并行方案</b><span class="muted">${adopted ? `已采用方案 ${adopted.letter}` : `${done}/${kids.length} 完成`}</span></div>
    ${kids.map(k => {
      const d = threadDiff(k), pv = prov(k.provider), running = k.status === 'running';
      return `<div class="pa-row ${b.adopted === k.id ? 'adopted' : ''} ${b.adopted && b.adopted !== k.id ? 'dropped' : ''}">
        <span class="pa-l">${k.letter}</span>
        <div class="pa-main"><div class="pa-idea">${esc(k.idea)}</div><div class="muted sm">${pvDot(pv, 'xs')} ${esc(modelLabel(k.provider, k.model))} · <span class="mono">${esc(wsOfThread(k).name)}</span></div></div>
        ${running ? '<span class="pa-st"><span class="spinner xs"></span>运行中</span>' : `<span class="br-res ${k.testsOk ? 'ok' : 'fail'}">${ic(k.testsOk ? 'check' : 'x')}${esc(k.tests || '')}</span>${d ? diffStat(d[0], d[1]) : ''}`}
        ${b.adopted ? (b.adopted === k.id ? '<span class="mi-badge">已采用</span>' : '<span class="muted sm">已归档</span>') : `<button class="btn xs ghost" data-act="thread" data-thread="${k.id}">查看</button>${running ? '' : `<button class="btn xs ${k.testsOk ? 'primary' : ''}" data-act="adoptAttempt" data-thread="${k.id}">采用</button>`}`}
      </div>`;
    }).join('')}</div>`;
}
function adoptAttempt(cid) {
  const c = THREADS.find(t => t.id === cid), parent = THREADS.find(t => t.id === c?.parent); if (!parent) return;
  const blk = (MSGS[parent.id] || []).flatMap(m => m.blocks || []).find(b => b.t === 'attempts' && b.ids.includes(cid)); if (!blk) return;
  const go = () => {
    blk.adopted = cid;
    const kids = blk.ids.map(id => THREADS.find(t => t.id === id)).filter(Boolean);
    kids.forEach(k => { k.archived = true; k.status = k.status === 'running' ? 'idle' : k.status; });
    const gone = kids.map(k => k.ws);
    if (gone.includes(S.ws)) setWorkspace(parent.ws, { quiet: true });
    gone.forEach(removeWs);
    MSGS[parent.id].push({ role: 'agent', provider: parent.provider, model: parent.model, blocks: [{ t: 'text', text: `已采用 **方案 ${c.letter}**：改动已合并到 \`${wsOfThread(parent).name}\`（${parent.branch}）。其余 ${kids.length - 1} 个方案已归档，${kids.length} 个 Worktree 已回收（保留依赖和构建缓存，下一个线程直接复用）。` }] });
    S.forceScroll = true;
    if (S.thread !== parent.id) openThread(parent.id); else renderThread();
    renderSidebar(); renderStatusbar();
    toast(`已采用方案 ${c.letter}，合并到 ${esc(parent.branch)}`, 'ok', 'git-merge');
  };
  if (!c.testsOk) openDialog({ title: `采用方案 ${c.letter}？`, icon: 'triangle-alert', width: 440, body: `<p>方案 ${c.letter} 的测试没有通过（${esc(c.tests)}）。仍然采用？</p>`, actions: [{ label: '取消', ghost: true }, { label: '仍然采用', cls: 'danger', run: go }] });
  else go();
}

/* ---------- 对话里的文件链接：线程的工作区不在右侧时先询问 ---------- */
document.addEventListener('click', e => {
  const el = e.target.closest('#messages [data-act="openDiff"], #messages [data-act="openFile"]'); if (!el) return;
  const t = curThread(); if (!t || wsOwns(t, S.ws)) return;
  e.stopPropagation(); e.preventDefault();
  const w = wsOfThread(t);
  openMenu(el, [
    { header: `这个文件在 ${wsFull(w)}` },
    { icon: 'arrow-left-right', label: '切换右侧到这个工作区并打开', run: () => { setWorkspace(w.id); ACT[el.dataset.act]?.(el); } },
    { icon: 'app-window', label: '在新窗口中打开', run: () => wsNewWindow(w.id) },
  ], { width: 330 });
}, true);

Object.assign(ACT, {
  wsBack: () => {
    const pt = THREADS.find(t => t.id === S.prevThread);
    if (pt && pt.ws === S.wsBack && !S.wsLock) openThread(pt.id); else setWorkspace(S.wsBack);
  },
  wsSwitch: el => wsOpen(el.dataset.ws),
  wsNewWin: el => wsNewWindow(el.dataset.ws),
  wsLock: () => toggleLock(),
  wsFollowThread: () => { const t = curThread(); if (t) setWorkspace(t.ws); },
  wsResources: el => wsResourcesMenu(el),
  wsRoot: el => setWorkspace(el.dataset.ws, { quiet: true }),
  attRoot: el => { const id = el.dataset.ws; (S.attOpen ||= new Set()); S.attOpen.has(id) ? S.attOpen.delete(id) : S.attOpen.add(id); paintTool('editor'); },
  wsAttMenu: el => wsAttMenu(el),
  adoptAttempt: el => adoptAttempt(el.dataset.thread),
});
