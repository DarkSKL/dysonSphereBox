// 文件职责：校验地图种子查找器预构建产物的清单、文件摘要、版本、能力声明和随包许可，并校验生产构建输出副本。
// 使用：由 build-runner.mjs 在构建前后调用，也可通过 node --test tools/seed/verify-package.test.mjs 导入负例函数。
// 边界：不依赖 Rust 工具链、不修改产物、不访问网络；发现缺件、越界路径、版本错配或未声明能力时抛出错误。

import {createHash} from 'node:crypto';
import {existsSync, readFileSync, readdirSync, statSync} from 'node:fs';
import {isAbsolute, join, relative, resolve, sep} from 'node:path';
import {fileURLToPath, pathToFileURL} from 'node:url';

const SCRIPT_DIR = fileURLToPath(new URL('.', import.meta.url));
const FRONTEND_DIR = resolve(SCRIPT_DIR, '../..');
const PACKAGE_RELATIVE = 'src/packages/DSP-Seed-Finder';
const FIXTURES = JSON.parse(readFileSync(new URL('./fixtures.json', import.meta.url), 'utf8'));
const PACKAGE = FIXTURES.package;
const EXPECTED_FILES = FIXTURES.files;
const EXPECTED_LICENSES = FIXTURES.licenseFiles;
const EXPECTED_CAPABILITY_KEYS = Object.keys(FIXTURES.capabilities).sort();
const EXPECTED_RULES = FIXTURES.capabilities.ruleTypes;
const SHA256_PATTERN = /^[a-f0-9]{64}$/;
const SAFE_RELATIVE_PATH = /^(?!\/)(?!.*\\)(?!.*(?:^|\/)\.\.(?:\/|$))(?!.*(?:^|\/)\.(?:\/|$))[A-Za-z0-9._/-]+$/;

/** 计算字节内容的 SHA-256 摘要。 */
export function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function fail(message) {
  throw new Error(`[seed-package] ${message}`);
}

