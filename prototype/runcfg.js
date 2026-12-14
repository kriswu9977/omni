/* ================= 运行 / 调试配置 =================
 * 对话框布局参照 GoLand / IntelliJ IDEA 的「运行/调试配置」：
 *   左侧按类型分组的配置树 + 工具栏；右侧「名称 / 运行于」+「配置 / 日志 / Agent」标签页 +「执行前」。
 * 数据：每个项目一组配置（RCFG[pid]），持久化到 localStorage 'omni.runcfg.v1'。
 * 真实产品中共享配置写入 .omni/runConfigurations/*.json，机密环境变量写入系统钥匙串。
 * 对话框编辑的是草稿 S.rc.list，点「应用 / 确定」才写回。
 */
const RUN_TYPES = {
  gobuild: { label: 'Go 构建', icon: 'hammer', debug: true },
  gotest: { label: 'Go 测试', icon: 'flask-conical', debug: true },
  remote: { label: 'Go 远程', icon: 'bug-play', debug: true, debugOnly: true },
  compose: { label: 'Docker Compose', icon: 'container' },
  npm: { label: 'npm', icon: 'package' },
  shell: { label: 'Shell 脚本', icon: 'square-terminal' },
  java: { label: 'Java 应用', icon: 'coffee', debug: true, lang: 'java' },
  junit: { label: 'JUnit', icon: 'flask-conical', debug: true, lang: 'java' },
  gradle: { label: 'Gradle', icon: 'blocks', debug: true, lang: 'java' },
  python: { label: 'Python', icon: 'file-code', debug: true, lang: 'python' },
  pytest: { label: 'pytest', icon: 'flask-conical', debug: true, lang: 'python' },
  node: { label: 'Node.js', icon: 'hexagon', debug: true, lang: 'ts' },
  vitest: { label: 'Vitest / Jest', icon: 'flask-conical', debug: true, lang: 'ts' },
  http: { label: 'HTTP 请求', icon: 'globe' },
  compound: { label: '复合', icon: 'layers' },
};
const RC_DEFAULT_F = {
  gobuild: { scope: 'pkg', pkg: './cmd/app', runAfter: true, out: '', remoteBuild: false, wd: '', progArgs: '', sudo: false, goArgs: '', tags: true, module: '' },
  gotest: { framework: 'gotest', scope: 'pkg', pkg: './...', pattern: '', wd: '', goArgs: '', tags: true, progArgs: '', module: '' },
  remote: { host: 'localhost', port: '2345', onDisc: 'ask' },
  compose: { server: 'local', file: 'docker-compose.yml', services: '', action: 'up', project: '', args: '' },
  npm: { pkg: 'package.json', cmd: 'run', script: 'dev', args: '', node: 'project', nodeOpts: '', pm: 'pnpm' },
  shell: { mode: 'file', script: '', args: '', wd: '', interp: '/bin/bash', interpOpts: '', inTerm: true },
  java: { jre: 'project', module: 'main', mainClass: '', vmOpts: '', progArgs: '', profile: '', wd: '', build: 'gradle' },
  junit: { kind: 'class', pkg: '', cls: '', method: '', vmOpts: '-ea', jre: 'project', fork: 'none' },
  gradle: { project: '.', tasks: 'build', args: '', jre: 'project' },
  python: { mode: 'script', target: '', params: '', interp: 'project', interpOpts: '', wd: '', unbuffered: true },
  pytest: { target: 'tests/', keyword: '', args: '-q', interp: 'project', wd: '' },
  node: { node: 'project', nodeOpts: '', file: '', args: '', wd: '' },
  vitest: { runner: 'vitest', cfg: 'vite.config.ts', scope: 'file', file: '', name: '', args: '--run', node: 'project' },
  http: { env: 'dev', file: 'api/orders.http', mode: 'one', req: '部分退款' },
  compound: { items: [] },
};
const PKG_LABEL = f => ({ dir: '目录', file: '文件' }[f.scope] || '包路径');
const MODULE_OPTS = () => [['', PROJECTS.find(x => x.id === S.rc.pid).name]];
const JDK_OPTS = [['project', '项目 SDK（Temurin 21.0.5）'], ['corretto17', 'Corretto 17.0.13']];
const PY_OPTS = [['project', '项目解释器（.venv · Python 3.12.7）'], ['system', 'Python 3.11.9（/usr/bin/python3）']];
const NODE_OPTS = [['project', '项目 node（22.11.0）'], ['nvm20', '~/.nvm/versions/node/v20.18.0/bin/node']];
const jdkBin = v => v === 'corretto17' ? '~/Library/Java/corretto-17/bin/java' : '~/.sdkman/candidates/java/21.0.5-tem/bin/java';
const pyBin = v => v === 'system' ? '/usr/bin/python3' : '.venv/bin/python';
const nodeBin = v => v === 'nvm20' ? '~/.nvm/versions/node/v20.18.0/bin/node' : 'node';
const junitSel = f => f.kind === 'pkg' ? `${f.pkg}.*` : f.kind === 'method' ? `${f.cls}.${f.method}` : f.cls;
// kind: text（默认）/ select / radio / chk / env / cfgs；browse = 文件夹按钮，expand = 展开为多行
const RC_FIELDS = {
  gobuild: [
    { k: 'scope', label: '运行种类', kind: 'select', opts: [['file', '文件'], ['pkg', '包'], ['dir', '目录']] },
    { k: 'pkg', label: PKG_LABEL, mono: true, browse: true },
    { k: 'runAfter', kind: 'chk', text: '构建后运行' },
    { k: 'out', label: '输出目录', mono: true, browse: true, ph: '默认：临时目录' },
    { k: 'remoteBuild', kind: 'chk', text: '在远程目标上构建' },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
    { k: 'progArgs', label: '程序实参', mono: true, expand: true },
    { k: 'sudo', kind: 'chk', text: '使用 sudo 运行' },
    { k: 'goArgs', label: 'Go 工具实参', mono: true, expand: true },
    { k: 'tags', kind: 'chk', text: '使用所有自定义构建标记' },
    { k: 'module', label: '模块', kind: 'select', opts: MODULE_OPTS },
  ],
  gotest: [
    { k: 'framework', label: '测试框架', kind: 'select', opts: [['gotest', 'gotest'], ['gocheck', 'gocheck'], ['gobench', 'gobench']] },
    { k: 'scope', label: '测试种类', kind: 'select', opts: [['dir', '目录'], ['pkg', '包'], ['file', '文件']] },
    { k: 'pkg', label: PKG_LABEL, mono: true, browse: true },
    { k: 'pattern', label: '模式', mono: true, ph: '^TestCalcRefund$' },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
    { k: 'goArgs', label: 'Go 工具实参', mono: true, expand: true },
    { k: 'tags', kind: 'chk', text: '使用所有自定义构建标记' },
    { k: 'progArgs', label: '程序实参', mono: true, expand: true },
    { k: 'module', label: '模块', kind: 'select', opts: MODULE_OPTS },
  ],
  remote: [
    { k: 'host', label: '主机', mono: true },
    { k: 'port', label: '端口', mono: true },
    { k: 'onDisc', label: '断开连接时', kind: 'radio', opts: [['stop', '停止远程 Delve 进程'], ['leave', '保持运行'], ['ask', '询问']] },
  ],
  compose: [
    { k: 'server', label: '服务器', kind: 'select', opts: [['local', 'Docker（本机）'], ['staging', 'Docker（staging-api · SSH）']] },
    { k: 'file', label: 'Compose 文件', mono: true, browse: true },
    { k: 'services', label: '服务', mono: true, ph: '全部服务' },
    { k: 'action', label: '命令', kind: 'select', opts: [['up', 'up'], ['run', 'run'], ['build', 'build']] },
    { k: 'project', label: '项目名称', mono: true, ph: '默认：目录名' },
    { k: 'args', label: '命令选项', mono: true, expand: true },
  ],
  npm: [
    { k: 'pkg', label: 'package.json', mono: true, browse: true },
    { k: 'cmd', label: '命令', kind: 'select', opts: [['run', 'run'], ['start', 'start'], ['test', 'test'], ['install', 'install']] },
    { k: 'script', label: '脚本', kind: 'select', opts: [['dev', 'dev'], ['build', 'build'], ['storybook', 'storybook'], ['test', 'test'], ['lint', 'lint'], ['preview', 'preview']], show: f => f.cmd === 'run' },
    { k: 'args', label: '实参', mono: true, expand: true },
    { k: 'node', label: 'Node 解释器', kind: 'select', opts: [['project', '项目 node（/usr/local/bin/node · 22.11.0）'], ['nvm', '~/.nvm/versions/node/v20.18.0/bin/node']] },
    { k: 'nodeOpts', label: 'Node 选项', mono: true },
    { k: 'pm', label: '软件包管理器', kind: 'select', opts: [['npm', 'npm'], ['pnpm', 'pnpm'], ['yarn', 'yarn']] },
    { kind: 'env' },
  ],
  shell: [
    { k: 'mode', label: '执行', kind: 'radio', opts: [['file', '脚本文件'], ['text', '脚本文本']] },
    { k: 'script', label: f => f.mode === 'text' ? '脚本文本' : '脚本路径', mono: true, browse: f => f.mode !== 'text', ph: './deploy.sh' },
    { k: 'args', label: '脚本选项', mono: true, show: f => f.mode !== 'text' },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
    { k: 'interp', label: '解释器路径', mono: true, browse: true },
    { k: 'interpOpts', label: '解释器选项', mono: true },
    { k: 'inTerm', kind: 'chk', text: '在终端中执行' },
  ],
  java: [
    { k: 'jre', label: 'JDK / JRE', kind: 'select', opts: JDK_OPTS },
    { k: 'module', label: '模块 classpath', kind: 'select', opts: [['main', 'loyalty-service.main'], ['test', 'loyalty-service.test']] },
    { k: 'mainClass', label: '主类', mono: true, browse: true, ph: 'com.acme.App' },
    { k: 'vmOpts', label: 'VM 选项', mono: true, expand: true, ph: '-Xmx512m' },
    { k: 'progArgs', label: '程序实参', mono: true, expand: true },
    { k: 'profile', label: 'Spring 活动配置文件', mono: true, ph: 'dev' },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
    { k: 'build', label: '构建', kind: 'radio', opts: [['gradle', '委托给 Gradle'], ['omni', 'Omni 内置增量构建']] },
  ],
  junit: [
    { k: 'kind', label: '测试种类', kind: 'select', opts: [['pkg', '包中的所有测试'], ['class', '类'], ['method', '方法']] },
    { k: 'pkg', label: '包', mono: true, show: f => f.kind === 'pkg', ph: 'com.acme.loyalty' },
    { k: 'cls', label: '类', mono: true, browse: true, show: f => f.kind !== 'pkg' },
    { k: 'method', label: '方法', mono: true, show: f => f.kind === 'method' },
    { k: 'vmOpts', label: 'VM 选项', mono: true, expand: true },
    { k: 'jre', label: 'JDK / JRE', kind: 'select', opts: JDK_OPTS },
    { kind: 'env' },
    { k: 'fork', label: '分叉模式', kind: 'select', opts: [['none', '无'], ['class', '每个类'], ['method', '每个方法']] },
  ],
  gradle: [
    { k: 'project', label: 'Gradle 项目', mono: true, browse: true },
    { k: 'tasks', label: '运行', mono: true, ph: 'bootRun' },
    { k: 'args', label: '实参', mono: true, expand: true, ph: '--info' },
    { k: 'jre', label: 'Gradle JVM', kind: 'select', opts: JDK_OPTS },
    { kind: 'env' },
  ],
  python: [
    { k: 'mode', label: '运行', kind: 'radio', opts: [['script', '脚本路径'], ['module', '模块名称']] },
    { k: 'target', label: f => f.mode === 'module' ? '模块名称' : '脚本路径', mono: true, browse: f => f.mode !== 'module' },
    { k: 'params', label: '形参', mono: true, expand: true },
    { k: 'interp', label: 'Python 解释器', kind: 'select', opts: PY_OPTS },
    { k: 'interpOpts', label: '解释器选项', mono: true },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
    { k: 'unbuffered', kind: 'chk', text: '不缓冲输出（PYTHONUNBUFFERED=1）' },
  ],
  pytest: [
    { k: 'target', label: '目标', mono: true, browse: true, ph: 'tests/ 或 tests/test_x.py::test_y' },
    { k: 'keyword', label: '关键字（-k）', mono: true },
    { k: 'args', label: '附加实参', mono: true, expand: true },
    { k: 'interp', label: 'Python 解释器', kind: 'select', opts: PY_OPTS },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
  ],
  node: [
    { k: 'node', label: 'Node 解释器', kind: 'select', opts: NODE_OPTS },
    { k: 'nodeOpts', label: 'Node 参数', mono: true },
    { k: 'file', label: 'JavaScript 文件', mono: true, browse: true },
    { k: 'args', label: '应用程序参数', mono: true, expand: true },
    { k: 'wd', label: '工作目录', mono: true, browse: true },
    { kind: 'env' },
  ],
  vitest: [
    { k: 'runner', label: '测试运行器', kind: 'select', opts: [['vitest', 'Vitest 2.1'], ['jest', 'Jest 29']] },
    { k: 'cfg', label: '配置文件', mono: true, browse: true },
    { k: 'scope', label: '测试', kind: 'radio', opts: [['all', '所有测试'], ['file', '测试文件'], ['name', '套件 / 测试']] },
    { k: 'file', label: '测试文件', mono: true, browse: true, show: f => f.scope !== 'all' },
    { k: 'name', label: '测试名称', mono: true, show: f => f.scope === 'name' },
    { k: 'args', label: '运行器选项', mono: true, expand: true },
    { k: 'node', label: 'Node 解释器', kind: 'select', opts: NODE_OPTS },
    { kind: 'env' },
  ],
  http: [
    { k: 'env', label: '环境', kind: 'select', opts: () => HTTP.envs.map(e => [e.id, `${e.name}（${e.prefix}）`]) },
    { k: 'file', label: '文件', mono: true, browse: true },
    { k: 'mode', label: '运行', kind: 'radio', opts: [['one', '单个请求'], ['all', '文件中的所有请求']] },
    { k: 'req', label: '请求', kind: 'select', opts: c => httpParse(FILES[c?.f?.file] ?? undefined).reqs.map(r => [r.name, '### ' + r.name]), show: f => f.mode === 'one' },
  ],
  compound: [{ kind: 'cfgs' }],
};
const RC_CONTAINERS = ['order-service-dev', 'golang:1.23（临时容器）'];
const RC_BEFORE = {
  build: ['hammer', () => '构建'],
  make: ['file-code', a => `运行 Makefile 目标 '${a}'`],
  gotool: ['square-terminal', a => `运行 Go 工具 '${a}'`],
  cfg: ['play', a => `运行另一个配置 '${a}'`],
  compose: ['container', a => `启动 Docker 容器：${a}`],
  agent: ['sparkles', a => `Agent 检查：${a}`],
};
const RC_BROWSE = {
  pkg: ['./...', './internal/refund/', './internal/order/', './cmd/order-service', './cmd/gateway'],
  wd: ['', 'internal/refund', 'deploy'],
  out: ['', 'bin', 'dist'],
  file: ['deploy/docker-compose.test.yml', 'docker-compose.yml', 'api/orders.http', 'scripts/release.js', 'src/features/refund/calc.test.ts'],
  mainClass: ['com.acme.loyalty.LoyaltyApplication'],
  cls: ['com.acme.loyalty.points.PointsServiceTest'],
  target: ['tests/', 'tests/test_velocity.py', 'app/main.py', 'scripts/rotate_certs.py'],
  cfg: ['vite.config.ts', 'vitest.config.ts', 'jest.config.ts'],
  project: ['.'],
  script: ['./deploy.sh', 'scripts/reconcile.sh', 'scripts/seed.sh'],
  interp: ['/bin/bash', '/bin/zsh', '/bin/sh'],
};

