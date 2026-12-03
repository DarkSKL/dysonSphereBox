<script setup lang="ts">
import {ExternalLink} from '@lucide/vue'
import {ABOUT_CREDIT_GROUPS} from '../../../data/about-dossier'
import AboutSectionHead from './section-head.vue'

// =============== 致谢频段 ===============
// 说明：按「核心共创 / 生态基石 / 模组作者」分层列出致谢条目，保留频道编号与信号强度指示。
// 交互：携带公开主页地址的条目渲染为语义按钮，点击后抛出 openUrl 由父页唤起系统浏览器。
const emit = defineEmits<{
  openUrl: [url: string]
}>()

const signalHeights = [4, 7, 10, 12] as const
</script>

<template>
  <!-- ~ 致谢频段分区 -->
  <!-- * 说明：展示核心共创、生态基石与社区模组作者三组频段致谢 -->
  <!-- * 交互：有外链的频段行支持点击与键盘回车打开公开项目主页 -->
  <!-- * 依赖：依赖 ABOUT_CREDIT_GROUPS 静态配置与 ExternalLink 图标 -->
  <!-- * 边界：窄窗口下隐藏频道号与右栏角色，避免长模组作者列表被过度挤压 -->
  <section class="about-section" aria-labelledby="about-credits-title">
    <AboutSectionHead
      id="about-credits-title"
      title="致谢频段"
      meta="有公开主页的条目可直接打开"
    />

    <div class="bands">
      <div
        v-for="group in ABOUT_CREDIT_GROUPS"
        :key="group.key"
        class="band-group"
        :class="{ 'is-highlight': group.highlight }"
      >
        <div class="band-label">
          <strong>{{ group.title }}</strong>
          <span>{{ group.subtitle }}</span>
        </div>

        <div class="band-rows">
          <template v-for="entry in group.entries" :key="entry.channel">
            <button
              v-if="entry.url"
              type="button"
              class="band-row is-link"
              :aria-label="`打开 ${entry.name} 主页`"
              @click="emit('openUrl', entry.url)"
            >
              <span class="band-code type-mono">{{ entry.channel }}</span>
              <span class="band-name">
                {{ entry.name }}<small v-if="entry.tag">{{ entry.tag }}</small>
              </span>
              <span class="band-role">{{ entry.role }}</span>
              <span class="band-signal" aria-hidden="true">
                <i
                  v-for="(height, idx) in signalHeights"
                  :key="idx"
                  :class="{ 'is-on': idx < entry.signal }"
                  :style="{ height: `${height}px` }"
                />
              </span>
              <span class="band-go" aria-hidden="true">
                <ExternalLink :size="13" :stroke-width="1.8" />
              </span>
            </button>

            <div v-else class="band-row">
              <span class="band-code type-mono">{{ entry.channel }}</span>
              <span class="band-name">
                {{ entry.name }}<small v-if="entry.tag">{{ entry.tag }}</small>
              </span>
              <span class="band-role">{{ entry.role }}</span>
              <span class="band-signal" aria-hidden="true">
                <i
                  v-for="(height, idx) in signalHeights"
                  :key="idx"
                  :class="{ 'is-on': idx < entry.signal }"
                  :style="{ height: `${height}px` }"
                />
              </span>
              <span class="band-go" aria-hidden="true" />
            </div>
          </template>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped lang="scss">
.bands {
  border-top: 1px solid var(--ds-border-default);
}

.band-group {
  display: grid;
  grid-template-columns: 118px minmax(0, 1fr);
  border-bottom: 1px solid var(--ds-border-subtle);
}

.band-label {
  padding: 12px 10px 12px 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.45;

  strong {
    display: block;
    margin-bottom: 2px;
    color: var(--ds-text-primary);
    font-size: 12.5px;
  }
}

.band-group.is-highlight .band-label strong {
  color: var(--ds-featured-accent);
}

.band-rows {
  border-left: 1px solid var(--ds-border-subtle);
}

.band-row {
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr) 144px 30px 22px;
  gap: 12px;
  align-items: center;
  width: 100%;
  padding: 10px 10px 10px 14px;
  border: 0;
  border-bottom: 1px dashed var(--ds-border-subtle);
  background: transparent;
  color: inherit;
  font-family: inherit;
  font-size: 12.5px;
  text-align: left;
  transition: background-color 140ms ease;

  &:last-child {
    border-bottom: 0;
  }

  &:hover {
    background: var(--about-ink-soft);
  }

  &.is-link {
    cursor: pointer;

    &:hover .band-go {
      color: var(--ds-brand);
      transform: translate(1px, -1px);
    }
  }
}

.band-code {
  color: var(--ds-text-muted);
  font-size: 10.5px;
}

.band-name {
  color: var(--ds-text-primary);
  font-weight: 600;
  line-height: 1.55;
  overflow-wrap: anywhere;

  small {
    margin-left: 6px;
    color: var(--ds-text-muted);
    font-size: 11px;
    font-weight: 400;
  }
}

.band-role {
  color: var(--ds-text-secondary);
  font-size: 11.5px;
}

.band-signal {
  display: flex;
  align-items: flex-end;
  gap: 2px;
  height: 12px;

  i {
    width: 3px;
    background: var(--about-ink-faint);

    &.is-on {
      background: var(--ds-brand);
    }
  }
}

.band-group.is-highlight .band-signal i.is-on {
  background: var(--ds-featured-accent);
}

.band-go {
  display: inline-flex;
  justify-content: flex-end;
  color: var(--ds-text-muted);
  transition: color 140ms ease, transform 140ms ease;
}

@media (max-width: 720px) {
  .band-group {
    grid-template-columns: minmax(0, 1fr);
  }

  .band-label {
    padding: 10px 0 4px;
  }

  .band-rows {
    border-left: 0;
  }

  .band-row {
    grid-template-columns: minmax(0, 1fr) 30px 22px;
    padding-left: 0;
  }

  .band-code,
  .band-role {
    display: none;
  }
}
</style>
