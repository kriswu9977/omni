/* ================= 分支弹窗（IDEA 风格）与右键菜单 =================
   分支：单击分支不再直接签出，而是打开该分支的二级菜单（签出、比较、合并、变基、推送、重命名、删除…）；
   有未提交的改动或 Agent 正在当前工作区运行时，签出前给出「智能签出 / 新 Worktree / 强制签出」的选择。
   右键菜单：线程、项目、文件树、编辑器标签、变更文件树。 */

const BR = { groups: new Set(['local', 'remote', 'tags']), fav: new Set(['main']), byPrefix: true, showRecent: true, showTags: true, coMode: 'ask' };
const brQ = s => `'${esc(s)}'`;
const brWorktree = b => GIT.worktrees.find(w => w.branch === b && !w.here);
const brAB = b => GIT.ab?.[b] || [0, 0];
function brHint(b, kind) {
  const [out, inc] = kind === 'local' ? brAB(b) : [0, 0], tr = kind === 'local' ? GIT.track?.[b] : null;
  return `${inc ? `<span class="bm-in" data-tip="有 ${inc} 个传入提交">↓${inc}</span>` : ''}${out ? `<span class="bm-out" data-tip="有 ${out} 个未推送的提交">↑${out}</span>` : ''}${tr ? `<span class="bm-tr">${esc(tr)}</span>` : ''}`;
}
function brRow(b, kind, grp, indent, label = b) {
  const cur = kind === 'local' && b === curProject().branch, wt = kind === 'local' && brWorktree(b);
  const after = cur ? '<span class="mi-badge">当前</span>' : wt ? `<span class="mi-badge wt" data-tip="${wt.main ? '已在主工作树中签出' : `已在 Worktree ${esc(wt.name)} 中签出`}${wt.thread ? '（Agent 线程在用）' : ''}">${wt.main ? '主工作树' : 'Worktree'}</span>` : '';
  const icon = kind === 'tag' ? 'tag' : kind === 'remote' ? 'cloud' : 'git-branch';
  return {
    icon, label: esc(label) + after, text: b, after, hl: label === b, hint: brHint(b, kind), grp, indent, cur, // 按完整名称搜索（feat/cou 也能找到分组里的 coupon-stacking）
    star: kind === 'tag' ? undefined : BR.fav.has(b), onStar: () => { BR.fav.has(b) ? BR.fav.delete(b) : BR.fav.add(b); },
    sub: () => brSub(b, kind), subWidth: 340,
  };
}
const brSortFav = list => list.slice().sort((a, b) => (BR.fav.has(b) - BR.fav.has(a)) || (a < b ? -1 : a > b ? 1 : 0));
function brTree(list, kind, grp, indent, strip = '') { // 按前缀分组：feat/a、feat/b → feat 目录
  const names = brSortFav(list), out = [];
  if (!BR.byPrefix) return names.map(b => brRow(b, kind, grp, indent, b.slice(strip.length)));
  const dirs = new Map(), leaves = [];
  for (const b of names) { const rest = b.slice(strip.length), i = rest.indexOf('/'); if (i > 0 && !BR.fav.has(b)) { const d = rest.slice(0, i); if (!dirs.has(d)) dirs.set(d, []); dirs.get(d).push(b); } else leaves.push(b); }
  leaves.forEach(b => out.push(brRow(b, kind, grp, indent, b.slice(strip.length))));
  [...dirs.keys()].sort().forEach(d => {
    const g = grp + '>' + d;
    out.push({ group: g, label: esc(d), icon: 'folder', grp, indent, hint: `<span class="bm-cnt">${dirs.get(d).length}</span>` });
    dirs.get(d).forEach(b => out.push(brRow(b, kind, g, indent + 1, b.slice(strip.length + d.length + 1))));
  });
  return out;
}
function brItems() {
  const cur = curProject().branch, mac = S.keymap === 'mac';
  const recent = (GIT.recent || []).filter(b => GIT.local.includes(b));
  const remotes = [...new Set(GIT.remote.map(r => r.split('/')[0]))];
  return [
    { icon: 'arrow-down-left', label: '更新项目…', kbd: keyOf('update'), run: () => updateProject() },
    { icon: 'git-commit-horizontal', label: '提交…', kbd: keyOf('commit'), run: () => trigger('commit') },
    { icon: 'arrow-up-right', label: '推送…', kbd: keyOf('push'), run: () => pushDialog() },
    { sep: true },
    { icon: 'plus', label: '新建分支…', kbd: mac ? 'Meta+Alt+N' : 'Ctrl+Alt+N', run: () => newBranchDialog(cur) },
    { icon: 'git-fork', label: '新建 Worktree…', run: () => newWorktreeDialog(cur) },
    { icon: 'git-commit-vertical', label: '签出标签或修订…', run: () => checkoutRevDialog() },
    { icon: 'sparkles', label: '让 Agent 在新 Worktree 中开始任务…', accent: true, run: () => { S.env = 'worktree'; newThread(); } },
    { sep: true },
    BR.showRecent && recent.length && { group: 'recent', label: '最近' },
    ...(BR.showRecent ? recent.map(b => brRow(b, 'local', 'recent', 1)) : []),
    { group: 'local', label: '本地', hint: `<span class="bm-cnt">${GIT.local.length}</span>` },
    ...brTree(GIT.local, 'local', 'local', 1),
    { group: 'remote', label: '远程', hint: `<span class="bm-cnt">${GIT.remote.length}</span>` },
    ...remotes.flatMap(r => [{ group: 'remote>' + r, label: esc(r), icon: 'server', grp: 'remote', indent: 1 }, ...brTree(GIT.remote.filter(x => x.startsWith(r + '/')), 'remote', 'remote>' + r, 2, r + '/')]),
    BR.showTags && { group: 'tags', label: '标签', hint: `<span class="bm-cnt">${GIT.tags.length}</span>` },
    ...(BR.showTags ? GIT.tags.map(t => brRow(t, 'tag', 'tags', 1)) : []),
  ];
}
function brSettingsItems() {
  const tog = (k, label) => ({ label, checked: BR[k], keep: true, run: st => { BR[k] = !BR[k]; S.menu?.build(S.menu.q, S.menu.idx, true); st.build('', st.idx); } });
  return [
    tog('byPrefix', '按前缀分组（feat/、fix/…）'), tog('showRecent', '显示最近的分支'), tog('showTags', '显示标签'),
    { sep: true },
    { icon: 'git-branch', label: '打开 Git 工具窗口', run: () => setTool('git', true) },
    { icon: 'settings-2', label: 'Git 设置…', run: () => openSettings('git') },
  ];
}
function branchMenu(anchor) {
  openMenu(anchor, brItems, {
    search: '搜索分支和操作', width: 420, cls: 'br-menu', groups: BR.groups,
    match: (q, text) => q.toLowerCase().split(/\s+/).every(t => text.toLowerCase().includes(t)), // 分支名按子串匹配，空格分隔多个关键词
    tools: [
      { icon: 'refresh-cw', tip: '获取（fetch）所有远程', run: () => { closeMenu(); toast('<span class="spinner xs"></span> 正在获取 origin…', 'info', 'refresh-cw'); setTimeout(() => toast('已获取 origin：3 个分支有更新，1 个新分支 <b>origin/hotfix/refund-rounding</b>', 'ok', 'refresh-cw'), 900); } },
      { icon: 'settings', tip: '分支弹窗设置', run: (st, btn) => menuOpenSub(st, btn, false, brSettingsItems, { width: 260 }) },
    ],
  });
}

