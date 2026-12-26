import {useMessage} from 'naive-ui';
import {onBeforeUnmount, onMounted, shallowRef, watch} from 'vue';
import {useRouter} from 'vue-router';

import {ConsumePendingDeepLink} from '../../../wailsjs/go/main/App';
import {EventsOn} from '../../../wailsjs/runtime/runtime';
import {accountSessionKey, accountSessionReady, requestOpenAccountModal} from '../../services/system/account';
import {serverAddressReady, serverEffectiveAddress} from '../../services/system/server';
import {marketError, pendingMarketTarget, resolveMarketShare} from '../../services/community/market';
import type {MarketTarget} from '../../types/market';

// =============== 市场公开分享 ===============
// 说明：短码只解析一次。登录续跳保留已解析的目标，新意图使旧请求和导航结果失效。
const marketIntent = shallowRef<{text: string} | {target: MarketTarget; prompted?: boolean}>();

/** 接收桌面短码、官网链接或粘贴的市场分享文案。 */
export function requestMarketShare(text: string): void {
  pendingMarketTarget.value = undefined;
  marketIntent.value = {text};
}

// =============== 待处理的论坛分享 ===============
// 说明：桌面唤起与搜索栏共同提交意图，论坛激活后按当前会话解析。
export const pendingShareCode = shallowRef<string>();
export const pendingShareRevision = shallowRef(0);

/** 暂存要打开的分享短码；重复唤起同一短码时递增修订号以重新触发登录引导或页面跳转。 */
export function requestForumShare(code: string): void {
  pendingShareCode.value = code;
  pendingShareRevision.value += 1;
}

// =============== 桌面事件与登录续跳 ===============
// 说明：应用根部只安装一个监听。Wails 事件用来唤醒读取，绑定统一交付冷启动和热启动参数。
/** 桌面分享统一入口。市场使用公开短码解析，游客可直接在模组页浏览社区模组。 */
export function useForumDeepLink(): void {
  const router = useRouter();
  const message = useMessage();
  let unsubscribe: (() => void) | undefined;
  let disposed = false;
  let draining = false;
  let drainRequested = false;
  let loginPromptRevision = -1;

  async function drainPendingLinks(): Promise<void> {
    drainRequested = true;
    if (draining) return;
    draining = true;
    try {
      while (drainRequested && !disposed) {
        drainRequested = false;
        while (!disposed) {
          const target = await ConsumePendingDeepLink();
          if (!target || disposed) break;
          if (target.kind === 'market') requestMarketShare(target.shareCode);
          else requestForumShare(target.shareCode);
        }
      }
    } catch (error) {
      console.warn('读取桌面分享深链失败', error);
    } finally {
      draining = false;
    }
  }

  // 启动时地址尚未初始化，保留未解析的冷启动短码。切服后不再使用原服务器下的资源编号。
  watch(serverEffectiveAddress, () => {
    if (serverAddressReady.value || (marketIntent.value && 'target' in marketIntent.value)) {
      marketIntent.value = undefined;
    }
  }, {flush: 'sync'});

  watch([marketIntent, serverAddressReady], async ([intent, ready]) => {
    if (!intent || !('text' in intent) || !ready) return;
    const server = serverEffectiveAddress.value;
    const current = () => !disposed && marketIntent.value === intent && serverEffectiveAddress.value === server;
    try {
      const target = await resolveMarketShare(intent.text, true);
      if (current()) marketIntent.value = {target};
    } catch (error) {
      if (!current()) return;
      marketIntent.value = undefined;
      message.error(marketError(error).message);
    }
  }, {immediate: true});

  watch([marketIntent, accountSessionKey, accountSessionReady, serverAddressReady], async ([intent, key, ready, serverReady]) => {
    if (!intent || !('target' in intent) || !serverReady) return;
    const {target} = intent;
    if (!key && target.resourceType !== 'mod') {
      // 避免自动登录校验尚未完成时误弹登录框，取消登录后仍可在同一服务器续跳。
      if (!ready || intent.prompted) return;
      intent.prompted = true;
      message.info('请先登录社区账号以查看分享的资源');
      requestOpenAccountModal();
      return;
    }
    const path = key ? '/community/market' : '/dysonSphere/mod';
    const current = () => !disposed && marketIntent.value === intent && accountSessionKey.value === key && serverAddressReady.value;
    try {
      if (router.currentRoute.value.path !== path) await router.push(path);
      if (!current()) return;
      if (router.currentRoute.value.path !== path) throw new Error('暂时无法打开资源市场页面');
      pendingMarketTarget.value = target;
    } catch (error) {
      if (current()) message.error(marketError(error).message);
    } finally {
      if (current()) marketIntent.value = undefined;
    }
  }, {immediate: true});

  watch([pendingShareCode, pendingShareRevision, accountSessionReady, accountSessionKey, serverAddressReady], ([code, revision, ready, key, serverReady]) => {
    if (!code || key) loginPromptRevision = -1;
    if (!code || !ready) return;
    if (!key) {
      if (loginPromptRevision === revision) return;
      loginPromptRevision = revision;
      message.info('请先登录社区账号以查看分享的帖子');
      requestOpenAccountModal();
      return;
    }
    if (serverReady && router.currentRoute.value.path !== '/community/forum') {
      void router.push('/community/forum').catch((error: unknown) => {
        console.warn('打开论坛分享页面失败', error);
        message.error('无法打开论坛页面，请稍后重试');
      });
    }
  });

  onMounted(() => {
    const runtime = (window as Window & {runtime?: {EventsOnMultiple?: unknown}}).runtime;
    if (typeof runtime?.EventsOnMultiple !== 'function') return;
    unsubscribe = EventsOn('system:deepLink', () => { void drainPendingLinks(); });
    void drainPendingLinks();
  });
  onBeforeUnmount(() => {
    disposed = true;
    unsubscribe?.();
  });
}
