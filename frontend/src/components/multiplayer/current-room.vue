<script setup lang="ts">
import {Activity, AlertCircle, Check, Copy, EyeOff, Globe, Link2, Lock, LogOut, RotateCcw, UserX, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {computed, onBeforeUnmount, ref} from 'vue'
import {ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import {
  linkErrorText,
  linkPathTexts,
  linkStateTexts,
  relayAdmissionTexts,
  type LinkView,
  type MultiplayerState,
  type RoomMember,
} from '../../types/multiplayer'
import {portText, protoLabel} from '../../utils/multiplayer'
import MultiplayerAvatar from './avatar.vue'

// =============== 当前房间工作台 ===============
// 说明：沿用社区双栏布局（左成员席位流 + 右侧连接与接入栏），以平面分割、清晰数值与真实探测状态呈现联机信息；
//       复制仅写入剪贴板，房间关闭/退出/踢人/重试均交给父页面协调。
export interface RoomBannerNotice {
  readonly tone: 'warning' | 'info'
  readonly text: string
}

const props = defineProps<{
  state: MultiplayerState
  pending: Set<string>
  online: boolean
  busy: boolean
  hasNetworkAlert: boolean
  notice: RoomBannerNotice | null
}>()

const emit = defineEmits<{
  (event: 'invite' | 'leave' | 'close' | 'retry' | 'diagnostics'): void
  (event: 'kick', userId: number): void
}>()

const message = useMessage()
const room = computed(() => props.state.room)
const isHost = computed(() => room.value?.role === 'host')
const snapshot = computed(() => props.state.room?.snapshot)
const roomMemberTotal = computed(() => (snapshot.value?.members.length ?? 0) + 1)

// =============== 剪贴板复制与即时确认 ===============
// 说明：控制链路离线时不复制旧会话的邀请码或连接地址；复制成功后在对应条目上提供短暂勾选反馈。
const copiedKey = ref('')
let copiedTimer: number | undefined

function clearCopiedTimer(): void {
  if (copiedTimer !== undefined) {
    window.clearTimeout(copiedTimer)
    copiedTimer = undefined
  }
}

async function copy(text: string, key: string): Promise<void> {
  if (!props.online) return
  try {
    await ClipboardSetText(text)
    copiedKey.value = key
    clearCopiedTimer()
    copiedTimer = window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1600)
    message.success('已复制到剪贴板')
  } catch {
    message.error('复制失败，请手动复制地址')
  }
}

onBeforeUnmount(() => {
  clearCopiedTimer()
})

// =============== 链路与端口投影计算 ===============
const linksByUser = computed(() => new Map((props.state.links ?? []).map((link) => [link.userId, link])))
const selfLink = computed<LinkView | undefined>(() => (!isHost.value ? props.state.links?.[0] : undefined))
const localPorts = computed(() => props.state.localPorts ?? [])
const targets = computed(() => props.state.network?.targets ?? [])

type LinkLike = Pick<LinkView, 'state' | 'path' | 'ipFamily' | 'rttMs' | 'error'>

// 说明：房主侧优先用投影 links；成员侧自己的席位优先使用 selfLink，确保与右侧连接状态一致。
const memberLink = (member: RoomMember): LinkLike | undefined => {
  if (!isHost.value && member.userId === props.state.account.userId) {
    return selfLink.value ?? member.link ?? undefined
  }
  return linksByUser.value.get(member.userId) ?? member.link ?? undefined
}

function linkTone(link?: LinkLike): string {
  if (!props.online) return 'offline'
  return link?.state ?? 'connecting'
}
function linkStateLabel(link?: LinkLike): string {
  if (!props.online) return '等待同步'
  if (!link) return '等待上报'
  return linkStateTexts[link.state] ?? link.state
}
function linkRouteParts(link?: LinkLike): string[] {
  if (!link) return []
  const parts: string[] = []
  if (link.path) parts.push(linkPathTexts[link.path] ?? link.path)
  if (link.ipFamily) parts.push(link.ipFamily === 'v6' ? 'IPv6' : 'IPv4')
  return parts
}

function targetTone(status?: string): string {
  if (!props.online) return 'offline'
  return status === 'ok' ? 'connected' : status === 'refused' ? 'failed' : 'idle'
}
function targetLabel(status?: string): string {
  if (!props.online) return '等待恢复'
  if (status === 'ok') return '监听中'
  if (status === 'refused') return '未监听'
  return '未探测'
}
function targetTooltip(status?: string, address?: string): string {
  if (!props.online) return '等待大厅连接恢复'
  if (status === 'ok') return `游戏已在监听 ${address ?? ''}`.trim()
  if (status === 'refused') return '未检测到本机游戏监听该端口'
  return '尚未完成端口探测'
}

const formatTime = (ms: number): string => new Date(ms).toLocaleString('zh-CN', {
  hour12: false,
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

const roomCreatedText = computed(() => snapshot.value?.createdAtMs ? formatTime(snapshot.value.createdAtMs) : '—')

const selfLinkError = computed(() => (selfLink.value?.error ? linkErrorText(selfLink.value.error) : null))
const relayAdmission = computed(() => {
  const admission = props.state.relayAdmission
  return admission && admission.roomId === snapshot.value?.roomId && relayAdmissionTexts[admission.errorCode]
    ? admission
    : null
})

// 说明：本地端口分配与实际链路可用是不同状态，始终以链路投影提示能否进入游戏。
const connectionHint = computed(() => {
  if (!props.online) return '大厅连接已中断，等待恢复后再连接游戏。'
  if (selfLink.value?.state === 'connected') return '在游戏联机界面填入下方地址即可连接房主。'
  if (selfLink.value?.state === 'failed') return '尚未连通房主，请重试连接或查看网络诊断。'
  if (selfLink.value?.state === 'reconnecting') return '与房主的连接已中断，正在重新建立链路。'
  return '正在与房主建立链路，连通后再使用下方地址进入游戏。'
})

// =============== 侧栏连接概览 ===============
const connectedCount = computed(() => (
  (snapshot.value?.members ?? []).filter((member) => memberLink(member)?.state === 'connected').length
))

const summaryTone = computed(() => {
  if (!props.online) return 'offline'
  if (!isHost.value) return linkTone(selfLink.value)
  const states = (snapshot.value?.members ?? []).map((member) => memberLink(member)?.state ?? 'connecting')
  if (!states.length) return 'host'
  if (states.every((value) => value === 'connected')) return 'connected'
  if (states.some((value) => value === 'failed')) return 'failed'
  return 'connecting'
})

const summaryTitle = computed(() => {
  if (!props.online) return '等待大厅恢复'
  if (isHost.value) {
    const states = (snapshot.value?.members ?? []).map((member) => memberLink(member)?.state ?? 'connecting')
    if (!states.length) return '等待成员加入'
    if (states.every((value) => value === 'connected')) return '全部成员已连通'
    if (states.some((value) => value === 'failed')) return '部分成员连接失败'
    return '正在建立成员连接'
  }
  if (!selfLink.value) return '正在连接房主'
  return linkStateLabel(selfLink.value)
})

const summarySub = computed(() => {
  if (!props.online) return '控制链路离线，恢复后继续同步成员状态'
  if (isHost.value) {
    const memberCount = snapshot.value?.members.length ?? 0
    return memberCount ? `${connectedCount.value} / ${memberCount} 名成员已连通` : '分享邀请码或等待好友从公开大厅加入'
  }
  const route = linkRouteParts(selfLink.value)
  if (route.length) return route.join(' / ')
  return selfLink.value?.state === 'failed' ? '未能建立数据链路' : '正在协商直连或中继路径'
})

const summaryRtt = computed(() => {
  if (!props.online) return 0
  if (!isHost.value) return selfLink.value?.state === 'connected' ? selfLink.value.rttMs : 0
  const values = (snapshot.value?.members ?? [])
    .map((member) => memberLink(member))
    .filter((link): link is LinkLike => Boolean(link?.state === 'connected' && link.rttMs))
    .map((link) => link.rttMs)
  return values.length ? Math.round(values.reduce((sum, value) => sum + value, 0) / values.length) : 0
})

function rttLevel(ms?: number): number {
  if (!ms) return 0
  return ms < 80 ? 3 : ms < 180 ? 2 : 1
}

// =============== 成员席位与空位折叠 ===============
// 说明：房主固定排首位，已就座成员按快照顺序展示；剩余空位最多展开 3 行，大房间超出部分归并为单行计数，避免大面积空白占位。
interface OccupiedSeat {
  readonly key: string
  readonly host: boolean
  readonly self: boolean
  readonly name: string
  readonly userId: number
  readonly headerImg?: string
  readonly member?: RoomMember
}

const occupiedSeats = computed<OccupiedSeat[]>(() => {
  const s = snapshot.value
  if (!s) return []
  const selfId = props.state.account.userId
  const list: OccupiedSeat[] = [{
    key: 'host',
    host: true,
    self: s.host.userId === selfId,
    name: s.host.nickname,
    userId: s.host.userId,
    headerImg: s.host.headerImg,
  }]
  for (const member of s.members) {
    list.push({
      key: `m${member.userId}`,
      host: false,
      self: member.userId === selfId,
      name: member.nickname,
      userId: member.userId,
      headerImg: member.headerImg,
      member,
    })
  }
  return list
})

const totalEmptyCount = computed(() => {
  const max = snapshot.value?.maxMembers ?? 0
  return Math.max(0, max - occupiedSeats.value.length)
})

const visibleEmptySlots = computed<number[]>(() => {
  const count = totalEmptyCount.value
  if (count === 0) return []
  const shown = count <= 4 ? count : 3
  const start = occupiedSeats.value.length + 1
  return Array.from({length: shown}, (_, index) => start + index)
})

const hiddenEmptyCount = computed(() => Math.max(0, totalEmptyCount.value - visibleEmptySlots.value.length))
</script>

<template>
  <!-- ~ 当前房间工作台 -->
  <!-- * 说明：顶部 44px 房间命令轨 + 下方 7:3 非对称双栏（左侧成员席位流，右侧连接、地址与邀请信息） -->
  <!-- * 交互：点击本地地址或邀请码一键复制并展示勾选反馈；房主可生成邀请码、移出成员与关闭房间；成员可重试链路或退出 -->
  <!-- * 依赖：Go 投影的 room.snapshot、links、localPorts 与 network.targets -->
  <!-- * 边界：大厅离线时禁用复制与房主操作，窄屏自动切为单栏并将连接信息栏置顶 -->
  <section v-if="snapshot" class="room-view" aria-label="当前房间">
    <!-- ~ 房间单行命令轨（对齐大厅与论坛 44px 顶轨） -->
    <header class="room-command-rail">
      <div class="room-identity">
        <h1 class="room-heading" :title="snapshot.name">{{ snapshot.name }}</h1>
        <span
          class="room-badge"
          :title="snapshot.visibility === 'public' ? '公开房间：大厅可见，也可用邀请码加入' : '私密房间：仅限邀请码加入'"
        >
          <Globe v-if="snapshot.visibility === 'public'" :size="12" aria-hidden="true" />
          <EyeOff v-else :size="12" aria-hidden="true" />
          <span>{{ snapshot.visibility === 'public' ? '公开' : '私密' }}</span>
        </span>
        <span v-if="snapshot.hasPassword" class="room-badge" title="加入此房间需要密码">
          <Lock :size="12" aria-hidden="true" />
          <span>密码</span>
        </span>
      </div>

      <div class="room-rail-actions">
        <span class="lobby-link-pill" :class="online ? 'is-online' : 'is-offline'">
          <i aria-hidden="true" />
          <span>{{ online ? '大厅在线' : '大厅离线' }}</span>
        </span>

        <n-tooltip>
          <template #trigger>
            <button
              type="button"
              class="rail-icon-btn"
              :class="{'has-alert': hasNetworkAlert}"
              aria-label="连接诊断"
              aria-haspopup="dialog"
              @click="emit('diagnostics')"
            >
              <Activity :size="14" :stroke-width="1.85" aria-hidden="true" />
            </button>
          </template>
          {{ hasNetworkAlert ? '连接诊断（有网络提醒）' : '连接诊断' }}
        </n-tooltip>

        <span class="rail-divider" aria-hidden="true" />

        <n-button
          v-if="!isHost && selfLink && selfLink.state !== 'connected' && !relayAdmission"
          size="small"
          secondary
          :disabled="!online || busy"
          :loading="pending.has('retry')"
          @click="emit('retry')"
        >
          <template #icon><RotateCcw :size="13" /></template>
          重试连接
        </n-button>

        <n-button
          v-if="isHost"
          size="small"
          type="error"
          secondary
          :disabled="!online || busy"
          :loading="pending.has('close')"
          @click="emit('close')"
        >
          <template #icon><X :size="14" /></template>
          关闭房间
        </n-button>

        <n-button
          v-else
          size="small"
          secondary
          :disabled="busy"
          :loading="pending.has('leave')"
          @click="emit('leave')"
        >
          <template #icon><LogOut :size="13" /></template>
          退出房间
        </n-button>
      </div>
    </header>

    <!-- ~ 页面级异常提示条 -->
    <div v-if="notice" class="room-notice" :class="`is-${notice.tone}`" role="status">
      <AlertCircle :size="14" aria-hidden="true" />
      <span>{{ notice.text }}</span>
    </div>

    <!-- ~ 双栏房间主舞台 -->
    <div class="room-scroll">
      <div class="room-layout">
        <!-- ~ 左栏：成员席位与链路诊断告警 -->
        <section class="room-roster-pane" aria-labelledby="roster-title">
          <div v-if="selfLinkError" class="link-callout" role="alert">
            <strong>{{ selfLinkError.title }}</strong>
            <span>{{ selfLinkError.hint }}</span>
          </div>

          <div v-if="relayAdmission" class="link-callout is-actionable" role="status">
            <span>{{ relayAdmission.retrying ? '正在重试连接。' : `${relayAdmissionTexts[relayAdmission.errorCode]}，房间仍保留。` }}</span>
            <n-button
              v-if="!isHost"
              size="tiny"
              secondary
              :disabled="!online || busy"
              :loading="pending.has('retry')"
              @click="emit('retry')"
            >
              <template #icon><RotateCcw :size="12" /></template>
              重试连接
            </n-button>
          </div>

          <details v-if="selfLink?.detail && selfLink.state !== 'connected'" class="link-detail">
            <summary>查看最近一次连接错误详情</summary>
            <code>{{ selfLink.detail }}</code>
          </details>

          <div class="pane-head">
            <h2 id="roster-title">房间成员</h2>
            <span class="roster-count type-display" :aria-label="`房间人数 ${roomMemberTotal} / ${snapshot.maxMembers}`">
              <strong>{{ roomMemberTotal }}</strong>
              <span>/ {{ snapshot.maxMembers }}</span>
            </span>
          </div>

          <ul class="roster-list" aria-label="成员列表">
            <li
              v-for="seat in occupiedSeats"
              :key="seat.key"
              class="roster-row"
              :class="{
                'is-host': seat.host,
                'is-self': seat.self,
              }"
            >
              <i
                class="seat-bar"
                :class="`tone-${seat.host ? 'host' : linkTone(seat.member ? memberLink(seat.member) : undefined)}`"
                aria-hidden="true"
              />

              <div class="seat-avatar">
                <MultiplayerAvatar :source="seat.headerImg" :identity="`${snapshot.roomId}:${seat.userId}`" />
              </div>

              <div class="seat-identity">
                <div class="seat-name-line">
                  <strong class="seat-name" :title="seat.name">{{ seat.name }}</strong>
                  <span v-if="seat.host" class="role-tag is-host">房主</span>
                  <span v-if="seat.self" class="role-tag is-self">我</span>
                </div>
                <span
                  v-if="!seat.host && seat.member && online && memberLink(seat.member)?.error"
                  class="seat-error"
                >
                  {{ linkErrorText(memberLink(seat.member)?.error ?? 0)?.title }}
                </span>
              </div>

              <div class="seat-link-col">
                <template v-if="seat.host">
                  <span class="host-role-note">主机节点</span>
                </template>
                <template v-else-if="seat.member">
                  <span
                    class="seat-link-state"
                    :class="`tone-${linkTone(memberLink(seat.member))}`"
                  >
                    <i aria-hidden="true" />
                    <span>{{ linkStateLabel(memberLink(seat.member)) }}</span>
                  </span>
                  <span
                    v-if="online && linkRouteParts(memberLink(seat.member)).length"
                    class="seat-route-tags"
                  >
                    <span
                      v-for="part in linkRouteParts(memberLink(seat.member))"
                      :key="part"
                      class="route-tag"
                    >
                      {{ part }}
                    </span>
                  </span>
                </template>
              </div>

              <div class="seat-metrics">
                <div
                  v-if="!seat.host && seat.member && online && memberLink(seat.member)?.rttMs"
                  class="ping-meter"
                  :class="`ping-${rttLevel(memberLink(seat.member)?.rttMs)}`"
                  :title="`延迟 ${memberLink(seat.member)?.rttMs} ms`"
                >
                  <span class="ping-bars" aria-hidden="true"><i /><i /><i /></span>
                  <span class="ping-val type-display">{{ memberLink(seat.member)?.rttMs }}<small>ms</small></span>
                </div>
                <span v-else-if="!seat.host" class="ping-empty">—</span>

                <n-tooltip v-if="isHost && seat.member">
                  <template #trigger>
                    <button
                      type="button"
                      class="seat-kick-btn"
                      :disabled="!online || busy || pending.has('kick')"
                      :aria-label="`移出 ${seat.name}`"
                      @click="emit('kick', seat.member.userId)"
                    >
                      <UserX :size="14" aria-hidden="true" />
                    </button>
                  </template>
                  移出房间
                </n-tooltip>
              </div>
            </li>

            <!-- 空位行（克制收口，大房间不平铺十余张空卡片） -->
            <li v-for="slotNum in visibleEmptySlots" :key="`empty-${slotNum}`" class="roster-empty-row">
              <span class="empty-index type-mono">#{{ String(slotNum).padStart(2, '0') }}</span>
              <span class="empty-label">空位，等待成员加入</span>
            </li>

            <li v-if="hiddenEmptyCount > 0" class="roster-empty-summary">
              其余 {{ hiddenEmptyCount }} 个空位可加入
            </li>
          </ul>
        </section>

        <!-- ~ 右栏：连接状态、游戏地址/端口、邀请码与房间概况 -->
        <aside class="room-aside" aria-label="连接与房间信息">
          <!-- 区块一：链路状态 -->
          <section class="aside-section">
            <div class="aside-head">
              <h2>连接状态</h2>
              <div
                v-if="summaryRtt"
                class="ping-meter"
                :class="`ping-${rttLevel(summaryRtt)}`"
                :title="`平均延迟 ${summaryRtt} ms`"
              >
                <span class="ping-bars" aria-hidden="true"><i /><i /><i /></span>
                <span class="ping-val type-display">{{ summaryRtt }}<small>ms</small></span>
              </div>
            </div>

            <div class="summary-status">
              <span class="status-pill" :class="`tone-${summaryTone}`">
                <i aria-hidden="true" />
                <strong>{{ summaryTitle }}</strong>
              </span>
              <p class="summary-sub">{{ summarySub }}</p>
            </div>
          </section>

          <!-- 区块二：游戏连接地址（成员）或监听端口（房主） -->
          <section class="aside-section">
            <div class="aside-head">
              <h2>{{ isHost ? '本机游戏端口' : '游戏连接地址' }}</h2>
            </div>
            <p class="aside-hint">
              {{ isHost ? '先在游戏中开启联机，盒子会自动探测端口监听状态。' : connectionHint }}
            </p>

            <ul v-if="isHost" class="port-list" aria-label="房主游戏端口">
              <li
                v-for="(decl, index) in snapshot.ports"
                :key="index"
                class="host-port-row"
                :title="targetTooltip(targets[index]?.status, targets[index]?.address)"
              >
                <code class="port-code">{{ portText(decl) }}</code>
                <span class="probe-badge" :class="`tone-${targetTone(targets[index]?.status)}`">
                  <i aria-hidden="true" />
                  <span>{{ targetLabel(targets[index]?.status) }}</span>
                </span>
              </li>
            </ul>

            <div v-else class="forward-list" aria-label="本地转发连接地址">
              <div v-if="!localPorts.length" class="forward-pending">
                正在分配本地转发地址…
              </div>
              <button
                v-for="item in localPorts"
                :key="item.proto + item.address"
                type="button"
                class="copy-row ds-bracket-hover"
                :class="{'is-copied': copiedKey === `port:${item.proto}:${item.address}`}"
                :disabled="!online"
                :aria-label="`复制连接地址 ${item.address}`"
                @click="copy(item.address.split('-')[0], `port:${item.proto}:${item.address}`)"
              >
                <span class="copy-proto type-mono">{{ protoLabel(item.proto) }}</span>
                <code class="copy-value">{{ item.address }}</code>
                <span class="copy-action">
                  <Check v-if="copiedKey === `port:${item.proto}:${item.address}`" :size="14" aria-hidden="true" />
                  <Copy v-else :size="14" aria-hidden="true" />
                </span>
              </button>
            </div>
          </section>

          <!-- 区块三：邀请码（仅房主） -->
          <section v-if="isHost" class="aside-section">
            <div class="aside-head">
              <h2>邀请好友</h2>
              <span v-if="room?.invite" class="aside-meta type-mono">
                有效至 {{ formatTime(room.invite.expiresAtMs) }}
              </span>
            </div>

            <div class="invite-box">
              <button
                v-if="room?.invite"
                type="button"
                class="copy-row is-invite ds-bracket-hover"
                :class="{'is-copied': copiedKey === 'invite'}"
                :disabled="!online"
                :aria-label="`复制邀请码 ${room.invite.code}`"
                @click="copy(room.invite.code, 'invite')"
              >
                <code class="invite-code-val">{{ room.invite.code }}</code>
                <span class="copy-action">
                  <Check v-if="copiedKey === 'invite'" :size="14" aria-hidden="true" />
                  <Copy v-else :size="14" aria-hidden="true" />
                </span>
              </button>
              <div v-else class="invite-empty">尚未生成邀请码</div>

              <n-button
                size="small"
                :type="room?.invite ? 'default' : 'primary'"
                :secondary="Boolean(room?.invite)"
                block
                :disabled="!online || busy"
                :loading="pending.has('invite')"
                @click="emit('invite')"
              >
                <template #icon><Link2 :size="14" /></template>
                {{ room?.invite ? '刷新邀请码' : '生成邀请码' }}
              </n-button>
            </div>
          </section>

          <!-- 区块四：房间概况与诊断入口 -->
          <section class="aside-section is-meta">
            <dl class="room-meta-dl">
              <div>
                <dt>房主</dt>
                <dd :title="snapshot.host.nickname">{{ snapshot.host.nickname }}</dd>
              </div>
              <div>
                <dt>可见性</dt>
                <dd>{{ snapshot.visibility === 'public' ? '公开大厅' : '仅限邀请码' }}</dd>
              </div>
              <div>
                <dt>访问密码</dt>
                <dd>{{ snapshot.hasPassword ? '已设置' : '无密码' }}</dd>
              </div>
              <div>
                <dt>创建时间</dt>
                <dd class="type-mono">{{ roomCreatedText }}</dd>
              </div>
            </dl>

            <button type="button" class="diag-link-btn" @click="emit('diagnostics')">
              <Activity :size="13" aria-hidden="true" />
              <span>查看网络地址与连接诊断</span>
            </button>
          </section>
        </aside>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.room-view {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-width: 0;
  min-height: 0;
}

// =============== 房间单行命令轨 ===============
.room-command-rail {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 44px;
  border-bottom: 1px solid var(--ds-border-subtle);
  flex-shrink: 0;
}

.room-identity {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.room-heading {
  margin: 0;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 16px;
  font-weight: 700;
  line-height: 1.35;
  color: var(--ds-text-primary);
}

.room-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: none;
  padding: 2px 7px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: color-mix(in srgb, var(--ds-text-primary) 3%, transparent);
  color: var(--ds-text-secondary);
  font-size: 11.5px;
  line-height: 1.4;
  white-space: nowrap;
}

.room-rail-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.lobby-link-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--ds-text-muted);
  white-space: nowrap;

  i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ds-text-muted);
  }

  &.is-online {
    color: var(--ds-success);
    i { background: var(--ds-success); }
  }

  &.is-offline {
    color: var(--ds-warning);
    i { background: var(--ds-warning); }
  }
}