const rcId = () => 'rc' + Math.random().toString(36).slice(2, 9);
function rcDefaults(type) {
  return { id: rcId(), name: '未命名', type, temp: false, shared: true, parallel: false, target: 'local', host: 's1', container: RC_CONTAINERS[0],
    f: structuredClone(RC_DEFAULT_F[type]), env: [], envSys: true, before: [],
    logs: { save: false, path: '', stdout: true, stderr: true, files: [] }, launch: { show: false, activate: true, focus: false },
    agent: { allow: true, approve: type === 'remote' ? 'always' : 'never', analyze: true, snapshot: true } };
}
function rcMake(spec) {
  const c = rcDefaults(spec.type);
  const { f, agent, env, before, logs, launch, ...rest } = spec;
  Object.assign(c, rest);
  c.f = { ...c.f, ...(f || {}) }; c.agent = { ...c.agent, ...(agent || {}) };
  c.logs = { ...c.logs, ...structuredClone(logs || {}) }; c.launch = { ...c.launch, ...(launch || {}) };
  c.env = structuredClone(env || []); c.before = structuredClone(before || []);
  return c;
}
const RC_SEED = {
  'order-service': [
    { name: 'order-service (go build)', type: 'gobuild', f: { pkg: './cmd/order-service', out: 'bin', goArgs: '-tags=dev', progArgs: '--config=configs/dev.yaml' },
      env: [['APP_ENV', 'dev', false], ['PORT', '8080', false], ['DB_DSN', '', true]], before: [['gotool', 'go generate ./...']], logs: { files: [['order-service.log', 'logs/order-service.log', true, false]] }, agent: { approve: 'remote', analyze: false } },
    { name: 'refund 单测', type: 'gotest', target: 'worktree', f: { pkg: './internal/refund/', pattern: '^TestCalcRefund', goArgs: '-race -count=1' },
      env: [['TZ', 'Asia/Shanghai', false], ['DB_DSN', '', true]], before: [['make', 'generate']] },
    { name: 'TestCalcRefund_Partial', type: 'gotest', temp: true, shared: false, target: 'worktree', f: { pkg: './internal/refund/', pattern: '^TestCalcRefund_Partial$', goArgs: '-race -count=1' },
      env: [['TZ', 'Asia/Shanghai', false]] },
    { name: '集成测试 (docker compose)', type: 'compose', f: { file: 'deploy/docker-compose.test.yml', action: 'up', project: 'order-test', services: 'order-service, postgres, redis', args: '--build --abort-on-container-exit --exit-code-from order-service' },
      before: [['build', '']], agent: { analyze: true } },
    { name: '部分退款 (orders.http)', type: 'http', f: { file: 'api/orders.http', req: '部分退款', env: 'dev' }, before: [['cfg', 'order-service (go build)']] },
  ],
  'payment-gateway': [
    { name: 'payment-gateway', type: 'gobuild', f: { pkg: './cmd/gateway', progArgs: '--config=config/local.yaml' }, env: [['PG_SANDBOX', 'true', false], ['STRIPE_KEY', '', true]] },
    { name: '对账脚本', type: 'shell', target: 'ssh', host: 's1', f: { mode: 'file', script: 'scripts/reconcile.sh', args: '--date=2026-12-06 --dry-run' }, agent: { approve: 'always' } },
  ],
  'loyalty-service': [
    { name: 'LoyaltyApplication', type: 'java', f: { mainClass: 'com.acme.loyalty.LoyaltyApplication', profile: 'dev', vmOpts: '-Xmx512m' }, env: [['DB_PASSWORD', '', true]] },
    { name: 'PointsServiceTest', type: 'junit', f: { kind: 'class', cls: 'com.acme.loyalty.points.PointsServiceTest' } },
    { name: 'bootRun', type: 'gradle', f: { tasks: 'bootRun', args: '--args=--spring.profiles.active=dev' }, env: [['DB_PASSWORD', '', true]] },
  ],
  'risk-engine': [
    { name: 'uvicorn app.main', type: 'python', f: { mode: 'module', target: 'uvicorn', params: 'app.main:app --reload --port 8000' }, env: [['REDIS_URL', 'redis://localhost:6379/0', false]] },
    { name: 'pytest tests', type: 'pytest', f: { target: 'tests/' } },
  ],
  'admin-web': [
    { name: 'dev (vite)', type: 'npm', f: { pm: 'pnpm', script: 'dev', args: '--port 5173' } },
    { name: 'storybook', type: 'npm', f: { pm: 'pnpm', script: 'storybook', args: '-p 6006' } },
    { name: 'vitest', type: 'npm', f: { pm: 'pnpm', script: 'test', args: '--run src/features/refund' } },
    { name: 'calc.test.ts', type: 'vitest', f: { scope: 'file', file: 'src/features/refund/calc.test.ts' } },
    { name: 'release.js', type: 'node', f: { file: 'scripts/release.js', args: '--dry-run' } },
  ],
  'infra-scripts': [
    { name: 'deploy.sh', type: 'shell', target: 'ssh', host: 's1', f: { mode: 'file', script: './deploy.sh', args: 'staging --dry-run' }, agent: { approve: 'always' } },
    { name: 'rotate_certs.py', type: 'python', f: { mode: 'script', target: 'scripts/rotate_certs.py', params: '--days 14 --dry-run', interp: 'system' } },
  ],
};
// 「让 Agent 根据项目生成配置」的模拟结果
const RC_GEN = {
  'order-service': [
    { name: 'make lint', type: 'shell', f: { mode: 'text', script: 'make lint' } },
    { name: '远程调试 staging-api', type: 'remote', shared: false, f: { host: '10.2.0.8', port: '2345' }, agent: { approve: 'always' } },
  ],
  'payment-gateway': [{ name: 'go test ./...', type: 'gotest', f: { scope: 'dir', pkg: './...', goArgs: '-race' } }],
  'admin-web': [{ name: 'lint', type: 'npm', f: { pm: 'pnpm', script: 'lint' } }, { name: 'build', type: 'npm', f: { pm: 'pnpm', script: 'build' } }],
  'infra-scripts': [{ name: 'shellcheck', type: 'shell', f: { mode: 'text', script: 'shellcheck *.sh' } }],
  'loyalty-service': [{ name: 'gradle test', type: 'gradle', f: { tasks: 'test' } }, { name: 'spotlessApply', type: 'gradle', f: { tasks: 'spotlessApply' } }],
  'risk-engine': [{ name: 'ruff check', type: 'shell', f: { mode: 'text', script: 'ruff check .' } }, { name: 'pytest --cov', type: 'pytest', f: { target: 'tests/', args: '-q --cov=app' } }],
};

