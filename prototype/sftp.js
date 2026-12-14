/* ================= SSH · SFTP 文件浏览 =================
 * 参照 Termius / FileZilla / IDEA Remote Host：
 *   · 目录列表：名称 / 大小 / 修改时间 / 权限 / 所有者，可按列排序；第一行「..」返回上级
 *   · 双击目录进入，双击符号链接跟随到目标，双击文件只读预览；⌫ 返回上级，⏎ 打开，⌘A 全选
 *   · 工具栏：后退 / 前进 / 上级 / 刷新 / 主目录，可点击的路径（点空白处直接输入路径），筛选，显示隐藏文件
 *   · 右键：文件 —— 打开、下载、下载到…、重命名、属性（权限）、删除、复制路径、在终端中 tail -f、让 Agent 分析；
 *           空白处 —— 上传文件…、新建文件夹、刷新、显示隐藏文件、复制当前路径
 *   · 上传：从电脑选择（系统文件选择框）、从当前项目选择，或把文件直接拖进列表；同名文件可覆盖或保留两者
 *   · 底部传输队列显示进度；生产主机上的上传、删除、重命名、改权限都要确认 */
'use strict';

const SF_TODAY = '2026-12-07';
// 远程文件系统（演示数据）：目录 → [名称, 类型 d / f / l, 大小, 修改时间, 权限, 所有者, 链接目标]；{u} 是登录用户
const SF_TPL = {
  '/': [['etc', 'd', 4096, '2026-11-20 08:12'], ['home', 'd', 4096, '2026-09-02 10:00'], ['opt', 'd', 4096, '2026-12-07 09:12'], ['tmp', 'd', 4096, '2026-12-07 10:40', 'drwxrwxrwt'], ['var', 'd', 4096, '2026-09-02 10:00']],
  '/etc': [['hosts', 'f', 412, '2026-09-02 10:01', '', 'root'], ['nginx', 'd', 4096, '2026-11-20 08:12', '', 'root'], ['order-service', 'd', 4096, '2026-12-05 18:30', '', 'root'], ['os-release', 'f', 386, '2026-08-14 00:00', '', 'root'], ['systemd', 'd', 4096, '2026-09-02 10:00', '', 'root']],
  '/etc/nginx': [['conf.d', 'd', 4096, '2026-11-20 08:12', '', 'root'], ['mime.types', 'f', 5231, '2026-08-14 00:00', '', 'root'], ['nginx.conf', 'f', 2480, '2026-11-20 08:12', '', 'root']],
  '/etc/nginx/conf.d': [['default.conf.bak', 'f', 812, '2026-09-02 10:02', '', 'root'], ['order.conf', 'f', 1204, '2026-11-20 08:12', '', 'root']],
  '/etc/order-service': [['config.yaml', 'f', 3120, '2026-12-05 18:30', '', 'root'], ['secrets.env', 'f', 640, '2026-12-05 18:30', '-rw-------', 'root']],
  '/etc/systemd': [['system', 'd', 4096, '2026-09-02 10:00', '', 'root']],
  '/etc/systemd/system': [['order-service.service', 'f', 612, '2026-09-02 10:05', '', 'root']],
  '/home': [['{u}', 'd', 4096, '2026-12-07 09:12']],
  '/home/{u}': [['.bash_history', 'f', 18432, '2026-12-07 10:21', '-rw-------'], ['.bashrc', 'f', 3771, '2026-09-02 10:00'], ['.ssh', 'd', 4096, '2026-09-02 10:00', 'drwx------'], ['deploy.sh', 'f', 2210, '2026-12-01 10:15', '-rwxr-xr-x'], ['notes.md', 'f', 960, '2026-11-28 16:40'], ['releases', 'l', 33, '2026-09-02 10:06', 'lrwxrwxrwx', '', '/opt/order-service/releases']],
  '/home/{u}/.ssh': [['authorized_keys', 'f', 1204, '2026-09-02 10:00', '-rw-------'], ['known_hosts', 'f', 2662, '2026-11-02 14:30']],
  '/opt': [['order-service', 'd', 4096, '2026-12-07 09:12']],
  '/opt/order-service': [['bin', 'd', 4096, '2026-12-07 09:12'], ['current', 'l', 44, '2026-12-07 09:12', 'lrwxrwxrwx', '', '/opt/order-service/releases/2026-12-07_0912'], ['releases', 'd', 4096, '2026-12-07 09:12'], ['VERSION', 'f', 7, '2026-12-07 09:12']],
  '/opt/order-service/bin': [['order-service', 'f', 25334784, '2026-12-07 09:12', '-rwxr-xr-x']],
  '/opt/order-service/releases': [['2026-12-01_1015', 'd', 4096, '2026-12-01 10:15'], ['2026-12-05_1830', 'd', 4096, '2026-12-05 18:30'], ['2026-12-07_0912', 'd', 4096, '2026-12-07 09:12']],
  '/tmp': [['.X11-unix', 'd', 4096, '2026-09-02 10:00', 'drwxrwxrwt', 'root'], ['heap-20261207-1040.pprof', 'f', 8912011, '2026-12-07 10:40'], ['order-export-10293.csv', 'f', 182331, '2026-12-07 10:12']],
  '/var': [['lib', 'd', 4096, '2026-09-02 10:00', '', 'root'], ['log', 'd', 4096, '2026-12-07 00:00', '', 'root']],
  '/var/lib': [],
  '/var/log': [['auth.log', 'f', 2311440, '2026-12-07 10:21', '-rw-r-----', 'root'], ['nginx', 'd', 4096, '2026-12-07 00:00', '', 'root'], ['order-service', 'd', 4096, '2026-12-07 00:00'], ['syslog', 'f', 48221004, '2026-12-07 10:45', '-rw-r-----', 'root']],
  '/var/log/nginx': [['access.log', 'f', 88120044, '2026-12-07 10:45', '', 'root'], ['error.log', 'f', 1204331, '2026-12-07 10:45', '', 'root']],
  '/var/log/order-service': [['.lock', 'f', 0, '2026-12-07 00:00'], ['access.log', 'f', 61203301, '2026-12-07 10:45'], ['app.log', 'f', 190840832, '2026-12-07 10:45'], ['app.log.1.gz', 'f', 25165824, '2026-12-06 00:00'], ['app.log.2.gz', 'f', 23068672, '2026-12-05 00:00'], ['gc.log', 'f', 3250585, '2026-12-07 10:12']],
};
['2026-12-01_1015', '2026-12-05_1830', '2026-12-07_0912'].forEach(r => {
  const t = r.replace(/_(\d\d)(\d\d)$/, ' $1:$2');
  SF_TPL['/opt/order-service/releases/' + r] = [['CHANGELOG.md', 'f', 4410, t], ['config.yaml', 'f', 3120, t], ['order-service', 'f', 25334784, t, '-rwxr-xr-x']];
});
const SF_TEXT = {
  '/etc/order-service/config.yaml': 'server:\n  addr: ":8080"\n  read_timeout: 5s\ndatabase:\n  dsn: postgres://order_rw@pg-primary.internal:5432/orders\n  max_open_conns: 40\nrefund:\n  rounding: truncate   # 待修复：改为 half_up（见 fix/refund-precision）\n  auto_refund_limit: "30.00"\npayment:\n  endpoint: https://pay.example.com\n  timeout: 2s\nlog:\n  level: info\n  file: /var/log/order-service/app.log',
  '/etc/nginx/nginx.conf': 'user www-data;\nworker_processes auto;\n\nevents {\n    worker_connections 4096;\n}\n\nhttp {\n    include       mime.types;\n    sendfile      on;\n    keepalive_timeout 65;\n    access_log /var/log/nginx/access.log;\n    error_log  /var/log/nginx/error.log warn;\n    include /etc/nginx/conf.d/*.conf;\n}',
  '/etc/nginx/conf.d/order.conf': 'upstream order_service {\n    server 127.0.0.1:8080;\n    keepalive 64;\n}\n\nserver {\n    listen 443 ssl http2;\n    server_name api.example.com;\n    location /order-service/ {\n        proxy_pass http://order_service/;\n        proxy_read_timeout 10s;\n    }\n}',
  '/etc/systemd/system/order-service.service': '[Unit]\nDescription=order-service\nAfter=network.target\n\n[Service]\nUser={u}\nExecStart=/opt/order-service/current/order-service -config /etc/order-service/config.yaml\nRestart=always\nLimitNOFILE=65536\n\n[Install]\nWantedBy=multi-user.target',
  '/opt/order-service/VERSION': '1.42.0',
  '/home/{u}/deploy.sh': '#!/usr/bin/env bash\nset -euo pipefail\nREL=/opt/order-service/releases/$(date +%Y-%m-%d_%H%M)\nmkdir -p "$REL"\ntar -xzf /tmp/order-service.tar.gz -C "$REL"\nln -sfn "$REL" /opt/order-service/current\nsudo systemctl restart order-service\ncurl -fsS localhost:8080/healthz',
  '/home/{u}/notes.md': '# 值班笔记\n\n- 12-05 发布后退款对账有 2 笔差 0.01，见 fix/refund-precision\n- payment.Capture 偶发 2s 超时，已提工单给支付组\n- 日志轮转：每天 00:00，保留 7 天',
  '/etc/hosts': '127.0.0.1   localhost\n10.0.1.12   prod-api-01\n10.0.1.13   prod-api-02\n10.0.2.20   pg-primary.internal',
  '/etc/os-release': 'PRETTY_NAME="Ubuntu 22.04.4 LTS"\nNAME="Ubuntu"\nVERSION_ID="22.04"\nID=ubuntu',
};
const SF_BIN = /\.(gz|pprof|tar|zip)$|^order-service$|^\.lock$/;
const SF = {};          // 每台主机：{ fs, cwd, back, fwd, sel, anchor, sort, hidden, q, edit, home }
const SF_TX = [];       // 传输队列
let SF_TIMER = 0;

