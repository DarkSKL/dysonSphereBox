<script setup lang="ts">
import {computed} from 'vue'
import {ArrowUpRight, Boxes, Cable, CircuitBoard, Compass, Container, Heart, Map, Layers, Orbit, Package, Settings2, Zap} from '@lucide/vue'
import {itemTypes} from '../../services/theme/items'

// =============== 列表部件样例 ===============
// 说明：样例与正式条目使用相同的部位名称；素材均为程序内置图标，不加载市场图片或用户资料。
// 边界：按钮只向预览层回传样例标题，不提供实际的发表、安装或删除能力。
const props = defineProps<{type: string; rows: string[]; current?: string}>()
const emit = defineEmits<{choose: [name: string]; hint: []}>()
const def = computed(() => itemTypes.get(props.type))
const parts = computed(() => def.value?.parts ?? {})
const compact = computed(() => props.type === 'encyclopedia.categories')
const atlas = computed(() => props.type === 'encyclopedia.results')
const gallery = computed(() => ['game.mods.results','community.market.results','community.home.discussions','community.home.results','community.forum.results'].includes(props.type))
const art = [Boxes, Map, Orbit, Cable, Container, CircuitBoard, Settings2, Layers, Zap, Compass]
const examples: Record<string, string> = {
  铁矿: 'iron-ore', 铜矿: 'copper-ore', 磁铁: 'magnet', 电动机: 'electric-motor', 电磁矩阵: 'e-matrix',
  铁块: 'iron-plate', 铜块: 'copper-plate', 磁线圈: 'magnetism-wire', 蓄电器: 'accumulator', 传送带: 'belt-1',
  分拣器: 'inserter-1', 行星内物流运输站: 'logistic-station',
}
const summaries = ['快速定位常用工具', '整理和查阅本地方案', '浏览星系与航线', '查看各项生产数据', '批量整理常用物品', '检索关联的生产配方']
// 拆分控件或自定义条目时也展示示例内容。部位名称只在编辑面板中使用。
const copy: Record<string, string> = {
  级别: 'INFO', 标记: '本地', 分类: '交流', 房间锁: '公开', 新回复: '2 条新回复', 摘要: '从第一条产线开始，分享我的布局思路。',
  回答: '电磁矩阵需要磁线圈和电路板。', 版本: 'v1.0', 安装情况: '已安装', 说明: '已完成本地资源检查。',
  留言: '期待下次星际旅行！', 楼主标识: '楼主', 回复内容: '感谢分享，已经用上了。', 审核说明: '已收到反馈。', 简介: '适合起步阶段的小型生产线',
}
function example(name: string, index: number) {
  if (name === '序号') return '#' + (index + 1)
  if (name === '状态') {
    if (props.type.startsWith('community.profile.')) return '已发布'
    if (props.type === 'community.multiplayer.seats') return '已就绪'
    return '已启用'
  }
  return copy[name] ?? summaries[index % summaries.length]
}
</script>
<template>
  <!-- ~ 卡片统一按可信目录和同一份条目模板排版 -->
  <div class="sample-list" :class="{compact, atlas, gallery, ledger: def && !def.grid && !gallery}">
    <button v-for="(item, i) in rows" :key="item + i" class="sample-card" data-sample-part="card"
      :class="{chosen: item === current}" type="button" @click="emit('choose', item)">
      <span v-if="parts.cover || !def" class="cover" data-sample-part="cover">
        <img v-if="atlas && examples[item]" :src="'/blueprint/img/item_recipe/' + examples[item] + '.png'" alt="" draggable="false" />
        <component v-else :is="art[i % art.length] || Package" :size="gallery ? 36 : 19" :stroke-width="1.35" />
      </span>
      <span v-if="parts.title || !def" class="name" data-sample-part="title">{{ item }}</span>
      <span v-if="parts.meta" class="meta" data-sample-part="meta">{{ compact ? '0' + (i+1) : atlas ? '物品' : type === 'game.mods.results' ? '工具' : '12:0' + i }}</span>
      <template v-if="!compact && !atlas">
        <span v-if="parts.description" class="description" data-sample-part="description">
          {{ type === 'game.mods.results' ? summaries[i % summaries.length] : example(parts.description.name, i) }}
        </span>
        <span v-if="parts.author" class="author" data-sample-part="author">恒星计划</span>
        <span v-if="parts.badge" class="badge" data-sample-part="badge">{{ example(parts.badge.name, i) }}</span>
        <span v-if="parts.stats" class="stats" data-sample-part="stats">{{ 130 + i * 19 }}</span>
        <span v-if="parts.status" class="status" data-sample-part="status">{{ example(parts.status.name, i) }}</span>
        <span v-if="parts.action" class="action" :title="parts.action.name" data-sample-part="action" @click.stop="emit('hint')">
          <Heart v-if="type === 'community.market.results'" :size="14" /><ArrowUpRight v-else :size="14" />
        </span>
        <span v-if="parts.like" class="like" data-sample-part="like" @click.stop="emit('hint')"><Heart :size="14" /></span>
      </template>
    </button>
  </div>