.rail-divider {
  width: 1px;
  height: 14px;
  background: var(--ds-border-default);
  flex-shrink: 0;
}

.rail-icon-btn {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  flex-shrink: 0;
  transition: color 140ms ease, background-color 140ms ease;

  &:hover {
    color: var(--ds-text-primary);
    background: var(--ds-hover-bg);
  }

  &.has-alert::after {
    content: '';
    position: absolute;
    top: 6px;
    right: 6px;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--ds-warning);
  }
}

.room-notice {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
  padding: 8px 12px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-secondary);
  font-size: 12.5px;
  line-height: 1.5;
  flex-shrink: 0;

  svg { flex-shrink: 0; }

  &.is-warning {
    border-color: var(--ds-warning-border);
    background: var(--ds-warning-bg);
    color: var(--ds-warning);
  }
}

// =============== 双栏房间主舞台 ===============
.room-scroll {
  container: mp-room / inline-size;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 20px 0 36px;
  scrollbar-width: none;
  -ms-overflow-style: none;

  &::-webkit-scrollbar {
    display: none;
  }
}

.room-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: 28px;
  align-items: start;
}

// =============== 左栏：成员席位 ===============
.room-roster-pane {
  min-width: 0;
}

.link-callout {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 10px;
  margin-bottom: 12px;
  padding: 9px 12px;
  border: 1px solid var(--ds-warning-border);
  border-radius: 4px;
  background: var(--ds-warning-bg);
  color: var(--ds-warning);
  font-size: 12.5px;
  line-height: 1.6;

  &.is-actionable {
    justify-content: space-between;
  }
}

