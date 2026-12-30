<script setup lang="ts">
import {useBuilder} from '../../../composables/dysonSphere/useBlueprintBuilder'
import {collisionVersion} from '../../../packages/blueprint-builder/catalog'
import {displayOptions} from '../../../packages/blueprint-builder/display'
import PanelFrame from './panel-frame.vue'
import SettingRange from './setting-range.vue'

// =============== 操作指南与本机偏好 ===============
const {ui, open, options} = useBuilder()
const switches = [
  ['night', '夜间施工照明'],
  ['grid', '显示建造网格'],
  ['power', '显示供电范围'],
  ['materials', '配方与过滤标记 [H]'],
  ['tips', '显示按键提示'],
  ['inverse', '反向俯仰'],
  ['stock', '按实录备料试算'],
  ['stats', '显示渲染统计'],
  ['uiAnimations', '界面动画'],
] as const
const keys = [
  ['右键拖动 / WASD', '沿星球表面平移，可越过两极'],
  ['中键 / Alt 拖动', '旋转视角和调整俯仰'],
  ['滚轮', '以光标位置为中心缩放'],
  ['右键 / Esc', '逐层取消选点、工具和面板'],
  ['1–9 → F1–F10', '选择建筑分类和具体建筑'],
  ['单击 / 按住拖动', '单体放置或连续建造，传送带和分拣器也支持两次点击'],
  ['分拣器 A → B', '金色为瞄准，青色框锁定首端，绿色圆点提示可接落点，红叉表示冲突'],
  ['分拣器 F4–F7', '物流分类内切换型号保留起点，接驳失败可直接重选终点'],
  ['重叠端口 ↑ ↓', '双层分流器正俯视时切换铺带高度，按提示中的层级与端口编号选择'],
  ['R / Shift + R', '旋转、切换带路顺序或反转分拣方向'],
  ['Tab', '切换分流器外形、前后段爬坡、分拣器过滤或配方'],
  ['↑ ↓ / ← → / Num 0', '传送带升降、倾斜、复位'],
  ['Shift / Ctrl', '放置时取消网格、带口吸附 / 忽略已有建筑取地面'],
  ['X / U', '拆除 / 升降级，F1 单点、F2 范围、Shift 连锁'],
  ['+ / −', '调整连建间距或操作范围'],
  ['Q / Shift + 点击', '复制建筑及设置，Tab 切换是否带分拣器'],
  [', / .', '复制 / 粘贴建筑设置'],
  ['V / Ctrl 拖动', '框选，Shift 追加'],
  ['Ctrl + C / V / X', '复制选区 / 粘贴 / 移动'],
  ['Ctrl + Z / Y', '撤销 / 重做，macOS 也可用 ⌘'],
  ['Ctrl + S / O', '保存版本 / 打开蓝图管理'],
  ['M / F / N / J', '全球视角 / 聚焦 / 正北俯视 / 经纬度定位与放置'],
  ['/', '隐藏 / 显示按键提示'],
  ['H', '显示配方产物、带标记和分拣过滤物品'],
  ['G / P / E / T', '网格 / 供电范围 / 物品清单 / 生产统计'],
]
</script>