/* ---------- 分支的二级菜单 ---------- */
function brSub(b, kind) {
  const p = curProject(), cur = p.branch, isCur = kind === 'local' && b === cur;
  const wt = kind === 'local' && brWorktree(b), tr = GIT.track?.[b];
  const done = (msg, icon = 'git-branch', k = 'ok') => () => toast(msg, k, icon);
  const cmp = () => { setTool('git', true); const [o, i] = brAB(b); toast(`${brQ(b)} 与 ${brQ(cur)} 相比：${o || 3} 个提交只在 ${brQ(b)}，${i || 2} 个提交只在 ${brQ(cur)}（已在 Git 工具窗口中打开）`, 'info', 'git-compare'); };
  const wtDiff = () => { setTool('changes', true); toast(`正在显示 ${brQ(b)} 与工作树的差异`, 'info', 'file-diff'); };
  const trackSub = () => [...GIT.remote.map(r => ({ label: esc(r), checked: r === tr, run: () => { (GIT.track ||= {})[b] = r; toast(`${brQ(b)} 现在跟踪 ${brQ(r)}`, 'ok', 'link'); } })), { sep: true }, { label: '取消跟踪', disabled: !tr, run: () => { delete GIT.track[b]; toast(`${brQ(b)} 不再跟踪远程分支`, 'info', 'unlink'); } }];
  if (kind === 'tag') return [
    { label: '签出', run: () => brCheckout(b, 'tag') },
    { label: `从 ${brQ(b)} 新建分支…`, run: () => newBranchDialog(b) },
    { label: `将 ${brQ(b)} 合并到 ${brQ(cur)}`, run: done(`已将标签 ${brQ(b)} 合并到 ${brQ(cur)}：无冲突`, 'git-merge') },
    { sep: true },
    { label: `与 ${brQ(cur)} 比较`, run: cmp },
    { label: '显示与工作树的差异', run: wtDiff },
    { sep: true },
    { label: '推送标签…', run: done(`已推送标签 ${brQ(b)} 到 origin`, 'arrow-up-right') },
    { label: '删除标签', danger: true, run: () => brDelete(b, 'tag') },
  ];
  if (kind === 'remote') return [
    { label: '签出', run: () => brCheckout(b, 'remote') },
    { label: `从 ${brQ(b)} 新建分支…`, run: () => newBranchDialog(b) },
    { label: `签出并变基到 ${brQ(cur)}`, run: done(`已签出 ${brQ(b.replace(/^[^/]+\//, ''))} 并变基到 ${brQ(cur)}`, 'git-pull-request-arrow') },
    { sep: true },
    { label: `与 ${brQ(cur)} 比较`, run: cmp },
    { label: '显示与工作树的差异', run: wtDiff },
    { sep: true },
    { label: `将 ${brQ(cur)} 变基到 ${brQ(b)}`, run: done(`已将 ${brQ(cur)} 变基到 ${brQ(b)}：重放 2 个提交，无冲突`, 'git-pull-request-arrow') },
    { label: `将 ${brQ(b)} 合并到 ${brQ(cur)}`, run: done(`已将 ${brQ(b)} 合并到 ${brQ(cur)}：快进`, 'git-merge') },
    { label: `使用变基拉取到 ${brQ(cur)}`, run: done(`已从 ${brQ(b)} 拉取并变基 ${brQ(cur)}`, 'arrow-down-left') },
    { label: `使用合并拉取到 ${brQ(cur)}`, run: done(`已从 ${brQ(b)} 拉取并合并到 ${brQ(cur)}`, 'arrow-down-left') },
    { sep: true },
    { label: '删除', danger: true, run: () => brDelete(b, 'remote') },
  ];
  if (isCur) return [ // 与 IDEA 一致：当前分支没有「签出」「删除」
    { label: `从 ${brQ(b)} 新建分支…`, run: () => newBranchDialog(b) },
    { label: '显示与工作树的差异', run: wtDiff },
    { label: `从 ${brQ(b)} 新建 Worktree…`, run: () => newWorktreeDialog(b) },
    { sep: true },
    { label: '更新', run: () => updateProject() },
    { label: '推送…', kbd: keyOf('push'), run: () => pushDialog() },
    { label: tr ? `跟踪分支 ${brQ(tr)}` : '设置跟踪分支', sub: trackSub, subWidth: 300 },
    { sep: true },
    { label: '重命名…', kbd: 'F2', run: () => renameBranchDialog(b) },
  ];
  return [
    wt ? { label: '签出', disabled: true, hint: `已在 Worktree ${esc(wt.name)} 中签出` } : { label: '签出', run: () => brCheckout(b, 'local') },
    wt && { icon: 'message-square', label: '打开使用该 Worktree 的线程', run: () => openThread(wt.thread) },
    { label: `从 ${brQ(b)} 新建分支…`, run: () => newBranchDialog(b) },
    { label: `签出并变基到 ${brQ(cur)}`, disabled: !!wt, run: done(`已签出 ${brQ(b)} 并变基到 ${brQ(cur)}`, 'git-pull-request-arrow') },
    { sep: true },
    { label: `与 ${brQ(cur)} 比较`, run: cmp },
    { label: '显示与工作树的差异', run: wtDiff },
    { sep: true },
    { label: `将 ${brQ(cur)} 变基到 ${brQ(b)}`, run: done(`已将 ${brQ(cur)} 变基到 ${brQ(b)}：重放 2 个提交，无冲突`, 'git-pull-request-arrow') },
    { label: `将 ${brQ(b)} 合并到 ${brQ(cur)}`, run: done(`已将 ${brQ(b)} 合并到 ${brQ(cur)}：自动合并 3 个文件，无冲突`, 'git-merge') },
    { sep: true },
    { label: '更新', run: done(`已更新 ${brQ(b)}：拉取 ${brAB(b)[1] || 0} 个提交`, 'arrow-down-left') },
    { label: '推送…', run: done(`已推送 ${brQ(b)} 到 ${esc(tr || 'origin/' + b)}`, 'arrow-up-right') },
    { label: tr ? `跟踪分支 ${brQ(tr)}` : '设置跟踪分支', sub: trackSub, subWidth: 300 },
    { sep: true },
    { label: `从 ${brQ(b)} 新建 Worktree…`, disabled: !!wt, run: () => newWorktreeDialog(b) },
    { icon: 'sparkles', label: `让 Agent 审查 ${brQ(b)} 的改动`, hint: `相对 ${esc(cur)}`, accent: true, run: () => agentAsk(`审查分支 ${b} 相对 ${cur} 的改动，指出风险和需要补充的测试`, ['git', b]) },
    { sep: true },
    { label: '重命名…', kbd: 'F2', run: () => renameBranchDialog(b) },
    { label: '删除', danger: true, disabled: !!wt, run: () => brDelete(b, 'local') },
  ];
}