.link-detail {
  margin-bottom: 14px;
  color: var(--ds-text-muted);
  font-size: 11.5px;

  summary {
    cursor: pointer;
    user-select: none;
  }

  code {
    display: block;
    margin-top: 8px;
    padding: 10px 12px;
    border: 1px solid var(--ds-border-subtle);
    border-radius: 4px;
    background: var(--ds-bg-panel);
    color: var(--ds-text-secondary);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 160px;
    overflow-y: auto;
  }
}

.pane-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--ds-border-subtle);

  h2 {
    margin: 0;
    font-size: 13.5px;
    font-weight: 600;
    color: var(--ds-text-secondary);
  }
}

.roster-count {
  display: inline-flex;
  align-items: baseline;
  gap: 3px;
  font-size: 12px;
  color: var(--ds-text-muted);

  strong {
    font-size: 17px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.roster-list {
  list-style: none;
  margin: 0;
  padding: 0;
}

.roster-row {
  display: grid;
  grid-template-columns: 2px 36px minmax(0, 1fr) auto 104px;
  align-items: center;
  gap: 12px;
  min-height: 62px;
  padding: 11px 12px;
  border-bottom: 1px solid var(--ds-border-subtle);
  transition: background-color 140ms ease;

  &:hover {
    background: var(--ds-hover-bg);
  }

  &.is-self {
    background: color-mix(in srgb, var(--ds-brand) 4%, transparent);

    &:hover {
      background: color-mix(in srgb, var(--ds-brand) 7%, transparent);
    }
  }
}

.seat-bar {
  display: block;
  width: 2px;
  height: 22px;
  border-radius: 1px;
  background: currentColor;
}

.seat-avatar {
  width: 36px;
  height: 36px;
  overflow: hidden;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  flex-shrink: 0;
}

.is-host .seat-avatar {
  border-color: var(--ds-border-strong);
}

.seat-identity {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.seat-name-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.seat-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 14px;
  font-weight: 600;
  color: var(--ds-text-primary);
}

.role-tag {
  flex: none;
  padding: 1px 6px;
  border: 1px solid var(--ds-border-default);
  border-radius: 3px;
  font-size: 10.5px;
  font-weight: 500;
  line-height: 1.4;
  color: var(--ds-text-secondary);

  &.is-host {
    border-color: color-mix(in srgb, var(--ds-brand) 42%, transparent);
    background: color-mix(in srgb, var(--ds-brand) 10%, transparent);
    color: var(--ds-brand);
  }
}

.seat-error {
  font-size: 11.5px;
  color: var(--ds-warning);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.seat-link-col {
  display: flex;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}

.host-role-note {
  font-size: 12px;
  color: var(--ds-text-muted);
}

.seat-link-state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 500;

  i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: currentColor;
  }
}

.seat-route-tags {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.route-tag {
  padding: 1px 5px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  color: var(--ds-text-muted);
  font-size: 11px;
  line-height: 1.4;
}

.seat-metrics {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  width: 104px;
}

.ping-meter {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--ds-text-secondary);
}

.ping-val {
  font-size: 13px;
  font-weight: 600;
  color: var(--ds-text-primary);

  small {
    margin-left: 2px;
    font-size: 10.5px;
    font-weight: 400;
    color: var(--ds-text-muted);
  }
}

.ping-bars {
  display: inline-flex;
  align-items: flex-end;
  gap: 2px;
  height: 11px;

  i {
    width: 2.5px;
    border-radius: 1px;
    background: var(--ds-border-default);

    &:nth-child(1) { height: 4px; }
    &:nth-child(2) { height: 7px; }
    &:nth-child(3) { height: 11px; }
  }
}

.ping-3 .ping-bars i { background: var(--ds-success); }
.ping-2 .ping-bars i:nth-child(-n+2) { background: var(--ds-warning); }
.ping-1 .ping-bars i:nth-child(1) { background: var(--ds-error); }

.ping-empty {
  color: var(--ds-text-disabled);
  font-size: 12px;
}

.seat-kick-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--ds-text-muted);
  cursor: pointer;
  opacity: 0;
  transition: opacity 120ms ease, color 120ms ease, background-color 120ms ease;

  &:hover:not(:disabled) {
    color: var(--ds-error);
    background: var(--ds-error-bg);
  }

  &:disabled {
    cursor: default;
    opacity: 0.3;
  }
}

