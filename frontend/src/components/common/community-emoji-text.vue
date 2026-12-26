<script setup lang="ts">
import {computed} from 'vue'

import {
  FORUM_EMOJI_KEY_PATTERN,
  FORUM_EMOJI_UNKNOWN_FALLBACK,
  getForumEmojiByKey,
  isSafeForumEmojiSrc,
  type ForumEmojiItem,
} from '../../utils/forum/forum-emojis'

// =============== 社区安全纯文本与本地表情渲染 ===============
// 说明：基于 Token 数组 + Vue 模板安全渲染纯文本与 [[emoji:<pack>:<id>]] 社区表情短码，严禁使用 v-html 拼装用户输入。
// 规则：
//   1. 图文混排时渲染 24×24px 行内透明 WebP；
//   2. 整行仅含 1–3 个已知本地表情且无其他非空字符时放大为 56×56px 大表情（对齐论坛 .forum-emoji.is-large 标准）；
//   3. 语法合法但本地未收录的键优雅降级为 [表情] 柔和胶囊，已知表情 alt/title 均展示中文名称。
// 边界：不发起任何网络请求，只映射受控 /emojis/<pack>/<id>.webp 路径；保留原始换行与空格结构。

type EmojiLineToken =
  | {readonly kind: 'text'; readonly value: string}
  | {readonly kind: 'emoji'; readonly key: string; readonly emoji: ForumEmojiItem}
  | {readonly kind: 'unknown'; readonly key: string; readonly label: string}

interface ParsedEmojiLine {
  readonly tokens: readonly EmojiLineToken[]
  readonly isLarge: boolean
}

const props = withDefaults(defineProps<{
  /** 待渲染的原始纯文本内容（可包含 [[emoji:<pack>:<id>]] 短码） */
  readonly text: string
  /** 是否允许纯表情行（1–3 个已知表情）放大为 56px 贴纸 */
  readonly allowLarge?: boolean
}>(), {
  allowLarge: true,
})

const EMOJI_TOKEN_SOURCE = '\\[\\[emoji:(' + FORUM_EMOJI_KEY_PATTERN.source.slice(1, -1) + ')\\]\\]'

function parseLine(line: string, allowLarge: boolean): ParsedEmojiLine {
  if (!line) return {tokens: [], isLarge: false}

  const pattern = new RegExp(EMOJI_TOKEN_SOURCE, 'g')
  const tokens: EmojiLineToken[] = []
  let cursor = 0
  let knownCount = 0
  let unknownCount = 0
  let hasNonWhitespaceText = false

  let match = pattern.exec(line)
  while (match !== null) {
    if (match.index > cursor) {
      const textPart = line.slice(cursor, match.index)
      if (textPart.trim().length > 0) hasNonWhitespaceText = true
      tokens.push({kind: 'text', value: textPart})
    }
    const key = match[1]
    const emoji = getForumEmojiByKey(key)
    if (emoji && isSafeForumEmojiSrc(emoji.src)) {
      knownCount += 1
      tokens.push({kind: 'emoji', key, emoji})
    } else {
      unknownCount += 1
      tokens.push({kind: 'unknown', key, label: FORUM_EMOJI_UNKNOWN_FALLBACK})
    }
    cursor = match.index + match[0].length
    match = pattern.exec(line)
  }

  if (cursor < line.length) {
    const tail = line.slice(cursor)
    if (tail.trim().length > 0) hasNonWhitespaceText = true
    tokens.push({kind: 'text', value: tail})
  }

  const isLarge = allowLarge && knownCount >= 1 && knownCount <= 3 && unknownCount === 0 && !hasNonWhitespaceText
  if (isLarge) {
    return {
      tokens: tokens.filter((token) => token.kind === 'emoji'),
      isLarge: true,
    }
  }
  return {tokens, isLarge: false}
}

const lines = computed<ParsedEmojiLine[]>(() => {
  const normalized = (props.text ?? '').replace(/\r\n?/g, '\n')
  if (!normalized) return []
  return normalized.split('\n').map((line) => parseLine(line, props.allowLarge))
})
</script>

<template>
  <!-- ~ 社区纯文本与表情混排内容 -->
  <!-- * 说明：逐行拆分文本与受控本地表情令牌，兼顾行内 24px 混排与纯表情行 56px 大表情。 -->
  <!-- * 依赖：utils/forum/forum-emojis.ts 本地权威表情清单。 -->
  <!-- * 边界：全部用户输入均经 Vue 文本插值输出，零 v-html 注入风险；未知键退化为柔和 [表情] 胶囊。 -->
  <span class="community-emoji-text">
    <template v-for="(line, lineIdx) in lines" :key="lineIdx">
      <br v-if="lineIdx > 0" />
      <span v-if="line.isLarge" class="community-emoji-only-line">
        <template v-for="(token, tokenIdx) in line.tokens" :key="tokenIdx">
          <img
            v-if="token.kind === 'emoji'"
            class="community-emoji is-large"
            :src="token.emoji.src"
            :alt="token.emoji.label"
            :title="token.emoji.label"
            loading="lazy"
            decoding="async"
            draggable="false"
          />
        </template>
      </span>
      <template v-else>
        <template v-for="(token, tokenIdx) in line.tokens" :key="tokenIdx">
          <template v-if="token.kind === 'text'">{{ token.value }}</template>
          <img
            v-else-if="token.kind === 'emoji'"
            class="community-emoji"
            :src="token.emoji.src"
            :alt="token.emoji.label"
            :title="token.emoji.label"
            loading="lazy"
            decoding="async"
            draggable="false"
          />
          <span
            v-else
            class="community-emoji-fallback"
            :title="`未收录表情 (${token.key})`"
          >{{ token.label }}</span>
        </template>
      </template>
    </template>
  </span>
</template>

<style scoped lang="scss">
.community-emoji-text {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
}

.community-emoji-only-line {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 2px 0;
  line-height: 1.25;
  vertical-align: middle;
}

.community-emoji {
  display: inline-block;
  width: 24px;
  height: 24px;
  margin: 0 2px;
  vertical-align: -6px;
  object-fit: contain;
  user-select: none;

  &.is-large {
    width: 56px;
    height: 56px;
    margin: 0;
    vertical-align: middle;
  }
}

.community-emoji-fallback {
  display: inline-block;
  padding: 0 4px;
  margin: 0 1px;
  border: 1px solid var(--ds-border-subtle);
  border-radius: 3px;
  background: var(--ds-hover-bg);
  color: var(--ds-text-muted);
  font-size: 0.86em;
  line-height: 1.45;
  vertical-align: baseline;
  user-select: none;
}
</style>
