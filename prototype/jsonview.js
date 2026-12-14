/* ================= JSON 查看器 =================
 * 数据库结果里的 json / jsonb 列（以及 HTTP 响应体）在弹框中格式化展开，参照 DataGrip 的值查看器：
 *   · 树：按层级折叠，键和值按类型着色；选中节点后，底部显示 JSONPath 和对应数据库的 SQL 取值表达式
 *   · 表格：对象数组按键展开成列，对象显示为「键 / 值 / 类型」；点击嵌套的单元格继续下钻
 *   · 文本：格式化后的 JSON，带行号和高亮
 *   · 搜索键或值，自动展开命中节点的上级，⏎ / ⇧⏎ 在命中之间跳转
 *   · ⌥↑ / ⌥↓ 切到同一列的上一行 / 下一行，展开状态保持（同一列的结构通常一致）
 *   · 值是「JSON 字符串」（被二次编码的 JSON）时可以就地解析展开 */
'use strict';

const JV = { mode: 'tree', q: '', open: new Set(), sel: '$', ctx: null, val: null, idx: {}, parsed: new Set() };

// 单元格的值是否是 JSON：对象 / 数组，或者以 { [ 开头且能解析的字符串
function jsonOf(v) {
  if (v && typeof v === 'object') return v;
  if (typeof v === 'string' && /^\s*[[{]/.test(v)) { try { const o = JSON.parse(v); if (o && typeof o === 'object') return o; } catch { } }
  return undefined;
}
const jvType = v => v === null ? 'null' : Array.isArray(v) ? 'array' : typeof v;
const jvBox = v => v !== null && typeof v === 'object';
const jvIdent = k => /^[A-Za-z_$][\w$]*$/.test(k);
const jvChild = (p, k) => typeof k === 'number' ? `${p}[${k}]` : jvIdent(k) ? `${p}.${k}` : `${p}[${JSON.stringify(k)}]`;
const jvPathOf = segs => segs.reduce(jvChild, '$');
const jvSize = v => Array.isArray(v) ? v.length : Object.keys(v).length;
const jvBadge = v => Array.isArray(v) ? `[${v.length}]` : `{${Object.keys(v).length}}`;
function jvPreview(v, max = 56) { const s = JSON.stringify(v); return s.length > max ? s.slice(0, max - 1) + '…' : s; }
function jvHl(s) { // 转义并标出搜索命中
  s = String(s); if (!JV.q) return esc(s);
  const re = new RegExp(JV.q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi'); let out = '', i = 0;
  s.replace(re, (m, at) => { out += esc(s.slice(i, at)) + `<mark>${esc(m)}</mark>`; i = at + m.length; return m; });
  return out + esc(s.slice(i));
}

/* ---------- 数据 ---------- */
function jvIndex(v, p = '$', segs = []) {
  JV.idx[p] = { v, segs };
  if (Array.isArray(v)) v.forEach((x, i) => jvIndex(x, jvChild(p, i), [...segs, i]));
  else if (jvBox(v)) Object.entries(v).forEach(([k, x]) => jvIndex(x, jvChild(p, k), [...segs, k]));
}
function jvLoad(fresh) {
  const c = JV.ctx;
  const raw = c.rows ? c.rows[c.r][c.c] : c.value;
  JV.val = raw == null ? null : structuredClone(jsonOf(raw) ?? raw);
  JV.idx = {}; JV.parsed = new Set();
  if (JV.val != null) jvIndex(JV.val);
  const shallow = Object.keys(JV.idx).filter(p => jvBox(JV.idx[p].v) && JV.idx[p].segs.length < 2);
  if (fresh) { JV.open = new Set(shallow); JV.sel = '$'; } else shallow.forEach(p => JV.open.add(p)); // 切换行时保留展开状态，并展开新出现的浅层节点
  if (!JV.idx[JV.sel]) JV.sel = '$';
}
const jvAnc = p => { const s = JV.idx[p]?.segs || []; return s.map((_, i) => jvPathOf(s.slice(0, i))); };
function jvHits() {
  if (!JV.q) return [];
  const q = JV.q.toLowerCase();
  return Object.keys(JV.idx).filter(p => {
    const { v, segs } = JV.idx[p], k = segs[segs.length - 1];
    return (typeof k === 'string' && k.toLowerCase().includes(q)) || (!jvBox(v) && String(v).toLowerCase().includes(q));
  });
}
// 对应数据库方言的取值表达式：PG  ext->'operator'->>'name'；MySQL  ext->>'$.operator.name'；ClickHouse  JSONExtractString(ext, 'operator', 'name')
function jvSql(p) {
  const c = JV.ctx, n = JV.idx[p]; if (!c.col || !n) return '';
  const segs = n.segs, leaf = !jvBox(n.v), col = c.col;
  if (!segs.length) return col;
  if (c.dialect === 'mysql') return `${col}${leaf ? '->>' : '->'}'$${segs.map(k => typeof k === 'number' ? `[${k}]` : jvIdent(k) ? '.' + k : `."${k}"`).join('')}'`;
  if (c.dialect === 'ch') return `JSONExtract${leaf ? (typeof n.v === 'number' ? 'Float' : typeof n.v === 'boolean' ? 'Bool' : 'String') : 'Raw'}(${col}, ${segs.map(k => typeof k === 'number' ? k + 1 : `'${k}'`).join(', ')})`;
  return col + segs.map((k, i) => `${i === segs.length - 1 && leaf ? '->>' : '->'}${typeof k === 'number' ? k : `'${String(k).replace(/'/g, "''")}'`}`).join('');
}

/* ---------- 打开 ---------- */
// ctx：{ title, value } 或 { rows, cols, types, r, c, col, dialect, rowLabel }
function openJsonViewer(ctx) {
  JV.ctx = ctx; JV.q = '';
  jvLoad(true);
  openDialog({ title: ctx.title || 'JSON 查看器', icon: 'braces', width: 860, body: `<div class="jv" id="jv">${jvShellHTML()}</div>` });
  jvPaint();
}
function openJsonCell(r, c) {
  const res = S.dbResult; if (!res) return;
  const src = DB.sources.find(s => s.id === S.dbSrc) || DB.sources[0];
  const dialect = /MySQL/.test(src.type) ? 'mysql' : /ClickHouse/.test(src.type) ? 'ch' : 'pg';
  openJsonViewer({ title: 'JSON 查看器', rows: res.rows, cols: res.cols, types: res.types || [], r, c, col: res.cols[c], dialect, src: src.name });
}
const jvJsonCols = () => { const c = JV.ctx; return c.rows ? c.cols.map((_, j) => j).filter(j => /json/i.test(c.types[j] || '') || c.rows.some(row => jsonOf(row[j]) !== undefined)) : []; };
function jvShellHTML() {
  const c = JV.ctx, jc = jvJsonCols();
  const ctxBar = c.rows ? `<div class="jv-ctx">
      ${jc.length > 1 ? `<div class="seg sm">${jc.map(j => `<button class="${j === c.c ? 'active' : ''}" data-act="jvCol" data-c="${j}">${ic('braces')}${esc(c.cols[j])}</button>`).join('')}</div>` : `<code class="jv-col">${esc(c.col)}</code>`}
      ${c.types[c.c] ? `<span class="tag mono">${esc(c.types[c.c])}</span>` : ''}<span class="muted sm" id="jvRowInfo"></span>
      <span class="sp"></span><span class="muted sm">${esc(c.src || '')}</span>
      <button class="icon-btn sm" data-act="jvRow" data-d="-1" data-tip="上一行  ⌥↑">${ic('chevron-up')}</button><button class="icon-btn sm" data-act="jvRow" data-d="1" data-tip="下一行  ⌥↓">${ic('chevron-down')}</button></div>` : '';
  return `${ctxBar}<div class="jv-bar">
      <div class="seg sm">${[['tree', '树', 'list-tree'], ['table', '表格', 'table'], ['text', '文本', 'file-json']].map(([k, l, i]) => `<button class="${JV.mode === k ? 'active' : ''}" data-act="jvMode" data-m="${k}">${ic(i)}${l}</button>`).join('')}</div>
      <div class="input-ic sm jv-search">${ic('search')}<input id="jvQ" data-input="jvSearch" placeholder="搜索键或值" spellcheck="false" autocomplete="off"></div><span class="muted sm jv-hits" id="jvHits"></span>
      <span class="sp"></span>
      <button class="icon-btn sm" data-act="jvAll" data-v="1" data-tip="全部展开">${ic('chevrons-up-down')}</button><button class="icon-btn sm" data-act="jvAll" data-v="0" data-tip="全部折叠">${ic('chevrons-down-up')}</button>
      <button class="btn xs ghost" data-act="jvCopyMenu">${ic('copy')}复制${ic('chevron-down')}</button></div>
    <div class="jv-body" id="jvBody" tabindex="0"></div>
    <div class="jv-foot" id="jvFoot"></div>`;
}
function jvPaint(scroll) {
  const b = $('#jvBody'); if (!b) return;
  const c = JV.ctx, hits = jvHits();
  hits.forEach(p => jvAnc(p).forEach(a => JV.open.add(a)));
  if (c.rows) $('#jvRowInfo').innerHTML = `第 ${c.r + 1} / ${c.rows.length} 行 · ${esc(c.cols[0])} = ${esc(String(c.rows[c.r][0]))}`;
  $('#jvHits').textContent = JV.q ? (hits.length ? `${Math.max(1, hits.indexOf(JV.sel) + 1)} / ${hits.length}` : '无匹配') : '';
  $$('#jv .jv-bar .seg button').forEach(x => x.classList.toggle('active', x.dataset.m === JV.mode));
  $$('#jv [data-act="jvAll"]').forEach(x => { x.hidden = JV.mode !== 'tree'; });
  b.innerHTML = JV.val == null ? `<div class="jv-empty">${ic('circle-slash')}<span>这一行的 <code>${esc(c.col || '值')}</code> 是 NULL</span></div>`
    : !jvBox(JV.val) ? `<div class="jv-empty"><span class="jv-v t-${jvType(JV.val)}">${esc(JSON.stringify(JV.val))}</span></div>`
    : JV.mode === 'table' ? jvTableHTML() : JV.mode === 'text' ? jvTextHTML() : jvTreeHTML();
  $('#jvFoot').innerHTML = jvFootHTML();
  icons();
  if (scroll) b.querySelector('.jv-row.sel, .jv-tl.hit')?.scrollIntoView({ block: 'nearest' });
}

/* ---------- 树 ---------- */
function jvTreeHTML() {
  const hits = new Set(jvHits()), out = [];
  const walk = (v, p, key, d) => {
    const t = jvType(v), box = jvBox(v), n = box ? jvSize(v) : 0, open = box && JV.open.has(p);
    const kh = key === undefined ? '' : (typeof key === 'number' ? `<span class="jv-i">${key}</span>` : `<span class="jv-k">${jvHl(key)}</span>`) + '<span class="jv-c">:</span>';
    const parsed = JV.parsed.has(p) ? `<span class="jv-tag" data-tip="原值是 JSON 字符串，这里只在查看器中解析展开">已解析</span>` : '';
    const strJson = t === 'string' && jsonOf(v) !== undefined ? `<button class="jv-tag act" data-act="jvParse" data-p="${esc(p)}" data-tip="这是被编码成字符串的 JSON，点击解析展开">解析 JSON</button>` : '';
    const body = box
      ? `<span class="jv-br">${t === 'array' ? '[' : '{'}</span>${open && n ? '' : `${n ? `<span class="jv-sum">${esc(jvPreview(v, 64).slice(1, -1))}</span>` : ''}<span class="jv-br">${t === 'array' ? ']' : '}'}</span>`}<span class="jv-n">${t === 'array' ? `${n} 项` : `${n} 个键`}</span>${parsed}`
      : `<span class="jv-v t-${t}">${jvHl(t === 'string' ? JSON.stringify(v) : String(v))}</span>${strJson}`;
    out.push(`<div class="jv-row ${p === JV.sel ? 'sel' : ''} ${hits.has(p) ? 'hit' : ''}" data-act="jvSel" data-p="${esc(p)}" style="--d:${d}"><span class="jv-tg" ${box && n ? `data-act="jvToggle" data-p="${esc(p)}"` : ''}>${box && n ? ic(open ? 'chevron-down' : 'chevron-right') : ''}</span>${kh}${body}</div>`);
    if (!open || !n) return;
    (Array.isArray(v) ? v.map((x, i) => [i, x]) : Object.entries(v)).forEach(([k, x]) => walk(x, jvChild(p, k), k, d + 1));
    out.push(`<div class="jv-row jv-close" style="--d:${d}"><span class="jv-tg"></span><span class="jv-br">${t === 'array' ? ']' : '}'}</span></div>`);
  };
  walk(JV.val, '$', undefined, 0);
  return `<div class="jv-tree">${out.join('')}</div>`;
}

/* ---------- 表格（显示选中的容器节点，点击嵌套单元格下钻） ---------- */
function jvTableHTML() {
  let p = JV.sel; while (p !== '$' && !jvBox(JV.idx[p]?.v)) p = jvAnc(p).pop() || '$';
  const v = JV.idx[p].v, segs = JV.idx[p].segs;
  const crumbs = [['$', '$'], ...segs.map((k, i) => [jvPathOf(segs.slice(0, i + 1)), typeof k === 'number' ? `[${k}]` : k])];
  const cell = (x, cp) => jvBox(x) ? `<button class="jv-nest" data-act="jvDrill" data-p="${esc(cp)}" data-tip="${esc(jvPreview(x, 120))}">${jvBadge(x)} ${esc(jvPreview(x, 28))}</button>` : `<span class="jv-v t-${jvType(x)}">${jvHl(typeof x === 'string' ? x : String(x))}</span>`;
  let head, rows;
  const objs = Array.isArray(v) && v.length && v.every(x => jvBox(x) && !Array.isArray(x));
  if (objs) {
    const keys = [...new Set(v.flatMap(Object.keys))];
    head = `<th class="rn">#</th>${keys.map(k => `<th>${jvHl(k)}</th>`).join('')}`;
    rows = v.map((o, i) => `<tr><td class="rn">${i}</td>${keys.map(k => `<td>${k in o ? cell(o[k], jvChild(jvChild(p, i), k)) : '<span class="muted">—</span>'}</td>`).join('')}</tr>`).join('');
  } else if (Array.isArray(v)) {
    head = '<th class="rn">#</th><th>值</th><th>类型</th>';
    rows = v.map((x, i) => `<tr><td class="rn">${i}</td><td>${cell(x, jvChild(p, i))}</td><td class="muted">${jvType(x)}</td></tr>`).join('');
  } else {
    head = '<th>键</th><th>值</th><th>类型</th>';
    rows = Object.entries(v).map(([k, x]) => `<tr><td class="jv-k">${jvHl(k)}</td><td>${cell(x, jvChild(p, k))}</td><td class="muted">${jvType(x)}</td></tr>`).join('');
  }
  return `<div class="jv-crumbs">${crumbs.map(([cp, l], i) => `${i ? ic('chevron-right', 'cr-sep') : ''}<button class="${cp === p ? 'cur' : ''}" data-act="jvDrill" data-p="${esc(cp)}">${esc(String(l))}</button>`).join('')}<span class="sp"></span><span class="muted sm">${objs ? `${v.length} 行 · 按键展开成列` : Array.isArray(v) ? `${v.length} 项` : `${jvSize(v)} 个键`}</span></div>
    <div class="jv-tblwrap"><table class="grid jv-tbl"><thead><tr>${head}</tr></thead><tbody>${rows || `<tr><td colspan="3" class="muted">空${Array.isArray(v) ? '数组' : '对象'}</td></tr>`}</tbody></table></div>`;
}

/* ---------- 文本 ---------- */
function jvTextHTML() {
  const q = JV.q.toLowerCase();
  return `<div class="jv-text">${JSON.stringify(JV.val, null, 2).split('\n').map((l, i) => `<div class="jv-tl ${q && l.toLowerCase().includes(q) ? 'hit' : ''}"><span class="jv-ln">${i + 1}</span><span class="jv-src">${hlLine(l, 'json')}</span></div>`).join('')}</div>`;
}

/* ---------- 底部：路径与 SQL 表达式 ---------- */
function jvFootHTML() {
  const n = JV.idx[JV.sel]; if (!n) return '';
  const sql = jvSql(JV.sel), leaf = !jvBox(n.v);
  const info = leaf ? `${jvType(n.v)}${typeof n.v === 'string' ? ` · ${n.v.length} 个字符` : ''}` : `${jvType(n.v)} · ${jvSize(n.v)} ${Array.isArray(n.v) ? '项' : '个键'}`;
  return `<span class="muted">路径</span><code class="jv-path" data-tip="JSONPath">${esc(JV.sel)}</code><button class="icon-btn xs" data-act="jvCopy" data-k="path" data-tip="复制 JSONPath">${ic('copy')}</button>
    ${sql ? `<span class="muted">SQL</span><code class="jv-path">${esc(sql)}</code><button class="icon-btn xs" data-act="jvCopy" data-k="sql" data-tip="复制 SQL 取值表达式">${ic('copy')}</button>` : ''}
    <span class="sp"></span><span class="muted sm">${info}</span>
    ${sql && leaf && n.v !== null && n.segs.length ? `<button class="btn xs ghost" data-act="jvFilter" data-tip="在查询的 WHERE 中加上这个条件并重新执行">${ic('list-filter')}按此值筛选</button>` : ''}`;
}

/* ---------- 动作 ---------- */
function jvCopyText(kind) {
  const n = JV.idx[JV.sel];
  const t = { pretty: () => JSON.stringify(JV.val, null, 2), compact: () => JSON.stringify(JV.val), node: () => jvBox(n.v) ? JSON.stringify(n.v, null, 2) : String(n.v), path: () => JV.sel, sql: () => jvSql(JV.sel) }[kind]();
  navigator.clipboard?.writeText(t).catch(() => { });
  toast({ pretty: '已复制格式化的 JSON', compact: '已复制压缩的 JSON', node: '已复制选中节点的值', path: `已复制 JSONPath <code>${esc(t)}</code>`, sql: `已复制 <code>${esc(t)}</code>` }[kind], 'ok', 'copy');
}
function jvMove(d) { // ↑↓ 在可见节点间移动
  const rows = $$('#jvBody .jv-row[data-p]'), i = rows.findIndex(r => r.dataset.p === JV.sel);
  const nx = rows[Math.min(rows.length - 1, Math.max(0, i + d))]; if (!nx) return;
  JV.sel = nx.dataset.p; jvPaint(true);
}
Object.assign(ACT, {
  jsonCell: el => openJsonCell(+el.dataset.r, +el.dataset.c),
  jvMode: el => { JV.mode = el.dataset.m; jvPaint(true); },
  jvSel: el => { JV.sel = el.dataset.p; jvPaint(); },
  jvToggle: el => { const p = el.dataset.p; JV.open.has(p) ? JV.open.delete(p) : JV.open.add(p); JV.sel = p; jvPaint(); },
  jvAll: el => { JV.open = el.dataset.v === '1' ? new Set(Object.keys(JV.idx).filter(p => jvBox(JV.idx[p].v))) : new Set(['$']); if (el.dataset.v !== '1' && !JV.open.has(JV.sel)) JV.sel = '$'; jvPaint(); },
  jvDrill: el => { JV.sel = el.dataset.p; jvAnc(JV.sel).forEach(a => JV.open.add(a)); if (jvBox(JV.idx[JV.sel]?.v)) JV.open.add(JV.sel); jvPaint(); },
  jvParse: el => {
    const p = el.dataset.p, n = JV.idx[p], o = jsonOf(n.v); if (!o) return;
    const segs = n.segs, parent = segs.length ? JV.idx[jvPathOf(segs.slice(0, -1))].v : null;
    if (parent) parent[segs[segs.length - 1]] = o; else JV.val = o;
    const keep = new Set(JV.parsed); JV.idx = {}; jvIndex(JV.val); JV.parsed = keep; JV.parsed.add(p);
    JV.open.add(p); JV.sel = p; jvPaint();
  },
  jvRow: el => jvRowStep(+el.dataset.d),
  jvCol: el => { JV.ctx.c = +el.dataset.c; JV.ctx.col = JV.ctx.cols[JV.ctx.c]; jvLoad(true); $('#jv').innerHTML = jvShellHTML(); const q = $('#jvQ'); if (q) q.value = JV.q; jvPaint(); },
  jvCopy: el => jvCopyText(el.dataset.k),
  jvCopyMenu: el => openMenu(el, [
    { icon: 'file-json', label: '复制格式化的 JSON', run: () => jvCopyText('pretty') },
    { icon: 'minimize-2', label: '复制压缩的 JSON', run: () => jvCopyText('compact') },
    { sep: true },
    { icon: 'mouse-pointer-2', label: '复制选中节点的值', run: () => jvCopyText('node') },
    { icon: 'route', label: '复制 JSONPath', hint: JV.sel, run: () => jvCopyText('path') },
    JV.ctx.col && { icon: 'database', label: '复制 SQL 取值表达式', run: () => jvCopyText('sql') },
  ].filter(Boolean), { width: 260 }),
  jvFilter: () => {
    const n = JV.idx[JV.sel], expr = jvSql(JV.sel), lit = typeof n.v === 'string' ? `'${n.v.replace(/'/g, "''")}'` : String(n.v);
    const cond = typeof n.v === 'string' || JV.ctx.dialect === 'ch' ? `${expr} = ${lit}` : JV.ctx.dialect === 'mysql' ? `${expr} = ${lit}` : `(${expr})::${typeof n.v === 'number' ? 'numeric' : 'boolean'} = ${lit}`;
    const lines = S.sql.replace(/\s+$/, '').split('\n'), at = lines.findIndex(l => /^\s*(ORDER BY|GROUP BY|LIMIT)\b/i.test(l));
    const hasWhere = lines.some(l => /^\s*WHERE\b/i.test(l)), add = `  ${hasWhere ? 'AND' : 'WHERE'} ${cond}`;
    at < 0 ? lines.push(add) : lines.splice(at, 0, add);
    (S.dbFilters ||= []).push({ expr, c: JV.ctx.c, col: JV.ctx.col, segs: n.segs, v: n.v });
    S.sql = lines.join('\n'); closeOverlay('dialog'); setTool('database', true); refreshTool('database');
    toast(`已加上条件 <code>${esc(cond)}</code>，正在重新执行`, 'ok', 'list-filter');
    runSql();
  },
});
function jvRowStep(d) {
  const c = JV.ctx; if (!c?.rows) return;
  const r = c.r + d; if (r < 0 || r >= c.rows.length) return;
  c.r = r; jvLoad(false); jvPaint(true);
}
INPUTS.jvSearch = el => {
  JV.q = el.value.trim();
  const hits = jvHits(); if (hits.length && !hits.includes(JV.sel)) JV.sel = hits[0];
  jvPaint(true);
};
document.addEventListener('keydown', e => {
  if (!$('#jv') || !isOpen('dialog')) return;
  const inQ = e.target.id === 'jvQ';
  if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) { e.preventDefault(); jvRowStep(e.key === 'ArrowUp' ? -1 : 1); return; }
  if (inQ && e.key === 'Enter') { e.preventDefault(); const h = jvHits(); if (!h.length) return; const i = h.indexOf(JV.sel); JV.sel = h[(i + (e.shiftKey ? -1 : 1) + h.length) % h.length]; jvPaint(true); return; }
  if (JV.mode !== 'tree' || (e.target.matches?.('input, textarea') && !inQ)) return;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); jvMove(e.key === 'ArrowDown' ? 1 : -1); return; }
  if (inQ) return;
  const n = JV.idx[JV.sel]; if (!n) return;
  if (e.key === 'ArrowRight' && jvBox(n.v)) { e.preventDefault(); if (!JV.open.has(JV.sel)) { JV.open.add(JV.sel); jvPaint(); } else jvMove(1); }
  if (e.key === 'ArrowLeft') { e.preventDefault(); if (jvBox(n.v) && JV.open.has(JV.sel)) JV.open.delete(JV.sel); else JV.sel = jvAnc(JV.sel).pop() || '$'; jvPaint(true); }
});