.roster-row:hover .seat-kick-btn,
.roster-row:focus-within .seat-kick-btn {
  opacity: 1;
}

.roster-empty-row {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 44px;
  padding: 0 14px;
  border-bottom: 1px solid var(--ds-border-subtle);
  color: color-mix(in srgb, var(--ds-text-muted) 72%, transparent);
  font-size: 12px;
}

.empty-index {
  width: 28px;
  font-size: 11px;
}

.roster-empty-summary {
  padding: 12px 14px;
  color: var(--ds-text-muted);
  font-size: 12px;
}

// =============== 右栏：连接状态、游戏端口与邀请码 ===============
.room-aside {
  display: flex;
  flex-direction: column;
  padding-left: 24px;
  border-left: 1px solid var(--ds-border-subtle);
  min-width: 0;
}

.aside-section {
  padding: 16px 0;
  border-bottom: 1px solid var(--ds-border-subtle);

  &:first-child {
    padding-top: 0;
  }

  &:last-child {
    border-bottom: none;
    padding-bottom: 0;
  }
}

.aside-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;

  h2 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.aside-meta {
  font-size: 11px;
  color: var(--ds-text-muted);
}

.aside-hint {
  margin: 0 0 10px;
  font-size: 12px;
  line-height: 1.65;
  color: var(--ds-text-secondary);
}

