// =============== 引导教程目标选择器表 ===============
// 说明：集中声明应用框架与业务页面引导使用的 data-tour 属性选择器，避免分散硬编码导致 UI 重构时漏改。
// 边界：只保存稳定选择器常量，不执行 DOM 查询。
export const TOUR_SELECTORS = {
  mainBrand: '[data-tour="main-brand"]',
  mainNav: '[data-tour="main-nav"]',
  mainHeaderTitle: '[data-tour="main-header-title"]',
  mainThemeToggle: '[data-tour="main-theme-toggle"]',
  mainTutorialLauncher: '[data-tour="main-tutorial-launcher"]',
  mainWindowControls: '[data-tour="main-window-controls"]',

  // 社区创作台 · 顶栏与总览
  studioTabbar: '[data-tour="studio-tabbar"]',
  studioNewTab: '[data-tour="studio-new-tab"]',
  studioTabbarActions: '[data-tour="studio-tabbar-actions"]',
  studioHeroSummary: '[data-tour="studio-hero-summary"]',
  studioHeroChart: '[data-tour="studio-hero-chart"]',
  studioLedgerHead: '[data-tour="studio-ledger-head"]',
  studioLedgerBody: '[data-tour="studio-ledger-body"]',
  studioLedgerFirstWork: '[data-tour="studio-ledger-first-work"]',

  // 社区创作台 · 论坛帖子编辑器
  studioPostCanvas: '[data-tour="studio-post-canvas"]',
  studioPostOutline: '[data-tour="studio-post-outline"]',
  studioPostInspector: '[data-tour="studio-post-inspector"]',
  studioPostCheckFooter: '[data-tour="studio-post-check-footer"]',
  studioPostStatusbar: '[data-tour="studio-post-statusbar"]',

  // 社区创作台 · 编辑器共用双带工具栏
  studioEditorToolbarFormat: '[data-tour="studio-editor-toolbar-format"]',
  studioEditorToolbarActions: '[data-tour="studio-editor-toolbar-actions"]',

  // 社区创作台 · 5 类游戏资源编辑器
  studioResourceCanvas: '[data-tour="studio-resource-canvas"]',
  studioResourceType: '[data-tour="studio-resource-type"]',
  studioResourceFile: '[data-tour="studio-resource-file"]',
  studioResourceVersion: '[data-tour="studio-resource-version"]',
  studioResourceDetails: '[data-tour="studio-resource-details"]',
  studioResourceCheckFooter: '[data-tour="studio-resource-check-footer"]',
} as const;
