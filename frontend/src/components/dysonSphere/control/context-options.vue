<script setup lang="ts">
import {computed, ref, watch, onMounted, shallowRef} from 'vue'
import {accountProviderId} from '../../../services/agent-providers'
import {getAgentSettings, type AgentProviderProfile} from '../../../services/agent'
import {slotKey, useSlotModels} from '../../../composables/agent/useModelSlots'
import {temporaryOptions, type ContextSettings, type ContextPatch} from '../../../services/agent-context'
import ContextSample from './context-sample.vue'

// =============== 展示顺序与生效状态 ===============
// 开关回显用户请求值，有效性与依赖原因取自宿主，未知项不提交。
const props = defineProps<{settings: ContextSettings; learning: boolean; busy: boolean; available: boolean}>()
const emit = defineEmits<{save: [patch: ContextPatch, temporary?: boolean]; refresh: []; revoked: []}>()
const engine = [
  ['工作区', [
    ['workingMemory', '工作记忆', '记录当前会话的目标、笔记与进度。'],
    ['autoManage', '自动整理', '自动更新关注点并归档笔记。'],
    ['agentManage', '主动管理', '允许助手整理和写入私有笔记。'],
    ['checkpoints', '检查点', '保存和恢复进度。关闭长期记忆时仅供当前会话使用。'],
  ]],
  ['资料与经验', [
    ['longMemory', '长期记忆', '允许跨会话保存和检索记忆、读取用户知识。'],
    ['experiences', '经验', '在同一用户下保留和推荐脱敏经验。禁用的条目需要手动恢复。'],
    ['passiveLearning', '被动学习', '根据工具使用记录调整推荐顺序。'],
    ['sharedContext', '多 Agent 共享', '在已授权角色间共享必要摘要。'],
  ]],
  ['请求组装', [
    ['perception', '现场增强', '按需加入现场摘要和变化。'],
    ['dynamicTools', '动态工具', '根据任务选择工具组。'],
    ['skillSelection', 'Skill 选择', '召回相关操作文档。'],
    ['historySearch', '历史检索', '查找已归档的消息。'],
    ['localRecall', '主动检索', '允许助手搜索和读取可访问的本地记忆。'],
    ['compression', '增强压缩', '用摘要或差量替代部分历史。'],
    ['adaptiveBudget', '动态预算', '按请求开销调整资料用量。'],
    ['diagnostics', '效果统计', '记录选择、淘汰与用量指标。'],
  ]],
] as const
const learner = [['任务授权', [
  ['background', '后台任务', '允许无人值守的学习任务。'],
  ['autoSummarize', '自动总结', '需要同时开启后台任务。'],
  ['suggestRevision', '修订建议', '允许根据证据变化请求经验修订。'],
  ['allowExternal', '允许外发', '脱敏样本可能经模型服务发送至外部并产生费用。本机地址也可能转发。'],
]]] as const
// 临时偏好仅提供宿主认可的前台项，安全快照不得被误认作已保存的用户设置。
const pending = computed(() => props.settings.accessMode === 'pending')
const groups = computed(() => {
  if (props.learning) return learner
  if (!pending.value) return engine
  return engine.map(([title, rows]) => [title, rows.filter(([id]) => temporaryOptions.has(id))] as const)
    .filter(([, rows]) => rows.length)
})
const temporary = {longMemory: false, checkpoints: false, experiences: false, passiveLearning: false, diagnostics: false}
const changed = computed(() => engine.flatMap(([, rows]) => rows.filter(([id]) =>
  id in temporary && props.settings.features[id]?.requested).map(([, name]) => name)))

// =============== 独立学习模型与额度 ===============
// 档案列表按面板代次重新读取，避免使用上一个账号的全局模型目录。仅读取已有连接，不试用模型。
const profiles = shallowRef<AgentProviderProfile[]>([])
const modelError = ref(false)
const models = useSlotModels(profiles)
onMounted(async () => {
  if (!props.learning || props.settings.accessMode !== 'verified' || props.settings.readOnly) return
  try {
    const saved = await getAgentSettings()
    profiles.value = saved.profiles ?? []
  } catch { modelError.value = true }
})
const selected = computed(() => props.learning && props.settings.modelSlot ? slotKey(props.settings.modelSlot) : '')
const options = computed(() => {
  const list = models.value.filter(item => item.provider !== accountProviderId)
  return [{label: '不使用模型', value: ''}, ...list,
    ...(selected.value && !list.some(item => item.value === selected.value)
      ? [{label: '原模型已失效，请重新选择', value: selected.value, disabled: true}] : [])]
})
function choose(value: string) {
  const slot = models.value.find(item => item.value === value && item.provider !== accountProviderId)
  if (value && !slot) return
  emit('save', {modelSlot: {provider: slot?.provider ?? '', model: slot?.model ?? ''}})
}
const budget = ref<number | null>(null)
watch(() => props.settings, value => { budget.value = value.dailyTokens }, {immediate: true})
</script>