/* ---------- 签出：有未提交的改动或 Agent 正在当前工作区运行时先确认 ---------- */
function brBusyThreads() {
  return wsWriters(S.ws); // 正在右侧当前工作区里运行或等待批准的线程
}
function brCheckout(b, kind) {
  const local = kind === 'remote' ? b.replace(/^[^/]+\//, '') : b, label = kind === 'tag' ? `标签 ${brQ(b)}` : brQ(local);
  const finish = how => {
    if (kind === 'remote' && !GIT.local.includes(local)) { GIT.local.push(local); (GIT.track ||= {})[local] = b; }
    if (kind === 'tag') { toast(`已签出 ${label}（分离 HEAD）。要在此基础上修改，请先新建分支`, 'warn', 'tag'); return; }
    GIT.recent = [local, ...(GIT.recent || []).filter(x => x !== local)];
    checkout(local);
    if (how) toast(how, 'ok', 'git-branch');
  };
  const n = DIFFS.length, busy = brBusyThreads();
  if (!n && !busy.length) { finish(); return; }
  const mode = BR.coMode !== 'ask' ? BR.coMode : busy.length ? 'wt' : 'smart';
  const opt = (v, title, desc, extra = '') => `<label class="co-opt"><input type="radio" name="coMode" value="${v}" ${mode === v ? 'checked' : ''}><div><b class="${extra}">${title}</b><span class="muted sm">${desc}</span></div></label>`;
  openDialog({
    title: `签出 ${label}`, icon: 'git-branch', width: 520,
    body: `${n ? `<div class="co-info">${ic('file-diff')}<span>工作区有 <b>${n}</b> 个未提交的改动：${DIFFS.slice(0, 3).map(d => `<code>${esc(base(d.file))}</code>`).join('、')}${n > 3 ? ' 等' : ''}</span></div>` : ''}
      ${busy.map(t => `<div class="note warn">${ic('triangle-alert')}<span>线程「${esc(t.title)}」正在这个工作区中${t.status === 'approval' ? '等待批准' : '运行'}，签出会改变它看到的代码。建议在新 Worktree 中签出。</span></div>`).join('')}
      <div class="co-opts">
        ${opt('smart', '智能签出', '先储藏（stash）改动，签出后自动恢复；有冲突时打开合并窗口')}
        ${opt('wt', '在新 Worktree 中签出', '不影响当前工作区和正在运行的 Agent，在新窗口中打开')}
        ${opt('force', '强制签出', '丢弃本地改动，无法恢复', 'err')}
      </div>
      <label class="chk"><input type="checkbox" id="coRemember"> 记住我的选择（可在「设置 › 版本控制 › Git」中修改）</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '签出', primary: true, run: ov => {
      const m = ov.querySelector('input[name=coMode]:checked').value;
      if (ov.querySelector('#coRemember').checked) BR.coMode = m;
      if (m === 'wt') { const w = addWorktree(curProject().id, `${curProject().name}-${slug(local).slice(0, 24)}`, local); toast(`已创建 Worktree <code>${esc(w.path)}</code> 并签出 ${label} <button class="btn xs" data-act="wsSwitch" data-ws="${w.id}">切换右侧</button> <button class="btn xs" data-act="wsNewWin" data-ws="${w.id}">在新窗口中打开</button>`, 'ok', 'git-fork'); return; }
      finish(m === 'smart' ? `已储藏 ${n} 个改动 → 签出 ${label} → 已恢复改动，无冲突` : `已丢弃 ${n} 个改动并签出 ${label}`);
    } }],
  });
}
function newBranchDialog(from) {
  const cur = curProject().branch; from = from || cur;
  openDialog({
    title: from === cur ? '新建分支' : `从 ${brQ(from)} 新建分支`, icon: 'git-branch-plus', width: 480,
    body: `<label class="fld"><span>新分支名称</span><input class="inp mono" id="nbName" placeholder="feat/…"></label>
      <div class="muted sm">基于 <code>${esc(from)}</code></div>
      <label class="chk"><input type="checkbox" id="nbCo" checked> 签出分支</label>
      <label class="chk"><input type="checkbox" id="nbOver"> 覆盖已存在的同名分支</label>
      <label class="chk"><input type="checkbox" id="nbWt"> 在新的 Worktree 中创建（供 Agent 并行使用）</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '创建', primary: true, run: ov => {
      const n = ov.querySelector('#nbName').value.trim().replace(/\s+/g, '-');
      if (!n || n.endsWith('/')) { toast('请输入分支名称', 'warn', 'git-branch'); return false; }
      if (GIT.local.includes(n) && !ov.querySelector('#nbOver').checked) { toast(`分支 ${brQ(n)} 已存在，勾选「覆盖」后重试`, 'warn', 'git-branch'); return false; }
      if (!GIT.local.includes(n)) GIT.local.push(n);
      if (ov.querySelector('#nbWt').checked) { addWorktree(curProject().id, `${curProject().name}-${slug(n)}`, n); toast(`已从 ${brQ(from)} 创建分支 ${brQ(n)}，并在新 Worktree 中签出`, 'ok', 'git-fork'); return; }
      if (ov.querySelector('#nbCo').checked) { GIT.recent = [n, ...(GIT.recent || [])]; checkout(n); toast(`已从 ${brQ(from)} 创建并签出 ${brQ(n)}`, 'ok', 'git-branch-plus'); }
      else toast(`已从 ${brQ(from)} 创建分支 ${brQ(n)}`, 'ok', 'git-branch-plus');
    } }],
  });
}
function newWorktreeDialog(from) {
  const p = curProject(), sug = `omni/${slug(from).slice(0, 20)}-wt`;
  openDialog({
    title: `从 ${brQ(from)} 新建 Worktree`, icon: 'git-fork', width: 520,
    body: `<label class="fld"><span>分支</span><input class="inp mono" id="wtBranch" value="${esc(sug)}"><small>新建这个分支并在 Worktree 中签出；Git 不允许同一分支同时在两个 Worktree 中签出</small></label>
      <label class="fld"><span>位置</span><input class="inp mono" id="wtPath" value="~/.omni/worktrees/${esc(p.name)}-${esc(slug(sug))}"></label>
      <label class="chk"><input type="checkbox" checked> 运行环境初始化脚本（<code>${esc(ENV_SCRIPT[p.id] || 'make setup')}</code>，见「设置 › 版本控制 › 环境」）</label>
      <label class="chk"><input type="checkbox" id="wtThread" checked> 创建后新建一个 Agent 线程</label>`,
    actions: [{ label: '取消', ghost: true }, { label: '创建', primary: true, run: ov => {
      const b = ov.querySelector('#wtBranch').value.trim() || sug;
      const w = addWorktree(p.id, `${p.name}-${slug(b)}`, b);
      toast(`已创建 Worktree <code>${esc(ov.querySelector('#wtPath').value)}</code>（分支 ${brQ(b)}）`, 'ok', 'git-fork');
      // 新线程在这个 Worktree 中运行：右侧先切过去，「本地」即当前工作区
      if (ov.querySelector('#wtThread').checked) { setWorkspace(w.id, { quiet: true }); S.env = 'local'; newThread(); }
    } }],
  });
}
function checkoutRevDialog() {
  openDialog({
    title: '签出标签或修订', icon: 'git-commit-vertical', width: 480,
    body: `<label class="fld"><span>标签、提交哈希或表达式</span><input class="inp mono" id="revIn" list="revList" placeholder="v2026.12.1 / a3f91c2 / HEAD~2"></label>
      <datalist id="revList">${[...GIT.tags, ...GIT.commits.map(c => c.h)].map(x => `<option value="${esc(x)}">`).join('')}</datalist>
      <div class="note">${ic('info')}签出后处于「分离 HEAD」状态，要在此基础上修改请新建分支。</div>`,
    actions: [{ label: '取消', ghost: true }, { label: '签出', primary: true, run: ov => { const v = ov.querySelector('#revIn').value.trim(); if (!v) return false; brCheckout(v, 'tag'); } }],
  });
}
function renameBranchDialog(b) {
  const tr = GIT.track?.[b];
  openDialog({
    title: `重命名分支 ${brQ(b)}`, icon: 'pencil', width: 460,
    body: `<label class="fld"><span>新名称</span><input class="inp mono" id="rbName" value="${esc(b)}"></label>${tr ? `<label class="chk"><input type="checkbox" id="rbRemote"> 同时重命名远程分支 <code>${esc(tr)}</code></label>` : ''}`,
    actions: [{ label: '取消', ghost: true }, { label: '重命名', primary: true, run: ov => {
      const n = ov.querySelector('#rbName').value.trim(); if (!n || n === b) return;
      const rep = a => a.map(x => x === b ? n : x);
      GIT.local = rep(GIT.local); GIT.recent = rep(GIT.recent || []);
      if (BR.fav.delete(b)) BR.fav.add(n);
      if (tr) { delete GIT.track[b]; GIT.track[n] = ov.querySelector('#rbRemote')?.checked ? 'origin/' + n : tr; }
      PROJECTS.forEach(p => { if (p.branch === b) p.branch = n; });
      renderTitlebar(); renderStatusbar(); renderSidebar();
      toast(`已将 ${brQ(b)} 重命名为 ${brQ(n)}`, 'ok', 'pencil');
    } }],
  });
}
function brDelete(b, kind) {
  const what = kind === 'tag' ? '标签' : kind === 'remote' ? '远程分支' : '本地分支', [out] = kind === 'local' ? brAB(b) : [0];
  openDialog({
    title: `删除${what} ${brQ(b)}`, icon: 'trash-2', width: 480,
    body: `<p>${kind === 'remote' ? `会在远程仓库 <code>${esc(b.split('/')[0])}</code> 上删除这个分支，其他人也会受影响。` : kind === 'tag' ? '只删除本地标签；已推送的标签需要同时从远程删除。' : `删除后可以在「Git › 日志」中按提交恢复。`}</p>
      ${out ? `<div class="note warn">${ic('triangle-alert')}<span>${brQ(b)} 有 ${out} 个提交尚未合并到 ${brQ(curProject().branch)}。</span></div>` : ''}
      ${kind === 'local' && GIT.track?.[b] ? `<label class="chk"><input type="checkbox" id="bdRemote"> 同时删除跟踪的远程分支 <code>${esc(GIT.track[b])}</code></label>` : ''}
      ${kind === 'tag' ? '<label class="chk"><input type="checkbox" id="bdRemote"> 同时从 origin 删除</label>' : ''}`,
    actions: [{ label: '取消', ghost: true }, { label: '删除', cls: 'danger', run: ov => {
      const alsoRemote = ov.querySelector('#bdRemote')?.checked;
      if (kind === 'local') { GIT.local = GIT.local.filter(x => x !== b); GIT.recent = (GIT.recent || []).filter(x => x !== b); if (alsoRemote) GIT.remote = GIT.remote.filter(x => x !== GIT.track[b]); }
      if (kind === 'remote') GIT.remote = GIT.remote.filter(x => x !== b);
      if (kind === 'tag') GIT.tags = GIT.tags.filter(x => x !== b);
      BR.fav.delete(b);
      toast(`已删除${what} ${brQ(b)}${alsoRemote ? '（含远程）' : ''}`, 'ok', 'trash-2');
    } }],
  });
}
const ENV_SCRIPT = { 'order-service': 'go mod download', 'payment-gateway': 'go mod download', 'loyalty-service': './gradlew dependencies', 'risk-engine': 'uv sync', 'admin-web': 'pnpm install', 'infra-scripts': '' };

