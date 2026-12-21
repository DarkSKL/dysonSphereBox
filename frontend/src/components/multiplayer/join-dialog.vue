<script setup lang="ts">
import {LockKeyhole, X} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import type {RoomResolveResult} from '../../types/multiplayer'
import {portText} from '../../utils/multiplayer'
import MemberAvatarStack from './member-avatar-stack.vue'

// =============== 加入房间对话框 ===============
// 说明：父页面保存目标并执行 resolve/join；改目标立即清除旧预览，密码仅存在于此表单。
//       预览区采用单体极简排布，将房主与成员头像栈、人数配额与端口信息融合为统一房间铭牌，避免头像重复与表格分割线冗余。
const props = defineProps<{
  show: boolean
  mode: 'invite' | 'room'
  target: string
  resolved: RoomResolveResult | null
  online: boolean
  resolving: boolean
  joining: boolean
  busy: boolean
  maxMembers: number
}>()

const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'update:target', value: string): void
  (event: 'preview'): void
  (event: 'join', password: string): void
}>()

const password = ref('')
watch(() => [props.target, props.online, props.show], () => {
  password.value = ''
})

const effectiveMaxMembers = computed(() => (
  props.resolved ? Math.max(1, Math.min(props.resolved.room.maxMembers, props.maxMembers)) : 1
))

const full = computed(() => (
  !!props.resolved && props.resolved.room.memberCount >= effectiveMaxMembers.value
))

const occupancyTone = computed<'full' | 'almost' | 'open'>(() => {
  if (!props.resolved || full.value) return 'full'
  if (props.resolved.room.maxMembers - props.resolved.room.memberCount <= 1) return 'almost'
  return 'open'
})

const showFooter = computed(() => (
  (props.resolving && !props.resolved)
  || (!!props.resolved && !props.resolved.needPassword)
))

const canJoin = computed(() => (
  props.online
  && !!props.resolved
  && !props.busy
  && !props.resolving
  && !full.value
  && (!props.resolved.needPassword || !!password.value)
))
const title = computed(() => props.mode === 'invite' ? '邀请码加入' : '加入房间')

const portsLine = computed(() => (
  (props.resolved?.room.ports ?? []).map((decl) => portText(decl)).join(' · ')
))

function submit(): void {
  if (canJoin.value) emit('join', password.value)
}
function close(): void {
  if (!props.joining) emit('update:show', false)
}
</script>