</template>

<style scoped lang="scss">
.sample-list { display: grid; grid-template-columns: repeat(auto-fill,minmax(min(110px,100%),1fr)); gap: 8px; }
.sample-card {
  display: flex; position: relative; flex-wrap: wrap; align-items: center; justify-content: center; gap: 5px 8px;
  padding: 12px; min-width: 0; border-radius: 3px; background: color-mix(in srgb, var(--ds-bg-panel) 78%, transparent);
  font-size: 13px; text-align: left; color: inherit; cursor: pointer; border: 1px solid var(--ds-border-default);
  &:hover, &.chosen { color: var(--ds-brand); border-color: currentColor; }
  > * { min-width: 0; }
}
.name { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.cover, .action, .like { display: grid; place-items: center; }
.action, .like { width: 24px; height: 24px; border-radius: 3px; &:hover { background: var(--ds-hover-bg); } }
.meta, .author, .stats, .description { font-size: 11px; color: var(--ds-text-muted); }
.stats, .meta { font-family: var(--ds-font-display); }
.badge, .status { font-size: 11px; color: var(--ds-brand); }
.atlas {
  grid-template-columns: repeat(auto-fill,minmax(min(78px,100%),1fr));
  .sample-card { flex-direction: column; padding: 12px 4px; gap: 4px; }
  .cover { width: 40px; height: 40px; }
  img { width: 100%; height: 100%; pointer-events: none; object-fit: contain; }
  .name { font-size: 12px; font-weight: 400; }
}
.gallery {
  grid-template-columns: repeat(auto-fill,minmax(min(172px,100%),1fr));
  .sample-card { justify-content: flex-start; padding: 10px; gap: 5px 7px; overflow: hidden; }
  .name { flex: 1; order: -4; }
  .action { order: -3; }
  .description { width: 100%; order: -2; }
  .cover {
    order: -1; width: 100%; height: 86px; margin: 3px 0; color: var(--ds-brand);
    background: linear-gradient(120deg, color-mix(in srgb, currentColor 12%, transparent), transparent),
      radial-gradient(circle at 70% 62%, var(--ds-border-default) 1px, transparent 1px) 0 0 / 14px 14px;
    border: 1px solid var(--ds-border-subtle);
  }
  .stats { margin-left: auto; }
}
.compact {
  grid-template-columns: repeat(auto-fit,minmax(min(82px,100%),1fr)); align-items: stretch; gap: 4px; width: 100%; height: 100%; overflow: auto;
  .sample-card { padding: 4px; font-size: 12px; }
}
.ledger {
  grid-template-columns: 1fr;
  .sample-card { justify-content: flex-start; }
  .name { margin-right: auto; }
}
</style>
