/* ================= 代码导航（参照 GoLand / IntelliJ IDEA） =================
 * ⌘B 转到声明或用法 · ⌥⌘B 转到实现 · ⌘U 转到超方法（接口方法）· ⇧⌘B 转到类型声明
 * ⌥⌘F7 显示用法（弹窗）· ⌥F7 查找用法（「查找」工具窗口）· ⇧⌘F7 高亮文件中的用法 · ⌥Space 快速定义
 * ⌘ + 点击 = 转到声明，⌥⌘ + 点击 = 转到实现；按住 ⌘ 悬停显示签名。右键菜单「转到」。
 * 装订区：接口 / 接口方法旁显示「有实现」，实现类型 / 方法旁显示「实现了」，点击跳转。
 * 用法分为：实现、生产代码、测试代码、注释、字符串，可分别筛选。
 * 原型用正则从演示代码建索引并做简单的类型推断；正式产品由语言服务（gopls、JDT LS 等）的
 * definition / implementation / references / typeDefinition 请求提供。
 */
'use strict';

/* ---------- 语言 ---------- */
const NAV_EXT = { go: 'go', java: 'java', py: 'py', ts: 'ts', tsx: 'ts', js: 'ts', mjs: 'ts', jsx: 'ts' };
const navLang = p => NAV_EXT[(String(p).match(/\.(\w+)$/) || [])[1]] || null;
const navTest = p => /_test\.go$|\/src\/test\/|(?:^|\/)(?:tests?|__tests__)\/|(?:^|\/)test_\w+\.py$|\.(?:test|spec)\.[jt]sx?$/.test(p);
const navReady = p => !!navLang(p) && langReady(LANG_OF_HL[langOf(p)]);
const navDirOf = p => relPath(p).replace(/\/?[^/]+$/, '');
const NAV_KW = new Set(('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var ' +
  'abstract assert boolean byte catch char class do double enum extends final finally float implements instanceof int long native new private protected public short static super synchronized this throw throws try void volatile while record ' +
  'def elif except from global in is lambda nonlocal not or pass raise with yield async await self None True False and as let function export typeof undefined of ' +
  'nil true false null string int64 int32 float64 bool error any len make append cap copy delete panic recover').split(' '));
const NAV_KIND = { func: '函数', method: '方法', imethod: '接口方法', ctor: '构造函数', struct: '结构体', interface: '接口', class: '类', record: '记录', enum: '枚举', type: '类型', field: '字段', var: '变量', const: '常量', local: '局部变量', param: '参数' };
const navKindName = d => d.protocol ? 'Protocol' : d.abstract ? '抽象类' : d.kind === 'imethod' && d.lang === 'py' && !d.inProto ? '抽象方法' : NAV_KIND[d.kind] || '';
const NAV_ICON = { func: 'square-function', method: 'square-function', imethod: 'square-function', ctor: 'square-function', struct: 'box', class: 'box', record: 'box', enum: 'list', interface: 'component', type: 'type', field: 'tag', var: 'variable', const: 'variable', local: 'variable', param: 'variable' };
const NAV_CALLABLE = new Set(['func', 'method', 'imethod', 'ctor']);
const NAV_MEMBER = new Set(['method', 'imethod', 'field', 'ctor']);
const NAV_TYPE = new Set(['struct', 'interface', 'class', 'record', 'enum', 'type']);

/* ---------- 文本工具 ---------- */
// 每行一个与原文等长的掩码：c 代码 / m 注释 / s 字符串（跨行块注释、Python 文档字符串算注释）
function navMasks(lang, lines) {
  const out = []; let block = null;
  for (const l of lines) {
    const m = new Array(l.length).fill('c'); let i = 0, q = null;
    while (i < l.length) {
      if (block) { const j = l.indexOf(block, i), e = j < 0 ? l.length : j + block.length; m.fill('m', i, e); i = e; if (j >= 0) block = null; continue; }
      if (q) { m[i] = 's'; if (l[i] === '\\' && q !== '`' && i + 1 < l.length) { m[i + 1] = 's'; i += 2; continue; } if (l[i] === q) q = null; i++; continue; }
      const c = l[i], c2 = l.slice(i, i + 2), c3 = l.slice(i, i + 3);
      if (lang === 'py') {
        if (c === '#') { m.fill('m', i); break; }
        if (c3 === '"""' || c3 === "'''") { block = c3; m.fill('m', i, i + 3); i += 3; continue; }
      } else {
        if (c2 === '//') { m.fill('m', i); break; }
        if (c2 === '/*') { block = '*/'; m.fill('m', i, i + 2); i += 2; continue; }
      }
      if (c === '"' || c === "'" || c === '`') { q = c; m[i] = 's'; i++; continue; }
      i++;
    }
    out.push(m.join(''));
  }
  return out;
}
const navCode = (l, mk) => { let s = ''; for (let j = 0; j < l.length; j++) s += mk[j] === 'c' ? l[j] : ' '; return s; };
function navSplitTop(s) { // 按顶层逗号切分 → [{ text, off }]
  const out = []; let depth = 0, start = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if ('([{<'.includes(c)) depth++; else if (')]}>'.includes(c)) depth--;
    else if (c === ',' && depth === 0) { out.push({ text: s.slice(start, i), off: start }); start = i + 1; }
  }
  out.push({ text: s.slice(start), off: start });
  return out;
}
function navCloseParen(l, i) { let d = 0; for (let j = i; j < l.length; j++) { if (l[j] === '(') d++; else if (l[j] === ')' && --d === 0) return j; } return l.length; }
function navTypeName(s) { // "*order.Order" → { pkg: 'order', name: 'Order' }；去掉指针、切片、泛型
  if (!s) return null;
  s = String(s).trim().replace(/\s*\|\s*(?:None|null|undefined)\b/g, '');
  for (let k = 0, m0; k < 4 && (m0 = s.match(/^(?:typing\.)?(?:list|List|Sequence|Iterable|Iterator|Collection|set|Set|frozenset|FrozenSet|tuple|Tuple|Optional|Awaitable|Array|ReadonlyArray|Promise|Readonly)\s*[\[<]\s*(.*)[\]>]\s*$/)); k++) s = navSplitTop(m0[1])[0].text.trim();
  s = s.replace(/^(?:\*|&|\[\]|\.\.\.)+/, '').replace(/<.*$/, '').trim();
  const m = s.match(/^([A-Za-z_$][\w$]*)(?:\.([A-Za-z_$][\w$]*))?/); if (!m) return null;
  return m[2] ? { pkg: m[1], name: m[2] } : { pkg: null, name: m[1] };
}
const navNorm = s => String(s || '').replace(/\b[A-Za-z_]\w*\./g, '').replace(/\s+/g, '');

/* ---------- 索引 ---------- */
let NAV_IDX = null, NAV_KEY = '';
function navIndex() {
  const files = projFiles().filter(p => navLang(p) && FILES[p] != null);
  const key = S.project + '|' + files.map(p => p + ':' + FILES[p].length).join(',');
  if (NAV_IDX && NAV_KEY === key) return NAV_IDX;
  const X = { files, lines: {}, masks: {}, pkg: {}, imports: {}, decls: [], byPos: new Map(), byName: new Map(), types: new Map(), impls: new Map(), supers: new Map() };
  for (const p of files) {
    const lines = FILES[p].split('\n'), lang = navLang(p);
    X.lines[p] = lines; X.masks[p] = navMasks(lang, lines);
    try { NAV_PARSE[lang](X, p, lines); } catch (e) { console.warn('nav parse', p, e); }
  }
  navLink(X);
  NAV_IDX = X; NAV_KEY = key;
  return X;
}
function navAdd(X, d) {
  d.id = `${d.file}:${d.line}:${d.col}`; d.test = navTest(d.file); d.lang = navLang(d.file);
  X.decls.push(d); X.byPos.set(d.id, d);
  if (!X.byName.has(d.name)) X.byName.set(d.name, []);
  X.byName.get(d.name).push(d);
  return d;
}
function navParams(X, d, params) { // 参数也是可跳转、可查找用法的符号（作用域为函数体）
  d.params = params.map(p => ({ ...p, file: d.file, line: d.line, kind: 'param', fn: d, id: `${d.file}:${d.line}:${p.col}` }));
  d.params.forEach(p => X.byPos.set(p.id, p));
}
function navType(X, pkg, name, decl) {
  const k = pkg + '.' + name;
  let t = X.types.get(k);
  if (!t) X.types.set(k, t = { key: k, pkg, name, decl: null, kind: null, fields: new Map(), methods: new Map(), ifaces: [] });
  if (decl) { t.decl = decl; t.kind = decl.kind; }
  return t;
}
const navPush = (m, k, v) => { if (!m.has(k)) m.set(k, []); if (!m.get(k).includes(v)) m.get(k).push(v); };
function navRel(X, it, t) {
  navPush(X.impls, it.decl.id, t.decl); navPush(X.supers, t.decl.id, it.decl);
  for (const [name, md] of it.methods) { const tm = t.methods.get(name); if (tm && tm !== md) { navPush(X.impls, md.id, tm); navPush(X.supers, tm.id, md); } }
}
const navSigKey = d => (d.params || []).filter(p => !p.recv).map(p => navNorm(p.type)).join(',') + '->' + navNorm(d.rets);
function navLink(X) {
  const types = [...X.types.values()].filter(t => t.decl);
  for (const t of types) {
    if (t.decl.lang === 'go') {
      // Go 的接口是隐式实现：方法名和签名都匹配才算
      if (t.kind === 'interface' || !t.methods.size) continue;
      for (const it of types) {
        if (it.kind !== 'interface' || it.decl.lang !== 'go' || !it.methods.size) continue;
        if ([...it.methods].every(([n, md]) => t.methods.has(n) && navSigKey(t.methods.get(n)) === navSigKey(md))) navRel(X, it, t);
      }
    } else {
      for (const n of t.ifaces) { const it = navFindType(X, { name: n }, t.decl.file); if (it && it !== t) navRel(X, it, t); }
      if (t.decl.lang === 'py' && t.kind !== 'interface' && t.methods.size) for (const it of types) {
        if (!it.decl.protocol || it.decl.lang !== 'py' || !it.methods.size || t.ifaces.includes(it.name)) continue;
        if ([...it.methods.keys()].every(k => t.methods.has(k))) navRel(X, it, t);
      }
    }
  }
}
function navFindType(X, ref, ctxFile) {
  if (!ref) return null;
  if (navLang(ctxFile) === 'go') {
    const t = X.types.get((ref.pkg || X.pkg[ctxFile]) + '.' + ref.name);
    if (t?.decl) return t;
    if (ref.pkg) return null;
    return [...X.types.values()].find(x => x.decl && x.name === ref.name && x.decl.lang === 'go') || null;
  }
  const c = [...X.types.values()].filter(t => t.decl && t.name === ref.name);
  return c.find(t => t.pkg === X.pkg[ctxFile]) || c[0] || null;
}

