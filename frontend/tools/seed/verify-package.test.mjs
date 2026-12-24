// 文件职责：为种子查找器包校验器提供正向夹具与缺件、损坏、错版、越界路径、未支持能力等负例。
// 使用：node --test tools/seed/verify-package.test.mjs；测试只构造临时文件，不依赖 Rust 或构建产物。

import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, unlinkSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {dirname, join, resolve} from 'node:path';
import test from 'node:test';
import {fileURLToPath} from 'node:url';
import {verifyBuiltOutput, verifyPackage} from './verify-package.mjs';

const TEST_DIR = dirname(fileURLToPath(import.meta.url));
const REAL_FRONTEND_DIR = resolve(TEST_DIR, '../..');
const FIXTURES = JSON.parse(readFileSync(new URL('./fixtures.json', import.meta.url), 'utf8'));
const PACKAGE_DIR_NAME = 'src/packages/DSP-Seed-Finder';

function digest(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function writeFixtureFile(root, relativePath, content) {
  const absolute = join(root, relativePath);
  mkdirSync(dirname(absolute), {recursive: true});
  writeFileSync(absolute, content);
  return {absolute, bytes: typeof content === 'string' ? Buffer.byteLength(content) : content.length, sha256: digest(content)};
}

function createFixture() {
  const frontendDir = mkdtempSync(join(tmpdir(), 'seed-package-test-'));
  const packageDir = join(frontendDir, PACKAGE_DIR_NAME);
  const versionSource = [
    `export const ENGINE_VERSION = '${FIXTURES.engineVersion}'`,
    `export const PROTOCOL_VERSION = ${FIXTURES.protocolVersion}`,
    `export const RULE_VERSION = ${FIXTURES.ruleVersion}`,
    '',
  ].join('\n');
  writeFixtureFile(frontendDir, `${PACKAGE_DIR_NAME}/src/version.ts`, versionSource);

  const contents = {
    'dsp_seed_finder.js': 'export default async function init() {}\n',
    'dsp_seed_finder_bg.wasm': Buffer.from([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, 0x00]),
    'dsp_seed_finder.d.ts': 'export default function init(): Promise<void>\n',
    'dsp_seed_finder_bg.wasm.d.ts': 'export const memory: WebAssembly.Memory\n',
  };
  const files = FIXTURES.files.map((path) => {
    const content = contents[path];
    const written = writeFixtureFile(packageDir, path, content);
    return {path, bytes: written.bytes, sha256: written.sha256};
  });
  const licenseContents = new Map();
  const licenseFiles = FIXTURES.licenseFiles.map((path, index) => {
    const content = `fixture license ${path} #${index}\n`;
    licenseContents.set(path, content);
    const written = writeFixtureFile(frontendDir, path, content);
    return {path, bytes: written.bytes, sha256: written.sha256};
  });
  const manifest = {
    schemaVersion: FIXTURES.schemaVersion,
    package: FIXTURES.package,
    name: 'DSP-Seed-Finder',
    engineVersion: FIXTURES.engineVersion,
    protocolVersion: FIXTURES.protocolVersion,
    ruleVersion: FIXTURES.ruleVersion,
    upstream: {
      project: 'DSP-Seed-Finder',
      repository: 'https://github.com/DoubleUTH/DSP-Seed-Finder',
      license: 'Apache-2.0',
      referenceCommit: '49c02c55471cc2343365355da11d63e61dd9d527',
      referenceCommitVerified: false,
      note: '测试夹具来源说明：不代表已核实上游提交。',
    },
    capabilities: structuredClone(FIXTURES.capabilities),
    files,
    licenseFiles,
  };
  writeFixtureFile(packageDir, 'manifest.json', `${JSON.stringify(manifest, null, 2)}\n`);
  return {frontendDir, packageDir, manifest, licenseContents};
}

function withFixture(fn) {
  const fixture = createFixture();
  try {
    fn(fixture);
  } finally {
    rmSync(fixture.frontendDir, {recursive: true, force: true});
  }
}

function writeManifest(fixture, manifest) {
  writeFileSync(join(fixture.packageDir, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
}

function assertThrowsMessage(fn, pattern) {
  assert.throws(fn, (error) => {
    assert.match(String(error?.message), pattern);
    return true;
  });
}

test('有效源码包通过清单、摘要、版本、能力与许可校验', () => {
  withFixture((fixture) => {
    const result = verifyPackage({frontendDir: fixture.frontendDir});
    assert.equal(result.artifacts.length, FIXTURES.files.length);
    assert.equal(result.licenses.length, FIXTURES.licenseFiles.length);
    assert.equal(result.capabilities.estimateVeins, true);
    assert.equal(result.capabilities.actualVeins, false);
  });
});

test('缺少产物文件时阻断', () => {
  withFixture((fixture) => {
    unlinkSync(join(fixture.packageDir, 'dsp_seed_finder.js'));
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /缺少文件/);
  });
});

test('产物被修改后摘要或长度不符时阻断', () => {
  withFixture((fixture) => {
    writeFileSync(join(fixture.packageDir, 'dsp_seed_finder_bg.wasm'), Buffer.alloc(17, 1));
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /字节数不符/);
  });
  withFixture((fixture) => {
    const jsPath = join(fixture.packageDir, 'dsp_seed_finder.js');
    writeFileSync(jsPath, readFileSync(jsPath, 'utf8').replace('init', 'INIT'));
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /摘要不符/);
  });
});