/* ---------- 存储 ---------- */
const RC_KEY = 'omni.runcfg.v1';
let RCFG = {}, RCSEL = {};
function rcNormalize(c) {
  const d = rcDefaults(c.type);
  const out = { ...d, ...c, f: { ...d.f, ...(c.f || {}) }, agent: { ...d.agent, ...(c.agent || {}) },
    logs: { ...d.logs, ...(c.logs || {}) }, launch: { ...d.launch, ...(c.launch || {}) },
    env: Array.isArray(c.env) ? c.env.filter(Array.isArray) : [], before: Array.isArray(c.before) ? c.before.filter(b => Array.isArray(b) && RC_BEFORE[b[0]]) : [] };
  if (!Array.isArray(out.logs.files)) out.logs.files = [];
  if (out.f.scope === 'func') out.f.scope = 'pkg';
  return out;
}
function rcLoad() {
  RCFG = {}; RCSEL = {};
  PROJECTS.forEach(p => { RCFG[p.id] = (RC_SEED[p.id] || []).map(rcMake); });
  try {
    const d = JSON.parse(localStorage.getItem(RC_KEY) || 'null');
    if (d && d.v === 1 && d.cfgs) {
      for (const pid in d.cfgs) {
        const l = d.cfgs[pid];
        if (RCFG[pid] && Array.isArray(l) && l.every(c => c && RUN_TYPES[c.type] && typeof c.name === 'string' && c.id)) RCFG[pid] = l.map(rcNormalize);
      }
      if (d.sel && typeof d.sel === 'object') RCSEL = d.sel;
    }
  } catch { /* 损坏的数据直接回退到默认配置 */ }
  syncRunNames();
}
function rcSave() { try { localStorage.setItem(RC_KEY, JSON.stringify({ v: 1, cfgs: RCFG, sel: RCSEL })); } catch { } }
function syncRunNames() { PROJECTS.forEach(p => { p.run = (RCFG[p.id] || []).map(c => c.name); }); }
const runCfgs = (pid = S.project) => RCFG[pid] || [];
const curRunCfg = () => runCfgs().find(c => c.name === S.runCfg) || null;
function selectRunCfg(name) {
  S.runCfg = name; RCSEL[S.project] = name; rcSave(); renderTitlebar();
}
const cfgIcon = c => c ? RUN_TYPES[c.type].icon : 'settings-2';
const rcPath = c => `.omni/runConfigurations/${(c.name || '未命名').replace(/[\s/\\:()（）]+/g, '_').replace(/^_+|_+$/g, '')}.json`;
function targetLabel(c) {
  if (c.type === 'http' || c.type === 'compound' || c.type === 'remote') return '本地机器';
  if (c.target === 'worktree') return 'Agent 工作区';
  if (c.target === 'ssh') return 'SSH · ' + (sshHost(c.host)?.name || '未选择主机');
  if (c.target === 'docker') return 'Docker · ' + (c.container || '容器');
  return '本地机器';
}

/* ---------- 命令行 / 校验 ---------- */
function goBin(f) {
  const name = (f.pkg || 'app').replace(/\/$/, '').split('/').pop().replace(/\.go$/, '') || 'app';
  return f.out ? `${f.out.replace(/\/$/, '')}/${name}` : `$TMPDIR/omni/___go_build_${name.replace(/-/g, '_')}`;
}
function cfgCommand(c, list) {
  const f = c.f, j = (...a) => a.filter(Boolean).join(' ').replace(/\s+/g, ' ').trim();
  switch (c.type) {
    case 'gotest': return j('go test', f.goArgs, '-v', f.pattern && `-run '${f.pattern}'`, f.pkg, f.progArgs && `-args ${f.progArgs}`);
    case 'gobuild': return j('go build', f.goArgs, `-o ${goBin(f)}`, f.pkg) + (f.runAfter ? ` && ${j(f.sudo && 'sudo', goBin(f), f.progArgs)}` : '');
    case 'compose': return j(f.server === 'staging' && 'DOCKER_HOST=ssh://ubuntu@10.2.0.8', 'docker compose', `-f ${f.file}`, f.project && `-p ${f.project}`, f.action, f.args, (f.services || '').replace(/[,，]\s*/g, ' '));
    case 'npm': return j(f.nodeOpts && `NODE_OPTIONS="${f.nodeOpts}"`, f.pm, f.cmd, f.cmd === 'run' && f.script, f.args && (f.pm === 'npm' && f.cmd === 'run' ? '-- ' + f.args : f.args));
    case 'shell': return f.mode === 'text' ? j(f.interp || '/bin/bash', f.interpOpts, '-c', `'${f.script}'`) : j(f.interp || '/bin/bash', f.interpOpts, f.script, f.args);
    case 'http': { const e = httpEnv(f.env); return `HTTP 客户端 · ${f.file} › ${f.mode === 'all' ? '全部请求' : f.req} · 环境 ${e.name}（前缀 ${e.prefix}）`; }
    case 'java': return (f.build === 'gradle' ? './gradlew classes && ' : '') + j(jdkBin(f.jre), f.vmOpts, f.profile && `-Dspring.profiles.active=${f.profile}`, `-classpath build/classes/java/${f.module}:build/resources/${f.module}:…`, f.mainClass, f.progArgs);
    case 'junit': return j('./gradlew', 'test', `--tests '${junitSel(f)}'`, f.vmOpts && `-Dtest.jvmargs="${f.vmOpts}"`);
    case 'gradle': return j('./gradlew', f.project && f.project !== '.' && `-p ${f.project}`, f.tasks, f.args);
    case 'python': return j(pyBin(f.interp), f.interpOpts, f.unbuffered && '-u', f.mode === 'module' ? `-m ${f.target}` : f.target, f.params);
    case 'pytest': return j(pyBin(f.interp), '-m pytest', f.target, f.keyword && `-k '${f.keyword}'`, f.args);
    case 'node': return j(nodeBin(f.node), f.nodeOpts, f.file, f.args);
    case 'vitest': return f.runner === 'jest' ? j('pnpm jest', f.scope !== 'all' && f.file, f.scope === 'name' && `-t '${f.name}'`, f.args.replace('--run', '')) : j('pnpm vitest', f.args, f.scope !== 'all' && f.file, f.scope === 'name' && `-t '${f.name}'`);
    case 'remote': return `dlv connect ${f.host}:${f.port}`;
    case 'compound': {
      const names = (f.items || []).map(id => (list || S.rc?.list || runCfgs()).find(x => x.id === id)?.name).filter(Boolean);
      return names.length ? '同时启动：' + names.join('、') : '（未添加配置）';
    }
  }
  return '';
}
function cfgProblem(c, list) {
  if (!c.name.trim()) return '名称不能为空';
  if (list && list.some(x => x !== c && x.name.trim() === c.name.trim())) return `已存在名为「${c.name.trim()}」的配置`;
  const f = c.f;
  if ((c.type === 'gotest' || c.type === 'gobuild') && !f.pkg.trim()) return `未指定${PKG_LABEL(f)}`;
  if (c.type === 'compose' && !f.file.trim()) return '未指定 Compose 文件';
  if (c.type === 'shell' && !f.script.trim()) return f.mode === 'text' ? '脚本文本为空' : '未指定脚本路径';
  if (c.type === 'java' && !f.mainClass.trim()) return '未指定主类';
  if (c.type === 'junit' && (f.kind === 'pkg' ? !f.pkg.trim() : !f.cls.trim())) return f.kind === 'pkg' ? '未指定包' : '未指定测试类';
  if (c.type === 'junit' && f.kind === 'method' && !f.method.trim()) return '未指定测试方法';
  if (c.type === 'gradle' && !f.tasks.trim()) return '未指定要运行的 Gradle 任务';
  if ((c.type === 'python' || c.type === 'pytest') && !f.target.trim()) return c.type === 'pytest' ? '未指定测试目标' : f.mode === 'module' ? '未指定模块名称' : '未指定脚本路径';
  if (c.type === 'node' && !f.file.trim()) return '未指定 JavaScript 文件';
  if (c.type === 'vitest' && f.scope !== 'all' && !f.file.trim()) return '未指定测试文件';
  if (c.type === 'http' && !f.file.trim()) return '未指定 .http 文件';
  if (c.type === 'remote' && (!f.host.trim() || !/^\d+$/.test(f.port.trim()))) return '主机或端口无效';
  if (c.type === 'compound' && !(f.items || []).length) return '复合配置中没有要运行的配置';
  if (c.env.some(([k]) => k && !/^[A-Za-z_][A-Za-z0-9_]*$/.test(k))) return '环境变量名只能包含字母、数字和下划线，且不能以数字开头';
  return null;
}

