import darksklAvatar from '../assets/images/about/darkskl.png'
import lalalaAvatar from '../assets/images/about/lalala.jpg'
import type {
  AboutContactItem,
  AboutCreditGroup,
  AboutCrewMember,
  AboutLeadProfile,
  AboutLinkItem,
  AboutTelemetryData,
} from '../types/about'

// =============== 项目档案基础信息 ===============
// 说明：统一维护关于页面的项目外链、联系方式与免责声明。
// 使用：由 pages/system/about.vue 引用。
// 边界：运行期版本号由 useAppVersion 从后端读取，不在此写死覆盖。
export const ABOUT_PROJECT_URL = 'https://gitee.com/Dark-Skl/dyson-sphere-box'

export const ABOUT_DISCLAIMER = '本工具仅提供模组安装与工程辅助，模组版权归原作者所有。使用模组可能影响游戏稳定性，请提前备份存档并自行承担风险。'

export const ABOUT_PROJECT_LINKS: readonly AboutLinkItem[] = [
  { label: '项目主页', url: ABOUT_PROJECT_URL },
  { label: 'Gitee Issues', url: `${ABOUT_PROJECT_URL}/issues` },
  { label: '更新日志', url: `${ABOUT_PROJECT_URL}/releases` },
]

export const ABOUT_CONTACTS: readonly AboutContactItem[] = [
  { label: '微信', value: 'DarkSKL' },
  { label: 'QQ 群', value: '779182569' },
]

// =============== 航迹遥测数据快照 ===============
// 说明：基于仓库真实 git 提交记录与发行标签整理的快照数据，用于渲染版本航迹与月度提交柱图。
// 边界：坐标范围与快照日期配套维护，后续发版时同步追加发行节点与月度提交即可。
export const ABOUT_TELEMETRY: AboutTelemetryData = {
  launchDate: '2026-06-06',
  snapshotDate: '2026-12-03',
  timelineStart: '2026-06-01',
  timelineEnd: '2026-12-10',
  cruiseFromVersion: 'v1.4.0',
  cruiseToVersion: 'v2.0.0',
  cruiseLabel: '深空巡航：2.0 研发期',
  totalCommits: 211,
  releaseCount: 16,
  releases: [
    { version: 'v1.0.0', date: '2026-06-07', note: '首个公开发行版' },
    { version: 'v1.0.1', date: '2026-06-08' },
    { version: 'v1.1.0', date: '2026-06-09' },
    { version: 'v1.2.0', date: '2026-06-12' },
    { version: 'v1.2.1', date: '2026-06-12' },
    { version: 'v1.3.0', date: '2026-06-15' },
    { version: 'v1.3.1', date: '2026-06-27' },
    { version: 'v1.4.0', date: '2026-07-05', note: '1.x 阶段收官版本' },
    { version: 'v2.0.0', date: '2026-10-19', note: '2.0 大版本发行' },
    { version: 'v2.0.1', date: '2026-10-24' },
    { version: 'v2.1.0', date: '2026-10-29' },
    { version: 'v2.1.1', date: '2026-10-29' },
    { version: 'v2.1.2', date: '2026-11-02' },
    { version: 'v2.1.3', date: '2026-11-12' },
    { version: 'v2.1.4', date: '2026-11-13' },
    { version: 'v2.1.5', date: '2026-11-18', note: '最近公开归档版' },
  ],
  monthlyCommits: [
    { label: '6月', monthStart: '2026-06-01', count: 39 },
    { label: '7月', monthStart: '2026-07-01', count: 3 },
    { label: '8月', monthStart: '2026-08-01', count: 1 },
    { label: '9月', monthStart: '2026-09-01', count: 2 },
    { label: '10月', monthStart: '2026-10-01', count: 37 },
    { label: '11月', monthStart: '2026-11-01', count: 109 },
    { label: '12月', monthStart: '2026-12-01', count: 20 },
  ],
}

// =============== 乘员名册与资质配置 ===============
// 说明：维护主创、联合开发者与代码贡献者的资料与头像配置；提供真实图片后只需填写 avatarSrc 字段。
// 边界：提交占比分母基于全仓库累计提交（含合并分支提交 246 次），避免单个成员占比失真。
export const ABOUT_CREW_COMMIT_BASE = 246

