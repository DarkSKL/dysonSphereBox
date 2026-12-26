import {HelpCircle} from '@lucide/vue'
import {NTooltip} from 'naive-ui'
import {h, type CSSProperties} from 'vue'
import type {contract} from '../../../../wailsjs/go/models'
import {modConflictOverwriteBlockedReason, modConflictTargetKind} from '../../../services/dysonSphere/mod/mod-operation-progress'

// =============== 模组冲突详情 ===============
// 市场与资源页展示同一份目标证据，标题和操作由调用方提供。
const conflictReasons = {
  directory: '同名文件夹占用了目标路径。跳过会保留该文件夹，也可结束本次操作，整理目录后重试。',
  missing: '目标文件已缺失，仍有归属冲突。可跳过该路径，或结束本次操作后重试。',
  unknown: '无法确认目标类型。可跳过该路径，或结束本次操作，检查路径后重试。',
}

// 补充字段含义，决策所需的路径和目标类型始终直接显示。
function renderConflictRow(label: string, value: string, help: string) {
  return h('p', [
    h('span', {class: 'font-medium mod-conflict-label'}, `${label}：`),
    h('span', value),
    h(NTooltip, {trigger: 'hover'}, {
      trigger: () => h(HelpCircle, {class: 'ml-1 inline-block align-[-2px] mod-conflict-help', size: 14, strokeWidth: 1.8}),
      default: () => help,
    }),
  ])
}

/** 共享冲突正文与窄窗布局，长路径折行，动作区可独立换行。 */
export function modConflictPresentation(conflict: contract.InstallConflictDTO) {
  const targetKind = modConflictTargetKind(conflict)
  const overwriteBlockedReason = modConflictOverwriteBlockedReason(conflict)
  const component = conflict.componentName || conflict.componentKey
  return {
    style: {maxWidth: 'calc(100vw - 32px)'},
    actionStyle: {flexWrap: 'wrap', rowGap: '8px'} satisfies CSSProperties,
    content: () => h('div', {
      class: 'space-y-2 text-sm leading-6 min-w-0 max-h-[60vh] overflow-y-auto [overflow-wrap:anywhere]',
    }, [
      renderConflictRow('组件', component, '发生冲突的模组组件。'),
      targetKind === 'file'
        ? renderConflictRow(
          '当前已存在版本',
          `${conflict.existingComponentName || conflict.existingPackageName || conflict.existingPackageKey || '本地文件'} ${conflict.existingComponentVersion || '未知版本'}`,
          '游戏目录里已经存在的文件版本，可能来自其它模组、之前安装的模组，或手动放入的本地文件。',
        )
        : h('p', conflictReasons[targetKind]),
      overwriteBlockedReason ? h('p', overwriteBlockedReason) : null,
      renderConflictRow(
        '本次将安装版本',
        `${component} ${conflict.componentVersion || '未知版本'}`,
        targetKind === 'file' && !overwriteBlockedReason
          ? '当前模组准备写入游戏目录的版本。选择覆盖会用这个版本替换当前已存在文件。'
          : '当前模组准备写入游戏目录的版本。',
      ),
      h('p', {class: 'break-all text-xs mod-conflict-path'}, `路径：${conflict.targetPath || conflict.relativePath || '未知'}`),
    ]),
  }
}
