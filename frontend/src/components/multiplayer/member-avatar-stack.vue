<script setup lang="ts">
import {computed} from 'vue'
import type {RoomMemberSummary} from '../../types/multiplayer'
import MultiplayerAvatar from './avatar.vue'

// =============== 联机房间成员圆形重叠头像栈 ===============
// 说明：复用联机安全头像与关于页同款平滑扇开手感，在房间卡片与加入预览弹窗中统一展示当前玩家头像栈。
// 使用：传入 roomId、服务端下发的 members（房主首位）与旧服兜底字段 hostNickname / hostHeaderImg；
//       宿主容器可通过 --mp-avatar-ring 指定与承载面一致的切割环底色。
// 边界：不拦截点击冒泡，保持卡片整卡点击与满员态静默悬停查看昵称；缺省或旧服务端时仅合成 1 个房主条目，绝不伪造未知成员。

interface MemberAvatarStackProps {
  readonly roomId: string
  readonly members?: ReadonlyArray<RoomMemberSummary>
  readonly hostNickname?: string
  readonly hostHeaderImg?: string
  readonly maxVisible?: number
  readonly size?: number
}

interface NormalizedAvatarEntry {
  readonly key: string
  readonly identity: string
  readonly nickname: string
  readonly headerImg?: string
  readonly isHost: boolean
}

const props = withDefaults(defineProps<MemberAvatarStackProps>(), {
  members: undefined,
  hostNickname: '',
  hostHeaderImg: '',
  maxVisible: 5,
  size: 24,
})

// =============== 成员归一化与旧服兜底 ===============
// 说明：优先按服务端顺序渲染全部成员；当旧服务端未下发 members 或为空数组时，自动按房主信息合成为单条展示。
const normalizedEntries = computed<NormalizedAvatarEntry[]>(() => {
  const list = props.members ?? []
  if (list.length > 0) {
    return list.map((member, index) => ({
      key: `${props.roomId}:${member.userId}:${index}`,
      identity: `${props.roomId}:${member.userId}`,
      nickname: member.nickname?.trim() || (member.isHost ? (props.hostNickname?.trim() || '房主') : '未知玩家'),
      headerImg: member.headerImg,
      isHost: Boolean(member.isHost),
    }))
  }

  return [{
    key: `${props.roomId}:host`,
    identity: `${props.roomId}:host`,
    nickname: props.hostNickname?.trim() || '房主',
    headerImg: props.hostHeaderImg,
    isHost: true,
  }]
})

// =============== 可见截断与 +N 提示计算 ===============
// 说明：超出 maxVisible 时截断并在末尾渲染同直径 +N 圆形徽标，悬停列出其余未展开玩家昵称。
const visibleLimit = computed(() => Math.max(1, Math.floor(props.maxVisible)))
const visibleEntries = computed(() => normalizedEntries.value.slice(0, visibleLimit.value))
const overflowEntries = computed(() => normalizedEntries.value.slice(visibleLimit.value))
const overflowCount = computed(() => overflowEntries.value.length)

const overflowTooltipText = computed(() => {
  if (overflowCount.value <= 0) return ''
  const names = overflowEntries.value.map((item) => item.nickname).join('、')
  return `还有 ${overflowCount.value} 位玩家：${names}`
})

const stackStyle = computed(() => ({
  '--mp-avatar-size': `${Math.max(16, Math.round(props.size))}px`,
}))

function memberTooltipText(entry: NormalizedAvatarEntry): string {
  return entry.isHost ? `房主 · ${entry.nickname}` : entry.nickname
}
</script>

