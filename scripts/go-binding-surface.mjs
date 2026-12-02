import {createHash} from 'node:crypto';
import {existsSync, readdirSync, readFileSync, statSync} from 'node:fs';
import {basename, join, relative} from 'node:path';

// 文件职责：计算后端 Go 源码的「Wails 绑定接口面」指纹（导出方法签名、类型结构体、条件编译指令、服务注册入口），过滤纯函数体实现变更。
// 使用：由 scripts/dev-launch.mjs 在启动判断与运行期热监听阶段调用，避免修改内部实现时误触发 bindings，同时确保新增模块/改签名/改 DTO 零漏检。
// 边界：只做只读词法扫描，不修改任何 Go 文件；对 main.go 与所有 enter.go 采用去注释全量指纹以覆盖 RegisterServices/Bind 变更。

export const BACKEND_ROOT_FILES = ['main.go', 'app.go', 'go.mod'];

// 顶层非 Go 业务/产物目录黑名单；其余非点号顶层目录自动纳入后端扫描与监听，无需随新顶层 Go 包手动维护白名单。
const IGNORED_TOP_LEVEL_DIRS = new Set([
  'build',
  'deploy',
  'docs',
  'frontend',
  'node_modules',
  'remotion',
  'resources',
  'runtime-shots',
  'scripts',
]);

/** 判断目录名是否属于可监听/扫描的后端顶层目录（排除点目录与前端/构建产物目录）。 */
export function isWatchableTopLevelDir(dirName) {
  if (!dirName || dirName.startsWith('.')) return false;
  return !IGNORED_TOP_LEVEL_DIRS.has(dirName);
}

/** 自动发现仓库根目录下的全部后端顶层目录。 */
export function discoverBackendDirs(rootDir) {
  const dirs = [];
  if (!existsSync(rootDir)) return dirs;
  for (const entry of readdirSync(rootDir, {withFileTypes: true})) {
    if (entry.isDirectory() && isWatchableTopLevelDir(entry.name)) {
      dirs.push(entry.name);
    }
  }
  dirs.sort();
  return dirs;
}

/** 递归收集后端非测试 Go 源码路径（自动覆盖所有非忽略顶层目录下的 .go 文件）。 */
export function collectBackendGoFiles(rootDir) {
  const files = [];
  for (const entry of readdirSync(rootDir, {withFileTypes: true})) {
    if (!entry.isFile()) continue;
    const name = entry.name;
    if (name === 'go.mod' || (name.endsWith('.go') && !name.endsWith('_test.go'))) {
      files.push(join(rootDir, name));
    }
  }
  const walk = dir => {
    if (!existsSync(dir)) return;
    for (const entry of readdirSync(dir, {withFileTypes: true})) {
      if (entry.name.startsWith('.')) continue;
      const fullPath = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(fullPath);
      } else if (entry.isFile() && entry.name.endsWith('.go') && !entry.name.endsWith('_test.go')) {
        files.push(fullPath);
      }
    }
  };
  for (const dirName of discoverBackendDirs(rootDir)) {
    walk(join(rootDir, dirName));
  }
  files.sort();
  return files;
}

/** 去除普通 Go 注释，同时保留 //go:build 与 // +build 条件编译指令以及字符串/原始字符串字面量（含结构体 tag）。 */
function stripGoComments(source) {
  const chunks = [];
  let chunkStart = 0;
  const n = source.length;
  for (let i = 0; i < n;) {
    const ch = source[i];
    const next = source[i + 1];
    if (ch === '/' && next === '/') {
      const lineStart = i;
      i += 2;
      while (i < n && source[i] !== '\n') i++;
      const commentLine = source.slice(lineStart, i);
      if (/^\/\/(?:go:build\b|\s*\+build\b)/.test(commentLine)) {
        // 保留条件编译指令，确保增删 //go:build 标签能被绑定指纹准确捕获。
        continue;
      }
      if (lineStart > chunkStart) chunks.push(source.slice(chunkStart, lineStart));
      chunkStart = i;
      continue;
    }
    if (ch === '/' && next === '*') {
      if (i > chunkStart) chunks.push(source.slice(chunkStart, i));
      i += 2;
      let hasNewline = false;
      while (i + 1 < n && !(source[i] === '*' && source[i + 1] === '/')) {
        if (source[i] === '\n') hasNewline = true;
        i++;
      }
      i += 2;
      chunks.push(hasNewline ? '\n' : ' ');
      chunkStart = i;
      continue;
    }
    if (ch === '`') {
      i++;
      while (i < n && source[i] !== '`') i++;
      if (i < n) i++;
      continue;
    }
    if (ch === '"' || ch === '\'') {
      const quote = ch;
      i++;
      while (i < n && source[i] !== quote) {
        if (source[i] === '\\' && i + 1 < n) i++;
        i++;
      }
      if (i < n) i++;
      continue;
    }
    i++;
  }
  if (chunkStart === 0) return source;
  if (chunkStart < n) chunks.push(source.slice(chunkStart));
  return chunks.join('');
}

