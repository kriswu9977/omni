/* Omni 原型 —— 主区域视图：新建线程、自动化、技能与扩展、工作流画布 */
'use strict';

/* ================= 新建线程 ================= */
const SUGG = [['book-open', '解释 refund 模块的调用链与数据流'], ['flask-conical', '为 handler.go 补充表驱动单测'], ['git-pull-request', '审查当前分支的改动并列出风险点'], ['server', '排查 #prod-api-01 最近 30 分钟的 5xx 错误']];
function renderNewThread() {
  const p = curProject();
  $('#ntWrap').innerHTML = `<div class="nt-center">
    <div class="nt-logo">${logoSVG(40)}</div>
    <h1>要在 <button class="nt-proj" data-act="projectMenu" data-tip="选择项目和工作区">${projTile(p)}${p.name}${curWs() && curWs().kind !== 'local' ? `<span class="tb-ws">${ic(WS_KIND[curWs().kind][1])}${esc(curWs().name)}</span>` : ''}${ic('chevron-down', 'chev')}</button> 中做什么？</h1>
    ${composerHTML('nt', '描述任务，@ 引用文件，# 引用数据库 / SSH / HTTP / 断点，/ 使用命令')}
    <div class="nt-sugg">${SUGG.map(s => `<button class="sugg-card" data-act="useSugg" data-text="${esc(s[1])}">${ic(s[0])}<span>${esc(s[1])}</span></button>`).join('')}</div>
    <div class="nt-wf"><span class="muted sm">或交给工作流：</span>${WORKFLOWS.map(w => `<button class="pill" data-act="runWfFromNew" data-id="${w.id}">${ic('workflow')}${esc(w.name)}</button>`).join('')}</div>
  </div>`;
  syncComposer();
  setTimeout(() => $('#nt-input')?.focus(), 30);
}
function logoSVG(s = 18) {
  return `<svg width="${s}" height="${s}" viewBox="0 0 32 32" fill="none"><circle cx="16" cy="16" r="12.5" stroke="currentColor" stroke-width="2.4"/><circle cx="16" cy="16" r="5" fill="var(--accent)"/><path d="M16 3.5v5M16 23.5v5M3.5 16h5M23.5 16h5" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"/></svg>`;
}

/* ================= 自动化 ================= */
function renderAutomations() {
  const tab = S.autoTab, unread = INBOX.filter(i => i.unread).length;
  $('#autoView').innerHTML = `<div class="view-head"><div class="vh-title">${ic('calendar-clock')}<h2>自动化</h2></div>
    <div class="tabs">${[['sched', '定时任务', AUTOMATIONS.length], ['trig', '事件触发 / Bot', TRIGGERS.length], ['inbox', '运行收件箱', unread]].map(([k, l, n]) => `<button class="tab ${tab === k ? 'active' : ''}" data-act="autoTab" data-tab="${k}">${l}<span class="count ${k === 'inbox' && n ? 'hot' : ''}">${n}</span></button>`).join('')}</div>
    <span class="sp"></span><button class="btn sm primary" data-act="newAutomation">${ic('plus')}新建自动化</button></div>
    <div class="view-body"><div class="vb-inner">${tab === 'sched' ? autoSched() : tab === 'trig' ? autoTrig() : autoInbox()}</div></div>`;
  icons();
}
function autoSched() {
  return `<p class="lead muted">按计划在后台启动 Agent 线程。每次运行都在独立的 Worktree 中进行，结果进入收件箱，需要时再接手——和 Codex 的自动化一致，但每个任务可以选择不同的 Agent / 模型，也可以直接运行一个工作流。</p>
  <div class="auto-list">${AUTOMATIONS.map(a => `<div class="auto-card ${a.on ? '' : 'off'}">
    <div class="ac-ico">${ic('calendar-clock')}</div>
    <div class="ac-main"><div class="ac-title"><b>${esc(a.name)}</b>${a.projects.map(p => `<span class="chip sm">${esc(p)}</span>`).join('')}</div>
      <div class="ac-desc muted">${esc(a.desc)}</div>
      <div class="ac-meta"><span>${ic('clock')}${a.human}</span><code>${a.cron}</code>${modelChip(a.provider, a.model)}<span>${ic('git-fork')}${a.env}</span><span>${ic('send')}${a.out}</span></div></div>
    <div class="ac-side"><label class="switch"><input type="checkbox" ${a.on ? 'checked' : ''} data-change="toggleAuto" data-id="${a.id}"><span></span></label>
      <div class="ac-last ${a.last.ok ? 'ok' : 'warn'}">${ic(a.last.ok ? 'circle-check' : 'triangle-alert')}${esc(a.last.text)}</div><div class="muted sm">下次：${a.next}</div>
      <div class="row gap"><button class="btn xs" data-act="runAuto" data-id="${a.id}">${ic('play')}立即运行</button><button class="icon-btn xs" data-act="autoMore" data-id="${a.id}">${ic('ellipsis')}</button></div></div>
  </div>`).join('')}</div>`;
}
function autoTrig() {
  return `<p class="lead muted">事件驱动的 Agent：在 PR 评论或 IM 里 <b>@omni</b> 下发任务，或者由 Webhook、Git Hook、文件变化触发。回复会同步回原处，也能在线程里接手。</p>
  <div class="bot-row">${[['Slack', '#4a154b', '已连接'], ['飞书', '#3370ff', '已连接'], ['钉钉', '#0089ff', '未连接'], ['企业微信', '#07c160', '未连接'], ['GitHub App', '#24292f', '已安装']].map(([n, c, st]) => `<div class="bot-card"><span class="db-tile" style="--c:${c}">${n.slice(0, 2)}</span><div><b>${n}</b><div class="muted sm">${st === '已连接' || st === '已安装' ? ic('circle-check', 'okc') + st : st}</div></div><span class="sp"></span><button class="btn xs ${st.startsWith('未') ? 'primary' : 'ghost'}" data-act="toast" data-msg="${st.startsWith('未') ? '跳转授权（原型）' : '管理 ' + n}">${st.startsWith('未') ? '连接' : '管理'}</button></div>`).join('')}</div>
  <div class="auto-list">${TRIGGERS.map(t => `<div class="auto-card ${t.on ? '' : 'off'}"><div class="ac-ico trig">${ic(t.icon)}</div>
    <div class="ac-main"><div class="ac-title"><b>${esc(t.src)}</b></div><div class="trig-flow"><span class="when">当 ${esc(t.when)}</span>${ic('arrow-right')}<span class="then">${esc(t.then)}</span></div>
    <div class="ac-meta">${modelChip(t.provider, t.model)}${t.src.includes('Webhook') ? `<code class="sm">POST https://omni.local/hooks/3f9a…c21</code>` : ''}</div></div>
    <div class="ac-side"><label class="switch"><input type="checkbox" ${t.on ? 'checked' : ''}><span></span></label><button class="btn xs ghost" data-act="toast" data-msg="已发送测试事件（原型）">发送测试事件</button></div></div>`).join('')}</div>`;
}
function autoInbox() {
  return `<div class="inbox">${INBOX.map(i => `<div class="inbox-row ${i.unread ? 'unread' : ''}" data-act="inboxOpen" data-id="${i.id}"><span class="ib-dot"></span>${ic(i.ok ? 'circle-check' : 'triangle-alert', i.ok ? 'okc' : 'warnc')}<div class="ib-main"><b>${esc(i.title)}</b><div class="muted sm">${esc(i.auto)}</div></div><span class="muted sm">${i.time}</span>${i.thread ? `<button class="btn xs">打开线程</button>` : ''}</div>`).join('')}</div>`;
}
function newAutomationDialog(prefill = '') {
  const p = curProject();
  openDialog({ title: '新建自动化', icon: 'calendar-clock', width: 640, body: `
    <label class="fld"><span>名称</span><input class="inp" id="naName" value="${esc(prefill ? prefill.slice(0, 20) : '')}" placeholder="例如：每天早上检查依赖漏洞"></label>
    <div class="fld"><span>项目</span><div class="chip-toggles">${PROJECTS.map(x => `<button class="ct ${x.id === p.id ? 'on' : ''}" data-act="toggleOn">${x.name}</button>`).join('')}</div></div>
    <div class="fld"><span>执行内容</span><div class="seg xs" id="naKind"><button class="active" data-act="naKind" data-k="prompt">${ic('message-square')}提示词</button><button data-act="naKind" data-k="wf">${ic('workflow')}运行工作流</button></div></div>
    <div id="naPrompt"><textarea class="inp" rows="3" id="naText" placeholder="Agent 每次运行时要做什么">${esc(prefill)}</textarea></div>
    <div id="naWf" hidden><select class="inp">${WORKFLOWS.map(w => `<option>${esc(w.name)}</option>`).join('')}</select></div>
    <div class="fld"><span>计划</span><div class="row gap wrap"><div class="seg xs">${['每小时', '每天', '工作日', '每周', 'Cron'].map((x, i) => `<button class="${i === 2 ? 'active' : ''}" data-act="pickSeg">${x}</button>`).join('')}</div><input class="inp sm" type="time" value="09:00"><input class="inp sm mono" value="0 9 * * 1-5"></div><small class="muted">下次运行：明天 09:00 · 周三 09:00 · 周四 09:00</small></div>
    <div class="row gap"><label class="fld grow"><span>Agent / 模型</span><select class="inp">${modelOptions(S.provider, S.model)}</select></label><div class="fld"><span>运行环境</span><div class="seg xs">${Object.entries(ENVS).map(([k, [l, i]]) => `<button class="${k === 'worktree' ? 'active' : ''}" data-act="pickSeg">${ic(i)}${l}</button>`).join('')}</div></div></div>
    <div class="fld"><span>结果处理</span><div class="checks"><label class="chk"><input type="checkbox" checked> 写入运行收件箱</label><label class="chk"><input type="checkbox"> 有改动时自动开 PR</label><label class="chk"><input type="checkbox"> 发送到 Slack 频道</label><label class="chk"><input type="checkbox" checked> 仅在发现问题时通知我</label></div></div>`,
    actions: [{ label: '取消', ghost: true }, { label: '先试运行一次', run: () => { toast('试运行已开始，结果将出现在收件箱', 'info', 'play'); return false; } }, { label: '创建', primary: true, run: () => {
      const name = $('#naName').value.trim() || '未命名自动化';
      AUTOMATIONS.unshift({ id: 'a' + Date.now(), name, desc: $('#naText')?.value.trim() || '运行工作流', cron: '0 9 * * 1-5', human: '工作日 09:00', projects: [p.id], provider: S.provider, model: S.model, env: 'Worktree', out: '收件箱', last: { ok: true, text: '尚未运行' }, next: '明天 09:00', on: true });
      S.autoTab = 'sched'; if (S.view === 'automations') renderAutomations(); else setView('automations');
      toast(`已创建自动化「${esc(name)}」`, 'ok', 'calendar-clock');
    } }] });
}

