import {Node} from '@tiptap/core'
import {VueNodeViewRenderer} from '@tiptap/vue-3'
import type {ForumCodexRef} from '../../../../types/forum'
import {formatCodexToken, parseCodexToken} from '../../../../utils/forum/forum-markdown'
import ForumCodexNodeView from './forum-codex-node-view.vue'

// =============== 图鉴行内原子节点 ===============
// 编辑器与阅读管线使用同一个标记，尚未收录的条目保留作者快照。
declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    forumCodex: {
      insertForumCodex: (ref: ForumCodexRef) => ReturnType
    }
  }
}

export const ForumCodexNode = Node.create({
  name: 'forumCodex',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  marks: '',

  addAttributes() {
    return {kind: {default: ''}, id: {default: ''}, mode: {default: 'badge'}, label: {default: ''}}
  },

  parseHTML() {
    return [{
      tag: 'span[data-forum-codex]',
      getAttrs: element => parseCodexToken(element.getAttribute('data-forum-codex') ?? '') || false,
    }]
  },

  renderHTML({node}) {
    const ref = node.attrs as ForumCodexRef
    const token = formatCodexToken(ref)
    return ['span', {
      'data-forum-codex': token,
      class: 'forum-codex',
      contenteditable: 'false',
      title: ref.label,
    }, ref.mode === 'icon' ? '◈' : ref.label]
  },

  renderText({node}) {
    return formatCodexToken(node.attrs as ForumCodexRef)
  },

  addCommands() {
    return {
      insertForumCodex: ref => ({state, commands}) => {
        const token = formatCodexToken(ref)
        const normalized = parseCodexToken(token)
        if (!normalized) return false
        const {$from} = state.selection
        if ($from.parent.type.spec.code || [...$from.marks(), ...(state.storedMarks ?? [])].some(mark => mark.type.spec.code)) {
          return commands.insertContent(token)
        }
        return commands.insertContent({type: this.name, attrs: {...normalized}})
      },
    }
  },

  addNodeView() {
    return VueNodeViewRenderer(ForumCodexNodeView)
  },
})
