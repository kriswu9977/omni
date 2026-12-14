/* ================= 行内 Git Blame =================
 * 在「设置 › 编辑器 › Git Blame」中开启。行尾显示最后修改这一行的作者 / 时间 / 提交信息，
 * 点击打开提交详情卡片。Agent 的提交和尚未提交的 Agent 改动带 ✦ 标记并注明来源线程。
 * 设置持久化到 localStorage 'omni.blame.v1'。
 */
const BLAME_KEY = 'omni.blame.v1';
const BLAME_DEFAULT = { on: false, scope: 'cur', author: true, date: true, summary: true, hash: false, dateFmt: 'rel', agent: true };
S.blame = { ...BLAME_DEFAULT };
try {
  const d = JSON.parse(localStorage.getItem(BLAME_KEY) || 'null');
  if (d && typeof d === 'object') Object.keys(BLAME_DEFAULT).forEach(k => { if (typeof d[k] === typeof BLAME_DEFAULT[k]) S.blame[k] = d[k]; });
} catch { /* 使用默认设置 */ }
const saveBlame = () => { try { localStorage.setItem(BLAME_KEY, JSON.stringify(S.blame)); } catch { } };

// GIT.commits 只有最近几条，blame 还需要更早的历史
const BLAME_OLD = [
  { h: 'd41f9e2', msg: 'fix(refund): 退款金额不得超过实付金额', author: 'li.na', date: '11月20日', abs: '2026-11-20 16:42', files: ['internal/refund/calc.go', 'internal/refund/handler.go'] },
  { h: '3e8d1f0', msg: 'feat(refund): 支持按商品部分退款', author: 'li.na', date: '10月15日', abs: '2026-10-15 11:08', files: ['internal/refund/calc.go', 'internal/refund/calc_test.go', 'internal/refund/handler.go'] },
  { h: '7b1c0aa', msg: 'feat(order): 订单模型与仓储', author: 'zhang.wei', date: '9月3日', abs: '2026-09-03 19:30', files: ['internal/order/model.go'] },
  { h: '81c4ab7', msg: 'init: order-service 骨架', author: 'zhang.wei', date: '8月2日', abs: '2026-08-02 14:20', files: ['cmd/server/main.go', 'go.mod', 'Makefile'] },
];
const BLAME_ABS = { a3f91c2: '2026-12-07 10:44', '9b27e10': '2026-12-07 10:42', '5c0d8ab': '2026-12-07 07:31', e41a77f: '2026-12-07 07:12', '77d2c1e': '2026-12-06 18:20', '0f3b6d9': '2026-12-06 15:02', c8e5a03: '2026-12-04 09:15', '1a2b3c4': '2026-12-03 20:00' };
const BLAME_AGO = { a3f91c2: '2 分钟前', '9b27e10': '4 分钟前', '5c0d8ab': '3 小时前', e41a77f: '3 小时前', '77d2c1e': '昨天', '0f3b6d9': '昨天', c8e5a03: '3 天前', '1a2b3c4': '4 天前', d41f9e2: '2 周前', '3e8d1f0': '7 周前', '7b1c0aa': '3 个月前', '81c4ab7': '4 个月前' };
const BLAME_THREAD = { a3f91c2: 't1', '9b27e10': 't1', e41a77f: 't2', c8e5a03: 't3' };
const BLAME_COLOR = { 'zhang.wei': '#5b8cff', 'li.na': '#4cc38a', 'release-bot': '#8a8f98', 'Omni Agent': '#a98bff' };
// 手工指定的区间：[起始行, 结束行, 提交]；其余文件按提交历史确定性生成
const BLAME_RANGES = {
  'internal/refund/calc.go': [[1, 2, '81c4ab7'], [3, 7, '9b27e10'], [8, 9, 'd41f9e2'], [10, 18, '3e8d1f0'], [19, 27, '9b27e10'], [28, 31, 'd41f9e2'], [32, 99, '3e8d1f0']],
  'internal/refund/calc_test.go': [[1, 9, '3e8d1f0'], [10, 999, 'a3f91c2']],
};
const blameCommit = h => { const c = GIT.commits.find(x => x.h === h) || BLAME_OLD.find(x => x.h === h); return c ? { ...c, abs: c.abs || BLAME_ABS[h] || c.date, ago: BLAME_AGO[h] || c.date } : null; };
const WT = 'WT'; // 未提交的工作区改动

