import {defineComponent, h, type Component} from 'vue'
import feedbackMaskUrl from '../assets/images/community-nav/feedback.png'
import forumMaskUrl from '../assets/images/community-nav/forum.png'
import homeMaskUrl from '../assets/images/community-nav/home.png'
import marketMaskUrl from '../assets/images/community-nav/market.png'
import multiplayerMaskUrl from '../assets/images/community-nav/multiplayer.png'
import profileMaskUrl from '../assets/images/community-nav/profile.png'

// =============== 社区导航实心剪影图标 ===============
// 说明：参照戴森球导航图标工厂与社区主星群图标的 CSS mask + currentColor 模式，
//       封装 6 枚定制太空工业单色遮罩 PNG，自动承接暗/亮主题、未选中、悬停与激活高亮色。
// 边界：仅用于社区工作区二级侧栏导航展示，通过静态 ES import 确保 Vite 与 Wails 打包路径可靠，不承载交互状态。
function createCommunityNavigationIcon(name: string, src: string): Component {
  const maskValue = `url("${src}") center / contain no-repeat`
  return defineComponent({
    name,
    props: {
      size: {type: Number, default: 20},
    },
    setup(props) {
      return () => h('span', {
        style: {
          display: 'inline-block',
          flexShrink: '0',
          width: `${props.size}px`,
          height: `${props.size}px`,
          backgroundColor: 'currentColor',
          mask: maskValue,
          WebkitMask: maskValue,
        },
      })
    },
  })
}

/** 创作工作台实心工业剪影图标（绘制台 + 斜切设计笔，遵循 currentColor 单色语义）。 */
const CommunityStudioIcon: Component = defineComponent({
  name: 'CommunityStudioIcon',
  props: {
    size: {type: Number, default: 20},
  },
  setup(props) {
    return () => h(
      'svg',
      {
        width: props.size,
        height: props.size,
        viewBox: '0 0 24 24',
        fill: 'none',
        xmlns: 'http://www.w3.org/2000/svg',
        style: {display: 'inline-block', flexShrink: '0'},
      },
      [
        // 工业倒角创作板主体（右上斜切开口承接创作笔，内部镂空标题与正文横槽）
        h('path', {
          fillRule: 'evenodd',
          clipRule: 'evenodd',
          d: 'M5.2 3.5H13.4L11.2 5.7H6.2V18.3H17.8V12.9L20 10.7V18.8C20 19.74 19.24 20.5 18.3 20.5H5.7C4.76 20.5 4 19.74 4 18.8V4.7C4 4.04 4.54 3.5 5.2 3.5ZM8.2 8.2H11.6V10H8.2V8.2ZM8.2 14.4H15.6V16.1H8.2V14.4Z',
          fill: 'currentColor',
        }),
        // 斜切太空工业创作笔实心剪影
        h('path', {
          d: 'M18.95 3.15L20.85 5.05C21.38 5.58 21.38 6.44 20.85 6.97L13.65 14.17L10.35 14.95L11.13 11.65L18.33 4.45L18.95 3.15Z',
          fill: 'currentColor',
        }),
      ],
    )
  },
})

/** 社区工作区的定制太空工业单色剪影导航图标；仅用于侧栏渲染，不参与路由与业务状态。 */
export const communityNavigationIcons = {
  home: createCommunityNavigationIcon('CommunityHomeIcon', homeMaskUrl),
  forum: createCommunityNavigationIcon('CommunityForumIcon', forumMaskUrl),
  market: createCommunityNavigationIcon('CommunityMarketIcon', marketMaskUrl),
  studio: CommunityStudioIcon,
  multiplayer: createCommunityNavigationIcon('CommunityMultiplayerIcon', multiplayerMaskUrl),
  feedback: createCommunityNavigationIcon('CommunityFeedbackIcon', feedbackMaskUrl),
  profile: createCommunityNavigationIcon('CommunityProfileIcon', profileMaskUrl),
} as const