/* ---------- 数据 ---------- */
function sfState(h) {
  if (SF[h.id]) return SF[h.id];
  const u = h.addr.split('@')[0], fs = {};
  Object.entries(SF_TPL).forEach(([d, list]) => {
    fs[d.replace('{u}', u)] = list.map(([name, type, size, mtime, perm, owner, target]) => ({
      name: name.replace('{u}', u), type, size, mtime, target,
      perm: perm || (type === 'd' ? 'drwxr-xr-x' : type === 'l' ? 'lrwxrwxrwx' : '-rw-r--r--'), owner: owner || u,
    }));
  });
  if (h.id === 'b1') Object.keys(fs).forEach(d => { if (/^\/(opt|var\/log\/order-service|etc\/order-service)/.test(d)) delete fs[d]; });
  const home = '/home/' + u, start = h.id === 'b1' ? home : '/var/log/order-service';
  return SF[h.id] = { fs, u, home, cwd: start, back: [], fwd: [], sel: [], anchor: null, sort: { k: 'name', d: 1 }, hidden: false, q: '', edit: false };
}
const sfJoin = (d, n) => (d === '/' ? '' : d) + '/' + n;
const sfParent = d => d === '/' ? '/' : d.replace(/\/[^/]+$/, '') || '/';
const sfProd = h => SSH_GROUPS.find(g => g.hosts.includes(h))?.name === '生产';
function sfSize(b) { if (b == null) return ''; if (b < 1024) return b + ' B'; const u = ['KB', 'MB', 'GB']; let i = -1; do { b /= 1024; i++; } while (b >= 1024 && i < 2); return (b >= 100 ? Math.round(b) : b.toFixed(1)) + ' ' + u[i]; }
function sfTime(t) {
  const [d, hm] = t.split(' '); if (d === SF_TODAY) return '今天 ' + hm;
  if (d === '2026-12-06') return '昨天 ' + hm;
  const [y, m, dd] = d.split('-'); return y === '2026' ? `${+m}月${+dd}日 ${hm}` : `${y}-${m}-${dd}`;
}
const sfOct = p => [1, 4, 7].map(i => (p[i] === 'r' ? 4 : 0) + (p[i + 1] === 'w' ? 2 : 0) + (/[xst]/.test(p[i + 2]) ? 1 : 0)).join('');
const sfPerm = (type, oct) => (type === 'd' ? 'd' : type === 'l' ? 'l' : '-') + [...oct].map(c => { const n = +c; return (n & 4 ? 'r' : '-') + (n & 2 ? 'w' : '-') + (n & 1 ? 'x' : '-'); }).join('');
function sfResolve(st, path) { // 跟随符号链接，返回真实目录路径（不是目录时返回 null）
  for (let i = 0; i < 8 && path; i++) {
    if (st.fs[path]) return path;
    const e = st.fs[sfParent(path)]?.find(x => x.name === path.split('/').pop());
    if (e?.type === 'l') path = e.target; else return null;
  }
  return null;
}
function sfList(st) {
  const q = st.q.toLowerCase(), { k, d } = st.sort;
  const list = (st.fs[st.cwd] || []).filter(e => (st.hidden || !e.name.startsWith('.')) && (!q || e.name.toLowerCase().includes(q)));
  const isDir = e => e.type === 'd' || (e.type === 'l' && !!sfResolve(st, e.target));
  return list.sort((a, b) => (isDir(b) - isDir(a)) || d * (k === 'size' ? (a.size || 0) - (b.size || 0) : k === 'mtime' ? a.mtime.localeCompare(b.mtime) : k === 'perm' ? a.perm.localeCompare(b.perm) : k === 'owner' ? a.owner.localeCompare(b.owner) : a.name.localeCompare(b.name)));
}
const sfEntry = (st, n) => (st.fs[st.cwd] || []).find(e => e.name === n);
const sfIcon = (st, e) => e.type === 'd' ? ic('folder', 'sf-ic dir') : e.type === 'l' ? ic(sfResolve(st, e.target) ? 'folder-symlink' : 'file-symlink', 'sf-ic link') : ic(SF_BIN.test(e.name) ? (/\.(gz|tar|zip)$/.test(e.name) ? 'file-archive' : 'file-cog') : /\.log$/.test(e.name) ? 'file-text' : /\.(ya?ml|conf|env|service)$/.test(e.name) ? 'file-cog' : 'file', 'sf-ic');