const blameCache = {};
function blameLines(path) {
  const src = FILES[path] ?? '';
  const key = path + '|' + src.length + '|' + DIFFS.length;
  if (blameCache[path]?.key === key) return blameCache[path].rows;
  const lines = src.split('\n'), n = lines.length, rows = new Array(n + 1).fill(null);
  const ranges = BLAME_RANGES[path];
  if (ranges) ranges.forEach(([a, b, h]) => { for (let i = a; i <= Math.min(b, n); i++) rows[i] = h; });
  const pool = [...GIT.commits, ...BLAME_OLD].filter(c => c.files?.includes(path)).map(c => c.h);
  if (!pool.length) pool.push('81c4ab7', '7b1c0aa', '0f3b6d9');
  let seed = [...path].reduce((s, ch) => (s * 31 + ch.charCodeAt(0)) >>> 0, 7);
  const rnd = () => (seed = (seed * 1103515245 + 12345) >>> 0) / 4294967296;
  for (let i = 1; i <= n;) {
    if (rows[i]) { i++; continue; }
    const len = 2 + Math.floor(rnd() * 6), h = i === 1 ? pool[pool.length - 1] : pool[Math.floor(rnd() * pool.length)];
    for (let j = i; j < i + len && j <= n; j++) if (!rows[j]) rows[j] = h;
    i += len;
  }
  const marks = vcsMarks(path);
  Object.entries(marks).forEach(([ln, m]) => { if (m === 'add' || m === 'mod') rows[+ln] = WT; });
  // 每段连续改动只在第一行（跳过空行）标记 first，供「所有行」模式使用
  const out = rows.map((h, i) => ({ h, first: false }));
  let last = null;
  for (let i = 1; i <= n; i++) { if (!lines[i - 1].trim()) continue; if (rows[i] !== last) { out[i].first = true; last = rows[i]; } }
  blameCache[path] = { key, rows: out };
  return out;
}
const blameDate = c => S.blame.dateFmt === 'abs' ? c.abs.slice(0, 10) : c.ago;
function blameText(h) {
  if (h === WT) return S.blame.agent ? 'Omni Agent · 未提交的更改' : '未提交的更改';
  const c = blameCommit(h); if (!c) return '';
  const head = [S.blame.author && c.author, S.blame.date && blameDate(c)].filter(Boolean).join('，');
  const tail = [S.blame.summary && c.msg, S.blame.hash && c.h].filter(Boolean).join(' · ');
  return [head, tail].filter(Boolean).join(' · ') || c.h;
}
const blameIsAgent = h => h === WT || !!blameCommit(h)?.agent;
function blameSpan(path, n) {
  if (!S.blame.on) return '';
  const r = blameLines(path)[n]; if (!r?.h) return '';
  const ai = S.blame.agent && blameIsAgent(r.h);
  return `<span class="blame ${r.first ? 'first' : ''} ${ai ? 'ai' : ''}" data-act="blameCard" data-line="${n}">${ai ? ic('sparkles') : ''}${esc(blameText(r.h))}</span>`;
}
const blameCls = () => S.blame.on ? (S.blame.scope === 'all' ? 'blame-all' : 'blame-cur') : '';
function applyBlame() {
  const cv = $('#codeView'); if (!cv) return;
  cv.classList.remove('blame-all', 'blame-cur'); const c = blameCls(); if (c) cv.classList.add(c);
  rerenderCode();
}
function setBlame(patch) { Object.assign(S.blame, patch); saveBlame(); applyBlame(); rerenderSettings(); }

