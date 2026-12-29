<script setup lang="ts">
import {onBeforeUnmount, onMounted, ref, useId} from 'vue'
import {Heart, Minus, Plus, RefreshCw} from '@lucide/vue'
import {ABOUT_DEVELOPERS} from '../../data/about-dossier'
import snapshot from '../../data/about-chronicle.snapshot.json'
import {projectChronicleTimeline} from '../../utils/about-chronicle'
import type {ChronicleSnapshot} from '../../types/about'
import OrbitalTimeline from '../system/about/orbital-timeline.vue'
import MemberAvatar from '../system/about/member-avatar.vue'
import {useSurface} from '../../services/theme/surface'

// =============== 星纪预览 ===============
// 只投影随包快照，不读取主窗口缓存、同步仓库或请求贡献者头像。缩放和定位只作用于本次预览。
const view = projectChronicleTimeline(snapshot as ChronicleSnapshot, ABOUT_DEVELOPERS)
const id = useId()
const surface = useSurface()
const developers = view.developers.map(dev => ({
  ...dev, avatarSrc: dev.avatarSrc?.startsWith('data:image/') ? dev.avatarSrc : ABOUT_DEVELOPERS.find(p => p.id === dev.id)?.avatarSrc,
}))
const timeline = ref<InstanceType<typeof OrbitalTimeline>>()
const zoom = ref(100)
const isDark = () => document.documentElement.dataset.theme === 'dark'
const dark = ref(isDark())
const observer = new MutationObserver(() => { dark.value = isDark() })
onMounted(() => observer.observe(document.documentElement, {attributes:true, attributeFilter:['data-theme']}))
onBeforeUnmount(() => observer.disconnect())
</script>

<template>
  <!-- ~ 静态星图可在预览中平移与缩放 -->
  <div class="about-page" :class="{'is-dark':dark}" :inert="surface.mode==='design'">
    <OrbitalTimeline ref="timeline" static-preview :developers="developers" :nodes="view.nodes" :months="view.months"
      :major-gaps="view.majorGaps" :launch-date="view.launchDate" :snapshot-date="view.snapshotDate"
      current-version="" kind-filter="all" :active-author-id="null" :hovered-dev-id="null" :is-dark="dark"
      :animations-enabled="false" @zoom-change="zoom=$event" />
    <header>
      <div v-for="dev in developers.slice(0,3)" :key="dev.id" class="avatar">
        <MemberAvatar :unique-key="id+'-'+dev.id" :preset="dev.avatarPreset" :src="dev.avatarSrc"
          :object-position="dev.avatarPosition" :name="dev.name" />
      </div>
      <span>致谢</span><span><Heart :size="12" />赞助</span>
    </header>
    <footer>
      <button aria-label="缩小星纪" @click="timeline?.stepZoom(-10)"><Minus :size="12" /></button>
      {{ zoom }}%
      <button aria-label="放大星纪" @click="timeline?.stepZoom(10)"><Plus :size="12" /></button>
      <button aria-label="定位当前版本" @click="timeline?.focusCurrentVersion()"><RefreshCw :size="12" /></button>
    </footer>
  </div>
</template>

<style scoped lang="scss">
@use '../system/about/about-visual';
header, footer, header span { display: flex; align-items: center; gap: 8px; }
header, footer { position: absolute; right: 22px; z-index: 45; pointer-events: none; font-size: 12px; }
header {
  top: 12px;
  .avatar { flex: 0 0 30px; width: 30px; height: 30px; border-radius: 50%; margin-left: -10px; overflow:hidden; }
  span { background: var(--ds-bg-panel); padding: 5px 10px; border: 1px solid var(--ds-border-default); border-radius: 3px; }
  span:last-child { color: var(--about-gold); border-color: currentColor; }
}
footer { bottom: 11px; color: var(--ds-text-secondary);
  button { display:grid; place-items:center; width:24px; height:24px; cursor:pointer; pointer-events:auto; border:1px solid var(--ds-border-default); }
}
</style>