export const ABOUT_LEAD_PROFILE: AboutLeadProfile = {
  name: 'DarkSKL',
  avatarPreset: 'lead',
  avatarSrc: darksklAvatar,
  avatarPosition: 'center 20%',
  bio: '主导过多个商业项目落地；负责戴森球盒子整体架构、量化求解与球面蓝图引擎、libp2p 联机传输及本地资源库建设。',
  tags: [
    {
      key: 'cert-hcip',
      label: '华为认证 HCIP · 数通与云服务',
      tone: 'cert',
      tooltip: '华为认证数通与云服务高级工程师：将扎实的数通网络协议、云端架构与链路排障功底沉淀为盒子的 libp2p 直连打洞、云中继与全链路网络诊断能力',
    },
    {
      key: 'eng-fullstack',
      label: '全栈工程师',
      tone: 'engineering',
      tooltip: '主导过多个商业项目从架构设计到上线落地，贯通 Go 后端、桌面客户端与前端工程化全链路',
    },
    {
      key: 'career-sh-mechatronics',
      label: '上海机电行业 · 软件部主管',
      tone: 'career',
      tooltip: '曾任上海工业机电企业软件部主管：将高可靠工业软件架构、容错设计与异常恢复思维带入盒子的事务级资源库与零破坏自更新机制',
    },
    {
      key: 'career-hf-ai',
      label: '合肥 AI 行业 · 项目经理',
      tone: 'career',
      tooltip: '曾任合肥 AI 领先新锐企业项目经理：将复杂多模块拆解、跨端协同与敏捷迭代节奏带入戴森球盒子的持续演进与交付体系',
    },
  ],
}

export const ABOUT_CREW_MEMBERS: readonly AboutCrewMember[] = [
  {
    id: 'lalala',
    name: '啦啦啦',
    role: '联合开发者',
    tone: 'brand',
    avatarPreset: 'rain',
    avatarSrc: lalalaAvatar,
    avatarPosition: 'center 22%',
    bio: '负责算法协同、客户端功能共建与版本多场景验证，同时深耕算法、小程序与鸿蒙应用研发。',
    commits: 8,
    tags: [
      { key: 'lalala-algo', label: '算法工程师', tone: 'engineering' },
      { key: 'lalala-mini', label: '小程序工程师', tone: 'engineering' },
      { key: 'lalala-harmony', label: '鸿蒙工程师', tone: 'engineering' },
    ],
  },
  {
    id: 'zhitongdaohe',
    name: '志同道合',
    role: '核心共创',
    tone: 'gold',
    avatarPreset: 'prism',
    bio: '提供蓝图三维预览器，并参与在资源库、蓝图工作台与论坛中的深度集成。',
    commits: 27,
    hidden: true,
  },
]

// =============== 致谢频段配置 ===============
// 说明：按「核心共创 / 生态基石 / 模组作者」三组频段维护致谢名单，有公开主页的条目支持外部浏览器直达。
export const ABOUT_CREDIT_GROUPS: readonly AboutCreditGroup[] = [
  {
    key: 'co-create',
    title: '核心共创',
    subtitle: '直接促成工作台能力',
    highlight: true,
    entries: [
      {
        channel: 'CH-01',
        name: '神不在的黄昏',
        tag: 'B 站 UP',
        role: '蓝图生成器思路',
        signal: 4,
      },
      {
        channel: 'CH-02',
        name: '志同道合',
        role: '蓝图预览器',
        signal: 4,
      },
    ],
  },
  {
    key: 'ecosystem',
    title: '生态基石',
    subtitle: '开源框架与社区',
    entries: [
      {
        channel: 'CH-03',
        name: 'Thunderstore',
        role: '模组社区与分发',
        url: 'https://thunderstore.io/c/dyson-sphere-program/',
        signal: 3,
      },
      {
        channel: 'CH-04',
        name: 'Nebula Multiplayer 团队',
        role: '联机框架',
        url: 'https://github.com/NebulaModTeam/nebula',
        signal: 3,
      },
      {
        channel: 'CH-05',
        name: 'BepInEx',
        role: '模组框架',
        url: 'https://github.com/BepInEx/BepInEx',
        signal: 3,
      },
    ],
  },
  {
    key: 'modders',
    title: '模组作者',
    subtitle: '社区长期创作',
    entries: [
      {
        channel: 'CH-06',
        name: 'AssemblerUI、BottleneckUI、DSPCalculator、FactoryLocator、CAAP_N',
        role: '模组作者',
        signal: 2,
      },
    ],
  },
]
