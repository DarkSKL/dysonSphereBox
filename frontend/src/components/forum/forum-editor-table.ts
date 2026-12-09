import Table from '@tiptap/extension-table'
import TableCell from '@tiptap/extension-table-cell'
import TableHeader from '@tiptap/extension-table-header'
import TableRow from '@tiptap/extension-table-row'
import type {EditorView} from '@tiptap/pm/view'
import {hasMarkdownTable, markdownToTiptapHtml} from '../../utils/forum-markdown'

// 两种编辑器共用表格结构与最小列宽，宽表只在表格容器内横向滚动。
export const forumTableExtensions = [
  Table.configure({resizable: false, renderWrapper: true, cellMinWidth: 64}),
  TableRow,
  TableHeader,
  TableCell,
]

// 将纯文本中的 Markdown 表格交给原有粘贴管线，沿用选区和过滤规则。
export function pasteForumMarkdownTable(view: EditorView, event: ClipboardEvent, allowTextStyle = false): boolean {
  if (view.state.selection.$from.parent.type.spec.code) return false
  const text = event.clipboardData?.getData('text/plain') ?? ''
  if (!hasMarkdownTable(text)) return false
  return view.pasteHTML(markdownToTiptapHtml(text, undefined, allowTextStyle))
}