.summary-status {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: 14px;

  i {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: currentColor;
    flex-shrink: 0;
  }

  strong {
    font-weight: 600;
    color: var(--ds-text-primary);
  }
}

.summary-sub {
  margin: 0;
  font-size: 12px;
  color: var(--ds-text-muted);
  line-height: 1.55;
}

// 房主监听端口行
.port-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  list-style: none;
  margin: 0;
  padding: 0;
}

.host-port-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 36px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  background: var(--ds-bg-panel);
}

.port-code {
  font-size: 12.5px;
  color: var(--ds-text-primary);
}

.probe-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  font-weight: 500;
  white-space: nowrap;

  i {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: currentColor;
  }
}

// 成员本地转发地址与房主邀请码复用同一点击复制行规范
.forward-list,
.invite-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.forward-pending,
.invite-empty {
  display: flex;
  align-items: center;
  min-height: 38px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 4px;
  color: var(--ds-text-muted);
  font-size: 12px;
}

.copy-row {
  --bracket-inset: -1px;
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 38px;
  padding: 0 11px;
  border: 1px solid var(--ds-border-default);
  border-radius: 4px;
  background: var(--ds-bg-panel);
  color: var(--ds-text-primary);
  text-align: left;
  cursor: pointer;
  transition: border-color 140ms ease, background-color 140ms ease;

  &:hover:not(:disabled) {
    border-color: var(--ds-border-strong);
    background: var(--ds-bg-panel-elevated);

    .copy-action {
      color: var(--ds-text-primary);
    }
  }

  &:disabled {
    opacity: 0.52;
    cursor: not-allowed;
  }

  &.is-copied {
    border-color: var(--ds-success-border);

    .copy-action {
      color: var(--ds-success);
    }
  }
}