/* ================= 右键菜单 ================= */
const ctxAt = e => ({ left: e.clientX, right: e.clientX, top: e.clientY, bottom: e.clientY });
function ctxMark(el) { el.classList.add('ctx-on'); return () => el.classList.remove('ctx-on'); }
function copyText(text, what) { navigator.clipboard?.writeText(text).catch(() => { }); toast(`已复制${what ? what + '：' : ''}<code>${esc(text)}</code>`, 'ok', 'copy'); }
function agentAsk(text, chip) { // 把问题和上下文放进主输入框，用户确认后发送
  if (!S.agentOpen) setAgent(true);
  if (S.view !== 'thread') setView('thread');
  if (chip && !S.ctx.main.some(c => c[1] === chip[1])) S.ctx.main.push(chip);
  syncComposer();
  setTimeout(() => { const ta = $('#main-input'); if (!ta) return; ta.value = text; ta.dispatchEvent(new Event('input', { bubbles: true })); ta.focus(); }, 30);
}
const absPath = path => `${curProject().path}/${relPath(path)}`;
const copySub = (path, line) => [
  { label: '绝对路径', hint: esc(absPath(path)), kbd: S.keymap === 'mac' ? 'Meta+Shift+C' : 'Ctrl+Shift+C', run: () => copyText(absPath(path), '绝对路径') },
  { label: '相对于项目根目录的路径', hint: esc(relPath(path)), run: () => copyText(relPath(path), '相对路径') },
  { label: '文件名', hint: esc(base(path)), run: () => copyText(base(path), '文件名') },
  line && { label: '引用（路径:行号）', hint: `${esc(base(path))}:${line}`, run: () => copyText(`${relPath(path)}:${line}`, '引用') },
];
const revealOS = what => toast(`已在访达中显示 <code>${esc(what)}</code>`, 'ok', 'folder-open');
const openTerm = dirPath => { setTool('terminal', true); toast(`已在终端中打开 <code>${esc(dirPath)}</code>`, 'ok', 'square-terminal'); };

