import {
  activateStudioTab,
  closeStudioTourTabs,
  openStudioTourTab,
  useCreatorStudio,
} from '../composables/community/useCreatorStudio';
import { TOUR_SELECTORS } from './selectors';
import {
  getStudioHomeTourController,
  getStudioPostTourController,
  getStudioResourceTourController,
  scrollSelectorIntoViewInstant,
  waitForStudioController,
  waitForStudioUiSettle,
  waitForVisibleSelector,
  type StudioPostPanelSnapshot,
  type StudioResourcePanelSnapshot,
} from './studio-tour-bridge';
import type { TutorialChapter, TutorialDefinition, TutorialStep } from './types';

// =============== 社区创作台漫游引导定义 ===============
// 说明：提供创作台全流程 3 章节漫游引导（总览 → 论坛帖子创作 → 5 类游戏资源发布），以及面向当前已打开
//       帖子/资源编辑标签的专项就地引导。全流程引导使用无副作用的引导示例标签实景高亮真实控件，并在结束时彻底回收。
// 边界：不修改用户现有草稿、不写入 localStorage/SQLite 业务表，窄屏自动协调抽屉与侧栏开关避免遮挡画布。

const STUDIO_TOUR_CHAPTERS: readonly TutorialChapter[] = [
  { id: 'overview', indexLabel: '01', label: '总览' },
  { id: 'post', indexLabel: '02', label: '帖子创作' },
  { id: 'resource', indexLabel: '03', label: '资源发布' },
];

// =============== 全流程场景会话快照 ===============
let fullTourPreviousTabId = 'home';
let fullTourPreviousLedgerTab: 'works' | 'drafts' | 'rejected' = 'works';
let focusedPostSnapshot: StudioPostPanelSnapshot | null = null;
let focusedResourceSnapshot: StudioResourcePanelSnapshot | null = null;

// =============== 全流程场景切换辅助 ===============
const ensureHomeScene = async (ledgerTab: 'works' | 'drafts' | 'rejected' = 'works'): Promise<void> => {
  const { activeTabId } = useCreatorStudio();
  const switched = activeTabId.value !== 'home';
  closeStudioTourTabs('home');
  activateStudioTab('home');
  if (switched) {
    await waitForVisibleSelector(TOUR_SELECTORS.studioHeroSummary, 1000);
  }
  const home = await waitForStudioController(getStudioHomeTourController, 800);
  if (home) {
    home.setLedgerTab(ledgerTab);
    await waitForStudioUiSettle(switched ? 90 : 30);
  }
};

const ensureDemoPostScene = async (): Promise<ReturnType<typeof getStudioPostTourController>> => {
  const { activeTab } = useCreatorStudio();
  const needSwitch = !(activeTab.value?.isTourDemo && activeTab.value.kind === 'post');
  if (needSwitch) {
    closeStudioTourTabs('home');
    openStudioTourTab('post');
  }
  const controller = await waitForStudioController(getStudioPostTourController, 1400);
  if (needSwitch) {
    await waitForVisibleSelector(TOUR_SELECTORS.studioPostCanvas, 1200);
    await waitForStudioUiSettle(90);
  }
  return controller;
};

const ensureDemoResourceScene = async (): Promise<ReturnType<typeof getStudioResourceTourController>> => {
  const { activeTab } = useCreatorStudio();
  const needSwitch = !(activeTab.value?.isTourDemo && activeTab.value.kind === 'resource');
  if (needSwitch) {
    closeStudioTourTabs('home');
    openStudioTourTab('resource');
  }
  const controller = await waitForStudioController(getStudioResourceTourController, 1400);
  if (needSwitch) {
    await waitForVisibleSelector(TOUR_SELECTORS.studioResourceCanvas, 1200);
    await waitForStudioUiSettle(90);
  }
  return controller;
};

// =============== 面板准备辅助（共用全流程与专项模式） ===============
const preparePostCanvasStep = async (useDemo: boolean): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoPostScene()
    : await waitForStudioController(getStudioPostTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  const willCloseDrawer = prev.leftOpen || (ctrl.isRightOverlay() && prev.rightOpen);
  ctrl.setLeftOpen(false);
  if (ctrl.isRightOverlay()) {
    ctrl.setRightOpen(false);
  }
  ctrl.scrollCanvasToTop();
  await waitForStudioUiSettle(willCloseDrawer ? 210 : 40);
};

