import {Node} from '@tiptap/core'
import {VueNodeViewRenderer} from '@tiptap/vue-3'
import type {ForumDraftBindings} from '../../../../types/forum'
import {isForumRichSlot} from '../../../../utils/forum/forum-markdown'
import ForumSurveyNodeView from './forum-survey-node-view.vue'

// =============== 收集表块级原子节点 ===============
// 节点只承载槽位，业务配置通过编辑会话绑定读取。
export interface ForumSurveyNodeOptions {
  getBindings: () => ForumDraftBindings
  onEditSlot?: (slot: string) => void
}

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    forumSurvey: {
      insertForumSurvey: (slot: string) => ReturnType
    }
  }
}

export const ForumSurveyNode = Node.create<ForumSurveyNodeOptions>({
  name: 'forumSurvey',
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
      tag: 'div[data-forum-survey][data-slot]',
      getAttrs: element => {
        const slot = element.getAttribute('data-slot') ?? ''
        return isForumRichSlot('survey', slot) ? {slot} : false
      },
    }]
  },

  renderHTML({node}) {
    return ['div', {'data-forum-survey': '', 'data-slot': node.attrs.slot, contenteditable: 'false'}, '收集表']
  },

  renderText({node}) {
    const slot = String(node.attrs.slot || '')
    return isForumRichSlot('survey', slot) ? '[[survey:' + slot + ']]' : ''
  },

  addCommands() {
    return {
      insertForumSurvey: slot => ({state, commands}) => {
        if (!isForumRichSlot('survey', slot) || state.selection.$from.depth > 1 || state.selection.$from.parent.type.spec.code) return false
        return commands.insertContent([{type: this.name, attrs: {slot}}, {type: 'paragraph'}])
      },
    }
  },

  addNodeView() {
    return VueNodeViewRenderer(ForumSurveyNodeView)
  },
})