/* ---------- 渲染 ---------- */
function sftpHTML(h) {
  if (h.status !== 'connected') return `<div class="empty-state sm"><div class="es-ic">${ic('folder-tree')}</div><p class="muted">连接 ${esc(h.name)} 后浏览服务器上的文件</p><button class="btn primary sm" data-act="sshToggle">${ic('plug')}连接</button></div>`;
  const st = sfState(h), list = sfList(st), all = st.fs[st.cwd] || [], prod = sfProd(h);
  const segs = st.cwd.split('/').filter(Boolean);
  const crumbs = `<button class="sf-crumb" data-act="sfGo" data-p="/" data-tip="根目录">${ic('hard-drive')}</button>` + segs.map((s, i) => `<span class="sf-slash">/</span><button class="sf-crumb ${i === segs.length - 1 ? 'cur' : ''}" data-act="sfGo" data-p="${esc('/' + segs.slice(0, i + 1).join('/'))}">${esc(s)}</button>`).join('');
  const th = (k, l, cls = '') => `<th class="${cls}" data-act="sfSort" data-k="${k}">${l}${st.sort.k === k ? ic(st.sort.d > 0 ? 'arrow-up' : 'arrow-down', 'sf-sort') : ''}</th>`;
  const selE = st.sel.map(n => sfEntry(st, n)).filter(Boolean), selSize = selE.reduce((a, e) => a + (e.type === 'f' ? e.size : 0), 0);
  const nd = all.filter(e => e.type !== 'f').length;
  const rows = list.map(e => {
    const link = e.type === 'l' ? `<span class="muted sm sf-to">→ ${esc(e.target)}</span>` : '';
    return `<tr class="sf-row ${st.sel.includes(e.name) ? 'sel' : ''} ${e.name.startsWith('.') ? 'hid' : ''}" data-act="sfSel" data-n="${esc(e.name)}"><td class="sf-name">${sfIcon(st, e)}<span class="ell">${hlQ(e.name, st.q)}</span>${link}</td><td class="num">${e.type === 'f' ? sfSize(e.size) : ''}</td><td>${sfTime(e.mtime)}</td><td class="mono sf-perm" data-tip="${sfOct(e.perm)}">${e.perm}</td><td>${esc(e.owner)}</td></tr>`;
  }).join('');
  const empty = !list.length ? `<div class="sf-empty muted">${ic(st.q ? 'search-x' : 'folder-open')}<span>${st.q ? `没有匹配「${esc(st.q)}」的文件` : '空目录'}</span>${st.q ? '' : `<button class="btn xs" data-act="sfUpload">${ic('upload')}上传文件</button>`}</div>` : '';
  return `<div class="sf" data-host="${h.id}">
    <div class="sf-bar">
      <button class="icon-btn sm" data-act="sfBack" ${st.back.length ? '' : 'disabled'} data-tip="后退">${ic('arrow-left')}</button><button class="icon-btn sm" data-act="sfFwd" ${st.fwd.length ? '' : 'disabled'} data-tip="前进">${ic('arrow-right')}</button><button class="icon-btn sm" data-act="sfUp" ${st.cwd === '/' ? 'disabled' : ''} data-tip="返回上级目录  ⌫">${ic('corner-left-up')}</button><button class="icon-btn sm" data-act="sfRefresh" data-tip="刷新">${ic('refresh-cw')}</button><button class="icon-btn sm" data-act="sfGo" data-p="${esc(st.home)}" data-tip="主目录 ${esc(st.home)}">${ic('house')}</button>
      ${st.edit ? `<div class="sf-path editing"><input id="sfPathIn" class="mono" value="${esc(st.cwd)}" spellcheck="false" autocomplete="off"></div>` : `<div class="sf-path" data-act="sfEditPath" data-tip="点击空白处输入路径">${crumbs}<span class="sp"></span></div>`}
      <div class="input-ic sm sf-q">${ic('list-filter')}<input data-input="sfQ" placeholder="筛选" value="${esc(st.q)}" spellcheck="false"></div>
      <span class="sf-sep"></span>
      <button class="btn xs" data-act="sfUpload" data-tip="上传文件到当前目录（也可以直接拖入）">${ic('upload')}上传</button><button class="btn xs" data-act="sfDownload" ${selE.length ? '' : 'disabled'} data-tip="下载选中的文件；目录打包为 .tar.gz">${ic('download')}下载${selE.length > 1 ? ` ${selE.length} 项` : ''}</button><button class="icon-btn sm" data-act="sfMkdir" data-tip="新建文件夹">${ic('folder-plus')}</button><button class="icon-btn sm ${st.hidden ? 'on' : ''}" data-act="sfHidden" data-tip="${st.hidden ? '不显示' : '显示'}隐藏文件">${ic(st.hidden ? 'eye' : 'eye-off')}</button><button class="icon-btn sm" data-act="sfTerm" data-tip="在终端中 cd 到当前目录">${ic('square-terminal')}</button>
    </div>
    <div class="sf-list" tabindex="0">
      <table class="grid sf-tbl"><thead><tr>${th('name', '名称', 'sf-name')}${th('size', '大小', 'num')}${th('mtime', '修改时间')}${th('perm', '权限')}${th('owner', '所有者')}</tr></thead>
      <tbody>${st.cwd !== '/' ? `<tr class="sf-row up" data-act="sfUpRow" data-tip="双击返回上级目录 ${esc(sfParent(st.cwd))}"><td class="sf-name">${ic('corner-left-up', 'sf-ic')}<span>..</span><span class="muted sm">上级目录</span></td><td></td><td></td><td></td><td></td></tr>` : ''}${rows}</tbody></table>${empty}
      <div class="sf-drop">${ic('upload')}<span>松开鼠标上传到 <code>${esc(st.cwd)}</code></span></div>
    </div>
    <div class="sf-status"><span>${all.length} 项（${nd} 个目录）${list.length !== all.length ? ` · 显示 ${list.length} 项` : ''}</span>${selE.length ? `<span>· 已选 ${selE.length} 项${selSize ? ` · ${sfSize(selSize)}` : ''}</span>` : ''}<span class="sp"></span>${prod ? `<span class="sf-prod" data-tip="生产主机上的上传、删除、重命名和修改权限都需要你确认；Agent 在这台主机上只能读取">${ic('shield-alert')}生产 · 写操作需确认</span>` : ''}<span class="muted">${esc(st.u)}@${esc(h.name)} · 剩余 38.2 GB / 80 GB</span></div>
    ${sfTxHTML()}
  </div>`;
}
const hlQ = (t, q) => { if (!q) return esc(t); const i = t.toLowerCase().indexOf(q.toLowerCase()); return i < 0 ? esc(t) : esc(t.slice(0, i)) + `<mark>${esc(t.slice(i, i + q.length))}</mark>` + esc(t.slice(i + q.length)); };
let SF_TXOPEN = false;  // 传输队列默认折叠成一行摘要
function sfTxSum() {
  const run = SF_TX.filter(t => t.state === 'run'), cur = run[0];
  const pct = run.length ? run.reduce((a, t) => a + t.pct, 0) / run.length : 100;
  return { pct, text: cur ? `${cur.dir === 'up' ? '上传' : '下载'} ${cur.name} · ${Math.round(cur.pct)}%${run.length > 1 ? `，另有 ${run.length - 1} 个` : ''}` : `${SF_TX.length} 个已完成` };
}
function sfTxHTML() {
  if (!SF_TX.length) return '';
  const sum = sfTxSum(), running = SF_TX.some(t => t.state === 'run');
  return `<div class="sf-tx ${SF_TXOPEN ? 'open' : ''}"><div class="sf-txh" data-act="sfTxToggle">${ic(SF_TXOPEN ? 'chevron-down' : 'chevron-right', 'sf-txc')}${ic('arrow-down-up')}<b>传输</b><span class="muted sm ell sf-txsum">${esc(sum.text)}</span>${running ? `<div class="sf-txbar sf-txmini"><i style="width:${Math.round(sum.pct)}%"></i></div>` : ''}<span class="sp"></span><button class="btn xs ghost" data-act="sfTxClear" ${SF_TX.some(t => t.state !== 'run') ? '' : 'disabled'}>清除已完成</button></div>
    ${SF_TXOPEN ? SF_TX.slice(-5).reverse().map(t => `<div class="sf-txr" data-tx="${t.id}">${ic(t.dir === 'up' ? 'upload' : 'download', t.dir === 'up' ? 'up' : 'down')}<span class="ell sf-txn" data-tip="${esc(t.from)} → ${esc(t.to)}">${esc(t.name)}</span><span class="muted sm ell sf-txp">${esc(t.dir === 'up' ? t.host + ':' + t.to : t.to)}</span><div class="sf-txbar ${t.state}"><i style="width:${Math.round(t.pct)}%"></i></div><span class="muted sm sf-txs">${t.state === 'done' ? '完成' : t.state === 'stop' ? '已取消' : `${Math.round(t.pct)}% · ${sfSize(t.size)}`}</span>${t.state === 'run' ? `<button class="icon-btn xs" data-act="sfTxStop" data-id="${t.id}" data-tip="取消">${ic('x')}</button>` : t.dir === 'down' && t.state === 'done' ? `<button class="icon-btn xs" data-act="sfReveal" data-p="${esc(t.to)}" data-tip="在 Finder 中显示">${ic('folder-search')}</button>` : '<span></span>'}</div>`).join('') : ''}</div>`;
}
const sfHost = () => sshHost(S.sshHost);
const sfRepaint = () => { if (isShown('ssh') && S.sshTab === 'SFTP') { const l = $('#tool-ssh .sf-list'), top = l?.scrollTop, foc = document.activeElement === l; refreshTool('ssh'); const n = $('#tool-ssh .sf-list'); if (n) { n.scrollTop = top || 0; if (foc) n.focus({ preventScroll: true }); } } };