const preparePostToolbarStep = async (useDemo: boolean): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoPostScene()
    : await waitForStudioController(getStudioPostTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  const willCloseDrawer = prev.leftOpen || (ctrl.isRightOverlay() && prev.rightOpen);
  ctrl.setLeftOpen(false);
  if (ctrl.isRightOverlay()) {
    ctrl.setRightOpen(false);
  }
  await waitForStudioUiSettle(willCloseDrawer ? 210 : 40);
};

const preparePostOutlineStep = async (useDemo: boolean): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoPostScene()
    : await waitForStudioController(getStudioPostTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  if (ctrl.isRightOverlay()) {
    ctrl.setRightOpen(false);
  }
  ctrl.setOutlineTab('outline');
  ctrl.setLeftOpen(true);
  await waitForVisibleSelector(TOUR_SELECTORS.studioPostOutline, 800);
  await waitForStudioUiSettle(prev.leftOpen ? 40 : 230);
};

const preparePostInspectorStep = async (
  useDemo: boolean,
  anchor: 'cover' | 'category' | 'quota' | 'attachments' | 'draft' | null,
): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoPostScene()
    : await waitForStudioController(getStudioPostTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  ctrl.setLeftOpen(false);
  ctrl.setRightOpen(true);
  await waitForVisibleSelector(TOUR_SELECTORS.studioPostInspector, 800);
  await waitForStudioUiSettle(prev.rightOpen && !prev.leftOpen ? 40 : 230);
  if (anchor) {
    await ctrl.scrollInspectorTo(anchor);
    await waitForStudioUiSettle(50);
  }
};

const prepareResourceCanvasStep = async (useDemo: boolean): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoResourceScene()
    : await waitForStudioController(getStudioResourceTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  const willAnimate = prev.previewMode || prev.leftOpen || (ctrl.isRightOverlay() && prev.rightOpen);
  ctrl.setPreviewMode(false);
  ctrl.setLeftOpen(false);
  if (ctrl.isRightOverlay()) {
    ctrl.setRightOpen(false);
  }
  ctrl.scrollCanvasToTop();
  await waitForStudioUiSettle(willAnimate ? 210 : 40);
};

const prepareResourceInspectorStep = async (
  useDemo: boolean,
  anchor: 'cover' | 'type' | 'file' | 'version' | 'summary' | 'tags' | 'quota',
  scrollSelector?: string,
): Promise<void> => {
  const ctrl = useDemo
    ? await ensureDemoResourceScene()
    : await waitForStudioController(getStudioResourceTourController, 800);
  if (!ctrl) return;
  const prev = ctrl.getSnapshot();
  ctrl.setLeftOpen(false);
  ctrl.setRightOpen(true);
  if (scrollSelector) {
    await waitForVisibleSelector(scrollSelector, 800);
  }
  await waitForStudioUiSettle(prev.rightOpen && !prev.leftOpen ? 40 : 230);
  await ctrl.scrollInspectorTo(anchor);
  if (scrollSelector) {
    scrollSelectorIntoViewInstant(scrollSelector);
  }
  await waitForStudioUiSettle(60);
};

// =============== 动态目标解析器 ===============
// 说明：作品档案行优先聚焦首条作品（直观展示近 7 天折线与状态标签），无作品时自动回退至空态提示区。
const resolveStudioLedgerRowTarget = (): Element | null => (
  document.querySelector(TOUR_SELECTORS.studioLedgerFirstWork)
  ?? document.querySelector(TOUR_SELECTORS.studioLedgerBody)
);