/**
 * 提取单个 Go 文件中可能影响 Wails bindings 的接口面文本：
 * - main.go、enter.go、go.mod：保留去注释全量内容（覆盖 Bind 与 RegisterServices 注册逻辑）
 * - 其余 .go 文件：保留 //go:build 指令、顶层 package/import/type/const/var 与顶层 func 签名，跳过函数体 { ... }
 */
export function extractGoBindingSurface(source, relPath) {
  const normalizedRel = relPath.replaceAll('\\', '/');
  if (normalizedRel === 'go.mod') {
    return source.replace(/\s+/g, ' ').trim();
  }
  const clean = stripGoComments(source);
  const base = basename(normalizedRel);
  if (normalizedRel === 'main.go' || base === 'enter.go') {
    return clean.replace(/\s+/g, ' ').trim();
  }

  let out = '';
  const n = clean.length;
  let braceDepth = 0;
  let parenDepth = 0;
  let bracketDepth = 0;
  let skippingFuncBody = false;
  let funcBodyStartDepth = 0;
  let inTopLevelFuncSig = false;
  let atTopLevelStmtStart = true;
  let lastIdent = '';

  const readStringLiteral = start => {
    const quote = clean[start];
    let i = start + 1;
    if (quote === '`') {
      while (i < n && clean[i] !== '`') i++;
      return i < n ? i + 1 : n;
    }
    while (i < n && clean[i] !== quote) {
      if (clean[i] === '\\' && i + 1 < n) i++;
      i++;
    }
    return i < n ? i + 1 : n;
  };

  for (let i = 0; i < n;) {
    const ch = clean[i];
    if (ch === '/' && clean[i + 1] === '/') {
      const start = i;
      i += 2;
      while (i < n && clean[i] !== '\n') i++;
      if (!skippingFuncBody) {
        out += clean.slice(start, i);
      }
      continue;
    }

    if (ch === '"' || ch === '\'' || ch === '`') {
      const end = readStringLiteral(i);
      if (!skippingFuncBody) {
        out += clean.slice(i, end);
        lastIdent = '';
        atTopLevelStmtStart = false;
      }
      i = end;
      continue;
    }

    if (!skippingFuncBody && ((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch === '_')) {
      const start = i;
      while (i < n && ((clean[i] >= 'a' && clean[i] <= 'z') || (clean[i] >= 'A' && clean[i] <= 'Z') || (clean[i] >= '0' && clean[i] <= '9') || clean[i] === '_')) {
        i++;
      }
      const word = clean.slice(start, i);
      if (braceDepth === 0 && parenDepth === 0 && bracketDepth === 0 && atTopLevelStmtStart) {
        if (word === 'func') {
          inTopLevelFuncSig = true;
        } else if (word === 'type' || word === 'const' || word === 'var' || word === 'import' || word === 'package') {
          inTopLevelFuncSig = false;
        }
      }
      lastIdent = word;
      atTopLevelStmtStart = false;
      out += word;
      continue;
    }

    if (ch === '{') {
      const isFuncBodyStart =
        !skippingFuncBody &&
        inTopLevelFuncSig &&
        braceDepth === 0 &&
        parenDepth === 0 &&
        bracketDepth === 0 &&
        lastIdent !== 'interface' &&
        lastIdent !== 'struct';
      if (isFuncBodyStart) {
        skippingFuncBody = true;
        funcBodyStartDepth = 0;
        inTopLevelFuncSig = false;
        braceDepth = 1;
        lastIdent = '';
        atTopLevelStmtStart = false;
        out += '{};';
        i++;
        continue;
      }
      braceDepth++;
      if (!skippingFuncBody) {
        lastIdent = '';
        atTopLevelStmtStart = false;
        out += ch;
      }
      i++;
      continue;
    }

    if (ch === '}') {
      braceDepth = Math.max(0, braceDepth - 1);
      if (skippingFuncBody) {
        if (braceDepth === funcBodyStartDepth) {
          skippingFuncBody = false;
          atTopLevelStmtStart = true;
        }
        i++;
        continue;
      }
      lastIdent = '';
      if (braceDepth === 0 && parenDepth === 0 && bracketDepth === 0) {
        atTopLevelStmtStart = true;
      }
      out += ch;
      i++;
      continue;
    }

    if (!skippingFuncBody) {
      if (ch === '(') {
        parenDepth++;
        lastIdent = '';
        atTopLevelStmtStart = false;
      } else if (ch === ')') {
        parenDepth = Math.max(0, parenDepth - 1);
        lastIdent = '';
        atTopLevelStmtStart = false;
      } else if (ch === '[') {
        bracketDepth++;
        lastIdent = '';
        atTopLevelStmtStart = false;
      } else if (ch === ']') {
        bracketDepth = Math.max(0, bracketDepth - 1);
        lastIdent = '';
        atTopLevelStmtStart = false;
      } else if (ch === '\n') {
        if (braceDepth === 0 && parenDepth === 0 && bracketDepth === 0) {
          atTopLevelStmtStart = true;
        }
      } else if (ch === ';') {
        lastIdent = '';
        if (braceDepth === 0 && parenDepth === 0 && bracketDepth === 0) {
          atTopLevelStmtStart = true;
        }
      } else if (ch !== ' ' && ch !== '\t' && ch !== '\r') {
        lastIdent = '';
        atTopLevelStmtStart = false;
      }
      out += ch;
    }
    i++;
  }

  return out.replace(/\s+/g, ' ').trim();
}

/** 同时计算 Go 绑定接口面指纹与 Go 源码全量内容指纹；单次扫描复用 mtime+size 缓存，防止非 Go 文件或目录抖动误触发重编译。 */
export function computeBackendFingerprints(rootDir, fileCache = null) {
  const files = collectBackendGoFiles(rootDir);
  const bindingHash = createHash('sha256');
  const sourceHash = createHash('sha256');
  const nextCache = fileCache ? {} : null;

  for (const fullPath of files) {
    const relPath = relative(rootDir, fullPath).replaceAll('\\', '/');
    let surfaceDigest = '';
    let rawDigest = '';
    let mtimeMs = 0;
    let size = 0;

    if (fileCache) {
      const st = statSync(fullPath);
      mtimeMs = Math.trunc(st.mtimeMs);
      size = st.size;
      const cached = fileCache[relPath];
      if (
        cached &&
        cached.m === mtimeMs &&
        cached.s === size &&
        typeof cached.h === 'string' &&
        typeof cached.r === 'string'
      ) {
        surfaceDigest = cached.h;
        rawDigest = cached.r;
      }
    }

    if (!surfaceDigest || !rawDigest) {
      const source = readFileSync(fullPath, 'utf8');
      rawDigest = createHash('sha256').update(source).digest('hex');
      const surface = extractGoBindingSurface(source, relPath);
      surfaceDigest = createHash('sha256').update(surface).digest('hex');
    }

    if (nextCache) {
      nextCache[relPath] = {m: mtimeMs, s: size, h: surfaceDigest, r: rawDigest};
    }
    bindingHash.update(`${relPath}\0${surfaceDigest}\n`);
    sourceHash.update(`${relPath}\0${rawDigest}\n`);
  }

  if (fileCache && nextCache) {
    for (const key of Object.keys(fileCache)) {
      if (!(key in nextCache)) delete fileCache[key];
    }
    Object.assign(fileCache, nextCache);
  }

  return {
    bindingFingerprint: bindingHash.digest('hex'),
    sourceFingerprint: sourceHash.digest('hex'),
  };
}

/** 计算全仓库 Wails 绑定接口面 SHA-256 指纹；可传入按文件 mtime+size 缓存表加速热检查。 */
export function computeBindingSurfaceFingerprint(rootDir, fileCache = null) {
  return computeBackendFingerprints(rootDir, fileCache).bindingFingerprint;
}
