import {Orbit, Boxes, FileWarning, Users, LogIn, Radar, Zap, FlaskConical, ListChecks} from '@lucide/vue'

// =============== 主控快捷提问 ===============
// 说明：点击后发送完整问题，助手按已授权的工具目录执行，快捷入口不直接写入游戏目录。
const multiplayerSummary = '一键联机：检查联机环境，按需安装 BepInEx、NebulaMultiplayerMod 和 NebulaCompatibilityAssist，确认安装完成并生效后创建房间，生成邀请码和邀请链接。'

// 先加载两个工具组，再依据真实回执决定写操作。安装器安装的 Mod 用 packageKey 核对，不经过资源库启停流程。
const environmentSteps = [
  '用 load_tools 一次加载缺少的 mod 和 multiplayer 组，下一轮再调用业务工具。可同轮执行独立检查，写入操作逐项等待结果。',
  '先用 get_multiplayer_state 检查登录、连接和当前房间。未登录时提示登录，已在房间时告诉我当前房间并停止，不自动退房、解散或刷新已有邀请。未连接时用 connect_multiplayer 等待就绪。',
  '用 get_bepinex_status 检查游戏目录与框架。目录无效时停止，框架缺失或不完整时用 install_bepinex 补装并复查。',
  '用 list_installed_mods 核对两个 Mod：分别确认存在 packageKey 以 thunderstore:nebula:NebulaMultiplayerMod: 和 thunderstore:starfi5h:NebulaCompatibilityAssist: 开头的条目。列表截断且无法确认时停止。已存在的跳过，仅对缺失项依次调用 install_mod，先装 nebula/NebulaMultiplayerMod，再装 starfi5h/NebulaCompatibilityAssist，斜杠前后分别是 namespace 和 name。不要把 API 依赖当作联机主 Mod。',
  '安装完成后重新调用 list_installed_mods，确认两项均已安装。安装器会直接写入游戏目录并生效，不需要调用 list_environment_mods、enable_mod 或 get_mod_detail；不要用 packageKey 调用环境资源库工具，也不要把 list_environment_mods 查不到当作安装失败。',
]
const multiplayerSteps = [
  ...environmentSteps,
  '环境就绪后再次确认当前未入房，用 create_room 按默认设置建房，等房间就绪后用 invite_room 生成邀请。简要报告结果，返回邀请码和 dsbox://multiplayer/join?inviteCode= 加实际邀请码组成的链接，提醒我在游戏内开启联机。',
  '任何一步权限不足、状态不明确、冲突或失败都停止并说明原因和下一步，不自动覆盖文件，不启动游戏或无头服务器。若仅邀请失败，保留已创建的房间。',
]

// 入房只让助手准备环境，邀请与密码由本地卡片处理。
const joinSummary = '我要进房间：检查联机环境，按需安装 BepInEx、NebulaMultiplayerMod 和 NebulaCompatibilityAssist，就绪后在房间任务卡输入邀请码加入。'
const joinSteps = [
  ...environmentSteps,
  '最后单独调用 get_multiplayer_state，确认已登录、在线且未入房后，提示我在下方房间任务卡输入邀请码，按需填写密码，加入后在游戏内开启联机。不要在聊天中索取邀请码或密码，不调用建房、邀请、解析或入房工具。',
  '权限不足、状态不明、冲突或失败时立即停止，说明原因与下一步。不自动覆盖文件，不启动游戏或无头服务器。',
]

export const examples = {
  join: {
    label: '我要进房间',
    icon: LogIn,
    summary: joinSummary,
    question: [joinSummary, ...joinSteps].join('\n'),
  },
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

// =============== 游戏助手快捷提问 ===============
// 说明：通过自然语言发起现场查询与规划，具体能力由当前连接的桥接目录决定。
// 边界：不写死游戏能力名，也不直接修改游戏状态。
export const gameExamples = [
  {
    label: '查看游戏状态',
    icon: Radar,
    summary: '查看当前位置、机甲与基地状态，确认是否有需要处理的问题。',
    question: '查看当前游戏状态，简要说明我现在的位置、机甲和基地有没有需要处理的问题。',
  },
  {
    label: '检查基地电力',
    icon: Zap,
    summary: '检查当前基地电力供需并指出缺口原因。',
    question: '检查当前基地的电力供需情况，指出是否存在缺口以及可能的原因。',
  },
  {
    label: '查看研究进展',
    icon: FlaskConical,
    summary: '查看当前科技研究进展并给出下一步建议。',
    question: '当前科技研究进展如何？结合现在的基地情况，建议下一步研究什么。',
  },
  {
    label: '规划下一步',
    icon: ListChecks,
    summary: '根据当前进度整理下一步行动建议。',
    question: '根据当前游戏进度，帮我规划下一步该做什么。',
  },
] as const