/* ---------- 导航 ---------- */
function sfCd(path, opt = {}) {
  const h = sfHost(), st = sfState(h), real = sfResolve(st, path);
  if (!real) { toast(`没有这个目录：<code>${esc(path)}</code>`, 'warn', 'folder-x'); return false; }
  if (real === st.cwd) { st.edit = false; sfRepaint(); return true; }
  if (!opt.hist) { st.back.push(st.cwd); st.fwd = []; }
  const from = st.cwd; st.cwd = real; st.sel = []; st.q = ''; st.edit = false;
  if (opt.up) { const n = from.split('/').pop(); if (sfEntry(st, n)) st.sel = [n]; } // 返回上级后选中刚才所在的目录
  sfRepaint(); $('#tool-ssh .sf-list')?.focus({ preventScroll: true });
  $('#tool-ssh .sf-row.sel')?.scrollIntoView({ block: 'nearest' });
  return true;
}
function sfOpen(name, dbl) { // 双击 / ⏎：目录进入，链接跟随，文件预览（设置 › SSH 与 SFTP 可以改为双击下载）
  const h = sfHost(), st = sfState(h), e = sfEntry(st, name); if (!e) return;
  if (e.type === 'd') return sfCd(sfJoin(st.cwd, e.name));
  if (e.type === 'l') { if (sfResolve(st, e.target)) return sfCd(e.target); return sfPreview(e.target); }
  if (dbl && S.setPref.sfDbl === 'download') return sfDownload([e]);
  sfPreview(sfJoin(st.cwd, e.name));
}
function sfPreview(path) {
  const h = sfHost(), st = sfState(h), name = path.split('/').pop(), e = st.fs[sfParent(path)]?.find(x => x.name === name); if (!e) return;
  const tpl = path.replace(st.home, '/home/{u}'), log = /\.log$/.test(name), denied = e.owner === 'root' && !/r/.test(e.perm.slice(7)) && st.u !== 'root';
  const text = SF_TEXT[tpl]?.replaceAll('{u}', st.u) ?? (log ? (name === 'app.log' ? SSH_LOG.filter(l => l[0] !== 'dim' && l[0] !== 'cmd').map(l => l[1]).join('\n') : `2026-12-07T10:45:0${name.length % 9}.112+08:00 INFO  ${name} rotated`) : null);
  const lang = /\.ya?ml$/.test(name) ? 'yaml' : /\.sh$/.test(name) ? 'sh' : /\.md$/.test(name) ? 'md' : /\.(service|toml)$/.test(name) ? 'toml' : 'txt';
  const body = denied ? `<div class="sf-pv-empty">${ic('lock')}<div><b>权限不足</b><div class="muted sm">${esc(e.perm)} · 所有者 ${esc(e.owner)}；${esc(st.u)} 没有读取权限。需要时在终端中用 sudo 查看。</div></div></div>`
    : SF_BIN.test(name) ? `<div class="sf-pv-empty">${ic('file-archive')}<div><b>二进制文件，无法预览</b><div class="muted sm">${sfSize(e.size)} · 可以下载到本地后查看</div></div></div>`
    : `${log ? `<div class="note">${ic('info')}<span>文件较大（${sfSize(e.size)}），只显示最后 ${text.split('\n').length} 行；实时查看请用 tail -f。</span></div>` : ''}<div class="sf-pv code-pre">${(text ?? '').split('\n').map((l, i) => `<div class="sf-pl ${log && /\bERROR\b/.test(l) ? 'err' : log && /\bWARN\b/.test(l) ? 'warn' : ''}"><span class="sf-pn">${i + 1}</span><span>${hlLine(l, lang) || ' '}</span></div>`).join('')}</div>`;
  openDialog({ title: `<span class="mono">${esc(h.name)}:${esc(path)}</span>`, icon: 'file-text', width: 760,
    body: `<div class="muted sm">${sfSize(e.size)} · ${sfTime(e.mtime)} · <span class="mono">${esc(e.perm)}</span> · ${esc(e.owner)} · 只读预览</div>${body}`,
    actions: [
      log && { label: '在终端中 tail -f', left: true, ghost: true, run: () => sfTail(path) },
      log && { label: '让 Agent 分析', left: true, ghost: true, cls: 'accent-text', run: () => agentAsk(`分析 ${h.name}:${path} 中最近的错误和告警`, ['ssh', `${h.name} · ${name}`]) },
      { label: '复制路径', ghost: true, run: () => { copyText(path, '路径'); return false; } },
      { label: '下载', primary: true, run: () => sfDownload([e], st.cwd === sfParent(path) ? st.cwd : sfParent(path)) },
    ].filter(Boolean) });
}
function sfTail(path) {
  const h = sfHost(), id = 'ssh:' + h.id;
  if (!TERMS[id]) TERMS[id] = { prompt: `${h.addr.split('@')[0]}@${h.name}:~$ `, lines: [] };
  TERMS[id].lines.push(['cmd', `tail -f ${path}`], ...SSH_LOG.filter(l => l[0] !== 'dim' && l[0] !== 'cmd').slice(-4).map(l => l.slice()));
  S.sshTab = '终端'; refreshTool('ssh');
}