<template>
  <n-modal :show="show" :mask-closable="!joining" :close-on-esc="!joining" @update:show="emit('update:show', $event)">
    <!-- ~ 加入房间弹窗 -->
    <!-- * 说明：极简单体确认弹窗，去除冗余键值对表格、进度分割线与重复房主头像；有密码时密码框与加入按钮同行呈现 -->
    <!-- * 交互：悬停成员头像栈平滑扇开并弹出玩家昵称气泡；支持密码输入与回车提交，右上角与 Esc / 点击遮罩均可关闭 -->
    <!-- * 依赖：MemberAvatarStack、RoomResolveResult 与全局主题变量 -->
    <!-- * 边界：当前 vueuc 焦点锁定只识别 div 根节点，保留外层 div 结构以支持 Tab 与 Esc -->
    <div class="mp-modal join-dialog" role="dialog" aria-modal="true" aria-labelledby="join-title">
      <header class="modal-head">
        <h2 id="join-title">{{ title }}</h2>
        <button type="button" class="modal-close-btn" aria-label="关闭" :disabled="joining" @click="close">
          <X :size="15" aria-hidden="true" />
        </button>
      </header>

      <div class="modal-body" :class="{'has-foot': showFooter}">
        <form v-if="mode === 'invite'" class="invite-form" @submit.prevent="emit('preview')">
          <label for="mp-invite">邀请码或房间 ID</label>
          <div class="invite-row">
            <n-input
              :value="target"
              class="type-mono"
              placeholder="例如：DSBX-8469 或 r_…"
              :input-props="{id: 'mp-invite'}"
              :disabled="!online || joining"
              autofocus
              @update:value="emit('update:target', $event)"
            />
            <n-button
              attr-type="submit"
              secondary
              :disabled="!online || !target.trim() || busy || resolving"
              :loading="resolving"
            >
              查找
            </n-button>
          </div>
          <p class="hint">输入好友分享的邀请码查找房间，核对信息后再加入。</p>
        </form>

        <p v-if="!online" class="offline-hint">连接大厅后即可查找和加入房间。</p>

        <!-- ~ 房间读取骨架态 -->
        <div v-if="resolving && !resolved" class="room-preview" role="status" aria-label="正在读取房间信息">
          <div class="preview-header-skel" aria-hidden="true">
            <span class="ds-skel ds-skel-strong" style="width: 64%; height: 22px;" />
            <span class="ds-skel ds-skel-soft" style="width: 48%; height: 13px;" />
          </div>
          <div class="preview-crew-row" aria-hidden="true">
            <div class="skel-crew-stack">
              <span v-for="slot in 3" :key="slot" class="skel-crew-avatar ds-skel ds-skel-circle" />
            </div>
            <span class="ds-skel" style="width: 44px; height: 18px;" />
          </div>
        </div>

        <!-- ~ 极简单体房间铭牌 -->
        <div v-else-if="resolved" class="room-preview" aria-live="polite">
          <div class="preview-hero">
            <div class="preview-title-row">
              <h3 class="preview-name">{{ resolved.room.name }}</h3>
              <LockKeyhole v-if="resolved.needPassword" :size="14" class="preview-lock" aria-label="需要密码" />
            </div>

            <div class="preview-submeta">
              <span class="submeta-host" :title="`房主：${resolved.room.hostNickname}`">
                <span class="submeta-role">房主</span>
                <span class="submeta-name">{{ resolved.room.hostNickname }}</span>
              </span>
              <template v-if="portsLine">
                <span class="submeta-dot" aria-hidden="true">·</span>
                <span class="submeta-ports type-mono" :title="portsLine">{{ portsLine }}</span>
              </template>
            </div>
          </div>

          <div class="preview-crew-row" aria-label="房间成员与人数">
            <MemberAvatarStack
              class="preview-member-stack"
              :room-id="resolved.room.roomId"
              :members="resolved.room.members"
              :host-nickname="resolved.room.hostNickname"
              :host-header-img="resolved.room.hostHeaderImg"
              :size="28"
            />
            <div class="preview-occupancy" :class="`tone-${occupancyTone}`">
              <i v-if="!full" aria-hidden="true" />
              <span class="type-display preview-count">
                <strong>{{ resolved.room.memberCount }}</strong><span>/{{ resolved.room.maxMembers }}</span>
              </span>
            </div>
          </div>

          <form id="mp-join-submit-form" @submit.prevent="submit">
            <div v-if="resolved.needPassword" class="password-action-row">
              <n-input
                v-model:value="password"
                class="password-input"
                :input-props="{id: 'mp-room-password', 'aria-label': '房间密码'}"
                type="password"
                show-password-on="click"
                placeholder="请输入房主设置的密码"
                :disabled="!online || joining"
              />
              <n-button
                type="primary"
                attr-type="submit"
                class="join-submit-btn"
                :loading="joining"
                :disabled="!canJoin"
              >
                {{ full ? '房间已满' : '加入房间' }}
              </n-button>
            </div>

            <p class="hint">加入后，房主可以看到你的网络地址，用于建立游戏连接。</p>
          </form>
        </div>

        <div v-else-if="mode === 'room' && !resolving" class="room-preview-empty">
          <p class="hint">未能读取房间信息，可重试或关闭后刷新大厅。</p>
          <n-button size="small" secondary :disabled="!online || !target.trim() || busy" @click="emit('preview')">
            重试
          </n-button>
        </div>
      </div>

      <footer v-if="showFooter" class="modal-foot">
        <n-button secondary :disabled="joining" @click="close">取消</n-button>
        <span v-if="resolving && !resolved" class="preview-cta-skel ds-skel ds-skel-round" aria-hidden="true" />
        <n-button
          v-else
          type="primary"
          attr-type="submit"
          form="mp-join-submit-form"
          :loading="joining"
          :disabled="!canJoin"
        >
          {{ full ? '房间已满' : '加入房间' }}
        </n-button>
      </footer>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.mp-modal {
  width: 432px;
  max-width: calc(100vw - 32px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary);
  box-shadow: 0 20px 48px rgb(0 0 0 / 0.2);
}

