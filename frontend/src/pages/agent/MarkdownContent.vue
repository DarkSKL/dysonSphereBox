<script setup lang="ts">
import MarkdownIt from 'markdown-it'
import { computed } from 'vue'

const props = defineProps<{ content: string }>()

// 安全边界：关闭内联 HTML，避免模型输出被当作 HTML/脚本注入；
// 链接统一加 noopener / noreferrer / nofollow，并强制新窗口打开。
const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
  typographer: false,
})

const defaultLinkOpen = md.renderer.rules.link_open

md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
  const token = tokens[idx]
  if (token) {
    token.attrSet('target', '_blank')
    token.attrSet('rel', 'noopener noreferrer nofollow')
  }
  return defaultLinkOpen
    ? defaultLinkOpen(tokens, idx, options, env, self)
    : self.renderToken(tokens, idx, options)
}

// 仅为渲染器生成的围栏代码添加复制入口，代码仍由 markdown-it 转义。
const fence = md.renderer.rules.fence!
md.renderer.rules.fence = (...args) =>
  `<div class="code-frame"><button type="button" class="copy-code">复制代码</button>${fence(...args)}</div>`

async function copyCode(event: MouseEvent) {
  const button = event.target
  if (!(button instanceof HTMLButtonElement) || !button.matches('.copy-code')) return
  const code = button.nextElementSibling?.querySelector('code')
  if (!code) return
  try {
    await navigator.clipboard.writeText(code.textContent ?? '')
    button.textContent = '已复制'
  } catch {
    button.textContent = '复制失败'
  }
  window.setTimeout(() => { button.textContent = '复制代码' }, 1500)
}

const html = computed(() => md.render(props.content ?? ''))
</script>

<template>
  <div class="markdown-body" @click="copyCode" v-html="html" />
</template>

<style scoped lang="scss">
.markdown-body {
  font-size: 13px;
  line-height: 1.7;
  color: inherit;
  overflow-wrap: anywhere;

  :deep(> *:first-child) { margin-top: 0; }
  :deep(> *:last-child) { margin-bottom: 0; }

  :deep(p) { margin: 0 0 8px; }

  :deep(h1),
  :deep(h2),
  :deep(h3),
  :deep(h4) {
    margin: 12px 0 6px;
    font-weight: 700;
    line-height: 1.4;
  }
  :deep(h1) { font-size: 22px; }
  :deep(h2) { font-size: 19px; }
  :deep(h3) { font-size: 16px; }
  :deep(h4) { font-size: 13px; }

  :deep(ul),
  :deep(ol) {
    margin: 0 0 8px;
    padding-left: 20px;
  }
  :deep(li) { margin: 2px 0; }

  :deep(a) {
    color: var(--ds-info);
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  :deep(blockquote) {
    margin: 0 0 8px;
    padding: 4px 10px;
    border-left: 3px solid var(--ds-border-default);
    color: var(--ds-text-secondary);
  }

  :deep(code) {
    padding: 1px 4px;
    border-radius: 3px;
    background: var(--ds-bg-panel);
    font-family: var(--ds-font-mono);
    font-size: 13px;
  }

  :deep(.copy-code) {
    display: block;
    margin-left: auto;
    padding: 4px 8px;
    border: 0;
    background: transparent;
    color: var(--ds-text-secondary);
    cursor: pointer;
    font-size: 12px;
  }
  :deep(.copy-code:hover) { color: var(--ds-text-primary); }
  :deep(pre) {
    margin: 0 0 8px;
    padding: 8px 10px;
    overflow-x: auto;
    border: 1px solid var(--ds-border-subtle);
    border-radius: 4px;
    background: var(--ds-bg-panel);
    font-family: var(--ds-font-mono);
    font-size: 13px;
    line-height: 1.6;
  }

  :deep(pre code) {
    padding: 0;
    background: transparent;
    font-size: inherit;
  }

  :deep(table) {
    display: block;
    overflow-x: auto;
    width: 100%;
    margin: 0 0 8px;
    border-collapse: collapse;
    font-size: 13px;
  }
  :deep(th),
  :deep(td) {
    padding: 5px 8px;
    border: 1px solid var(--ds-border-subtle);
    text-align: left;
  }
  :deep(th) {
    background: var(--ds-bg-panel);
    font-weight: 600;
  }

  :deep(hr) {
    margin: 10px 0;
    border: 0;
    border-top: 1px solid var(--ds-border-subtle);
  }

  :deep(img) {
    max-width: 100%;
    border-radius: 4px;
  }
}
</style>