/* ---------- 选择 ---------- */
function sfSelect(name, e) {
  const st = sfState(sfHost()), names = sfList(st).map(x => x.name);
  if (e?.shiftKey && st.anchor && names.includes(st.anchor)) { const [a, b] = [names.indexOf(st.anchor), names.indexOf(name)].sort((x, y) => x - y); st.sel = names.slice(a, b + 1); }
  else if (e?.metaKey || e?.ctrlKey) { st.sel = st.sel.includes(name) ? st.sel.filter(n => n !== name) : [...st.sel, name]; st.anchor = name; }
  else { st.sel = [name]; st.anchor = name; }
  sfSyncSel(); $('#tool-ssh .sf-list')?.focus({ preventScroll: true });
}
// 只更新选中态、下载按钮和状态栏，不重建列表：两次单击之间行元素保持不变，双击才能落到同一行上
function sfSyncSel() {
  const root = $('#tool-ssh .sf'); if (!root) return sfRepaint();
  const st = sfState(sfHost());
  root.querySelectorAll('.sf-row[data-n]').forEach(r => r.classList.toggle('sel', st.sel.includes(r.dataset.n)));
  const tmp = document.createElement('div'); tmp.innerHTML = sftpHTML(sfHost());
  for (const c of ['[data-act="sfDownload"]', '.sf-status']) { const a = root.querySelector(c), b = tmp.querySelector(c); if (a && b) a.replaceWith(b); }
  icons();
}