// =============== 帖子创作步骤工厂 ===============
// 说明：全流程引导与帖子专项引导共享同一套详尽功能说明，仅切换演示标签策略与章节标识。
const buildPostEditorSteps = (useDemo: boolean): readonly TutorialStep[] => [
  {
    selector: TOUR_SELECTORS.studioPostCanvas,
    chapterId: 'post',
    emoji: 'icarus:craft',
    badge: '帖子创作 · 文档画布',
    title: '沉浸式文档画布与快捷指令',
    description: '顶部输入大标题后按 `Enter` 直达正文，下方元信息条可直选发布板块、查看字数与预计阅读时长。',
    tips: [
      '正文支持所见即所得写作，并可直接**拖入或粘贴本机图片**，无需反复弹窗。',
      '在正文中输入 `/` 即可唤起快捷指令菜单，支持中文、拼音或英文关键词直达标题、表格、双栏排版、文字样式、游戏资源与社区表情 [[emoji:icarus:idea]]。',
    ],
    footnote: '未设封面时也可在元信息条右侧快捷点击「添加封面」。',
    side: 'right',
    align: 'start',
    dynamic: true,
    prepare: () => preparePostCanvasStep(useDemo),
  },
  {
    selector: TOUR_SELECTORS.studioEditorToolbarFormat,
    chapterId: 'post',
    emoji: 'icarus:shock',
    badge: '帖子创作 · 文本排版',
    title: '富文本格式、表格与双栏排版',
    description: '左侧格式带覆盖全部常用排版能力；在正文中划词选中文字时，还会就近浮现快捷格式条。',
    tips: [
      '支持撤销/重做、`H1–H4` 标题层级、多款经典与科幻字族、文字颜色 / 渐变 / 底色及加粗、斜体、删除线、行内代码。',
      '内置**可视化表格**（点击表格即可增删行列、对齐与表头开关）、**双栏排版**、`@` 提及用户以及伊卡洛斯 / 黑雾两套社区表情 [[emoji:darkfog:mock]]。',
    ],
    side: 'bottom',
    align: 'start',
    dynamic: true,
    prepare: () => preparePostToolbarStep(useDemo),
  },
  {
    selector: TOUR_SELECTORS.studioEditorToolbarActions,
    chapterId: 'post',
    emoji: 'icarus:steal_bp',
    badge: '帖子创作 · 资源嵌入与源码',
    title: '嵌入游戏资源、互动组件与源码模式',
    description: '右侧插入带让攻略与分享帖真正“可互动、可一键抄作业”，并兼顾 Markdown 源码写作习惯。',
    tips: [
      '支持嵌入多张**图片、MP4 视频、蓝图、模组、存档**；其中 **Thunderstore 模组引用不占云端空间**。',
      '可插入公网 **HTTPS 网页**、**互动收集表**与 **6 类游戏图鉴**，并一键管理帖子封面或切换 **Markdown 源码 + 分屏预览**。',
    ],
    side: 'bottom',
    align: 'end',
    dynamic: true,
    prepare: () => preparePostToolbarStep(useDemo),
  },
  {
    selector: TOUR_SELECTORS.studioPostOutline,
    chapterId: 'post',
    emoji: 'icarus:spaghetti',
    badge: '帖子创作 · 大纲与附件',
    title: '左侧章节目录与附件清单',
    description: '点击画布左下角目录图标可随时展开此侧栏，再长的产线攻略也能脉络清晰、不绕成意面。',
    tips: [
      '正文写入 `H1–H4` 标题后自动生成可折叠章节目录，点击章节即平滑滚至对应位置并高亮提示。',
      '切换到顶部**「附件」**页签，可集中预览、定位正文对应块或一键移除已插入的图片、视频与资源卡片。',
    ],
    side: 'right',
    align: 'start',
    dynamic: true,
    prepare: () => preparePostOutlineStep(useDemo),
  },
  {
    selector: TOUR_SELECTORS.studioPostInspector,
    chapterId: 'post',
    emoji: 'icarus:like',
    badge: '帖子创作 · 发布设置',
    title: '右侧发布设置、封面与存储配额',
    description: '发布设置检查器在宽屏常驻停靠，窄屏与高倍率缩放下自动转为侧滑抽屉，不挤压正文画布。',
    tips: [
      '左侧**竖向分区锚点轨**可一键直达「封面、板块、配额、附带、草稿」各设置区。',
      '**封面图**支持上传 16:9 裁剪、选用 15 款官方微浮雕预设，或根据正文蓝图自动生成工程图封面（支持深浅底色）；**存储配额**实时预估本次上传占用。',
    ],
    side: 'left',
    align: 'start',
    dynamic: true,
    prepare: () => preparePostInspectorStep(useDemo, 'cover'),
  },
  {
    selector: TOUR_SELECTORS.studioPostCheckFooter,
    chapterId: 'post',
    emoji: 'icarus:warn',
    badge: '帖子创作 · 发布自检',
    title: '底部发布检查折叠条',
    description: '提交前集中核验标题、正文、发布板块、附带资源与存储配额状态，提前避坑不翻车。',
    tips: [
      '点击展开即可查看每项自检结果、实时内容预检提示，以及审核驳回修订时的详细修改建议。',
      '点击任意未通过项会自动定位并高亮对应区块，改完即可一键发布。',
    ],
    side: 'left',
    align: 'end',
    dynamic: true,
    prepare: () => preparePostInspectorStep(useDemo, null),
  },
  {
    selector: TOUR_SELECTORS.studioTabbarActions,
    chapterId: 'post',
    emoji: 'icarus:warp',
    badge: '帖子创作 · 视图与提交',
    title: '页宽切换、暂存草稿与发布',
    description: '顶栏右侧汇聚当前编辑标签的全局快捷命令，底部状态条同步显示模式、大纲数、附件数与字数上限。',
    tips: [
      '可切换**标准 / 宽幅页宽**与右侧发布设置栏显隐；新建帖支持点击**「存草稿」**或按 `Ctrl+S` 随时保存到本机草稿箱。',
      '确认无误后点击右侧主按钮即可曲速发帖（或提交修订）；提交后将在当前标签展示实时审核回执。',
    ],
    side: 'bottom',
    align: 'end',
    dynamic: true,
    prepare: () => preparePostToolbarStep(useDemo),
  },
];

