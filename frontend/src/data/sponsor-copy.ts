import {ABOUT_CONTACTS} from './about-dossier'

// =============== 赞助弹窗文案结构 ===============
// 说明：弹窗按配置顺序展示项目介绍与须知，实时档位和账号权益由赞助服务提供。
export interface SponsorGuidelineItem {
  readonly title: string
  readonly detail: string
}

/** 交流群的展示名称、胶囊短标与可复制群号，顺序与项目联系方式一致。 */
export interface SponsorCommunityGroup {
  readonly label: string
  readonly pillLabel: string
  readonly number: string
}

/** 项目介绍按片段顺序排版，关键中文词组以语义高亮底色嵌入行内，表情键由弹窗从论坛表情库解析。 */
export type SponsorMissionSegment =
  | {readonly kind: 'text'; readonly text: string}
  | {readonly kind: 'highlight'; readonly text: string; readonly tone: 'gold' | 'teal' | 'cost'}
  | {readonly kind: 'emoji'; readonly key: string}

export interface SponsorModalCopy {
  readonly eyebrow: string
  readonly title: string
  readonly missionTitle: string
  readonly missionIntroSegments: readonly SponsorMissionSegment[]
  readonly missionCostTags: readonly string[]
  readonly missionClosingSegments: readonly SponsorMissionSegment[]
  readonly communityGroupLabel: string
  readonly communityGroups: readonly SponsorCommunityGroup[]
  readonly communityGroupNumber: string
  readonly guidelinesTitle: string
  readonly guidelines: readonly SponsorGuidelineItem[]
  readonly creditsEntryTitle: string
  readonly creditsEntryDescription: string
  readonly creditsWallActionLabel: string
  readonly creditsManageActionLabel: string
  readonly guestHint: string
}

// =============== 交流群联系方式 ===============
// 说明：按星纪页的联系方式顺序提取非空群号，单群入口沿用首个有效群号。
const communityGroups: readonly SponsorCommunityGroup[] = ABOUT_CONTACTS
  .filter(item => item.label.includes('QQ') && item.value.trim() !== '')
  .map((item, index) => ({
    label: item.label.trim().replace(/^QQ\s*/, '') || item.label,
    pillLabel: `Q群${index + 1}`,
    number: item.value.trim(),
  }))

// =============== 赞助说明与致谢入口 ===============
// 说明：弹窗共用下列文案，未配置有效群号时可隐藏复制入口。
export const SPONSOR_MODAL_COPY: SponsorModalCopy = {
  eyebrow: '赞助频段 · 爱发电共创支持',
  title: '支持戴森球盒子',
  missionTitle: '关于支持戴森球盒子',
  missionIntroSegments: [
    {kind: 'text', text: '戴森球盒子坚持'},
    {kind: 'highlight', text: '免费开源', tone: 'gold'},
    {kind: 'text', text: '，由社区开发者利用业余时间手搓维护'},
    {kind: 'emoji', key: 'icarus:craft'},
    {kind: 'text', text: '。线上服务长期运转也少不了'},
    {kind: 'highlight', text: '云端存储', tone: 'cost'},
    {kind: 'text', text: '、'},
    {kind: 'highlight', text: '下载加速', tone: 'cost'},
    {kind: 'text', text: '、'},
    {kind: 'highlight', text: '带宽流量', tone: 'cost'},
    {kind: 'text', text: '、'},
    {kind: 'highlight', text: '验证邮件', tone: 'cost'},
    {kind: 'text', text: '、'},
    {kind: 'highlight', text: '模组翻译', tone: 'cost'},
    {kind: 'text', text: '与'},
    {kind: 'highlight', text: '联机中继', tone: 'cost'},
    {kind: 'text', text: '等开销'},
    {kind: 'emoji', key: 'icarus:low_power'},
    {kind: 'text', text: '。'},
  ],
  missionCostTags: ['云端存储', '下载加速', '带宽流量', '验证邮件', '模组翻译', '联机中继'],
  missionClosingSegments: [
    {kind: 'text', text: '若盒子帮到了你的星际建设，欢迎'},
    {kind: 'highlight', text: '量力自愿赞助', tone: 'teal'},
    {kind: 'emoji', key: 'icarus:salute'},
    {kind: 'text', text: '；遇到关联或使用问题，也欢迎随时加群反馈。'},
  ],
  communityGroupLabel: '交流 QQ 群',
  communityGroups,
  communityGroupNumber: communityGroups[0]?.number ?? '',
  guidelinesTitle: '赞助须知',
  guidelines: [
    {
      title: '纯自愿支持',
      detail: '盒子核心工具永久免费开源，赞助完全自愿，不设强制付费门槛。',
    },
    {
      title: '累计实付永久生效',
      detail: '在爱发电的实付金额按当前盒子账号累计，达到档位门槛自动解锁永久赞助权益。',
    },
    {
      title: '支付后自动刷新',
      detail: '付款完成后切回盒子将自动同步权益；若未及时关联，可在下方使用爱发电订单号手动认领。',
    },
    {
      title: '署名展示完全可控',
      detail: '成为赞助者后，可随时在「致谢」页修改上榜昵称、寄语，或切换为匿名或隐私隐藏。',
    },
  ],
  creditsEntryTitle: '致谢墙与署名管理',
  creditsEntryDescription: '查看所有赞助者与社区伙伴，或管理你的公开致谢署名与寄语。',
  creditsWallActionLabel: '前往致谢墙',
  creditsManageActionLabel: '管理我的署名',
  guestHint: '游客可直接预览实时档位；选好方案后点击下方按钮登录账号，系统会自动保留所选方案并继续前往爱发电。',
}
