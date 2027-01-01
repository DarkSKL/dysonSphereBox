<script setup lang="ts">
import {Activity, ArrowLeft, Clapperboard, Copy, Film, ListVideo, Pause, Play, RotateCcw, Search} from '@lucide/vue'
import {SEEK_STEPS, usePetPreview} from '../../composables/usePetPreview'
import {actions, stateLabels} from '../../pet/renderer/catalog'
import {actionInfo, categories, states, stories} from '../../pet/preview/program'

definePage({meta: {layout: 'main', title: '表情预览与调试', keepAlive: false, fullBleed: true, pageTransition: 'fade'}})

// =============== 预览工作区 ===============
// 说明：标题由桌面外壳显示，尺寸与倍速只作用于此页，0 代表按舞台空间自适应。
const sizes = [0, 48, 96, 180, 240].map(value => ({value, label: value ? String(value) : '自适应'}))
const rates = [.25, .5, 1, 1.5, 2].map(value => ({value, label: value + '×'}))
const {
  workspace, gallery, canvas, tiny, seek, clock, vThumbnail,
  themeChoice, theme, size, speed, paused, reduced, running,
  selection, current, companion, touring, action, name, note, now,
  query, activeCategory, filtered, selectCategory, selectFirst,
  choose, togglePlaylist, toggleCompanion, previewThumbnail,
  onSeek, replay, togglePause, follow, clearGaze, copyState,
} = usePetPreview()
</script>