/* ---------- 对话框 ---------- */
const rcSel = () => S.rc?.list.find(c => c.id === S.rc.sel) || null;
const jbTb = (icon, act, tip, on = true, extra = '') => `<button class="jb-tbtn" data-act="${act}" ${extra} data-tip="${tip}" ${on ? '' : 'disabled'}>${ic(icon)}</button>`;
function openRunConfigs(selId) {
  closeMenu();
  const p = curProject(), list = runCfgs(p.id).map(c => structuredClone(c));
  const cur = list.find(c => c.id === selId) || list.find(c => c.name === S.runCfg) || list[0];
  S.rc = { pid: p.id, list, sel: cur?.id || null, dirty: false, tab: 'cfg', collapsed: new Set(), bsel: -1, csel: -1, beforeOpen: true };
  openOverlay('runcfg'); renderRunCfg();
}
function renderRunCfg(focusName) {
  const R = S.rc; if (!R) return;
  const ov = $('#runcfgOverlay'), sc = ov.querySelector('.rcd-scroll')?.scrollTop || 0, tsc = ov.querySelector('.jb-tree')?.scrollTop || 0;
  const c = rcSel(), p = PROJECTS.find(x => x.id === R.pid), T = c && RUN_TYPES[c.type], prob = c && cfgProblem(c, R.list);
  const same = c ? R.list.filter(x => x.type === c.type) : [], ti = same.indexOf(c);
  ov.innerHTML = `<div class="rcd" role="dialog" aria-label="运行/调试配置">
    <div class="rcd-head"><span class="chip sm">${projTile(p, 'xs')}${esc(p.name)}</span><h3>运行/调试配置</h3><span class="sp"></span><button class="icon-btn" data-act="rcClose" data-tip="关闭  Esc">${ic('x')}</button></div>
    <div class="rcd-body">
      <aside class="rcd-side">
        <div class="jb-toolbar">
          ${jbTb('plus', 'rcAdd', '添加新配置')}${jbTb('minus', 'rcDel', '移除配置', !!c)}${jbTb('copy', 'rcCopy', '复制配置', !!c)}${jbTb('save', 'rcSaveTemp', '保存配置', !!c?.temp)}
          <span class="jb-tsep"></span>${jbTb('arrow-up', 'rcMove', '上移', ti > 0, 'data-d="-1"')}${jbTb('arrow-down', 'rcMove', '下移', ti >= 0 && ti < same.length - 1, 'data-d="1"')}
          <span class="jb-tsep"></span>${jbTb('folder-plus', 'rcFolder', '新建文件夹')}${jbTb('arrow-down-a-z', 'rcSort', '按字母顺序排序', R.list.length > 1)}
        </div>
        <div class="jb-tree">${rcListHTML()}</div>
        <div class="rcd-side-foot"><button class="jb-link" data-act="rcTemplates">编辑配置模板…</button></div>
      </aside>
      <section class="rcd-right">
        ${c ? `<div class="rcd-scroll">${rcFormHTML(c)}</div><div class="jb-err" id="rcProblem" ${prob ? '' : 'hidden'}>${ic('circle-x')}<span>错误：${esc(prob || '')}</span></div>` : rcBlankHTML()}
      </section>
    </div>
    <div class="rcd-foot">
      <button class="jb-help" data-act="rcHelp" data-tip="帮助">${ic('circle-help')}</button>
      <button class="jb-link rc-gen" data-act="rcAgentGen" ${R.gen ? 'disabled' : ''}>${R.gen ? '<span class="spinner"></span>Agent 正在读取 Makefile、docker-compose、package.json…' : `${ic('sparkles')}让 Agent 根据项目生成配置`}</button>
      <span class="sp"></span>
      ${c ? `<button class="btn" data-act="rcRun" ${T.debugOnly ? 'disabled' : ''}>${ic('play')}运行</button><button class="btn" data-act="rcDebug" ${T.debug ? '' : 'disabled'}>${ic('bug')}调试</button><span class="jb-fsep"></span>` : ''}
      <button class="btn" data-act="rcClose">取消</button>
      <button class="btn" data-act="rcApply" id="rcApply" ${R.dirty ? '' : 'disabled'}>应用</button>
      <button class="btn primary" data-act="rcOk" data-tip="确定  ${fmtKey(S.keymap === 'mac' ? 'Meta+Enter' : 'Ctrl+Enter')}">确定</button>
    </div></div>`;
  icons();
  const m = ov.querySelector('.rcd-scroll'); if (m) m.scrollTop = sc;
  ov.querySelector('.jb-tree').scrollTop = tsc;
  if (focusName) { const n = $('#rcName'); n?.focus(); n?.select(); }
}
function rcListHTML() {
  const R = S.rc;
  if (!R.list.length) return `<div class="jb-empty">没有运行配置</div>`;
  return Object.keys(RUN_TYPES).map(t => [t, R.list.filter(c => c.type === t)]).filter(g => g[1].length).map(([t, cs]) => {
    const open = !R.collapsed.has(t);
    return `<div class="jt-row grp" data-act="rcGrp" data-t="${t}">${ic(open ? 'chevron-down' : 'chevron-right', 'jt-chev')}${ic(RUN_TYPES[t].icon)}<span class="nm">${RUN_TYPES[t].label}</span></div>${open ? cs.map(rcItemHTML).join('') : ''}`;
  }).join('');
}
function rcItemHTML(c) {
  const prob = cfgProblem(c, S.rc.list);
  const tip = prob || (c.temp ? '临时配置' : '');
  return `<div class="jt-row cfg ${c.id === S.rc.sel ? 'sel' : ''} ${c.temp ? 'temp' : ''}" data-act="rcSel" data-id="${c.id}" ${tip ? `data-tip="${esc(tip)}" data-tip-pos="right"` : ''}>${ic(RUN_TYPES[c.type].icon, 'jt-ic')}<span class="nm">${esc(c.name.trim() || '未命名')}</span>${prob ? ic('circle-x', 'rc-err') : ''}${c.by === 'agent' ? ic('sparkles', 'rc-ai') : ''}</div>`;
}
function rcBlankHTML() {
  return `<div class="rc-blank"><span class="muted">点击 <b>+</b> 按钮添加新配置</span><span class="muted">或者</span>
    <div class="row gap"><button class="btn" data-act="rcAdd">${ic('plus')}添加新配置</button><button class="btn" data-act="rcAgentGen">${ic('sparkles')}让 Agent 生成</button></div>
    <button class="jb-link" data-act="rcTemplates">编辑配置模板…</button></div>`;
}
function rcFormHTML(c) {
  const R = S.rc, hasTabs = c.type !== 'compound', tab = hasTabs ? R.tab : 'cfg';
  const tabs = [['cfg', '配置'], ['logs', '日志'], ['agent', `${ic('sparkles')}Agent`]];
  return `${c.by === 'agent' ? `<div class="jb-banner">${ic('sparkles')}由 Agent 根据 Makefile 与项目结构生成，请检查后点「应用」</div>` : ''}
    <div class="jb-form">
      <label class="jb-l" for="rcName">名称：</label>
      <div class="jb-c jb-namerow"><input class="inp jb" id="rcName" data-input="rcName" value="${esc(c.name)}" spellcheck="false" autocomplete="off">
        <label class="chk"><input type="checkbox" data-change="rcFlag" data-k="parallel" ${c.parallel ? 'checked' : ''}>允许多个实例</label>
        <label class="chk"><input type="checkbox" data-change="rcFlag" data-k="shared" ${c.shared ? 'checked' : ''}>存储为项目文件</label><button class="jb-ib" data-act="rcStorePath" data-tip="${esc(c.shared ? rcPath(c) : '仅保存在本机工作区')}" ${c.shared ? '' : 'disabled'}>${ic('settings')}</button></div>
      ${['http', 'compound', 'remote'].includes(c.type) ? '' : rcRunOnHTML(c)}
    </div>
    ${hasTabs ? `<div class="jb-tabs">${tabs.map(([k, l]) => `<button class="${k === tab ? 'active' : ''}" data-act="rcTab" data-tab="${k}">${l}</button>`).join('')}</div>` : '<div class="jb-gap"></div>'}
    <div class="jb-tabbody">${tab === 'logs' ? rcLogsHTML(c) : tab === 'agent' ? rcAgentHTML(c) : rcCfgHTML(c)}</div>
    ${rcBeforeHTML(c)}`;
}
function rcRunOnHTML(c) {
  const val = c.target === 'ssh' ? 'ssh:' + c.host : c.target === 'docker' ? 'docker:' + c.container : c.target;
  const o = (v, l) => `<option value="${esc(v)}" ${v === val ? 'selected' : ''}>${esc(l)}</option>`;
  const h = c.target === 'ssh' ? sshHost(c.host) : null, prod = h && SSH_GROUPS.find(g => g.hosts.includes(h))?.name === '生产';
  return `<label class="jb-l">运行于：</label><div class="jb-c jb-inline"><select class="inp jb" data-change="rcRunOn">${o('local', '本地机器')}${o('worktree', 'Agent 工作区（当前线程的 worktree）')}
      <optgroup label="SSH">${SSH_GROUPS.flatMap(g => g.hosts.map(x => o('ssh:' + x.id, `${x.name}（${g.name} · ${x.addr}）`))).join('')}</optgroup>
      <optgroup label="Docker">${RC_CONTAINERS.map(x => o('docker:' + x, x)).join('')}</optgroup></select><button class="jb-link" data-act="rcTargets">管理目标…</button></div>
    <span></span><div class="jb-hint">${c.target === 'worktree' ? 'Agent 在线程里改代码时，配置在同一个 worktree 中运行：验证的是 Agent 的改动，不影响你的工作区。没有活动线程时回退到本地机器。' : '运行配置可以在本地执行，也可以在目标上执行：例如 Agent 工作区、Docker 容器，或通过 SSH 连接的远程主机。'}</div>
    ${prod ? `<span></span><div class="jb-warn">${ic('triangle-alert')}<span>${esc(h.name)} 属于「生产」分组（${esc(h.policy)}）：运行前总是需要审批，Agent 不能直接调用。</span></div>` : h ? `<span></span><div class="jb-hint">主机策略：${esc(h.policy)}</div>` : ''}`;
}
function rcCfgHTML(c) {
  return `<div class="jb-form">${RC_FIELDS[c.type].map(f => rcFieldHTML(c, f)).join('')}</div>
    ${c.type === 'remote' ? `<div class="jb-note">运行此配置之前，先在远程主机上以 headless 模式启动应用和 Delve：<pre class="mono">dlv debug --headless --listen=:${esc(c.f.port || '2345')} --api-version=2 --accept-multiclient ./cmd/order-service</pre></div>` : ''}
    ${c.type === 'http' && httpEnv(c.f.env)?.prod ? `<div class="jb-warn">${ic('triangle-alert')}<span>prod 环境的非 GET 请求每次都需要确认，Agent 只能发送 GET。</span></div>` : ''}
    ${c.type === 'remote' ? '' : `<div class="jb-cmd"><span>${c.type === 'http' || c.type === 'compound' ? '将要执行' : '命令行'}</span><code class="mono" id="rcCmd">${esc(cfgCommand(c))}</code></div>`}`;
}
function rcFieldHTML(c, f) {
  if (f.show && !f.show(c.f)) return '';
  if (f.kind === 'env') return `<label class="jb-l">环境变量：</label><div class="jb-c"><div class="jb-in has-ib"><input class="inp jb mono jb-ro" readonly value="${esc(rcEnvSummary(c))}" data-act="rcEnvOpen"><button class="jb-ib" data-act="rcEnvOpen" data-tip="编辑环境变量">${ic('file-text')}</button></div></div>`;
  if (f.kind === 'cfgs') return rcCompoundHTML(c);
  const v = c.f[f.k] ?? '', lab = typeof f.label === 'function' ? f.label(c.f) : f.label, id = 'rcf-' + f.k;
  if (f.kind === 'chk') return `<span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcF" data-k="${f.k}" ${v ? 'checked' : ''}>${f.text}</label>`;
  if (f.kind === 'radio') return `<span class="jb-l">${lab}：</span><div class="jb-c jb-radios">${f.opts.map(([k, l]) => `<label class="chk"><input type="radio" name="${id}" value="${k}" data-change="rcF" data-k="${f.k}" ${v === k ? 'checked' : ''}>${l}</label>`).join('')}</div>`;
  const L = `<label class="jb-l" for="${id}">${lab}：</label>`;
  if (f.kind === 'select') {
    const opts = typeof f.opts === 'function' ? f.opts(c) : f.opts;
    return `${L}<div class="jb-c"><select class="inp jb" id="${id}" data-change="rcF" data-k="${f.k}">${opts.map(([k, l]) => `<option value="${esc(k)}" ${k === v ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select></div>`;
  }
  const browse = typeof f.browse === 'function' ? f.browse(c.f) : f.browse;
  const btn = browse ? `<button class="jb-ib" data-act="rcBrowse" data-k="${f.k}" data-tip="浏览…">${ic('folder')}</button>` : f.expand ? `<button class="jb-ib" data-act="rcExpand" data-k="${f.k}" data-tip="展开">${ic('maximize-2')}</button>` : '';
  const ph = f.k === 'wd' ? PROJECTS.find(x => x.id === S.rc.pid).path : f.ph || '';
  return `${L}<div class="jb-c"><div class="jb-in ${btn ? 'has-ib' : ''}"><input class="inp jb${f.mono ? ' mono' : ''}" id="${id}" data-input="rcF" data-k="${f.k}" value="${esc(v)}" placeholder="${esc(ph)}" spellcheck="false" autocomplete="off">${btn}</div></div>`;
}
const rcEnvSummary = c => c.env.filter(e => e[0]).map(([k, v, s]) => `${k}=${s ? '••••' : v}`).join(';');
function rcCompoundHTML(c) {
  const R = S.rc, items = (c.f.items || []).map(id => R.list.find(x => x.id === id)).filter(Boolean);
  return `<div class="jb-span"><div class="jb-tblbox"><div class="jb-toolbar sm">${jbTb('plus', 'rcCompAdd', '添加')}${jbTb('minus', 'rcCompDel', '移除', R.csel >= 0 && R.csel < items.length)}</div>
    <div class="jb-list tall">${items.length ? items.map((x, i) => `<div class="jb-li ${i === R.csel ? 'sel' : ''}" data-act="rcCSel" data-i="${i}">${ic(RUN_TYPES[x.type].icon)}<span>${esc(x.name)}</span><span class="muted">${RUN_TYPES[x.type].label}</span></div>`).join('') : '<div class="jb-empty">没有要运行的配置</div>'}</div></div></div>`;
}
function rcLogsHTML(c) {
  const l = c.logs;
  return `<div class="jb-form">
      <span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcLog" data-k="save" ${l.save ? 'checked' : ''}>将控制台输出保存到文件：</label>
      <span></span><div class="jb-c"><div class="jb-in has-ib"><input class="inp jb mono" data-input="rcLogPath" value="${esc(l.path)}" placeholder="logs/run-console.log" ${l.save ? '' : 'disabled'} spellcheck="false"><button class="jb-ib" data-act="rcBrowseLog" ${l.save ? '' : 'disabled'}>${ic('folder')}</button></div></div>
      <span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcLog" data-k="stdout" ${l.stdout ? 'checked' : ''}>消息打印到标准输出时显示控制台</label>
      <span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcLog" data-k="stderr" ${l.stderr ? 'checked' : ''}>消息打印到标准错误时显示控制台</label>
    </div>
    <div class="jb-subt">要在控制台中显示的日志文件：</div>
    <div class="jb-tblbox"><div class="jb-toolbar sm">${jbTb('plus', 'rcLogAdd', '添加')}${jbTb('minus', 'rcLogDel', '移除', l.files.length > 0)}</div>
      <table class="jb-tbl"><thead><tr><th style="width:64px">已启用</th><th>日志文件</th><th style="width:76px">全部内容</th><th style="width:56px">跳过</th></tr></thead>
      <tbody>${l.files.length ? l.files.map(([alias, path, all, skip]) => `<tr><td><input type="checkbox" checked></td><td>${esc(alias)} <span class="muted mono">(${esc(path)})</span></td><td><input type="checkbox" ${all ? 'checked' : ''}></td><td><input type="checkbox" ${skip ? 'checked' : ''}></td></tr>`).join('') : '<tr><td colspan="4" class="jb-empty">没有日志文件</td></tr>'}</tbody></table></div>`;
}
function rcAgentHTML(c) {
  const a = c.agent, dbg = RUN_TYPES[c.type].debug;
  return `<div class="jb-form">
      <span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcAgent" data-k="allow" ${a.allow ? 'checked' : ''}>允许 Agent 运行和调试此配置</label>
      <span></span><div class="jb-hint">Agent 通过 <code>run_config</code> 工具启动此配置，读取输出与退出码；不能修改配置本身。</div>
      <label class="jb-l">运行前批准：</label><div class="jb-c"><select class="inp jb rc-narrow" data-change="rcAgentSel" data-k="approve" ${a.allow ? '' : 'disabled'}>${[['never', '不需要'], ['remote', '仅在远程目标上运行时'], ['always', '每次运行']].map(([k, l]) => `<option value="${k}" ${a.approve === k ? 'selected' : ''}>${l}</option>`).join('')}</select></div>
      <span></span><div class="jb-hint">远程主机与生产资源始终以主机策略为准。</div>
      <span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcAgent" data-k="analyze" ${a.analyze ? 'checked' : ''}>运行失败时自动把输出交给 Agent 分析</label>
      ${dbg ? `<span></span><label class="chk jb-chk"><input type="checkbox" data-change="rcAgent" data-k="snapshot" ${a.snapshot ? 'checked' : ''}>调试暂停时允许 Agent 读取调用栈与变量</label>` : ''}
      <span></span><div class="jb-hint">${ic('key-round')}机密环境变量不会出现在发给 Agent 的任何上下文中。</div>
    </div>`;
}
function rcBeforeHTML(c) {
  const R = S.rc, open = R.beforeOpen, n = c.before.length, s = R.bsel;
  return `<div class="jb-sep"><button data-act="rcBeforeToggle">${ic(open ? 'chevron-down' : 'chevron-right')}执行前${!open && n ? `<span class="muted">（${n} 个任务）</span>` : ''}</button><span class="line"></span></div>
    ${open ? `<div class="jb-tblbox"><div class="jb-toolbar sm">${jbTb('plus', 'rcBeforeAdd', '添加')}${jbTb('minus', 'rcBeforeDel', '移除', s >= 0)}${jbTb('pencil', 'rcBeforeEdit', '编辑', s >= 0)}${jbTb('arrow-up', 'rcBeforeMove', '上移', s > 0, 'data-d="-1"')}${jbTb('arrow-down', 'rcBeforeMove', '下移', s >= 0 && s < n - 1, 'data-d="1"')}</div>
      <div class="jb-list">${n ? c.before.map(([k, a], i) => `<div class="jb-li ${i === s ? 'sel' : ''} ${k === 'agent' ? 'ai' : ''}" data-act="rcBSel" data-i="${i}">${ic(RC_BEFORE[k][0])}<span>${esc(RC_BEFORE[k][1](a))}</span></div>`).join('') : '<div class="jb-empty">执行前没有要运行的任务</div>'}</div></div>
    <div class="jb-launch">${[['show', '显示此页面'], ['activate', '激活工具窗口'], ['focus', '聚焦工具窗口']].map(([k, l]) => `<label class="chk"><input type="checkbox" data-change="rcLaunch" data-k="${k}" ${c.launch[k] ? 'checked' : ''}>${l}</label>`).join('')}</div>` : ''}`;
}
// 环境变量子对话框（JetBrains「环境变量」对话框）
function envTblHTML() {
  const E = S.envEdit;
  return `<table class="jb-tbl env-tbl"><thead><tr><th style="width:38%">名称</th><th>值</th><th style="width:58px"></th></tr></thead><tbody>${E.rows.length ? E.rows.map(([k, v, s], i) => `<tr>
    <td><input class="inp jb mono" data-input="envCell" data-i="${i}" data-c="0" value="${esc(k)}" placeholder="NAME" spellcheck="false" autocomplete="off"></td>
    <td>${s ? `<div class="env-secret">${ic('key-round')}已保存在系统钥匙串</div>` : `<input class="inp jb mono" data-input="envCell" data-i="${i}" data-c="1" value="${esc(v)}" spellcheck="false" autocomplete="off">`}</td>
    <td class="env-act"><button class="jb-ib ${s ? 'on' : ''}" data-act="envSecret" data-i="${i}" data-tip="${s ? '取消机密' : '标记为机密（存入钥匙串）'}">${ic(s ? 'lock' : 'lock-open')}</button><button class="jb-ib" data-act="envDel" data-i="${i}" data-tip="移除">${ic('x')}</button></td></tr>`).join('')
    : '<tr><td colspan="3" class="jb-empty">没有用户环境变量</td></tr>'}</tbody></table>`;
}
const envRefresh = () => { const t = $('#envTbl'); if (t) { t.innerHTML = envTblHTML(); icons(); } };
function rcEnvDialog() {
  const c = rcSel(); if (!c) return;
  S.envEdit = { rows: structuredClone(c.env) };
  openDialog({ title: '环境变量', width: 640, body: `
    <label class="chk jb-chk"><input type="checkbox" id="envSys" ${c.envSys !== false ? 'checked' : ''}>包括系统环境变量</label>
    <div><div class="jb-subt top">用户环境变量：</div>
      <div class="jb-tblbox"><div class="jb-toolbar sm">${jbTb('plus', 'envAdd', '添加')}${jbTb('file-down', 'envDotenv', '从 .env 文件导入')}</div><div id="envTbl" class="env-scroll">${envTblHTML()}</div></div></div>
    <div class="jb-hint">${ic('key-round')}机密值保存在系统钥匙串，不写入 .omni/runConfigurations，也不会出现在发给 Agent 的上下文中。</div>`,
    actions: [{ label: '取消', ghost: true }, { label: '确定', primary: true, run: () => {
      const sys = $('#envSys').checked, rows = S.envEdit.rows.filter(r => r[0].trim() || r[1] || r[2]);
      S.envEdit = null; rcEdit(x => { x.env = rows; x.envSys = sys; });
    } }] });
}
// 输入时只做局部刷新，保证焦点不丢
function rcLive() {
  const R = S.rc, c = rcSel(); if (!R || !c) return;
  R.dirty = true;
  const set = (sel, fn) => { const el = $(sel); if (el) fn(el); };
  set('#rcCmd', el => el.textContent = cfgCommand(c));
  set('#rcApply', el => el.disabled = false);
  const prob = cfgProblem(c, R.list);
  set('#rcProblem', el => { el.hidden = !prob; el.querySelector('span').textContent = '错误：' + (prob || ''); });
  set('#runcfgOverlay .jb-tree', el => { const st = el.scrollTop; el.innerHTML = rcListHTML(); el.scrollTop = st; icons(); });
}
function rcEdit(fn, focus) { const c = rcSel(); if (!c) return; fn(c); S.rc.dirty = true; renderRunCfg(focus); }
function rcUniqueName(base) {
  const names = new Set(S.rc.list.map(c => c.name)); if (!names.has(base)) return base;
  for (let i = 2; ; i++) if (!names.has(`${base} ${i}`)) return `${base} ${i}`;
}
function rcNew(type) {
  const c = rcDefaults(type); c.name = rcUniqueName('未命名');
  S.rc.list.push(c); S.rc.sel = c.id; S.rc.collapsed.delete(type); S.rc.tab = 'cfg'; S.rc.bsel = -1; S.rc.csel = -1; S.rc.dirty = true; renderRunCfg(true);
}
function rcCommit() {
  const R = S.rc; if (!R) return;
  const prevId = runCfgs(R.pid).find(c => c.name === (R.pid === S.project ? S.runCfg : RCSEL[R.pid]))?.id;
  RCFG[R.pid] = R.list.map(c => { const x = structuredClone(c); delete x.by; x.name = x.name.trim() || '未命名'; return x; });
  syncRunNames();
  const keep = RCFG[R.pid].find(c => c.id === prevId);
  if (keep) RCSEL[R.pid] = keep.name;
  if (R.pid === S.project) { if (keep) S.runCfg = keep.name; renderTitlebar(); }
  rcSave();
  R.list = RCFG[R.pid].map(c => structuredClone(c)); R.dirty = false;
}
async function rcAgentGen() {
  const R = S.rc; if (!R || R.gen) return;
  R.gen = true; renderRunCfg();
  await sleep(1200);
  if (S.rc !== R) return;
  const added = [];
  for (const g of RC_GEN[R.pid] || []) {
    if (R.list.some(c => c.name === g.name)) continue;
    const c = rcMake(g); c.by = 'agent'; R.list.push(c); added.push(c);
  }
  R.gen = false;
  if (added.length) { R.sel = added[0].id; R.dirty = true; R.tab = 'cfg'; R.bsel = -1; }
  renderRunCfg();
  toast(added.length ? `Agent 新增 ${added.length} 个配置：${added.map(c => esc(c.name)).join('、')}。检查后点「应用」生效` : 'Agent 没有发现新的可运行入口', added.length ? 'ok' : 'info', 'sparkles');
}
// 从编辑器 gutter 运行：main 用已有的启动配置，测试生成临时配置（最多 5 个）
const javaClassOf = path => relPath(path).replace(/^src\/(main|test)\/java\//, '').replace(/\.java$/, '').replace(/\//g, '.');
const GUTTER_SPEC = {
  go: name => ({ name, type: 'gotest', f: { scope: 'pkg', pattern: `^${name}$` } }),
  java: (name, kind, path) => kind === 'class' ? { name, type: 'junit', f: { kind: 'class', cls: javaClassOf(path), method: '' } }
    : { name: `${base(path).replace(/\.java$/, '')}.${name}`, type: 'junit', f: { kind: 'method', cls: javaClassOf(path), method: name } },
  py: (name, kind, path) => ({ name: `pytest ${base(path)}::${name}`, type: 'pytest', f: { target: `${relPath(path)}::${name}`, keyword: '' } }),
  ts: (name, kind, path) => ({ name: `${base(path)} › ${name}`, type: 'vitest', f: { scope: 'name', file: relPath(path), name } }),
};
GUTTER_SPEC.js = GUTTER_SPEC.ts;
const MAIN_TYPE = { go: 'gobuild', java: 'java', py: 'python', js: 'node', ts: 'node', sh: 'shell' };
function pruneTemps(list) { const temps = list.filter(x => x.temp); if (temps.length > 5) list.splice(list.indexOf(temps[0]), 1); }
function gutterCfg(name, kind = 'test', path = S.activeFile) {
  const list = runCfgs(), lang = langOf(path);
  if (kind === 'main') {
    const t = MAIN_TYPE[lang], rp = relPath(path);
    let b = list.find(c => c.type === t && (t === 'node' ? c.f.file === rp : t === 'python' ? c.f.target === rp || c.f.mode === 'module' : t === 'shell' ? c.f.script.replace(/^\.\//, '') === rp : true));
    if (!b && t && t !== 'gobuild' && t !== 'java') {
      b = rcMake({ name: base(path), type: t, temp: true, shared: false, f: t === 'node' ? { file: rp } : t === 'python' ? { mode: 'script', target: rp } : { mode: 'file', script: './' + rp } });
      list.push(b); pruneTemps(list); syncRunNames(); rcSave();
    }
    if (b) selectRunCfg(b.name); else toast('没有找到可用的启动配置', 'info', 'settings-2');
    return b;
  }
  const spec = GUTTER_SPEC[lang]?.(name, kind, path); if (!spec) return null;
  let c = list.find(x => x.name === spec.name);
  if (!c) {
    const tpl = list.find(x => x.type === spec.type && !x.temp);
    c = rcMake({ ...spec, temp: true, shared: false, target: tpl?.target || 'local', host: tpl?.host || 's1', container: tpl?.container || RC_CONTAINERS[0],
      f: { ...(tpl?.f || {}), ...spec.f }, env: tpl?.env || [], agent: tpl?.agent });
    list.push(c); pruneTemps(list); syncRunNames(); rcSave();
  }
  selectRunCfg(c.name);
  return c;
}

/* ---------- 运行 / 调试 ---------- */
function runOutput(c) {
  const f = c.f;
  if (c.type === 'gotest') {
    const part = [['', '=== RUN   TestCalcRefund_Partial'], ['ok', '--- PASS: TestCalcRefund_Partial (0.00s)']];
    const table = [['', '=== RUN   TestCalcRefund_Table'], ['', '=== RUN   TestCalcRefund_Table/全额退款'], ['', '=== RUN   TestCalcRefund_Table/多件商品'], ['', '=== RUN   TestCalcRefund_Table/优惠券分摊'], ['ok', '--- PASS: TestCalcRefund_Table (0.00s)']];
    const only = /Partial/.test(f.pattern) ? part : /Table/.test(f.pattern) ? table : [...part, ...table];
    const n = (only.includes(part[0]) ? 1 : 0) + (only.includes(table[0]) ? 3 : 0);
    return { lines: [...only, ['ok', 'PASS'], ['ok', `ok  \tgithub.com/acme/order-service/internal/refund\t0.214s`], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `测试通过：${n} passed` };
  }
  if (c.type === 'gobuild') {
    const bin = (f.pkg || 'app').replace(/\/$/, '').split('/').pop();
    if (!f.runAfter) return { lines: [['ok', `构建完成：${goBin(f)} (2.4s)`]], result: 'ok', msg: `构建完成：${bin}` };
    const port = c.env.find(e => e[0] === 'PORT')?.[1] || '8080';
    return { lines: [['ok', '构建完成 (2.4s)'], ['', `2026/12/07 10:51:02 INFO  config  loaded ${(f.progArgs.match(/--config=(\S+)/) || [])[1] || 'defaults'}`], ['', '2026/12/07 10:51:02 INFO  db      connected (pool=10)'], ['ok', `2026/12/07 10:51:02 INFO  http    ${bin} listening on :${port}`]], result: 'serve', msg: `'${esc(c.name)}' 正在运行 · http://localhost:${port}` };
  }
  if (c.type === 'compose') return { lines: [['', '[+] Building 18.2s (14/14) FINISHED'], ['', '[+] Running 4/4'], ['ok', ' ✔ Network order-test_default               Created'], ['ok', ' ✔ Container order-test-postgres-1          Healthy'], ['ok', ' ✔ Container order-test-redis-1             Started'], ['ok', ' ✔ Container order-test-order-service-1     Started'],
    ['', 'order-service-1  | === RUN   TestRefundE2E'], ['', 'order-service-1  | === RUN   TestRefundE2E/full_refund'], ['', 'order-service-1  | === RUN   TestRefundE2E/partial_refund'], ['err', 'order-service-1  |     refund_e2e_test.go:88: refund amount = 13.76, want 13.77'],
    ['err', 'order-service-1  | --- FAIL: TestRefundE2E (1.42s)'], ['err', 'order-service-1  |     --- FAIL: TestRefundE2E/partial_refund (0.31s)'], ['err', 'order-service-1 exited with code 1'], ['dim', 'Aborting on container exit… 进程已结束，退出代码 1']],
    result: 'fail', fail: 'TestRefundE2E/partial_refund', msg: '集成测试失败：TestRefundE2E/partial_refund' };
  if (c.type === 'npm') {
    if (f.script === 'dev') return { lines: [['', `> admin-web@0.9.0 dev`], ['', `> vite ${f.args}`], ['', ''], ['ok', '  VITE v6.0.3  ready in 412 ms'], ['', '  ➜  Local:   http://localhost:5173/'], ['dim', '  ➜  Network: use --host to expose']], result: 'serve', msg: `'${esc(c.name)}' 已启动 · http://localhost:5173` };
    if (f.script === 'storybook') return { lines: [['', '> storybook dev -p 6006'], ['ok', '  Storybook 8.4 for react-vite started'], ['', '  Local:            http://localhost:6006/']], result: 'serve', msg: 'Storybook 已启动 · http://localhost:6006' };
    if (f.script === 'test') return { lines: [['', ' ✓ src/features/refund/RefundDialog.test.tsx (6 tests) 182ms'], ['', ' ✓ src/features/refund/calc.test.ts (9 tests) 12ms'], ['ok', ' Test Files  2 passed (2)'], ['ok', '      Tests  15 passed (15)'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: '测试通过：15 passed' };
    return { lines: [['', `> admin-web@0.9.0 ${f.script}`], ['ok', '✓ 完成 (3.1s)'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `${esc(f.script)} 完成` };
  }
  if (c.type === 'shell') {
    if (/reconcile/.test(f.script)) return { lines: [['', '[reconcile] 拉取 2026-12-06 渠道账单… 1,284 条'], ['', '[reconcile] 比对订单… 1,282 条一致'], ['warn', '[reconcile] 差异 2 条：rf_8KQ2M1 (0.01)、rf_8KQ9Z4 (0.01)'], ['dim', '--dry-run：未写入差异表 · 退出代码 0']], result: 'ok', msg: '对账完成：2 条差异' };
    if (/deploy/.test(f.script)) return { lines: [['', '+ terraform plan -out=plan.tfplan'], ['', 'Plan: 0 to add, 2 to change, 0 to destroy.'], ['warn', '--dry-run：跳过 apply'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: 'deploy.sh 完成（dry-run）' };
    if (/ruff/.test(f.script)) return { lines: [['ok', 'All checks passed!'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: 'ruff 检查通过' };
    if (/lint/.test(f.script)) return { lines: [['', 'golangci-lint run ./...'], ['ok', '0 issues.'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: 'lint 通过' };
    return { lines: [['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `'${esc(c.name)}' 完成` };
  }
  if (c.type === 'java' || (c.type === 'gradle' && /bootRun/.test(f.tasks))) return { lines: [
    ['dim', '> Task :compileJava UP-TO-DATE'], ['dim', '> Task :processResources UP-TO-DATE'], ['dim', '> Task :classes UP-TO-DATE'],
    ['', ' :: Spring Boot ::                (v3.4.0)'], ['', 'INFO 41871 --- [loyalty-service] [main] c.a.loyalty.LoyaltyApplication : Starting LoyaltyApplication using Java 21.0.5'],
    ['', `INFO 41871 --- [loyalty-service] [main] c.a.loyalty.LoyaltyApplication : The following 1 profile is active: "${f.profile || 'dev'}"`],
    ['', "INFO 41871 --- [loyalty-service] [main] o.s.b.w.embedded.tomcat.TomcatWebServer : Tomcat started on port 8081 (http) with context path '/'"],
    ['ok', 'INFO 41871 --- [loyalty-service] [main] c.a.loyalty.LoyaltyApplication : Started LoyaltyApplication in 3.214 seconds']], result: 'serve', msg: 'LoyaltyApplication 已启动 · http://localhost:8081' };
  if (c.type === 'junit') {
    const all = ['earnRoundsDownFractionalYuan', 'expiresAtEndOfTwelfthMonth', 'balanceIgnoresExpiredPoints'], run = f.kind === 'method' ? all.filter(m => m === f.method) : all;
    return { lines: [['dim', '> Task :compileJava UP-TO-DATE'], ['dim', '> Task :compileTestJava'], ['dim', '> Task :test'], ...(run.length ? run : [f.method]).map(m => ['ok', `PointsServiceTest > ${m}() PASSED`]),
      ['ok', 'BUILD SUCCESSFUL in 6s'], ['dim', '4 actionable tasks: 2 executed, 2 up-to-date']], result: 'ok', msg: `测试通过：${run.length || 1} passed` };
  }
  if (c.type === 'gradle') return { lines: [...f.tasks.split(/\s+/).filter(Boolean).map(t => ['dim', `> Task :${t.replace(/^:/, '')}`]), ['ok', 'BUILD SUCCESSFUL in 4s']], result: 'ok', msg: `Gradle ${esc(f.tasks)} 完成` };
  if (c.type === 'python') {
    if (f.mode === 'module' && /uvicorn/.test(f.target)) return { lines: [['', "INFO:     Will watch for changes in these directories: ['~/work/risk-engine']"], ['', 'INFO:     Uvicorn running on http://127.0.0.1:8000 (Press CTRL+C to quit)'], ['', 'INFO:     Started reloader process [52114] using WatchFiles'], ['ok', 'INFO:     Application startup complete.']], result: 'serve', msg: 'risk-engine 已启动 · http://127.0.0.1:8000/docs' };
    if (/rotate_certs/.test(f.target)) return { lines: [['', 'checking certificates expiring before 2026-12-21'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: 'rotate_certs.py 完成' };
    return { lines: [['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `'${esc(c.name)}' 完成` };
  }
  if (c.type === 'pytest') {
    const one = /::/.test(f.target), n = one ? 1 : 3;
    return { lines: [['', '============================= test session starts =============================='], ['dim', 'platform darwin -- Python 3.12.7, pytest-8.3.4, pluggy-1.5.0'], ['dim', 'rootdir: ~/work/risk-engine · configfile: pyproject.toml'], ['', `collected ${n} item${n > 1 ? 's' : ''}`],
      ['ok', `tests/test_velocity.py ${'.'.repeat(n)}${' '.repeat(52 - n)}[100%]`], ['ok', `============================== ${n} passed in 0.04s ===============================`]], result: 'ok', msg: `测试通过：${n} passed` };
  }
  if (c.type === 'node') return { lines: [['', '$ git describe --tags --abbrev=0'], ['', 'releasing v0.9.0 (since n/a)'], ['', '$ git tag v0.9.0'], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `${esc(base(f.file || 'node'))} 完成` };
  if (c.type === 'vitest') {
    const one = f.scope === 'name' && f.name !== 'calcRefund';
    return { lines: [['', ` ${f.runner === 'jest' ? 'PASS' : '✓'} ${f.file || 'src'} (${one ? 1 : 2} tests) 6ms`], ...(one ? [['ok', `   ✓ ${f.name}`]] : [['ok', '   ✓ calcRefund > 按实付比例分摊优惠'], ['ok', '   ✓ calcRefund > 全额退款']]), ['ok', ' Test Files  1 passed (1)'], ['ok', `      Tests  ${one ? 1 : 2} passed (${one ? 1 : 2})`], ['dim', '进程已结束，退出代码 0']], result: 'ok', msg: `测试通过：${one ? 1 : 2} passed` };
  }
  if (c.type === 'http') return httpRunOutput(c);
  if (c.type === 'compound') return { lines: (f.items || []).map(id => runCfgs().find(x => x.id === id)).filter(Boolean).map(x => ['ok', `✓ 已启动 '${x.name}'`]), result: 'ok', msg: `组合配置已启动 ${f.items.length} 个` };
  return { lines: [], result: 'ok', msg: '完成' };
}
// 非 Go 配置的调试：通过语言包里的调试适配器（DAP）启动，原型只模拟连接过程
const DAP_INFO = {
  java: ['java-debug（vscjava.vscode-java-debug）', 'JDWP', 'localhost:5005', '-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:5005'],
  python: ['debugpy（ms-python.debugpy）', 'debugpy', 'localhost:5678', '-m debugpy --listen 5678'],
  ts: ['js-debug（内置）', 'Chrome DevTools Protocol', 'ws://127.0.0.1:9229', '--inspect=9229'],
};
const GO_TYPES = new Set(['gobuild', 'gotest', 'remote']);
// 运行配置类型由语言包提供：没装语言包时不能运行，引导去安装
function needLang(c) {
  const id = RUN_TYPES[c.type].lang;
  if (!id || langReady(id)) return false;
  toast(`「${RUN_TYPES[c.type].label}」配置需要 ${esc(langById(id).name)} 语言包，请先安装`, 'warn', 'languages');
  openSettings('langs');
  return true;
}
async function runConfig(fromDialog, dbg) {
  const c = curRunCfg();
  if (!c) { openRunConfigs(); toast('当前项目还没有运行配置，先添加一个', 'info', 'settings-2'); return; }
  if (needLang(c)) return;
  const prob = cfgProblem(c, runCfgs());
  if (prob) { openRunConfigs(c.id); toast(`无法运行 '${esc(c.name)}'：${esc(prob)}`, 'err'); return; }
  if (RUN_TYPES[c.type].debugOnly) { toast(`'${esc(c.name)}' 是远程调试配置，只能以调试方式启动`, 'info', 'bug-play'); return; }
  if (c.launch.show && !fromDialog) { openRunConfigs(c.id); toast('此配置勾选了「显示此页面」：确认后点「运行」', 'info', 'settings-2'); return; }
  if (S.running) { toast(`'${esc(S.runName)}' 正在运行${c.parallel ? '：原型只演示单个运行会话' : '。在配置中勾选「允许多个实例」可并行运行'}`, 'info'); return; }
  const tok = S.runTok = (S.runTok || 0) + 1;
  S.running = true; S.runName = c.name; S.runServing = false; renderTitlebar();
  let tab = S.termTabs.find(t => t.id === 'run');
  if (!tab) S.termTabs.push(tab = { id: 'run' });
  tab.label = (dbg ? '调试: ' : '运行: ') + c.name; tab.icon = dbg ? 'bug' : RUN_TYPES[c.type].icon;
  const envs = c.env.filter(e => e[0]);
  TERMS.run = { prompt: '', noInput: true, lines: [['dim', `▶ ${c.name} · ${RUN_TYPES[c.type].label} · ${targetLabel(c)}`], ...(envs.length ? [['dim', 'env ' + envs.map(([k, v, s]) => `${k}=${s ? '••••' : v}`).join(' ')]] : [])] };
  S.termTab = 'run';
  if (c.launch.activate !== false || c.launch.focus) setTool('terminal', true); else if (isShown('terminal')) refreshTool('terminal');
  const alive = () => S.runTok === tok && S.running;
  const push = async (l, ms = 200) => {
    await sleep(ms); if (!alive()) return false;
    TERMS.run.lines.push(l); if (isShown('terminal') && S.termTab === 'run') rerenderTerm('run'); return true;
  };
  const stopped = () => { if (S.runTok === tok && TERMS.run) { TERMS.run.lines.push(['err', '进程已被停止']); if (isShown('terminal') && S.termTab === 'run') rerenderTerm('run'); } };
  for (const [k, a] of c.before) {
    if (!await push(['dim', `执行前 › ${RC_BEFORE[k][1](a)}`])) return stopped();
    if (!await push(['ok', k === 'agent' ? '✓ Agent：没有发现问题' : '✓ 完成'], 380)) return stopped();
  }
  const dap = dbg && DAP_INFO[RUN_TYPES[c.type].lang];
  if (dap) {
    if (!await push(['dim', `调试适配器 › ${dap[0]}`])) return stopped();
    if (!await push(['dim', `启动参数 › ${dap[3]}`], 120)) return stopped();
  }
  if (!await push(['cmd', cfgCommand(c, runCfgs())])) return stopped();
  if (dap && !await push(['ok', `已通过 ${dap[1]} 连接到 ${dap[2]} · 断点已验证，等待命中`], 300)) return stopped();
  const out = runOutput(c);
  for (const l of out.lines) if (!await push(l)) return stopped();
  if (out.result === 'serve') { S.runServing = true; toast(dap ? `调试会话已连接（${dap[1]}）· ${out.msg}` : out.msg, 'ok', dap ? 'bug' : 'radio'); return; }
  S.running = false; renderTitlebar();
  if (out.result === 'fail') {
    toast(out.msg, 'err', 'circle-x');
    if (c.agent.analyze) failToAgent(c, out);
  } else if (out.result === 'warn') toast(out.msg, 'warn', 'triangle-alert');
  else toast(out.msg, 'ok', 'circle-check');
}
function failToAgent(c, out) {
  TERMS.run.lines.push(['dim', '✦ 已按配置把失败输出交给 Agent 分析（当前线程）']);
  if (isShown('terminal') && S.termTab === 'run') rerenderTerm('run');
  if (!S.agentOpen) setAgent(true);
  if (S.view !== 'thread') setView('thread');
  sendMessage(`「${c.name}」运行失败，请分析原因`, [['term', `运行输出 · ${c.name} · 退出码 1`]], [
    { t: 'link', icon: 'square-terminal', tool: 'terminal', title: `读取运行输出 <b>${esc(c.name)}</b>（${out.lines.length + 3} 行，退出码 1）`, result: '已读取' },
    { t: 'text', text: `失败用例 \`${out.fail}\`：退款金额 **13.76**，期望 **13.77**。\n这个配置的运行位置是「${targetLabel(c)}」，容器镜像从你的工作区构建，还不包含本线程对 \`calc.go\` 的修复（\`math.Floor\` → \`Round(2)\`）。\n- 把运行位置改为 **Agent 工作区** 后重跑，即可验证修复\n- 或者先合入改动，再用 \`--build\` 重新构建镜像` },
  ]);
}
function debugConfig(fromDialog) {
  const c = curRunCfg();
  if (!c) { openRunConfigs(); return; }
  if (!RUN_TYPES[c.type].debug) { toast(`'${esc(c.name)}' 是「${RUN_TYPES[c.type].label}」配置，不支持调试`, 'info', 'bug'); return; }
  const prob = cfgProblem(c, runCfgs());
  if (prob) { openRunConfigs(c.id); toast(`无法调试 '${esc(c.name)}'：${esc(prob)}`, 'err'); return; }
  if (c.launch.show && !fromDialog && !S.debug) { openRunConfigs(c.id); toast('此配置勾选了「显示此页面」：确认后点「调试」', 'info', 'settings-2'); return; }
  if (!GO_TYPES.has(c.type)) { if (!needLang(c)) runConfig(true, true); return; }
  if (c.type === 'remote' && !S.debug) toast(`已连接到 Delve ${esc(c.f.host)}:${esc(c.f.port)}`, 'ok', 'bug-play');
  startDebug();
}
function runMenu(anchor) {
  const cfgs = runCfgs(), cur = curRunCfg();
  const row = c => ({ icon: RUN_TYPES[c.type].icon, label: c.temp ? `<i>${esc(c.name)}</i>` : esc(c.name), text: c.name, hint: c.temp ? '临时' : c.target === 'worktree' ? 'Agent 工作区' : c.target === 'ssh' && c.type !== 'remote' ? esc(sshHost(c.host)?.name || '') : '', checked: c.name === S.runCfg, run: () => selectRunCfg(c.name) });
  const temps = cfgs.filter(c => c.temp);
  openMenu(anchor, [
    { header: '运行配置' }, ...cfgs.filter(c => !c.temp).map(row),
    ...(temps.length ? [{ header: '临时配置' }, ...temps.map(row)] : []),
    ...(cur ? [{ sep: true },
      { icon: 'play', label: `运行 '${esc(cur.name)}'`, text: '运行 ' + cur.name, kbd: keyOf('run'), disabled: !!RUN_TYPES[cur.type].debugOnly, run: () => trigger('run') },
      { icon: 'bug', label: `调试 '${esc(cur.name)}'`, text: '调试 ' + cur.name, kbd: keyOf('debug'), disabled: !RUN_TYPES[cur.type].debug, run: () => trigger('debug') },
      ...(cur.temp ? [{ icon: 'save', label: `保存 '${esc(cur.name)}' 配置`, text: '保存配置', run: () => { cur.temp = false; rcSave(); renderTitlebar(); toast(`已保存配置 '${esc(cur.name)}'`, 'ok', 'save'); } }] : [])] : []),
    { sep: true },
    { icon: 'settings-2', label: '编辑配置…', kbd: keyOf('editRunCfg'), run: () => openRunConfigs() },
    { icon: 'sparkles', label: '让 Agent 根据项目生成运行配置', accent: true, run: () => { openRunConfigs(); rcAgentGen(); } },
  ], { width: 340 });
}

/* ---------- 事件 ---------- */
const rcSwap = (arr, i, d) => { const j = i + d; if (j < 0 || j >= arr.length) return false; [arr[i], arr[j]] = [arr[j], arr[i]]; return true; };
Object.assign(ACT, {
  rcClose: () => closeOverlay('runcfg'),
  rcSel: el => { const R = S.rc; if (R.sel === el.dataset.id) return; R.sel = el.dataset.id; R.bsel = -1; R.csel = -1; renderRunCfg(); },
  rcGrp: el => { const s = S.rc.collapsed, t = el.dataset.t; s.has(t) ? s.delete(t) : s.add(t); renderRunCfg(); },
  rcAdd: el => openMenu(el, Object.entries(RUN_TYPES).map(([k, t]) => ({ icon: t.icon, label: t.label, run: () => rcNew(k) })), { width: 240, title: '添加新配置', search: '搜索配置类型' }),
  rcDel: () => {
    const R = S.rc, i = R.list.findIndex(c => c.id === R.sel); if (i < 0) return;
    const [gone] = R.list.splice(i, 1);
    R.list.forEach(c => { if (c.type === 'compound') c.f.items = c.f.items.filter(x => x !== gone.id); });
    const same = R.list.filter(c => c.type === gone.type);
    R.sel = (same.find((c, j) => R.list.indexOf(c) >= i) || same[same.length - 1] || R.list[Math.min(i, R.list.length - 1)])?.id || null;
    R.bsel = -1; R.dirty = true; renderRunCfg();
  },
  rcCopy: () => { const c = rcSel(); if (!c) return; const x = structuredClone(c); x.id = rcId(); x.temp = false; delete x.by; x.name = rcUniqueName(c.name + ' (1)'); S.rc.list.splice(S.rc.list.indexOf(c) + 1, 0, x); S.rc.sel = x.id; S.rc.dirty = true; renderRunCfg(true); },
  rcSaveTemp: () => rcEdit(c => { c.temp = false; c.shared = true; }),
  rcMove: el => {
    const R = S.rc, c = rcSel(); if (!c) return;
    const same = R.list.filter(x => x.type === c.type), t = same[same.indexOf(c) + +el.dataset.d]; if (!t) return;
    const a = R.list.indexOf(c), b = R.list.indexOf(t); [R.list[a], R.list[b]] = [R.list[b], R.list[a]]; R.dirty = true; renderRunCfg();
  },
  rcSort: () => { S.rc.list.sort((a, b) => a.name.localeCompare(b.name, 'zh')); S.rc.dirty = true; renderRunCfg(); },
  rcFolder: () => toast('文件夹用于在运行配置下拉中分组（原型）', 'info', 'folder-plus'),
  rcTemplates: () => toast('配置模板：新建配置时使用的默认值，例如 Go 测试默认加 -race（原型）', 'info', 'file-cog'),
  rcHelp: () => toast('运行/调试配置：描述怎么运行和调试程序。Agent 也通过这些配置运行代码', 'info', 'circle-help'),
  rcTab: el => { S.rc.tab = el.dataset.tab; renderRunCfg(); },
  rcStorePath: () => { const c = rcSel(); toast(`配置文件：<code>${esc(rcPath(c))}</code>，提交到 Git 后团队与 Agent 共享`, 'info', 'file-json'); },
  rcTargets: () => toast('目标来自 SSH 工具窗口中的主机、Docker 连接和 Agent 工作区（原型）', 'info', 'server'),
  rcBrowse: el => {
    const k = el.dataset.k, c = rcSel(), opts = RC_BROWSE[k] || [];
    openMenu(el, [{ header: '选择路径' }, ...opts.map(o => ({ icon: !o || o.endsWith('/') || !/\.\w+$/.test(o) ? 'folder' : 'file', label: esc(o || (k === 'out' ? '临时目录（默认）' : '项目根目录')), text: o || '默认', checked: c.f[k] === o, run: () => rcEdit(x => { x.f[k] = o; }) }))], { width: 300, align: 'right' });
  },
  rcBrowseLog: () => rcEdit(c => { c.logs.path = 'logs/run-console.log'; }),
  rcExpand: el => {
    const k = el.dataset.k, c = rcSel(), lab = RC_FIELDS[c.type].find(f => f.k === k)?.label || '实参';
    openDialog({ title: typeof lab === 'function' ? lab(c.f) : lab, width: 560, body: `<textarea class="inp mono" id="rcExpandTa" rows="7" spellcheck="false">${esc((c.f[k] || '').split(/\s+(?=-)/).join('\n'))}</textarea><div class="jb-hint">每行一个参数，确定后用空格连接</div>`,
      actions: [{ label: '取消', ghost: true }, { label: '确定', primary: true, run: () => { const v = $('#rcExpandTa').value.split('\n').map(s => s.trim()).filter(Boolean).join(' '); rcEdit(x => { x.f[k] = v; }); } }] });
  },
  rcEnvOpen: () => rcEnvDialog(),
  envAdd: () => { S.envEdit.rows.push(['', '', false]); envRefresh(); const ins = $$('#envTbl input[data-c="0"]'); ins[ins.length - 1]?.focus(); },
  envDel: el => { S.envEdit.rows.splice(+el.dataset.i, 1); envRefresh(); },
  envSecret: el => {
    const e = S.envEdit.rows[+el.dataset.i]; e[2] = !e[2];
    if (e[2]) { e[1] = ''; toast(`${esc(e[0] || '变量')} 的值将保存到系统钥匙串`, 'ok', 'key-round'); } else toast('已取消机密，请重新填写值', 'info', 'lock-open');
    envRefresh();
  },
  envDotenv: () => {
    const add = [['LOG_LEVEL', 'debug', false], ['REDIS_ADDR', 'localhost:6379', false], ['TZ', 'Asia/Shanghai', false]];
    const rows = S.envEdit.rows, n = add.filter(([k]) => !rows.some(e => e[0] === k));
    rows.push(...n.map(x => [...x])); envRefresh();
    toast(`从 .env 导入 ${n.length} 个变量${add.length - n.length ? `，跳过已存在的 ${add.length - n.length} 个` : ''}`, 'ok', 'file-down');
  },
  rcBeforeToggle: () => { S.rc.beforeOpen = !S.rc.beforeOpen; renderRunCfg(); },
  rcBSel: el => { S.rc.bsel = +el.dataset.i; renderRunCfg(); },
  rcBeforeAdd: el => {
    const c = rcSel(); if (!c) return;
    const add = (k, a) => rcEdit(x => { x.before.push([k, a]); S.rc.bsel = x.before.length - 1; });
    openMenu(el, [
      { icon: 'hammer', label: '构建', run: () => add('build', '') },
      { icon: 'square-terminal', label: "运行 Go 工具 'go generate ./...'", text: 'go generate', run: () => add('gotool', 'go generate ./...') },
      ...['generate', 'lint', 'migrate'].map(t => ({ icon: 'file-code', label: `运行 Makefile 目标 '${t}'`, text: 'make ' + t, run: () => add('make', t) })),
      { icon: 'container', label: '启动 Docker 容器：postgres redis', run: () => add('compose', 'postgres redis') },
      ...S.rc.list.filter(x => x.id !== c.id && !x.temp && x.type !== 'remote').map(x => ({ icon: RUN_TYPES[x.type].icon, label: `运行另一个配置 '${esc(x.name)}'`, text: x.name, run: () => add('cfg', x.name) })),
      { sep: true },
      { icon: 'sparkles', accent: true, label: 'Agent 检查：工作区无冲突且已格式化', run: () => add('agent', '工作区无冲突且已格式化') },
    ], { width: 340, title: '添加新任务', search: '搜索任务' });
  },
  rcBeforeDel: () => rcEdit(c => { c.before.splice(S.rc.bsel, 1); S.rc.bsel = Math.min(S.rc.bsel, c.before.length - 1); }),
  rcBeforeEdit: el => {
    const c = rcSel(), b = c?.before[S.rc.bsel]; if (!b) return;
    if (b[0] === 'make') openMenu(el, ['generate', 'lint', 'migrate', 'test'].map(t => ({ icon: 'file-code', label: `make ${t}`, checked: b[1] === t, run: () => rcEdit(() => { b[1] = t; }) })), { width: 220, title: 'Makefile 目标' });
    else toast('这个任务没有可编辑的参数', 'info', 'pencil');
  },
  rcBeforeMove: el => rcEdit(c => { if (rcSwap(c.before, S.rc.bsel, +el.dataset.d)) S.rc.bsel += +el.dataset.d; }),
  rcCSel: el => { S.rc.csel = +el.dataset.i; renderRunCfg(); },
  rcCompAdd: el => {
    const c = rcSel(), have = new Set(c.f.items || []);
    const cand = S.rc.list.filter(x => x.id !== c.id && x.type !== 'compound' && !have.has(x.id));
    if (!cand.length) { toast('没有可添加的配置', 'info'); return; }
    openMenu(el, cand.map(x => ({ icon: RUN_TYPES[x.type].icon, label: esc(x.name), text: x.name, hint: RUN_TYPES[x.type].label, run: () => rcEdit(y => { y.f.items = [...(y.f.items || []), x.id]; S.rc.csel = y.f.items.length - 1; }) })), { width: 300, title: '添加要运行的配置' });
  },
  rcCompDel: () => rcEdit(c => { c.f.items.splice(S.rc.csel, 1); S.rc.csel = Math.min(S.rc.csel, c.f.items.length - 1); }),
  rcLogAdd: () => rcEdit(c => { c.logs.files.push(['app.log', 'logs/app.log', true, false]); }),
  rcLogDel: () => rcEdit(c => { c.logs.files.pop(); }),
  rcAgentGen: () => rcAgentGen(),
  rcApply: () => { rcCommit(); renderRunCfg(); toast('已保存 · 共享配置写入 .omni/runConfigurations/', 'ok', 'save'); },
  rcOk: () => {
    const R = S.rc; if (!R) return;
    const id = R.sel; rcCommit();
    const c = RCFG[R.pid].find(x => x.id === id);
    if (c && R.pid === S.project) selectRunCfg(c.name);
    closeOverlay('runcfg');
  },
  rcRun: () => { ACT.rcOk(); runConfig(true); },
  rcDebug: () => { ACT.rcOk(); debugConfig(true); },
});
Object.assign(CHG, {
  rcF: el => { if (el.type === 'radio' && !el.checked) return; rcEdit(c => { c.f[el.dataset.k] = el.type === 'checkbox' ? el.checked : el.value; }); },
  rcFlag: el => rcEdit(c => { c[el.dataset.k] = el.checked; if (el.dataset.k === 'shared' && el.checked) c.temp = false; }),
  rcRunOn: el => rcEdit(c => {
    const [t, v] = el.value.split(':'); c.target = t;
    if (t === 'ssh') c.host = v; if (t === 'docker') c.container = el.value.slice(7);
  }),
  rcAgent: el => rcEdit(c => { c.agent[el.dataset.k] = el.checked; }),
  rcAgentSel: el => rcEdit(c => { c.agent[el.dataset.k] = el.value; }),
  rcLog: el => rcEdit(c => { c.logs[el.dataset.k] = el.checked; }),
  rcLaunch: el => rcEdit(c => { c.launch[el.dataset.k] = el.checked; }),
});
Object.assign(INPUTS, {
  rcName: t => { rcSel().name = t.value; rcLive(); },
  rcF: t => { rcSel().f[t.dataset.k] = t.value; rcLive(); },
  rcLogPath: t => { rcSel().logs.path = t.value; rcLive(); },
  envCell: t => { const r = S.envEdit?.rows[+t.dataset.i]; if (r) r[+t.dataset.c] = t.value; },
});

rcLoad();
