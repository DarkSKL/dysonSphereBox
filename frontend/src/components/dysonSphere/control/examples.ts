import {Orbit, Boxes, FileWarning, Users} from '@lucide/vue'

// =============== 主控快捷提问 ===============
// 说明：点击后发送完整问题，助手按已授权的工具目录执行，快捷入口不直接写入游戏目录。
const multiplayerSummary = '一键联机：检查联机环境，按需安装 BepInEx、NebulaMultiplayerMod 和 NebulaCompatibilityAssist，启用并同步到游戏目录后创建房间，生成邀请码和邀请链接。'

// 先加载两个工具组，再依据真实回执决定写操作。安装包标识不能当作资源库 itemId 使用。
const multiplayerSteps = [
  '用 load_tools 一次加载缺少的 mod 和 multiplayer 组，下一轮再调用业务工具。可同轮执行独立检查，写入操作逐项等待结果。',
  '先用 get_multiplayer_state 检查登录、连接和当前房间。未登录时提示登录，已在房间时告诉我当前房间并停止，不自动退房、解散或刷新已有邀请。未连接时用 connect_multiplayer 等待就绪。',
  '用 get_bepinex_status 检查游戏目录与框架。目录无效时停止，框架缺失或不完整时用 install_bepinex 补装并复查。',
  '用 list_installed_mods 和 list_environment_mods（query 为 Nebula）核对两个 Mod。仅对缺失项依次调用 install_mod，先装 nebula/NebulaMultiplayerMod，再装 starfi5h/NebulaCompatibilityAssist，斜杠前后分别是 namespace 和 name。不要把 API 依赖当作联机主 Mod。',
  '安装后重新调用 list_environment_mods，用实际返回的 itemId 对未启用项调用 enable_mod 同步到游戏目录，已启用的跳过。复查两项均已启用，安装成功或跳过安装不能代替启用检查。',
  '环境就绪后再次确认当前未入房，用 create_room 按默认设置建房，等房间就绪后用 invite_room 生成邀请。简要报告结果，返回邀请码和 dsbox://multiplayer/join?inviteCode= 加实际邀请码组成的链接，提醒我在游戏内开启联机。',
  '任何一步权限不足、状态不明确、冲突或失败都停止并说明原因和下一步，不自动覆盖文件，不启动游戏或无头服务器。若仅邀请失败，保留已创建的房间。',
]

export const examples = {
  multiplayer: {
    label: '一键联机',
    icon: Users,
    summary: multiplayerSummary,
    question: [multiplayerSummary, ...multiplayerSteps].join('\n'),
  },
  catalog: {
    label: '图鉴查询',
    icon: Orbit,
    question: '太阳帆有什么用？',
  },
  recipe: {
    label: '配方查询',
    icon: Boxes,
    question: '电磁矩阵怎么做？',
  },
  blueprint: {
    label: '蓝图查询',
    icon: FileWarning,
    question: '列出我的本地蓝图',
  },
} as const

export type ExampleKey = keyof typeof examples