/* ---------- 写操作（生产主机需要确认） ---------- */
function sfGuard(what, detail, run) {
  const h = sfHost(); if (!sfProd(h)) return run();
  openDialog({ title: `在生产主机上${what}`, icon: 'shield-alert', width: 520,
    body: `<p>即将在 <b>${esc(h.name)}</b>（${esc(h.addr)}）上${what}：</p><div class="sf-guard mono">${detail}</div><p class="muted sm">生产主机上的写操作每次都需要你确认，并记录到审计日志；Agent 在这台主机上只能读取文件。</p>`,
    actions: [{ label: '取消', ghost: true }, { label: `确认${what}`, cls: 'danger', run }] });
}
function sfTx(dir, name, size, from, to, done) {
  const h = sfHost(), t = { id: 'tx' + Date.now() + Math.random().toString(36).slice(2, 5), dir, name, size, from, to, host: h.name, pct: 0, state: 'run', done, rate: dir === 'up' ? 6e6 : 18e6 };
  SF_TX.push(t); sfRepaint();
  if (!SF_TIMER) SF_TIMER = setInterval(sfTick, 120);
  return t;
}
function sfTick() {
  let changed = false;
  SF_TX.filter(t => t.state === 'run').forEach(t => {
    const secs = Math.min(4, Math.max(.6, t.size / t.rate));
    t.pct = Math.min(100, t.pct + 100 * .12 / secs);
    const r = $(`#tool-ssh .sf-txr[data-tx="${t.id}"]`);
    if (r) { r.querySelector('.sf-txbar i').style.width = t.pct + '%'; r.querySelector('.sf-txs').textContent = `${Math.round(t.pct)}% · ${sfSize(t.size)}`; }
    if (t.pct >= 100) { t.state = 'done'; changed = true; t.done?.(); }
  });
  const sum = sfTxSum(), m = document.querySelector('#tool-ssh .sf-txmini i'), tx = document.querySelector('#tool-ssh .sf-txsum');
  if (m) m.style.width = sum.pct + '%'; if (tx) tx.textContent = sum.text;
  if (!SF_TX.some(t => t.state === 'run')) { clearInterval(SF_TIMER); SF_TIMER = 0; }
  if (changed) sfRepaint();
}
function sfDownload(list, dir) {
  const st = sfState(sfHost()); dir ||= st.cwd;
  if (!list.length) return;
  list.forEach(e => {
    const folder = e.type !== 'f', name = folder ? e.name + '.tar.gz' : e.name, size = folder ? sfDirSize(st, sfResolve(st, sfJoin(dir, e.name)) || '') : e.size;
    sfTx('down', name, size, sfJoin(dir, e.name), '~/Downloads/' + name, () => toast(`已下载 <code>${esc(name)}</code> 到 ~/Downloads`, 'ok', 'download'));
  });
  if (list.length > 1) toast(`开始下载 ${list.length} 项`, 'info', 'download');
}
const sfDirSize = (st, d) => (st.fs[d] || []).reduce((a, e) => a + (e.type === 'f' ? e.size : e.type === 'd' ? sfDirSize(st, sfJoin(d, e.name)) : 0), 0) || 4096;
function sfUploadFiles(files, opt = {}) { // files：[{ name, size, from }]
  const h = sfHost(), st = sfState(h), dir = st.cwd; if (!files.length) return;
  const go = () => files.forEach(f => {
    let name = f.name; const list = st.fs[dir] ||= [];
    if (list.some(e => e.name === name) && !opt.overwrite) { const m = name.match(/^(.*?)(\.[^.]*)?$/); let i = 1; while (list.some(e => e.name === `${m[1]} (${i})${m[2] || ''}`)) i++; name = `${m[1]} (${i})${m[2] || ''}`; }
    sfTx('up', name, f.size, f.from || name, sfJoin(dir, name), () => {
      const l = st.fs[dir] ||= [], old = l.findIndex(e => e.name === name), ent = { name, type: 'f', size: f.size, mtime: SF_TODAY + ' ' + new Date().toTimeString().slice(0, 5), perm: '-rw-r--r--', owner: st.u };
      old >= 0 ? l.splice(old, 1, ent) : l.push(ent);
      if (st.cwd === dir) st.sel = [name];
      toast(`已上传 <code>${esc(name)}</code> 到 ${esc(h.name)}:${esc(dir)}`, 'ok', 'upload');
    });
  });
  sfGuard('上传文件', files.map(f => `${esc(f.name)}  →  ${esc(dir)}/  (${sfSize(f.size)})`).join('<br>'), go);
}
function sfUploadDialog() {
  const h = sfHost(), st = sfState(h);
  const cands = [['bin/order-service', 'make build 产物', 25418752], ...['Makefile', 'go.mod', 'api/orders.http', 'AGENTS.md', 'internal/refund/calc.go'].filter(f => FILES[f] != null).map(f => [f, '', new Blob([FILES[f]]).size])];
  openDialog({ title: `上传到 ${esc(h.name)}`, icon: 'upload', width: 560, body: `
    <div class="muted sm">目标目录 <code>${esc(st.cwd)}</code></div>
    <button class="sf-pick" data-act="sfPick">${ic('hard-drive-upload')}<div><b>从电脑中选择文件…</b><div class="muted sm">也可以把文件直接拖进 SFTP 列表</div></div></button>
    <div class="set-lbl">或从当前项目（${esc(curProject().name)}）选择</div>
    <div class="sf-cands">${cands.map(([f, d, size], i) => `<label class="sf-cand"><input type="checkbox" data-i="${i}" ${i === 0 ? 'checked' : ''}>${fileIcon(f)}<span class="mono">${esc(f)}</span>${d ? `<span class="muted sm">${d}</span>` : ''}<span class="sp"></span><span class="muted sm">${sfSize(size)}</span></label>`).join('')}</div>
    <label class="row gap sm"><input type="checkbox" id="sfOver"><span>覆盖同名文件（不勾选时保留两者，新文件自动改名）</span></label>`,
    actions: [{ label: '取消', ghost: true }, { label: '上传', primary: true, run: ov => {
      const pick = [...ov.querySelectorAll('.sf-cand input:checked')].map(x => cands[+x.dataset.i]);
      if (!pick.length) { toast('请选择要上传的文件', 'warn'); return false; }
      const overwrite = ov.querySelector('#sfOver').checked;
      setTimeout(() => sfUploadFiles(pick.map(([f, , size]) => ({ name: f.split('/').pop(), size, from: f })), { overwrite }), 30);
    } }] });
}
function sfNameDialog(title, icon, value, run) {
  openDialog({ title, icon, width: 420, body: `<label class="fld"><span>名称</span><input class="inp mono" id="sfName" value="${esc(value)}" spellcheck="false" autocomplete="off"></label>`,
    actions: [{ label: '取消', ghost: true }, { label: '确定', primary: true, run: ov => { const v = ov.querySelector('#sfName').value.trim(); if (!v || v.includes('/')) { toast('名称不能为空，也不能包含 /', 'warn'); return false; } return run(v); } }] });
  setTimeout(() => { const i = $('#sfName'); if (i) { i.focus(); const dot = value.lastIndexOf('.'); i.setSelectionRange(0, dot > 0 ? dot : value.length); } }, 50);
}
function sfMkdir() {
  const st = sfState(sfHost());
  sfNameDialog('新建文件夹', 'folder-plus', '新建文件夹', v => {
    if (sfEntry(st, v)) { toast(`<code>${esc(v)}</code> 已存在`, 'warn'); return false; }
    setTimeout(() => sfGuard('新建文件夹', esc(sfJoin(st.cwd, v)), () => { (st.fs[st.cwd] ||= []).push({ name: v, type: 'd', size: 4096, mtime: SF_TODAY + ' ' + new Date().toTimeString().slice(0, 5), perm: 'drwxr-xr-x', owner: st.u }); st.fs[sfJoin(st.cwd, v)] = []; st.sel = [v]; sfRepaint(); toast(`已创建 <code>${esc(v)}</code>`, 'ok', 'folder-plus'); }), 30);
  });
}
function sfRename(n) {
  const st = sfState(sfHost()), e = sfEntry(st, n); if (!e) return;
  sfNameDialog('重命名', 'pencil', n, v => {
    if (v === n) return;
    if (sfEntry(st, v)) { toast(`<code>${esc(v)}</code> 已存在`, 'warn'); return false; }
    setTimeout(() => sfGuard('重命名', `${esc(sfJoin(st.cwd, n))}  →  ${esc(v)}`, () => {
      const oldP = sfJoin(st.cwd, n), newP = sfJoin(st.cwd, v);
      if (e.type === 'd') Object.keys(st.fs).filter(d => d === oldP || d.startsWith(oldP + '/')).forEach(d => { st.fs[newP + d.slice(oldP.length)] = st.fs[d]; delete st.fs[d]; });
      e.name = v; st.sel = [v]; sfRepaint(); toast(`已重命名为 <code>${esc(v)}</code>`, 'ok', 'pencil');
    }), 30);
  });
}
function sfDelete(names) {
  const st = sfState(sfHost()), list = names.map(n => sfEntry(st, n)).filter(Boolean); if (!list.length) return;
  const dirs = list.filter(e => e.type === 'd').length;
  const doIt = () => {
    list.forEach(e => { const p = sfJoin(st.cwd, e.name); Object.keys(st.fs).filter(d => d === p || d.startsWith(p + '/')).forEach(d => delete st.fs[d]); });
    st.fs[st.cwd] = st.fs[st.cwd].filter(e => !list.includes(e)); st.sel = []; sfRepaint();
    toast(`已删除 ${list.length === 1 ? `<code>${esc(list[0].name)}</code>` : list.length + ' 项'}`, 'ok', 'trash-2');
  };
  if (sfProd(sfHost())) return sfGuard('删除', list.map(e => esc(sfJoin(st.cwd, e.name)) + (e.type === 'd' ? '/（含其中所有内容）' : '')).join('<br>'), doIt);
  openDialog({ title: '删除远程文件', icon: 'trash-2', width: 460, body: `<p>从 <b>${esc(sfHost().name)}</b> 上永久删除 ${list.length === 1 ? `<code>${esc(list[0].name)}</code>` : `这 ${list.length} 项`}？${dirs ? `其中 ${dirs} 个目录会连同内容一起删除。` : ''}</p><p class="muted sm">服务器上没有回收站，删除后不能恢复。</p>`,
    actions: [{ label: '取消', ghost: true }, { label: '删除', cls: 'danger', run: doIt }] });
}
function sfProps(n) {
  const h = sfHost(), st = sfState(h), e = sfEntry(st, n); if (!e) return;
  const p = sfJoin(st.cwd, e.name), bits = [['所有者', 1], ['用户组', 4], ['其他人', 7]];
  openDialog({ title: '属性', icon: 'info', width: 480, body: `
    <div class="sf-props"><span class="muted">路径</span><code>${esc(h.name)}:${esc(p)}</code><span class="muted">类型</span><span>${e.type === 'd' ? '目录' : e.type === 'l' ? `符号链接 → <code>${esc(e.target)}</code>` : '文件'}</span>
    <span class="muted">大小</span><span>${e.type === 'f' ? `${sfSize(e.size)}（${e.size.toLocaleString()} 字节）` : e.type === 'd' ? sfSize(sfDirSize(st, p)) : '—'}</span><span class="muted">修改时间</span><span>${esc(e.mtime)}</span><span class="muted">所有者</span><span>${esc(e.owner)}</span></div>
    <div class="set-lbl">权限</div>
    <table class="sf-perm-t"><thead><tr><th></th><th>读</th><th>写</th><th>执行</th></tr></thead><tbody>${bits.map(([l, i]) => `<tr><td>${l}</td>${[0, 1, 2].map(k => `<td><input type="checkbox" data-change="sfPermBit" data-b="${i + k}" ${e.perm[i + k] !== '-' ? 'checked' : ''}></td>`).join('')}</tr>`).join('')}</tbody></table>
    <label class="row gap"><span class="muted">八进制</span><input class="inp mono sm sf-oct" id="sfOct" value="${sfOct(e.perm)}" maxlength="3" data-input="sfOct"><span class="mono muted" id="sfPermStr">${esc(e.perm)}</span></label>`,
    actions: [{ label: '取消', ghost: true }, { label: '应用', primary: true, run: ov => {
      const oct = ov.querySelector('#sfOct').value; if (!/^[0-7]{3}$/.test(oct)) { toast('权限应是 3 位八进制数，例如 644', 'warn'); return false; }
      if (oct === sfOct(e.perm)) return;
      setTimeout(() => sfGuard('修改权限', `chmod ${oct} ${esc(p)}`, () => { e.perm = sfPerm(e.type, oct); sfRepaint(); toast(`已修改权限：<code>chmod ${oct} ${esc(e.name)}</code>`, 'ok', 'shield'); }), 30);
    } }] });
}
CHG.sfPermBit = () => { const bits = $$('#dialogOverlay [data-change="sfPermBit"]').map(x => x.checked); const oct = [0, 3, 6].map(i => (bits[i] ? 4 : 0) + (bits[i + 1] ? 2 : 0) + (bits[i + 2] ? 1 : 0)).join(''); const o = $('#sfOct'); if (o) o.value = oct; const s = $('#sfPermStr'); if (s) s.textContent = sfPerm('f', oct).slice(1); };
INPUTS.sfOct = el => { if (!/^[0-7]{3}$/.test(el.value)) return; $$('#dialogOverlay [data-change="sfPermBit"]').forEach((x, k) => { x.checked = !!(+el.value[Math.floor(k / 3)] & (4 >> (k % 3))); }); const s = $('#sfPermStr'); if (s) s.textContent = sfPerm('f', el.value).slice(1); };
INPUTS.sfQ = el => { const st = sfState(sfHost()); st.q = el.value; const pos = el.selectionStart; sfRepaint(); const n = $('#tool-ssh .sf-q input'); if (n) { n.focus(); n.setSelectionRange(pos, pos); } };

