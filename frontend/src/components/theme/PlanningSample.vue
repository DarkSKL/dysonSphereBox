<script setup lang="ts">
import {computed} from 'vue'
import {ChevronDown, ChevronRight, Crosshair, FolderOpen, Orbit, Plus, Shuffle} from '@lucide/vue'
import {useSurface} from '../../services/theme/surface'
import type {Layer, OfficialModule} from '../../services/theme/types'

// =============== 工作台静态预览 ===============
// 只取当前图层和控件目录，不访问存档、种子扫描器或规划服务。拆出的分组从原位置移除。
const props = defineProps<{module: OfficialModule; node: Layer; part: string}>()
defineEmits<{hint: []}>()
const surface = useSurface()
const seed = computed(() => props.module.id === 'game.seed')
const whole = computed(() => props.part === 'results')
const detached = (key: string) => !!props.node.instance && surface.parts.get(props.node.instance)?.has(props.module.id + '.' + key)
const show = (key: string) => props.part === key || (whole.value && !detached(key))
const settings = ['goals', 'byproducts', 'conditions', 'energy', 'photons', 'mining', 'recipes', 'logistics', 'compute']
const sections = computed(() => props.module.parts.filter(p => settings.includes(p.key) &&
  (p.key === props.part || (show('settings') && !detached(p.key)))))
const stars = Array.from({length: 54}, (_, i) => {
  const a = i * 2.4
  const r = 5.3 * Math.sqrt(i)
  return {x: 50 + Math.cos(a) * r, y: 50 + Math.sin(a) * r, radius: i % 7 === 0 ? .82 : .4}
})
</script>

<template>
  <!-- ~ 预览中的选择、生成和目录按钮仅说明用途 -->
  <div class="sample" :class="{whole, seed}" :inert="surface.mode==='design'" @click.stop="$emit('hint')">
    <template v-if="seed">
      <header v-if="show('toolbar')">
        <strong><Orbit :size="18" />地图种子</strong>
        <span class="field">种子　00000000 <Shuffle :size="14" /></span>
        <span class="primary">查看星系</span><small>64 颗恒星</small>
      </header>
      <div class="sky">
        <svg v-if="whole" viewBox="0 0 100 100" aria-hidden="true">
          <circle v-for="(star,i) in stars" :key="i" :cx="star.x" :cy="star.y" :r="star.radius" />
        </svg>
        <aside v-if="show('scanner')">
          <strong>种子筛选</strong><span>恒星条件　星系条件</span>
          <span class="field">恒星类型 <ChevronDown :size="14" /></span><span class="primary">开始扫描</span>
        </aside>
        <aside v-if="show('inspector')"><strong>恒星详情</strong><span>选择星图中的恒星查看行星和资源</span></aside>
      </div>
    </template>
    <template v-else>
      <header v-if="show('title') || show('saves')">
        <strong v-if="show('title')"><Orbit :size="19" />跨星球产业线</strong>
        <div v-if="show('saves')" class="saves">
          <small>跟随游戏设置</small><span class="field">选择存档 <ChevronDown :size="14" /></span><FolderOpen :size="16" />
        </div>
      </header>
      <div v-if="sections.length || whole || show('run') || show('views')" class="workbench">
        <aside v-if="sections.length">
          <section v-for="section in sections" :key="section.key">
            <template v-if="section.key==='goals'">
              <strong><Crosshair :size="15" />交付目标 <small>净产量 · 件/分</small></strong>
              <span class="primary"><Plus :size="14" />添加目标</span>
            </template>
            <template v-else-if="section.key==='conditions'">
              <strong>规划条件</strong><span>中心星球</span>
              <span class="field">自动选择 <ChevronDown :size="14" /></span>
              <span>优化偏好</span><span class="field">建造简单 <ChevronDown :size="14" /></span>
              <n-checkbox :checked="false">充分开发规划星球</n-checkbox>
            </template>
            <template v-else-if="section.key==='energy'">
              <strong>能源　　<n-checkbox checked>配套供电</n-checkbox></strong>
              <span class="field">自动推荐<ChevronDown :size="14" /></span>
              <small>结合负荷、星球条件和燃料推荐电源，可在星图中逐星指定。</small>
              <n-checkbox checked>制造发电燃料与透镜</n-checkbox>
            </template>
            <template v-else-if="section.key==='byproducts'">
              <n-checkbox :checked="false">加工副产物</n-checkbox>
              <n-checkbox checked>储存剩余副产物</n-checkbox>
              <span>仓储星球</span>
              <span class="field">自动集中到一颗星球<ChevronDown :size="14" /></span>
              <span>空仓缓冲（分钟）　　 60</span>
            </template>
            <strong v-else><ChevronRight :size="14" />{{section.name}}</strong>
          </section>
        </aside>
        <main v-if="whole || show('run') || show('views')">
          <div v-if="show('run')" class="run">
            <div><strong>准备规划</strong><small>请选择存档。</small></div>
            <span class="primary" aria-disabled="true">生成规划</span>
          </div>
          <div v-if="part==='views'" class="views">存档星图　　关系图与决策　　规划结果</div>
          <div v-if="whole" class="empty">
            <Orbit :size="56" :stroke-width=".8" />
            <strong>从一份存档开始</strong><span>选择顶部存档，查看资源与可建设星球。</span>
            <span class="field">选择存档目录</span>
          </div>
        </main>
      </div>
    </template>
  </div>
