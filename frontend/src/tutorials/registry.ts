import { TOUR_SELECTORS } from './selectors';
import {
  communityStudioPostTutorial,
  communityStudioResourceTutorial,
  communityStudioTutorial,
} from './studio';
import type { TutorialDefinition, TutorialPageKey } from './types';

// =============== 应用教程注册表 ===============
// 说明：统一注册全局应用框架教程与各业务页面漫游引导定义，供 usePageTutorial 按 pageKey 检索与版本持久化。
// 边界：本文件只汇总教程定义映射，不负责查询数据库或直接驱动 Driver.js。
export const tutorialRegistry: Record<TutorialPageKey, TutorialDefinition> = {
  global: {
    pageKey: 'global',
    version: 6,
    autoStart: true,
    steps: [
      {
        selector: TOUR_SELECTORS.mainBrand,
        title: '工作区切换',
        description: '左侧图标栏提供戴森球计划与社区入口：游戏工作区涵盖模组、资源、量化蓝图、图鉴与开服；社区提供社区首页、论坛、联机、反馈星系与个人主页等功能。',
        side: 'right',
        align: 'center',
      },
      {
        selector: TOUR_SELECTORS.mainNav,
        title: '导航层级',
        description: '左侧列表按钮可打开星纪、致谢、日志与全局设置；进入游戏或社区后，旁边的选项栏显示对应工作区的功能。',
        side: 'right',
        align: 'start',
      },
      {
        selector: TOUR_SELECTORS.mainHeaderTitle,
        title: '当前页面',
        description: '顶部会显示当前页面标题，切换功能后可以快速确认自己所在的位置。',
        side: 'bottom',
        align: 'start',
      },
      {
        selector: TOUR_SELECTORS.mainTutorialLauncher,
        title: '应用教程',
        description: '问号按钮固定在左侧导航底部，在创作台等支持业务引导的页面会启动对应页面教程，其余页面可随时重看应用框架说明。',
        side: 'right',
        align: 'end',
      },
      {
        selector: TOUR_SELECTORS.mainThemeToggle,
        title: '主题切换',
        description: '这里可以在日间和夜间模式之间切换，主题偏好会保存到本地配置。',
        side: 'bottom',
        align: 'end',
      },
      {
        selector: TOUR_SELECTORS.mainWindowControls,
        title: '窗口控制',
        description: '无边框窗口的最小化、最大化和关闭都在这里，和普通桌面程序一样使用。',
        side: 'bottom',
        align: 'end',
      },
    ],
  },
  'community-studio': communityStudioTutorial,
  'community-studio-post': communityStudioPostTutorial,
  'community-studio-resource': communityStudioResourceTutorial,
};
