// =============== 宠物表情与短动作 ===============
// 说明：同一份表情表提供指令校验、类型和快捷栏提示，日常陪伴由宿主传入空值表示。
export const stateLabels = {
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
  sleeping: '入睡',
  peeking: '睁一只眼',
  waking: '唤醒',
  idle: '待机',
  listening: '倾听',
  thinking: '思考',
  searching: '搜寻',
  working: '工作',
  orbit: '轨道',
  radar: '雷达',
  progress: '进度',
  spawning: '出现',
  humming: '哼唱',
  dictating: '听写',
  writing: '书写',
  sending: '发送',
  receiving: '接收',
  uploading: '上传',
  alerting: '提醒',
  'powering-down': '关机',
} as const;

export type PetState = keyof typeof stateLabels;
export const actions = ['blink', 'greet', 'bounce', 'spin', 'burst'] as const;
export type PetAction = typeof actions[number];

/** 桌面事件可能携带未知名称，只接受实际登记的表情。 */
export function isPetState(value: unknown): value is PetState {
  return typeof value === 'string' && Object.hasOwn(stateLabels, value);
}