/* ================= 技能与扩展 ================= */
function renderExtensions() {
  const tab = S.extTab;
  const right = tab === 'vscode' ? `<div class="input-ic">${ic('search')}<input id="extSearch" placeholder="在 Open VSX 中搜索扩展" value="${esc(S.extQ)}"></div><button class="btn sm" data-act="toast" data-msg="选择 .vsix 文件（原型）">${ic('package')}从 VSIX 安装…</button>`
    : tab === 'skills' ? `<button class="btn sm primary" data-act="toast" data-msg="新建技能：在 .omni/skills/ 下创建 SKILL.md（原型）">${ic('plus')}新建技能</button>` : `<button class="btn sm primary" data-act="toast" data-msg="添加 MCP 服务器（stdio / HTTP）（原型）">${ic('plus')}添加 MCP 服务器</button>`;
  $('#extView').innerHTML = `<div class="view-head"><div class="vh-title">${ic('puzzle')}<h2>技能与扩展</h2></div>
    <div class="tabs">${[['vscode', 'VS Code 扩展', EXTENSIONS.filter(e => e.installed).length], ['skills', 'Agent 技能', SKILLS.length], ['mcp', 'MCP 服务器', MCPS.length]].map(([k, l, n]) => `<button class="tab ${tab === k ? 'active' : ''}" data-act="extTab" data-tab="${k}">${l}<span class="count">${n}</span></button>`).join('')}</div>
    <span class="sp"></span>${right}</div>
    <div class="view-body ${tab === 'vscode' ? 'ext-split' : ''}" id="extBody">${tab === 'vscode' ? extVscode() : tab === 'skills' ? extSkills() : extMcp()}</div>`;
  icons();
}
const extTile = (e, cls = '') => `<span class="ext-tile ${cls}" style="--c:${e.color}">${esc(e.letter)}</span>`;
function extRow(e) {
  return `<div class="ext-row ${e.id === S.extSel ? 'sel' : ''}" data-act="extSel" data-id="${e.id}">${extTile(e)}<div class="er-main"><div class="er-name"><b>${esc(e.name)}</b>${e.compat === 'partial' ? `<span class="chip warn xs">部分兼容</span>` : ''}</div><div class="muted sm ell">${esc(e.desc)}</div><div class="er-meta muted sm">${e.verified ? ic('badge-check', 'okc') : ''}${esc(e.pub)}<span>${ic('download')}${e.dl}</span><span>★ ${e.rating}</span></div></div>
    ${e.installing ? '<button class="btn xs" disabled><span class="spinner xs"></span></button>' : e.installed ? `<button class="icon-btn xs" data-act="extSel" data-id="${e.id}" data-tip="已安装 · 管理">${ic('settings')}</button>` : `<button class="btn xs primary" data-act="extInstall" data-id="${e.id}">安装</button>`}</div>`;
}
function extVscode() {
  const q = S.extQ.toLowerCase(), m = e => !q || (e.name + e.desc + e.id).toLowerCase().includes(q);
  const inst = EXTENSIONS.filter(e => e.installed && m(e)), more = EXTENSIONS.filter(e => !e.installed && m(e));
  const e = EXTENSIONS.find(x => x.id === S.extSel) || EXTENSIONS[0];
  return `<div class="ext-list"><div class="ext-src">${ic('store')}<span>来源：<b>Open VSX Registry</b></span><span class="sp"></span><button class="pill" data-act="toast" data-msg="可切换到企业私有市场或仅本地 VSIX">切换${ic('chevron-down')}</button></div>
    <div class="ext-sec">已安装 · ${inst.length}</div>${inst.map(extRow).join('')}
    <div class="ext-sec">推荐 · 适合 ${esc(curProject().name)}（${esc(curProject().lang)}）</div>${more.map(extRow).join('') || '<div class="muted sm pad">无匹配</div>'}</div>
  <div class="ext-detail">
    <div class="ed-head">${extTile(e, 'lg')}<div><h2>${esc(e.name)}</h2><div class="muted">${e.verified ? ic('badge-check', 'okc') : ''}${esc(e.pub)} · <code>${e.id}</code></div><div class="muted sm">${ic('download')} ${e.dl} 次下载 · ★ ${e.rating}</div>
      <div class="row gap" style="margin-top:10px">${e.installed ? `<button class="btn sm">禁用</button><button class="btn sm ghost" data-act="extUninstall" data-id="${e.id}">卸载</button><button class="btn sm ghost">${ic('settings')}扩展设置</button>` : `<button class="btn sm primary" data-act="extInstall" data-id="${e.id}">${ic('download')}安装</button>`}</div></div></div>
    <p>${esc(e.desc)}</p>
    <div class="compat ${e.compat}">${ic(e.compat === 'full' ? 'circle-check' : 'triangle-alert')}<div><b>${e.compat === 'full' ? '完全兼容' : '部分兼容'}</b><div class="sm">${e.compat === 'full' ? '在 Omni 的 VS Code 扩展宿主中原生运行（Node.js 进程 · VS Code API 1.95 兼容层）。' : esc(e.note || '部分 API 以兼容模式运行。')}</div></div></div>
    <h4>功能贡献</h4><div class="contrib">${e.contrib.map(c => `<span class="tag">${esc(c)}</span>`).join('')}</div>
    <h4>与 Agent 集成</h4>
    ${setRow('把此扩展的命令暴露为 Agent 工具', '例如 Agent 可以调用 “Go: Generate Unit Tests”，默认需批准', sw(e.installed))}
    ${setRow('诊断信息作为 Agent 上下文', '语言服务器给出的错误 / 警告会自动附加到相关线程', sw(true))}
  </div>`;
}
function extSkills() {
  return `<p class="lead muted">技能是可复用的 Agent 指令包（SKILL.md + 脚本），可在全局、团队仓库或项目内定义；任意 Agent / 模型都能加载。</p>
  <div class="card-grid">${SKILLS.map(s => `<div class="skill-card ${s.on ? '' : 'off'}"><div class="row">${ic('sparkles', 'accent-text')}<b>${esc(s.name)}</b><span class="sp"></span><label class="switch"><input type="checkbox" ${s.on ? 'checked' : ''}><span></span></label></div><div class="muted">${esc(s.desc)}</div><div class="row gap sm muted"><span class="chip sm">${esc(s.scope)}</span><code class="ell">${esc(s.src)}</code></div></div>`).join('')}</div>`;
}
function extMcp() {
  const st = { connected: ['ok', '已连接'], auth: ['warn', '需要授权'], stopped: ['', '已停止'] };
  return `<p class="lead muted">MCP 服务器为所有 Agent 提供统一的外部工具；按作用域启用，每个工具都遵循权限模式。</p>
  <table class="tbl"><thead><tr><th>名称</th><th>传输</th><th>工具</th><th>作用域</th><th>状态</th><th></th></tr></thead><tbody>${MCPS.map(m => `<tr><td><b>${esc(m.name)}</b></td><td><span class="tag">${m.type}</span></td><td>${m.tools}</td><td>${esc(m.scope)}</td><td><span class="chip sm ${st[m.status][0]}">${st[m.status][1]}</span></td><td>${m.status === 'auth' ? '<button class="btn xs primary" data-act="toast" data-msg="打开授权页面（原型）">授权</button>' : sw(m.status === 'connected')}</td></tr>`).join('')}</tbody></table>`;
}