/* ---------- 提交详情卡片 ---------- */
function blameCard(el) {
  const n = +el.dataset.line, path = S.activeFile, h = blameLines(path)[n]?.h; if (!h) return;
  closeMenu();
  const av = (name, color) => `<span class="bc-av" style="--c:${color}">${name === 'Omni Agent' ? ic('sparkles') : esc(name.slice(0, 1).toUpperCase())}</span>`;
  let html;
  if (h === WT) {
    const t = THREADS[0];
    html = `<div class="bc-head">${av('Omni Agent', BLAME_COLOR['Omni Agent'])}<div><b>Omni Agent</b><div class="muted sm">未提交的更改 · 工作区</div></div></div>
      <div class="bc-msg">在线程「${esc(t.title)}」中修改了这一行，尚未提交。</div>
      <div class="bc-meta">${ic('git-branch')}${esc(t.branch)}<span class="sep">·</span>${ic('bot')}${esc(prov(t.provider)?.name || t.provider)}</div>
      <div class="bc-acts"><button class="btn xs" data-act="blameDiff">${ic('git-compare')}查看差异</button><button class="btn xs" data-act="blameThread" data-t="${t.id}">${ic('message-square')}打开线程</button></div>`;
  } else {
    const c = blameCommit(h), tid = BLAME_THREAD[h], t = tid && THREADS.find(x => x.id === tid);
    html = `<div class="bc-head">${av(c.author, BLAME_COLOR[c.author] || '#8a8f98')}<div><b>${esc(c.author)}</b><div class="muted sm">${esc(c.abs)} · ${esc(c.ago)}</div></div><span class="sp"></span><code class="bc-hash">${c.h}</code><button class="icon-btn xs" data-act="blameCopy" data-h="${c.h}" data-tip="复制提交哈希">${ic('copy')}</button></div>
      <div class="bc-msg">${esc(c.msg)}</div>
      ${c.agent ? `<div class="bc-agent">${ic('sparkles')}由 Agent 提交${t ? `，来自线程「${esc(t.title)}」` : ''}</div>` : ''}
      ${c.files?.length ? `<div class="bc-meta">${ic('file-diff')}改动 ${c.files.length} 个文件：${c.files.map(f => esc(base(f))).join('、')}</div>` : ''}
      <div class="bc-acts"><button class="btn xs" data-act="blameLog" data-h="${c.h}">${ic('git-commit-horizontal')}在 Git 日志中显示</button>${t ? `<button class="btn xs" data-act="blameThread" data-t="${t.id}">${ic('message-square')}打开线程</button>` : ''}<button class="btn xs bc-ask" data-act="blameAsk" data-h="${c.h}" data-line="${n}">${ic('sparkles')}问 Agent 为什么这样写</button></div>`;
  }
  const m = frag(`<div class="menu blame-card" role="dialog">${html}</div>`);
  document.body.append(m); icons();
  placeMenu(m, el, {});
  S.menu = { el: m, idx: -1, rows: [], setIdx() { }, keepFocus: false };
}

