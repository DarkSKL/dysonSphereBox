import {onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, type Ref} from 'vue';
import {modOperations} from '../../services/dysonSphere/mod/installed-mod-repository';

// =============== 页面安装器订阅 ===============
// 说明：首次挂载和 KeepAlive 激活可以在同一帧发生，单个页面只占用一份引用。
/** 向页面提供反馈和对话框的生命周期，写入中的任务由设备仓库继续跟踪。 */
export function useModOperations(onInactive: () => void): {
  active: Readonly<Ref<boolean>>;
  isDisposed: () => boolean;
} {
  const active = ref(true);
  let disposed = false;
  let release: (() => void) | undefined;

  function activate(): void {
    if (disposed) return;
    active.value = true;
    release ??= modOperations.retain();
  }

  function deactivate(): void {
    if (!active.value) return;
    active.value = false;
    release?.();
    release = undefined;
    onInactive();
  }

  onMounted(activate);
  onActivated(activate);
  onDeactivated(deactivate);
  onBeforeUnmount(() => {
    disposed = true;
    deactivate();
  });

  return {active, isDisposed: () => disposed};
}
