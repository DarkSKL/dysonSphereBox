<script setup lang="ts">
import {Copy, ExternalLink} from '@lucide/vue'
import {useMessage} from 'naive-ui'
import {onMounted} from 'vue'
import {BrowserOpenURL, ClipboardSetText} from '../../../wailsjs/runtime/runtime'
import AboutCreditsBands from '../../components/system/about/credits-bands.vue'
import AboutCrewRoster from '../../components/system/about/crew-roster.vue'
import AboutVoyageLog from '../../components/system/about/voyage-log.vue'
import {useAppVersion} from '../../composables/useAppVersion'
import {usePageAnimations} from '../../composables/usePageAnimations'
import {useThemeMode} from '../../composables/useThemeMode'
import {ABOUT_CONTACTS, ABOUT_DISCLAIMER, ABOUT_PROJECT_LINKS} from '../../data/about-dossier'
import type {AboutContactItem} from '../../types/about'

definePage({ meta: { layout: 'main', title: '关于我们' } })

// =============== 版本与偏好状态 ===============
// 说明：读取构建版本、主题模式与页面动画偏好；本页不主动触发远端更新检查。
const message = useMessage()
const {appVersion, loadAppVersion} = useAppVersion()
const {pageAnimationsEnabled} = usePageAnimations()
const {isDarkMode} = useThemeMode()

onMounted(() => {
  void loadAppVersion()
})

// =============== 外链与剪贴板交互 ===============
// 说明：公开项目与致谢外链交给系统浏览器打开；微信号与 QQ 群号一键复制到剪贴板。
// 边界：复制失败时仅弹出错误提示，不影响页面其余区域浏览。
const openUrl = (url: string): void => {
  BrowserOpenURL(url)
}

const copyContact = async (contact: AboutContactItem): Promise<void> => {
  try {
    await ClipboardSetText(contact.value)
    message.success(`已复制${contact.label}`)
  } catch {
    message.error('复制失败，请手动记录')
  }
}
</script>

<template>
  <!-- ~ 关于我们工程档案页 -->
  <!-- * 说明：承接主壳顶栏「DSBOX / 关于我们」，按「乘员名册 → 致谢频段 → 航迹记录 → 通讯与免责」顺序排布 -->
  <!-- * 交互：资质徽章与航迹节点支持点击/键盘切换详情；外链由系统浏览器打开；联系方式支持一键复制 -->
  <!-- * 依赖：依赖 useAppVersion、usePageAnimations、useThemeMode 与 Wails 运行时桥接 -->
  <!-- * 边界：不主动触发更新检查；日夜色彩完全继承全局 --ds-* 语义变量，所有样式严格收敛在 scoped 作用域内 -->
  <section class="about-page" :class="{ 'is-dark': isDarkMode }" aria-label="关于我们">
    <AboutCrewRoster :animations-enabled="pageAnimationsEnabled" />

    <AboutCreditsBands class="about-block" @open-url="openUrl" />

    <AboutVoyageLog class="about-block" />

    <!-- ~ 通讯、仓库与免责声明 -->
    <!-- * 说明：底部集中承载项目主页/反馈外链、微信与 QQ 群一键复制、当前版本号及免责声明 -->
    <!-- * 交互：点击外链唤起系统浏览器；点击联系方式立即写入系统剪贴板并给出轻提示 -->
    <!-- * 依赖：依赖 ABOUT_PROJECT_LINKS、ABOUT_CONTACTS、ABOUT_DISCLAIMER 与 appVersion -->
    <!-- * 边界：窄窗口下按钮自动折行，免责声明完整展示不截断 -->
    <footer class="about-comms" aria-label="项目链接、联系方式与免责声明">
      <div class="about-comms-bar">
        <div class="about-comms-actions">
          <n-button
            v-for="link in ABOUT_PROJECT_LINKS"
            :key="link.url"
            size="small"
            @click="openUrl(link.url)"
          >
            <template #icon>
              <ExternalLink :size="13" :stroke-width="1.8" />
            </template>
            {{ link.label }}
          </n-button>
          <n-button
            v-for="contact in ABOUT_CONTACTS"
            :key="contact.label"
            size="small"
            :aria-label="`复制${contact.label} ${contact.value}`"
            @click="copyContact(contact)"
          >
            <template #icon>
              <Copy :size="13" :stroke-width="1.8" />
            </template>
            {{ contact.label }} <span class="about-contact-val type-mono">{{ contact.value }}</span>
          </n-button>
        </div>
        <span class="about-version type-mono">{{ appVersion }}</span>
      </div>
      <p class="about-disclaimer">{{ ABOUT_DISCLAIMER }}</p>
    </footer>
  </section>
</template>

<style scoped lang="scss">
// 内容区宽于 --ds-page-max-width 时水平居中，与全局设置页保持相同的页面边界。
// 衍生局部变量全部通过 color-mix 基于 --ds-* 全局语义色实时混色，自动兼容日夜主题。
.about-page {
  --about-panel-bg: color-mix(in srgb, var(--ds-bg-panel) 66%, transparent);
  --about-ink-soft: color-mix(in srgb, var(--ds-brand) 6.5%, transparent);
  --about-ink-faint: color-mix(in srgb, var(--ds-brand) 20%, transparent);
  --about-gold-soft: color-mix(in srgb, var(--ds-featured-accent) 9.5%, transparent);

  width: 100%;
  max-width: var(--ds-page-max-width);
  margin-inline: auto;
  padding: var(--ds-page-padding-top) var(--ds-page-padding-x) var(--ds-page-padding-bottom);
}

.about-page.is-dark {
  --about-panel-bg: color-mix(in srgb, var(--ds-bg-panel) 54%, transparent);
}

.about-block {
  margin-top: 34px;
}

.about-comms {
  margin-top: 28px;
  padding-top: 16px;
  border-top: 1px solid var(--ds-border-subtle);
}

.about-comms-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
}

.about-comms-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.about-contact-val {
  margin-left: 4px;
}

.about-version {
  color: var(--ds-text-muted);
  font-size: 11.5px;
}

.about-disclaimer {
  margin: 12px 0 0;
  color: var(--ds-text-muted);
  font-size: 11.5px;
  line-height: 1.7;
}
</style>