/* ================= 工作流画布 ================= */
const TYPE_META = {
  trigger: { label: '触发器', icon: 'zap', color: 'var(--yellow)' }, agent: { label: 'Agent', icon: 'bot', color: 'var(--accent)' },
  tool: { label: '工具', icon: 'wrench', color: 'var(--cyan)' }, cond: { label: '条件分支', icon: 'split', color: 'var(--orange)' },
  human: { label: '人工审批', icon: 'user-check', color: 'var(--purple)' }, output: { label: '输出', icon: 'send', color: 'var(--green)' },
  par: { label: '并行', icon: 'git-fork', color: 'var(--cyan)' }, loop: { label: '循环', icon: 'repeat', color: 'var(--orange)' },
};
const PALETTE = [
  ['触发器', [['trigger', '手动触发', 'hand'], ['trigger', '定时', 'calendar-clock'], ['trigger', 'Git / PR 事件', 'git-pull-request'], ['trigger', 'Webhook', 'webhook'], ['trigger', 'Jira / 工单', 'ticket']]],
  ['Agent', [['agent', '通用 Agent', 'bot'], ['agent', '规划 Agent', 'map'], ['agent', '审查 Agent', 'scan-search'], ['agent', '测试 Agent', 'flask-conical']]],
  ['工具', [['tool', 'Shell 命令', 'square-terminal'], ['tool', 'HTTP 请求', 'globe'], ['tool', 'SQL 查询', 'database'], ['tool', 'SSH 命令', 'server'], ['tool', 'Git 操作', 'git-branch'], ['tool', 'MCP 工具', 'plug']]],
  ['控制', [['cond', '条件分支', 'split'], ['par', '并行', 'git-fork'], ['loop', '循环', 'repeat'], ['human', '人工审批', 'user-check']]],
  ['输出', [['output', '通知', 'bell'], ['output', '创建 PR', 'git-pull-request-arrow'], ['output', '写入文件', 'file-output']]],
];
const ALL_TOOLS = ['读文件', '写文件', 'Shell', 'Git', '搜索', 'HTTP', '数据库', 'SSH', 'Jira', '浏览器'];
const NODE_W = 220;
const curWf = () => WORKFLOWS.find(w => w.id === S.wf.id) || WORKFLOWS[0];
const wfNode = id => curWf().nodes.find(n => n.id === id);