/* ---------- 线程 ---------- */
function threadMenu(id, anchor, unmark) {
  const t = THREADS.find(x => x.id === id); if (!t) return;
  const p = PROJECTS.find(x => x.id === t.project), d = threadDiff(t), live = t.status === 'running' || t.status === 'approval';
  const w = wsOfThread(t), wdir = w.path;
  const upd = () => { renderSidebar(); renderAgentRail(); };
  openMenu(anchor, [
    { icon: 'message-square', label: '打开', run: () => openThread(id) },
    d && { icon: 'git-compare', label: '审查改动', hint: diffStat(d[0], d[1]), run: () => { openThread(id); setTool('changes', true); } },
    t.status === 'approval' && { icon: 'shield-alert', label: '处理待批准的请求', accent: true, run: () => openThread(id) },
    { sep: true },
    { icon: t.pinned ? 'pin-off' : 'pin', label: t.pinned ? '取消置顶' : '置顶', run: () => { t.pinned = !t.pinned; upd(); } },
    { icon: 'pencil', label: '重命名…', kbd: 'F2', run: () => renameThread(id) },
    { icon: t.unread ? 'mail-open' : 'mail', label: t.unread ? '标记为已读' : '标记为未读', run: () => { t.unread = !t.unread; upd(); } },
    { icon: 'copy', label: '复制', sub: [
      { label: '线程链接', hint: `omni://thread/${id}`, run: () => copyText(`omni://thread/${id}`, '线程链接') },
      { label: '分支名', hint: esc(t.branch || p.branch), run: () => copyText(t.branch || p.branch, '分支名') },
      { label: '对话内容（Markdown）', run: () => copyText(`# ${t.title}\n…`, '对话内容') },
    ], subWidth: 300 },
    { sep: true },
    { icon: 'git-fork', label: '分叉为新线程', hint: '保留上下文', run: () => forkThread(id) },
    t.env === 'local' && { icon: 'git-branch-plus', label: '移到新 Worktree 中继续', run: () => wsMoveToNewWt(t) },
    !t.parent && t.env !== 'cloud' && { icon: 'split', label: '并行尝试多个方案…', hint: '每个方案一个 Worktree', run: () => attemptsDialog(id) },
    { icon: 'link', label: '附加工作区…', hint: (t.attach || []).length ? `已附加 ${t.attach.length} 个` : '只读 / 可写', run: () => wsAttachDialog(id) },
    { icon: 'app-window', label: '在新窗口中打开工作区', hint: esc(wsShort(w)), run: () => wsNewWindow(w.id) },
    live && { icon: 'circle-stop', label: '停止 Agent', kbd: keyOf('interrupt'), run: () => { t.status = 'idle'; t.interrupted = true; upd(); rerenderIfShown(t); toast(`已停止「${esc(t.title)}」`, 'warn', 'circle-stop'); } },
    { icon: 'folder-open', label: '在访达中显示工作目录', run: () => revealOS(wdir) },
    { icon: 'square-terminal', label: '在终端中打开工作目录', run: () => openTerm(wdir) },
    d && t.status === 'done' && { icon: 'git-pull-request', label: '创建 PR…', run: () => { openThread(id); createPR(); } },
    { sep: true },
    { icon: 'archive', label: '归档', disabled: live, hint: live ? '先停止 Agent' : '', run: () => archiveThread(id) },
    { icon: 'trash-2', label: '删除…', danger: true, run: () => deleteThread(id) },
  ], { width: 290, onClose: unmark });
}
function renameThread(id) {
  const t = THREADS.find(x => x.id === id);
  openDialog({ title: '重命名线程', icon: 'pencil', width: 440, body: `<label class="fld"><span>线程名称</span><input class="inp" id="rtName" value="${esc(t.title)}"></label><button class="btn xs ghost" data-act="rtSuggest">${ic('sparkles')}让 Agent 根据对话生成名称</button>`,
    actions: [{ label: '取消', ghost: true }, { label: '保存', primary: true, run: ov => { const v = ov.querySelector('#rtName').value.trim(); if (!v) return false; t.title = v; renderSidebar(); rerenderIfShown(t); } }] });
}
function forkThread(id) {
  const t = THREADS.find(x => x.id === id), nid = 't' + Date.now();
  THREADS.splice(THREADS.indexOf(t), 0, { ...t, id: nid, title: t.title + '（分叉）', status: 'idle', pinned: false, unread: false, time: '刚刚', diff: null, from: `分叉自「${t.title}」` });
  MSGS[nid] = (MSGS[id] || []).map(m => ({ ...m, blocks: m.blocks?.filter(b => b.t !== 'approval') }));
  openThread(nid); renderSidebar();
  toast('已分叉为新线程：保留对话上下文，之后的回复互不影响', 'ok', 'git-fork');
}
function archiveThread(id) {
  const t = THREADS.find(x => x.id === id); t.archived = true; t.pinned = false;
  if (S.thread === id && S.view === 'thread') { const nx = THREADS.find(x => !x.archived && x.project === t.project); if (nx) openThread(nx.id); else setView('newthread'); }
  renderSidebar(); renderAgentRail(); rerenderSettings();
  toast(`已归档「${esc(t.title)}」，可在「设置 › 已归档线程」中恢复`, 'ok', 'archive');
}
function unarchiveThread(id) { const t = THREADS.find(x => x.id === id); t.archived = false; renderSidebar(); rerenderSettings(); toast(`已恢复「${esc(t.title)}」`, 'ok', 'archive-restore'); }
function deleteThread(id) {
  const t = THREADS.find(x => x.id === id);
  openDialog({ title: '删除线程', icon: 'trash-2', width: 460, body: `<p>删除「<b>${esc(t.title)}</b>」的对话记录？此操作无法撤销。</p>${t.env === 'worktree' ? `<div class="note">${ic('info')}Worktree 中未合并的改动会保留在分支 <code>${esc(t.branch)}</code> 上。</div>` : ''}<p class="muted sm">不想删除可以改为归档，归档的线程可以随时恢复。</p>`,
    actions: [{ label: '归档', left: true, ghost: true, run: () => archiveThread(id) }, { label: '取消', ghost: true }, { label: '删除', cls: 'danger', run: () => {
      THREADS.splice(THREADS.indexOf(t), 1); delete MSGS[id];
      if (S.thread === id) { const nx = THREADS.find(x => !x.archived && x.project === t.project); if (nx) openThread(nx.id); else setView('newthread'); }
      renderSidebar(); renderAgentRail(); rerenderSettings(); toast(`已删除「${esc(t.title)}」`, 'ok', 'trash-2');
    } }] });
}