:root[data-theme='dark'] .mp-modal {
  box-shadow: 0 24px 60px rgb(0 0 0 / 0.62);
}

.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px 22px 0;

  h2 {
    margin: 0;
    color: var(--ds-text-muted);
    font-size: 12px;
    font-weight: 500;
    line-height: 1.4;
    letter-spacing: 0;
  }
}

.modal-close-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  margin-right: -4px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &:disabled { opacity: 0.4; cursor: default; }
}

.modal-body {
  padding: 10px 22px 20px;

  &.has-foot {
    padding-bottom: 14px;
  }
}

.invite-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.invite-row {
  display: flex;
  gap: 8px;
}

label {
  font-size: 12px;
  color: var(--ds-text-secondary);
}

.hint {
  margin: 12px 0 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.6;
}

.invite-form .hint { margin-top: 2px; }

.offline-hint {
  margin: 12px 0 0;
  color: var(--ds-warning);
  font-size: 12px;
}

.invite-form + .room-preview,
.offline-hint + .room-preview {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--ds-border-subtle);
}

// =============== 极简单体房间铭牌 ===============
.preview-hero {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.preview-header-skel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.preview-title-row {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.preview-name {
  margin: 0;
  color: var(--ds-text-primary);
  font-size: 17.5px;
  font-weight: 700;
  line-height: 1.35;
  overflow-wrap: anywhere;
}

.preview-lock {
  flex: none;
  color: var(--ds-folder-accent);
}

.preview-submeta {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  font-size: 12px;
  line-height: 1.4;
  color: var(--ds-text-secondary);
}

.submeta-host {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  min-width: 0;
}

.submeta-role {
  flex: none;
  color: var(--ds-text-muted);
}

.submeta-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ds-text-primary);
  font-weight: 500;
}

.submeta-dot {
  flex: none;
  color: var(--ds-text-muted);
  opacity: 0.5;
}

.submeta-ports {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
  color: var(--ds-text-muted);
}

// =============== 融合成员头像栈与容量刻度 ===============
.preview-crew-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  margin-top: 18px;
}

.preview-member-stack {
  --mp-avatar-ring: var(--ds-bg-panel-elevated);
}

.skel-crew-stack {
  display: inline-flex;
  align-items: center;
}

.skel-crew-avatar {
  box-sizing: border-box;
  width: 28px;
  height: 28px;
  margin-left: -7px;
  border: 2px solid var(--ds-bg-panel-elevated);

  &:first-child {
    margin-left: 0;
  }
}

.preview-occupancy {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: none;

  i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ds-res-on);
  }

  &.tone-almost i {
    background: var(--ds-warning);
  }

  &.tone-full .preview-count strong {
    color: var(--ds-text-muted);
  }
}

.preview-count {
  display: inline-flex;
  align-items: baseline;
  gap: 1px;
  flex: none;
  line-height: 1;

  strong {
    font-size: 18px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }

  span {
    font-size: 12px;
    color: var(--ds-text-muted);
  }
}

.password-action-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 18px;
}

.password-input {
  flex: 1;
  min-width: 0;
}

.join-submit-btn {
  flex: none;
}

.preview-cta-skel {
  width: 84px;
  height: 34px;
}

.room-preview-empty {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.modal-foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding: 2px 22px 20px;
}
</style>