/* ---------- 设置 ---------- */
function blameSettingsHTML() {
  const b = S.blame;
  const seg = (k, opts) => `<div class="seg">${opts.map(([v, l]) => `<button class="${b[k] === v ? 'active' : ''}" data-act="blameSet" data-k="${k}" data-v="${v}">${l}</button>`).join('')}</div>`;
  const sample = '9b27e10', ai = b.agent;
  return `<div class="set-sub">Git Blame</div>
    ${setRow('在代码行内显示 Git Blame', '在行尾显示最后修改这一行的作者、时间和提交信息，点击查看提交详情', sw(b.on, 'data-change="blameOn"'))}
    <div class="${b.on ? '' : 'set-off'}">
      ${setRow('显示范围', '「所有行」只在每段连续改动的第一行显示，减少干扰', seg('scope', [['cur', '仅光标所在行'], ['all', '所有行']]))}
      ${setRow('显示内容', '', `<div class="row gap">${[['author', '作者'], ['date', '时间'], ['summary', '提交信息'], ['hash', '提交哈希']].map(([k, l]) => `<label class="chk"><input type="checkbox" data-change="blameChk" data-k="${k}" ${b[k] ? 'checked' : ''}>${l}</label>`).join('')}</div>`)}
      ${setRow('时间格式', '', seg('dateFmt', [['rel', '相对时间'], ['abs', '绝对日期']]))}
      ${setRow('标记 Agent 编写的代码', 'Agent 的提交和尚未提交的 Agent 改动显示 ✦，详情中注明来源线程', sw(b.agent, 'data-change="blameChk" data-k="agent"'))}
      <div class="blame-prev"><div class="muted sm">预览</div><div class="code"><div class="ln cur"><span class="gut"><span class="lnum">27</span></span><span class="src">${hlLine('\trefund := o.PaidAmount.Mul(ratio).Round(2)', 'go')}<span class="blame ${ai ? 'ai' : ''}">${ai ? ic('sparkles') : ''}${esc(blameText(sample))}</span></span></div></div></div>
    </div>`;
}

/* ---------- 事件 ---------- */
Object.assign(ACT, {
  blameCard: el => blameCard(el),
  blameSet: el => setBlame({ [el.dataset.k]: el.dataset.v }),
  blameCopy: el => { closeMenu(); navigator.clipboard?.writeText(el.dataset.h).catch(() => { }); toast(`已复制 ${el.dataset.h}`, 'ok', 'copy'); },
  blameLog: el => {
    closeMenu(); const h = el.dataset.h;
    if (GIT.commits.some(c => c.h === h)) S.selCommit = h; else toast(`提交 ${h} 较早（${blameCommit(h).abs.slice(0, 10)}），Git 日志已定位到该提交（原型）`, 'info', 'git-commit-horizontal');
    setTool('git', true);
  },
  blameDiff: () => { closeMenu(); ACT.openDiff({ dataset: { file: S.activeFile } }); },
  blameThread: el => { closeMenu(); openThread(el.dataset.t); },
  blameAsk: el => {
    closeMenu();
    const c = blameCommit(el.dataset.h), n = +el.dataset.line, f = base(S.activeFile);
    if (!S.agentOpen) setAgent(true);
    if (S.view !== 'thread') setView('thread');
    sendMessage(`为什么 ${f}:${n} 这样写？结合提交 ${c.h} 解释`, [['git', c.h], ['file', `${f}:${n}`]], [
      { t: 'link', icon: 'git-commit-horizontal', tool: 'git', title: `读取提交 <b>${c.h}</b> 的完整差异与提交信息`, result: `${c.files?.length || 1} 个文件` },
      { t: 'text', text: `这一行来自 **${c.msg}**（${c.author}，${c.abs}）。\n- 该提交${c.agent ? '由 Agent 完成，' : ''}同时改动了 ${(c.files || [f]).map(x => '`' + base(x) + '`').join('、')}，这一行是其中的一部分\n- 写法的约束主要来自同一提交里的测试用例；修改前建议先运行相关测试，避免回归\n- 如果你打算改这里，我可以先列出所有调用方再给方案` },
    ]);
  },
});
Object.assign(CHG, {
  blameOn: el => { setBlame({ on: el.checked }); toast(el.checked ? '已开启行内 Git Blame' : '已关闭行内 Git Blame', 'info', 'git-commit-horizontal'); },
  blameChk: el => setBlame({ [el.dataset.k]: el.checked }),
});
KEYMAP.push({ id: 'toggleBlame', cat: '版本控制', label: '切换行内 Git Blame', mac: '', win: '', run: () => { setBlame({ on: !S.blame.on }); toast(S.blame.on ? '已开启行内 Git Blame（可在 设置 › 编辑器 中调整）' : '已关闭行内 Git Blame', 'info', 'git-commit-horizontal'); } });