// =============== 5 类游戏资源发布步骤工厂 ===============
const buildResourceEditorSteps = (useDemo: boolean): readonly TutorialStep[] => [
  {
    selector: TOUR_SELECTORS.studioResourceCanvas,
    chapterId: 'resource',
    emoji: 'icarus:idea',
    badge: '资源发布 · 说明与预览',
    title: '资源说明画布与实时渲染预览',
    description: '5 类社区资源共用同一套三栏文档工作台，在此填写资源标题并撰写图文并茂的详细说明。',
    tips: [
      '同样支持 `/` 快捷指令、标题大纲、表格、双栏排版、社区表情，以及直接拖入或粘贴正文插图。',
      '点击顶栏右侧**「实时预览」**，可即时核对玩家在资源市场详情页看到的最终排版效果；新建资源同样支持 `Ctrl+S` 本机暂存。',
    ],
    side: 'right',
    align: 'start',
    dynamic: true,
    prepare: () => prepareResourceCanvasStep(useDemo),
  },
  {
    selector: TOUR_SELECTORS.studioResourceType,
    chapterId: 'resource',
    emoji: 'darkfog:loot',
    badge: '资源发布 · 类型与封面',
    title: '5 类资源切换与 16:9 封面轮播',
    description: '右侧资源设置面板通过左侧竖向锚点轨串联全部配置，顶部置顶封面同样支持上传裁剪或切换官方预设。',
    tips: [
      '新建态可自由切换 **蓝图 / 整合包、模组、存档、机甲、球壳** 5 种资源类型，发布后进入编辑态将自动锁定类型。',
      '选择**模组**类型时，下方会自动展开必选的「模组分类」（至少选 1 个、最多选 2 个）。',
    ],
    side: 'left',
    align: 'start',
    dynamic: true,
    prepare: () => prepareResourceInspectorStep(useDemo, 'type', TOUR_SELECTORS.studioResourceType),
  },
  {
    selector: TOUR_SELECTORS.studioResourceFile,
    chapterId: 'resource',
    emoji: 'icarus:steal_bp',
    badge: '资源发布 · 资源本体',
    title: '文件上传、本机库挑选与模组透视',
    description: '提供多种便捷上传途径，不必手动翻找深层游戏目录即可准确提交资源文件。',
    tips: [
      '支持直接**点击或拖入本机文件**，或点击**「从本机库挑选」**读取盒子已管理的本地蓝图 / 存档 / 模组 / 机甲 / 球壳；蓝图与球壳还支持切换为粘贴 `BLUEPRINT:` / `DYBP:` 内联编码。',
      '上传**模组**包时会自动运行 **BepInEx 5 结构实时透视与强校验**，展示落位路径与前置依赖，拦截异常框架文件。',
    ],
    side: 'left',
    align: 'center',
    dynamic: true,
    prepare: () => prepareResourceInspectorStep(useDemo, 'file', TOUR_SELECTORS.studioResourceFile),
  },
  {
    selector: TOUR_SELECTORS.studioResourceVersion,
    chapterId: 'resource',
    emoji: 'icarus:full_power',
    badge: '资源发布 · 版本流转',
    title: '版本号自动分流与更新迭代',
    description: '填写资源版本号与适配游戏版本；编辑已上架资源时，系统会根据版本号自动判定本次操作模式。',
    tips: [
      '**保持当前线上版本号**：原地修订说明或直接重新上传覆盖当前版本文件。',
      '**填写更高的版本号**：自动进入**发布新版本**流程，开启本机 **SHA-256 重复内容拦截**并要求填写更新日志，轻松维护版本历史。',
    ],
    side: 'left',
    align: 'center',
    dynamic: true,
    prepare: () => prepareResourceInspectorStep(useDemo, 'version', TOUR_SELECTORS.studioResourceVersion),
  },
  {
    selector: TOUR_SELECTORS.studioResourceDetails,
    chapterId: 'resource',
    emoji: 'icarus:warn',
    badge: '资源发布 · 详情与自检',
    title: '卡片简介、标签、配额与发布检查',
    description: '继续向下（或点左侧锚点轨）完善市场展示信息，再通过底部折叠条完成提交前核验。',
    tips: [
      '补充展示在市场卡片中的**卡片简介**（同样支持社区表情 [[emoji:icarus:like]]）、细分分类、最多 **5 个自定义标签**（输入后回车添加）与版本说明。',
      '面板底部常驻**托管配额**与**「发布检查」**折叠条，点击任意未通过项即刻聚焦对应字段，确认无误后点击顶栏主按钮即可发布。',
    ],
    side: 'left',
    align: 'center',
    dynamic: true,
    prepare: () => prepareResourceInspectorStep(useDemo, 'summary', TOUR_SELECTORS.studioResourceDetails),
  },
];