<template>
  <!-- ~ 偏好与帮助 -->
  <!-- * 交互：设置立即作用于当前相机或渲染器，重新打开时从本机恢复 -->
  <PanelFrame :title="ui.panel === 'help' ? '建造指南' : '建造偏好'" :width="626" :height="758" center>
    <div class="bp-tabs">
      <button :class="{on: ui.panel === 'options'}" @click="open('options')">操作与画面</button>
      <button :class="{on: ui.panel === 'help'}" @click="open('help')">快捷键</button>
    </div>
    <template v-if="ui.panel === 'options'">
      <!-- ~ 建筑显示 -->
      <!-- * 说明：三个全局选项控制本机渲染，独立于配方、产能、碰撞校验和单体保存的选项 -->
      <div class="bp-title">建筑显示</div>
      <div class="visuals">
        <label v-for="{key, label, text} in displayOptions" :key="key" :class="{on: options[key]}">
          <input v-model="options[key]" :aria-label="label" type="checkbox" />
          <b>{{ label }}</b>
          <span>{{ text }}</span>
        </label>
      </div>
      <div class="bp-caption">选中建筑可单独设置。关闭全局开关会暂停对应效果，保留每个建筑的偏好。</div>
      <!-- ~ 星球显示 -->
      <!-- * 说明：海陆和云层仅提供方位参照，关闭地貌后保留云层偏好。 -->
      <div class="bp-title">
        全球视角
        <kbd>M</kbd>
      </div>
      <div class="switches planet">
        <label>
          <input v-model="options.landscape" type="checkbox" />
          显示远景地貌
        </label>
        <label :class="{muted: !options.landscape}">
          <input v-model="options.clouds" type="checkbox" :disabled="!options.landscape" />
          显示云层与云影
        </label>
      </div>
      <div class="bp-caption">地貌由编辑器生成，仅供定位。关闭地貌可切回白模。两种视图的落点与碰撞规则相同。</div>
      <div class="bp-title">相机灵敏度</div>
      <SettingRange
        label="平移"
        :min="0.2"
        :max="3"
        :step="0.1"
        :value="options.pan"
        unit=" ×"
        @change="options.pan = $event"
      />
      <SettingRange
        label="旋转"
        :min="0.2"
        :max="3"
        :step="0.1"
        :value="options.orbit"
        unit=" ×"
        @change="options.orbit = $event"
      />
      <SettingRange
        label="缩放"
        :min="0.2"
        :max="3"
        :step="0.1"
        :value="options.zoom"
        unit=" ×"
        @change="options.zoom = $event"
      />
      <div class="bp-title">画面质量</div>
      <div class="bp-line">
        <button
          v-for="(title, key) in {auto: '自适应', high: '高质量', fast: '优先流畅'}"
          :key="key"
          class="bp-button"
          :class="{on: options.quality === key}"
          @click="options.quality = key"
        >
          {{ title }}
        </button>
      </div>
      <div class="bp-caption">自适应会按移动帧耗时调整渲染分辨率。流畅模式减少几何细节并关闭动态阴影。</div>
      <div class="switches">
        <label v-for="[key, title] in switches" :key="key">
          <input v-model="options[key]" type="checkbox" />
          {{ title }}
        </label>
      </div>
      <div class="bp-caption">
        备料试算按实录组数和图鉴的每组容量估算余量，用完仍能建造。关闭后角标显示图内已放置数量。
      </div>
      <div class="bp-caption">原型碰撞资料 {{ collisionVersion }}　原版球面 · 1000 × 500 赤道格</div>
    </template>
    <template v-else>
      <div v-for="[key, action] in keys" :key="key" class="keymap">
        <kbd>{{ key }}</kbd>
        {{ action }}
      </div>
      <p class="bp-caption">所有建造均为独立蓝图编辑，不访问当前游戏存档。实际地形、资源和科技请在落地时核实。</p>
    </template>
  </PanelFrame>
</template>

<style scoped lang="scss">
.visuals {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 6px;
  label {
    display: grid;
    grid-template-columns: 16px 1fr;
    padding: 9px 11px;
    gap: 5px;
    align-items: center;
    background: linear-gradient(155deg, rgb(12 30 50 / 0.8), rgb(7 19 34 / 0.86));
    border: 1px solid rgb(112 190 226 / 0.22);
    border-top: 2px solid rgb(104 156 188 / 0.48);
    clip-path: polygon(6px 0, 100% 0, 100% calc(100% - 6px), calc(100% - 6px) 100%, 0 100%, 0 6px);
    color: #c0d6e6;
    cursor: pointer;
    span {
      grid-column: 1/-1;
      color: #9cb9cf;
      font-size: 11px;
      line-height: 1.5;
    }
    &.on {
      color: #d6fbff;
      background: linear-gradient(155deg, rgb(20 76 108 / 0.72), rgb(10 42 66 / 0.84));
      border-color: rgb(116 224 255 / 0.56);
      border-top-color: #82f0ff;
    }
  }
}
.switches {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 5px;
  margin: 12px 0;
  &.planet {
    margin: 0 0 6px;
  }
  .muted {
    opacity: 0.55;
    cursor: default;
  }
  label {
    display: flex;
    gap: 8px;
    padding: 8px 12px;
    background: linear-gradient(96deg, rgb(10 28 46 / 0.76), rgb(7 19 34 / 0.68));
    border: 1px solid rgb(112 190 226 / 0.2);
    cursor: pointer;
    &:hover {
      border-color: rgb(126 218 248 / 0.45);
    }
  }
}
.keymap {
  display: grid;
  grid-template-columns: 174px 1fr;
  align-items: center;
  padding: 6px 10px;
  background: linear-gradient(96deg, rgb(10 28 46 / 0.76), rgb(7 19 34 / 0.66));
  border-left: 2px solid rgb(104 214 248 / 0.42);
  margin-bottom: 3px;
  font-size: 12px;
  kbd {
    color: #9ef2ff;
    font: 650 12px var(--ds-font-display);
  }
}
</style>
