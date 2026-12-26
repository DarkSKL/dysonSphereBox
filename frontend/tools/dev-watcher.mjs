import {spawn} from 'node:child_process';
import {readFileSync} from 'node:fs';
import {createServer} from 'node:net';
import {dirname, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
import {cleanupViteLockForPid, pruneStaleViteDevLocks} from './vite-lock.mjs';

// 文件职责：预备悬浮页并桥接原生 wails dev 与 Vite 开发服务器。
// 使用：配置于 wails.json 的 frontend:dev:watcher，在直接运行 wails dev 时自动生效。
// 边界：保留 Wails 标准输出协议和 Vite 并行启动，不参与生产构建。

const FRONTEND_DIR = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const VITE_BIN = resolve(FRONTEND_DIR, 'node_modules/vite/bin/vite.js');
const VITE_PKG = resolve(FRONTEND_DIR, 'node_modules/vite/package.json');

/** 读取当前已安装的 Vite 版本号（带 v 前缀），供 Wails stdout_scanner 即时识别。 */
function readViteVersion() {
  try {
    const pkg = JSON.parse(readFileSync(VITE_PKG, 'utf8'));
    return pkg?.version ? `v${pkg.version}` : 'v8.0.0';
  } catch {
    return 'v8.0.0';
  }
}

/** 从指定起始端口起探测首个可用本机端口，避免 Vite 打印端口冲突提示干扰 Wails 版本解析。 */
function findFreePort(startPort = 5173) {
  return new Promise((resolvePort, rejectPort) => {
    const tryPort = port => {
      const server = createServer();
      server.unref();
      server.once('error', err => {
        if (err && err.code === 'EADDRINUSE' && port < startPort + 100) {
          tryPort(port + 1);
        } else {
          rejectPort(err);
        }
      });
      server.listen(port, '127.0.0.1', () => {
        const address = server.address();
        const chosen = typeof address === 'object' && address ? address.port : port;
        server.close(() => resolvePort(chosen));
      });
    };
    tryPort(startPort);
  });
}

const viteVersion = readViteVersion();
await pruneStaleViteDevLocks(FRONTEND_DIR);
// 先报告版本以免构建耗时触发 Wails 探测超时，地址在悬浮页完整写入后再交付。
process.stdout.write(`  VITE ${viteVersion}  ready in 0 ms\n\n`);
const petBuild = spawn(process.execPath, [resolve(FRONTEND_DIR, 'tools/build-pet.mjs')], {
  cwd: FRONTEND_DIR,
  stdio: ['ignore', 'ignore', 'inherit'],
});
const petReady = new Promise(resolveExit => {
  petBuild.once('error', err => {
    console.error('[dev-watcher] 生成悬浮页失败:', err.message);
    resolveExit(1);
  });
  petBuild.once('close', code => resolveExit(code ?? 1));
});

const port = await findFreePort(5173);
const child = spawn(process.execPath, [VITE_BIN, '--port', String(port), '--strictPort'], {
  cwd: FRONTEND_DIR,
  stdio: ['ignore', 'pipe', 'inherit'],
});

// 过滤 Vite 二次打印的 Local:/VITE 欢迎行，避免重复写入 Wails 缓冲通道，同时保留 HMR 与报错日志。
child.stdout.on('data', chunk => {
  const text = chunk.toString('utf8');
  const filtered = text
    .split(/\r?\n/)
    .filter(line => !/^\s*(?:➜\s*Local:|➜\s*Network:|VITE\s+v\d)/i.test(line.replace(/\x1B\[[0-?]*[ -/]*[@-~]/g, '')))
    .join('\n');
  if (filtered.trim()) process.stdout.write(`${filtered}\n`);
});

const killChild = () => {
  const childPid = child.pid;
  for (const worker of [child, petBuild]) {
    if (!worker.killed && worker.exitCode === null && worker.signalCode === null) worker.kill();
  }
  cleanupViteLockForPid(FRONTEND_DIR, childPid);
};
process.on('SIGINT', killChild);
process.on('SIGTERM', killChild);
process.on('exit', killChild);

child.on('error', err => {
  console.error('[dev-watcher] 启动 Vite 失败:', err.message);
  process.exit(1);
});
child.on('exit', code => {
  process.exit(code ?? 0);
});

const petCode = await petReady;
if (petCode !== 0) process.exit(petCode);
process.stdout.write(`  ➜  Local:   http://localhost:${port}/\n`);