// =============== 1. 创作台全流程 3 章节漫游引导 ===============
// 说明：用户首次进入 /community/studio 自动触发一次；在创作台总览页点击左下角「?」可随时重看。
export const communityStudioTutorial: TutorialDefinition = {
  pageKey: 'community-studio',
  version: 1,
  autoStart: true,
  disableActiveInteraction: true,
  chapters: STUDIO_TOUR_CHAPTERS,
  onBeforeStart: () => {
    const { activeTabId } = useCreatorStudio();
    fullTourPreviousTabId = activeTabId.value || 'home';
    fullTourPreviousLedgerTab = getStudioHomeTourController()?.getState().ledgerTab ?? 'works';
  },
  onCleanup: () => {
    closeStudioTourTabs(fullTourPreviousTabId);
    const home = getStudioHomeTourController();
    if (home) {
      home.setLedgerTab(fullTourPreviousLedgerTab);
    }
  },
  steps: [
    // ---------- 第一章 · 创作台总览 ----------
    {
      chapterId: 'overview',
      emoji: 'icarus:salute',
      title: '欢迎来到社区创作台',
      description: '这里是你的一站式社区创作中心，统一承接**论坛帖子**与 **5 类游戏资源**（蓝图/整合包、模组、存档、机甲、球壳）的创作、编辑与版本迭代。',
      tips: [
        '本次漫游分为 **01 总览 → 02 帖子创作 → 03 资源发布** 三个章节，带你实景熟悉每个核心功能。',
        '可点击上方章节标签随时跳转，也支持键盘 `←` / `→` 翻页或按 `Esc` 退出。',
      ],
      footnote: '演示期间打开的示例标签会在引导结束时自动清理，绝不改动你的现有数据与草稿 [[emoji:icarus:cool]]。',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToTop();
        await waitForStudioUiSettle(80);
      },
    },
    {
      selector: TOUR_SELECTORS.studioTabbar,
      chapterId: 'overview',
      emoji: 'icarus:cool',
      title: '多标签并行工作栏',
      description: '顶部单行工作栏左侧管理全部创作标签，右侧动态承接当前编辑器的视图与发布操作。',
      tips: [
        '常驻**「创作台」**总览标签，可同时开启最多 **6 个临时编辑标签**并自动保活（切换标签或跳转论坛、资源市场均保留输入内容与撤销栈）。',
        '标签旁**橙点**代表未保存改动，**绿点**代表已提交回执；点击 `×` 或按鼠标 `中键` 可关闭标签，存在未保存内容时会自动二次确认。',
      ],
      side: 'bottom',
      align: 'start',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToTop();
        await waitForStudioUiSettle(60);
      },
    },
    {
      selector: TOUR_SELECTORS.studioNewTab,
      chapterId: 'overview',
      emoji: 'icarus:idea',
      title: '「+」一键新建帖子或资源',
      description: '灵感来了？点击紧跟标签后的 `+` 按钮，即可随时开启一份全新创作并自动打开独立临时标签。',
      tips: [
        '**新建论坛帖子**：撰写图文攻略、评测、蓝图展示或互动讨论帖。',
        '**新建资源**：直接选择**蓝图 / 整合包、模组、存档、机甲、球壳** 5 类社区资源进入发布流程。',
      ],
      side: 'bottom',
      align: 'start',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToTop();
        await waitForStudioUiSettle(60);
      },
    },
    {
      selector: TOUR_SELECTORS.studioHeroSummary,
      chapterId: 'overview',
      emoji: 'darkfog:salute',
      title: '作品概览、成长等级与云端配额',
      description: '顶栏统计汇总你的全部作品、帖子/资源分布以及获评精华的作品数。',
      tips: [
        '**悬停右侧等级与存储落款**（如 `Lv.X` 与空间占用），按需展开创作者经验进度、已解锁头衔与资源综合评分。',
        '同一浮层同步展示论坛与资源市场的云端托管空间占用进度及最大占用作品，便于随时规划存储配额。',
      ],
      side: 'bottom',
      align: 'start',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToTop();
        await waitForStudioUiSettle(60);
      },
    },
    {
      selector: TOUR_SELECTORS.studioHeroChart,
      chapterId: 'overview',
      emoji: 'icarus:full_power',
      title: '发布轨迹曲线与时间尺',
      description: '全幅平滑曲线记录你近期在论坛与资源市场的发布节奏，见证持续满电输出。',
      tips: [
        '将鼠标移到曲线上可查看每个周期的帖子与资源发布数量明细。',
        '点击曲线右上角**「近 30 天 / 近 6 个月」**可自由切换统计周期，暂无发布时诚实绘制贴底时间基线。',
      ],
      side: 'bottom',
      align: 'center',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToTop();
        await waitForStudioUiSettle(60);
      },
    },
    {
      selector: TOUR_SELECTORS.studioLedgerHead,
      chapterId: 'overview',
      emoji: 'darkfog:lurk',
      title: '作品档案、本机草稿箱与检索',
      description: '下半区集中管理你已发布的作品与本机暂存草稿，并支持多维度快速查找。',
      tips: [
        '左侧可切换**「作品」「草稿箱」**；若有作品被审核驳回，还会自动显现**「待修订」**队列与驳回原因。',
        '右侧支持按类型筛选、按标题/分类关键词模糊搜索与手动刷新；**草稿箱保存在本机**，不占用云端存储配额。',
      ],
      side: 'bottom',
      align: 'start',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        getStudioHomeTourController()?.scrollToSelector(TOUR_SELECTORS.studioLedgerHead);
        await waitForStudioUiSettle(90);
      },
    },
    {
      selector: resolveStudioLedgerRowTarget,
      chapterId: 'overview',
      emoji: 'icarus:popcorn',
      title: '作品编辑、7 天曲线与右键菜单',
      description: '作品列表每一行都集成了快捷编辑、近 7 天真实走势与桌面级右键管理菜单。',
      tips: [
        '**左键单击**任意可编辑作品即可打开编辑标签；**悬停行末流光微折线**可查看近 7 天逐日浏览 / 下载柱状明细与累计数据。',
        '**右键任意作品、草稿或待修订项**可呼出快捷菜单：支持前往详情页、编辑 / 发新版本、自行下架 / 重新上架或彻底删除。',
      ],
      footnote: '下一步将自动打开「论坛帖子」引导示例，带你实地熟悉编辑器核心操作 [[emoji:icarus:warp]]。',
      side: 'top',
      align: 'center',
      dynamic: true,
      prepare: async () => {
        await ensureHomeScene('works');
        const target = resolveStudioLedgerRowTarget();
        if (target instanceof HTMLElement) {
          target.scrollIntoView({ behavior: 'instant', block: 'center' });
        }
        await waitForStudioUiSettle(90);
      },
    },

    // ---------- 第二章 · 论坛帖子创作 ----------
    ...buildPostEditorSteps(true),

    // ---------- 第三章 · 5 类游戏资源发布 ----------
    ...buildResourceEditorSteps(true),

    // ---------- 收尾 · 左下角重开入口 ----------
    {
      selector: TOUR_SELECTORS.mainTutorialLauncher,
      chapterId: 'resource',
      emoji: 'icarus:confused',
      title: '随时重看引导，开始你的创作！',
      description: '恭喜完成社区创作台全流程导览 [[emoji:icarus:like]]！以后在创作台任何界面忘记功能位置，随时点击左下角 `?` 问号按钮即可再次打开。',
      tips: [
        '在**创作台总览页**点击 `?`，将重播完整的三章节全流程漫游引导。',
        '在**帖子或资源编辑页**点击 `?`，会就地启动当前编辑器的专项指引，不打断正在撰写的内容。',
      ],
      footnote: '首次进入创作台会自动弹出一次默认引导，完成后不会重复打扰。',
      side: 'right',
      align: 'end',
      dynamic: true,
      prepare: async () => {
        closeStudioTourTabs(fullTourPreviousTabId);
        await waitForStudioUiSettle(150);
      },
    },
  ],
};

