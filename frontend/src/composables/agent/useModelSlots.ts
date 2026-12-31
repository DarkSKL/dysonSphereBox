import {computed} from 'vue'
import {useModelCatalog} from './useModelCatalog'
import {findAgentProvider} from '../../services/agent-providers'
import type {ModelSlot} from '../../services/game-display'

// =============== 独立模型槽选项 ===============
// 只读取已保存的档案，不触发模型探测；各用途分别决定允许使用的档案。
export const slotKey = (value: ModelSlot) => value.provider && value.model ? JSON.stringify([value.provider, value.model]) : ''
export function useSlotModels(profiles = useModelCatalog().profiles) {
  return computed(() => profiles.value.flatMap(profile => {
    const provider = profile.label || findAgentProvider(profile.provider).label
    const items = profile.models?.length ? profile.models : profile.model ? [{id: profile.model, label: profile.model}] : []
    return items.map(item => ({
      label: provider + ' · ' + (item.label || item.id), value: JSON.stringify([profile.provider, item.id]),
      provider: profile.provider, model: item.id,
    }))
  }))
}
