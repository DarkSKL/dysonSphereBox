<script setup lang="ts">
import {computed, onMounted, onDeactivated, ref, watch} from 'vue'
import {GetStatus} from '../../../../wailsjs/go/modDependence/BepInExService'
import {ListInstalledPackageKeys} from '../../../../wailsjs/go/modDependence/InstallerService'
import {useRoomProjection} from '../../../composables/multiplayer/useMultiplayerState'
import * as api from '../../../services/community/multiplayer'
import {codeText, type RoomResolveResult} from '../../../types/multiplayer'
import {getAgentSettings} from '../../../services/agent'
import RoomTask from './room-task.vue'

// =============== 入房环境复核 ===============
// 工具历史可能截断。使用本机投影复查，邀请码与密码不进入会话。

const {state, restore} = useRoomProjection()
const ready = ref(false)
const busy = ref(false)
const error = ref('')
const code = ref('')
const password = ref('')
const preview = ref<RoomResolveResult | null>(null)
const receipt = ref<{id:string; name:string; host:boolean} | null>(null)
const online = computed(() => state.value?.connection.state === 'online' && state.value.account.loggedIn)
const full = computed(() => !!preview.value && preview.value.room.memberCount >= preview.value.room.maxMembers)
const packages = ['thunderstore:nebula:NebulaMultiplayerMod', 'thunderstore:starfi5h:NebulaCompatibilityAssist']

function reset() {
  preview.value = null
  password.value = ''
  error.value = ''
}
watch(code, reset)
onDeactivated(reset)

async function check() {
  const [framework, installed, current, settings] = await Promise.all([GetStatus(), ListInstalledPackageKeys(), api.getMultiplayerState(), getAgentSettings()])
  if (!current?.account.loggedIn || current.connection.state !== 'online' || current.room || !settings.allowMultiplayerWrite) return false
  return !!framework?.gameDir && framework.installed && !framework.missingFiles?.length
    && packages.every(key => installed?.some(item => item.toLowerCase().startsWith(key.toLowerCase() + ':')))
}

onMounted(async () => {
  try {
    await restore()
    ready.value = await check()
    if (!ready.value && !state.value?.room) error.value = '未能确认联机环境、连接或联机操作权限，请检查后重试。'
  } catch {
    error.value = '无法复核联机环境，请重新检查。'
  }
})

// =============== 邀请解析与确认 ===============
// 解析成功后由用户核对房间，只有服务端要求时才提交密码。
async function submit() {
  const invite = code.value.trim()
  if (!invite || busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (!await check()) {
      error.value = '联机环境或房间状态已变化，请重新检查。'
      return
    }
    const target = preview.value
    if (!target) {
      const result = await api.resolveRoom('', invite)
      if (result.code !== 0) {
        error.value = codeText(result.code, result.msg)
        return
      }
      const data = result.data as RoomResolveResult
      if (!data?.room?.roomId || typeof data.needPassword !== 'boolean') {
        error.value = '无法确认房间信息，请重新查询。'
        return
      }
      preview.value = data
      return
    }
    if (full.value || (target.needPassword && !password.value)) return
    const result = await api.joinRoom('', invite, target.needPassword ? password.value : '')
    password.value = ''
    if (result.code !== 0) {
      error.value = codeText(result.code, result.msg)
      return
    }
    receipt.value = {id:target.room.roomId, name:target.room.name, host:false}
    code.value = ''
    await restore()
  } catch {
    error.value = '操作未能确认，请检查当前房间状态。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <!-- 入房成功后沿用实时成员卡，失效邀请可直接改码重查。 -->
  <RoomTask v-if="receipt" :receipt="receipt" :state="state" />
  <form v-else-if="ready && online && !state?.room" class="join-task" @submit.prevent="submit">
    <strong>加入房间</strong>
    <n-input v-model:value="code" :disabled="busy" placeholder="输入邀请码" aria-label="邀请码" clearable />
    <template v-if="preview">
      <span>{{ preview.room.name }} · {{ preview.room.memberCount }}/{{ preview.room.maxMembers }} 人</span>
      <span v-if="full">房间已满，请更换邀请码或稍后重新查询。</span>
      <n-input v-else-if="preview.needPassword" v-model:value="password" :disabled="busy"
        type="password" show-password-on="click" placeholder="输入房间密码" aria-label="房间密码" />
    </template>
    <span v-if="error" role="alert">{{ error }}</span>
    <div>
      <n-button v-if="preview" size="small" :disabled="busy" @click="reset">重新查询</n-button>
      <n-button type="primary" size="small" attr-type="submit" :loading="busy"
        :disabled="!code.trim() || full || (!!preview?.needPassword && !password)">
        {{ preview ? '加入房间' : '查询房间' }}
      </n-button>
    </div>
  </form>
  <span v-else-if="error" role="alert">{{ error }}</span>
</template>

<style scoped>
.join-task { display: grid; gap: 10px; width: min(100%, 420px); margin-top: 12px; padding: 14px; box-sizing: border-box; border: 1px solid color-mix(in srgb, currentColor 16%, transparent); border-radius: 8px; }
.join-task > div:last-child { display: flex; justify-content: flex-end; gap: 8px; }
[role="alert"] { color: var(--ds-danger, #d65050); }
</style>
