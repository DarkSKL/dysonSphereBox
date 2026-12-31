import {Icon, type IconifyIcon} from '@iconify/vue'
import blueprint from '@iconify-icons/game-icons/armor-blueprint'
import cargoCrate from '@iconify-icons/game-icons/cargo-crate'
import openBook from '@iconify-icons/game-icons/open-book'
import cog from '@iconify-icons/game-icons/cog'
import habitatDome from '@iconify-icons/game-icons/habitat-dome'
import processor from '@iconify-icons/game-icons/processor'
import radarDish from '@iconify-icons/game-icons/radar-dish'
import ringedPlanet from '@iconify-icons/game-icons/ringed-planet'
import {defineComponent, h, type Component} from 'vue'

// 主控小球保留球壳高光和双眼，使用镂空让小尺寸图标随导航底色变化。
const controlOrb: IconifyIcon = {
  width: 24,
  height: 24,
  body: `<path fill="currentColor" fill-rule="evenodd" d="
    M12 1a11 11 0 1 0 0 22 11 11 0 1 0 0-22Z
    M4.5 7.4Q6.6 3.9 11 3.3Q7.5 4.7 5.8 8.2a.77.77 0 0 1-1.3-.8Z
    M8 9a1.6 1.6 0 0 1 1.6 1.6v4a1.6 1.6 0 0 1-3.2 0v-4A1.6 1.6 0 0 1 8 9Z
    M16 9a1.6 1.6 0 0 1 1.6 1.6v4a1.6 1.6 0 0 1-3.2 0v-4A1.6 1.6 0 0 1 16 9Z
  "/>`,
}

// =============== 科幻导航图标 ===============
// 说明：将按需导入的 Game Icons 数据适配为导航组件，尺寸和颜色沿用侧栏样式。
// 边界：直接传入本地图标数据，不使用图标名称触发在线加载；不为实心图标添加描边。
// 图标来源：https://game-icons.net/；许可：CC BY 3.0，署名随 public/game-icons-license.txt 打包。
function createNavigationIcon(name: string, icon: IconifyIcon): Component {
  return defineComponent({
    name,
    props: {
      size: {type: Number, default: 20},
    },
    setup(props) {
      return () => h(Icon, {icon, width: props.size, height: props.size})
    },
  })
}

/** 戴森球工作区的太空工业图标；仅用于导航，不参与路由和业务状态。 */
export const gameNavigationIcons = {
  planet: createNavigationIcon('GamePlanetIcon', ringedPlanet),
  home: createNavigationIcon('GameHomeIcon', habitatDome),
  control: createNavigationIcon('GameControlIcon', controlOrb),
  headless: createNavigationIcon('GameHeadlessIcon', radarDish),
  mods: createNavigationIcon('GameModsIcon', processor),
  resources: createNavigationIcon('GameResourcesIcon', cargoCrate),
  factory: createNavigationIcon('GameFactoryIcon', blueprint),
  encyclopedia: createNavigationIcon('GameEncyclopediaIcon', openBook),
  settings: createNavigationIcon('GameSettingsIcon', cog),
} as const