<template>
  <!-- ~ 玩家圆形重叠头像栈 -->
  <!-- * 说明：横向叠放房间内玩家圆形头像，房主居首位且位于最上层；超出上限时末尾追加 +N 计数圆标 -->
  <!-- * 交互：桌面指针悬停头像组时平滑扇开，悬停单项轻抬高亮并弹出 Naive UI 昵称提示气泡 -->
  <!-- * 依赖：复用 MultiplayerAvatar 安全头像解析与失败隔离，遵循全局主题变量与动效开关 -->
  <!-- * 边界：不阻断外层房间卡片的点击事件；无 members 时仅回退展示房主单头像 -->
  <div
    class="mp-avatar-stack"
    :style="stackStyle"
    role="list"
    aria-label="房间内玩家头像"
  >
    <n-tooltip
      v-for="(entry, index) in visibleEntries"
      :key="entry.key"
      placement="top"
      :delay="80"
      :duration="60"
    >
      <template #trigger>
        <span
          role="listitem"
          class="mp-avatar-item"
          :class="{'is-host': entry.isHost}"
          :style="{'--mp-avatar-z': visibleEntries.length - index + 1}"
          :aria-label="memberTooltipText(entry)"
        >
          <MultiplayerAvatar :source="entry.headerImg" :identity="entry.identity" />
        </span>
      </template>
      {{ memberTooltipText(entry) }}
    </n-tooltip>

    <n-tooltip
      v-if="overflowCount > 0"
      placement="top"
      :delay="80"
      :duration="60"
    >
      <template #trigger>
        <span
          role="listitem"
          class="mp-avatar-item mp-avatar-more type-mono"
          :style="{'--mp-avatar-z': 1}"
          :aria-label="overflowTooltipText"
        >
          +{{ overflowCount }}
        </span>
      </template>
      {{ overflowTooltipText }}
    </n-tooltip>
  </div>
</template>

<style scoped lang="scss">
.mp-avatar-stack {
  --mp-stack-ease: cubic-bezier(0.23, 1, 0.32, 1);
  --mp-avatar-size: 24px;
  --mp-avatar-overlap: -7px;
  --mp-avatar-spread: 3px;

  display: inline-flex;
  align-items: center;
  flex: none;
  isolation: isolate;
}

.mp-avatar-item {
  position: relative;
  z-index: var(--mp-avatar-z, 1);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  width: var(--mp-avatar-size);
  height: var(--mp-avatar-size);
  margin-left: var(--mp-avatar-overlap);
  flex: none;
  overflow: hidden;
  border: 2px solid var(--mp-avatar-ring, var(--ds-bg-panel));
  border-radius: 50%;
  background: var(--ds-bg-panel-elevated);
  transition:
    margin-left 240ms var(--mp-stack-ease),
    transform 220ms var(--mp-stack-ease),
    border-color 180ms ease,
    box-shadow 220ms var(--mp-stack-ease);
}

.mp-avatar-item:first-child {
  margin-left: 0;
}

.mp-avatar-item.is-host {
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--ds-brand) 48%, transparent);
}

.mp-avatar-more {
  margin-left: -4px;
  background: color-mix(in srgb, var(--ds-text-primary) 11%, var(--ds-bg-panel-elevated));
  color: var(--ds-text-primary);
  font-size: 9.5px;
  font-weight: 600;
  line-height: 1;
  letter-spacing: 0;
  font-variant-numeric: tabular-nums;
  user-select: none;
}

@media (hover: hover) and (pointer: fine) {
  .mp-avatar-stack:hover .mp-avatar-item:not(:first-child) {
    margin-left: var(--mp-avatar-spread);
  }

  .mp-avatar-item:hover {
    z-index: 20;
    transform: translateY(-2px) scale(1.06);
    border-color: var(--ds-brand);
    box-shadow: 0 4px 10px color-mix(in srgb, var(--ds-brand) 26%, transparent);
  }

  .mp-avatar-more:hover {
    background: color-mix(in srgb, var(--ds-brand) 16%, var(--ds-bg-panel-elevated));
  }
}

@media (prefers-reduced-motion: reduce) {
  .mp-avatar-item {
    transition: none;
  }

  .mp-avatar-stack:hover .mp-avatar-item:not(:first-child) {
    margin-left: var(--mp-avatar-overlap);
  }

  .mp-avatar-stack:hover .mp-avatar-more:not(:first-child) {
    margin-left: -4px;
  }

  .mp-avatar-item:hover {
    transform: none;
  }
}

.ds-page-animations-off {
  .mp-avatar-item {
    transition: none;
  }

  .mp-avatar-stack:hover .mp-avatar-item:not(:first-child) {
    margin-left: var(--mp-avatar-overlap);
  }

  .mp-avatar-stack:hover .mp-avatar-more:not(:first-child) {
    margin-left: -4px;
  }

  .mp-avatar-item:hover {
    transform: none;
  }
}
</style>
