import {Node} from '@tiptap/core'
import {VueNodeViewRenderer} from '@tiptap/vue-3'
import type {ForumDraftBindings} from '../../../../types/forum'
import {isForumRichSlot} from '../../../../utils/forum/forum-markdown'
import ForumEmbedNodeView from './forum-embed-node-view.vue'

// =============== 内联网页块级原子节点 ===============
// 节点只承载槽位，业务配置通过编辑会话绑定读取。
export interface ForumEmbedNodeOptions {
  getBindings: () => ForumDraftBindings
  onEditSlot?: (slot: string) => void
}

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    forumEmbed: {
      insertForumEmbed: (slot: string) => ReturnType
    }
  }
}

export const ForumEmbedNode = Node.create<ForumEmbedNodeOptions>({
  name: 'forumEmbed',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,

  addOptions() {
    return {
      getBindings: () => ({
        images: {}, videos: {}, blueprints: {}, mods: {}, saves: {},
        embeds: {}, surveys: {}, remoteEmbeds: {}, remoteSurveys: {}, surveyUpdates: [],
      }),
      onEditSlot: undefined,
    }
  },

  addAttributes() {
    return {slot: {default: ''}}
  },

  parseHTML() {
    return [{
      tag: 'div[data-forum-embed][data-slot]',
      getAttrs: element => {
        const slot = element.getAttribute('data-slot') ?? ''
        return isForumRichSlot('embed', slot) ? {slot} : false
      },
    }]
  },

  renderHTML({node}) {
    return ['div', {'data-forum-embed': '', 'data-slot': node.attrs.slot, contenteditable: 'false'}, '内联网页']
  },

  renderText({node}) {
    const slot = String(node.attrs.slot || '')
    return isForumRichSlot('embed', slot) ? '[[embed:' + slot + ']]' : ''
  },

  addCommands() {
    return {
      insertForumEmbed: slot => ({state, commands}) => {
        if (!isForumRichSlot('embed', slot) || state.selection.$from.depth > 1 || state.selection.$from.parent.type.spec.code) return false
        return commands.insertContent([{type: this.name, attrs: {slot}}, {type: 'paragraph'}])
      },
    }
  },

  addNodeView() {
    return VueNodeViewRenderer(ForumEmbedNodeView)
  },
})