.copy-proto {
  flex: none;
  padding: 1px 5px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  color: var(--ds-text-muted);
  font-size: 10.5px;
  line-height: 1.4;
}

.copy-value {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 500;
  color: var(--ds-text-primary);
}

.invite-code-val {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.06em;
  color: var(--ds-text-primary);
}

.copy-action {
  display: inline-flex;
  align-items: center;
  flex: none;
  color: var(--ds-text-muted);
  transition: color 140ms ease;
}

// 房间概况
.room-meta-dl {
  margin: 0 0 12px;

  > div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 0;
    border-bottom: 1px solid var(--ds-border-subtle);
    font-size: 12px;

    &:last-child {
      border-bottom: none;
    }
  }

  dt {
    color: var(--ds-text-muted);
    flex-shrink: 0;
  }

  dd {
    margin: 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--ds-text-secondary);
    text-align: right;
  }
}

.diag-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 0;
  border: none;
  background: transparent;
  color: var(--ds-text-muted);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  transition: color 140ms ease;

  &:hover {
    color: var(--ds-brand);
  }
}

// =============== 状态语义色 ===============
.tone-host { color: var(--ds-brand); }
.tone-connected { color: var(--ds-success); }
.tone-connecting,
.tone-reconnecting {
  color: var(--ds-warning);

  i {
    animation: mp-status-pulse 1.4s ease-in-out infinite;
  }
}
.tone-failed { color: var(--ds-error); }
.tone-offline,
.tone-idle { color: var(--ds-text-muted); }

