<script setup lang="ts">
import {computed, ref} from 'vue'
import {useDialog} from 'naive-ui'
import {File, FilePenLine, Trash2, X} from '@lucide/vue'
import {dateOf, type Summary} from '../services/theme/theme-repository'
import {useStudio} from './store'

// 草稿恢复和删除都由当前账号确认。正式作品仅在盒子里管理。
const {session} = useStudio()
const tab = ref<'works' | 'drafts'>('works')
const dialog = useDialog()
const files = computed(() => session.library?.[tab.value] ?? [])
const saved = computed(() => session.library?.works.some(w => w.id === session.recover?.id))
function discard(work: Summary) {
  dialog.warning({title: '删除这份草稿？', content: '「' + work.name + '」的未保存修改将被移除，已保存的版本会保留。',
    positiveText: '删除草稿', negativeText: '取消', onPositiveClick: () => session.discard(work.id)})
}
</script>
<template>
  <!-- ~ 切换前先完成本地暂存 -->
  <n-modal v-model:show="session.browsing">
    <div role="dialog" aria-label="打开作品" class="studio-dialog studio-stack">
      <header class="studio-row"><h3>打开作品</h3><span class="studio-grow" />
        <button class="studio-ico" aria-label="关闭" @click="session.browsing = false"><X :size="17" /></button>
      </header>
      <div class="studio-tabs">
        <button :class="{active: tab === 'works'}" @click="tab = 'works'">已保存 {{ session.library?.works.length }}</button>
        <button :class="{active: tab === 'drafts'}" @click="tab = 'drafts'">本地草稿 {{ session.library?.drafts.length }}</button>
      </div>
      <div class="studio-scroll browser-list">
        <div v-if="!files.length" class="studio-empty">{{ tab === 'works' ? '还没有保存过的主题' : '没有未完成的草稿' }}</div>
        <div v-for="work in files" :key="work.id" class="studio-row browser-item">
          <component :is="tab === 'works' ? File : FilePenLine" :size="19" />
          <div class="studio-grow studio-truncate">{{ work.name }}<div class="studio-muted">{{ dateOf(work.updated) }}</div></div>
          <button class="studio-btn line" @click="session.open(work.id, tab === 'drafts' ? true : undefined)">
            {{ tab === 'works' ? '打开' : '恢复草稿' }}
          </button>
          <button v-if="tab === 'drafts'" class="studio-ico danger" aria-label="删除草稿" @click="discard(work)"><Trash2 :size="15" /></button>
        </div>
      </div>
    </div>
  </n-modal>
  <n-modal v-if="session.recover" :show="true" :mask-closable="false" @update:show="session.recover = undefined">
    <div role="dialog" aria-label="恢复编辑现场" class="studio-dialog studio-stack">
      <h3>是否继续上次的编辑？</h3>
      <p>「{{ session.recover.name }}」有一份 {{ dateOf(session.recover.updated) }} 暂存的草稿。稍后也能在“打开”里找到它。</p>
      <div class="studio-row">
        <span class="studio-grow" />
        <button class="studio-btn" @click="session.recover = undefined">稍后再说</button>
        <button v-if="saved" class="studio-btn line" @click="session.open(session.recover.id, false)">打开已保存版本</button>
        <button class="studio-btn primary" @click="session.open(session.recover.id, true)">恢复草稿</button>
      </div>
    </div>
  </n-modal>
</template>
<style scoped>
.browser-list { max-height: 55vh; min-height: 200px; }
.browser-item { padding: 12px 8px; gap: 12px; border-bottom: 1px solid var(--studio-faint); }
</style>