/* ---------- 项目 ---------- */
function projectMenu(pid, anchor, unmark) {
  const p = PROJECTS.find(x => x.id === pid), open = S.expanded.has(pid);
  const inProj = fn => () => { if (S.project !== pid) switchProject(pid, true); fn(); };
  openMenu(anchor, [
    { icon: 'square-pen', label: '新建线程', kbd: keyOf('newThread'), run: inProj(() => { S.env = 'local'; newThread(); }) },
    { icon: 'git-fork', label: '在新 Worktree 中新建线程', run: inProj(() => { S.env = 'worktree'; newThread(); }) },
    { sep: true },
    pid !== S.project && { icon: 'arrow-right-left', label: '切换到此项目', run: () => switchProject(pid) },
    { icon: open ? 'chevron-up' : 'chevron-down', label: open ? '折叠' : '展开', run: () => { open ? S.expanded.delete(pid) : S.expanded.add(pid); renderSidebar(); } },
    { icon: 'chevrons-down-up', label: '折叠其他项目', run: () => { S.expanded = new Set([pid]); renderSidebar(); } },
    { sep: true },
    { icon: 'folder-open', label: '在访达中显示', hint: esc(p.path), run: () => revealOS(p.path) },
    { icon: 'square-terminal', label: '在终端中打开', run: inProj(() => openTerm(p.path)) },
    { icon: 'app-window', label: '在外部编辑器中打开', sub: ['GoLand', 'IntelliJ IDEA', 'PyCharm', 'VS Code', 'Cursor'].map(x => ({ label: x, run: () => toast(`已在 ${x} 中打开 ${esc(p.name)}`, 'ok', 'app-window') })), subWidth: 200 },
    { icon: 'copy', label: '复制路径', hint: esc(p.path), run: () => copyText(p.path, '项目路径') },
    { sep: true },
    { icon: 'settings-2', label: '项目设置…', run: inProj(() => openSettings('env')) },
    { icon: 'eye-off', label: '从侧栏移除…', danger: true, run: () => openDialog({ title: '从侧栏移除项目', icon: 'eye-off', width: 440, body: `<p>从侧栏移除 <b>${esc(p.name)}</b>？不会删除磁盘上的文件，线程记录会保留，重新打开项目后恢复。</p>`, actions: [{ label: '取消', ghost: true }, { label: '移除', cls: 'danger', run: () => toast(`已从侧栏移除 ${esc(p.name)}（原型中不实际移除）`, 'ok', 'eye-off') }] }) },
  ], { width: 280, onClose: unmark });
}