/* ---------- 右键菜单 ---------- */
function sfMenu(anchor, unmark) {
  const h = sfHost(), st = sfState(h), sel = st.sel.map(n => sfEntry(st, n)).filter(Boolean), one = sel.length === 1 ? sel[0] : null;
  const dirOf = one && (one.type === 'd' || (one.type === 'l' && sfResolve(st, one.target)));
  const log = one && /\.log$/.test(one.name);
  const items = sel.length ? [
    one && { icon: dirOf ? 'folder-open' : 'eye', label: dirOf ? '打开' : '打开（只读预览）', kbd: 'Enter', run: () => sfOpen(one.name) },
    { icon: 'download', label: sel.length > 1 ? `下载 ${sel.length} 项` : dirOf ? '下载（打包为 .tar.gz）' : '下载', run: () => sfDownload(sel) },
    { icon: 'folder-down', label: '下载到…', run: () => openDialog({ title: '下载到', icon: 'folder-down', width: 460, body: `<label class="fld"><span>本地目录</span><input class="inp mono" id="sfDest" value="~/workspace/${esc(curProject().name)}/tmp/"></label>`, actions: [{ label: '取消', ghost: true }, { label: '下载', primary: true, run: ov => { const d = ov.querySelector('#sfDest').value.replace(/\/?$/, '/'); sel.forEach(e => { const nm = e.type === 'f' ? e.name : e.name + '.tar.gz'; sfTx('down', nm, e.type === 'f' ? e.size : sfDirSize(st, sfJoin(st.cwd, e.name)), sfJoin(st.cwd, e.name), d + nm, () => toast(`已下载到 <code>${esc(d + nm)}</code>`, 'ok', 'download')); }); } }] }) },
    dirOf && { icon: 'upload', label: '上传到此目录…', run: () => { sfCd(sfJoin(st.cwd, one.name)); sfUploadDialog(); } },
    { sep: true },
    log && { icon: 'scroll-text', label: '在终端中 tail -f', run: () => sfTail(sfJoin(st.cwd, one.name)) },
    log && { icon: 'sparkles', label: '让 Agent 分析这个日志', accent: true, run: () => agentAsk(`分析 ${h.name}:${sfJoin(st.cwd, one.name)} 中最近的错误和告警`, ['ssh', `${h.name} · ${one.name}`]) },
    log && { sep: true },
    { icon: 'copy', label: sel.length > 1 ? '复制路径（每行一个）' : '复制路径', run: () => copyText(sel.map(e => sfJoin(st.cwd, e.name)).join('\n'), '路径') },
    one && { icon: 'type', label: '复制名称', run: () => copyText(one.name, '名称') },
    { sep: true },
    one && { icon: 'pencil', label: '重命名…', kbd: 'F2', run: () => sfRename(one.name) },
    one && { icon: 'shield', label: '属性与权限…', run: () => sfProps(one.name) },
    { icon: 'trash-2', label: sel.length > 1 ? `删除 ${sel.length} 项…` : '删除…', danger: true, kbd: 'Delete', run: () => sfDelete(sel.map(e => e.name)) },
  ] : [
    { icon: 'upload', label: '上传文件…', run: () => sfUploadDialog() },
    { icon: 'folder-plus', label: '新建文件夹…', run: () => sfMkdir() },
    { sep: true },
    { icon: 'corner-left-up', label: '返回上级目录', kbd: 'Backspace', disabled: st.cwd === '/', run: () => sfCd(sfParent(st.cwd), { up: true }) },
    { icon: 'refresh-cw', label: '刷新', run: () => ACT.sfRefresh() },
    { icon: st.hidden ? 'eye-off' : 'eye', label: '显示隐藏文件', checked: st.hidden, run: () => ACT.sfHidden() },
    { sep: true },
    { icon: 'copy', label: '复制当前路径', run: () => copyText(st.cwd, '路径') },
    { icon: 'square-terminal', label: '在终端中打开', run: () => ACT.sfTerm() },
  ];
  openMenu(anchor, items.filter(Boolean).filter((x, i, a) => !(x.sep && (i === 0 || a[i - 1].sep || i === a.length - 1))), { width: 250, onClose: unmark });
}