<template>
  <section class="lab" aria-label="表情预览与调试">
    <div ref="workspace" class="workspace">
      <div class="inspector">
        <!-- ~ 预览工具栏 -->
        <!-- * 说明：独立明暗预览不会写回应用设置，自动陪伴也只在本页运行。 -->
        <header class="toolbar">
          <n-button text size="small" aria-label="返回游戏设置" @click="$router.push('/dysonSphere/settings')">
            <template #icon><ArrowLeft :size="15" /></template>
            游戏设置
          </n-button>
          <n-button class="companion" size="small" secondary :type="companion ? 'primary' : 'default'"
                    :aria-pressed="companion" @click="toggleCompanion">
            {{ companion ? '固定当前表情' : '自动陪伴' }}
          </n-button>
          <n-radio-group v-model:value="themeChoice" class="theme" size="small" aria-label="预览主题">
            <n-radio-button value="auto" title="跟随应用主题">跟随</n-radio-button>
            <n-radio-button value="light">日间</n-radio-button>
            <n-radio-button value="dark">夜间</n-radio-button>
          </n-radio-group>
          <div class="size-control">
            <span>尺寸</span>
            <n-select v-model:value="size" size="small" aria-label="尺寸" title="预览尺寸" :options="sizes" />
          </div>
        </header>

        <!-- ~ 主舞台 -->
        <!-- * 交互：主球和侧栏实尺同帧绘制。复制按钮只生成当前状态或短动作的调用代码。 -->
        <section id="stage" class="stage" :class="theme" :data-theme="theme" aria-labelledby="name">
          <div class="slate">
            <span class="clip"><Clapperboard :size="16" aria-hidden="true" /><span id="now">{{ now }}</span></span>
            <button type="button" class="copy" title="复制调用代码" aria-label="复制调用代码" @click="copyState">
              <code>{{ action || current }}</code><Copy :size="14" aria-hidden="true" /><span>复制调用代码</span>
            </button>
          </div>
          <div class="field">
            <div class="actor" :style="size ? {'--actor-size': size + 'px'} : undefined">
              <svg class="orbits" viewBox="0 0 1000 500" preserveAspectRatio="none" aria-hidden="true">
                  <g opacity=".14">
                    <path d="M38 516C18 329 113 111 324-14M706 514C874 417 964 235 950 48"/>
                    <path d="M51 445C56 325 110 184 211 89M803 422C887 334 934 213 936 100" stroke-width="5" stroke-dasharray="0.6 10" stroke-linecap="butt"/>
                  </g>
                  <g opacity=".36">
                    <path d="M45 397l14 1m-2-61 7 2m9-58 8 3m10-56 13 6m21-55 7 5m35-50 7 6m659 259 7 6m30-54 11 7m14-56 7 3m10-55 7 2m7-54 12 2m-5-52 6 1"/>
                    <path d="M239 84h8m-4-4v8m500 312h8m-4-4v8"/>
                  </g>
                  <g class="gold-track">
                    <path d="M-10 421Q87 365 223 323M781 177Q919 132 1010 79" opacity=".39"/>
                    <path d="M-10 430Q68 384 159 352M867 155Q948 124 1010 88" opacity=".13"/>
                    <path d="M108 359l6 13m15-21 3 8m16-16 3 8m695-201 4 10m21-19 3 8m16-16 5 12" opacity=".52"/>
                    <circle cx="111" cy="365.5" r="2.6" fill="currentColor" stroke="none"/>
                    <circle cx="848" cy="154.1" r="3.8" opacity=".82"/>
                  </g>
                  <path d="M38 257h.2M107 126h.2M157 264h.2M193 199h.2M298 57h.2M167 414h.2M279 471h.2M349 35h.2M625 21h.2M707 73h.2M835 84h.2M788 321h.2M866 214h.2M909 364h.2M970 283h.2M682 465h.2" stroke-width="1.7" opacity=".39"/>
                  <path d="M76 311h.1M204 116h.1M252 382h.1M756 111h.1M817 249h.1M935 318h.1" stroke-width="2.4" opacity=".56"/>
                </svg>
              <canvas id="orb" ref="canvas" role="img" aria-labelledby="name" aria-describedby="note"
                      @pointermove="follow" @pointerleave="clearGaze" />
            </div>
          </div>
          <figure class="proof">
            <div class="reticle"><canvas id="tiny" ref="tiny" aria-hidden="true" /></div>
            <figcaption>侧栏实尺</figcaption>
          </figure>
          <div class="caption">
            <h2 id="name">{{ name }}</h2>
            <p id="note">{{ note }}</p>
          </div>
        </section>

        <!-- ~ 播放与演出选择 -->
        <!-- * 边界：自动陪伴没有固定终点；关闭动效时保留图鉴、短动作静帧和手动定位。 -->
        <section class="controls" aria-label="演出控制">
          <div class="transport">
            <button id="replay" type="button" class="icon-button" aria-label="重播" title="重播"
                    :disabled="reduced" @click="replay"><RotateCcw :size="19" /></button>
            <button id="play" type="button" class="icon-button play" :data-playing="running" :disabled="reduced"
                    :aria-label="paused ? '继续' : '暂停'" :title="paused ? '继续' : '暂停'" @click="togglePause">
              <Pause v-if="running" :size="16" fill="currentColor" />
              <Play v-else :size="16" fill="currentColor" />
            </button>
            <input id="seek" ref="seek" class="seek" type="range" min="0" :max="SEEK_STEPS" value="0"
                   aria-label="播放进度" aria-describedby="clock" :disabled="companion" @input="onSeek">
            <span id="clock" ref="clock" class="clock" />
            <n-select id="speed" v-model:value="speed" class="speed" size="small" aria-label="倍速"
                      :options="rates" :disabled="reduced" />
          </div>
          <p v-if="reduced" class="static-hint" role="status">页面或系统已关闭动画，仅显示静态表情。</p>
          <div class="group">
            <span class="group-label"><Film :size="16" aria-hidden="true" />连续演出</span>
            <div id="stories" class="stories" role="group" aria-label="连续演出">
              <button v-for="story in stories" :key="story.title" type="button"
                      :aria-pressed="selection.kind === 'story' && selection.story === story"
                      @click="choose({kind: 'story', story})">{{ story.title }}</button>
            </div>
          </div>
          <div class="group">
            <span class="group-label"><Activity :size="16" aria-hidden="true" />短动作</span>
            <div id="actions" class="actions" role="group" aria-label="短动作">
              <button v-for="id in actions" :key="id" type="button" :title="id" :aria-pressed="action === id"
                      @click="choose({kind: 'action', action: id})">{{ actionInfo[id].name }}</button>
            </div>
          </div>
        </section>
      </div>

      <!-- ~ 表情图鉴 -->
      <!-- * 交互：搜索匹配中文和标识，回车选取首项。连播只包含当前可见的结果。 -->
      <section class="library" aria-label="表情库">
        <header class="library-head">
          <h2>表情库</h2>
          <span id="count" class="count">{{ filtered.length }} / {{ states.length }}</span>
          <button id="playlist" class="playlist" type="button" :aria-pressed="touring" :disabled="!filtered.length"
                  :title="touring ? '只播放当前表情' : '依次播放筛选出的表情'" @click="togglePlaylist">
            <ListVideo :size="17" aria-hidden="true" /><span>{{ touring ? '单播' : '连播' }}</span>
          </button>
          <n-input v-model:value="query" class="search" size="small" clearable placeholder="搜索表情"
                   :input-props="{id: 'find', autocomplete: 'off', spellcheck: false, 'aria-label': '搜索表情或英文标识'}"
                   title="搜索表情或英文标识" @keydown.enter="selectFirst">
            <template #prefix><Search :size="15" aria-hidden="true" /></template>
          </n-input>
        </header>
        <div id="tabs" class="tabs" role="group" aria-label="表情分类">
          <button v-for="label in categories" :key="label" type="button" :aria-pressed="activeCategory === label"
                  @click="selectCategory(label)">{{ label }}</button>
        </div>
        <div id="gallery" ref="gallery" class="gallery" role="group" aria-label="表情图鉴">
          <button v-for="id in filtered" :key="id" type="button" :aria-pressed="!action && current === id"
                  :title="stateLabels[id] + '（' + id + '）'" @click="choose({kind: 'single', state: id})"
                  @mouseenter="previewThumbnail(id)" @mouseleave="previewThumbnail()"
                  @focus="previewThumbnail(id)" @blur="previewThumbnail()">
            <canvas v-thumbnail="id" :data-state="id" aria-hidden="true" />
            <span>{{ stateLabels[id] }}</span>
          </button>
        </div>
        <n-empty v-if="!filtered.length" id="empty" class="empty" description="没有匹配的表情" />
      </section>
    </div>
  </section>
</template>

<style scoped lang="scss" src="../../pet/preview/pet-preview.scss"></style>