test('version.ts 与清单版本错配时阻断', () => {
  withFixture((fixture) => {
    writeFixtureFile(
      fixture.frontendDir,
      `${PACKAGE_DIR_NAME}/src/version.ts`,
      "export const ENGINE_VERSION = 'different-engine'\nexport const PROTOCOL_VERSION = 1\nexport const RULE_VERSION = 1\n",
    );
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /engineVersion/);
  });
});

test('清单路径越出包或目录时阻断', () => {
  withFixture((fixture) => {
    fixture.manifest.files[0].path = '../escape.js';
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /路径非法/);
  });
  withFixture((fixture) => {
    fixture.manifest.files[0].path = 'C:/Windows/system32/cmd.exe';
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /路径非法/);
  });
  withFixture((fixture) => {
    fixture.manifest.licenseFiles[0].path = 'src/packages/DSP-Seed-Finder/dsp_seed_finder.js';
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /public\/licenses/);
  });
});

test('未声明的可执行产物或未知文件集合阻断', () => {
  withFixture((fixture) => {
    writeFileSync(join(fixture.packageDir, 'dsp_seed_finder_extra.wasm'), Buffer.from('extra'));
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /未在清单声明/);
  });
  withFixture((fixture) => {
    fixture.manifest.files.pop();
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /文件集合不符/);
  });
});

test('删除许可文件或篡改许可摘要时阻断', () => {
  withFixture((fixture) => {
    unlinkSync(join(fixture.frontendDir, 'public/licenses/dsp-seed-finder/LICENSE.txt'));
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /缺少文件/);
  });
  withFixture((fixture) => {
    writeFileSync(join(fixture.frontendDir, 'public/licenses/dsp-seed-finder/LICENSE.txt'), 'tampered');
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /摘要不符|字节数不符/);
  });
});

test('声明不支持的矿量模式、HiveCount 或额外能力时阻断', () => {
  withFixture((fixture) => {
    fixture.manifest.capabilities.actualVeins = true;
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /actualVeins/);
  });
  withFixture((fixture) => {
    fixture.manifest.capabilities.hiveCountRule = true;
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /hiveCountRule/);
  });
  withFixture((fixture) => {
    fixture.manifest.capabilities.useExternalService = true;
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /字段集合不符/);
  });
  withFixture((fixture) => {
    fixture.manifest.capabilities.ruleTypes.push('HiveCount');
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /ruleTypes/);
  });
  withFixture((fixture) => {
    fixture.manifest.upstream.referenceCommitVerified = true;
    writeManifest(fixture, fixture.manifest);
    assertThrowsMessage(() => verifyPackage({frontendDir: fixture.frontendDir}), /referenceCommitVerified/);
  });
});

test('构建输出必须包含匹配摘要的 WASM 与全部许可副本', () => {
  withFixture((fixture) => {
    const distDir = join(fixture.frontendDir, 'dist');
    writeFixtureFile(fixture.frontendDir, 'dist/index.html', '<!doctype html><title>seed</title>');
    writeFixtureFile(fixture.frontendDir, 'dist/assets/index-abc.wasm', fixture.manifest.files[1].path === 'dsp_seed_finder_bg.wasm'
      ? readFileSync(join(fixture.packageDir, 'dsp_seed_finder_bg.wasm'))
      : Buffer.alloc(0));
    for (const [relativePath, content] of fixture.licenseContents) {
      writeFixtureFile(fixture.frontendDir, `dist/${relativePath.replace(/^public\//, '')}`, content);
    }
    const built = verifyBuiltOutput({frontendDir: fixture.frontendDir, distDir});
    assert.match(built.builtWasm, /index-abc\.wasm$/);

    unlinkSync(join(distDir, 'licenses/dsp-seed-finder/LICENSE.txt'));
    assertThrowsMessage(() => verifyBuiltOutput({frontendDir: fixture.frontendDir, distDir}), /缺少许可文件/);
  });
  withFixture((fixture) => {
    const distDir = join(fixture.frontendDir, 'dist');
    writeFixtureFile(fixture.frontendDir, 'dist/index.html', '<!doctype html>');
    writeFixtureFile(fixture.frontendDir, 'dist/assets/index-abc.wasm', Buffer.from('wrong wasm'));
    assertThrowsMessage(() => verifyBuiltOutput({frontendDir: fixture.frontendDir, distDir}), /WASM 资源数量异常/);
  });
});

test('仓库内真实预构建包通过当前清单校验', () => {
  const result = verifyPackage({frontendDir: REAL_FRONTEND_DIR});
  assert.equal(result.manifest.engineVersion, FIXTURES.engineVersion);
  assert.equal(result.artifacts.length, 4);
  assert.ok(existsSync(join(result.packageDir, 'dsp_seed_finder.js')));
});
