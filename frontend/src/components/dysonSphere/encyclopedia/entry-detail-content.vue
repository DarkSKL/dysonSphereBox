<script setup lang="ts">
import {ArrowUpRight, ChevronRight} from '@lucide/vue'
import {computed, ref, watch} from 'vue'
import {BrowserOpenURL} from '../../../../wailsjs/runtime/runtime'
import {resolveCatalogEntry} from '../../../pages/services/encyclopedia/catalog'
import {formatProperty} from '../../../pages/services/encyclopedia/catalog-core'
import {researchName} from '../../../pages/services/encyclopedia/research'
import type {EncyclopediaEntry, EncyclopediaGuide, EncyclopediaKey, EncyclopediaRelationType} from '../../../types/encyclopedia'
import EntryIcon from './entry-icon.vue'
import RecipePanel from './recipe-panel.vue'

// =============== 图鉴条目详情正文内容 ===============
// 说明：统一承载基础身份、科技描述与效果、研究等级与属性、配方流程、关联实体跳转与离线导读正文，
//       供 EntryDetail 在侧栏抽屉模式与居中弹窗模式下复用，避免两套模板分叉。
// 边界：不持有外层弹层壳或返回历史栈；缺失属性不伪造数值，外部 Wiki 仅在用户明确点击后打开。

const props = defineProps<{
  readonly entry?: EncyclopediaEntry
  readonly level?: number
  readonly guide?: EncyclopediaGuide
}>()

const emit = defineEmits<{
  (event: 'open', key: EncyclopediaKey, level?: number): void
  (event: 'level', value: number | null): void
  (event: 'navigate', path: string): void
}>()

const expanded = ref(new Set<string>())
watch(() => props.entry?.id, () => {
  expanded.value = new Set()
})

const relationLabels: Record<EncyclopediaRelationType, string> = {
  ingredient: '研究材料', requiredItem: '显示科技所需物品', product: '产出', producer: '制作设备',
  prerequisite: '前置科技', implicitPrerequisite: '隐性前置科技', unlocks: '解锁配方',
  recipe: '生产配方', usedBy: '用于制作', researchUse: '用于研究', obtainedFrom: '采集来源',
}

const recipes = computed(() => props.entry?.kind === 'recipe' ? [props.entry] : (props.entry?.relations ?? [])
  .filter(relation => relation.type === 'recipe')
  .map(relation => resolveCatalogEntry(relation.target))
  .filter((entry): entry is EncyclopediaEntry => Boolean(entry)))

const groups = computed(() => {
  const entry = props.entry
  if (!entry) return []
  const skip = entry.kind === 'recipe' ? ['ingredient', 'product', 'producer', 'recipe'] : ['recipe']
  return (Object.keys(relationLabels) as EncyclopediaRelationType[]).filter(type => !skip.includes(type)).map(type => {
    let title = relationLabels[type]
    if (entry.kind === 'recipe' && type === 'prerequisite') title = '解锁科技'
    const items = entry.relations.filter(relation => relation.type === type).flatMap(relation => {
      const target = resolveCatalogEntry(relation.target)
      if (!target) return []
      const name = relation.level === undefined ? target.name.zh : researchName(target, relation.level).zh
      return [{...relation, entry: target, name}]
    })
    return {type, title, items}
  }).filter(group => group.items.length)
})

const guideEntries = computed(() => (props.guide?.related ?? [])
  .map(key => ({key, entry: resolveCatalogEntry(key)}))
  .filter(item => item.entry))

function toggleGroup(type: string): void {
  const next = new Set(expanded.value)
  next.has(type) ? next.delete(type) : next.add(type)
  expanded.value = next
}

function openWiki(): void {
  BrowserOpenURL('https://wiki.biligame.com/dsp/%E9%A6%96%E9%A1%B5')
}
</script>