/* ---------- 文件树 / 编辑器标签 / 变更文件树 ---------- */
function fileRuns(path) { // 文件里可以运行的入口：main 或测试
  const lang = langOf(path), lines = (FILES[path] ?? '').split('\n'), out = [];
  lines.forEach((_, i) => { const r = gutterRunOf(lang, lines, i); if (r) out.push(r); });
  return out;
}
function runFileItems(path) {
  const runs = fileRuns(path); if (!runs.length) return [];
  const main = runs.find(r => r.kind === 'main'), cls = runs.find(r => r.kind === 'class'), tests = runs.filter(r => r.kind === 'test');
  const what = main ? `'${base(path)}'` : `'${base(path)}' 中的测试`;
  const go = how => () => {
    if (main) { if (gutterCfg(main.name, 'main', path)) how(); return; }
    if (cls) { if (gutterCfg(cls.name, 'class', path)) how(); return; }
    toast(`<code>go test ./${esc(dir(relPath(path)))} -run '^(${tests.map(t => esc(t.name)).join('|')})$'</code>`, 'info', 'play');
  };
  return [
    { icon: 'play', label: `运行 ${esc(what)}`, kbd: keyOf('run'), run: go(runConfig) },
    { icon: 'bug', label: `调试 ${esc(what)}`, kbd: keyOf('debug'), run: go(debugConfig) },
    { sep: true },
  ];
}
function agentSub(path, isDir) {
  const chip = ['file', relPath(path)], n = isDir ? `目录 ${relPath(path)}` : base(path);
  return [
    { icon: 'message-circle-question', label: isDir ? '解释这个目录的结构' : '解释这个文件', run: () => agentAsk(`解释 ${n} 的职责和主要流程`, chip) },
    !isDir && !navTest(path) && { icon: 'flask-conical', label: '为这个文件编写单元测试', run: () => agentAsk(`为 ${n} 编写单元测试，覆盖边界情况`, chip) },
    { icon: 'scan-search', label: '审查', run: () => agentAsk(`审查 ${n}，指出 bug、风险和可以简化的地方`, chip) },
    { icon: 'wand-sparkles', label: '重构…', run: () => agentAsk(`重构 ${n}：`, chip) },
  ];
}
function gitSub(path) {
  const mod = DIFFS.some(d => d.file === path);
  return [
    { icon: 'file-diff', label: '显示差异', disabled: !mod, kbd: 'Meta+D', run: () => { setTool('changes', true); setTimeout(() => chSelect(path), 60); } },
    { icon: 'undo-2', label: '回滚…', disabled: !mod, run: () => rollbackDialog([path]) },
    { icon: 'history', label: '显示历史', run: () => { setTool('git', true); toast(`正在显示 ${esc(base(path))} 的提交历史`, 'info', 'history'); } },
    { icon: 'user-round-pen', label: '注解（Git Blame）', run: () => { if (!S.blame.on) setBlame({ on: true }); if (FILES[path] != null) openFile(path); } },
    { sep: true },
    { icon: 'eye-off', label: '添加到 .gitignore', run: () => toast(`已把 <code>${esc(relPath(path))}</code> 添加到 .gitignore`, 'ok', 'eye-off') },
  ];
}
function newFileSub(dirPath) {
  const lang = { 'Go 1.23': ['Go 文件', '.go'], 'Java 21 · Spring Boot': ['Java 类', '.java'], 'Python 3.12 · FastAPI': ['Python 文件', '.py'], 'TypeScript · React': ['TypeScript 文件', '.ts'] }[curProject().lang];
  const mk = (kind, ext) => () => openDialog({ title: `新建${kind}`, icon: 'file-plus', width: 420, body: `<label class="fld"><span>名称</span><input class="inp mono" id="nfName" placeholder="${ext ? 'name' + ext : '名称'}"></label><div class="muted sm">位置：<code>${esc(dirPath || '/')}</code></div>`, actions: [{ label: '取消', ghost: true }, { label: '创建', primary: true, run: ov => toast(`已创建 <code>${esc((dirPath ? dirPath + '/' : '') + (ov.querySelector('#nfName').value || 'untitled' + (ext || '')))}</code>（原型）`, 'ok', 'file-plus') }] });
  return [
    { icon: 'file-plus', label: '文件', run: mk('文件', '') },
    { icon: 'folder-plus', label: '目录', run: mk('目录', '') },
    lang && { icon: 'file-code', label: lang[0], run: mk(lang[0], lang[1]) },
    { icon: 'globe', label: 'HTTP 请求文件', run: mk('HTTP 请求文件', '.http') },
    { sep: true },
    { icon: 'sparkles', label: '让 Agent 生成…', accent: true, run: () => agentAsk(`在 ${dirPath || '项目根目录'} 中新建：`, ['file', dirPath || '/']) },
  ];
}
function rollbackDialog(paths) {
  openDialog({ title: '回滚改动', icon: 'undo-2', width: 480, body: `<p>回滚下列文件中未提交的改动？</p><div class="push-list">${paths.map(f => `<div class="push-row">${fileIcon(f)}<span>${esc(relPath(f))}</span></div>`).join('')}</div><div class="note">${ic('info')}回滚前会自动记入本地历史，可以在「本地历史」中找回。</div>`,
    actions: [{ label: '取消', ghost: true }, { label: '回滚', cls: 'danger', run: () => toast(`已回滚 ${paths.length} 个文件（原型中不实际修改）`, 'ok', 'undo-2') }] });
}
const dirTestCmd = d => { const l = curProject().lang; return /^Go/.test(l) ? `go test ./${d}/...` : /Python/.test(l) ? `pytest ${d}` : /TypeScript|JavaScript/.test(l) ? `pnpm vitest run ${d}` : /Java/.test(l) ? `./gradlew test --tests '${d.split('/').pop()}.*'` : `make test DIR=${d}`; };
function fileMenu(path, isDir, anchor, unmark) {
  const items = isDir ? [
    { icon: 'plus', label: '新建', sub: () => newFileSub(path), subWidth: 220 },
    { sep: true },
    { icon: 'search', label: '在目录中查找…', kbd: keyOf('findInFiles'), run: () => { trigger('findInFiles'); toast(`查找范围：<code>${esc(path)}</code>`, 'info', 'search'); } },
    { icon: 'play', label: '运行目录中的测试', run: () => toast(`<code>${esc(dirTestCmd(relPath(path)))}</code>`, 'info', 'play') },
    { icon: 'sparkles', label: '让 Agent…', accent: true, sub: () => agentSub(path, true), subWidth: 240 },
    { icon: 'at-sign', label: '添加到 Agent 上下文', run: () => agentAsk('', ['file', path + '/']) },
    { sep: true },
    { icon: 'copy', label: '复制路径 / 引用', sub: () => copySub(path), subWidth: 380 },
    { icon: 'folder-cog', label: '将目录标记为', sub: [
      { icon: 'flask-conical', label: '测试源代码根目录', hint: '查找用法时归入「测试」', run: () => toast(`已将 <code>${esc(path)}</code> 标记为测试源代码根目录`, 'ok', 'flask-conical') },
      { icon: 'ban', label: '排除', hint: '不索引、不搜索', run: () => toast(`已排除 <code>${esc(path)}</code>`, 'ok', 'ban') },
      { label: '取消标记', run: () => toast('已取消标记', 'ok') },
    ], subWidth: 300 },
    { icon: 'git-branch', label: 'Git', sub: () => gitSub(path).filter(x => !x?.kbd), subWidth: 220 },
    { sep: true },
    { icon: 'folder-open', label: '在访达中显示', run: () => revealOS(absPath(path)) },
    { icon: 'square-terminal', label: '在终端中打开', run: () => openTerm(absPath(path)) },
    { icon: 'chevrons-down-up', label: '折叠全部子目录', run: () => { [...S.openDirs].filter(d => d.startsWith(path + '/')).forEach(d => S.openDirs.delete(d)); refreshTool('editor'); } },
    { sep: true },
    { icon: 'pencil', label: '重命名…', kbd: keyOf('rename'), run: () => toast('重命名目录（原型）', 'info', 'pencil') },
    { icon: 'trash-2', label: '删除…', danger: true, run: () => toast(`删除 <code>${esc(path)}</code> 需要确认（原型）`, 'warn', 'trash-2') },
  ] : [
    { icon: 'file-code', label: '打开', run: () => openFile(path) },
    { icon: 'columns-2', label: '在右侧拆分打开', run: () => { openFile(path); toast('已在右侧拆分打开（原型）', 'info', 'columns-2'); } },
    { sep: true },
    ...runFileItems(path),
    { icon: 'sparkles', label: '让 Agent…', accent: true, sub: () => agentSub(path), subWidth: 240 },
    { icon: 'at-sign', label: '添加到 Agent 上下文', run: () => agentAsk('', ['file', relPath(path)]) },
    { sep: true },
    { icon: 'copy', label: '复制路径 / 引用', sub: () => copySub(path), subWidth: 380 },
    { icon: 'replace', label: '重构', sub: [
      { label: '重命名…', kbd: keyOf('rename'), run: () => toast('重命名文件并更新引用（原型）', 'info', 'pencil') },
      { label: '移动…', kbd: 'F6', run: () => toast('移动文件并更新 import（原型）', 'info', 'folder-input') },
      { label: '安全删除…', kbd: S.keymap === 'mac' ? 'Meta+Backspace' : 'Alt+Delete', run: () => toast(`正在检查 ${esc(base(path))} 的用法… 没有其他文件引用，可以安全删除（原型）`, 'info', 'shield-check') },
    ], subWidth: 220 },
    { icon: 'git-branch', label: 'Git', sub: () => gitSub(path), subWidth: 220 },
    { sep: true },
    { icon: 'folder-open', label: '在访达中显示', run: () => revealOS(absPath(path)) },
    { icon: 'square-terminal', label: '在终端中打开所在目录', run: () => openTerm(dir(absPath(path))) },
    { icon: 'history', label: '本地历史', run: () => toast(`${esc(base(path))} 的本地历史：12 个版本（原型）`, 'info', 'history') },
    { sep: true },
    { icon: 'trash-2', label: '删除…', danger: true, run: () => toast(`删除 <code>${esc(relPath(path))}</code> 需要确认（原型）`, 'warn', 'trash-2') },
  ];
  openMenu(anchor, items, { width: 280, onClose: unmark });
}
function tabMenu(path, anchor, unmark) {
  const tabs = S.openFiles, i = tabs.indexOf(path), pinned = (S.pinnedTabs ||= new Set()).has(path);
  const close = list => { list.filter(x => !S.pinnedTabs.has(x) || list.length === 1).forEach(x => ACT.closeTab({ dataset: { path: x } })); };
  openMenu(anchor, [
    { icon: 'x', label: '关闭', kbd: S.keymap === 'mac' ? 'Meta+W' : 'Ctrl+F4', run: () => close([path]) },
    { label: '关闭其他标签', disabled: tabs.length < 2, run: () => close(tabs.filter(x => x !== path)) },
    { label: '关闭右侧标签', disabled: i === tabs.length - 1, run: () => close(tabs.slice(i + 1)) },
    { label: '关闭全部标签', run: () => close([...tabs]) },
    { label: '关闭未修改的标签', run: () => close(tabs.filter(x => !agentStatus(x))) },
    { sep: true },
    { icon: pinned ? 'pin-off' : 'pin', label: pinned ? '取消固定' : '固定标签', hint: '「关闭其他」时保留', run: () => { pinned ? S.pinnedTabs.delete(path) : S.pinnedTabs.add(path); refreshTool('editor'); } },
    { icon: 'columns-2', label: '向右拆分', run: () => toast('已向右拆分（原型）', 'info', 'columns-2') },
    { sep: true },
    { icon: 'copy', label: '复制路径 / 引用', sub: () => copySub(path, path === S.activeFile ? S.cursorLine : 0), subWidth: 380 },
    { icon: 'locate', label: '在文件树中定位', run: () => revealInTree(path) },
    { icon: 'folder-open', label: '在访达中显示', run: () => revealOS(absPath(path)) },
    { sep: true },
    { icon: 'sparkles', label: '让 Agent…', accent: true, sub: () => agentSub(path), subWidth: 240 },
  ], { width: 260, onClose: unmark });
}
function revealInTree(path) { // 展开文件所在的各级目录（目录键与 treeHTML 一致），滚动到文件并闪烁
  const chain = (nodes, prefix) => {
    for (const n of nodes) {
      const key = n.path || n.dir || (prefix ? prefix + '/' : '') + n.name;
      if (!n.children) { if (n.path === path) return []; continue; }
      const sub = chain(n.children, key); if (sub) return [key, ...sub];
    }
    return null;
  };
  (chain(projTree(), '') || []).forEach(k => S.openDirs.add(k));
  S.treeOpen = true; setTool('editor', true); refreshTool('editor');
  requestAnimationFrame(() => { const r = $(`#tool-editor .tr-row.file[data-path="${CSS.escape(path)}"]`); r?.scrollIntoView({ block: 'center' }); r?.classList.add('flash'); setTimeout(() => r?.classList.remove('flash'), 1000); });
}
function changesMenu(row, anchor, unmark) {
  const file = row.dataset.file, d = file && DIFFS.find(x => x.file === file);
  if (d) {
    const staged = S.staged.has(file), exists = FILES[file] != null;
    return openMenu(anchor, [
      { icon: 'file-diff', label: '显示差异', run: () => chSelect(file) },
      { icon: 'file-code', label: '打开文件', disabled: !exists, hint: exists ? '' : '已删除', run: () => openFile(file) },
      { icon: staged ? 'square-minus' : 'square-check', label: staged ? '取消暂存' : '暂存', run: () => ACT.chStage({ dataset: { files: file } }) },
      { icon: 'undo-2', label: '回滚…', run: () => rollbackDialog([file]) },
      { sep: true },
      { icon: 'sparkles', label: '让 Agent 修改这个文件…', accent: true, run: () => agentAsk(`修改 ${base(file)}：`, ['file', relPath(file)]) },
      { icon: 'message-circle-question', label: '让 Agent 解释这处改动', run: () => agentAsk(`解释 ${base(file)} 的改动和原因`, ['file', relPath(file)]) },
      { sep: true },
      { icon: 'copy', label: '复制路径 / 引用', sub: () => copySub(file), subWidth: 380 },
      exists && { icon: 'locate', label: '在文件树中定位', run: () => revealInTree(file) },
    ], { width: 270, onClose: unmark });
  }
  const p = row.dataset.path ?? '', files = DIFFS.filter(x => !p || x.file.startsWith(p + '/')).map(x => x.file), all = files.every(f => S.staged.has(f));
  openMenu(anchor, [
    { icon: all ? 'square-minus' : 'square-check', label: all ? `取消暂存 ${files.length} 个文件` : `暂存 ${files.length} 个文件`, run: () => ACT.chStage({ dataset: { files: files.join('|') } }) },
    { icon: 'undo-2', label: '回滚…', run: () => rollbackDialog(files) },
    { sep: true },
    { icon: 'sparkles', label: '让 Agent 审查这些改动', accent: true, run: () => agentAsk(`审查 ${p || '全部'} 的 ${files.length} 个改动文件`, ['git', p || '工作区改动']) },
    { icon: 'git-commit-horizontal', label: '让 Agent 生成提交信息', run: () => { setTool('changes', true); toast('已生成提交信息（原型）', 'ok', 'sparkles'); } },
    { sep: true },
    { icon: 'chevrons-up-down', label: '全部展开', run: () => ACT.chExpand() },
    { icon: 'chevrons-down-up', label: '全部折叠', run: () => ACT.chCollapse() },
  ], { width: 270, onClose: unmark });
}

