// =============== 关于页面工程档案类型定义 ===============
// 说明：集中声明「轨道航志 · 工程档案」各分区的数据契约，供静态配置与子组件复用。
// 边界：只描述前端展示模型，不耦合后端 Wails DTO 或持久化结构。

/** 项目外链动作 */
export interface AboutLinkItem {
  readonly label: string
  readonly url: string
}

/** 可一键复制的联系方式 */
export interface AboutContactItem {
  readonly label: string
  readonly value: string
}

/** 航迹发行版本节点 */
export interface AboutReleaseNode {
  readonly version: string
  readonly date: string
  readonly note?: string
}

/** 月度提交统计柱 */
export interface AboutMonthlyCommit {
  readonly label: string
  readonly monthStart: string
  readonly count: number
}

/** 航迹遥测数据快照 */
export interface AboutTelemetryData {
  readonly launchDate: string
  readonly snapshotDate: string
  readonly timelineStart: string
  readonly timelineEnd: string
  readonly cruiseFromVersion: string
  readonly cruiseToVersion: string
  readonly cruiseLabel: string
  readonly totalCommits: number
  readonly releaseCount: number
  readonly releases: readonly AboutReleaseNode[]
  readonly monthlyCommits: readonly AboutMonthlyCommit[]
}

/** 内置兜底头像主题标识；成员配置真实头像路径后优先显示真实图片 */
export type AboutAvatarPreset = 'lead' | 'rain' | 'prism' | 'firefly'

/** 成员视觉强调色语义 */
export type AboutAccentTone = 'brand' | 'gold' | 'teal'

/** 资质、履历与工程领域标签语义 */
export type AboutTagTone = 'cert' | 'career' | 'engineering'

/** 开发者资质、履历或领域标签 */
export interface AboutLeadTag {
  readonly key: string
  readonly label: string
  readonly tone: AboutTagTone
  /** 悬停标签时显示的补充说明 */
  readonly tooltip?: string
}

/** 主创档案配置 */
export interface AboutLeadProfile {
  readonly name: string
  readonly role?: string
  readonly avatarPreset: AboutAvatarPreset
  /** 真实头像资源地址（支持本地静态导入或远程 URL）；留空或加载失败时回退内置矢量头像 */
  readonly avatarSrc?: string
  /** 圆形裁切对齐焦点的 CSS object-position 值，默认居中 */
  readonly avatarPosition?: string
  readonly bio: string
  readonly tags: readonly AboutLeadTag[]
}

/** 联合开发者与代码贡献者配置 */
export interface AboutCrewMember {
  readonly id: string
  readonly name: string
  readonly role: string
  readonly tone: AboutAccentTone
  readonly avatarPreset: AboutAvatarPreset
  /** 真实头像资源地址；留空或加载失败时回退内置矢量头像 */
  readonly avatarSrc?: string
  /** 圆形裁切对齐焦点的 CSS object-position 值，默认居中 */
  readonly avatarPosition?: string
  readonly bio: string
  readonly tags?: readonly AboutLeadTag[]
  /** 仓库提交数；未直接映射 git 提交记录的成员可省略并填写 contributionLabel */
  readonly commits?: number
  readonly contributionLabel?: string
  /** 为 true 时暂不在乘员名册展示，保留配置便于后续恢复 */
  readonly hidden?: boolean
}

/** 单条致谢频段记录 */
export interface AboutCreditEntry {
  readonly channel: string
  readonly name: string
  readonly tag?: string
  readonly role: string
  readonly url?: string
  /** 信号格强度（1–4），表达与核心功能的耦合紧密度 */
  readonly signal: 1 | 2 | 3 | 4
}

/** 致谢频段分组 */
export interface AboutCreditGroup {
  readonly key: string
  readonly title: string
  readonly subtitle: string
  readonly highlight?: boolean
  readonly entries: readonly AboutCreditEntry[]
}