function renderWorkflows() {
  const wf = curWf();
  $('#wfView').innerHTML = `<div class="view-head wf-head">
      <button class="wf-picker" data-act="wfPick">${ic('workflow')}<b>${esc(wf.name)}</b>${ic('chevron-down', 'chev')}</button>
      <span class="chip ok sm">${wf.ver === '草稿' ? '草稿' : '已发布 ' + wf.ver}</span><span class="muted sm ell">${esc(wf.last)}</span>
      <span class="sp"></span>
      <div class="zoom"><button class="icon-btn sm" data-act="wfZoom" data-d="-1" data-tip="缩小">${ic('minus')}</button><span id="wfZoomLbl">${Math.round(S.wf.z * 100)}%</span><button class="icon-btn sm" data-act="wfZoom" data-d="1" data-tip="放大">${ic('plus')}</button><button class="icon-btn sm" data-act="wfFit" data-tip="适应画布">${ic('maximize')}</button></div>
      <button class="btn sm" data-act="wfLogToggle">${ic('scroll-text')}运行日志</button>
      <button class="btn sm" data-act="toast" data-msg="已保存「${esc(wf.name)}」· 可导出为 .omni/workflows/*.yaml 纳入版本管理">${ic('save')}保存</button>
      <button class="btn sm primary" data-act="wfRun" id="wfRunBtn">${ic('play')}试运行</button>
    </div>
    <div class="wf-body">
      <aside class="wf-palette"><div class="pal-tip muted sm">拖入画布或点击添加</div>${PALETTE.map(([g, items]) => `<div class="pal-g">${g}</div>${items.map(([t, l, i]) => `<div class="pal-i" draggable="true" data-type="${t}" data-title="${l}" data-act="palAdd" style="--tc:${TYPE_META[t].color}">${ic(i)}<span>${l}</span></div>`).join('')}`).join('')}</aside>
      <div class="wf-canvas" id="wfCanvas"><div class="wf-layer" id="wfLayer"><svg class="wf-edges" id="wfEdges" width="4000" height="4000"></svg><div id="wfLabels"></div><div id="wfNodes"></div></div>
        <div class="wf-hint muted sm">${ic('mouse-pointer-2')}拖动节点 · 从底部端口拖出连线 · 拖动空白处平移 · ⌘/Ctrl + 滚轮缩放 · Delete 删除</div>
        <div class="wf-log ${S.wf.logOpen ? 'open' : ''}" id="wfLog"></div>
      </div>
      <aside class="wf-inspector" id="wfInspector"></aside>
    </div>`;
  renderNodes(); renderInspector(); renderWfLog(); applyTransform(); bindCanvas(); icons();
  requestAnimationFrame(() => { if (!S.wf.fitted) wfFit(); drawEdges(); });
}
function nodeHTML(n) {
  const m = TYPE_META[n.type], st = S.wf.status[n.id] || '';
  let body;
  if (n.type === 'agent') { const p = prov(n.provider); body = `<div class="wn-model" style="--c:${p.color}">${pvDot(p, 'xs')}<span class="ell">${esc(p.name)}</span><b>${esc(modelLabel(n.provider, n.model))}</b></div>${n.tools?.length ? `<div class="wn-tools">${n.tools.map(t => `<span>${t}</span>`).join('')}</div>` : ''}`; }
  else body = `<div class="wn-sub ${n.type === 'cond' || n.type === 'trigger' ? 'mono' : ''}">${esc(n.sub || '')}</div>`;
  if (st === 'wait') body += `<div class="wn-approve"><button class="btn xs primary" data-act="wfApprove">${ic('check')}批准</button><button class="btn xs ghost" data-act="wfReject">驳回</button></div>`;
  const outs = n.type === 'cond' ? `<span class="port out yes" data-node="${n.id}" data-port="是"><i>是</i></span><span class="port out no" data-node="${n.id}" data-port="否"><i>否</i></span>` : n.type === 'output' ? '' : `<span class="port out" data-node="${n.id}"></span>`;
  return `<div class="wf-node t-${n.type} ${S.wf.sel === n.id ? 'sel' : ''} ${st}" data-node="${n.id}" style="left:${n.x}px;top:${n.y}px;--tc:${m.color}">
    ${n.type !== 'trigger' ? `<span class="port in" data-node="${n.id}"></span>` : ''}
    <div class="wn-head"><span class="wn-ic">${ic(m.icon)}</span><div class="wn-tt"><div class="wn-kind">${m.label}${n.effort ? ` · 推理${n.effort}` : ''}</div><div class="wn-title">${esc(n.title)}</div></div><span class="wn-st">${st === 'running' ? '<span class="spinner xs"></span>' : st === 'done' ? ic('circle-check') : st === 'fail' ? ic('circle-x') : st === 'wait' ? ic('hourglass') : ''}</span></div>
    <div class="wn-body">${body}</div>${outs}</div>`;
}
function renderNodes() { const box = $('#wfNodes'); if (!box) return; box.innerHTML = curWf().nodes.map(nodeHTML).join(''); icons(); }
function applyTransform() {
  const l = $('#wfLayer'); if (!l) return;
  l.style.transform = `translate(${S.wf.px}px, ${S.wf.py}px) scale(${S.wf.z})`;
  const z = $('#wfZoomLbl'); if (z) z.textContent = Math.round(S.wf.z * 100) + '%';
  const cv = $('#wfCanvas'); if (cv) { cv.style.backgroundSize = `${22 * S.wf.z}px ${22 * S.wf.z}px`; cv.style.backgroundPosition = `${S.wf.px}px ${S.wf.py}px`; }
}
function nodeH(id) { return $(`.wf-node[data-node="${id}"]`)?.offsetHeight || 84; }
function edgeGeom(A, B, lbl) {
  const hA = nodeH(A.id), hB = nodeH(B.id);
  const x1 = A.x + (A.type === 'cond' ? (lbl === '否' ? NODE_W * 0.7 : NODE_W * 0.3) : NODE_W / 2), y1 = A.y + hA;
  const x2 = B.x + NODE_W / 2, y2 = B.y;
  if (y2 < y1 - 10 && Math.abs(A.y - B.y) < 40) {
    const r = A.x < B.x, sx = r ? A.x + NODE_W : A.x, sy = A.y + hA / 2, ex = r ? B.x : B.x + NODE_W, ey = B.y + hB / 2;
    return { d: `M${sx} ${sy} C${(sx + ex) / 2} ${sy} ${(sx + ex) / 2} ${ey} ${ex} ${ey}`, lx: (sx + ex) / 2, ly: (sy + ey) / 2 };
  }
  if (y2 < y1 - 10) {
    const sx = A.x + NODE_W, sy = A.y + hA / 2, ex = B.x + NODE_W, ey = B.y + hB / 2, cx = Math.max(sx, ex) + 90;
    return { d: `M${sx} ${sy} C${cx} ${sy} ${cx} ${ey} ${ex} ${ey}`, lx: cx - 24, ly: (sy + ey) / 2, back: true };
  }
  const dy = Math.max(30, (y2 - y1) / 2);
  return { d: `M${x1} ${y1} C${x1} ${y1 + dy} ${x2} ${y2 - dy} ${x2} ${y2}`, lx: (x1 + x2) / 2, ly: (y1 + y2) / 2 };
}
function drawEdges() {
  const svg = $('#wfEdges'); if (!svg) return;
  const wf = curWf(), by = Object.fromEntries(wf.nodes.map(n => [n.id, n]));
  let paths = `<defs>${[['', 'var(--tx-3)'], ['-run', 'var(--accent)'], ['-done', 'var(--green)']].map(([k, c]) => `<marker id="arr${k}" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0L10 5L0 10z" fill="${c}"/></marker>`).join('')}</defs>`, labels = '';
  wf.edges.forEach(([f, t, lbl]) => {
    const A = by[f], B = by[t]; if (!A || !B) return;
    const g = edgeGeom(A, B, lbl), es = S.wf.edgeState[f + '>' + t] || '';
    paths += `<path class="wf-edge ${es} ${g.back ? 'loop' : ''}" d="${g.d}" marker-end="url(#arr${es ? '-' + es : ''})"/>`;
    if (lbl && A.type !== 'cond') labels += `<div class="wf-elabel" style="left:${g.lx}px;top:${g.ly}px">${esc(lbl)}</div>`;
  });
  paths += '<path id="wfTemp" class="wf-edge temp" d=""/>';
  svg.innerHTML = paths; $('#wfLabels').innerHTML = labels;
}
function selectNode(id) {
  S.wf.sel = id;
  $$('.wf-node').forEach(n => n.classList.toggle('sel', n.dataset.node === id));
  renderInspector();
}
function toCanvas(cx, cy) { const r = $('#wfCanvas').getBoundingClientRect(); return [(cx - r.left - S.wf.px) / S.wf.z, (cy - r.top - S.wf.py) / S.wf.z]; }
function bindCanvas() {
  const cv = $('#wfCanvas');
  cv.addEventListener('mousedown', e => {
    if (e.button !== 0 || e.target.closest('button, .wf-log, input, select, textarea')) return;
    const port = e.target.closest('.port.out'), node = e.target.closest('.wf-node');
    if (port) return startConnect(e, port);
    if (node) return startDrag(e, node);
    startPan(e);
  });
  cv.addEventListener('wheel', e => {
    e.preventDefault();
    if (e.ctrlKey || e.metaKey) zoomAt(e.clientX, e.clientY, e.deltaY < 0 ? 1.08 : 1 / 1.08);
    else { S.wf.px -= e.deltaX; S.wf.py -= e.deltaY; applyTransform(); }
  }, { passive: false });
  cv.addEventListener('dragover', e => e.preventDefault());
  cv.addEventListener('drop', e => { e.preventDefault(); const d = e.dataTransfer.getData('text/plain'); if (!d.startsWith('omni:')) return; const [type, title] = d.slice(5).split('|'); const [x, y] = toCanvas(e.clientX, e.clientY); addNode(type, title, x - NODE_W / 2, y - 30); });
  $$('.pal-i').forEach(p => p.addEventListener('dragstart', e => e.dataTransfer.setData('text/plain', `omni:${p.dataset.type}|${p.dataset.title}`)));
}
function startDrag(e, el) {
  const n = wfNode(el.dataset.node), sx = e.clientX, sy = e.clientY, ox = n.x, oy = n.y; let moved = false;
  const mv = ev => {
    const dx = (ev.clientX - sx) / S.wf.z, dy = (ev.clientY - sy) / S.wf.z;
    if (Math.abs(dx) + Math.abs(dy) > 3) moved = true; if (!moved) return;
    n.x = Math.round((ox + dx) / 10) * 10; n.y = Math.round((oy + dy) / 10) * 10;
    el.style.left = n.x + 'px'; el.style.top = n.y + 'px'; el.classList.add('dragging'); drawEdges();
  };
  const up = () => { removeEventListener('mousemove', mv); removeEventListener('mouseup', up); el.classList.remove('dragging'); if (!moved) selectNode(n.id); };
  addEventListener('mousemove', mv); addEventListener('mouseup', up);
}
function startPan(e) {
  const sx = e.clientX, sy = e.clientY, ox = S.wf.px, oy = S.wf.py; let moved = false;
  $('#wfCanvas').classList.add('panning');
  const mv = ev => { if (Math.abs(ev.clientX - sx) + Math.abs(ev.clientY - sy) > 3) moved = true; S.wf.px = ox + ev.clientX - sx; S.wf.py = oy + ev.clientY - sy; applyTransform(); };
  const up = () => { removeEventListener('mousemove', mv); removeEventListener('mouseup', up); $('#wfCanvas')?.classList.remove('panning'); if (!moved && S.wf.sel) selectNode(null); };
  addEventListener('mousemove', mv); addEventListener('mouseup', up);
}
function startConnect(e, port) {
  e.preventDefault();
  const A = wfNode(port.dataset.node), lbl = port.dataset.port;
  const tmp = $('#wfTemp'), h = nodeH(A.id);
  const x1 = A.x + (A.type === 'cond' ? (lbl === '否' ? NODE_W * 0.7 : NODE_W * 0.3) : NODE_W / 2), y1 = A.y + h;
  $('#wfCanvas').classList.add('connecting');
  const mv = ev => { const [x2, y2] = toCanvas(ev.clientX, ev.clientY); const dy = Math.max(30, Math.abs(y2 - y1) / 2); tmp.setAttribute('d', `M${x1} ${y1} C${x1} ${y1 + dy} ${x2} ${y2 - dy} ${x2} ${y2}`); };
  const up = ev => {
    removeEventListener('mousemove', mv); removeEventListener('mouseup', up); $('#wfCanvas')?.classList.remove('connecting'); tmp.setAttribute('d', '');
    const target = document.elementFromPoint(ev.clientX, ev.clientY)?.closest('.wf-node');
    if (!target || target.dataset.node === A.id) return;
    const B = wfNode(target.dataset.node); if (B.type === 'trigger') { toast('触发器不能作为连线终点', 'warn'); return; }
    const wf = curWf();
    if (wf.edges.some(x => x[0] === A.id && x[1] === B.id)) return;
    wf.edges.push(lbl ? [A.id, B.id, lbl] : [A.id, B.id]); drawEdges();
    toast(`已连接：${esc(A.title)} → ${esc(B.title)}`, 'ok', 'spline');
  };
  addEventListener('mousemove', mv); addEventListener('mouseup', up);
}
function zoomAt(cx, cy, f) {
  const r = $('#wfCanvas').getBoundingClientRect(), z0 = S.wf.z, z = Math.min(1.8, Math.max(0.3, z0 * f));
  const mx = cx - r.left, my = cy - r.top;
  S.wf.px = mx - (mx - S.wf.px) * z / z0; S.wf.py = my - (my - S.wf.py) * z / z0; S.wf.z = z; applyTransform();
}
function wfFit() {
  const cv = $('#wfCanvas'); if (!cv) return;
  const ns = curWf().nodes; if (!ns.length) return;
  const minX = Math.min(...ns.map(n => n.x)), minY = Math.min(...ns.map(n => n.y));
  const maxX = Math.max(...ns.map(n => n.x + NODE_W)) + 100, maxY = Math.max(...ns.map(n => n.y + nodeH(n.id)));
  const W = cv.clientWidth, H = cv.clientHeight - (S.wf.logOpen ? 190 : 0);
  const z = Math.min(1.05, (W - 60) / (maxX - minX), (H - 60) / (maxY - minY));
  S.wf.z = Math.max(0.35, z); S.wf.px = (W - (maxX - minX) * S.wf.z) / 2 - minX * S.wf.z + 30 * S.wf.z; S.wf.py = 30 - minY * S.wf.z;
  S.wf.fitted = true; applyTransform();
}
function addNode(type, title, x, y) {
  const wf = curWf(), id = 'n' + Math.random().toString(36).slice(2, 6);
  const subs = { 'Shell 命令': 'Shell · make test', 'HTTP 请求': 'HTTP · POST {{host}}/…', 'SQL 查询': '数据库 · orders@prod-ro（只读）', 'SSH 命令': 'SSH · prod-api-01', 'Git 操作': 'Git · 创建分支', 'MCP 工具': 'MCP · github.create_issue', '条件分支': '{{prev.ok}} == true', '人工审批': '审批人：我', '通知': 'Slack #team-order', '创建 PR': 'GitHub PR', '写入文件': 'docs/report.md', '定时': '0 9 * * 1-5', 'Webhook': 'POST /hooks/…', '并行': '同时执行所有下游分支', '循环': '最多 3 次' };
  const n = { id, type, title, x: Math.round(x / 10) * 10, y: Math.round(y / 10) * 10, sub: subs[title] || '' };
  if (type === 'agent') Object.assign(n, { provider: S.provider, model: S.model, effort: '中', tools: ['读文件', '搜索'] });
  wf.nodes.push(n); renderNodes(); selectNode(id); requestAnimationFrame(drawEdges);
  toast(`已添加「${esc(title)}」· 从上游节点底部端口拖线连接到它`, 'ok', 'plus');
}
function deleteSelectedNode() {
  const wf = curWf(), id = S.wf.sel; if (!id) return;
  const n = wfNode(id); wf.nodes = wf.nodes.filter(x => x.id !== id); wf.edges = wf.edges.filter(e => e[0] !== id && e[1] !== id);
  S.wf.sel = null; renderNodes(); renderInspector(); requestAnimationFrame(drawEdges); toast(`已删除「${esc(n.title)}」`, 'info', 'trash-2');
}
function newWorkflow() {
  const id = 'wf' + Date.now();
  WORKFLOWS.push({ id, name: '未命名工作流', ver: '草稿', desc: '', last: '尚未运行', nodes: [{ id: 'n1', type: 'trigger', title: '手动触发', sub: '线程中 /workflow 或点击试运行', x: 240, y: 40 }], edges: [], run: ['n1'], logs: {} });
  S.wf = { ...S.wf, id, sel: 'n1', status: {}, edgeState: {}, logs: [], fitted: true, z: 1, px: 40, py: 30 };
  renderWorkflows(); toast('已创建空白工作流：从左侧拖入节点，并为每个 Agent 节点选择模型', 'ok', 'workflow');
}
function defaultPrompt(n) {
  return { '需求分析 & 技术方案': '阅读 Jira Story {{trigger.issue.key}} 与相关代码，输出：影响范围、技术方案、任务拆分（JSON）。', '后端实现': '按 {{n2.plan.backend}} 在 Worktree 中实现后端改动，保持 AGENTS.md 中的约定。', '前端实现': '按 {{n2.plan.frontend}} 实现前端改动，补充组件测试。', '修复失败用例': '根据 {{n5.output}} 中失败的用例定位并修复，最多修改 5 个文件。', '代码审查': '审查本次 Diff：正确性、并发安全、金额精度、SQL 注入，输出行内评论。' }[n.title] || '描述这个 Agent 节点要完成的任务，可以用 {{节点ID.输出}} 引用上游结果。';
}
function renderInspector() {
  const box = $('#wfInspector'); if (!box) return;
  const wf = curWf(), n = wf.nodes.find(x => x.id === S.wf.sel);
  if (!n) {
    const usage = {}; wf.nodes.filter(x => x.type === 'agent').forEach(x => { const k = x.provider + '|' + x.model; usage[k] = (usage[k] || 0) + 1; });
    box.innerHTML = `<div class="ins-head">${ic('workflow')}<div><div class="muted sm">工作流</div><b>${esc(wf.name)}</b></div></div><div class="ins-body">
      <label class="fld"><span>名称</span><input class="inp" data-input="wfName" value="${esc(wf.name)}"></label>
      <label class="fld"><span>描述</span><textarea class="inp" rows="3">${esc(wf.desc)}</textarea></label>
      <div class="fld"><span>本工作流使用的模型</span><div class="usage">${Object.entries(usage).map(([k, c]) => { const [p, m] = k.split('|'); return `<div class="usage-row">${modelChip(p, m)}<span class="muted sm">× ${c}</span></div>`; }).join('') || '<span class="muted sm">还没有 Agent 节点</span>'}</div></div>
      <label class="fld"><span>默认模型（节点未指定时）</span><select class="inp">${modelOptions('claude', 'claude-sonnet-5-5')}</select></label>
      <div class="row gap"><label class="fld grow"><span>并发上限</span><input class="inp" value="3"></label><label class="fld grow"><span>单次成本上限</span><input class="inp" value="$5.00"></label></div>
      <div class="fld"><span>触发方式</span><div class="chip-toggles"><button class="ct on" data-act="toggleOn">手动</button><button class="ct on" data-act="toggleOn">/workflow 命令</button><button class="ct" data-act="toggleOn">自动化</button><button class="ct on" data-act="toggleOn">事件</button></div></div>
      <div class="note">${ic('info')}选中任一节点，即可单独为它指定 Agent 与模型 —— 同一个工作流里可以混用 Claude Code、Codex、Gemini 与你自定义的 API。</div></div>`;
    icons(); return;
  }
  const m = TYPE_META[n.type];
  let body = `<label class="fld"><span>名称</span><input class="inp" data-input="nodeTitle" value="${esc(n.title)}"></label>`;
  if (n.type === 'agent') body += `
    <label class="fld"><span>Agent / 模型</span><select class="inp" data-change="nodeModel">${modelOptions(n.provider, n.model)}</select><small class="muted">每个节点都可以选择不同的 CLI Agent 或自定义 API</small></label>
    <div class="fld"><span>推理强度</span><div class="seg xs">${['低', '中', '高', '极高'].map(x => `<button class="${n.effort === x ? 'active' : ''}" data-act="nodeEffort" data-v="${x}">${x}</button>`).join('')}</div></div>
    <label class="fld"><span>指令</span><textarea class="inp" rows="5" data-input="nodePrompt">${esc(n.prompt || defaultPrompt(n))}</textarea><small class="muted">可引用上游输出，例如 {{n2.plan}}、{{trigger.issue.key}}</small></label>
    <div class="fld"><span>可用工具</span><div class="chip-toggles">${ALL_TOOLS.map(t => `<button class="ct ${n.tools?.includes(t) ? 'on' : ''}" data-act="nodeTool" data-v="${t}">${t}</button>`).join('')}</div></div>
    <div class="row gap"><label class="fld grow"><span>权限</span><select class="inp"><option>需批准</option><option>只读</option><option>自动（Worktree 内）</option></select></label><label class="fld grow"><span>运行环境</span><select class="inp"><option>继承工作流</option><option>Worktree</option><option>本地</option><option>云端</option></select></label></div>
    <div class="row gap"><label class="fld grow"><span>超时</span><input class="inp" value="20 分钟"></label><label class="fld grow"><span>失败重试</span><input class="inp" value="2"></label></div>
    <label class="fld"><span>输出格式</span><select class="inp"><option>结构化 JSON（按 Schema）</option><option>Markdown</option><option>补丁（diff）</option></select></label>
    <div class="est">${ic('gauge')}<span>预估 ~18k tokens / 次 · ≈ $0.42 · 平均 2 分 10 秒</span></div>`;
  else if (n.type === 'cond') body += `<label class="fld"><span>条件表达式</span><input class="inp mono" value="${esc(n.sub)}"></label><div class="fld"><span>分支</span><div class="muted sm">左侧端口「是」，右侧端口「否」；可以连回上游节点形成重试循环</div></div><label class="fld"><span>或让模型判断</span><select class="inp"><option>不使用</option>${modelOptions('corp', 'claude-haiku-5-5')}</select></label>`;
  else if (n.type === 'human') body += `<label class="fld"><span>审批人</span><input class="inp" value="我, zhang.wei"></label><div class="row gap"><label class="fld grow"><span>超时</span><input class="inp" value="24 小时"></label><label class="fld grow"><span>超时后</span><select class="inp"><option>终止运行</option><option>自动通过</option></select></label></div><label class="fld"><span>通知渠道</span><select class="inp"><option>Omni 收件箱 + Slack 私信</option><option>仅收件箱</option></select></label>`;
  else if (n.type === 'trigger') body += `<label class="fld"><span>配置</span><textarea class="inp mono" rows="3">${esc(n.sub)}</textarea></label><label class="fld"><span>输入变量</span><input class="inp mono" value="trigger.issue, trigger.user"></label>`;
  else body += `<label class="fld"><span>${n.type === 'tool' ? '命令 / 请求' : '目标'}</span><textarea class="inp mono" rows="3">${esc(n.sub)}</textarea></label>${n.type === 'tool' ? `<div class="row gap"><label class="fld grow"><span>工作目录</span><input class="inp mono" value="{{worktree}}"></label><label class="fld grow"><span>超时</span><input class="inp" value="10 分钟"></label></div>` : ''}`;
  box.innerHTML = `<div class="ins-head"><span class="wn-ic" style="--tc:${m.color}">${ic(m.icon)}</span><div><div class="muted sm">${m.label} 节点 · ${n.id}</div><b>${esc(n.title)}</b></div><span class="sp"></span><button class="icon-btn sm" data-act="wfDelNode" data-tip="删除节点  ⌫">${ic('trash-2')}</button></div><div class="ins-body">${body}</div>`;
  icons();
}
function wfLog(text, cls = '') { const t = new Date(); S.wf.logs.push([`${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}:${String(t.getSeconds()).padStart(2, '0')}`, text, cls]); renderWfLog(); }
function renderWfLog() {
  const el = $('#wfLog'); if (!el) return;
  el.classList.toggle('open', S.wf.logOpen);
  el.innerHTML = `<div class="wl-head">${ic('scroll-text')}<b>运行日志</b>${S.wf.running ? '<span class="spinner xs"></span><span class="muted sm">运行中</span>' : ''}<span class="sp"></span>${S.wf.approve ? `<span class="muted sm">人工审批节点等待中</span><button class="btn xs primary" data-act="wfApprove">${ic('check')}批准</button><button class="btn xs ghost" data-act="wfReject">驳回</button>` : ''}<button class="icon-btn xs" data-act="wfLogToggle">${ic('x')}</button></div><div class="wl-body">${S.wf.logs.map(([t, x, c]) => `<div class="wl-row ${c}"><span class="muted">${t}</span><span>${x}</span></div>`).join('') || '<div class="muted sm">点击「试运行」查看每个节点的模型、耗时与成本</div>'}</div>`;
  const b = el.querySelector('.wl-body'); b.scrollTop = b.scrollHeight; icons();
}
function ensureVisible(ids) {
  const cv = $('#wfCanvas'); if (!cv) return;
  const ns = ids.map(wfNode).filter(Boolean); if (!ns.length) return;
  const top = Math.min(...ns.map(n => n.y)) * S.wf.z + S.wf.py;
  const bottom = Math.max(...ns.map(n => n.y + nodeH(n.id))) * S.wf.z + S.wf.py;
  const limit = cv.clientHeight - (S.wf.logOpen ? 206 : 24);
  if (bottom > limit) S.wf.py -= bottom - limit;
  else if (top < 16) S.wf.py += 16 - top;
  else return;
  cv.querySelector('.wf-layer').style.transition = 'transform .35s ease'; applyTransform();
  setTimeout(() => { const l = $('#wfLayer'); if (l) l.style.transition = ''; }, 380);
}
function refreshWfRun() { renderNodes(); requestAnimationFrame(drawEdges); const b = $('#wfRunBtn'); if (b) b.disabled = S.wf.running; }
async function wfRun() {
  const wf = curWf(); if (S.wf.running) return;
  Object.assign(S.wf, { running: true, status: {}, edgeState: {}, logs: [], logOpen: true, counts: {} });
  refreshWfRun(); renderWfLog();
  wfLog(`▶ 开始试运行「${esc(wf.name)}」· 沙箱 Worktree`, 'head');
  let prev = [];
  for (const step of wf.run) {
    if (!S.wf.running || S.wf.id !== wf.id) return;
    const cur = (Array.isArray(step) ? step : [step]).map(s => s.split(':'));
    const ids = cur.map(c => c[0]);
    wf.edges.forEach(([f, t, l]) => { if (prev.some(p => p[0] === f && (!p[1] || p[1] === l)) && ids.includes(t)) S.wf.edgeState[f + '>' + t] = 'run'; });
    ids.forEach(id => { S.wf.status[id] = 'running'; });
    refreshWfRun(); ensureVisible(ids);
    if (ids.some(id => wfNode(id)?.type === 'human')) {
      ids.forEach(id => { S.wf.status[id] = 'wait'; }); refreshWfRun();
      const wait = new Promise(r => { S.wf.approve = r; });
      wfLog('⏸ 等待人工审批 · 在节点或日志栏中点击「批准」', 'warn');
      ensureVisible(ids);
      await wait;
      if (!S.wf.running) return;
    } else await sleep(850 + Math.random() * 650);
    Object.keys(S.wf.edgeState).forEach(k => { if (S.wf.edgeState[k] === 'run') S.wf.edgeState[k] = 'done'; });
    cur.forEach(([id, br]) => {
      const n = wfNode(id); if (!n) return;
      const cnt = S.wf.counts[id] = (S.wf.counts[id] || 0) + 1;
      const custom = wf.logs[`${id}#${cnt}`];
      S.wf.status[id] = custom && custom.includes('✗') ? 'fail' : 'done';
      let line;
      if (custom) line = custom;
      else if (n.type === 'agent') { const p = prov(n.provider); const tk = 8 + Math.floor(Math.random() * 30); line = `${esc(n.title)} · <span class="mc">${esc(p.name)} ${esc(modelLabel(n.provider, n.model))}</span> → 完成（${tk}k tokens · $${(tk * 0.021).toFixed(2)}）`; }
      else if (n.type === 'cond') line = `${esc(n.title)} → <b>${br}</b>`;
      else if (n.type === 'human') line = `${esc(n.title)} → 已由「我」批准`;
      else line = `${esc(n.title)} → 完成`;
      wfLog(line, S.wf.status[id] === 'fail' ? 'err' : n.type === 'agent' ? 'agent' : '');
    });
    prev = cur;
    refreshWfRun();
  }
  S.wf.running = false; refreshWfRun();
  wfLog('✓ 运行完成 · 用时 2 分 14 秒 · 预估成本 $1.86', 'ok');
  toast(`工作流「${esc(wf.name)}」试运行完成`, 'ok', 'workflow');
}

