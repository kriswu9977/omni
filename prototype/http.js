/* ================= HTTP 客户端：环境、请求前缀与变量 =================
 * 参照 JetBrains HTTP Client：
 *   - 每个环境有「请求前缀」：以 / 开头的相对 URL 自动拼接；以 http(s):// 或 {{变量}} 开头的保持原样
 *   - 公共变量写入 http-client.env.json（$shared），机密变量写入 http-client.private.env.json，真实值在系统钥匙串
 *   - 变量优先级：动态变量 › 运行时变量（client.global.set）› 文件变量（@name = value）› 环境变量 › 公共变量
 * 环境与变量持久化到 localStorage 'omni.http.v1'；运行时变量只在本次会话有效。
 */
'use strict';

const HTTP_FILE = 'api/orders.http';   // 默认打开的文件
// 当前项目中的 .http 文件；HTTP 客户端左侧的文件树按目录或按文件列出它们
const httpFiles = () => projFiles().filter(f => f.endsWith('.http') && FILES[f] != null).sort();
function httpFile() { const fs = httpFiles(); if (!fs.includes(S.httpFile)) S.httpFile = fs.includes(HTTP_FILE) ? HTTP_FILE : fs[0] || null; return S.httpFile; }
const HTTP_LAST = {};             // 每个文件最近一次的响应：切换文件时保留
const HTTP_STAT = {};             // 每个请求最近一次的状态：'文件#序号' -> { status, time }
const httpRespFor = (file, i) => file === HTTP_FILE ? HTTP_RESP[i] || HTTP_RESP[HTTP_RESP.length - 1]
  : HTTP_RESP_BY_FILE[file]?.[i] || { status: 200, text: 'OK', time: 18, size: '64 B', headers: [['Content-Type', 'application/json']], body: { ok: true } };
const HTTP_KEY = 'omni.http.v1';
// 变量行：[名称, 值, 机密, 说明]
const HTTP_SEED = {
  env: 'dev',
  shared: [['apiVersion', 'v1', false, 'API 版本'], ['tenant', 'acme', false, '默认租户']],
  envs: [
    { id: 'local', name: 'local', color: '#8a8f98', prefix: 'http://localhost:8080', prod: false,
      vars: [['token', 'local-dev-token', true, '本地签发'], ['paymentHost', 'http://localhost:9090', false, '支付网关']] },
    { id: 'dev', name: 'dev', color: '#5b8cff', prefix: 'https://dev-api.acme.internal/order', prod: false,
      vars: [['token', 'eyJhbGciOiJIUzI1NiJ9.dev', true, '测试账号 Token'], ['tenant', 'acme-dev', false, '覆盖公共变量'], ['paymentHost', 'https://pay.dev.acme.internal', false, '支付网关']] },
    { id: 'staging', name: 'staging', color: '#e6b450', prefix: 'https://staging-gw.example.com/order-service', prod: false,
      vars: [['token', 'eyJhbGciOiJIUzI1NiJ9.stg', true, ''], ['paymentHost', 'https://pay-staging.example.com', false, '支付网关']] },
    { id: 'prod', name: 'prod', color: '#f2646a', prefix: 'https://api.example.com/order-service', prod: true,
      vars: [['token', 'eyJhbGciOiJIUzI1NiJ9.prod', true, '只读账号'], ['paymentHost', 'https://pay.example.com', false, '支付网关']] },
  ],
};
const HTTP_COLORS = ['#8a8f98', '#5b8cff', '#4cc38a', '#e6b450', '#f0883e', '#a98bff', '#f2646a'];
let HTTP = structuredClone(HTTP_SEED);
const HTTP_RT = {};             // 运行时变量：name -> { v, from, at }

function httpLoad() {
  try {
    const d = JSON.parse(localStorage.getItem(HTTP_KEY) || 'null');
    const okRows = a => Array.isArray(a) && a.every(r => Array.isArray(r) && typeof r[0] === 'string');
    if (d && d.v === 1 && okRows(d.shared) && Array.isArray(d.envs) && d.envs.length
      && d.envs.every(e => e && typeof e.id === 'string' && typeof e.prefix === 'string' && okRows(e.vars))) {
      HTTP = { env: d.env, shared: d.shared, envs: d.envs };
    }
  } catch { /* 损坏的数据回退到默认 */ }
  if (!HTTP.envs.some(e => e.id === HTTP.env)) HTTP.env = HTTP.envs[0].id;
}
function httpSave() { try { localStorage.setItem(HTTP_KEY, JSON.stringify({ v: 1, ...HTTP })); } catch { } }
const httpEnv = (id = HTTP.env, src = HTTP) => src.envs.find(e => e.id === id) || src.envs[0];