document.addEventListener('contextmenu', e => {
  const t = e.target; if (!t.closest) return;
  if (t.closest('#codeView, input, textarea, .menu')) return; // 编辑器的右键菜单见 nav.js
  let row, fn;
  if ((row = t.closest('.thread-item[data-thread]'))) fn = (a, u) => threadMenu(row.dataset.thread, a, u);
  else if ((row = t.closest('.proj-head'))) fn = (a, u) => projectMenu(row.closest('[data-proj]').dataset.proj, a, u);
  else if ((row = t.closest('#tool-editor .tr-row.file, #tool-editor .tr-row.dir'))) fn = (a, u) => fileMenu(row.dataset.path || row.dataset.dir, row.classList.contains('dir'), a, u);
  else if ((row = t.closest('#tool-editor .ed-tab[data-path]'))) fn = (a, u) => tabMenu(row.dataset.path, a, u);
  else if ((row = t.closest('#chTree .ch-row'))) fn = (a, u) => changesMenu(row, a, u);
  if (!fn) return;
  e.preventDefault();
  fn(ctxAt(e), ctxMark(row));
});

Object.assign(ACT, {
  threadMore: el => threadMenu(el.dataset.thread, el, ctxMark(el.closest('.thread-item'))),
  rtSuggest: () => { const i = $('#rtName'); if (i) i.value = '退款金额按比例分摊精度修复'; },
  unarchive: el => unarchiveThread(el.dataset.thread),
  delArchived: el => deleteThread(el.dataset.thread),
});
