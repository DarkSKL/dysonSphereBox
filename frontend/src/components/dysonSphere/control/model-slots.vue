<script setup lang="ts">
import {computed, onMounted, ref} from 'vue'
import {useMessage} from 'naive-ui'
import {useModelCatalog} from '../../../composables/agent/useModelCatalog'
import {accountProviderId, findAgentProvider} from '../../../services/agent-providers'
import {control} from '../../../services/agent-control'
import {parseAgentError} from '../../../services/agent'
import type {ModelSlot} from '../../../services/game-display'

// =============== 模型分工 ===============
// 说明：只展示保存过的连接，不转存 API 密钥。伴随没有账号模型选项，也不会隐式选择对话模型。
const {profiles} = useModelCatalog()
const message = useMessage()
const selected = ref({planning: '', companion: ''})
const saving = ref('')
const ready = ref(false)
const slots = [
  {id: 'planning', name: '长线规划', fallback: '跟随当前对话模型', hint: '发起规划时使用。跟随对话模型时会消耗该模型的额度。'},
  {id: 'companion', name: '伴随轻量模型', fallback: '仅规则表情（0 Token）', hint: '留空不消耗主模型额度。选用独立服务后，正常回复结束时会发送本轮问答摘要，可能产生费用。'},
] as const
const key = (value: ModelSlot) => value.provider && value.model ? JSON.stringify([value.provider, value.model]) : ''
const models = computed(() => profiles.value.flatMap(profile => {
  const provider = profile.label || findAgentProvider(profile.provider).label
  const items = profile.models?.length ? profile.models : profile.model ? [{id: profile.model, label: profile.model}] : []
  return items.map(item => ({
    label: provider + ' · ' + (item.label || item.id), value: JSON.stringify([profile.provider, item.id]),
    provider: profile.provider, model: item.id,
  }))
}))
function options(slot: typeof slots[number]) {
  const rows = models.value.filter(item => slot.id !== 'companion' || item.provider !== accountProviderId)
  const value = selected.value[slot.id]
  return [{label: slot.fallback, value: ''}, ...rows,
    ...(value && !rows.some(item => item.value === value) ? [{label: '原模型已不可用，请重选', value, disabled: true}] : [])]
}
async function save(id: 'planning' | 'companion', value: string) {
  if (saving.value || value === selected.value[id]) return
  const item = models.value.find(entry => entry.value === value)
  if (value && !item) return
  saving.value = id
  try {
    const update = id === 'planning' ? control.SetPlanningModel : control.SetCompanionModel
    await update(item?.provider ?? '', item?.model ?? '')
    selected.value[id] = value
    message.success('模型分工已保存')
  } catch (error) { message.error(parseAgentError(error)) }
  finally { saving.value = '' }
}
onMounted(async () => {
  try {
    const [planning, companion] = await Promise.all([control.GetPlanningModel(), control.GetCompanionModel()])
    selected.value = {planning: key(planning), companion: key(companion)}
    ready.value = true
  } catch (error) { message.error(parseAgentError(error)) }
})
</script>

<template>
  <!-- ~ 独立保存，默认只规则，不与主模型切换器共享选择 -->
  <section class="slots">
    <h3>模型分工</h3>
    <div v-for="slot in slots" :key="slot.id" class="slot">
      <strong>{{ slot.name }}</strong>
      <n-select size="small" :aria-label="slot.name" :options="options(slot)" :value="selected[slot.id]" :disabled="!!saving || !ready"
        :loading="saving === slot.id" @update:value="save(slot.id, $event)" />
      <p>{{ slot.hint }}</p>
    </div>
  </section>
</template>

<style scoped lang="scss">
.slots { padding-top: 16px; border-top: 1px solid var(--ds-border-default); margin-top: 18px; }
h3 { font-size: 15px; font-weight: 600; margin: 0 0 12px; }
.slot { display: grid; grid-template-columns: minmax(90px, auto) minmax(0, 1fr); gap: 7px 14px; align-items: center; margin: 14px 0; }
strong { font-size: 13px; font-weight: 500; }
p { grid-column: 1/-1; color: var(--ds-text-secondary); line-height: 1.65; font-size: 12px; margin: 0; }
</style>
