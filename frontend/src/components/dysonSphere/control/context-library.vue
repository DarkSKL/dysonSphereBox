<script setup lang="ts">
import {computed, onScopeDispose, ref, shallowRef, watch} from 'vue'
import {useMessage} from 'naive-ui'
import {contextService, contextError, contextCode, type ContextEntry, type TransferRequest, type TransferResult} from '../../../services/agent-context'
import ContextDetail from './context-detail.vue'
import ContextUsage from './context-usage.vue'
import {diagnosticTitle} from '../../../services/context-usage'

// =============== 分页查询 ===============
// 只读取当前页摘要。切换类型、状态、授权或退出面板后，迟到的内容和预览一律作废。
const props = defineProps<{diagnostic: boolean; enabled: boolean; knowledge: boolean; experience: boolean}>()
const emit = defineEmits<{revoked: []}>()
const message = useMessage()
const sourceLabels: Record<string,string> = {
  engine: '引擎诊断', learner: '学习建议', import: 'Markdown 导入', verified: '手动确认', user: '用户笔记',
}
const kinds = {experience: '经验', knowledge: '用户知识', memory: '记忆', checkpoint: '检查点'}
const statuses: Record<string, string> = {
  candidate: '候选', pending: '待确认', trusted: '可信', suspect: '存疑', expired: '已过期',
  archived: '已归档', disabled: '已禁用', active: '生效中',
}
const kind = ref(props.diagnostic ? 'diagnostic' : 'experience')
const status = ref('')
const filters = [{label: '全部状态', value: ''}, ...Object.entries(statuses).map(([value, label]) => ({label, value}))]
const items = shallowRef<ContextEntry[]>([])
const detail = shallowRef<ContextEntry>()
const selected = ref<string[]>([])
const cursors = ref<string[]>([])
const next = ref('')
const busy = ref(false)
const error = ref('')
const preview = shallowRef<{input: TransferRequest; result: TransferResult}>()
const allowed = computed(() => props.enabled && (kind.value === 'knowledge' ? props.knowledge : props.experience))
const transferable = computed(() => ['experience', 'knowledge'].includes(kind.value))
let seq = 0
onScopeDispose(() => { seq++ })

async function run(action: (version: number) => Promise<void>, write = false) {
  const version = ++seq
  error.value = ''
  busy.value = true
  try {
    await action(version)
  } catch (e) {
    if (version !== seq) return
    if (['ACCOUNT_PENDING', 'ACCOUNT_PASSWORD_REQUIRED', 'NOT_AVAILABLE'].includes(contextCode(e) ?? '')) {
      detail.value = undefined
      preview.value = undefined
      items.value = []
      emit('revoked')
      return
    }
    const reason = contextError(e)
    if (write) {
      message.warning(reason)
      await list()
    } else {
      detail.value = undefined
      preview.value = undefined
      error.value = reason
    }
  } finally {
    if (version === seq) busy.value = false
  }
}
function list(stack: string[] = []) {
  detail.value = undefined
  preview.value = undefined
  selected.value = []
  items.value = []
  next.value = ''
  return run(async version => {
    const result = await contextService.ListContextEntries({
      kind: kind.value, status: status.value, cursor: stack.at(-1) ?? '', limit: 20,
    })
    if (version !== seq) return
    items.value = result.items ?? []
    next.value = result.nextCursor
    cursors.value = stack
  })
}
watch([kind, status, () => props.enabled, allowed], () => list(), {immediate: true})
function open(id: string) {
  void run(async version => {
    const value = await contextService.GetContextEntry({id, kind: kind.value})
    if (version === seq) detail.value = value
  })
}

// =============== 管理和迁移 ===============
// 文件选择只由宿主进行。确认沿用预览时的选择，取消和失败都丢弃令牌。
function change(operation: string, body: string) {
  const row = detail.value
  if (!row || busy.value) return
  void run(async version => {
    await contextService.ChangeContextEntry({
      id: row.id, kind: row.kind, expectedRevision: row.revision, operation, body,
    })
    if (version !== seq) return
    message.success(operation === 'delete' ? '已删除' : '条目已更新')
    await list(cursors.value)
  }, true)
}
function transfer(direction: string) {
  if (busy.value) return
  const confirmed = preview.value
  const input = confirmed?.input ?? {
    kind: kind.value, direction, ids: direction === 'export' ? [...selected.value] : [], previewToken: '',
  }
  void run(async version => {
    const result = await contextService.TransferContextEntries(input)
    if (version !== seq) return
    if (!confirmed) {
      preview.value = {input: {...input, previewToken: result.previewToken}, result}
      return
    }
    message.info('已' + (direction === 'import' ? '导入' : '导出') + ' ' + result.count + ' 项，跳过 ' + result.skipped + ' 项')
    await list()
  }, !!confirmed)
}
</script>