// =============== 2. 论坛帖子编辑器专项引导（就地运行，不新建示例标签） ===============
export const communityStudioPostTutorial: TutorialDefinition = {
  pageKey: 'community-studio-post',
  version: 1,
  autoStart: false,
  disableActiveInteraction: true,
  switchTarget: {
    pageKey: 'community-studio',
    label: '完整创作台导览',
  },
  onBeforeStart: () => {
    const ctrl = getStudioPostTourController();
    focusedPostSnapshot = ctrl ? ctrl.getSnapshot() : null;
  },
  onCleanup: () => {
    const ctrl = getStudioPostTourController();
    if (ctrl && focusedPostSnapshot) {
      ctrl.restoreSnapshot(focusedPostSnapshot);
    }
    focusedPostSnapshot = null;
  },
  steps: [
    ...buildPostEditorSteps(false),
    {
      selector: TOUR_SELECTORS.mainTutorialLauncher,
      emoji: 'icarus:confused',
      badge: '帖子创作 · 随时重看',
      title: '随时从左下角重开引导',
      description: '点击左下角 `?` 随时重看当前帖子编辑器指引 [[emoji:icarus:like]]；切回「创作台」总览页再点击 `?`，或点上方「完整创作台导览」，可重看全部三章节教程。',
      side: 'right',
      align: 'end',
      dynamic: true,
      prepare: async () => {
        const ctrl = getStudioPostTourController();
        if (ctrl && focusedPostSnapshot) {
          ctrl.restoreSnapshot(focusedPostSnapshot);
          await waitForStudioUiSettle(180);
        }
      },
    },
  ],
};

