<script setup lang="ts">
import {onScopeDispose, ref, shallowRef, watch} from 'vue'
import {contextService, contextError, contextCode, type ContextSettings, type ContextEntry} from '../../../services/agent-context'

// =============== 显式单次学习 ===============
// 仅提交用户看过的样本引用。收到受理回执后清空预览，超时禁止自动重投。
const props = defineProps<{settings: ContextSettings; busy: boolean}>()
const emit = defineEmits<{refresh: []; revoked: []}>()
const states: Record<string,string> = {queued: '已排队', running: '执行中', reserved: '额度已预留', completed: '已完成', failed: '失败', canceled: '已取消'}
// 视图释放后丢弃回执和刷新，避免旧样本请求改变新账号的状态。
let active = true
onScopeDispose(() => { active = false })
function failed(error: unknown) {
  if (!active) return
  result.value = contextError(error)
  if (['ACCOUNT_PENDING', 'ACCOUNT_PASSWORD_REQUIRED', 'NOT_AVAILABLE'].includes(contextCode(error) ?? '')) {
    preview.value = undefined
    samples.value = []
    emit('revoked')
  }
}
const pending = ref(false)
const samples = shallowRef<ContextEntry[]>([])
const preview = shallowRef<ContextEntry>()
const result = ref('')
watch(() => props.settings, () => {
  samples.value = []
  preview.value = undefined
})
async function load(id?: string) {
  if (pending.value) return
  pending.value = true
  result.value = ''
  preview.value = undefined
  const settings = props.settings
  try {
    if (id) {
      const entry = await contextService.GetContextEntry({id, kind: 'sample'})
      if (settings === props.settings) preview.value = entry
    } else {
      const page = await contextService.ListContextEntries({kind: 'sample', status: 'active', cursor: '', limit: 20})
      if (settings !== props.settings) return
      samples.value = page.items ?? []
      if (!samples.value.length) result.value = '暂无可预览的样本'
    }
  } catch (e) { failed(e) }
  finally { pending.value = false }
}
async function submit() {
  if (!preview.value?.body || pending.value || props.busy) return
  pending.value = true
  try {
    const reply = await contextService.RequestLearning({
      sampleID: preview.value.id, slotRevision: props.settings.slotRevision, requestID: crypto.randomUUID(),
    })
    if (!active) return
    result.value = reply.jobID ? '任务已受理，可刷新查看结果' : reply.reason || '本次未受理'
  } catch (e) {
    if (active) result.value = contextError(e)
  } finally {
    pending.value = false
    preview.value = undefined
    samples.value = []
    if (active) emit('refresh')
  }
}
</script>

<template>
  <!-- ~ 脱敏内容仅按需展开，读取预览不会触发学习 -->
  <div class="row">
    <div class="copy">
      <strong>单次学习</strong>
      <p v-if="settings.jobState">最近任务 · {{ states[settings.jobState] || '待核实' }}</p>
    </div>
    <n-button size="small" :disabled="busy || pending" @click="load()">预览样本</n-button>
    <n-select v-if="samples.length" class="full" placeholder="选择样本" :disabled="busy || pending"
      :options="samples.map(item => ({label: item.summary, value: item.id}))" :value="preview?.id" @update:value="load" />
    <div v-if="preview" class="full">
      <pre>{{ preview.body || '样本已不可用' }}</pre>
      <p>将向所选模型发送上述脱敏内容，可能产生费用。</p>
      <div class="tools">
        <n-button size="small" :disabled="busy || pending" @click="preview = undefined">取消</n-button>
        <n-button size="small" type="primary" :disabled="busy || pending || !preview.body || !!settings.learnerReason"
          @click="submit">发送并学习一次</n-button>
      </div>
    </div>
    <p v-if="result" class="full" role="status">{{ result }}</p>
  </div>
</template>

<style scoped>
.full { width: 100%; }
</style>