/* ---------- 事件 ---------- */
Object.assign(ACT, {
  sfSel: (el, e) => {
    if (e?.detail === 2 && !e.shiftKey && !e.metaKey && !e.ctrlKey) { SF_DBL = performance.now(); return sfOpen(el.dataset.n, true); }
    sfSelect(el.dataset.n, e);
  },
  sfUpRow: (el, e) => { if (e?.detail === 2) { SF_DBL = performance.now(); ACT.sfUp(); } else { const st = sfState(sfHost()); if (st.sel.length) { st.sel = []; sfSyncSel(); } $('#tool-ssh .sf-list')?.focus({ preventScroll: true }); } },
  sfGo: (el, e) => { e?.stopPropagation(); sfCd(el.dataset.p); },
  sfUp: () => { const st = sfState(sfHost()); if (st.cwd !== '/') sfCd(sfParent(st.cwd), { up: true }); },
  sfBack: () => { const st = sfState(sfHost()); const p = st.back.pop(); if (p) { st.fwd.push(st.cwd); sfCd(p, { hist: true }); } },
  sfFwd: () => { const st = sfState(sfHost()); const p = st.fwd.pop(); if (p) { st.back.push(st.cwd); sfCd(p, { hist: true }); } },
  sfRefresh: () => { sfRepaint(); toast('已刷新', 'info', 'refresh-cw'); },
  sfHidden: () => { const st = sfState(sfHost()); st.hidden = !st.hidden; sfRepaint(); },
  sfSort: el => { const st = sfState(sfHost()), k = el.dataset.k; st.sort = { k, d: st.sort.k === k ? -st.sort.d : 1 }; sfRepaint(); },
  sfEditPath: (el, e) => { if (e.target.closest('.sf-crumb')) return; const st = sfState(sfHost()); st.edit = true; sfRepaint(); const i = $('#sfPathIn'); if (i) { i.focus(); i.select(); } },
  sfUpload: () => sfUploadDialog(),
  sfDownload: () => { const st = sfState(sfHost()); sfDownload(st.sel.map(n => sfEntry(st, n)).filter(Boolean)); },
  sfMkdir: () => sfMkdir(),
  sfTerm: () => { const h = sfHost(), st = sfState(h), id = 'ssh:' + h.id; if (!TERMS[id]) TERMS[id] = { prompt: `${st.u}@${h.name}:~$ `, lines: [] }; TERMS[id].lines.push(['cmd', `cd ${st.cwd}`]); S.sshTab = '终端'; refreshTool('ssh'); },
  sfPick: () => { const i = document.createElement('input'); i.type = 'file'; i.multiple = true; i.onchange = () => { closeOverlay('dialog'); sfUploadFiles([...i.files].map(f => ({ name: f.name, size: f.size }))); }; i.click(); },
  sfTxStop: el => { const t = SF_TX.find(x => x.id === el.dataset.id); if (t) { t.state = 'stop'; sfRepaint(); toast(`已取消 ${esc(t.name)}`, 'info', 'x'); } },
  sfTxToggle: (el, e) => { if (e?.target.closest('[data-act="sfTxClear"]')) return; SF_TXOPEN = !SF_TXOPEN; sfRepaint(); },
  sfTxClear: () => { for (let i = SF_TX.length - 1; i >= 0; i--) if (SF_TX[i].state !== 'run') SF_TX.splice(i, 1); sfRepaint(); },
  sfReveal: el => toast(`已在 Finder 中显示 <code>${esc(el.dataset.p)}</code>`, 'info', 'folder-search'),
});
let SF_DBL = 0;  // 最近一次由 click(detail=2) 处理的双击；随后到来的 dblclick 事件忽略
document.addEventListener('dblclick', e => {
  const r = e.target.closest?.('#tool-ssh .sf-row'); if (!r || performance.now() - SF_DBL < 600) return;
  if (r.classList.contains('up')) ACT.sfUp(); else sfOpen(r.dataset.n, true);
});
document.addEventListener('contextmenu', e => {
  const list = e.target.closest?.('#tool-ssh .sf-list'); if (!list) return;
  e.preventDefault();
  const st = sfState(sfHost()), r = e.target.closest('.sf-row');
  if (r?.classList.contains('up')) return;
  if (r && !st.sel.includes(r.dataset.n)) { st.sel = [r.dataset.n]; st.anchor = r.dataset.n; sfRepaint(); }
  if (!r && st.sel.length) { st.sel = []; sfRepaint(); }
  const row = r && $(`#tool-ssh .sf-row[data-n="${CSS.escape(r.dataset.n)}"]`);
  sfMenu(ctxAt(e), row ? ctxMark(row) : () => { });
});
document.addEventListener('keydown', e => {
  if (e.target.id === 'sfPathIn') {
    if (e.key === 'Enter') { e.preventDefault(); const st = sfState(sfHost()); let v = e.target.value.trim().replace(/^~/, st.home); if (!v.startsWith('/')) v = sfJoin(st.cwd, v); sfCd(v.replace(/\/+$/, '') || '/'); }
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); sfState(sfHost()).edit = false; sfRepaint(); }
    return;
  }
  if (!e.target.classList?.contains('sf-list') || isOpen('dialog')) return;
  const st = sfState(sfHost()), names = sfList(st).map(x => x.name), cur = names.indexOf(st.sel[st.sel.length - 1]);
  if (e.key === 'Backspace' || (e.key === 'ArrowUp' && (e.metaKey || e.altKey))) { e.preventDefault(); ACT.sfUp(); }
  else if (e.key === 'Enter' && st.sel.length === 1) { e.preventDefault(); sfOpen(st.sel[0]); }
  else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); const n = names[Math.max(0, Math.min(names.length - 1, cur + (e.key === 'ArrowDown' ? 1 : -1)))]; if (n) { sfSelect(n, e.shiftKey ? { shiftKey: true } : null); $$('#tool-ssh .sf-row.sel').pop()?.scrollIntoView({ block: 'nearest' }); } }
  else if (e.key === 'a' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); st.sel = names.slice(); sfRepaint(); $('#tool-ssh .sf-list')?.focus(); }
  else if (e.key === 'Delete' || (e.key === 'Backspace' && e.metaKey)) { e.preventDefault(); sfDelete(st.sel); }
  else if (e.key === 'F2' && st.sel.length === 1) { e.preventDefault(); sfRename(st.sel[0]); }
});
// 从系统拖入文件上传
document.addEventListener('dragover', e => {
  const l = e.target.closest?.('#tool-ssh .sf-list'); if (!l || !e.dataTransfer?.types?.includes('Files')) return;
  e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; l.classList.add('drop');
});
document.addEventListener('dragleave', e => { const l = e.target.closest?.('#tool-ssh .sf-list'); if (l && !l.contains(e.relatedTarget)) l.classList.remove('drop'); });
document.addEventListener('drop', e => {
  const l = e.target.closest?.('#tool-ssh .sf-list'); if (!l || !e.dataTransfer?.files?.length) return;
  e.preventDefault(); l.classList.remove('drop');
  sfUploadFiles([...e.dataTransfer.files].map(f => ({ name: f.name, size: f.size })));
});
