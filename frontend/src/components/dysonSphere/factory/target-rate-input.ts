import {NInput} from 'naive-ui'
import {computed, defineComponent, h, onBeforeUnmount, type PropType} from 'vue'
import type {WorkspaceTarget} from '../../../composables/dysonSphere/useQuantWorkspace'
import {addRat, makeRat, parseTargetRateText, ratToExactInputText, toExactInputText} from '../../../pages/services/dysonSphere/factory-exact'

// =============== 目标产量输入 ===============
// 说明：工作区实时读取文本，离焦或回车提交一笔修改。上下键仍可按 1/min 微调。
// 边界：工作区统一保存草稿和撤销历史，控件只提交自己发起的编辑。
export default defineComponent({
  props: {
    target: {type: Object as PropType<WorkspaceTarget>, required: true},
    size: {type: String as PropType<'tiny' | 'small'>, default: 'tiny'},
    disabled: Boolean,
    hideUnit: Boolean,
  },
  emits: {
    edit: (_targetKey: number, _text: string) => true,
    commit: (_targetKey: number) => true,
  },
  setup(props, {emit}) {
    const value = computed(() => props.target.rateExact ?? toExactInputText(props.target.ratePerMinute))
    const parsed = computed(() => parseTargetRateText(value.value))
    const validationMessage = computed(() => typeof parsed.value === 'string' ? parsed.value : '')
    let editingKey: number | undefined
    const edit = (text: string): void => {
      editingKey = props.target.key
      emit('edit', editingKey, text)
    }
    const commit = (): void => {
      if (editingKey === undefined) return
      emit('commit', editingKey)
      editingKey = undefined
    }
    onBeforeUnmount(commit)
    const onKeydown = (event: KeyboardEvent): void => {
      if (event.isComposing) return
      if (event.key === 'Enter') {
        event.preventDefault()
        commit()
        return
      }
      if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || typeof parsed.value === 'string') return
      if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
      event.preventDefault()
      const next = ratToExactInputText(addRat(parsed.value, makeRat(event.key === 'ArrowUp' ? 1n : -1n, 1n)))
      if (typeof parseTargetRateText(next) !== 'string') edit(next)
    }

    return () => h(NInput, {
      size: props.size,
      value: value.value,
      disabled: props.disabled,
      status: validationMessage.value ? 'error' : undefined,
      inputProps: {
        'aria-label': '期望目标产量',
        'aria-invalid': validationMessage.value ? 'true' : undefined,
        title: validationMessage.value || '每分钟产量，支持小数和分数',
        spellcheck: false,
      },
      'onUpdate:value': edit,
      onBlur: commit,
      onKeydown,
    }, props.hideUnit ? undefined : {suffix: () => '/min'})
  },
})