<template>
  <!-- ~ 图鉴实体与导读详情正文 -->
  <!-- * 说明：展示图标、分组与原版 ID、科技说明/效果、属性清单、配方流程及关联实体快捷跳转 -->
  <!-- * 交互：点击关联实体或配方内物品上抛 open 事件，由外层壳完成同容器内切换与历史记录 -->
  <template v-if="entry">
    <div class="detail-identity">
      <EntryIcon :entry="entry" :size="64" />
      <div>
        <p class="detail-kind">
          {{ entry.group }}<template v-if="entry.gameId !== undefined"> · 原版 ID {{ entry.gameId }}</template>
        </p>
        <h2>{{ entry.name.zh }}</h2>
        <p v-if="entry.name.en" class="detail-en">{{ entry.name.en }}</p>
      </div>
    </div>

    <!-- ~ 科技说明与效果 -->
    <section v-if="entry.kind === 'technology' && (entry.description || entry.effect)" class="technology-note" aria-label="科技说明">
      <template v-if="entry.description">
        <h3>科技描述</h3>
        <p>{{ entry.description }}</p>
      </template>
      <template v-if="entry.effect">
        <h3>{{ entry.research ? '本级效果' : '研究效果' }}</h3>
        <p>{{ entry.effect }}</p>
      </template>
    </section>
    <p v-else-if="entry.description" class="detail-description">{{ entry.description }}</p>

    <!-- ~ 研究等级与属性 -->
    <dl v-if="entry.properties.length" class="detail-properties">
      <div v-if="entry.research && entry.research.maxLevel > entry.research.level" class="level-row">
        <dt>研究等级（{{ entry.research.level }}–{{ entry.research.maxLevel }} 级）</dt>
        <dd>
          <n-input-number
            :key="entry.id"
            size="small"
            :value="level"
            :min="entry.research.level"
            :max="entry.research.maxLevel"
            :precision="0"
            aria-label="研究等级"
            @update:value="value => emit('level', value)"
          />
        </dd>
      </div>
      <div v-for="property in entry.properties" :key="property.label">
        <dt>{{ property.label }}</dt>
        <dd>{{ formatProperty(property) }}</dd>
      </div>
    </dl>

    <section v-if="recipes.length" class="detail-section">
      <h3 class="detail-section-heading">
        {{ entry.kind === 'recipe' ? '配方流程' : '生产配方' }}<span>{{ recipes.length }}</span>
      </h3>
      <div class="recipe-list">
        <RecipePanel
          v-for="recipe in recipes.slice(0, expanded.has('recipes') ? undefined : 4)"
          :key="recipe.id"
          :recipe="recipe"
          @open="key => emit('open', key)"
        />
      </div>
      <button v-if="recipes.length > 4" type="button" class="expand-button" @click="toggleGroup('recipes')">
        {{ expanded.has('recipes') ? '收起配方' : `查看全部 ${recipes.length} 个配方` }}
      </button>
    </section>

    <section v-for="group in groups" :key="group.type" class="detail-section">
      <h3 class="detail-section-heading">{{ group.title }}<span>{{ group.items.length }}</span></h3>
      <div class="relation-list">
        <button
          v-for="relation in group.items.slice(0, expanded.has(group.type) ? undefined : 12)"
          :key="relation.target"
          type="button"
          class="relation-button ds-bracket-hover"
          @click="emit('open', relation.target, relation.level)"
        >
          <EntryIcon :entry="relation.entry" :size="29" />
          <span>{{ relation.name }}</span>
          <strong v-if="relation.quantity !== undefined">
            × {{ relation.quantity.toLocaleString('zh-CN') }}{{ relation.unit === '个' ? '' : relation.unit }}
          </strong>
          <ChevronRight :size="14" />
        </button>
      </div>
      <button v-if="group.items.length > 12" type="button" class="expand-button" @click="toggleGroup(group.type)">
        {{ expanded.has(group.type) ? '收起' : `查看全部 ${group.items.length} 项` }}
      </button>
    </section>
  </template>

  <template v-else-if="guide">
    <div class="guide-detail">
      <h2>{{ guide.title }}</h2>
      <p class="guide-summary">{{ guide.summary }}</p>
      <p v-for="paragraph in guide.paragraphs" :key="paragraph" class="guide-paragraph">{{ paragraph }}</p>
    </div>
    <section v-if="guideEntries.length" class="detail-section">
      <h3 class="detail-section-heading">继续查阅</h3>
      <div class="relation-list">
        <template v-for="item in guideEntries" :key="item.key">
          <button
            v-if="item.entry"
            type="button"
            class="relation-button ds-bracket-hover"
            @click="emit('open', item.key)"
          >
            <EntryIcon :entry="item.entry" :size="30" />
            <span>{{ item.entry.name.zh }}</span>
            <ChevronRight :size="14" />
          </button>
        </template>
      </div>
    </section>
    <n-button v-if="guide.to" type="primary" class="guide-action" @click="emit('navigate', guide.to)">
      {{ guide.action }}
    </n-button>
    <button type="button" class="wiki-link" @click="openWiki">
      前往 BWIKI 查阅更多<ArrowUpRight :size="15" />
    </button>
  </template>
