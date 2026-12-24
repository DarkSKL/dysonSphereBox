/** 可直接用于分组选择器的选项。 */
export interface PetOption<Id extends string = string> {
  readonly id: Id;
  readonly label: string;
  readonly group: string;
}

function group<Id extends string>(group: string, labels: Record<Id, string>): PetOption<Id>[] {
  return (Object.keys(labels) as Id[]).map(id => ({ id, label: labels[id], group }));
}

/** “全部动作”以此顺序播放。 */
export const states = [
  ...group('情绪反应', {
    excited: '兴奋',
    surprised: '惊讶',
    suspicious: '怀疑',
    angry: '生气',
    drowsy: '犯困',
    happy: '开心',
    curious: '好奇',
    confused: '困惑',
    bored: '无聊',
    proud: '得意',
    lovestruck: '花痴',
    shy: '害羞',
    sad: '难过',
    laughing: '大笑',
    scared: '害怕',
    playful: '玩耍',
    celebrate: '庆祝',
  }),
  ...group('日常与专注状态', {
    sleeping: '入睡',
    peeking: '睁一只眼',
    waking: '唤醒',
    idle: '待机',
    listening: '倾听',
    thinking: '思考',
    searching: '搜寻',
    working: '工作',
  }),
  ...group('任务图形', {
    orbit: '轨道',
    radar: '雷达',
    progress: '进度',
  }),
  ...group('出现、沟通与结束动作', {
    spawning: '出现',
    humming: '哼唱',
    dictating: '听写',
    writing: '书写',
    sending: '发送',
    receiving: '接收',
    uploading: '上传',
    alerting: '提醒',
    'powering-down': '关机',
  }),
];

/** 仅包含可绘制图形，auto 与 none 是选择策略。 */
export const shapes = [
  ...group('基础轮廓', {
    blob: '圆形',
    pebble: '卵石',
    bean: '豆形',
    egg: '蛋形',
    squircle: '超椭圆',
    square: '圆角方形',
    tablet: '横胶囊',
    capsule: '竖胶囊',
    cylinder: '圆柱',
  }),
  ...group('几何结构', {
    hex: '六边形',
    gem: '宝石',
    crystal: '水晶',
    wedge: '三角形',
    shield: '盾牌',
    dome: '穹顶',
    arch: '拱形',
    horseshoe: '马蹄形',
  }),
  ...group('自然与符号', {
    cloud: '云朵',
    teardrop: '水滴',
    leaf: '叶片',
    clover: '四叶草',
    house: '小屋',
    heart: '心形',
    sparkle: '闪光',
    star6: '六角星',
  }),
];

/** 陪伴模式与动作预览模式。 */
export const modes = [
  ...group('日常陪伴', {
    footer: '日常陪伴',
    hero: '初次见面',
    statement: '安静唤醒',
  }),
  ...group('动作预览', {
    all: '全部动作',
    manual: '单项查看',
  }),
];

// 状态和动作的类型与运行时校验共用目录，避免扩展动作时遗漏宿主接口。
export const actions = ['blink', 'greet', 'bounce', 'spin', 'burst'] as const;
export type PetAction = typeof actions[number];
export type PetState = typeof states[number]['id'];
export type PetShape = typeof shapes[number]['id'] | 'auto' | 'none';
export type PetMode = typeof modes[number]['id'];
