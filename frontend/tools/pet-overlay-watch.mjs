import {execFile} from 'node:child_process';
import {relative, resolve} from 'node:path';
import {promisify} from 'node:util';

const run = promisify(execFile);
const events = ['add', 'change', 'unlink'];

// 与 overlay/main.ts 的本地依赖保持一致。图鉴、文档和构建产物不参与悬浮页更新。
function isOverlayInput(file) {
  if (file === 'pet-overlay.html' || file === 'src/pet/size.ts' || file === 'src/pet/catalog.ts') return true;
  return /^src\/pet\/(?:overlay|renderer|tools)\/.+\.(?:[jt]s|vue|css|scss|sass)$/.test(file)
    && !/\.(?:d|test|spec)\.[jt]s$/.test(file);
}

// 首次构建由启动器负责。只旁听 Vite 的文件事件，保留主窗原有的热更新流程。
export function petOverlayWatchPlugin() {
  let dispose;
  return {
    name: 'dsbox-pet-overlay-watch',
    apply: 'serve',
    configureServer({watcher, config: {root, logger}}) {
      if (dispose) return;
      let timer;
      let running;
      let pending = false;

      // 连续保存只触发一次；构建期间的变化合并到下一轮，失败后仍可通过保存重试。
      function schedule() {
        pending = true;
        if (running) return;
        clearTimeout(timer);
        timer = setTimeout(() => {
          pending = false;
          running = run(process.execPath, ['tools/build-pet.mjs'], {cwd: root, windowsHide: true})
            .then(({stdout}) => logger.info(stdout.trim()))
            .catch(error => logger.error('[pet] 悬浮页重建失败，保留上一版。' + error.message))
            .finally(() => {
              running = undefined;
              if (pending) schedule();
            });
        }, 150);
      }

      function onChange(file) {
        const path = relative(root, resolve(root, file)).replaceAll('\\', '/');
        if (isOverlayInput(path)) schedule();
      }

      for (const event of events) watcher.on(event, onChange);
      dispose = () => {
        for (const event of events) watcher.off(event, onChange);
        clearTimeout(timer);
        pending = false;
        return running;
      };
    },
    async closeBundle() {
      // 关闭或重载服务时取消排队任务，等待正在写入的独立构建自然结束。
      await dispose?.();
      dispose = undefined;
    },
  };
}
