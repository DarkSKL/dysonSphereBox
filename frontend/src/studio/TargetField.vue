<script setup lang="ts">
import {computed} from 'vue'
import {catalog, actionLabels} from '../services/theme/catalog'
import type {Action, Target} from '../services/theme/types'
import {useStudio} from './store'

// 只列出已登记动作和可选页面，不提供自定义逻辑或外链输入。
const props = defineProps<{target: Target; required?: boolean}>()
const {model} = useStudio()
const value = computed(() => props.target.action ? 'a/' + props.target.action : props.target.route
  ? 'r/' + props.target.route : props.target.page ? 'p/' + props.target.page : '')
function choose(e: Event) {
  const to = props.target
  const [kind, key] = (e.target as HTMLSelectElement).value.split('/')
  delete to.page
  delete to.route
  delete to.action
  delete to.slug
  if (kind === 'a') to.action = key as Action
  if (kind === 'p') to.page = key
  if (kind === 'r') to.route = key
}
</script>
<template>
  <!-- ~ 自建页面、官方页面和预设动作三选一 -->
  <label class="studio-field">
    <span>点击操作</span>
    <select class="studio-input" :value="value" aria-label="点击操作" @change="choose">
      <option v-if="!required" value="">无操作</option>
      <optgroup label="自建页面">
        <option v-for="page in model.doc.pages" :key="page.id" :value="'p/' + page.id">{{ page.title }}</option>
      </optgroup>
      <optgroup label="快捷操作">
        <option v-for="(name,action) in actionLabels" :key="action" :value="'a/' + action">{{ name }}</option>
      </optgroup>
      <optgroup label="官方页面">
        <option v-for="module in catalog" :key="module.id" :value="'r/' + module.id">{{ module.label }}</option>
      </optgroup>
    </select>
  </label>
  <label v-if="target.route === 'community.activity'" class="studio-field">
    <span>活动标识</span>
    <input class="studio-input" maxlength="64" placeholder="co-creator" :value="target.slug"
      @input="target.slug = ($event.target as HTMLInputElement).value.trim() || undefined" />
  </label>
</template>
