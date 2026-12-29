<script setup lang="ts">
import {computed, ref} from 'vue'
import {CircleAlert, Trash2, X} from '@lucide/vue'
import type {WorkPrompt} from '../../composables/theme/useThemeSelection'
import {dateOf} from '../../services/theme/theme-repository'
import type {createThumbnailLoader} from '../../services/theme/thumbnail'
import ThemeThumbnail from './ThemeThumbnail.vue'

// =============== 作品操作确认 ===============
// 弹窗保存打开时的名称、版本和当前使用状态。删除必须显式确认，不让 Enter 在打开时直接提交。
const props = defineProps<{prompt: WorkPrompt; session: string; busy: boolean; error: string; online: boolean;
  load: ReturnType<typeof createThumbnailLoader>}>()
const emit = defineEmits<{cancel: []; confirm: [value: string]}>()
const labels = {create:'新建主题', copy:'复制主题', rename:'重命名', background:'更换背景', delete:'删除主题'}
const deleting = computed(() => props.prompt.kind === 'delete')
const current = computed(() => props.prompt.kind === 'delete' && props.prompt.entries.some(entry => entry.current))
const heading = computed(() => props.prompt.kind === 'delete' ?
  (props.prompt.entries.length === 1 ? '删除这套主题？' : '删除选中的 ' + props.prompt.entries.length + ' 套主题？')
  : labels[props.prompt.kind])
const name = props.prompt.kind === 'delete' ? '' : props.prompt.work?.name ?? ''
const value = ref(props.prompt.kind === 'background' ? props.prompt.initial :
  props.prompt.kind === 'copy' ? name.slice(0,54) + ' 副本' : name)
const disabled = computed(() => !props.online || props.busy ||
  (props.prompt.kind !== 'background' && !deleting.value && !value.value.trim()) || (deleting.value && !!props.error))
function submit() {
  if (!disabled.value) emit('confirm',value.value.trim())
}
</script>

<template>
  <!-- ~ 确认框在窗口中央保持可见。长清单只滚动列表，保留取消和确认按钮。 -->
  <n-modal :show="true" preset="card" :bordered="false" :closable="false" :content-style="{padding:0}" :aria-label="heading"
    style="width:max-content;background:transparent;box-shadow:none" :mask-closable="!busy" :close-on-esc="!busy"
    @update:show="v => !v && emit('cancel')">
    <div class="work-dialog">
      <header>
        <Trash2 v-if="deleting" :size="18" class="danger" />
        <h3>{{ heading }}</h3>
        <button type="button" aria-label="关闭操作窗口" :disabled="busy" @click="emit('cancel')"><X :size="17" /></button>
      </header>
      <template v-if="prompt.kind === 'delete'">
        <div class="deletions" role="list" aria-label="将删除的主题">
          <div v-for="entry of prompt.entries" :key="entry.work.id" class="deletion" role="listitem">
            <ThemeThumbnail :session="session" :item="entry.work" :load="load" />
            <div>
              <strong>{{ entry.work.name }}</strong>
              <small>第 {{ entry.work.revision }} 版 · {{ dateOf(entry.work.updated) }} 更新{{ entry.draftUpdated ? ' · 有草稿' : '' }}</small>
            </div>
            <span v-if="entry.current" class="current">使用中</span>
          </div>
        </div>
        <p>主题、草稿和历史版本将一并删除，无法撤销。原始文件会保留。</p>
        <p v-if="current" class="warning"><CircleAlert :size="15" />包含正在使用的主题，删除后将恢复官方界面。</p>
      </template>
      <template v-else-if="prompt.kind === 'background'">
        <strong>{{ prompt.work.name }}</strong>
        <p v-if="prompt.warning">{{ prompt.warning }}</p>
        <n-select v-model:value="value" aria-label="背景范围" :options="prompt.choices" :disabled="busy" />
      </template>
      <template v-else>
        <n-input v-model:value="value" :maxlength="60" placeholder="主题名称" aria-label="主题名称"
          autofocus clearable :disabled="busy" @keydown.enter.stop="!$event.isComposing && submit()" />
      </template>
      <p v-if="error || !online" class="danger" role="alert">{{ error || '已离线，请联网后再试。' }}</p>
      <footer>
        <n-button size="small" :disabled="busy" @click="emit('cancel')">{{ deleting && error ? '返回列表' : '取消' }}</n-button>
        <n-button v-if="!deleting || !error" :type="deleting ? 'error' : 'primary'" size="small"
          :disabled="disabled" :loading="busy" @click="submit">
          {{ deleting ? '确认删除' : prompt.kind === 'background' ? '选择图片或视频' : '确定' }}
        </n-button>
      </footer>
    </div>
  </n-modal>
</template>

<style scoped lang="scss">
.work-dialog {
  display: flex; flex-direction: column; gap: 14px; width: min(438px, 90vw); max-height: 88vh; padding: 20px;
  border: 1px solid var(--ds-border-default); border-radius: 6px; background: var(--ds-bg-panel-elevated);
  color: var(--ds-text-primary); font-size: 13px; box-sizing: border-box; box-shadow: 0 12px 48px #0003; overflow: auto;
  header, footer, .warning, .deletion { display: flex; align-items: center; gap: 10px; }
  h3 { flex: 1; font-size: 16px; font-weight: 600; margin: 0; }
  header button { display: grid; place-items: center; width: 26px; height: 26px; color: inherit; cursor: pointer; border-radius: 3px; }
  header button:hover { background: var(--ds-hover-bg); }
  strong { display: block; font-size: 14px; font-weight: 600; overflow-wrap: anywhere; }
  p { line-height: 1.65; margin: 0; color: var(--ds-text-secondary); overflow-wrap: anywhere; }
  .deletions { min-height: 66px; max-height: 34vh; overflow: auto; border-block: 1px solid var(--ds-border-subtle); }
  .deletion { padding: 8px 0; > div { min-width: 0; flex: 1; } }
  .deletion + .deletion { border-top: 1px solid var(--ds-border-subtle); }
  .current { font-size: 12px; color: var(--ds-brand); }
  small { color: var(--ds-text-muted); font-size: 12px; }
  .warning { color: var(--ds-warning); svg { flex: none; } }
  .danger { color: var(--ds-error); }
  footer { justify-content: flex-end; padding-top: 2px; }
}
@media (max-height: 460px) {
  .work-dialog { padding: 12px 16px; gap: 8px; max-height: 94vh; }
}
</style>