@keyframes mp-status-pulse {
  50% { opacity: 0.32; }
}

// =============== 容器响应式（窄窗单栏并置顶连接栏） ===============
@container mp-room (max-width: 840px) {
  .room-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 20px;
  }

  .room-aside {
    order: -1;
    padding-left: 0;
    padding-bottom: 18px;
    border-left: none;
    border-bottom: 1px solid var(--ds-border-subtle);
  }
}

@container mp-room (max-width: 560px) {
  .roster-row {
    grid-template-columns: 2px 32px minmax(0, 1fr) auto;
    gap: 10px;
    padding: 10px 8px;
  }

  .seat-avatar {
    width: 32px;
    height: 32px;
  }

  .seat-link-col {
    display: none;
  }

  .seat-metrics {
    width: auto;
  }

  .seat-kick-btn {
    opacity: 1;
  }
}

@media (max-width: 720px) {
  .room-command-rail {
    flex-wrap: wrap;
    padding-bottom: 8px;
    gap: 8px 12px;
  }

  .room-rail-actions {
    width: 100%;
    justify-content: flex-end;
  }
}

@media (prefers-reduced-motion: reduce) {
  .roster-row,
  .copy-row,
  .seat-kick-btn,
  .rail-icon-btn,
  .diag-link-btn,
  .tone-connecting i,
  .tone-reconnecting i {
    transition: none;
    animation: none;
  }
}

.ds-page-animations-off {
  .tone-connecting i,
  .tone-reconnecting i {
    animation: none;
  }
}
</style>
