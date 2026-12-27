<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {Copy, Link2, LogOut, RotateCcw, Users, X} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import CurrentRoom from '../../multiplayer/current-room.vue'
import {codeText, type MultiplayerState} from '../../../types/multiplayer'
import * as api from '../../../services/community/multiplayer'
import {copyMultiplayerText} from '../../../utils/multiplayer'

// =============== 会话房间生命周期 ===============
// 回执仅定位房间，角色、端口和邀请以当前投影为准。失联不能推断房间已关闭。
const props = defineProps<{
  receipt: {id:string; name:string; host:boolean}
  state: MultiplayerState | null
}>()
const message = useMessage()
const live = computed(() => props.state?.room?.snapshot.roomId === props.receipt.id ? props.state : null)
const online = computed(() => props.state?.connection.state === 'online')
const host = computed(() => live.value?.room?.role === 'host')
const invite = computed(() => host.value && online.value ? live.value?.room?.invite : undefined)
const pending = computed(() => new Set(live.value?.pending ?? []))
const actions = {invite:api.inviteRoom, close:api.closeRoom, leave:api.leaveRoom, retry:api.retryLink}
type Action = keyof typeof actions
const working = ref<Action>()
const busy = computed(() => !!working.value || Object.keys(actions).some(key => pending.value.has(key)))
const expired = ref(false)
const link = computed(() => 'dsbox://multiplayer/join?inviteCode=' + encodeURIComponent(invite.value?.code ?? ''))

// 邀请到期只更新本地显示，生成新码需房主主动操作。
watch(() => invite.value?.expiresAtMs, (until, _, cleanup) => {
  let timer: number | undefined
  function check(): void {
    const left = (until || 0) - Date.now()
    expired.value = !!until && left <= 0
    if (left > 0) timer = window.setTimeout(check, Math.min(left, 2147483647))
  }
  check()
  cleanup(() => window.clearTimeout(timer))
}, {immediate:true})

async function copy(asLink: boolean): Promise<void> {
  const data = invite.value
  if (!data?.code || (data.expiresAtMs && data.expiresAtMs <= Date.now())) return
  try {
    await copyMultiplayerText(asLink ? link.value : data.code)
    message.success(asLink ? '已复制邀请链接' : '已复制邀请码')
  } catch {
    message.error('复制失败，请手动复制')
  }
}

// 联机绑定操作的是当前房间，确认后再次校验身份，避免历史卡片误操作新房间。
async function run(key: Action): Promise<void> {
  if (busy.value || !online.value || !live.value) return
  working.value = key
  try {
    const current = await api.getMultiplayerState()
    const role = key === 'close' || key === 'invite' ? 'host' : 'member'
    if (!live.value || !online.value || current?.connection.state !== 'online'
      || current.room?.snapshot.roomId !== props.receipt.id || current.room.role !== role) {
      message.warning('房间或连接状态已变化，请稍后再试')
      return
    }
    const result = await actions[key]()
    if (result.code !== 0) message.error(codeText(result.code, result.msg))
  } finally {
    working.value = undefined
  }
}
</script>

<template>
  <!-- 主控复用联机页的探测与波形，仅在房主视图提供当前有效的邀请。 -->
  <CurrentRoom v-if="live" compact :state="live" :pending="pending" :busy="busy" :online="online" @retry="run('retry')">
    <template #invite>
      <div v-if="online" class="invite">
        <div class="line">
          <span>邀请码</span>
          <button v-if="invite?.code && !expired" class="copy" type="button" aria-label="复制邀请码" :disabled="busy" @click="copy(false)">
            <code>{{ invite.code }}</code><Copy :size="14"/>
          </button>
          <span v-else>{{ expired ? '已过期' : '尚未生成' }}</span>
          <n-button size="small" secondary :loading="working==='invite' || pending.has('invite')" :disabled="busy" @click="run('invite')">
            <template #icon><RotateCcw :size="14"/></template>{{ invite?.code ? '更新' : '生成' }}
          </n-button>
        </div>
        <div v-if="invite?.code && !expired" class="line">
          <span>邀请链接</span>
          <button class="copy" type="button" aria-label="复制邀请链接" :disabled="busy" @click="copy(true)">
            <code>{{ link }}</code><Link2 :size="15"/>
          </button>
        </div>
      </div>
    </template>
    <template #actions>
      <footer>
        <n-popconfirm :key="host ? 'close' : 'leave'" positive-text="确认" negative-text="取消" @positive-click="run(host ? 'close' : 'leave')">
          <template #trigger>
            <n-button size="small" :type="host ? 'error' : 'default'" secondary :disabled="!online || busy">
              <template #icon><X v-if="host" :size="15"/><LogOut v-else :size="15"/></template>
              {{ host ? '解散房间' : '退出房间' }}
            </n-button>
          </template>
          {{ host ? '确认解散房间并断开所有成员的连接？' : '确认退出当前房间？' }}
        </n-popconfirm>
        <n-button v-if="!host && live.links?.[0]?.state !== 'connected' && !live.relayAdmission" size="small" :disabled="!online || busy" @click="run('retry')">重试连接</n-button>
      </footer>
    </template>
  </CurrentRoom>
  <div v-else class="history">
    <Users :size="15"/>{{ receipt.name }} · {{ !online ? '等待同步' : receipt.host ? '已关闭' : '已不在房间' }}
  </div>
</template>

<style scoped lang="scss">
.invite { display:grid; gap:6px; padding-top:9px; border-top:1px dashed var(--ds-border-default); }
.line, .copy, footer, .history { display:flex; align-items:center; gap:8px; min-width:0; }
.line, .history { font-size:12px; color:var(--ds-text-secondary); overflow-wrap:anywhere; }
.line > span:first-child { min-width:52px; }
.line > :nth-child(2) { flex:1; }
.copy { justify-content:space-between; color:var(--ds-text-primary); text-align:left; cursor:pointer; }
.copy svg { flex:none; }
.copy:hover { color:var(--ds-brand); }
.copy:disabled { opacity:.6; cursor:default; }
.line:first-child code { font-size:15px; font-weight:600; }
footer, .history { margin-top:10px; flex-wrap:wrap; }
</style>
