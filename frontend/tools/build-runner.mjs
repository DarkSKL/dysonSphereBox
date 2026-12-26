import {spawn} from 'node:child_process';
import {dirname, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

// 文件职责：同步星纪快照、构建主窗与内置悬浮页，并对本轮生成的声明执行类型检查。
// 使用：由 frontend/package.json 的 build 脚本调用。
// 边界：Vite 完成声明生成后才启动 vue-tsc，任一步骤失败都会中止打包。

const FRONTEND_DIR = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const VUE_TSC_BIN = resolve(FRONTEND_DIR, 'node_modules/vue-tsc/bin/vue-tsc.js');
const VITE_BIN = resolve(FRONTEND_DIR, 'node_modules/vite/bin/vite.js');
const SYNC_CHRONICLE_SCRIPT = resolve(FRONTEND_DIR, 'tools/sync-chronicle.mjs');
const BUILD_PET_SCRIPT = resolve(FRONTEND_DIR, 'tools/build-pet.mjs');
const VERIFY_SEED_PACKAGE_SCRIPT = resolve(FRONTEND_DIR, 'tools/seed/verify-package.mjs');

/** 运行子进程并实时转发输出，返回退出码。 */
function runNodeScript(scriptPath, args = [], nodeArgs = []) {
  return new Promise(resolveExit => {
    const child = spawn(process.execPath, [...nodeArgs, scriptPath, ...args], {
      cwd: FRONTEND_DIR,
      stdio: 'inherit',
    });
    child.on('error', err => {
      console.error(`[build] 启动失败 (${scriptPath}):`, err.message);
      resolveExit(1);
    });
    child.on('exit', code => resolveExit(code ?? 1));
  });
}

// 打包前先校验种子查找器预构建包、来源清单与许可，失败时禁止继续构建或沿用旧 dist。
const seedPackageCheck = await runNodeScript(VERIFY_SEED_PACKAGE_SCRIPT, []);
if (seedPackageCheck !== 0) process.exit(seedPackageCheck);

// 打包前先刷新星纪内嵌快照，各渠道均不可用时沿用已有快照。
if (await runNodeScript(SYNC_CHRONICLE_SCRIPT)) process.exit(1);
if (await runNodeScript(VITE_BIN, ['build'])) process.exit(1);

// 主包先清空 dist 并生成本轮声明，再以独立进程写入悬浮页，避免污染主包插件和环境。
if (await runNodeScript(BUILD_PET_SCRIPT)) process.exit(1);

// Vite 完成后核对提取出的 WASM 摘要与随包许可副本，避免半成品被发布脚本打包。
const builtSeedPackageCheck = await runNodeScript(VERIFY_SEED_PACKAGE_SCRIPT, ['--dist']);
if (builtSeedPackageCheck !== 0) process.exit(builtSeedPackageCheck);

console.log('[build] 正在检查本轮构建生成的组件和路由类型...');
// 为全量 Vue 类型分析预留 4 GiB 堆空间，避免默认堆上限导致检查进程提前退出。
const typecheckCode = await runNodeScript(VUE_TSC_BIN, [
  '--project', 'tsconfig.build.json',
  '--noEmit', '--incremental', '--tsBuildInfoFile', '.cache/build/vue-tsc.tsbuildinfo',
], ['--max-old-space-size=4096']);
if (typecheckCode !== 0) process.exit(typecheckCode);
