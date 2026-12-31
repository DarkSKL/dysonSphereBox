import {parseForumMarkdown} from './forum-markdown'
import {
  formatForumTextStyleToken,
  MAX_OPEN_LENGTH,
  mergeForumTextStyle,
  parseForumTextStyleToken,
  STYLE_END,
  STYLE_START,
  wrapForumTextStyle,
  type ForumTextStyle,
  type ForumTextStyleChange,
  type StyleTokenMeta,
} from './forum-text-style'

// =============== 正文样式配额与源码选区 ===============
// 说明：发帖和资源编辑共用正文解析器统计样式，源码改写也按相同的分词结果检查选区。
// 边界：标签语法、配对和渲染规则由文字样式模块维护，源码编辑不单独创建解析器。

// 职责：按正文的真实解析节点统计配额，合法空标签同样计入。
export function countForumStyles(markdown: string): number {
  let count = 0
  for (const block of parseForumMarkdown(markdown, {allowTextStyle: true})) {
    for (const token of block.children ?? []) {
      if (token.type === 'forum_text_style_open') count++
    }
  }
  return count
}

// 使用：识别完整选中的外壳。嵌套内容保留原文，由可视化序列化负责拍平。
function readForumTextStyleWrapper(markdown: string): {style: ForumTextStyle; content: string} | undefined {
  if (!markdown.startsWith(STYLE_START) || !markdown.endsWith(STYLE_END)) return
  const blocks = parseForumMarkdown(markdown, {allowTextStyle: true})
  if (blocks.length !== 3 || blocks[0].type !== 'paragraph_open') return
  const children = blocks[1].children ?? []
  const open = children[0]
  const close = children[children.length - 1]
  if (open?.type !== 'forum_text_style_open' || close?.type !== 'forum_text_style_close') return
  const openMeta = open.meta as StyleTokenMeta
  const closeMeta = close.meta as StyleTokenMeta
  if (!openMeta.attributes || closeMeta.end !== markdown.length || closeMeta.openStart !== openMeta.start) return
  return {style: openMeta.attributes, content: markdown.slice(openMeta.end, closeMeta.start)}
}

// 职责：定位源码选区与可直接更新的样式外壳，允许光标停在空模板中。
export function forumSourceStyleSelection(markdown: string, start: number, end: number): {
  start: number
  end: number
  content: string
  style: ForumTextStyle
} {
  const selected = markdown.slice(start, end)
  const wrapper = readForumTextStyleWrapper(selected)
  if (wrapper) return {start, end, ...wrapper}

  if (markdown.startsWith(STYLE_END, end)) {
    const openAt = markdown.lastIndexOf(STYLE_START, start)
    if (openAt >= 0 && start - openAt <= MAX_OPEN_LENGTH) {
      const style = parseForumTextStyleToken(markdown.slice(openAt, start))
      if (style) return {start: openAt, end: end + STYLE_END.length, content: selected, style}
    }
  }
  return {start, end, content: selected, style: {}}
}

// 边界：不在源码中制造跨块或代码区样式。选中内容仍保留，空模板将光标放入标签之间。
export function applyForumSourceStyle(
  markdown: string,
  start: number,
  end: number,
  change: ForumTextStyleChange,
): {markdown: string; start: number; end: number} | undefined {
  const selection = forumSourceStyleSelection(markdown, start, end)
  const oldOpen = formatForumTextStyleToken(selection.style)
  const open = formatForumTextStyleToken(mergeForumTextStyle(selection.style, change))
  const replacement = wrapForumTextStyle(open, selection.content)
  const before = markdown.slice(0, selection.start)
  const after = markdown.slice(selection.end)
  const next = before + replacement + after
  if (oldOpen || open) {
    const unwrapped = before + selection.content + after
    const plainCount = countForumStyles(unwrapped)
    if ((oldOpen && countForumStyles(markdown) <= plainCount) || (open && countForumStyles(next) <= plainCount)) return
  }
  const offset = selection.start + open.length
  return {markdown: next, start: offset, end: offset + selection.content.length}
}