</template>

<style scoped lang="scss">
.detail-identity { display: flex; align-items: center; gap: 17px; margin-bottom: 22px; }
.detail-identity > div { min-width: 0; }
.detail-kind { margin: 0 0 5px; color: var(--ds-text-secondary); font-size: 13px; }
h2 { margin: 0; color: var(--ds-text-primary); font-size: 20px; font-weight: 700; line-height: 1.4; overflow-wrap: anywhere; }
.detail-en { margin: 5px 0 0; color: var(--ds-text-secondary); font-size: 13px; overflow-wrap: anywhere; }
.detail-description, .guide-paragraph { color: var(--ds-text-secondary); font-size: 13px; line-height: 1.8; }
.technology-note { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 10px 18px; margin-bottom: 18px; font-size: 13px; line-height: 1.75; }
.technology-note h3 { margin: 0; color: var(--ds-text-primary); font-size: inherit; font-weight: 600; }
.technology-note p { margin: 0; color: var(--ds-text-secondary); }
.technology-note p, .detail-description { white-space: pre-line; overflow-wrap: anywhere; }
.technology-note p:last-child { color: var(--ds-text-primary); }
.detail-properties { margin: 0; border-top: 1px solid var(--ds-border-default); }
.detail-properties > div { display: flex; justify-content: space-between; gap: 16px; border-bottom: 1px solid var(--ds-border-subtle); padding: 9px 0; font-size: 13px; }
.detail-properties dt { flex-shrink: 0; color: var(--ds-text-secondary); }
.detail-properties dd { min-width: 0; margin: 0; color: var(--ds-text-primary); font-family: var(--ds-font-display); font-weight: 600; text-align: right; overflow-wrap: anywhere; }
.detail-properties .level-row { align-items: center; flex-wrap: wrap; }
.level-row dd { width: 128px; }
.detail-section { margin-top: 24px; }
.detail-section-heading { display: flex; align-items: center; gap: 9px; margin: 0 0 12px; color: var(--ds-text-primary); font-size: 14px; font-weight: 700; }
.detail-section-heading > span { color: var(--ds-text-secondary); font-family: var(--ds-font-display); font-size: 13px; font-weight: 400; }
.recipe-list { display: grid; gap: 12px; }
.relation-list { display: flex; flex-wrap: wrap; gap: 8px; }
.relation-button { display: inline-flex; min-width: 0; align-items: center; gap: 7px; border: 1px solid var(--ds-border-default); border-radius: 2px; padding: 5px 8px; background: transparent; color: var(--ds-text-primary); font-size: 12px; cursor: pointer; transition: background-color 150ms, border-color 150ms; }
.relation-button > span { overflow-wrap: anywhere; }
.relation-button > strong { flex-shrink: 0; font-family: var(--ds-font-display); font-weight: 500; }
.relation-button > svg { flex-shrink: 0; color: var(--ds-text-secondary); }
.relation-button { --bracket-color: var(--ds-brand); --bracket-inset: -1px; }
.relation-button:hover, .relation-button:focus-visible { border-color: transparent; background: var(--ds-active-bg); outline: none; }
.expand-button { border: 0; padding: 12px 0 0; background: transparent; color: var(--ds-brand); font-size: 13px; cursor: pointer; }
.guide-summary { margin: 14px 0 20px; color: var(--ds-text-primary); font-size: 14px; line-height: 1.7; }
.guide-paragraph { margin: 0 0 18px; }
.guide-action { margin-top: 28px; }
.wiki-link { display: flex; align-items: center; gap: 6px; margin-top: 30px; border: 0; padding: 0; background: transparent; color: var(--ds-text-secondary); font-size: 13px; cursor: pointer; }
</style>