/* ---------- 解析 .http 文件 ---------- */
const HTTP_METHOD = /^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\s+(\S+)/;
function httpParse(src = FILES[httpFile()] || '') {
  const fileVars = {}, reqs = []; let cur = null, inScript = false, inBody = false;
  src.split('\n').forEach((l, i) => {
    const n = i + 1;
    if (/^###/.test(l)) { cur = { name: l.replace(/^###\s*/, '').trim() || `请求 ${reqs.length + 1}`, line: n, headers: [], body: [], script: [] }; inScript = inBody = false; reqs.push(cur); return; }
    const fv = l.match(/^@([\w.-]+)\s*=\s*(.*)$/);
    if (fv) { fileVars[fv[1]] = { v: fv[2].trim(), line: n }; return; }
    if (!cur) return;
    if (inScript) { if (/^\s*%}/.test(l)) inScript = false; else cur.script.push(l); return; }
    if (/^>\s*\{%/.test(l)) { inScript = !/%}\s*$/.test(l); return; }
    const m = l.match(HTTP_METHOD);
    if (m && !cur.method) { cur.method = m[1]; cur.url = m[2]; cur.reqLine = n; return; }
    if (!cur.method || /^\s*(#|\/\/)/.test(l)) return;
    if (!inBody) {
      if (!l.trim()) { inBody = true; return; }
      const h = l.match(/^([\w-]+):\s*(.*)$/); if (h) cur.headers.push([h[1], h[2]]);
    } else if (l.trim() || cur.body.length) cur.body.push(l);
  });
  reqs.forEach(r => {
    while (r.body.length && !r.body[r.body.length - 1].trim()) r.body.pop();
    r.sets = [...r.script.join('\n').matchAll(/client\.global\.set\(\s*"(\w+)"\s*,\s*response\.body\.([\w.]+)\s*\)/g)].map(m => [m[1], m[2]]);
  });
  return { reqs: reqs.filter(r => r.method), fileVars };
}
// 哪个请求的响应脚本会设置这个变量
const httpProducer = (name, P = httpParse()) => P.reqs.find(r => r.sets.some(s => s[0] === name))?.name || '';

/* ---------- 变量解析 ---------- */
const HTTP_DYN = {
  $uuid: () => (crypto.randomUUID ? crypto.randomUUID() : '7f3c9b2e-41aa-4c1e-9d0f-2b1c8e7a0d55'),
  $timestamp: () => String(Math.floor(Date.now() / 1000)),
  $isoTimestamp: () => new Date().toISOString(),
  $randomInt: () => String(Math.floor(Math.random() * 1000)),
};
// 作用域：后写入的覆盖先写入的
function httpScope(envId = HTTP.env, fileVars = httpParse().fileVars, src = HTTP) {
  const env = httpEnv(envId, src), out = {};
  src.shared.forEach(([k, v, s, d]) => { if (k) out[k] = { v, secret: !!s, src: '公共变量', where: '__shared', desc: d }; });
  env.vars.forEach(([k, v, s, d]) => { if (k) out[k] = { v, secret: !!s, src: `${env.name} 环境${s ? '（机密）' : ''}`, where: env.id, desc: d }; });
  Object.entries(fileVars).forEach(([k, o]) => { out[k] = { v: o.v, secret: false, src: `文件变量 · 第 ${o.line} 行`, where: '__file' }; });
  Object.entries(HTTP_RT).forEach(([k, o]) => { out[k] = { v: o.v, secret: false, src: `运行时变量 ·「${o.from}」`, where: '__runtime' }; });
  return out;
}
function httpResolve(str, scope, mask) {
  const missing = [];
  const text = str.replace(/\{\{\s*(\$?[\w.-]+)\s*\}\}/g, (all, k) => {
    if (k.startsWith('$')) { if (HTTP_DYN[k]) return HTTP_DYN[k](); missing.push(k); return all; }
    const o = scope[k];
    if (!o || o.v === '') { missing.push(k); return all; }
    return mask && o.secret ? '••••••' : o.v;
  });
  return { text, missing };
}
// 相对 URL（以 / 开头）拼接环境的请求前缀
function httpUrl(url, env, scope, mask) {
  const r = httpResolve(url, scope, mask), rel = url.startsWith('/');
  const prefix = rel ? env.prefix.replace(/\/+$/, '') : '';
  return { ...r, prefix, full: prefix + r.text };
}

/* ---------- 语法高亮（编辑器与 HTTP 工具窗口共用） ---------- */
function httpVarSpan(name, scope, P) {
  const dyn = name.startsWith('$'), o = dyn ? null : scope[name], ok = dyn ? !!HTTP_DYN[name] : !!(o && o.v !== '');
  const cls = dyn ? (ok ? 'hv-dyn' : 'hv-miss') : ok ? (o.secret ? 'hv-sec' : 'hv-ok') : 'hv-miss';
  const prod = !dyn && !ok ? httpProducer(name, P) : '';
  const tip = dyn ? (ok ? `${name} · 动态变量，每次发送时生成` : `未知的动态变量 ${name}`)
    : ok ? `${name} = ${o.secret ? '••••••（系统钥匙串）' : o.v} · ${o.src}`
    : `${name} 未定义 · ${prod ? `运行「${prod}」后由响应脚本设置` : '点击在当前环境中定义'}`;
  return `<span class="hv ${cls}" data-act="hvOpen" data-var="${esc(name)}" data-tip="${esc(tip)}">{{${esc(name)}}}</span>`;
}
function httpHL(line, ctx) {
  const P = ctx?.P || httpParse(), scope = ctx?.scope || httpScope(HTTP.env, P.fileVars), env = ctx?.env || httpEnv();
  const vars = html => html.replace(/\{\{\s*(\$?[\w.-]+)\s*\}\}/g, (a, k) => httpVarSpan(k, scope, P));
  if (/^###/.test(line)) return `<span class="t-com b">${esc(line)}</span>`;
  if (/^\s*(#|\/\/)/.test(line)) return `<span class="t-com">${esc(line)}</span>`;
  if (/^>\s*\{%|^\s*%}/.test(line)) return `<span class="t-kw">${esc(line)}</span>`;
  if (/^\s+client\./.test(line)) return tokenize(line, [[/^"(?:[^"\\]|\\.)*"/, 't-str'], [/^(client|response)\b/, 't-kw'], [/^[A-Za-z_]\w*(?=\()/, 't-fn'], [/^[A-Za-z_]\w*/, 't-field']]);
  let m = line.match(/^(@[\w.-]+)(\s*=\s*)(.*)$/);
  if (m) return `<span class="t-kw">${esc(m[1])}</span>${esc(m[2])}${vars(`<span class="t-str">${esc(m[3])}</span>`)}`;
  m = line.match(/^(GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)(\s+)(\S+)(.*)$/);
  if (m) {
    const pfx = m[3].startsWith('/') ? `<span class="hv-pfx" data-act="hvOpen" data-env="${esc(env.id)}" data-tip="${esc(`「${env.name}」环境的请求前缀 · 点击修改`)}">${esc(env.prefix.replace(/\/+$/, ''))}</span>` : '';
    return `<span class="t-kw">${m[1]}</span>${m[2]}${pfx}${vars(tokenize(m[3], [[/^\{\{\s*\$?[\w.-]+\s*\}\}/, ''], [/^[^{]+/, 't-url']]))}${esc(m[4])}`;
  }
  m = line.match(/^([\w-]+)(:)(.*)$/);
  if (m) return `<span class="t-field">${esc(m[1])}</span>${m[2]}${vars(esc(m[3]))}`;
  return vars(tokenize(line, JSON_RULES));
}

/* ---------- 工具窗口 ---------- */
const httpEnvPill = env => `<button class="pill hv-envpill ${env.prod ? 'prod' : ''}" data-act="httpEnv" style="--c:${env.color}" data-tip="切换环境（http-client.env.json）"><span class="env-dot"></span><b>${esc(env.name)}</b><span class="mono pfx">${esc(env.prefix)}</span>${ic('chevron-down')}</button>`;
function httpEnvCard(env, scope, P) {
  const vals = Object.values(scope), count = w => vals.filter(o => o.where === w).length;
  const used = new Set(); P.reqs.forEach(r => [r.url, ...r.headers.map(h => h[1]), ...r.body].join('\n').replace(/\{\{\s*([\w.-]+)\s*\}\}/g, (a, k) => used.add(k)));
  const miss = [...used].filter(k => !scope[k] || scope[k].v === '');
  return `<div class="hv-card">
    <div class="hv-card-row"><span class="env-dot lg" style="--c:${env.color}"></span><b>${esc(env.name)}</b>${env.prod ? '<span class="chip sm err">生产 · 写请求需确认</span>' : ''}<span class="sp"></span><button class="btn xs" data-act="httpVars">${ic('braces')}管理环境与变量</button></div>
    <div class="hv-kv"><span class="muted">请求前缀</span><code class="mono">${esc(env.prefix)}</code></div>
    <div class="hv-kv"><span class="muted">变量</span><span>公共 ${count('__shared')} · 本环境 ${count(env.id)}（${vals.filter(o => o.where === env.id && o.secret).length} 个机密）· 文件 ${count('__file')} · 运行时 ${count('__runtime')}</span></div>
    ${miss.length ? `<div class="hv-kv warn">${ic('triangle-alert')}<span>未解析：${miss.map(k => httpVarSpan(k, scope, P)).join(' ')}${miss.map(k => httpProducer(k, P)).filter(Boolean).length ? ` —— 运行「${esc(httpProducer(miss[0], P))}」后自动设置` : ''}</span></div>` : `<div class="hv-kv ok">${ic('circle-check')}<span>文件中用到的变量都已解析</span></div>`}
    <div class="muted sm hv-tip">${ic('mouse-pointer-2')}点击请求左侧 ▶ 发送 · 悬停 <span class="hv hv-ok">{{变量}}</span> 查看取值与来源 · 灰色虚线框是自动拼接的请求前缀</div>
  </div>`;
}
function httpSentText(sent) {
  return [`${sent.method} ${sent.url}`, ...sent.headers.map(([k, v]) => `${k}: ${v}`), ...(sent.body ? ['', sent.body] : [])].join('\n');
}
function httpRespHTML(env, scope, P) {
  if (S.httpLoading >= 0) return `<div class="resp-empty"><span class="spinner"></span>正在发送到 ${esc(env.name)}…</div>`;
  const r = S.httpResp;
  if (!r) return `<div class="resp-scroll">${httpEnvCard(env, scope, P)}</div>`;
  if (r.err) return `<div class="resp-head"><span class="chip err">未发送</span><span class="mono sm ell">### ${esc(r.name)}</span></div>
    <div class="resp-scroll"><div class="hv-card"><div class="hv-kv warn">${ic('circle-x')}<span>有 ${r.err.length} 个变量未解析：${r.err.map(k => httpVarSpan(k, scope, P)).join(' ')}</span></div>
      ${r.err.map(k => { const pr = httpProducer(k, P); return `<div class="hv-kv"><span class="muted mono">{{${esc(k)}}}</span><span>${pr ? `由「${esc(pr)}」的响应脚本 <code>client.global.set("${esc(k)}", …)</code> 设置` : `当前环境「${esc(env.name)}」、公共变量和文件中都没有定义`}</span>
        ${pr ? `<button class="btn xs" data-act="sendHttp" data-i="${P.reqs.findIndex(x => x.name === pr)}">${ic('play')}先运行「${esc(pr)}」</button>` : `<button class="btn xs" data-act="hvOpen" data-var="${esc(k)}">${ic('plus')}在环境中定义</button>`}</div>`; }).join('')}</div></div>`;
  const ev = httpEnv(r.env), tabs = ['响应体', '响应头', '请求', '时间线'];
  const body = JSON.stringify(r.body, null, 2).split('\n').map(l => hlLine(l, 'json')).join('\n');
  const pane = S.httpTab === '响应头' ? r.headers.map(([k, v]) => `<span class="t-field">${esc(k)}</span>: ${esc(v)}`).join('\n')
    : S.httpTab === '请求' ? httpSentText(r.sent).split('\n').map((l, i) => i === 0 ? `<span class="t-kw">${esc(r.sent.method)}</span> <span class="t-url">${esc(r.sent.url)}</span>` : hlLine(l, 'json').replace(/^([\w-]+):/, '<span class="t-field">$1</span>:')).join('\n')
    : S.httpTab === '时间线' ? `环境            ${esc(ev.name)}\n请求前缀        ${esc(r.prefix || '（完整地址，未拼接）')}\nDNS 解析        0 ms\n建立连接        1 ms\n发送请求        0 ms\n等待响应       ${r.time - 3} ms\n接收内容        2 ms` : body;
  return `<div class="resp-head"><span class="chip ${r.status >= 400 ? 'err' : 'ok'}">${r.status} ${r.text}</span><span class="env-tag" style="--c:${ev.color}">${esc(ev.name)}</span><span class="mono sm ell" data-tip="${esc(r.url)}">${esc(r.method)} ${r.prefix ? `<span class="pfx">${esc(r.prefix)}</span>` : ''}${esc(r.url.slice(r.prefix.length))}</span><span class="sp"></span><span class="muted sm">${r.time} ms · ${r.size}</span></div>
    ${r.sets?.length ? `<div class="resp-sets">${ic('braces')}响应脚本设置了运行时变量 ${r.sets.map(([k, v]) => `<code>${esc(k)}</code> = <b>${esc(String(v))}</b>`).join('、')}</div>` : ''}
    <div class="sub-tabs">${tabs.map(t => `<button class="${S.httpTab === t ? 'active' : ''}" data-act="httpTab" data-tab="${t}">${t}</button>`).join('')}<span class="sp"></span>${S.httpTab === '响应体' && r.body && typeof r.body === 'object' ? `<button class="btn xs ghost" data-act="httpJson" data-tip="在 JSON 查看器中按树 / 表格展开">${ic('braces')}展开查看</button>` : ''}<button class="btn xs ghost" data-act="toast" data-msg="已复制为 cURL（机密变量以环境变量引用）">复制为 cURL</button><button class="btn xs ghost accent-text" data-act="httpToTest">${ic('sparkles')}生成接口测试</button></div>
    <pre class="resp-body">${pane}</pre>`;
}
IDE.http = function () {
  const file = httpFile(), T = S.httpTreeSt;
  const tree = T.show ? `<div class="http-side">${httpSideHTML()}</div>${rsHTML('http.side', 'v', 'prev', 150, 460)}` : '';
  const head = twHead('globe', 'HTTP 客户端', file || '', `<button class="icon-btn sm ${T.show ? 'on' : ''}" data-act="httpTreeShow" data-tip="${T.show ? '隐藏' : '显示'}请求文件树">${ic('panel-left')}</button>${httpEnvPill(httpEnv())}<button class="btn xs" data-act="httpVars" data-tip="环境、请求前缀与变量">${ic('braces')}变量</button><button class="btn xs" data-act="sendHttpAll" ${file ? '' : 'disabled'}>${ic('play')}全部运行</button><button class="icon-btn sm" data-act="toast" data-msg="已根据 handler.go 生成 2 个请求（原型）" data-tip="从 handler 生成请求">${ic('sparkles')}</button>`);
  if (!file) {
    $('#tool-http').innerHTML = head + `<div class="http-main">${tree}<div class="http-wrap"><div class="empty-state sm"><div class="es-ic">${ic('globe')}</div><p class="muted">${esc(curProject().name)} 中还没有 .http 请求文件</p><button class="btn sm primary" data-act="httpNewFile">${ic('file-plus')}新建 HTTP 请求文件</button></div></div></div>`;
    return;
  }
  const env = httpEnv(), P = httpParse(), scope = httpScope(HTTP.env, P.fileVars), ctx = { P, scope, env };
  const reqAt = {}; P.reqs.forEach((r, i) => { reqAt[r.reqLine] = i; });
  const cur = S.httpResp?.i ?? S.httpCur;
  const rows = (FILES[file] || '').split('\n').map((l, i) => {
    const ri = reqAt[i + 1], req = ri !== undefined;
    return `<div class="ln ${req ? 'req' : ''} ${req && (S.httpCur ?? cur) === ri ? 'cur' : ''}" data-line="${i + 1}"><span class="gut">${req ? `<button class="run-req" data-act="sendHttp" data-i="${ri}" data-tip="发送「${esc(P.reqs[ri].name)}」到 ${esc(env.name)}">${S.httpLoading === ri && S.httpLoadFile === file ? '<span class="spinner xs"></span>' : ic('play')}</button>` : ''}<span class="lnum">${i + 1}</span></span><span class="src">${httpHL(l, ctx) || ' '}</span></div>`;
  }).join('');
  $('#tool-http').innerHTML = head + `
  <div class="http-main">${tree}<div class="http-wrap"><div class="code http-code">${rows}</div>${rsHTML('http.code', 'h', 'prev', 80, 900)}<div class="http-resp">${httpRespHTML(env, scope, P)}</div></div></div>`;
  if (S.httpScroll) { const ln = $(`#tool-http .http-code .ln[data-line="${S.httpScroll}"]`); S.httpScroll = 0; if (ln) requestAnimationFrame(() => ln.scrollIntoView({ block: 'center' })); }
};

/* ---------- 请求文件树：按目录 / 按文件 ---------- */
S.httpFile = HTTP_FILE; S.httpCur = null;
S.httpTreeSt = { show: true, mode: 'dir', q: '', open: new Set([HTTP_FILE]), shut: new Set() };
function httpSideHTML() {
  const T = S.httpTreeSt, files = httpFiles(), nReq = files.reduce((n, f) => n + httpParse(FILES[f]).reqs.length, 0);
  return `<div class="hs-head"><div class="seg xs">${[['dir', '目录', 'folder-tree'], ['file', '文件', 'files']].map(([k, l, i]) => `<button class="${T.mode === k ? 'active' : ''}" data-act="httpTreeMode" data-m="${k}" data-tip="${k === 'dir' ? '按目录分组' : '按文件平铺'}">${ic(i)}${l}</button>`).join('')}</div><span class="sp"></span>
      <button class="icon-btn xs" data-act="httpNewFile" data-tip="新建 HTTP 请求文件">${ic('file-plus')}</button><button class="icon-btn xs" data-act="httpTreeFold" data-tip="${T.open.size ? '全部折叠' : '全部展开'}">${ic(T.open.size ? 'chevrons-down-up' : 'chevrons-up-down')}</button></div>
    <div class="input-ic sm hs-search">${ic('search')}<input id="hsQ" data-input="httpTreeQ" placeholder="筛选文件、请求或 URL" spellcheck="false" autocomplete="off" value="${esc(T.q)}"></div>
    <div class="hs-list" id="hsList">${httpTreeHTML()}</div>
    <div class="hs-foot muted sm">${files.length} 个文件 · ${nReq} 个请求</div>`;
}
const HM_CLS = { GET: 'get', POST: 'post', PUT: 'put', PATCH: 'patch', DELETE: 'del', HEAD: 'get', OPTIONS: 'get' };
function httpTreeHTML() {
  const T = S.httpTreeSt, files = httpFiles(), q = T.q.toLowerCase(), cur = httpFile();
  if (!files.length) return `<div class="hs-empty muted sm">${ic('globe')}<span>没有 .http 文件</span><button class="btn xs" data-act="httpNewFile">${ic('file-plus')}新建</button></div>`;
  const info = files.map(f => {
    const P = httpParse(FILES[f]), fm = !q || f.toLowerCase().includes(q);
    const reqs = P.reqs.map((r, i) => ({ r, i })).filter(({ r }) => fm || `${r.method} ${r.name} ${r.url}`.toLowerCase().includes(q));
    return { f, n: P.reqs.length, reqs, show: fm || reqs.length };
  }).filter(x => x.show);
  if (!info.length) return `<div class="hs-empty muted sm">${ic('search-x')}<span>没有匹配「${esc(T.q)}」的文件或请求</span></div>`;
  const hl = t => { if (!q) return esc(t); const i = t.toLowerCase().indexOf(q); return i < 0 ? esc(t) : esc(t.slice(0, i)) + `<mark>${esc(t.slice(i, i + q.length))}</mark>` + esc(t.slice(i + q.length)); };
  const reqRow = (x, { r, i }, d) => {
    const st = HTTP_STAT[x.f + '#' + i], on = x.f === cur && S.httpCur === i, busy = S.httpLoading === i && S.httpLoadFile === x.f;
    return `<div class="hs-row req ${on ? 'active' : ''}" data-act="httpReqSel" data-f="${esc(x.f)}" data-i="${i}" style="--d:${d}" data-tip="${esc(`${r.method} ${r.url}`)}"><span class="hm ${HM_CLS[r.method] || 'get'}">${r.method === 'DELETE' ? 'DEL' : r.method}</span><span class="ell">${hl(r.name)}</span><span class="sp"></span>${busy ? '<span class="spinner xs"></span>' : st ? `<span class="hs-st ${st.status >= 400 ? 'err' : 'ok'}" data-tip="${st.status} · ${st.time} ms · ${st.at}">${st.status}</span>` : ''}<button class="hs-run" data-act="httpReqRun" data-f="${esc(x.f)}" data-i="${i}" data-tip="发送">${ic('play')}</button></div>`;
  };
  const fileRow = (x, d, label, sub) => {
    const open = !!q || T.open.has(x.f);
    return `<div class="hs-row file ${x.f === cur ? 'active' : ''}" data-act="httpFileSel" data-f="${esc(x.f)}" style="--d:${d}"><span class="hs-tg" data-act="httpFileTog" data-f="${esc(x.f)}">${ic(open ? 'chevron-down' : 'chevron-right')}</span>${ic('globe', 'fi fi-http')}<span class="ell">${hl(label)}</span>${sub ? `<span class="muted sm ell hs-dir">${esc(sub)}</span>` : ''}<span class="sp"></span><span class="hs-cnt">${x.n}</span></div>`
      + (open ? x.reqs.map(rq => reqRow(x, rq, d + 1)).join('') : '');
  };
  if (T.mode === 'file') return info.map(x => fileRow(x, 0, base(x.f), x.f.includes('/') ? x.f.slice(0, x.f.lastIndexOf('/')) : '')).join('');
  // 按目录：只含一个子目录的目录合并显示（如 test/http）
  const root = { dirs: {}, files: [] };
  info.forEach(x => { const parts = x.f.split('/'); let n = root; parts.slice(0, -1).forEach((p, k) => { n = n.dirs[p] ||= { dirs: {}, files: [], path: parts.slice(0, k + 1).join('/') }; }); n.files.push(x); });
  const count = n => n.files.length + Object.values(n.dirs).reduce((a, c) => a + count(c), 0);
  const walk = (n, d) => Object.entries(n.dirs).sort().map(([name, c]) => {
    let label = name; while (!c.files.length && Object.keys(c.dirs).length === 1) { const [k, v] = Object.entries(c.dirs)[0]; label += '/' + k; c = v; }
    const open = !!q || !T.shut.has(c.path);
    return `<div class="hs-row dir" data-act="httpDirTog" data-d="${esc(c.path)}" style="--d:${d}"><span class="hs-tg">${ic(open ? 'chevron-down' : 'chevron-right')}</span>${ic(open ? 'folder-open' : 'folder', 'fi')}<span class="ell">${esc(label)}</span><span class="sp"></span><span class="hs-cnt muted">${count(c)}</span></div>` + (open ? walk(c, d + 1) : '');
  }).join('') + n.files.map(x => fileRow(x, d, base(x.f))).join('');
  return walk(root, 0);
}
function httpOpen(file, i, opt = {}) { // 在 HTTP 客户端中打开 .http 文件（可选：定位到第 i 个请求）
  if (!FILES[file]) return;
  if (file !== httpFile()) { HTTP_LAST[S.httpFile] = S.httpResp; S.httpFile = file; S.httpResp = HTTP_LAST[file] || null; S.httpCur = null; }
  S.httpTreeSt.open.add(file);
  if (i != null) { S.httpCur = i; S.httpScroll = httpParse(FILES[file]).reqs[i]?.reqLine || 0; }
  if (!isShown('http')) setTool('http', true); else refreshTool('http');
  if (opt.send) sendHttp(i);
}
const httpReqAtLine = (file, line) => { const rs = httpParse(FILES[file]).reqs; let k = -1; rs.forEach((r, i) => { if (r.line <= line) k = i; }); return k < 0 ? null : k; };
function httpNewFileDialog() {
  const p = curProject(), dir = httpFile()?.replace(/\/[^/]+$/, '') || 'api';
  openDialog({ title: '新建 HTTP 请求文件', icon: 'file-plus', width: 460, body: `<label class="fld"><span>路径</span><input class="inp mono" id="hnfPath" value="${esc(dir)}/new-requests.http" spellcheck="false"></label><div class="muted sm">相对 ${esc(p.name)} 的根目录；不存在的目录会自动创建。文件会出现在项目视图和 HTTP 客户端的文件树中。</div>`,
    actions: [{ label: '取消', ghost: true }, { label: '创建', primary: true, run: ov => {
      let f = ov.querySelector('#hnfPath').value.trim().replace(/^\/+/, ''); if (!f) return false;
      if (!f.endsWith('.http')) f += '.http';
      const key = S.project === 'order-service' ? f : pkey(S.project, f);
      if (FILES[key] != null) { toast(`<code>${esc(f)}</code> 已存在`, 'warn', 'file-warning'); return false; }
      FILES[key] = `# ${base(f)}\n\n### 新请求\nGET /api/{{apiVersion}}/ping\nAuthorization: Bearer {{token}}`;
      httpAddToTree(key);
      httpOpen(key, 0); refreshTool('editor');
      toast(`已创建 <code>${esc(f)}</code>`, 'ok', 'file-plus');
    } }] });
  setTimeout(() => { const i = $('#hnfPath'); if (i) { i.focus(); i.setSelectionRange(i.value.lastIndexOf('/') + 1, i.value.length - 5); } }, 60);
}
function httpAddToTree(key) { // 把新文件挂到项目文件树上
  if (S.project === 'order-service') FILE_LIST.push(key);
  const nodes = projTree(), rel = S.project === 'order-service' ? key : key.slice(S.project.length + 1), parts = rel.split('/');
  let list = nodes, acc = S.project === 'order-service' ? '' : S.project;
  parts.slice(0, -1).forEach(p => { acc = acc ? acc + '/' + p : p; let d = list.find(n => n.children && n.name === p); if (!d) { d = { name: p, dir: acc, children: [] }; list.push(d); } list = d.children; });
  list.push({ name: parts[parts.length - 1], path: key });
}
function httpFileMenu(f, anchor, unmark) {
  const P = httpParse(FILES[f]);
  openMenu(anchor, [
    { header: base(f) },
    { icon: 'play', label: '运行文件中的所有请求', disabled: !P.reqs.length, run: () => { httpOpen(f); sendHttpAll(); } },
    { icon: 'plus', label: '新建请求', run: () => { FILES[f] += `\n\n### 新请求\nGET /api/{{apiVersion}}/ping`; httpOpen(f, httpParse(FILES[f]).reqs.length - 1); } },
    { sep: true },
    { icon: 'copy', label: '复制路径', run: () => copyText(relPath(f), '路径') },
    { icon: 'locate', label: '在项目视图中定位', run: () => { setTool('editor', true); toast(`已在项目视图中定位 <code>${esc(relPath(f))}</code>`, 'info', 'locate'); } },
    { icon: 'play-circle', label: '创建运行配置…', run: () => toast(`已创建运行配置「${esc(base(f))}」（HTTP 请求 · 全部）`, 'ok', 'play-circle') },
    { sep: true },
    { icon: 'sparkles', label: '让 Agent 补全这个文件的请求', accent: true, run: () => agentAsk(`根据 handler 补全 ${relPath(f)} 中缺少的接口请求`, ['file', f]) },
  ], { width: 250, onClose: unmark });
}
function refreshHttpViews() {
  refreshTool('http');
  if (S.activeFile?.endsWith('.http') && isShown('editor')) rerenderCode();
}
function setHttpEnv(id) {
  HTTP.env = id; httpSave(); refreshHttpViews();
  const e = httpEnv();
  toast(`HTTP 环境：<b>${esc(e.name)}</b> · 前缀 ${esc(e.prefix)}${e.prod ? ' · 非 GET 请求需要确认' : ''}`, e.prod ? 'warn' : 'ok', e.prod ? 'shield-alert' : 'layers');
}

/* ---------- 发送 ---------- */
async function sendHttp(i, opts = {}) {
  const P = httpParse(), r = P.reqs[i]; if (!r) return false;
  const env = httpEnv(), scope = httpScope(HTTP.env, P.fileVars);
  const u = httpUrl(r.url, env, scope), hs = r.headers.map(([k, v]) => [k, httpResolve(v, scope)]), body = httpResolve(r.body.join('\n'), scope);
  const missing = [...new Set([...u.missing, ...hs.flatMap(h => h[1].missing), ...body.missing])];
  if (missing.length) {
    S.httpResp = { i, err: missing, name: r.name }; S.httpTab = '响应体'; refreshTool('http');
    if (!opts.quiet) toast(`「${esc(r.name)}」有未解析的变量：${missing.map(k => `{{${esc(k)}}}`).join('、')}`, 'err', 'braces');
    return false;
  }
  if (env.prod && r.method !== 'GET' && !opts.approved) return new Promise(res => openDialog({
    title: '向生产环境发送写请求', icon: 'shield-alert', width: 560,
    body: `<p>即将向 <b>${esc(env.name)}</b> 发送 <code>${r.method}</code> 请求，这会修改线上数据：</p><pre class="hv-preview mono">${esc(r.method)} ${esc(httpUrl(r.url, env, scope, true).full)}</pre><p class="muted sm">生产环境的非 GET 请求每次都需要你确认；Agent 在生产环境只能发送 GET 请求。</p>`,
    actions: [{ label: '取消', ghost: true, run: () => res(false) }, { label: '确认发送', primary: true, run: () => { sendHttp(i, { ...opts, approved: true }).then(res); } }],
  }));
  const file = httpFile(); S.httpCur = i;
  S.httpLoading = i; S.httpLoadFile = file; refreshTool('http');
  await sleep(300 + Math.random() * 350);
  const resp = structuredClone(httpRespFor(file, i));
  if (/healthz/.test(r.url)) resp.body.env = env.name;
  const sets = r.sets.map(([k, path]) => [k, path.split('.').reduce((o, p) => o?.[p], resp.body)]).filter(x => x[1] !== undefined);
  sets.forEach(([k, v]) => { HTTP_RT[k] = { v: String(v), from: r.name, at: new Date().toTimeString().slice(0, 8) }; });
  const masked = httpScope(HTTP.env, P.fileVars);
  S.httpLoading = -1;
  HTTP_STAT[file + '#' + i] = { status: resp.status, time: resp.time, at: new Date().toTimeString().slice(0, 5) };
  if (file !== httpFile()) return true; // 发送期间切换了文件：只记录状态
  S.httpResp = { i, file, method: r.method, url: u.full, prefix: u.prefix, env: env.id, sets, ...resp,
    sent: { method: r.method, url: httpUrl(r.url, env, masked, true).full, headers: r.headers.map(([k, v]) => [k, httpResolve(v, masked, true).text]), body: body.text } };
  refreshHttpViews();
  if (sets.length && !opts.quiet) toast(`响应脚本已设置运行时变量 ${sets.map(([k, v]) => `<b>${esc(k)}</b> = ${esc(String(v))}`).join('、')}`, 'ok', 'braces');
  return true;
}
async function sendHttpAll() {
  const n = httpParse().reqs.length; let ok = 0;
  for (let i = 0; i < n; i++) { if (await sendHttp(i, { quiet: true })) ok++; else break; }
  toast(ok === n ? `${n} 个请求全部成功 · 环境 ${esc(httpEnv().name)}` : `已完成 ${ok} / ${n} 个请求，第 ${ok + 1} 个未发送`, ok === n ? 'ok' : 'warn', 'globe');
}
// 运行配置「HTTP 请求」的输出
function httpRunOutput(c) {
  const file = FILES[c.f.file] != null ? c.f.file : httpFile(), P = httpParse(FILES[file] || ''), env = httpEnv(c.f.env), lines = [['dim', `环境 ${env.name} · 请求前缀 ${env.prefix}`]];
  const list = c.f.mode === 'all' ? P.reqs : P.reqs.filter(r => r.name === c.f.req);
  if (!list.length) return { lines: [['err', `找不到请求 '${c.f.req}'`]], result: 'warn', msg: `找不到请求 '${esc(c.f.req)}'` };
  let ok = 0;
  for (const r of list) {
    const scope = httpScope(env.id, P.fileVars), u = httpUrl(r.url, env, scope, true);
    if (u.missing.length) { lines.push(['err', `${r.method} ${u.full}`], ['err', `未解析的变量：${u.missing.join(', ')}`]); break; }
    const i = P.reqs.indexOf(r), resp = httpRespFor(file, i);
    lines.push(['', `${r.method} ${u.full}`], ['ok', `HTTP/1.1 ${resp.status} ${resp.text} · ${resp.time} ms · ${resp.size}`], ['', JSON.stringify(resp.body)]);
    r.sets.forEach(([k, path]) => { const v = path.split('.').reduce((o, p) => o?.[p], resp.body); if (v !== undefined) { HTTP_RT[k] = { v: String(v), from: r.name, at: new Date().toTimeString().slice(0, 8) }; lines.push(['dim', `> client.global.set("${k}") = ${v}`]); } });
    ok++;
  }
  return ok === list.length ? { lines, result: 'ok', msg: `${ok} 个请求完成 · ${esc(env.name)}` } : { lines, result: 'warn', msg: `第 ${ok + 1} 个请求有未解析的变量` };
}

/* ---------- 环境与变量管理 ---------- */
function httpEnvDialog(focus = {}) {
  const d = { shared: structuredClone(HTTP.shared), envs: structuredClone(HTTP.envs) };
  S.hv = { d, sel: focus.sel || HTTP.env, view: 'table', hl: focus.hl || '' };
  if (focus.add && d.envs.some(e => e.id === S.hv.sel)) { httpEnv(S.hv.sel, d).vars.push([focus.add, '', false, '']); S.hv.hl = focus.add; }
  openDialog({ title: '环境与变量', icon: 'braces', width: 920, body: `<div class="hv-mgr" id="hvMgr">${hvMgrHTML()}</div>`,
    actions: [{ label: '取消', ghost: true }, { label: '保存', primary: true, run: () => {
      const err = hvValidate(); if (err) { toast(err, 'err'); return false; }
      HTTP.shared = S.hv.d.shared; HTTP.envs = S.hv.d.envs;
      if (!HTTP.envs.some(e => e.id === HTTP.env)) HTTP.env = HTTP.envs[0].id;
      httpSave(); refreshHttpViews();
      toast('已保存 · 公共变量写入 http-client.env.json，机密变量写入系统钥匙串', 'ok', 'braces');
    } }] });
  setTimeout(() => $('#hvMgr .hl input')?.focus(), 60);
}
function hvValidate() {
  const D = S.hv.d, names = new Set();
  for (const e of D.envs) {
    if (!e.name.trim()) return '环境名称不能为空';
    if (names.has(e.name.trim())) return `环境名称重复：${e.name}`;
    names.add(e.name.trim());
    if (e.prefix && !/^(https?:\/\/|\{\{)/.test(e.prefix.trim())) return `「${e.name}」的请求前缀需要以 http:// 或 https:// 开头`;
    const dup = e.vars.map(v => v[0]).filter((k, i, a) => k && a.indexOf(k) !== i);
    if (dup.length) return `「${e.name}」中的变量重复：${dup[0]}`;
  }
  return '';
}
function hvSideHTML() {
  const { d, sel } = S.hv, it = (id, inner) => `<button class="hv-item ${sel === id ? 'sel' : ''}" data-act="hvSel" data-id="${esc(id)}">${inner}</button>`;
  const P = httpParse(), rt = Object.keys(HTTP_RT).length;
  return `<div class="hv-side-h"><span>环境</span><span class="sp"></span><button class="jb-ib" data-act="hvAdd" data-tip="新增环境">${ic('plus')}</button><button class="jb-ib" data-act="hvCopy" data-tip="复制当前环境" ${d.envs.some(e => e.id === sel) ? '' : 'disabled'}>${ic('copy')}</button><button class="jb-ib" data-act="hvDel" data-tip="删除环境" ${d.envs.some(e => e.id === sel) && d.envs.length > 1 ? '' : 'disabled'}>${ic('trash-2')}</button></div>
    ${d.envs.map(e => it(e.id, `<span class="env-dot" style="--c:${e.color}"></span><span class="hv-it-main"><b>${esc(e.name || '未命名')}</b>${e.prod ? '<span class="chip sm err">生产</span>' : ''}${HTTP.env === e.id ? '<span class="chip sm">当前</span>' : ''}<span class="mono hv-it-sub">${esc(e.prefix || '（未设置前缀）')}</span></span>`)).join('')}
    <div class="hv-side-h"><span>所有环境共用</span></div>
    ${it('__shared', `${ic('globe')}<span class="hv-it-main"><b>公共变量</b><span class="hv-it-sub">$shared · ${d.shared.length} 个</span></span>`)}
    <div class="hv-side-h"><span>只读</span></div>
    ${it('__file', `${ic('file-code')}<span class="hv-it-main"><b>文件变量</b><span class="hv-it-sub">orders.http · ${Object.keys(P.fileVars).length} 个</span></span>`)}
    ${it('__runtime', `${ic('zap')}<span class="hv-it-main"><b>运行时变量</b><span class="hv-it-sub">client.global · ${rt} 个</span></span>`)}`;
}
function hvVarTbl(rows, envName) {
  const hl = S.hv.hl;
  return `<div class="jb-tblbox"><table class="jb-tbl hv-tbl"><thead><tr><th style="width:26%">名称</th><th>值</th><th style="width:26%">说明</th><th style="width:62px"></th></tr></thead><tbody>${rows.length ? rows.map(([k, v, s, d], i) => `<tr class="${hl && k === hl ? 'hl' : ''}">
      <td><input class="inp jb mono" data-input="hvCell" data-i="${i}" data-c="0" value="${esc(k)}" placeholder="name" spellcheck="false" autocomplete="off"></td>
      <td><div class="hv-val">${s ? ic('key-round', 'hv-key') : ''}<input class="inp jb mono" type="${s ? 'password' : 'text'}" data-input="hvCell" data-i="${i}" data-c="1" value="${esc(v)}" placeholder="${s ? '存入系统钥匙串' : '值，可引用 {{其他变量}}'}" spellcheck="false" autocomplete="off"></div></td>
      <td><input class="inp jb" data-input="hvCell" data-i="${i}" data-c="3" value="${esc(d || '')}" placeholder="可选"></td>
      <td class="env-act"><button class="jb-ib ${s ? 'on' : ''}" data-act="hvVarSecret" data-i="${i}" data-tip="${s ? '取消机密' : '标记为机密：写入 private 文件，值存系统钥匙串'}">${ic(s ? 'lock' : 'lock-open')}</button><button class="jb-ib" data-act="hvVarDel" data-i="${i}" data-tip="删除">${ic('x')}</button></td></tr>`).join('')
    : `<tr><td colspan="4" class="jb-empty">${envName ? `「${esc(envName)}」还没有变量` : '还没有公共变量'}</td></tr>`}</tbody></table></div>
    <button class="btn xs hv-add" data-act="hvVarAdd">${ic('plus')}添加变量</button>`;
}
function hvPreviewHTML() {
  const { d, sel } = S.hv, env = httpEnv(sel, d), P = httpParse(), scope = httpScope(env.id, P.fileVars, d);
  return P.reqs.slice(0, 3).map(r => { const u = httpUrl(r.url, env, scope, true); return `<div class="hv-pv-row"><span class="t-kw">${r.method}</span> <span class="muted">${esc(r.url)}</span><span class="hv-arrow">→</span>${u.prefix ? `<span class="pfx">${esc(u.prefix)}</span>` : ''}<span class="${u.missing.length ? 'miss' : ''}">${esc(u.text)}</span></div>`; }).join('');
}
function hvJsonHTML() {
  const { d } = S.hv, pub = { $shared: Object.fromEntries(d.shared.filter(v => v[0] && !v[2]).map(v => [v[0], v[1]])) }, priv = {};
  d.envs.forEach(e => {
    pub[e.name] = { $prefix: e.prefix, ...(e.prod ? { $protected: true } : {}), ...Object.fromEntries(e.vars.filter(v => v[0] && !v[2]).map(v => [v[0], v[1]])) };
    const sec = e.vars.filter(v => v[0] && v[2]); if (sec.length) priv[e.name] = Object.fromEntries(sec.map(v => [v[0], `keychain:omni/http/${e.name}/${v[0]}`]));
  });
  const block = (title, obj, note) => `<div class="hv-json"><div class="hv-json-h">${ic('file-json')}<b class="mono">${title}</b><span class="muted sm">${note}</span></div><pre class="resp-body">${JSON.stringify(obj, null, 2).split('\n').map(l => hlLine(l, 'json')).join('\n')}</pre></div>`;
  return block('http-client.env.json', pub, '可提交到 Git，团队共享') + block('http-client.private.env.json', priv, '默认加入 .gitignore，只保存钥匙串引用');
}
function hvMainHTML() {
  const { d, sel, view } = S.hv;
  const head = (title, sub) => `<div class="hv-main-h"><div><h4>${title}</h4>${sub ? `<div class="muted sm">${sub}</div>` : ''}</div><span class="sp"></span><div class="seg xs"><button class="${view === 'table' ? 'active' : ''}" data-act="hvView" data-v="table">表格</button><button class="${view === 'json' ? 'active' : ''}" data-act="hvView" data-v="json">JSON</button></div></div>`;
  const prio = `<div class="hv-prio">${ic('arrow-down-wide-narrow')}<span>同名变量的优先级：</span>${['动态变量 {{$uuid}}', '运行时变量', '文件变量 @name', '环境变量（含机密）', '公共变量'].map(x => `<span class="tag mono">${esc(x)}</span>`).join('<span class="muted">›</span>')}</div>`;
  if (view === 'json') return head('JSON 视图', '与 JetBrains HTTP Client、VS Code REST Client 的环境文件格式兼容') + hvJsonHTML() + prio;
  if (sel === '__shared') return head('公共变量', '所有环境共用；环境里定义了同名变量时，以环境为准') + hvVarTbl(d.shared, '') + prio;
  if (sel === '__file') {
    const P = httpParse(), fv = Object.entries(P.fileVars);
    return head('文件变量', '在 .http 文件中用 <code>@name = value</code> 定义，只在该文件内生效') + `<div class="jb-tblbox"><table class="jb-tbl"><thead><tr><th>名称</th><th>值</th><th>位置</th></tr></thead><tbody>${fv.map(([k, o]) => `<tr><td class="mono">${esc(k)}</td><td class="mono">${esc(o.v)}</td><td class="muted">${HTTP_FILE}:${o.line}</td></tr>`).join('') || '<tr><td colspan="3" class="jb-empty">没有文件变量</td></tr>'}</tbody></table></div>
      <button class="btn xs" data-act="hvOpenFile">${ic('file-code')}打开 orders.http</button>` + prio;
  }
  if (sel === '__runtime') {
    const rt = Object.entries(HTTP_RT);
    return head('运行时变量', '由请求的响应脚本 <code>client.global.set()</code> 设置，切换环境后保留，关闭 Omni 后清空') + `<div class="jb-tblbox"><table class="jb-tbl"><thead><tr><th>名称</th><th>值</th><th>来源请求</th><th>时间</th></tr></thead><tbody>${rt.map(([k, o]) => `<tr><td class="mono">${esc(k)}</td><td class="mono">${esc(o.v)}</td><td>${esc(o.from)}</td><td class="muted">${o.at}</td></tr>`).join('') || '<tr><td colspan="4" class="jb-empty">还没有运行时变量 · 运行「部分退款」后会设置 refundId</td></tr>'}</tbody></table></div>
      <button class="btn xs" data-act="hvRtClear" ${rt.length ? '' : 'disabled'}>${ic('eraser')}清空运行时变量</button>` + prio;
  }
  const e = httpEnv(sel, d);
  return head(`环境：${esc(e.name || '未命名')}`, '写入 http-client.env.json；机密变量写入 http-client.private.env.json') + `
    <div class="hv-grid"><label class="fld"><span>名称</span><input class="inp" data-input="hvName" value="${esc(e.name)}" spellcheck="false"></label>
      <div class="fld"><span>标记颜色</span><div class="hv-colors">${HTTP_COLORS.map(c => `<button class="hv-sw ${e.color === c ? 'on' : ''}" style="--c:${c}" data-act="hvColor" data-c="${c}"></button>`).join('')}</div></div></div>
    <label class="fld"><span>请求前缀</span><input class="inp mono" data-input="hvPrefix" value="${esc(e.prefix)}" placeholder="https://api.example.com/order-service" spellcheck="false">
      <small>以 <code>/</code> 开头的请求自动拼接此前缀；以 <code>http(s)://</code> 或 <code>{{变量}}</code> 开头的请求保持原样。切换环境即可把同一份请求发到不同的服务地址。</small></label>
    <div class="hv-preview mono" id="hvPreview">${hvPreviewHTML()}</div>
    <label class="chk"><input type="checkbox" data-change="hvProd" ${e.prod ? 'checked' : ''}> 生产环境：非 GET 请求每次都需要确认；Agent 在此环境只能发送 GET 请求</label>
    <div class="hv-sub">变量 <span class="muted sm">同名时覆盖公共变量</span></div>
    ${hvVarTbl(e.vars, e.name)}${prio}`;
}
function hvMgrHTML() { return `<div class="hv-side" id="hvSide">${hvSideHTML()}</div><div class="hv-main" id="hvMain">${hvMainHTML()}</div>`; }
function hvRender(main = true) {
  const s = $('#hvSide'); if (s) s.innerHTML = hvSideHTML();
  const m = $('#hvMain'); if (m && main) { const st = m.scrollTop; m.innerHTML = hvMainHTML(); m.scrollTop = st; }
  icons();
}
const hvRows = () => S.hv.sel === '__shared' ? S.hv.d.shared : httpEnv(S.hv.sel, S.hv.d).vars;
const hvCurEnv = () => S.hv.d.envs.find(e => e.id === S.hv.sel);

Object.assign(ACT, {
  httpTreeShow: () => { S.httpTreeSt.show = !S.httpTreeSt.show; refreshTool('http'); },
  httpTreeMode: el => { S.httpTreeSt.mode = el.dataset.m; refreshTool('http'); },
  httpTreeFold: () => { const T = S.httpTreeSt; if (T.open.size) { T.open.clear(); } else httpFiles().forEach(f => T.open.add(f)); refreshTool('http'); },
  httpFileSel: el => httpOpen(el.dataset.f),
  httpFileTog: el => { const T = S.httpTreeSt, f = el.dataset.f; T.open.has(f) ? T.open.delete(f) : T.open.add(f); refreshTool('http'); },
  httpDirTog: el => { const T = S.httpTreeSt, d = el.dataset.d; T.shut.has(d) ? T.shut.delete(d) : T.shut.add(d); refreshTool('http'); },
  httpReqSel: el => httpOpen(el.dataset.f, +el.dataset.i),
  httpReqRun: el => httpOpen(el.dataset.f, +el.dataset.i, { send: true }),
  httpNewFile: () => httpNewFileDialog(),
  httpJson: () => { const r = S.httpResp; if (r?.body) openJsonViewer({ title: `响应体 · ${esc(r.method)} ${esc(r.url.replace(/^https?:\/\/[^/]+/, ''))}`, value: r.body }); },
  sendHttp: el => sendHttp(+el.dataset.i),
  sendHttpAll: () => sendHttpAll(),
  httpTab: el => { S.httpTab = el.dataset.tab; refreshTool('http'); },
  httpVars: () => httpEnvDialog(),
  httpEnv: el => openMenu(el, [
    ...HTTP.envs.map(e => ({ icon: e.prod ? 'shield-alert' : 'layers', label: `<span class="env-dot" style="--c:${e.color}"></span>${esc(e.name)}`, text: e.name, hint: esc(e.prefix), checked: HTTP.env === e.id, run: () => setHttpEnv(e.id) })),
    { sep: true }, { icon: 'braces', label: '管理环境与变量…', run: () => httpEnvDialog() },
  ], { width: 420, align: 'right', title: '环境（http-client.env.json）' }),
  // 点击 {{变量}} 或请求前缀：打开定义它的地方
  hvOpen: el => {
    closeMenu();
    if (el.dataset.env) return httpEnvDialog({ sel: el.dataset.env });
    const k = el.dataset.var; if (!k) return;
    if (k.startsWith('$')) { toast(`${esc(k)} 是动态变量：每次发送时生成，不能修改`, 'info', 'braces'); return; }
    const o = httpScope()[k];
    if (!o || o.v === '') {
      const pr = httpProducer(k);
      if (pr) { toast(`{{${esc(k)}}} 由「${esc(pr)}」的响应脚本设置，先运行这个请求`, 'info', 'braces'); return; }
      return httpEnvDialog({ sel: HTTP.env, add: k });
    }
    httpEnvDialog({ sel: o.where, hl: k });
  },
  hvSel: el => { S.hv.sel = el.dataset.id; S.hv.hl = ''; hvRender(); },
  hvView: el => { S.hv.view = el.dataset.v; hvRender(); },
  hvAdd: () => {
    const D = S.hv.d; let n = 1; while (D.envs.some(e => e.name === `env${n}`)) n++;
    const e = { id: 'e' + Date.now().toString(36), name: `env${n}`, color: HTTP_COLORS[D.envs.length % HTTP_COLORS.length], prefix: 'https://', prod: false, vars: [['token', '', true, '']] };
    D.envs.push(e); S.hv.sel = e.id; S.hv.view = 'table'; hvRender();
    setTimeout(() => $('#hvMain [data-input="hvName"]')?.select(), 30);
  },
  hvCopy: () => {
    const src = hvCurEnv(); if (!src) return;
    const e = { ...structuredClone(src), id: 'e' + Date.now().toString(36), name: src.name + '-copy', prod: false };
    S.hv.d.envs.splice(S.hv.d.envs.indexOf(src) + 1, 0, e); S.hv.sel = e.id; hvRender();
  },
  hvDel: () => {
    const D = S.hv.d, e = hvCurEnv(); if (!e || D.envs.length < 2) return;
    const i = D.envs.indexOf(e); D.envs.splice(i, 1); S.hv.sel = D.envs[Math.max(0, i - 1)].id; hvRender();
  },
  hvColor: el => { const e = hvCurEnv(); if (!e) return; e.color = el.dataset.c; hvRender(); },
  hvVarAdd: () => { hvRows().push(['', '', false, '']); hvRender(); setTimeout(() => { const l = $$('#hvMain .hv-tbl tbody tr'); l[l.length - 1]?.querySelector('input')?.focus(); }, 30); },
  hvVarDel: el => { hvRows().splice(+el.dataset.i, 1); hvRender(); },
  hvVarSecret: el => { const r = hvRows()[+el.dataset.i]; r[2] = !r[2]; hvRender(); },
  hvRtClear: () => { Object.keys(HTTP_RT).forEach(k => delete HTTP_RT[k]); hvRender(); refreshHttpViews(); toast('已清空运行时变量', 'ok', 'eraser'); },
  hvOpenFile: () => { closeOverlay('dialog'); httpOpen(httpFile()); },
});
Object.assign(CHG, {
  hvProd: el => { const e = hvCurEnv(); if (e) { e.prod = el.checked; hvRender(false); } },
});
Object.assign(INPUTS, {
  hvName: el => { const e = hvCurEnv(); if (!e) return; e.name = el.value; hvRender(false); const h = $('#hvMain h4'); if (h) h.textContent = '环境：' + (el.value || '未命名'); },
  hvPrefix: el => { const e = hvCurEnv(); if (!e) return; e.prefix = el.value.trim(); hvRender(false); const p = $('#hvPreview'); if (p) p.innerHTML = hvPreviewHTML(); },
  hvCell: el => { const r = hvRows()[+el.dataset.i]; if (!r) return; r[+el.dataset.c] = el.value; if (el.dataset.c !== '3') { hvRender(false); const p = $('#hvPreview'); if (p) p.innerHTML = hvPreviewHTML(); } },
});

httpLoad();

INPUTS.httpTreeQ = el => { S.httpTreeSt.q = el.value.trim(); const l = $('#hsList'); if (l) { l.innerHTML = httpTreeHTML(); icons(); } };
document.addEventListener('contextmenu', e => {
  const row = e.target.closest?.('#tool-http .hs-row.file, #tool-http .hs-row.req'); if (!row) return;
  e.preventDefault();
  httpFileMenu(row.dataset.f, ctxAt(e), ctxMark(row));
});