/* ---------- 解析：Go ---------- */
const NAV_PARSE = {};
function navGoParams(s, base) {
  const parts = navSplitTop(s), out = []; let next = null;
  for (let k = parts.length - 1; k >= 0; k--) {
    const raw = parts[k].text, t = raw.trim(); if (!t) continue;
    const lead = raw.length - raw.trimStart().length, m = t.match(/^([A-Za-z_]\w*)\s+(.+)$/);
    if (m) { next = m[2]; out.unshift({ name: m[1], type: m[2], col: base + parts[k].off + lead }); }
    else if (/^[A-Za-z_]\w*$/.test(t) && next) out.unshift({ name: t, type: next, col: base + parts[k].off + lead });
  }
  return out;
}
function navGoSig(l, nameEnd) { // → { params, rets, ret }
  const open = l.indexOf('(', nameEnd), close = navCloseParen(l, open);
  const rets = l.slice(close + 1).replace(/\{.*$/, '').trim();
  const ret = (rets.startsWith('(') ? rets.slice(1).split(',')[0] : rets).trim() || null;
  return { params: navGoParams(l.slice(open + 1, close), open + 1), rets, ret };
}
function navBraceEnd(lines, mask, i, top) { // 函数结束行（1 起）：同一行闭合，或之后第一个顶格的 }
  const l = lines[i], mk = mask[i]; let d = 0, opened = false;
  for (let j = 0; j < l.length; j++) if (mk[j] === 'c') { if (l[j] === '{') { d++; opened = true; } else if (l[j] === '}') d--; }
  if (opened && d === 0) return i + 1;
  for (let k = i + 1; k < lines.length; k++) if (top.test(lines[k])) return k + 1;
  return lines.length;
}
NAV_PARSE.go = (X, file, lines) => {
  const mask = X.masks[file], imports = new Map();
  let pkg = 'main', block = null, bt = null, inImport = false, inConst = false;
  X.pkg[file] = pkg; X.imports[file] = imports;
  lines.forEach((l, i) => {
    const n = i + 1; let m;
    if (block) {
      if (/^\}/.test(l)) { bt.decl.end = n; block = null; return; }
      if (block === 'interface' && (m = l.match(/^\s+([A-Za-z_]\w*)\s*\(/))) {
        const col = l.indexOf(m[1]), sg = navGoSig(l, col + m[1].length);
        const d = navAdd(X, { name: m[1], kind: 'imethod', owner: bt.name, file, line: n, col, end: n, ret: sg.ret, rets: sg.rets, sig: l.trim() });
        navParams(X, d, sg.params); bt.methods.set(m[1], d);
      } else if (block === 'struct' && (m = l.match(/^\s+([A-Za-z_]\w*)\s+([^\s`]+)/)) && mask[i][l.indexOf(m[1])] === 'c') {
        bt.fields.set(m[1], navAdd(X, { name: m[1], kind: 'field', owner: bt.name, file, line: n, col: l.indexOf(m[1]), end: n, type: m[2], sig: l.trim().replace(/\s*`.*`$/, '') }));
      }
      return;
    }
    if (inImport) { if (/^\)/.test(l)) inImport = false; else if ((m = l.match(/^\s*(\w+\s+)?"([^"]+)"/))) imports.set((m[1] || '').trim() || m[2].split('/').pop(), m[2]); return; }
    if (inConst) { if (/^\)/.test(l)) inConst = false; else if ((m = l.match(/^\s+([A-Za-z_]\w*)\b/))) navAdd(X, { name: m[1], kind: 'const', file, line: n, col: l.indexOf(m[1]), end: n, sig: l.trim() }); return; }
    if ((m = l.match(/^package\s+(\w+)/))) { pkg = X.pkg[file] = m[1]; return; }
    if (/^import\s*\($/.test(l)) { inImport = true; return; }
    if ((m = l.match(/^import\s+(\w+\s+)?"([^"]+)"/))) { imports.set((m[1] || '').trim() || m[2].split('/').pop(), m[2]); return; }
    if (/^const\s*\($/.test(l)) { inConst = true; return; }
    if ((m = l.match(/^func\s+(?:\((\w+)\s+(\*?)(\w+)\)\s*)?([A-Za-z_]\w*)\s*\(/))) {
      const name = m[4], col = m[0].lastIndexOf(name), sg = navGoSig(l, col + name.length);
      const d = navAdd(X, { name, kind: m[3] ? 'method' : 'func', owner: m[3] || null, ptr: m[2] === '*', file, line: n, col, ret: sg.ret, rets: sg.rets, sig: l.replace(/\s*\{.*$/, '').trim() });
      d.end = navBraceEnd(lines, mask, i, /^\}/);
      navParams(X, d, [...(m[1] ? [{ name: m[1], type: m[2] + m[3], col: l.indexOf(m[1]), recv: true }] : []), ...sg.params]);
      if (m[3]) navType(X, pkg, m[3]).methods.set(name, d);
      return;
    }
    if ((m = l.match(/^type\s+([A-Za-z_]\w*)\s+(interface|struct)\s*\{(.*)$/))) {
      const t = navType(X, pkg, m[1], navAdd(X, { name: m[1], kind: m[2], file, line: n, col: l.indexOf(m[1]), sig: l.replace(/\s*\{.*$/, '').trim() }));
      if (m[3].includes('}')) { // 单行：type memStore struct{ saved []*Result }
        t.decl.end = n;
        if (m[2] === 'struct') m[3].slice(0, m[3].indexOf('}')).split(';').forEach(part => {
          const fm = part.match(/^\s*([A-Za-z_]\w*)\s+(\S+)/);
          if (fm) t.fields.set(fm[1], navAdd(X, { name: fm[1], kind: 'field', owner: m[1], file, line: n, col: l.indexOf(fm[1], l.indexOf('{')), end: n, type: fm[2], sig: part.trim() }));
        });
      } else { block = m[2]; bt = t; }
      return;
    }
    if ((m = l.match(/^type\s+([A-Za-z_]\w*)\s+(\S+)/))) { navType(X, pkg, m[1], navAdd(X, { name: m[1], kind: 'type', file, line: n, col: l.indexOf(m[1]), end: n, type: m[2], sig: l.trim() })); return; }
    if ((m = l.match(/^(var|const)\s+([A-Za-z_]\w*)/))) navAdd(X, { name: m[2], kind: m[1], file, line: n, col: l.indexOf(m[2], m[1].length), end: n, sig: l.trim() });
  });
};

/* ---------- 解析：Java ---------- */
function navJavaParams(code, open) {
  const close = navCloseParen(code, open);
  return navSplitTop(code.slice(open + 1, close)).map(p => {
    const s = p.text.replace(/@\w+(?:\([^)]*\))?/g, ' ').replace(/\bfinal\s+/, ' ').trim();
    const pm = s.match(/^(.+?)\s+([A-Za-z_]\w*)$/); if (!pm) return null;
    return { name: pm[2], type: pm[1], col: open + 1 + p.off + p.text.lastIndexOf(pm[2]) };
  }).filter(Boolean);
}
NAV_PARSE.java = (X, file, lines) => {
  const mask = X.masks[file]; let pkg = '', t = null, depth = 0, open = null, cls = null;
  lines.forEach((l, i) => {
    const n = i + 1, code = navCode(l, mask[i]); let m;
    if ((m = code.match(/^\s*package\s+([\w.]+)\s*;/))) pkg = m[1];
    X.pkg[file] = pkg;
    if (depth === 0 && (m = code.match(/^\s*(?:@\w+(?:\([^)]*\))?\s+)*(?:(?:public|protected|private|abstract|final|static|sealed)\s+)*(class|interface|record|enum)\s+([A-Za-z_]\w*)/))) {
      const kind = m[1], name = m[2], col = code.indexOf(name, code.indexOf(kind) + kind.length);
      const d = navAdd(X, { name, kind, file, line: n, col, sig: l.trim().replace(/\s*\{\s*$/, '') });
      t = navType(X, pkg, name, d); cls = d;
      for (const g of [code.match(/\bimplements\s+([\w\s,<>.]+?)\s*\{/), code.match(/\bextends\s+([\w\s,<>.]+?)\s*(?:implements\b|\{)/)])
        if (g) navSplitTop(g[1]).forEach(x => { const tn = navTypeName(x.text); if (tn) t.ifaces.push(tn.name); });
      if (kind === 'record') { // 记录组件 = 访问器方法
        const o = code.indexOf('(', col), c = navCloseParen(code, o);
        navSplitTop(code.slice(o + 1, c)).forEach(p => {
          const pm = p.text.trim().match(/^(.+?)\s+([A-Za-z_]\w*)$/); if (!pm) return;
          t.methods.set(pm[2], navAdd(X, { name: pm[2], kind: 'method', owner: name, file, line: n, col: o + 1 + p.off + p.text.lastIndexOf(pm[2]), end: n, ret: pm[1], params: [], sig: `${pm[1]} ${pm[2]}()` }));
        });
      }
    } else if (t && depth === 1) {
      if ((m = code.match(/^\s*(?:@\w+(?:\([^)]*\))?\s+)*((?:(?:public|protected|private|static|final|abstract|default|synchronized|native)\s+)*)(?:<[^>]+>\s+)?([\w<>\[\],.? ]+?)\s+([A-Za-z_]\w*)\s*\(/)) && !NAV_KW.has(m[3]) && !['return', 'new', 'else', 'throw'].includes(m[2].trim())) {
        const name = m[3], col = code.search(new RegExp(`\\b${name}\\s*\\(`)), o = code.indexOf('(', col);
        const d = navAdd(X, { name, kind: t.kind === 'interface' && !/\bdefault\b/.test(m[1]) ? 'imethod' : 'method', owner: t.name, file, line: n, col, ret: m[2].trim(), sig: l.trim().replace(/\s*\{\s*$/, '') });
        navParams(X, d, navJavaParams(code, o)); t.methods.set(name, d);
        if (/\)\s*(?:throws[^;{]*)?;\s*$/.test(code)) d.end = n; else open = { d, depth: 1 };
      } else if ((m = code.match(/^\s*(?:(?:public|protected|private)\s+)?([A-Za-z_]\w*)\s*\(/)) && m[1] === t.name) {
        const col = code.indexOf(m[1]), d = navAdd(X, { name: m[1], kind: 'ctor', owner: t.name, file, line: n, col, sig: l.trim().replace(/\s*\{\s*$/, '') });
        navParams(X, d, navJavaParams(code, code.indexOf('(', col))); open = { d, depth: 1 };
      } else if ((m = code.match(/^\s*(?:(?:public|protected|private|static|final|transient|volatile)\s+)*([\w<>\[\],.? ]+?)\s+([A-Za-z_]\w*)\s*(?:=(?!=)|;)/)) && !NAV_KW.has(m[2]) && m[1].trim() !== 'return') {
        t.fields.set(m[2], navAdd(X, { name: m[2], kind: 'field', owner: t.name, file, line: n, col: code.search(new RegExp(`\\b${m[2]}\\s*(?:=|;)`)), end: n, type: m[1].trim(), sig: l.trim() }));
      }
    }
    for (const ch of code) {
      if (ch === '{') depth++;
      else if (ch === '}') { depth--; if (open && depth === open.depth) { open.d.end = n; open = null; } if (cls && depth === 0) { cls.end = n; cls = null; } }
    }
  });
};

/* ---------- 解析：Python ---------- */
function navPyEnd(lines, i) { const ind = lines[i].match(/^\s*/)[0].length; for (let k = i + 1; k < lines.length; k++) { const l = lines[k]; if (l.trim() && l.match(/^\s*/)[0].length <= ind) return k; } return lines.length; }
const NAV_PY_ABSTRACT = new Set(['ABC', 'Protocol', 'ABCMeta']);
NAV_PARSE.py = (X, file, lines) => {
  const pkg = navDirOf(file), mask = X.masks[file]; X.pkg[file] = pkg; let cls = null, fn = null, bodyInd = null;
  const decoratedAbstract = i => { for (let k = i - 1; k >= 0 && /^\s*@/.test(lines[k]); k--) if (/@(?:abc\.)?abstractmethod\b/.test(lines[k])) return true; return false; };
  const addField = (name, type, n, col, l) => {
    if (!cls || cls.fields.has(name)) return;
    cls.fields.set(name, navAdd(X, { name, kind: 'field', owner: cls.name, file, line: n, col, end: n, type: type || null, sig: l.trim() }));
  };
  lines.forEach((l, i) => {
    const n = i + 1, ind = l.match(/^\s*/)[0].length; let m;
    if (cls && ind === 0 && l.trim()) { cls = null; fn = null; bodyInd = null; }
    if (fn && l.trim() && ind <= fn.ind) fn = null;
    if ((m = l.match(/^class\s+([A-Za-z_]\w*)\s*(?:\(([^)]*)\))?/))) {
      const bases = m[2] ? navSplitTop(m[2]).map(x => x.text.trim()).filter(x => x && !/=/.test(x)) : [];
      const abstract = /\bmetaclass\s*=\s*(?:abc\.)?ABCMeta\b/.test(m[2] || '') || bases.some(b => NAV_PY_ABSTRACT.has(navTypeName(b)?.name));
      const proto = bases.some(b => navTypeName(b)?.name === 'Protocol');
      const d = navAdd(X, { name: m[1], kind: proto ? 'interface' : 'class', abstract, protocol: proto, file, line: n, col: l.indexOf(m[1]), sig: l.trim().replace(/:\s*$/, '') });
      d.end = navPyEnd(lines, i); cls = navType(X, pkg, m[1], d); fn = null; bodyInd = null;
      bases.forEach(b => { const tn = navTypeName(b); if (tn && !NAV_PY_ABSTRACT.has(tn.name) && tn.name !== 'object') cls.ifaces.push(tn.name); });
      return;
    }
    if (cls && bodyInd == null && l.trim() && ind > 0) bodyInd = ind;
    if ((m = l.match(/^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/))) {
      const inCls = cls && ind > 0, col = l.indexOf(m[1], l.indexOf('def') + 3), o = l.indexOf('(', col);
      const kind = !inCls ? 'func' : cls.decl.protocol || (cls.decl.abstract && decoratedAbstract(i)) ? 'imethod' : 'method';
      const d = navAdd(X, { name: m[1], kind, owner: inCls ? cls.name : null, inProto: !!(inCls && cls.decl.protocol), file, line: n, col, sig: l.trim().replace(/:\s*$/, '') });
      fn = { d, ind };
      d.end = navPyEnd(lines, i); d.ret = (l.match(/->\s*([\w.\[\]]+)/) || [])[1] || null;
      navParams(X, d, navSplitTop(l.slice(o + 1, navCloseParen(l, o))).map(p => {
        const pm = p.text.match(/^\s*\*{0,2}([A-Za-z_]\w*)\s*(?::\s*([^=]+))?/);
        return pm && !['self', 'cls'].includes(pm[1]) ? { name: pm[1], type: pm[2]?.trim() || null, col: o + 1 + p.off + p.text.indexOf(pm[1]) } : null;
      }).filter(Boolean));
      if (inCls) cls.methods.set(m[1], d);
      return;
    }
    if (cls && !fn && ind === bodyInd && (m = l.match(/^\s+([A-Za-z_]\w*)\s*:\s*([^=]+?)\s*(?:=.*)?$/)) && mask[i][ind] === 'c') addField(m[1], m[2], n, ind, l);
    if (cls && fn && (m = l.match(/^\s*self\.([A-Za-z_]\w*)\s*(?::\s*([^=]+?))?\s*=(?!=)\s*([A-Za-z_]\w*)?/))) {
      const p = m[3] && (fn.d.params || []).find(x => x.name === m[3]);
      addField(m[1], m[2] || p?.type, n, l.indexOf(m[1], l.indexOf('self.') + 5), l);
      return;
    }
    if (ind === 0 && (m = l.match(/^([A-Za-z_]\w*)\s*(?::[^=]+)?=(?!=)/))) navAdd(X, { name: m[1], kind: /^[A-Z0-9_]+$/.test(m[1]) ? 'const' : 'var', file, line: n, col: 0, end: n, sig: l.trim() });
  });
};

/* ---------- 解析：TypeScript / JavaScript ---------- */
NAV_PARSE.ts = (X, file, lines) => {
  const pkg = navDirOf(file), mask = X.masks[file]; X.pkg[file] = pkg;
  let t = null, depth = 0, open = null, cls = null;
  lines.forEach((l, i) => {
    const n = i + 1, code = navCode(l, mask[i]); let m;
    const fnAt = (name, col, kind, owner) => {
      const o = code.indexOf('(', col), d = navAdd(X, { name, kind, owner, file, line: n, col, sig: l.trim().replace(/\s*\{\s*$/, '') });
      d.ret = (code.slice(navCloseParen(code, o) + 1).match(/^\s*:\s*([\w.<>\[\]]+)/) || [])[1] || null;
      navParams(X, d, o < 0 ? [] : navSplitTop(code.slice(o + 1, navCloseParen(code, o))).map(p => {
        const pm = p.text.match(/^\s*((?:(?:public|private|protected|readonly|override)\s+)*)(?:\.\.\.)?([A-Za-z_$][\w$]*)\??\s*(?::\s*([^=]+))?/);
        if (!pm) return null;
        const col = o + 1 + p.off + p.text.indexOf(pm[2], pm[1].length), type = pm[3]?.trim() || null;
        // 构造函数参数属性：constructor(private readonly api: RefundApi) 同时声明了字段 this.api
        if (kind === 'ctor' && pm[1].trim() && t && !t.fields.has(pm[2])) t.fields.set(pm[2], navAdd(X, { name: pm[2], kind: 'field', owner, file, line: n, col, end: n, type, sig: p.text.trim() }));
        return { name: pm[2], type, col };
      }).filter(Boolean));
      open = { d, depth }; return d;
    };
    if (depth === 0) {
      if ((m = code.match(/^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?(class|interface)\s+([A-Za-z_$][\w$]*)/))) {
        const d = navAdd(X, { name: m[2], kind: m[1], file, line: n, col: code.indexOf(m[2], code.indexOf(m[1]) + m[1].length), sig: l.trim().replace(/\s*\{\s*$/, '') });
        t = navType(X, pkg, m[2], d); cls = d;
        const g = code.match(/\b(?:implements|extends)\s+([\w\s,<>.]+?)\s*\{/); if (g) navSplitTop(g[1]).forEach(x => { const tn = navTypeName(x.text.replace(/^\s*(?:implements|extends)\s+/, '')); if (tn) t.ifaces.push(tn.name); });
      } else if ((m = code.match(/^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)\s*\(/))) fnAt(m[1], code.indexOf(m[1], code.indexOf('function') + 8), 'func', null);
      else if ((m = code.match(/^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(.*)$/))) {
        const col = code.search(new RegExp(`\\b${m[1].replace('$', '\\$')}\\b`));
        if (/^(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::[^=]+)?=>|^(?:async\s+)?function\b/.test(m[2])) fnAt(m[1], col, 'func', null);
        else navAdd(X, { name: m[1], kind: 'var', file, line: n, col, end: n, sig: l.trim() });
      } else if ((m = code.match(/^\s*(?:export\s+)?type\s+([A-Za-z_$][\w$]*)/))) navType(X, pkg, m[1], navAdd(X, { name: m[1], kind: 'type', file, line: n, col: code.indexOf(m[1], code.indexOf('type') + 4), end: n, sig: l.trim() }));
    } else if (t && depth === 1 && (m = code.match(/^\s*(?:(?:public|private|protected|static|async|readonly|abstract|override)\s+)*([A-Za-z_$][\w$]*)\s*\(/)) && !NAV_KW.has(m[1])) {
      t.methods.set(m[1], fnAt(m[1], code.indexOf(m[1]), m[1] === 'constructor' ? 'ctor' : t.kind === 'interface' ? 'imethod' : 'method', t.name));
    } else if (t && depth === 1 && (m = code.match(/^\s*(?:(?:public|private|protected|static|readonly|declare|override)\s+)*([A-Za-z_$][\w$]*)[?!]?\s*:\s*([^=;]+?)\s*(?:[=;].*)?$/)) && !NAV_KW.has(m[1]) && !t.fields.has(m[1])) {
      t.fields.set(m[1], navAdd(X, { name: m[1], kind: 'field', owner: t.name, file, line: n, col: code.indexOf(m[1]), end: n, type: m[2], sig: l.trim() }));
    }
    const d0 = depth;
    for (const ch of code) {
      if (ch === '{') depth++;
      else if (ch === '}') { depth--; if (open && depth === open.depth) { open.d.end = n; open = null; } if (cls && depth === 0) { cls.end = n; cls = null; t = null; } }
    }
    if (open && open.d.line === n && depth === d0 && !/\{/.test(code)) { open.d.end = n; open = null; } // 单行箭头函数
  });
};

/* ---------- 作用域与类型推断 ---------- */
function navEnclosing(X, file, line) { // 最内层的函数 / 方法（「当前方法」）
  let best = null;
  for (const d of X.decls) if (d.file === file && NAV_CALLABLE.has(d.kind) && d.end && d.line <= line && line <= d.end && (!best || d.line > best.line)) best = d;
  return best;
}
function navOwnerType(X, file, line) {
  if (navLang(file) === 'go') { const f = navEnclosing(X, file, line); return f?.owner ? X.types.get(X.pkg[file] + '.' + f.owner) || null : null; }
  let best = null;
  for (const t of X.types.values()) if (t.decl && t.decl.file === file && t.decl.line <= line && (!t.decl.end || line <= t.decl.end) && (!best || t.decl.line > best.decl.line)) best = t;
  return best;
}
const NAV_LOCALS = {
  go: l => {
    const out = []; let m;
    if ((m = l.match(/^(\s*(?:if\s+|for\s+)?)((?:\w+\s*,\s*)*\w+)\s*:=\s*(.*)$/))) {
      let off = m[1].length; const rhs = m[3];
      m[2].split(',').map(s => s.trim()).forEach((name, k) => { const col = l.indexOf(name, off); off = col + name.length; if (name !== '_') out.push({ name, col, rhs: k === 0 || /^range\b/.test(rhs) ? rhs : null }); });
    }
    if ((m = l.match(/^\s*var\s+([A-Za-z_]\w*)\s+([\w.*\[\]]+)/))) out.push({ name: m[1], col: l.indexOf(m[1], l.indexOf('var') + 3), type: m[2] });
    return out;
  },
  java: l => {
    const out = []; let m;
    if ((m = l.match(/^\s*(?:final\s+)?([A-Za-z_][\w<>\[\],.? ]*?)\s+([A-Za-z_]\w*)\s*=(?!=)\s*(.*)$/)) && !['return', 'throw', 'else'].includes(m[1].trim()) && !NAV_KW.has(m[2]))
      out.push({ name: m[2], col: l.search(new RegExp(`\\b${m[2]}\\s*=`)), type: m[1].trim() === 'var' ? null : m[1].trim(), rhs: m[3] });
    if ((m = l.match(/for\s*\(\s*(?:final\s+)?([\w<>\[\],.? ]+?)\s+([A-Za-z_]\w*)\s*:/))) out.push({ name: m[2], col: l.indexOf(m[2], l.indexOf(m[1]) + m[1].length), type: m[1] });
    return out;
  },
  py: l => {
    let m = l.match(/^\s*(?:async\s+)?for\s+([A-Za-z_]\w*)\s+in\s+([\w.]+)\s*:/);
    if (m) return [{ name: m[1], col: l.indexOf(m[1], l.indexOf('for') + 3), rhs: 'range ' + m[2] }];
    m = l.match(/^(\s*)([A-Za-z_]\w*)\s*(?::\s*([^=]+))?=(?!=)\s*(.*)$/); return m ? [{ name: m[2], col: m[1].length, type: m[3]?.trim() || null, rhs: m[4] }] : [];
  },
  ts: l => {
    let m = l.match(/for\s*\(\s*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s+of\s+([\w$.]+)\s*\)/);
    if (m) return [{ name: m[1], col: l.indexOf(m[1], l.indexOf('for') + 3), rhs: 'range ' + m[2] }];
    m = l.match(/^\s*(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::\s*([^=]+))?=\s*(.*)$/); return m ? [{ name: m[1], col: l.indexOf(m[1], l.search(/\b(?:const|let|var)\b/) + 3), type: m[2]?.trim() || null, rhs: m[3] }] : [];
  },
};
function navScope(X, file, line) { // 光标处可见的参数和局部变量（取光标之前最近的定义）
  const f = navEnclosing(X, file, line), vars = new Map(); if (!f) return { f, vars };
  for (const p of f.params || []) vars.set(p.name, p);
  const lines = X.lines[file], masks = X.masks[file], parse = NAV_LOCALS[navLang(file)];
  for (let i = f.line; i < Math.min(line, f.end); i++) {
    for (const v of parse(lines[i])) if (v.col >= 0 && masks[i][v.col] === 'c') vars.set(v.name, { ...v, file, line: i + 1, kind: 'local', fn: f, id: `${file}:${i + 1}:${v.col}` });
  }
  return { f, vars };
}
const navScopeOf = d => d.fn ? [d.fn.line, d.fn.end] : [d.line, d.line];
function navRefType(X, ref, ctxFile) { if (!ref) return null; return navFindType(X, ref, ctxFile) || 'ext'; }
function navMember(X, t, name, seen = new Set()) {
  if (!t || t === 'ext' || seen.has(t.key)) return null; seen.add(t.key);
  const m = t.methods.get(name) || t.fields.get(name); if (m) return m;
  for (const n of t.ifaces) { const r = navMember(X, navFindType(X, { name: n }, t.decl?.file || ''), name, seen); if (r) return r; }
  return null;
}
function navPkgMember(X, pkg, name) { return (X.byName.get(name) || []).find(d => d.lang === 'go' && X.pkg[d.file] === pkg && !NAV_MEMBER.has(d.kind)) || null; }
function navTypeOfDecl(X, d) { // 声明的「类型」：字段 / 变量的类型，函数的返回类型，类型本身
  if (!d) return null;
  if (NAV_TYPE.has(d.kind)) return navFindType(X, { name: d.name, pkg: d.lang === 'go' ? X.pkg[d.file] : null }, d.file);
  if (d.kind === 'local' && !d.type) return d.rhs ? navRhsType(X, d.file, d.line, d.rhs, 0) : null;
  return navRefType(X, navTypeName(d.type || d.ret), d.file);
}
function navNameType(X, file, line, name, depth) {
  const lang = navLang(file);
  if ((name === 'this' && lang !== 'py') || (name === 'self' && lang === 'py')) return navOwnerType(X, file, line);
  const v = navScope(X, file, line).vars.get(name);
  if (v) return v.type ? navRefType(X, navTypeName(v.type), file) : v.rhs ? navRhsType(X, file, v.line, v.rhs, depth + 1) : null;
  if (lang !== 'go') { const ot = navOwnerType(X, file, line), fd = ot && ot.fields.get(name); if (fd) return navRefType(X, navTypeName(fd.type), fd.file); }
  if (lang === 'go' && X.imports[file]?.has(name)) return { pkgRef: name };
  const c = (X.byName.get(name) || []).filter(d => d.lang === lang && !NAV_MEMBER.has(d.kind) && !NAV_CALLABLE.has(d.kind));
  const d = c.find(x => x.file === file) || c.find(x => X.pkg[x.file] === X.pkg[file]) || c[0];
  return d ? NAV_TYPE.has(d.kind) ? navTypeOfDecl(X, d) : navRefType(X, navTypeName(d.type), d.file) : null;
}
function navExprType(X, file, line, chain, depth = 0) {
  if (depth > 8) return null;
  const parts = chain.split('.').map(p => p.replace(/\(\)$/, ''));
  let t = navNameType(X, file, line, parts[0], depth);
  for (let k = 1; k < parts.length; k++) {
    if (!t || t === 'ext') return t;
    if (t.pkgRef) { const d = navPkgMember(X, t.pkgRef, parts[k]); if (!d) return 'ext'; t = navTypeOfDecl(X, d); continue; }
    const mb = navMember(X, t, parts[k]); if (!mb) return 'ext';
    t = navRefType(X, navTypeName(mb.kind === 'field' ? mb.type : mb.ret), mb.file);
  }
  return t;
}
function navCallee(X, file, line, chain, depth) {
  const parts = chain.split('.'), last = parts.pop();
  if (!parts.length) {
    const c = (X.byName.get(last) || []).filter(d => d.lang === navLang(file) && (d.kind === 'func' || NAV_TYPE.has(d.kind)));
    return c.find(d => X.pkg[d.file] === X.pkg[file]) || c[0] || null;
  }
  const t = navExprType(X, file, line, parts.join('.'), depth);
  if (!t || t === 'ext') return null;
  return t.pkgRef ? navPkgMember(X, t.pkgRef, last) : navMember(X, t, last);
}
function navRhsType(X, file, line, rhs, depth) {
  if (depth > 8) return null;
  rhs = String(rhs).trim(); let m;
  if ((m = rhs.match(/^range\s+([\w.]+)/))) return navExprType(X, file, line, m[1], depth + 1);
  if ((m = rhs.match(/^new\s+([\w.]+)/)) || (m = rhs.match(/^&?([\w.]+)\s*\{/))) return navRefType(X, navTypeName(m[1]), file);
  if ((m = rhs.match(/^(?:await\s+)?([\w.]+)\s*\(/))) {
    const d = navCallee(X, file, line, m[1], depth + 1); if (!d) return null;
    return NAV_TYPE.has(d.kind) ? navTypeOfDecl(X, d) : d.ret ? navRefType(X, navTypeName(d.ret), d.file) : null;
  }
  return null;
}

/* ---------- 解析光标处的符号 ---------- */
function navWordAt(text, col) {
  const re = /[A-Za-z_$][\w$]*/g; let m;
  while ((m = re.exec(text))) if (col >= m.index && col <= m.index + m[0].length) return { word: m[0], start: m.index, end: m.index + m[0].length };
  return null;
}
function navAt(file, line, col) {
  const X = navIndex(), text = X.lines[file]?.[line - 1]; if (text == null) return null;
  const w = navWordAt(text, col); if (!w) return null;
  const c = X.masks[file][line - 1][w.start];
  const r = { ...w, file, line, ctx: c === 'm' ? 'comment' : c === 's' ? 'string' : 'code' };
  if (c !== 'c') return r;
  const d0 = X.byPos.get(`${file}:${line}:${w.start}`);
  if (d0) return { ...r, decl: d0, atDecl: true };
  if (NAV_KW.has(w.word)) return r;
  const d = navResolve(X, file, line, w);
  return d ? { ...r, decl: d, atDecl: d.file === file && d.line === line && d.col === w.start } : r;
}
function navResolve(X, file, line, w) {
  const text = X.lines[file][line - 1], before = text.slice(0, w.start), lang = navLang(file);
  if (/\.\s*$/.test(before)) { // 成员访问：先推断左侧表达式的类型
    const sel = before.match(/((?:[A-Za-z_$][\w$]*(?:\(\))?\.)*[A-Za-z_$][\w$]*(?:\(\))?)\.\s*$/);
    if (sel) {
      const t = navExprType(X, file, line, sel[1]);
      if (t && t !== 'ext') { const m = t.pkgRef ? navPkgMember(X, t.pkgRef, w.word) : navMember(X, t, w.word); if (m || lang === 'go' || lang === 'java') return m; }
      else if (lang === 'go' || lang === 'java') return null; // 项目外的类型（标准库、依赖）：不猜
    }
    if (lang === 'go' || lang === 'java') return null;
    const c = (X.byName.get(w.word) || []).filter(d => d.lang === lang && NAV_MEMBER.has(d.kind));
    return c.length === 1 ? c[0] : null;
  }
  const v = navScope(X, file, line).vars.get(w.word); if (v) return v;
  if (lang !== 'go') { const m = navMember(X, navOwnerType(X, file, line), w.word); if (m) return m; }
  const c = (X.byName.get(w.word) || []).filter(d => d.lang === lang && !NAV_MEMBER.has(d.kind));
  const same = lang === 'go' ? c.filter(d => X.pkg[d.file] === X.pkg[file]) : c;
  const pool = same.length ? same : c;
  return pool.find(d => d.file === file) || pool.find(d => navDirOf(d.file) === navDirOf(file)) || pool[0] || null;
}

/* ---------- 用法 / 实现 / 超方法 ---------- */
const navAccess = (l, e) => /^\s*\(/.test(l.slice(e)) ? 'call' : /^\s*(?:[-+*\/%|&^]?=(?!=)|:=)/.test(l.slice(e)) ? 'write' : 'read';
function navUsages(decl, onlyFile) {
  const X = navIndex(), out = [], local = decl.kind === 'local' || decl.kind === 'param';
  const re = new RegExp(`(?<![\\w$])${decl.name.replace(/\$/g, '\\$')}(?![\\w$])`, 'g');
  const impls = new Set((X.impls.get(decl.id) || []).map(d => d.id));
  const files = local ? [decl.file] : X.files.filter(p => navLang(p) === decl.lang && (!onlyFile || p === onlyFile));
  for (const p of files) {
    const lines = X.lines[p], masks = X.masks[p], [a, b] = local ? navScopeOf(decl) : [1, lines.length], test = navTest(p);
    for (let i = a - 1; i < b; i++) {
      const l = lines[i]; re.lastIndex = 0; let m;
      while ((m = re.exec(l))) {
        const col = m.index, c = masks[i][col], u = { file: p, line: i + 1, col, len: decl.name.length, text: l, test };
        if (c === 'm' || c === 's') { if (!local) out.push({ ...u, kind: c === 'm' ? 'comment' : 'string' }); continue; }
        const r = navAt(p, i + 1, col); if (!r?.decl) continue;
        if (r.decl.id === decl.id) { if (!r.atDecl) out.push({ ...u, kind: test ? 'test' : 'code', access: navAccess(l, col + decl.name.length) }); }
        else if (r.atDecl && impls.has(r.decl.id)) out.push({ ...u, kind: 'impl', decl: r.decl });
        else if (!r.atDecl && impls.has(r.decl.id)) out.push({ ...u, kind: test ? 'test' : 'code', access: navAccess(l, col + decl.name.length), via: r.decl });
      }
    }
  }
  return out;
}
const navImpls = d => (navIndex().impls.get(d.id) || []).slice().sort((a, b) => a.test - b.test || a.file.localeCompare(b.file) || a.line - b.line);
const navSupers = d => (navIndex().supers.get(d.id) || []).slice();
function navBase(d) { // 实现方法 → 被实现的接口方法 / 基方法（GoLand / IDEA 默认按基方法查找用法）
  if (!d || !NAV_CALLABLE.has(d.kind)) return d;
  const sup = navSupers(d).filter(x => NAV_CALLABLE.has(x.kind));
  return sup.length ? sup.sort((a, b) => a.test - b.test)[0] : d;
}
function navLabel(d) {
  if (!d) return '';
  if (d.lang === 'go') {
    if (d.kind === 'method') return `(${d.ptr ? '*' : ''}${d.owner}).${d.name}`;
    if (d.kind === 'imethod' || d.kind === 'field') return `${d.owner}.${d.name}`;
    return d.name;
  }
  if (NAV_MEMBER.has(d.kind)) return `${d.owner}.${d.name}${d.kind === 'field' ? '' : '()'}`;
  return d.name;
}
function navWhere(d) { const X = navIndex(); return `${(d.lang === 'go' || d.lang === 'java') && X.pkg[d.file] ? X.pkg[d.file] : navDirOf(d.file) || '.'} · ${base(d.file)}:${d.line}`; }
const navTag = (txt, cls) => `<span class="nav-tag t-${cls}">${txt}</span>`;
const NAV_UKIND = { impl: ['实现', 'impl', 'circle-arrow-up'], code: ['生产代码', 'code', 'code-xml'], test: ['测试', 'test', 'flask-conical'], comment: ['注释', 'comment', 'message-square-text'], string: ['字符串', 'string', 'quote'] };
// 在高亮后的 HTML 中按纯文本偏移插入 <mark>（遇到标签时先闭合再重开，保证嵌套合法）
function navMarkHTML(html, start, len) {
  let out = '', pos = 0, i = 0, open = false;
  const OPEN = '<mark class="nu-hit">';
  while (i < html.length) {
    if (!open && pos === start && len > 0) { out += OPEN; open = true; }
    if (open && pos === start + len) { out += '</mark>'; open = false; start = -1; }
    const c = html[i];
    if (c === '<') { const j = html.indexOf('>', i); out += open ? '</mark>' + html.slice(i, j + 1) + OPEN : html.slice(i, j + 1); i = j + 1; continue; }
    if (c === '&') { const j = html.indexOf(';', i); out += html.slice(i, j + 1); i = j + 1; pos++; continue; }
    out += c; i++; pos++;
  }
  return open ? out + '</mark>' : out;
}
function navLineHTML(u, trim = true) {
  const lead = trim ? u.text.match(/^\s*/)[0].length : 0;
  return navMarkHTML(hlLine(u.text.slice(lead), langOf(u.file)) || ' ', u.col - lead, u.len);
}

/* ---------- 编辑器内的位置：列 ↔ DOM ---------- */
Object.assign(S, { navFwd: [], cursorCol: null, navFilter: { test: true, text: true } });
const NAV_TXT = { acceptNode: n => n.parentElement.closest('.inl, .blame') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT };
function navRange(line, col, len, root = $('#codeView')) {
  const src = root?.querySelector(`.ln[data-line="${line}"] .src`); if (!src) return null;
  const w = document.createTreeWalker(src, NodeFilter.SHOW_TEXT, NAV_TXT), r = document.createRange();
  let pos = 0, started = false, n;
  while ((n = w.nextNode())) {
    const L = n.length;
    if (!started && col < pos + L) { r.setStart(n, col - pos); started = true; }
    if (started && col + len <= pos + L) { r.setEnd(n, col + len - pos); return r; }
    pos += L;
  }
  return null;
}
function navColAt(e, ln) { // 鼠标位置 → 行内列号（不含行尾的内联值 / blame）
  const src = ln?.querySelector('.src'); if (!src) return null;
  let node, off;
  if (document.caretRangeFromPoint) { const r = document.caretRangeFromPoint(e.clientX, e.clientY); if (r) { node = r.startContainer; off = r.startOffset; } }
  else if (document.caretPositionFromPoint) { const p = document.caretPositionFromPoint(e.clientX, e.clientY); if (p) { node = p.offsetNode; off = p.offset; } }
  if (!node || !src.contains(node) || node.nodeType !== 3) return null;
  const w = document.createTreeWalker(src, NodeFilter.SHOW_TEXT, NAV_TXT); let pos = 0, n;
  while ((n = w.nextNode())) { if (n === node) return pos + off; pos += n.length; }
  return null;
}
function navWordUnder(e) { // 鼠标正下方的单词（必须真的压在单词上，而不是行尾空白）
  const ln = e.target.closest?.('#codeView .ln'); if (!ln || e.target.closest('.gut, .inl, .blame')) return null;
  const line = +ln.dataset.line, col = navColAt(e, ln); if (col == null) return null;
  const text = navIndex().lines[S.activeFile]?.[line - 1]; if (text == null) return null;
  const w = navWordAt(text, col); if (!w) return null;
  const rg = navRange(line, w.start, w.end - w.start); if (!rg) return null;
  const b = rg.getBoundingClientRect();
  if (e.clientX < b.left - 1 || e.clientX > b.right + 1 || e.clientY < b.top - 2 || e.clientY > b.bottom + 2) return null;
  return { line, col: w.start, w, range: rg };
}
const navHLok = () => !!(window.CSS && CSS.highlights && typeof Highlight !== 'undefined');
function navHL(name, ranges) {
  if (!navHLok()) return;
  ranges = (ranges || []).filter(Boolean);
  ranges.length ? CSS.highlights.set(name, new Highlight(...ranges)) : CSS.highlights.delete(name);
}
function navAnchor(line, col, len) { // 弹出层的锚点：光标处的符号，没有就用整行
  const r = col != null ? navRange(line, col, len || 1) : null;
  return r ? r.getBoundingClientRect() : $(`#codeView .ln[data-line="${line}"]`) || $('#codeView');
}

/* ---------- 导航历史与跳转 ---------- */
function navTo(file, line, col, len) {
  if (!FILES[file]) return;
  S.navStack.push([S.activeFile, S.cursorLine, S.cursorCol]); S.navFwd = [];
  navShow(file, line, col, len);
}
function navShow(file, line, col, len) {
  if (file.endsWith('.http')) { httpOpen(file, line ? httpReqAtLine(file, line) : null); return; }
  if (!S.openFiles.includes(file)) S.openFiles.push(file);
  S.recent = [file, ...S.recent.filter(x => x !== file)];
  const same = S.activeFile === file && isShown('editor');
  S.activeFile = file; S.cursorLine = line; S.cursorCol = col ?? null;
  if (same) { rerenderCode(); $$('#tool-editor .ed-tab').forEach(t => t.classList.toggle('active', t.dataset.path === file)); }
  else setTool('editor', true);
  renderStatusbar(); closeQuickDef();
  scrollToLine(line, true);
  requestAnimationFrame(() => scrollToLine(line));
  if (col != null && len) { navHL('nav-flash', [navRange(line, col, len)]); setTimeout(() => navHL('nav-flash', []), 1500); }
  navOcc();
}
function navBack() {
  const prev = S.navStack.pop(); if (!prev) { toast('没有可后退的位置', 'info'); return; }
  S.navFwd.push([S.activeFile, S.cursorLine, S.cursorCol]);
  navShow(prev[0], prev[1], prev[2]);
}
function navForward() {
  const nx = S.navFwd.pop(); if (!nx) { toast('没有可前进的位置', 'info'); return; }
  S.navStack.push([S.activeFile, S.cursorLine, S.cursorCol]);
  navShow(nx[0], nx[1], nx[2]);
}
const navGoDecl = d => navTo(d.file, d.line, d.col, d.name.length);

/* ---------- 光标处的目标符号 ---------- */
const navSelf = d => ({ decl: d, atDecl: true, file: d.file, line: d.line, start: d.col, end: d.col + d.name.length, word: d.name, ctx: 'code' });
function navTarget(mode) {
  const f = S.activeFile, X = navIndex(), lines = X.lines[f]; if (!lines) return null;
  const line = S.cursorLine, text = lines[line - 1] || '';
  let atCaret = null;
  if (S.cursorCol != null) { atCaret = navAt(f, line, S.cursorCol); if (atCaret?.decl) return atCaret; if (atCaret?.word && atCaret.ctx !== 'code') return atCaret; }
  // 没有精确的列：用法类操作取本行的声明或所在方法；跳转类操作取本行第一个可解析的调用
  const here = X.decls.find(d => d.file === f && d.line === line), fn = navEnclosing(X, f, line);
  if (mode === 'usages' && here) return navSelf(here);
  if (mode !== 'usages') {
    const re = /[A-Za-z_$][\w$]*/g; let m, first = null;
    while ((m = re.exec(text))) {
      const r = navAt(f, line, m.index);
      if (!r?.decl || r.atDecl || r.decl.kind === 'local' || r.decl.kind === 'param') continue;
      if (/^\s*\(/.test(text.slice(m.index + m[0].length))) return r;
      first ||= r;
    }
    if (first) return first;
  }
  if (here) return navSelf(here);
  return fn ? navSelf(fn) : atCaret;
}
function navGuard() {
  const f = S.activeFile;
  if (!navLang(f)) { toast(`${esc(base(f))} 不是代码文件，不支持代码导航`, 'info', 'navigation'); return false; }
  if (!navReady(f)) {
    const l = langById(LANG_OF_HL[langOf(f)]);
    toast(`尚未安装「${esc(l?.name || langOf(f))}」语言包，当前只有语法高亮，无法跳转。请先在编辑器顶部安装语言包`, 'warn', 'download');
    return false;
  }
  return true;
}
const navNoSym = r => toast(r?.word ? `无法解析 <b>${esc(r.word)}</b>${r.ctx === 'comment' ? '（位于注释中）' : r.ctx === 'string' ? '（位于字符串中）' : '：可能来自标准库或依赖，原型只索引项目内代码'}` : '光标处没有可跳转的符号', 'info', 'navigation');
function navFit(st, a) { // 弹出层放在锚点下方 / 上方空间更大的一侧并限制高度，不遮住光标所在行
  const el = st?.el, b = a?.getBoundingClientRect ? a.getBoundingClientRect() : a; if (!el || !b || b.top == null) return st;
  const below = innerHeight - b.bottom - 12, above = b.top - 12, h = el.offsetHeight;
  if (h > below) {
    if (below >= above) { el.style.maxHeight = below + 'px'; el.style.top = b.bottom + 4 + 'px'; }
    else { const hh = Math.min(h, above); el.style.maxHeight = hh + 'px'; el.style.top = b.top - hh - 4 + 'px'; }
  }
  return st;
}
function navPick(title, decls, anchor, opt = {}) {
  navFit(openMenu(anchor, decls.map(d => ({
    icon: NAV_ICON[d.kind] || 'square-function',
    label: `<b>${esc(navLabel(d))}</b>${d.test ? navTag('测试', 'test') : ''}${opt.note ? `<span class="muted sm"> ${esc(opt.note(d))}</span>` : ''}`,
    text: navLabel(d) + ' ' + d.file, hint: esc(navWhere(d)), run: () => navGoDecl(d),
  })), { title, width: 520, cls: 'nav-menu', search: decls.length > 6 ? '输入以筛选' : '' }), anchor).setIdx(0); // 和 IDE 一样默认选中第一项，回车即跳转
}
function gotoDecl() {
  if (!navGuard()) return;
  const r = navTarget('decl');
  if (!r?.decl) { navNoSym(r); return; }
  if (r.atDecl) { showUsages(r.decl); return; } // 已经在声明处：和 GoLand / IDEA 一样改为显示用法
  navGoDecl(r.decl);
}
function gotoImpl() {
  if (!navGuard()) return;
  const X = navIndex(), r = navTarget('impl');
  if (!r?.decl) { navNoSym(r); return; }
  let d = r.decl;
  if (['local', 'param', 'field', 'var'].includes(d.kind)) { const t = navTypeOfDecl(X, d); if (t && t !== 'ext' && t.decl) d = t.decl; }
  const impls = navImpls(d);
  if (!impls.length) {
    if (d.kind === 'imethod' || d.kind === 'interface') toast(`没有找到 <b>${esc(navLabel(d))}</b> 的实现`, 'info', 'circle-arrow-down');
    else if (r.atDecl && d === r.decl) toast(`<b>${esc(navLabel(d))}</b> 是具体${NAV_KIND[d.kind] || '符号'}，没有其他实现`, 'info', 'circle-arrow-down');
    else navGoDecl(d);
    return;
  }
  if (impls.length === 1) { navGoDecl(impls[0]); return; }
  navPick(`选择 <b>${esc(navLabel(d))}</b> 的实现 <span class="muted">（找到 ${impls.length} 个）</span>`, impls, navAnchor(S.cursorLine, r.start, r.end - r.start));
}
function gotoSuper() {
  if (!navGuard()) return;
  const X = navIndex(), f = S.activeFile, line = S.cursorLine;
  const r = navTarget('usages'), fn = navEnclosing(X, f, line), ot = navOwnerType(X, f, line);
  const cand = [r?.decl, fn, ot?.decl].filter(Boolean), d = cand.find(x => navSupers(x).length);
  if (!d) { toast(`<b>${esc(navLabel(cand[0]) || '光标处的符号')}</b> 没有实现任何接口方法，也没有重写超方法`, 'info', 'circle-arrow-up'); return; }
  const sup = navSupers(d);
  if (sup.length === 1) { navGoDecl(sup[0]); return; }
  navPick(`<b>${esc(navLabel(d))}</b> 实现 / 重写的方法 <span class="muted">（${sup.length}）</span>`, sup, navAnchor(d.line === line ? line : S.cursorLine, d.line === line ? d.col : null, d.name.length));
}
function gotoTypeDecl() {
  if (!navGuard()) return;
  const X = navIndex(), r = navTarget('decl');
  if (!r?.decl) { navNoSym(r); return; }
  const t = navTypeOfDecl(X, r.decl);
  if (!t) { toast(`无法推断 <b>${esc(r.decl.name)}</b> 的类型`, 'info', 'type'); return; }
  if (t === 'ext' || !t.decl) { toast(`<b>${esc(r.decl.name)}</b> 的类型 <code>${esc(r.decl.type || r.decl.ret || '')}</code> 来自标准库或依赖，原型只索引项目内代码`, 'info', 'type'); return; }
  navGoDecl(t.decl);
}

/* ---------- 文件内高亮：光标处符号的所有出现（读 / 写区分）、⌘⇧F7 固定高亮 ---------- */
function navFileRanges(decl, file, kinds) {
  const us = navUsages(decl, file).filter(u => kinds.includes(u.kind));
  const rd = [], wr = [];
  us.forEach(u => (u.access === 'write' ? wr : rd).push(navRange(u.line, u.col, u.len)));
  if (decl.file === file) wr.push(navRange(decl.line, decl.col, decl.name.length));
  return { rd, wr, n: us.length };
}
function navOcc() {
  const f = S.activeFile;
  if (!navHLok()) return;
  if (S.cursorCol == null || !navLang(f) || !navReady(f) || !isShown('editor')) { navHL('nav-occ', []); navHL('nav-occ-w', []); return; }
  const r = navAt(f, S.cursorLine, S.cursorCol);
  if (!r?.decl) { navHL('nav-occ', []); navHL('nav-occ-w', []); return; }
  const g = navFileRanges(r.decl, f, ['code', 'test', 'impl']);
  navHL('nav-occ', g.rd); navHL('nav-occ-w', g.wr);
}
function navPinPaint() {
  const p = S.navPin;
  if (!p || p.file !== S.activeFile || !isShown('editor')) { navHL('nav-pin', []); navHL('nav-pin-txt', []); return 0; }
  const d = navIndex().byPos.get(p.id) || p.decl, g = navFileRanges(d, p.file, ['code', 'test', 'impl']);
  const txt = navUsages(d, p.file).filter(u => u.kind === 'comment' || u.kind === 'string');
  navHL('nav-pin', [...g.rd, ...g.wr]); navHL('nav-pin-txt', txt.map(u => navRange(u.line, u.col, u.len)));
  return [g.n, txt.length];
}
function navRepaint() { navOcc(); navPinPaint(); }
function highlightUsages() {
  if (!navGuard()) return;
  const r = navTarget('usages'); if (!r?.decl) { navNoSym(r); return; }
  S.navPin = { id: r.decl.id, decl: r.decl, file: S.activeFile };
  const [n, t] = navPinPaint();
  toast(`已高亮 <b>${esc(navLabel(r.decl))}</b> 在 ${esc(base(S.activeFile))} 中的 ${n} 处用法${t ? `，另有 ${t} 处在注释 / 字符串中（虚线）` : ''} · 按 Esc 清除`, 'info', 'highlighter');
}
function navClearPin() { if (!S.navPin) return false; S.navPin = null; navPinPaint(); return true; }
// 编辑器重绘后重新计算高亮（Range 会随 DOM 一起失效）
{
  const _rr = rerenderCode; rerenderCode = function (keep) { _rr(keep); navRepaint(); };
  const _ed = IDE.editor; IDE.editor = function () { _ed(); navRepaint(); };
}

/* ---------- 显示用法（⌥⌘F7）：就地弹出，按类型分组 ---------- */
const NAV_GROUP = { impl: '实现', code: '生产代码中的用法', test: '测试代码中的用法', comment: '注释中的用法', string: '字符串中的用法' };
const navVisible = (us, F) => us.filter(u => (F.test || !u.test) && (F.text || (u.kind !== 'comment' && u.kind !== 'string')));
function navSummary(all) {
  const n = k => all.filter(u => u.kind === k).length;
  return ['impl', 'code', 'test', 'comment', 'string'].filter(n).map(k => `${NAV_UKIND[k][0]} ${n(k)}`).join(' · ');
}
function showUsages(decl, anchor) {
  if (!decl) {
    if (!navGuard()) return;
    const r = navTarget('usages'); if (!r?.decl) { navNoSym(r); return; }
    decl = r.decl; anchor = navAnchor(S.cursorLine, r.file === S.activeFile && r.line === S.cursorLine ? r.start : null, r.end - r.start);
  } else if (!anchor) anchor = decl.file === S.activeFile ? navAnchor(decl.line, decl.col, decl.name.length) : null;
  const via = decl, base0 = navBase(decl); decl = base0;
  S.nuDecl = decl; S.nuVia = via; S.nuAnchor = anchor;
  const X = navIndex(), F = S.navFilter, all = navUsages(decl), vis = navVisible(all, F);
  const nTest = all.filter(u => u.test).length, nText = all.filter(u => u.kind === 'comment' || u.kind === 'string').length;
  const items = [];
  for (const k of ['impl', 'code', 'test', 'comment', 'string']) {
    const us = vis.filter(u => u.kind === k); if (!us.length) continue;
    items.push({ header: `${ic(NAV_UKIND[k][2])}${NAV_GROUP[k]}<span class="nu-n">${us.length}</span>` });
    us.forEach(u => {
      const fn = navEnclosing(X, u.file, u.line);
      items.push({
        icon: k === 'impl' ? 'circle-arrow-up' : u.test ? 'flask-conical' : k === 'comment' ? 'message-square-text' : k === 'string' ? 'quote' : u.access === 'write' ? 'pencil' : 'file-code',
        label: `<span class="nu-loc">${esc(base(u.file))}<i>:${u.line}</i></span><code class="nu-code">${navLineHTML(u)}</code>${u.test && k !== 'test' ? navTag('测试', 'test') : ''}`,
        text: `${base(u.file)}:${u.line} ${u.text.trim()}`,
        hint: k === 'impl' ? esc(navLabel(u.decl)) : fn && fn.line !== u.line ? esc(navLabel(fn)) : '',
        run: () => navTo(u.file, u.line, u.col, u.len),
      });
    });
  }
  const title = `<div class="nu-head">${ic(NAV_ICON[decl.kind] || 'square-function')}<b>${esc(navLabel(decl))}</b><span class="muted">的用法 · ${vis.length}${vis.length !== all.length ? ` / ${all.length}` : ''} 处</span>${via !== decl ? `<span class="muted sm" data-tip="${esc(navLabel(via))} 实现了 ${esc(navLabel(decl))}，调用方经由接口调用，所以按接口方法查找">（由 ${esc(navLabel(via))} 转到接口方法）</span>` : ''}<span class="sp"></span>`
    + `<button class="nu-tog ${F.test ? 'on' : ''}" data-act="nuTog" data-k="test" data-tip="${F.test ? '隐藏' : '显示'}测试代码中的用法">${ic('flask-conical')}测试<span>${nTest}</span></button>`
    + `<button class="nu-tog ${F.text ? 'on' : ''}" data-act="nuTog" data-k="text" data-tip="${F.text ? '隐藏' : '显示'}注释和字符串中的用法">${ic('message-square-text')}注释和字符串<span>${nText}</span></button>`
    + `<button class="icon-btn xs" data-act="nuFind" data-tip="在「查找」工具窗口中打开  ${fmtKey(keyOf('findUsages'))}">${ic('panel-bottom-open')}</button></div>`;
  const at = anchor;
  navFit(openMenu(at, items.length ? items : [{ label: all.length ? '已按筛选条件隐藏全部用法' : `没有找到 ${esc(navLabel(decl))} 的用法`, disabled: true }],
    { title, width: 760, cls: 'nav-menu nu-menu', search: all.length > 8 ? '输入以筛选用法' : '' }), at).setIdx(0);
}

/* ---------- 快速定义（⌥Space）：不离开当前位置查看定义 ---------- */
function closeQuickDef() { $('#navPop')?.remove(); }
function quickDef() {
  if (!navGuard()) return;
  const r = navTarget('decl'); if (!r?.decl) { navNoSym(r); return; }
  const d = r.decl, X = navIndex(), lines = X.lines[d.file], lang = langOf(d.file);
  let from = d.line;
  while (from > 1 && /^\s*(\/\/|\/\*\*?|\*|@\w|#)/.test(lines[from - 2])) from--; // 带上文档注释与注解
  const end = d.kind === 'local' || d.kind === 'param' ? d.line : d.end || d.line, to = Math.min(end, d.line + 14);
  const impls = navImpls(d), sup = navSupers(d);
  const rel = impls.length ? `${ic('circle-arrow-down')}${impls.length} 个实现：${impls.map(x => esc(navLabel(x)) + (x.test ? '（测试）' : '')).join('、')}`
    : sup.length ? `${ic('circle-arrow-up')}实现了 ${sup.map(x => esc(navLabel(x))).join('、')}` : '';
  closeQuickDef(); closeMenu();
  const el = frag(`<div class="nav-pop" id="navPop">
    <div class="np-head">${ic(NAV_ICON[d.kind] || 'square-function')}<b>${esc(navLabel(d))}</b><span class="muted sm">${navKindName(d)} · ${esc(navWhere(d))}</span>${d.test ? navTag('测试', 'test') : ''}<span class="sp"></span><button class="btn xs ghost" data-act="navGo" data-file="${esc(d.file)}" data-line="${d.line}" data-col="${d.col}" data-len="${d.name.length}">${ic('arrow-up-right')}跳转到源码</button></div>
    <div class="code np-code">${lines.slice(from - 1, to).map((l, i) => `<div class="ln ${from + i === d.line ? 'cur' : ''}"><span class="gut"><span class="lnum">${from + i}</span></span><span class="src">${hlLine(l, lang) || ' '}</span></div>`).join('')}${end > to ? `<div class="np-more muted sm">… 还有 ${end - to} 行</div>` : ''}</div>
    ${rel ? `<div class="np-foot muted sm">${rel}</div>` : ''}</div>`);
  document.body.append(el);
  const a = navAnchor(S.cursorLine, r.file === S.activeFile && r.line === S.cursorLine ? r.start : null, r.end - r.start);
  const b = a.getBoundingClientRect ? a.getBoundingClientRect() : a, w = el.offsetWidth, h = el.offsetHeight;
  el.style.left = Math.max(8, Math.min(b.left, innerWidth - w - 8)) + 'px';
  el.style.top = (b.bottom + h + 8 > innerHeight ? Math.max(8, b.top - h - 6) : b.bottom + 4) + 'px';
  icons();
}

/* ---------- 「查找」工具窗口（⌥F7）：实现 / 生产代码 / 测试 / 注释 / 字符串 → 目录 → 文件 → 用法 ---------- */
S.find = { tabs: [], cur: null, group: true, byDir: true, test: true, text: true, preview: true };
let navSeq = 0;
const fdKey = u => `${u.file}:${u.line}:${u.col}`;
const fdTabs = () => S.find.tabs.filter(t => t.proj === S.project);
const fdCur = () => fdTabs().find(t => t.id === S.find.cur) || fdTabs().slice(-1)[0] || null;
const fdDecl = t => navIndex().byPos.get(t.decl.id) || t.decl;
function findUsages(decl) {
  if (!decl) {
    if (!navGuard()) return;
    const r = navTarget('usages'); if (!r?.decl) { navNoSym(r); return; }
    decl = r.decl;
  }
  const b = navBase(decl);
  if (b !== decl) { toast(`<b>${esc(navLabel(decl))}</b> 实现了 <b>${esc(navLabel(b))}</b>，已按接口方法查找用法（调用方经由接口调用）`, 'info', 'circle-arrow-up'); decl = b; }
  closeMenu();
  let tab = S.find.tabs.find(t => t.decl.id === decl.id && t.proj === S.project);
  if (!tab) { tab = { id: 'fd' + (++navSeq), decl, proj: S.project, collapsed: new Set() }; S.find.tabs.push(tab); if (S.find.tabs.length > 8) S.find.tabs.shift(); }
  tab.results = navUsages(decl); tab.at = new Date();
  tab.sel = fdOrder(tab)[0] ? fdKey(fdOrder(tab)[0]) : null;
  S.find.cur = tab.id;
  isShown('find') ? paintTool('find') : setTool('find', true);
}
function fdTree(tab) { // → 嵌套分组 + 按显示顺序排列的用法
  const F = S.find, vis = navVisible(tab.results, F).slice().sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line || a.col - b.col);
  const kinds = F.group ? ['impl', 'code', 'test', 'comment', 'string'] : [null];
  const groups = [], order = [];
  for (const k of kinds) {
    const us = vis.filter(u => k == null || u.kind === k); if (!us.length) continue;
    const dirs = new Map();
    us.forEach(u => { const dk = F.byDir ? navDirOf(u.file) || '.' : ''; if (!dirs.has(dk)) dirs.set(dk, new Map()); const fm = dirs.get(dk); if (!fm.has(u.file)) fm.set(u.file, []); fm.get(u.file).push(u); });
    const g = { k, n: us.length, dirs: [...dirs].map(([dir, fm]) => ({ dir, n: [...fm.values()].reduce((s, a) => s + a.length, 0), files: [...fm].map(([file, list]) => ({ file, list })) })) };
    groups.push(g);
    g.dirs.forEach(d => d.files.forEach(f => f.list.forEach(u => order.push(u))));
  }
  return { groups, order, n: vis.length };
}
const fdOrder = tab => fdTree(tab).order;
function fdRowsHTML(tab) {
  const F = S.find, X = navIndex(), { groups } = fdTree(tab), c = tab.collapsed, out = [];
  const row = (depth, key, inner, cls = '') => `<div class="fd-row ${cls}" style="--d:${depth}" ${key ? `data-act="fdToggle" data-k="${esc(key)}"` : ''}>${inner}</div>`;
  const chev = key => ic(c.has(key) ? 'chevron-right' : 'chevron-down', 'fd-chev');
  for (const g of groups) {
    let depth = 0; const gk = String(g.k);
    if (g.k) { out.push(row(0, gk, `${chev(gk)}${ic(NAV_UKIND[g.k][2], 'fd-k k-' + g.k)}<b>${NAV_GROUP[g.k]}</b><span class="fd-cnt">${g.n} 处</span>`, 'grp')); depth = 1; if (c.has(gk)) continue; }
    for (const d of g.dirs) {
      const dk = gk + '|' + d.dir; let dd = depth;
      if (F.byDir) { out.push(row(depth, dk, `${chev(dk)}${ic('folder', 'tr-folder')}<span>${esc(d.dir)}</span><span class="fd-cnt">${d.n}</span>`, 'dir')); dd++; if (c.has(dk)) continue; }
      for (const f of d.files) {
        const fk = dk + '|' + f.file;
        out.push(row(dd, fk, `${chev(fk)}${fileIcon(f.file)}<span>${esc(base(f.file))}</span>${navTest(f.file) ? navTag('测试', 'test') : ''}<span class="fd-cnt">${f.list.length}</span>`, 'file'));
        if (c.has(fk)) continue;
        f.list.forEach(u => {
          const fn = navEnclosing(X, u.file, u.line), k = fdKey(u);
          out.push(`<div class="fd-row use ${k === tab.sel ? 'sel' : ''}" style="--d:${dd + 1}" data-act="fdSel" data-key="${esc(k)}"><span class="fd-ln">${u.line}</span><code>${navLineHTML(u)}</code>${!F.group ? navTag(NAV_UKIND[u.kind][0], u.kind) : ''}${u.access === 'write' ? navTag('写', 'write') : ''}<span class="fd-fn">${u.kind === 'impl' ? esc(navLabel(u.decl)) : fn && fn.line !== u.line ? esc(navLabel(fn)) : ''}</span></div>`);
        });
      }
    }
  }
  return out.join('');
}
function fdPreviewHTML(tab) {
  const u = tab.results.find(x => fdKey(x) === tab.sel);
  if (!u) return `<div class="fd-empty muted sm">选择一处用法以预览</div>`;
  const lines = navIndex().lines[u.file], lang = langOf(u.file), a = Math.max(1, u.line - 6), b = Math.min(lines.length, u.line + 8);
  return `<div class="fd-ph">${fileIcon(u.file)}<b>${esc(base(u.file))}</b><span class="muted sm">${esc(relPath(u.file))}:${u.line}</span><span class="sp"></span><button class="btn xs ghost" data-act="fdGo">${ic('arrow-up-right')}跳转到源码</button></div>
    <div class="code fd-code">${lines.slice(a - 1, b).map((l, i) => { const n = a + i; return `<div class="ln ${n === u.line ? 'cur' : ''}"><span class="gut"><span class="lnum">${n}</span></span><span class="src">${n === u.line ? navMarkHTML(hlLine(l, lang) || ' ', u.col, u.len) : hlLine(l, lang) || ' '}</span></div>`; }).join('')}</div>`;
}
IDE.find = function () {
  const el = $('#tool-find'), F = S.find, tabs = fdTabs(), tab = fdCur();
  const st = $('#fdTree')?.scrollTop || 0;
  const head = `<div class="tw-head">${ic('search-code')}<span class="tw-title">查找</span><div class="term-tabs">${tabs.map(t => `<button class="tt ${t === tab ? 'active' : ''}" data-act="fdTab" data-id="${t.id}">${ic(NAV_ICON[t.decl.kind] || 'search-code')}${esc(navLabel(t.decl))}<span class="fd-x" data-act="fdCloseTab" data-id="${t.id}">${ic('x')}</span></button>`).join('')}</div><span class="sp"></span>${tab ? `<button class="btn xs ghost accent-text" data-act="fdAgent">${ic('sparkles')}让 Agent 评估修改影响</button>` : ''}</div>`;
  if (!tab) {
    el.innerHTML = head + `<div class="fd-blank muted">${ic('search-code')}<div>把光标放在符号上，按 ${kbdHtml(keyOf('findUsages'))} 在这里查找全部用法<br>${kbdHtml(keyOf('showUsages'))} 就地弹出用法列表 · ${kbdHtml(keyOf('gotoImpl'))} 转到实现</div></div>`;
    return;
  }
  const d = fdDecl(tab), tr = fdTree(tab), opt = (k, icon, tip) => `<button class="icon-btn sm ${F[k] ? 'on' : ''}" data-act="fdOpt" data-k="${k}" data-tip="${tip}" data-tip-pos="right">${ic(icon)}</button>`;
  el.innerHTML = head + `<div class="fd-wrap">
    <div class="fd-bar">
      <button class="icon-btn sm" data-act="fdRerun" data-tip="重新查找" data-tip-pos="right">${ic('refresh-cw')}</button>
      <button class="icon-btn sm" data-act="fdPrev" data-tip="上一处  ${fmtKey(keyOf('fdPrev'))}" data-tip-pos="right">${ic('arrow-up')}</button>
      <button class="icon-btn sm" data-act="fdNext" data-tip="下一处  ${fmtKey(keyOf('fdNext'))}" data-tip-pos="right">${ic('arrow-down')}</button>
      <button class="icon-btn sm" data-act="fdExpand" data-tip="全部展开" data-tip-pos="right">${ic('chevrons-up-down')}</button>
      <button class="icon-btn sm" data-act="fdCollapse" data-tip="全部折叠" data-tip-pos="right">${ic('chevrons-down-up')}</button>
      <span class="fd-sep"></span>
      ${opt('group', 'list-tree', '按用法类型分组')}${opt('byDir', 'folder-tree', '按目录分组')}${opt('test', 'flask-conical', '显示测试代码中的用法')}${opt('text', 'message-square-text', '显示注释和字符串中的用法')}${opt('preview', 'eye', '预览')}
    </div>
    <div class="fd-main">
      <div class="fd-sum">${ic(NAV_ICON[d.kind] || 'square-function')}<b>${esc(navLabel(d))}</b><span class="muted">的用法 · 项目文件 · ${tr.n}${tr.n !== tab.results.length ? ` / ${tab.results.length}` : ''} 处</span><span class="fd-mix muted sm">${navSummary(tab.results)}</span></div>
      <div class="fd-tree" id="fdTree" tabindex="0">${tr.n ? fdRowsHTML(tab) : `<div class="fd-empty muted sm">${tab.results.length ? '全部用法都被筛选条件隐藏了' : '没有找到用法'}</div>`}</div>
    </div>
    ${F.preview ? `${rsHTML('find.preview', 'v', 'next', 240, 1000)}<div class="fd-prev">${fdPreviewHTML(tab)}</div>` : ''}
  </div>`;
  const t = $('#fdTree'); if (t) { t.scrollTop = st; t.querySelector('.fd-row.sel')?.scrollIntoView({ block: 'nearest' }); }
};
function fdStep(dir, open) {
  const tab = fdCur(); if (!tab) { toast('「查找」窗口中还没有结果', 'info'); return; }
  const order = fdOrder(tab); if (!order.length) return;
  const i = order.findIndex(u => fdKey(u) === tab.sel), u = order[(i + dir + order.length) % order.length];
  tab.sel = fdKey(u);
  // 折叠的节点里被选中时自动展开
  const gk = String(S.find.group ? u.kind : null), dk = gk + '|' + (S.find.byDir ? navDirOf(u.file) || '.' : '');
  [gk, dk, dk + '|' + u.file].forEach(k => tab.collapsed.delete(k));
  refreshTool('find');
  if (open) navTo(u.file, u.line, u.col, u.len);
}
function fdAgent() {
  const tab = fdCur(); if (!tab) return;
  const d = fdDecl(tab), label = navLabel(d), res = tab.results, by = k => res.filter(u => u.kind === k);
  const loc = u => '`' + base(u.file) + ':' + u.line + '`';
  const X = navIndex(), fnOf = u => { const f = navEnclosing(X, u.file, u.line); return f ? `（${navLabel(f)}）` : ''; };
  const testCmd = { go: `go test ./${navDirOf(d.file)}/...`, java: './gradlew test', py: 'pytest -q', ts: 'npx vitest run' }[d.lang];
  const parts = [`**${label}** 共 ${res.length} 处引用（${navSummary(res)}），按影响面整理：`, ''];
  if (by('impl').length) parts.push(`- **实现（${by('impl').length}）**：${by('impl').map(u => '`' + navLabel(u.decl) + '`' + (u.test ? '（测试替身）' : '')).join('、')}。改签名时这些都要同步修改，否则${d.lang === 'go' ? '不再满足接口，编译期报错' : '编译失败'}。`);
  if (by('code').length) parts.push(`- **生产代码调用（${by('code').length}）**：${by('code').map(u => loc(u) + fnOf(u)).join('、')}。需要逐个确认参数与错误处理。`);
  if (by('test').length) parts.push(`- **测试（${by('test').length}）**：${by('test').map(u => loc(u) + fnOf(u)).join('、')}，需要更新调用与断言。`);
  if (by('comment').length) parts.push(`- **注释（${by('comment').length}）**：${by('comment').map(loc).join('、')}，文档描述要一起改。`);
  if (by('string').length) parts.push(`- **字符串（${by('string').length}）**：${by('string').map(loc).join('、')}，多为日志 / 错误信息，可能被告警规则或日志查询引用。`);
  parts.push('', `建议先改${d.kind === 'imethod' || d.kind === 'interface' ? '接口与全部实现' : '声明'}，再改调用方，最后运行 \`${testCmd}\`。需要的话我可以在 Worktree 里直接做这次修改。`);
  setView('thread');
  sendMessage(`评估修改 ${label} 的影响范围`, [['usage', `${label} · ${res.length} 处用法`]], [
    { t: 'link', icon: 'search-code', tool: 'find', title: `读取「查找」工具窗口：<b>${esc(label)}</b> 的用法`, result: `${new Set(res.map(u => u.file)).size} 个文件 · ${res.length} 处` },
    { t: 'text', text: parts.join('\n') },
  ]);
}
CTX_ICON.usage = 'search-code';

/* ---------- 行号栏图标：有实现（↓）/ 实现了接口（↑） ---------- */
function navGutterMap(path) {
  if (!navLang(path) || !navReady(path)) return null;
  const X = navIndex(); if (!X.lines[path]) return null;
  const g = {};
  for (const d of X.decls) {
    if (d.file !== path || g[d.line]) continue;
    const down = navImpls(d), up = navSupers(d);
    if (down.length && (d.kind === 'interface' || d.kind === 'imethod' || !up.length)) g[d.line] = { kind: 'down', d, list: down };
    else if (up.length) g[d.line] = { kind: 'up', d, list: up };
  }
  return g;
}
function navGutterHTML(g, path, n, hasRun) {
  const names = g.list.map(navLabel), more = names.length > 3 ? ` 等 ${names.length} 个` : '';
  const tip = g.kind === 'down' ? `${g.list.length} 个实现：${names.slice(0, 3).join('、')}${more}（${fmtKey(keyOf('gotoImpl'))}）`
    : `实现了 ${names.slice(0, 3).join('、')}${more}（${fmtKey(keyOf('gotoSuper'))}）`;
  return `<span class="nav-ic ${g.kind} ${hasRun ? 'shift' : ''}" data-act="navGutter" data-path="${esc(path)}" data-line="${n}" data-tip="${esc(tip)}">${ic(g.kind === 'down' ? 'circle-arrow-down' : 'circle-arrow-up')}</span>`;
}

/* ---------- 鼠标：⌘ 点击转到声明、⌥⌘ 点击转到实现、⌘ 悬停预览、右键「转到」 ---------- */
const navMod = e => (S.keymap === 'mac' ? e.metaKey : e.ctrlKey);
let navHover = null;
function navLinkClear() {
  if (!navHover) return;
  navHover = null; navHL('nav-link', []); $('#codeView')?.classList.remove('nav-linking'); $('#navTip')?.remove();
}
function navTipShow(d, rect, alt) {
  $('#navTip')?.remove();
  const X = navIndex(), sig = d.sig || (X.lines[d.file]?.[d.line - 1] || '').trim(), impls = navImpls(d);
  const el = frag(`<div class="nav-tip" id="navTip"><code>${hlLine(sig, langOf(d.file)) || esc(d.name)}</code><div class="muted sm">${navKindName(d)} · ${esc(navWhere(d))}${impls.length ? ` · ${impls.length} 个实现，${alt ? '松开 ⌥ 转到声明' : `${S.keymap === 'mac' ? '⌥⌘' : 'Ctrl+Alt+'}点击转到实现`}` : ''}</div></div>`);
  document.body.append(el);
  el.style.left = Math.max(8, Math.min(rect.left, innerWidth - el.offsetWidth - 8)) + 'px';
  el.style.top = (rect.top - el.offsetHeight - 6 < 8 ? rect.bottom + 6 : rect.top - el.offsetHeight - 6) + 'px';
}
document.addEventListener('mousemove', e => {
  if (!navMod(e)) { navLinkClear(); return; }
  const hit = navWordUnder(e), key = hit ? `${hit.line}:${hit.col}:${e.altKey}` : null;
  if (key === navHover?.key) return;
  navLinkClear();
  if (!hit || !navReady(S.activeFile)) return;
  const r = navAt(S.activeFile, hit.line, hit.col); if (!r?.decl) return;
  navHover = { key }; navHL('nav-link', [hit.range]); $('#codeView')?.classList.add('nav-linking');
  navTipShow(r.decl, hit.range.getBoundingClientRect(), e.altKey);
});
document.addEventListener('keyup', e => { if (['Meta', 'Control', 'OS'].includes(e.key)) navLinkClear(); });
window.addEventListener('blur', navLinkClear);
document.addEventListener('mousedown', e => {
  if (!e.target.closest?.('#navPop')) closeQuickDef();
  const ln = e.target.closest?.('#codeView .ln'); if (!ln || e.target.closest('.gut')) return;
  S.cursorLine = +ln.dataset.line;
  const hit = navWordUnder(e);
  S.cursorCol = hit ? hit.col : navColAt(e, ln);
  if (navMod(e) && e.button === 0) { e.preventDefault(); return; } // 跳转在 click 里做，避免选中文本
  navOcc();
});
document.addEventListener('click', e => {
  if (!navMod(e) || e.button !== 0) return;
  const ln = e.target.closest?.('#codeView .ln'); if (!ln || e.target.closest('.gut')) return;
  const hit = navWordUnder(e); if (!hit) return;
  e.preventDefault(); navLinkClear();
  S.cursorLine = hit.line; S.cursorCol = hit.col;
  (e.altKey ? gotoImpl : gotoDecl)();
});
document.addEventListener('contextmenu', e => {
  const ln = e.target.closest?.('#codeView .ln'); if (!ln || e.target.closest('.gut') || !navLang(S.activeFile)) return;
  e.preventDefault();
  const r = S.cursorCol != null && navReady(S.activeFile) ? navAt(S.activeFile, S.cursorLine, S.cursorCol) : null, nm = r?.decl ? `<b>${esc(r.decl.name)}</b>` : '';
  const k = id => keyOf(id);
  openMenu({ left: e.clientX, right: e.clientX, top: e.clientY, bottom: e.clientY }, [
    { header: `转到${nm ? ' · ' + nm : ''}` },
    { icon: 'navigation', label: '声明或用法', kbd: k('gotoDecl'), run: gotoDecl },
    { icon: 'circle-arrow-down', label: '实现', kbd: k('gotoImpl'), run: gotoImpl },
    { icon: 'circle-arrow-up', label: '超方法 / 接口方法', kbd: k('gotoSuper'), run: gotoSuper },
    { icon: 'type', label: '类型声明', kbd: k('gotoTypeDecl'), run: gotoTypeDecl },
    { sep: true },
    { icon: 'search-code', label: '查找用法', kbd: k('findUsages'), run: () => findUsages() },
    { icon: 'list', label: '显示用法', kbd: k('showUsages'), run: () => showUsages() },
    { icon: 'highlighter', label: '高亮文件中的用法', kbd: k('highlightUsages'), run: highlightUsages },
    { icon: 'scan-eye', label: '快速定义', kbd: k('quickDef'), run: quickDef },
    { sep: true },
    { icon: 'sparkles', label: `让 Agent 解释${nm ? ' ' + nm + ' 的' : ''}调用链`, accent: true, run: () => askAgent() },
  ], { width: 300 });
});
document.addEventListener('keydown', e => {
  if (e.key === 'Escape') { if ($('#navPop')) { closeQuickDef(); e.stopPropagation(); } else navClearPin(); }
  if (e.target.id === 'fdTree' && !e.metaKey && !e.ctrlKey && !e.altKey) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); fdStep(e.key === 'ArrowDown' ? 1 : -1); $('#fdTree')?.focus(); }
    if (e.key === 'Enter') { e.preventDefault(); ACT.fdGo(); }
  }
});
document.addEventListener('dblclick', e => { const r = e.target.closest?.('.fd-row.use'); if (r) { ACT.fdSel(r); ACT.fdGo(); } });

Object.assign(ACT, {
  navGo: el => { closeQuickDef(); navTo(el.dataset.file, +el.dataset.line, +el.dataset.col, +el.dataset.len); },
  navGutter: el => {
    const g = navGutterMap(el.dataset.path)?.[+el.dataset.line]; if (!g) return;
    if (g.list.length === 1) { navGoDecl(g.list[0]); return; }
    navPick(g.kind === 'down' ? `选择 <b>${esc(navLabel(g.d))}</b> 的实现 <span class="muted">（找到 ${g.list.length} 个）</span>` : `<b>${esc(navLabel(g.d))}</b> 实现的方法`, g.list, el);
  },
  nuTog: el => { const k = el.dataset.k; S.navFilter[k] = !S.navFilter[k]; showUsages(S.nuVia || S.nuDecl, S.nuAnchor); },
  nuFind: () => { closeMenu(); findUsages(S.nuDecl); },
  fdTab: el => { S.find.cur = el.dataset.id; refreshTool('find'); },
  fdCloseTab: el => { S.find.tabs = S.find.tabs.filter(t => t.id !== el.dataset.id); if (S.find.cur === el.dataset.id) S.find.cur = null; refreshTool('find'); },
  fdToggle: el => { const t = fdCur(), k = el.dataset.k; if (!t) return; t.collapsed.has(k) ? t.collapsed.delete(k) : t.collapsed.add(k); refreshTool('find'); },
  fdSel: el => { const t = fdCur(); if (!t) return; t.sel = el.dataset.key; $$('#fdTree .fd-row.sel').forEach(x => x.classList.remove('sel')); el.classList.add('sel'); const p = $('#tool-find .fd-prev'); if (p) { p.innerHTML = fdPreviewHTML(t); icons(); } },
  fdGo: () => { const t = fdCur(), u = t?.results.find(x => fdKey(x) === t.sel); if (u) navTo(u.file, u.line, u.col, u.len); },
  fdRerun: () => { const t = fdCur(); if (t) { findUsages(fdDecl(t)); toast(`已重新查找：${t.results.length} 处`, 'ok', 'refresh-cw'); } },
  fdPrev: () => fdStep(-1, true),
  fdNext: () => fdStep(1, true),
  fdExpand: () => { const t = fdCur(); if (t) { t.collapsed.clear(); refreshTool('find'); } },
  fdCollapse: () => { const t = fdCur(); if (!t) return; fdTree(t).groups.forEach(g => t.collapsed.add(String(g.k))); if (!S.find.group) fdTree(t).groups.forEach(g => g.dirs.forEach(d => t.collapsed.add('null|' + d.dir))); refreshTool('find'); },
  fdOpt: el => { const k = el.dataset.k; S.find[k] = !S.find[k]; refreshTool('find'); },
  fdAgent: () => fdAgent(),
});