function isPlainObject(value) {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function assertPlainObject(value, label) {
  if (!isPlainObject(value)) fail(`${label} 必须为对象`);
  return value;
}

/** 校验相对路径不得逃逸出指定根目录，返回归一化后的绝对路径。 */
function resolveContainedPath(root, relativePath, label) {
  if (typeof relativePath !== 'string' || !SAFE_RELATIVE_PATH.test(relativePath)) {
    fail(`${label} 路径非法：${String(relativePath)}`);
  }
  if (isAbsolute(relativePath)) fail(`${label} 不允许绝对路径：${relativePath}`);
  const absolute = resolve(root, relativePath);
  const rel = relative(root, absolute);
  if (!rel || rel === '..' || rel.startsWith(`..${sep}`) || isAbsolute(rel)) {
    fail(`${label} 路径越出允许目录：${relativePath}`);
  }
  return absolute;
}

/** 从 version.ts 读取三个版本常量并与清单比对。 */
export function readSourceVersions(versionFile) {
  if (!existsSync(versionFile)) fail('缺少 src/version.ts');
  const source = readFileSync(versionFile, 'utf8');
  const pick = (name) => {
    const match = source.match(new RegExp(`export const ${name} =\\s*(['"]?)([^'";\\s]+)\\1`));
    if (!match) fail(`version.ts 缺少 ${name}`);
    return match[2];
  };
  return {
    engineVersion: pick('ENGINE_VERSION'),
    protocolVersion: Number(pick('PROTOCOL_VERSION')),
    ruleVersion: Number(pick('RULE_VERSION')),
  };
}

/** 校验清单顶层字段、版本、来源说明和受支持能力；未知能力字段一律拒绝。 */
export function validateManifestSchema(manifest, sourceVersions) {
  assertPlainObject(manifest, 'manifest');
  if (manifest.schemaVersion !== FIXTURES.schemaVersion) fail('schemaVersion 不受支持');
  if (manifest.package !== PACKAGE) fail('package 标识不匹配');
  if (typeof manifest.name !== 'string' || !manifest.name.trim()) fail('缺少包名 name');

  const expectedVersions = sourceVersions || FIXTURES;
  if (manifest.engineVersion !== expectedVersions.engineVersion) fail(`engineVersion 与源码不一致：${manifest.engineVersion}`);
  if (manifest.protocolVersion !== expectedVersions.protocolVersion) fail(`protocolVersion 与源码不一致：${manifest.protocolVersion}`);
  if (manifest.ruleVersion !== expectedVersions.ruleVersion) fail(`ruleVersion 与源码不一致：${manifest.ruleVersion}`);

  const upstream = assertPlainObject(manifest.upstream, 'upstream');
  if (upstream.project !== 'DSP-Seed-Finder') fail('upstream.project 不匹配');
  if (upstream.repository !== 'https://github.com/DoubleUTH/DSP-Seed-Finder') fail('upstream.repository 不匹配');
  if (upstream.license !== 'Apache-2.0') fail('upstream.license 必须为 Apache-2.0');
  if (typeof upstream.referenceCommit !== 'string' || !/^[a-f0-9]{40}$/.test(upstream.referenceCommit)) {
    fail('upstream.referenceCommit 必须为 40 位提交号');
  }
  if (upstream.referenceCommitVerified !== false) {
    fail('当前批次未核实精确上游提交，referenceCommitVerified 必须保持 false');
  }
  if (typeof upstream.note !== 'string' || upstream.note.trim().length < 8) fail('upstream.note 缺少来源说明');

  const capabilities = assertPlainObject(manifest.capabilities, 'capabilities');
  const keys = Object.keys(capabilities).sort();
  if (JSON.stringify(keys) !== JSON.stringify(EXPECTED_CAPABILITY_KEYS)) {
    fail(`capabilities 字段集合不符：${keys.join(', ')}`);
  }
  for (const flag of ['singleSeed', 'rangeSearch', 'estimateVeins']) {
    if (capabilities[flag] !== true) fail(`capabilities.${flag} 必须为 true`);
  }
  for (const flag of ['actualVeins', 'hiveCountRule']) {
    if (capabilities[flag] !== false) fail(`当前预构建产物不支持 ${flag}，清单不得声明为 true`);
  }
  if (capabilities.oilRuleFactor !== 25000) fail('capabilities.oilRuleFactor 必须为 25000');
  if (capabilities.oilDisplayFactor !== 0.00004) fail('capabilities.oilDisplayFactor 必须为 0.00004');
  if (capabilities.maxRangeLength !== FIXTURES.capabilities.maxRangeLength) fail('capabilities.maxRangeLength 不匹配');
  if (capabilities.maxRetainedHits !== 1000) fail('capabilities.maxRetainedHits 不匹配');
  if (!Array.isArray(capabilities.ruleTypes) || JSON.stringify(capabilities.ruleTypes) !== JSON.stringify(EXPECTED_RULES)) {
    fail('capabilities.ruleTypes 与已验证规则集合不一致');
  }
  return capabilities;
}

function validateFileEntries(entries, label, root, expectedPaths, options = {}) {
  if (!Array.isArray(entries) || entries.length === 0) fail(`${label} 必须为非空数组`);
  const seen = new Set();
  const verified = [];
  for (const entry of entries) {
    const item = assertPlainObject(entry, `${label} 项`);
    if (Object.keys(item).sort().join(',') !== 'bytes,path,sha256') {
      fail(`${label} 项字段必须仅为 path、bytes、sha256`);
    }
    const absolute = resolveContainedPath(root, item.path, label);
    if (options.requiredPrefix && !item.path.startsWith(options.requiredPrefix)) {
      fail(`${label} 路径必须位于 ${options.requiredPrefix} 内：${item.path}`);
    }
    if (seen.has(item.path)) fail(`${label} 存在重复路径：${item.path}`);
    seen.add(item.path);
    if (!Number.isSafeInteger(item.bytes) || item.bytes <= 0) fail(`${label} 字节上限或长度非法：${item.path}`);
    if (typeof item.sha256 !== 'string' || !SHA256_PATTERN.test(item.sha256)) fail(`${label} 摘要格式非法：${item.path}`);
    if (!existsSync(absolute)) fail(`缺少文件：${item.path}`);
    const stat = statSync(absolute);
    if (!stat.isFile()) fail(`目标不是常规文件：${item.path}`);
    if (stat.size !== item.bytes) fail(`文件字节数不符：${item.path}（清单 ${item.bytes}，实际 ${stat.size}）`);
    const digest = sha256(readFileSync(absolute));
    if (digest !== item.sha256) fail(`文件摘要不符：${item.path}`);
    verified.push({path: item.path, absolute, bytes: item.bytes, sha256: digest});
  }
  if (expectedPaths) {
    const expected = [...expectedPaths].sort();
    const actual = [...seen].sort();
    if (JSON.stringify(actual) !== JSON.stringify(expected)) {
      fail(`${label} 文件集合不符，应为 ${expected.join(', ')}，实际为 ${actual.join(', ')}`);
    }
  }
  return verified;
}

function scanUndeclaredArtifacts(packageDir, declaredPaths) {
  const declared = new Set(declaredPaths);
  for (const entry of readdirSync(packageDir, {withFileTypes: true})) {
    if (!entry.isFile()) continue;
    if (!entry.name.startsWith('dsp_seed_finder')) continue;
    if (!declared.has(entry.name)) fail(`存在未在清单声明的产物文件：${entry.name}`);
  }
}

/** 校验源码包及其许可副本；frontendDir 默认为 frontend 目录，便于测试构造隔离夹具。 */
export function verifyPackage({frontendDir = FRONTEND_DIR} = {}) {
  const packageDir = join(frontendDir, PACKAGE_RELATIVE);
  const manifestPath = join(packageDir, 'manifest.json');
  if (!existsSync(manifestPath)) fail(`缺少清单：${manifestPath}`);
  const manifest = assertPlainObject(JSON.parse(readFileSync(manifestPath, 'utf8')), 'manifest');
  const sourceVersions = readSourceVersions(join(packageDir, 'src/version.ts'));
  const capabilities = validateManifestSchema(manifest, sourceVersions);
  const artifacts = validateFileEntries(manifest.files, 'manifest.files', packageDir, EXPECTED_FILES);
  scanUndeclaredArtifacts(packageDir, artifacts.map((item) => item.path));
  const licenses = validateFileEntries(
    manifest.licenseFiles,
    'manifest.licenseFiles',
    frontendDir,
    EXPECTED_LICENSES,
    {requiredPrefix: 'public/licenses/dsp-seed-finder/'},
  );
  return {packageDir, manifestPath, manifest, capabilities, artifacts, licenses};
}

function findMatchingAssets(assetsDir, bytes, sha256Value) {
  if (!existsSync(assetsDir) || !statSync(assetsDir).isDirectory()) return [];
  const matches = [];
  for (const entry of readdirSync(assetsDir, {withFileTypes: true})) {
    if (!entry.isFile()) continue;
    const absolute = join(assetsDir, entry.name);
    const stat = statSync(absolute);
    if (stat.size !== bytes) continue;
    if (sha256(readFileSync(absolute)) === sha256Value) matches.push(absolute);
  }
  return matches;
}

/** 校验 Vite 生产构建的 dist 副本：许可文件必须齐备，WASM 必须存在且摘要与源码包一致。 */
export function verifyBuiltOutput({frontendDir = FRONTEND_DIR, distDir = join(frontendDir, 'dist')} = {}) {
  const result = verifyPackage({frontendDir});
  if (!existsSync(distDir) || !statSync(distDir).isDirectory()) fail(`缺少构建输出目录：${distDir}`);
  if (!existsSync(join(distDir, 'index.html'))) fail('构建输出缺少 index.html');
  const wasmEntry = result.manifest.files.find((item) => item.path.endsWith('.wasm'));
  if (!wasmEntry) fail('清单缺少 WASM 产物');
  const matches = findMatchingAssets(join(distDir, 'assets'), wasmEntry.bytes, wasmEntry.sha256);
  if (matches.length !== 1) fail(`构建输出中匹配清单摘要的 WASM 资源数量异常：${matches.length}`);
  for (const license of result.licenses) {
    const builtPath = join(distDir, license.path.replace(/^public[\\/]/, ''));
    if (!existsSync(builtPath)) fail(`构建输出缺少许可文件：${license.path}`);
    if (sha256(readFileSync(builtPath)) !== license.sha256) fail(`构建输出许可摘要不符：${license.path}`);
  }
  return {...result, distDir, builtWasm: matches[0]};
}

function formatSummary(result, mode) {
  const lines = [
    `[seed-package] 校验通过（${mode}）：${result.manifest.package} ${result.manifest.engineVersion}（协议 ${result.manifest.protocolVersion}，规则 ${result.manifest.ruleVersion}）`,
    `[seed-package] 产物 ${result.artifacts.length} 个，许可文件 ${result.licenses.length} 个，能力：估算矿量 / 区间搜索 / 无实际矿量与 HiveCount。`,
  ];
  if (result.builtWasm) lines.push(`[seed-package] 构建 WASM：${result.builtWasm}`);
  return lines.join('\n');
}

function main() {
  const args = process.argv.slice(2);
  try {
    if (args.includes('--dist')) {
      console.log(formatSummary(verifyBuiltOutput(), '构建输出'));
    } else if (args.length === 0) {
      console.log(formatSummary(verifyPackage(), '源码包'));
    } else {
      fail(`未知参数：${args.join(' ')}`);
    }
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exit(1);
  }
}

const executedPath = process.argv[1] ? pathToFileURL(resolve(process.argv[1])).href : '';
if (executedPath === import.meta.url) main();