<template>
  <!-- ~ 知识、经验与诊断分开查询，纯文本渲染 -->
  <ContextUsage v-if="diagnostic && detail" :entry="detail" @back="detail = undefined" />
  <ContextDetail v-else-if="detail" :entry="detail" :enabled="allowed" :busy="busy" :status="statuses[detail.status]"
    @back="detail = undefined" @change="change" />
  <section v-else-if="preview">
    <div class="row">
      <h3 class="copy">Markdown {{ preview.input.direction === 'export' ? '导出' : '导入' }}预览</h3>
      <n-button size="small" :disabled="busy" @click="preview = undefined">取消</n-button>
      <n-button size="small" type="primary" :disabled="busy || !allowed || !preview.result.previewToken || !preview.result.count"
        @click="transfer(preview.input.direction)">确认{{ preview.input.direction === 'export' ? '导出' : '导入' }}</n-button>
    </div>
    <p>可处理 {{ preview.result.count }} 项 · 跳过 {{ preview.result.skipped }} 项 · 预览两分钟内有效</p>
    <p v-for="(reason, i) in preview.result.reasons" :key="i">{{ reason }}</p>
    <p v-if="preview.input.direction === 'export'">请核实正文没有个人信息。只会写入新文件，已有文件将被拒绝。</p>
    <pre class="transfer-preview">{{ preview.result.preview }}</pre>
  </section>
  <template v-else>
    <div class="row">
      <n-select v-if="!diagnostic" v-model:value="kind" size="small" style="width: 115px" :disabled="busy" aria-label="资料类型"
        :options="Object.entries(kinds).map(([value, label]) => ({label, value}))" @update:value="status = ''" />
      <n-select v-if="kind === 'experience'" v-model:value="status" :options="filters" :disabled="busy" size="small" style="width: 112px" aria-label="经验状态" />
      <n-button size="small" :loading="busy" @click="list()">刷新</n-button>
    </div>
    <p v-if="diagnostic">每条记录对应一次请求。查看 Token 用量、请求体大小和消息分项。</p>
    <template v-if="transferable">
      <div class="tools">
        <n-button size="small" :disabled="busy || !allowed" @click="transfer('import')">导入 Markdown</n-button>
        <n-button size="small" :disabled="busy || !selected.length || selected.length > 20 || !allowed" @click="transfer('export')">导出所选（{{ selected.length }}）</n-button>
      </div>
      <p v-if="!allowed && enabled">请选择已开启对应存储的授权账号。用户知识需要长期记忆，经验需要经验开关。</p>
      <p>请选择本地 UTF-8 Markdown 文件，每批最多 20 份，每份最多 256 KiB。导入经验从候选开始。</p>
    </template>
    <p v-if="!enabled && !diagnostic">引擎关闭时可以查看和删除已保存的资料。</p>
    <p v-if="error" role="alert">{{ error }}</p>
    <n-empty v-else-if="!items.length && !busy" :description="diagnostic ? '暂无诊断，请检查效果统计并完成一轮对话' : '当前筛选下暂无资料'" />
    <!-- ~ 当前页选择与详情 -->
    <div v-for="item in items" :key="item.id" class="row">
      <n-checkbox v-if="transferable && allowed" :aria-label="'选择' + item.summary" :checked="selected.includes(item.id)" :disabled="busy || (selected.length >= 20 && !selected.includes(item.id))"
        @update:checked="selected = $event ? [...selected, item.id] : selected.filter(id => id !== item.id)" />
      <div class="copy">
        <strong v-if="diagnostic">{{ diagnosticTitle(item) }}</strong>
        <strong v-else>{{ item.summary }}</strong>
        <p>{{ [statuses[item.status], sourceLabels[item.source] || item.source, item.revision && '版本 ' + item.revision].filter(Boolean).join(' · ') }}</p>
      </div>
      <n-button size="small" text type="primary" :disabled="busy" @click="open(item.id)">查看</n-button>
    </div>
    <div v-if="next || cursors.length" class="tools">
      <n-button size="small" :disabled="busy || !cursors.length" @click="list(cursors.slice(0, -1))">上一页</n-button>
      第 {{ cursors.length + 1 }} 页
      <n-button size="small" :disabled="busy || !next" @click="list([...cursors, next])">下一页</n-button>
    </div>
  </template>
</template>

<style scoped>
.transfer-preview { overflow-y: auto; max-height: min(34vh, 320px); white-space: pre-wrap; overflow-wrap: anywhere; }
.tools, .n-empty { margin-top: 14px; }
</style>