// =============== 3. 5 类游戏资源发布专项引导（就地运行，不新建示例标签） ===============
export const communityStudioResourceTutorial: TutorialDefinition = {
  pageKey: 'community-studio-resource',
  version: 1,
  autoStart: false,
  disableActiveInteraction: true,
  switchTarget: {
    pageKey: 'community-studio',
    label: '完整创作台导览',
  },
  onBeforeStart: () => {
    const ctrl = getStudioResourceTourController();
    focusedResourceSnapshot = ctrl ? ctrl.getSnapshot() : null;
  },
  onCleanup: () => {
    const ctrl = getStudioResourceTourController();
    if (ctrl && focusedResourceSnapshot) {
      ctrl.restoreSnapshot(focusedResourceSnapshot);
    }
    focusedResourceSnapshot = null;
  },
  steps: [
    ...buildResourceEditorSteps(false),
    {
      selector: TOUR_SELECTORS.mainTutorialLauncher,
      emoji: 'icarus:confused',
      badge: '资源发布 · 随时重看',
      title: '随时从左下角重开引导',
      description: '点击左下角 `?` 随时重看当前资源发布指引 [[emoji:icarus:like]]；切回「创作台」总览页再点击 `?`，或点上方「完整创作台导览」，可重看全部三章节教程。',
      side: 'right',
      align: 'end',
      dynamic: true,
      prepare: async () => {
        const ctrl = getStudioResourceTourController();
        if (ctrl && focusedResourceSnapshot) {
          ctrl.restoreSnapshot(focusedResourceSnapshot);
          await waitForStudioUiSettle(180);
        }
      },
    },
  ],
};