Object.assign(ACT, {
  toggleTheme: () => toggleTheme(),
  autoTab: el => { S.autoTab = el.dataset.tab; renderAutomations(); },
  newAutomation: () => newAutomationDialog(),
  runAuto: el => { const a = AUTOMATIONS.find(x => x.id === el.dataset.id); toast(`已开始运行「${esc(a.name)}」`, 'info', 'play'); setTimeout(() => { INBOX.unshift({ id: 'i' + Date.now(), unread: true, title: `${a.name}：运行完成，未发现问题`, auto: a.name, time: '刚刚', ok: true }); a.last = { ok: true, text: '刚刚 · 未发现问题' }; if (S.view === 'automations') renderAutomations(); renderSidebar(); toast(`「${esc(a.name)}」运行完成，结果已进入收件箱`, 'ok', 'inbox'); }, 1800); },
  autoMore: el => openMenu(el, [{ icon: 'pencil', label: '编辑…', run: () => newAutomationDialog(AUTOMATIONS.find(x => x.id === el.dataset.id).desc) }, { icon: 'history', label: '运行历史' }, { icon: 'copy', label: '复制' }, { sep: true }, { icon: 'trash-2', label: '删除', danger: true, run: () => toast('原型中不会真的删除', 'warn') }], { align: 'right', width: 200 }),
  inboxOpen: el => { const i = INBOX.find(x => x.id === el.dataset.id); i.unread = false; if (i.thread) openThread(i.thread); else { renderAutomations(); renderSidebar(); } },
  naKind: el => { $$('#naKind button').forEach(b => b.classList.toggle('active', b === el)); $('#naPrompt').hidden = el.dataset.k !== 'prompt'; $('#naWf').hidden = el.dataset.k !== 'wf'; },
  pickSeg: el => { el.parentElement.querySelectorAll('button').forEach(b => b.classList.toggle('active', b === el)); },
  runWfFromNew: el => { S.wf.id = el.dataset.id; S.wf.fitted = false; setView('workflows'); setTimeout(wfRun, 400); },
  extTab: el => { S.extTab = el.dataset.tab; renderExtensions(); },
  extSel: el => { S.extSel = el.dataset.id; $('#extBody').innerHTML = extVscode(); icons(); },
  extInstall: el => { const e = EXTENSIONS.find(x => x.id === el.dataset.id); e.installing = true; S.extSel = e.id; $('#extBody').innerHTML = extVscode(); icons(); setTimeout(() => { e.installing = false; e.installed = true; if (S.view === 'extensions' && S.extTab === 'vscode') { $('#extBody').innerHTML = extVscode(); icons(); } toast(`已安装 <b>${esc(e.name)}</b> · 无需重启`, 'ok', 'download'); }, 1100); },
  extUninstall: el => { const e = EXTENSIONS.find(x => x.id === el.dataset.id); e.installed = false; $('#extBody').innerHTML = extVscode(); icons(); toast(`已卸载 ${esc(e.name)}`, 'info'); },
  wfPick: el => openMenu(el, [{ header: '工作流' }, ...WORKFLOWS.map(w => ({ icon: 'workflow', label: esc(w.name), text: w.name, hint: `${w.nodes.filter(n => n.type === 'agent').length} 个 Agent 节点`, checked: w.id === S.wf.id, run: () => { Object.assign(S.wf, { id: w.id, sel: null, status: {}, edgeState: {}, logs: [], fitted: false, running: false }); renderWorkflows(); } })), { sep: true }, { icon: 'plus', label: '新建空白工作流', run: () => newWorkflow() }, { icon: 'layout-template', label: '从模板创建…', run: () => toast('模板：Bug 修复 / 需求实现 / 依赖升级 / 告警诊断（原型）') }, { icon: 'file-up', label: '导入 YAML…', run: () => toast('导入 .omni/workflows/*.yaml（原型）') }], { width: 320 }),
  wfZoom: el => { const r = $('#wfCanvas').getBoundingClientRect(); zoomAt(r.left + r.width / 2, r.top + r.height / 2, +el.dataset.d > 0 ? 1.15 : 1 / 1.15); },
  wfFit: () => wfFit(),
  wfRun: () => wfRun(),
  wfLogToggle: () => { S.wf.logOpen = !S.wf.logOpen; renderWfLog(); },
  wfApprove: () => { const r = S.wf.approve; S.wf.approve = null; r?.(); },
  wfReject: () => { const r = S.wf.approve; S.wf.running = false; S.wf.approve = null; r?.(); Object.keys(S.wf.status).forEach(k => { if (S.wf.status[k] === 'wait') S.wf.status[k] = 'fail'; }); wfLog('✗ 已驳回，运行终止', 'err'); refreshWfRun(); },
  wfDelNode: () => deleteSelectedNode(),
  palAdd: el => { const cv = $('#wfCanvas').getBoundingClientRect(); const [x, y] = toCanvas(cv.left + cv.width / 2, cv.top + cv.height / 3); addNode(el.dataset.type, el.dataset.title, x - NODE_W / 2 + (Math.random() * 60 - 30), y); },
  nodeEffort: el => { const n = wfNode(S.wf.sel); n.effort = el.dataset.v; renderInspector(); renderNodes(); requestAnimationFrame(drawEdges); },
  nodeTool: el => { const n = wfNode(S.wf.sel); n.tools ||= []; const t = el.dataset.v; n.tools = n.tools.includes(t) ? n.tools.filter(x => x !== t) : [...n.tools, t]; el.classList.toggle('on'); renderNodes(); requestAnimationFrame(drawEdges); },
});
Object.assign(CHG, {
  toggleAuto: el => { const a = AUTOMATIONS.find(x => x.id === el.dataset.id); a.on = el.checked; el.closest('.auto-card').classList.toggle('off', !a.on); toast(`${a.on ? '已启用' : '已暂停'}「${esc(a.name)}」`, a.on ? 'ok' : 'info', 'calendar-clock'); },
  nodeModel: el => { const n = wfNode(S.wf.sel); [n.provider, n.model] = el.value.split('|'); renderNodes(); requestAnimationFrame(drawEdges); toast(`「${esc(n.title)}」改用 ${esc(prov(n.provider).name)} · ${esc(modelLabel(n.provider, n.model))}`, 'ok', 'cpu'); },
});
Object.assign(INPUTS, {
  nodeTitle: el => { const n = wfNode(S.wf.sel); n.title = el.value; const t = $(`.wf-node[data-node="${n.id}"] .wn-title`); if (t) t.textContent = el.value; },
  nodePrompt: el => { wfNode(S.wf.sel).prompt = el.value; },
  wfName: el => { curWf().name = el.value; const b = $('.wf-picker b'); if (b) b.textContent = el.value; },
});
document.addEventListener('input', e => { if (e.target.id === 'extSearch') { S.extQ = e.target.value; $('#extBody').innerHTML = extVscode(); icons(); } });
window.addEventListener('resize', () => { if (S.view === 'workflows') drawEdges(); });
