// =============== 帖子目录结构 ===============
// 说明：正文与编辑器共用标题层级和折叠规则，各自保留定位信息和折叠状态。
export interface DocOutlineHeading {
  /** 稳定节点键（含顺序与级别，避免同名标题冲突） */
  id: string
  /** 标题级别 1..4 */
  level: number
  /** 显示文本 */
  text: string
  /** 在所有标题中的顺序索引，用于精确定位 DOM 标题 */
  index: number
  /** TipTap 文档位置（仅可视化模式可用） */
  pos?: number
  /** Markdown 源码行号（从 0 开始，仅源码模式可用） */
  line?: number
  /** 最近的上级标题索引；无上级时为 null */
  parentIndex: number | null
  /** 是否存在下级子标题，用于渲染折叠三角 */
  hasChildren: boolean
  /** 相对视觉缩进层级（0..3），避免全篇只用 H2/H3 时左侧留白过大 */
  depth: number
}

// =============== 标题大纲层级归一化 ===============
// 说明：计算每个标题的父级索引、子级存在性与相对缩进深度，支撑编辑与阅读视图左侧目录树的折叠与导航。
export function buildOutlineTree(
  rawList: Array<{id?: string; level: number; text: string; pos?: number; line?: number}>,
): DocOutlineHeading[] {
  if (!rawList.length) return []

  const minLevel = rawList.reduce((min, item) => Math.min(min, item.level), 4)
  const items: DocOutlineHeading[] = []
  const stack: Array<{index: number; level: number}> = []

  rawList.forEach((raw, index) => {
    const level = Math.min(4, Math.max(1, raw.level))
    while (stack.length > 0 && stack[stack.length - 1].level >= level) {
      stack.pop()
    }
    const parentIndex = stack.length > 0 ? stack[stack.length - 1].index : null
    if (parentIndex !== null) {
      items[parentIndex].hasChildren = true
    }

    const heading: DocOutlineHeading = {
      id: raw.id || `h-${index}-${level}`,
      level,
      text: raw.text.trim() || '未命名标题',
      index,
      pos: raw.pos,
      line: raw.line,
      parentIndex,
      hasChildren: false,
      depth: Math.min(3, Math.max(0, level - minLevel)),
    }
    items.push(heading)
    stack.push({index, level})
  })

  return items
}

// 说明：直接从 ProseMirror 文档状态提取标题与精确文档 pos，便于点击目录时同步聚焦光标。
export function extractOutlineFromProseMirrorDoc(doc: {
  descendants: (callback: (node: {type: {name: string}; attrs: Record<string, unknown>; textContent: string}, pos: number) => boolean | void) => void
}): DocOutlineHeading[] {
  const raw: Array<{level: number; text: string; pos: number}> = []
  doc.descendants((node, pos) => {
    if (node.type.name === 'heading') {
      const level = Number(node.attrs?.level ?? 2)
      const text = (node.textContent || '').trim()
      if (text) {
        raw.push({level, text, pos})
      }
      return false
    }
    return true
  })
  return buildOutlineTree(raw)
}

// 说明：隐藏任一祖先已折叠的标题，保留原顺序和节点引用。限制遍历深度以避免异常父索引形成循环。
export function visibleOutlineHeadings(
  headings: readonly DocOutlineHeading[],
  collapsedIndexes: ReadonlySet<number>,
): DocOutlineHeading[] {
  return headings.filter((heading) => {
    let cursor = heading.parentIndex
    let guard = 0
    while (cursor !== null && guard < 16) {
      if (collapsedIndexes.has(cursor)) return false
      cursor = headings[cursor]?.parentIndex ?? null
      guard += 1
    }
    return true
  })
}
