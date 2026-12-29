<script setup lang="ts">
import {computed, onMounted, ref, shallowRef} from 'vue'
import {ChevronLeft, ChevronRight, Search} from '@lucide/vue'
import CategoryGrid from '../dysonSphere/encyclopedia/category-grid.vue'
import EntrySection from '../dysonSphere/encyclopedia/entry-section.vue'
import AchievementList from '../dysonSphere/encyclopedia/achievement-list.vue'
import {encyclopediaCategories, defaultEncyclopediaCategory} from '../../services/encyclopedia/categories'
import {encyclopediaAchievements} from '../../data/encyclopedia/achievements'
import {loadAllCatalog, loadLocalIconPack, resolveCatalogEntry} from '../../services/encyclopedia/catalog'
import {buildSearchIndex, searchCatalog} from '../../utils/encyclopedia/catalog-core'
import type {EncyclopediaCategory, EncyclopediaEntry, EncyclopediaKey} from '../../types/encyclopedia'
import {useSurface} from '../../services/theme/surface'

// =============== 离线图鉴的独立试阅 ===============
// 只复用盒子本地的分类、物品、成就视图。不启动主路由、详情抽屉或账号服务。
const surface = useSurface()
const entries = shallowRef<EncyclopediaEntry[]>([])
const category = ref<EncyclopediaCategory>(defaultEncyclopediaCategory)
const query = ref('')
const page = ref(1)
const failed = ref(false)
const title = computed(() => query.value ? '搜索结果' : encyclopediaCategories.find(c => c.key === category.value)!.label)
const index = computed(() => buildSearchIndex(entries.value))
const hits = computed(() => {
  const kind = category.value
  if (kind === 'achievement') return []
  return searchCatalog(index.value, query.value, query.value ? {} : kind === 'combat'
    ? {kinds: ['building','item','technology','resource'], combat:true} : {kinds:[kind]})
})
const achievements = computed(() => encyclopediaAchievements.filter(row =>
  !query.value || row.name.includes(query.value) || row.condition.includes(query.value)))
const count = computed(() => category.value === 'achievement' ? achievements.value.length : hits.value.length)
const limit = computed(() => category.value === 'achievement' ? 6 : 32)
const max = computed(() => Math.max(1, Math.ceil(count.value / limit.value)))
const from = computed(() => (page.value - 1) * limit.value)
const rows = computed(() => hits.value.slice(from.value, from.value + limit.value))
const prizes = computed(() => achievements.value.slice(from.value, from.value + limit.value).map(a => ({
  ...a, entries: (a.related || []).flatMap(key => {
    const entry = resolveCatalogEntry(key)
    return entry ? [{key,entry}] : []
  }),
})))
function choose(key: EncyclopediaCategory) { category.value = key; page.value = 1; query.value = '' }
function open(key: EncyclopediaKey) {
  const entry = resolveCatalogEntry(key)
  if (entry) surface.notice('「' + entry.name.zh + '」的完整资料可在盒子里查看')
}
onMounted(async () => {
  void loadLocalIconPack()
  try { entries.value = await loadAllCatalog() } catch { failed.value = true }
})
</script>
<template>
  <!-- ~ 使用官方只读组件和分类，不注册全局事件 -->
  <div class="preview-atlas">
    <header>
      <h1>游戏图鉴</h1>
      <label><Search :size="15" /><input aria-label="预览搜索游戏图鉴" v-model="query" @input="page=1" placeholder="搜索名称、别名或原版 ID…" /></label>
    </header>
    <CategoryGrid :active="category" :animate="false" @select="choose" />
    <p v-if="failed">图鉴数据暂时无法展示</p>
    <p v-else-if="!entries.length">正在读取离线图鉴…</p>
    <p v-else-if="!count">没有找到相关条目</p>
    <AchievementList v-else-if="category==='achievement'" :achievements="prizes" :total="count" @open="open" />
    <EntrySection v-else :title="title" :kind="rows[0]?.kind ?? 'building'" :entries="rows" :total="count"
      :show-names="true" :show-kinds="!!query" @open="open" />
    <footer v-if="max>1">
      <button aria-label="上一页" :disabled="page===1" @click="page--"><ChevronLeft :size="14" /></button>
      {{ page }} / {{ max }}
      <button aria-label="下一页" :disabled="page===max" @click="page++"><ChevronRight :size="14" /></button>
    </footer>
  </div>
</template>
<style scoped lang="scss">
.preview-atlas { container: encyclopedia / inline-size; padding: 12px; width: 100%; height: 100%; min-width: 0; overflow: auto; }
header, label, footer { display: flex; gap: 12px; align-items: center; }
header { justify-content: space-between; flex-wrap: wrap; margin: 0 0 14px; h1 { font-size: 19px; font-weight: 600; margin: 0; } }
label { height: 32px; padding: 0 10px; border: 1px solid var(--ds-border-default); border-radius: 4px; width: min(100%,290px); }
input { min-width: 0; flex: 1; font: 13px var(--ds-font-ui); color: inherit; background: transparent; outline: none; }
p, footer { margin: 16px 0; justify-content: center; color: var(--ds-text-secondary); font-size: 13px; }
button { display: grid; place-items: center; width: 28px; height: 28px; cursor: pointer; &:disabled { opacity: .4; } }
</style>