</template>

<style scoped lang="scss">
.sample {
  container: sample / size;
  display: flex; flex-direction: column; width: 100%; height: 100%; min-width: 0; overflow: auto;
  color: var(--ds-text-primary); font-size: 13px;
}
header, .saves, strong, .run, .primary, .field { display: flex; align-items: center; gap: 10px; }
header, .run { justify-content: space-between; flex-wrap: wrap; }
.whole header, .run { padding: 12px 18px; border-bottom: 1px solid var(--ds-border-default); }
header strong { font-size: 18px; white-space: nowrap; }
.saves { flex: 1; justify-content: flex-end; }
small { font-weight: 400; font-size: 12px; color: var(--ds-text-secondary); }
.field, .primary { min-height: 28px; padding: 3px 10px; border-radius: 4px; }
.field { border: 1px solid var(--ds-border-default); color: var(--ds-text-secondary); justify-content: space-between; }
.saves .field { width: min(240px, 64%); }
.primary { justify-content: center; background: var(--ds-brand); color: var(--ds-brand-contrast-text); }
.primary[aria-disabled] { opacity: .5; }
.workbench, main, .sky { display: flex; flex: 1; min-height: 0; min-width: 0; }
main { flex-direction: column; overflow: auto; }
aside { width: 100%; overflow: auto; background: var(--ds-bg-sidebar); }
.whole aside { width: clamp(284px, 25cqw, 350px); border-right: 1px solid var(--ds-border-default); }
section, .seed aside { display: flex; flex-direction: column; gap: 10px; padding: 14px; border-bottom: 1px solid var(--ds-border-subtle); }
.empty strong { font-size: 18px; color: var(--ds-text-primary); }
.empty, .views { flex: 1; display: grid; place-content: center; justify-items: center; text-align: center; gap: 12px; color: var(--ds-text-secondary); }
.sky { position: relative; isolation: isolate; justify-content: space-between; }
.whole .sky { background: #071323; }
.sky svg { position: absolute; inset: 0; margin: auto; width: 100%; height: 100%; fill: #b8dfff; z-index: -1; }
.whole .sky aside { width: min(30%, 290px); margin: 12px; height: max-content; }
@container sample (max-width: 800px) {
  .workbench { flex-direction: column; }
  .saves small { display: none; }
  .whole aside { width: 100%; max-height: 38cqh; }
  .empty { min-height: 180px; }
}
</style>