<template>
  <!-- ~ 存储范围 -->
  <!-- * 边界：停用主开关保留用户原有选择，收紧范围需显式确认。 -->
  <p v-if="settings.accessMode === 'unavailable'">下方为安全默认值，仅供查看，不会写入原设置。</p>
  <p v-else-if="!available && !pending">未找到插件，请刷新目录。</p>
  <div v-if="!learning && settings.accessMode !== 'pending' && settings.accessMode !== 'unavailable'" class="row">
    <p class="copy">关闭长期记忆后，经验仍可单独保留。</p>
    <n-popconfirm :disabled="busy || !available" positive-text="应用" negative-text="取消" @positive-click="emit('save', temporary, true)">
      <template #trigger><n-button size="small" :disabled="busy || !available">停用跨次记忆</n-button></template>
      <div style="max-width: min(300px, 70vw)">
        关闭主动学习{{ changed.length ? '及' + changed.join('、') : '' }}。此设置持续到手动恢复，原聊天和动作台账仍保留。
      </div>
    </n-popconfirm>
  </div>

  <!-- ~ 学习独立额度与模型 -->
  <template v-else-if="learning && settings.accessMode === 'verified' && !settings.readOnly">
    <p v-if="modelError" role="alert">读取学习模型列表失败，请刷新后再选择。</p>
    <p v-if="settings.learnerReason" role="status">待机 · {{ settings.learnerReason }}</p>
    <p v-else role="status">可接受学习任务</p>
    <div class="row">
      <strong>学习模型</strong>
      <n-select class="copy" aria-label="学习模型" size="small" :options="options" :value="selected" :disabled="busy || modelError" @update:value="choose" />
      <p class="full">仅使用选定的独立连接。清空后停止学习，主对话和规划模型不会代替它。</p>
    </div>
    <div class="row">
      <strong>每日 Token</strong>
      <n-input-number class="copy" v-model:value="budget" size="small" :min="0" :max="1000000" :precision="0" :disabled="busy" />
      <n-button size="small" :disabled="busy || budget === null || budget === settings.dailyTokens"
        @click="budget !== null && emit('save', {dailyTokens: budget})">保存额度</n-button>
      <p class="full">今日已用 {{ settings.used }} · 预留 {{ settings.reserved }} · 总额 {{ settings.dailyTokens }}，含缓存和输出。额度为 0 时停止调用。</p>
      <p class="full">每份样本预留 8,704 Token（输入最多 8,192，输出最多 512）。每日上限 1,000,000。</p>
    </div>
    <ContextSample @revoked="emit('revoked')" :settings="settings" :busy="busy" @refresh="emit('refresh')" />
  </template>

  <!-- ~ 受控二级开关 -->
  <section v-for="[title, rows] in groups" :key="title">
    <h3>{{ title }}</h3>
    <div v-for="[id, name, tip] in rows" :key="id" class="row">
      <div class="copy">
        <strong>{{ name }}</strong>
        <p>{{ tip }}</p>
        <p v-if="!pending && !settings.readOnly && (settings.features[id]?.reason || !settings.features[id]?.effective)">
          {{ settings.features[id]?.effective ? '生效中' : settings.features[id]?.requested ? '待机' : '已关闭' }} · {{ settings.features[id]?.reason || (settings.features[id] ? '未启用' : '当前版本不可用') }}
        </p>
      </div>
      <n-switch :aria-label="name" :disabled="busy || (!available && !pending) || settings.readOnly || !settings.features[id]" :value="settings.features[id]?.requested ?? false"
        @update:value="emit('save', {[id]: $event})" />
    </div>
  </section>
</template>

<style scoped>
h3 { padding-top: 15px; }
.full { width: 100%; }
</style>
