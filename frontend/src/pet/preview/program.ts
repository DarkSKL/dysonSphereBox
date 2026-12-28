import type {PetAction, PetState} from '../renderer/catalog'

// =============== 表情图鉴 ===============
// 说明：每个注册状态恰有一条演出提示，时长与静帧采样点均为秒。顺序同时决定图鉴和连播顺序。
export const categories = ['全部', '日常', '情绪', '亲近', '玩闹', '睡眠', '工作', '反馈', '星际'] as const
export type Category = typeof categories[number]

function expression(category: Exclude<Category, '全部'>, note: string, duration: number, sample: number) {
  return {category, note, duration, sample}
}

export const expressions = {
  idle: expression('日常', '眼睛跟着你的小动作，等一拍才转身。', 3.8, 0.82),
  curious: expression('日常', '眼睛先转过去，过一会儿才歪头。', 3.2, 1.18),
  listening: expression('日常', '稍稍歪过来，听了一会儿，轻轻点头。', 3.4, 0.87),
  thinking: expression('日常', '一眼看向斜上方，另一眼收窄，像在推敲。', 3.6, 1.26),
  playful: expression('日常', '先往一侧探，再追着视线换边。', 3.2, 0.55),
  humming: expression('日常', '合着眼打拍子，偶尔错开半拍。', 3.7, 0.72),
  bored: expression('日常', '眼皮耷拉着，目光绕开又懒得收回来。', 3.45, 1.98),
  happy: expression('日常', '两只眼睛一前一后弯起来，球身轻轻上浮。', 2.85, 0.74),
  contented: expression('日常', '两道浅浅的笑弧拉长，球身安静落下。', 3.7, 0.95),
  proud: expression('日常', '抬眼斜看，悄悄挤一下左眼。', 3.2, 1.13),

  suspicious: expression('情绪', '先侧瞟，另一只眼慢半拍压低。', 3.15, 0.96),
  disgusted: expression('情绪', '目光缩回去，身子也往反方向偏。', 3.1, 1.12),
  speechless: expression('情绪', '眼睛压成两条短线，停住。', 2.9, 1.25),
  surprised: expression('情绪', '双眼突然睁圆，定住以后才眨眼。', 2.45, 0.42),
  scared: expression('情绪', '眼心骤空，身体缩回，悄悄看向一边。', 3.1, 0.64),
  angry: expression('情绪', '两边眼睑同时向内压，锁定目标。', 3, 0.68),
  confused: expression('情绪', '左右确认一遍，歪头等一个答案。', 3.1, 1.56),
  wronged: expression('情绪', '眼神往上抬，亮光贴着下眼睑。', 3.2, 1.08),
  sad: expression('情绪', '两侧眼尾沉下去，低头不追人。', 3.5, 1.15),
  excited: expression('情绪', '眼睛拉高，跟着两次弹起舒展开。', 3, 0.39),
  eager: expression('情绪', '眼里闪着星光，迫不及待地往前凑。', 3, 0.85),
  laughing: expression('情绪', '眼睛挤成高弧，连弹三下，越弹越轻。', 2.9, 0.39),
  celebrate: expression('情绪', '两次高低不同的弹跳，球缘掠过星火。', 2.65, 0.48),

  shy: expression('亲近', '先躲开视线，过一会儿再偷偷看你。', 3.25, 0.71),
  tsundere: expression('亲近', '别过头，余光却还留在你身上。', 3.25, 0.89),
  blush: expression('亲近', '低头躲开，微红的眼睛忽然看回来。', 3.4, 1.05),
  lovestruck: expression('亲近', '两只心形眼睛跳了两下，第二下更轻。', 2.95, 0.88),
  cuddle: expression('亲近', '弯起双眼，慢慢往身旁靠。', 3, 0.9),
  coax: expression('亲近', '仰着脸看你，微微左右摇晃。', 3.3, 0.91),
  heartHands: expression('亲近', '留一只笑眼，另一只眼亮出爱心。', 2.85, 0.82),
  nuzzle: expression('亲近', '闭着眼靠过来，轻轻蹭两下。', 3, 0.62),

  tongue: expression('玩闹', '单眼挤一下，轻轻歪头再回正。', 2.85, 0.74),
  grimace: expression('玩闹', '故意把两只眼睛歪向不同方向。', 2.85, 0.8),
  playingDead: expression('玩闹', '双眼变成叉，侧身一歪，忽然不动。', 3.25, 1.02),
  sneaking: expression('玩闹', '压低身子，悄悄把一只眼睛睁大。', 3.1, 0.95),
  eyeRoll: expression('玩闹', '视线从侧边绕上去，停一拍才回来。', 3, 0.86),
  dizzy: expression('玩闹', '两只圈眼晃了晃，球身慢半拍才停。', 3.6, 0.98),

  drowsy: expression('睡眠', '眼睛快合上了，又努力撑开一次。', 2.65, 0.69),
  yawn: expression('睡眠', '缓缓仰头，眯紧双眼，随后低头。', 3.25, 1.31),
  sleeping: expression('睡眠', '两道柔和的闭眼弧，亮度随呼吸起落。', 4.8, 0.7),
  snore: expression('睡眠', '闭眼轻提两次，再用一口长呼气沉下去。', 3.5, 0.86),
  dreaming: expression('睡眠', '眼角悄悄弯起来，像是梦到了好事。', 4.1, 0.92),
  peeking: expression('睡眠', '一眼费力地睁开，另一眼还睡着。', 2, 1.04),
  snooze: expression('睡眠', '刚要抬眼，整颗球又歪回去了。', 3.6, 0.84),
  startled: expression('睡眠', '双眼突然弹开，球身一颤才稳住。', 2.45, 0.51),
  waking: expression('睡眠', '先开一眼，等另一眼跟上再找你。', 2.5, 0.82),

  spawning: expression('工作', '先亮起两道细光，再把双眼舒展开。', 2.25, 0.76),
  searching: expression('工作', '视线划过一遍，停一下，再往回找。', 3.4, 1.26),
  working: expression('工作', '压住上眼睑，注意力落在手头的事上。', 3.8, 0.91),
  dictating: expression('工作', '双眼一高一低，跟着短句的节拍点头。', 3.5, 0.84),
  writing: expression('工作', '目光从左往右走，到行尾快速折返。', 3.2, 0.58),
  sending: expression('工作', '目光向外追过去，两眼拉开距离。', 2.8, 0.5),
  receiving: expression('工作', '双眼往里收，轻点一下接住消息。', 2.84, 0.84),
  uploading: expression('工作', '双眼拉高，带着整颗球往上一提。', 2.8, 0.76),
  progress: expression('工作', '一道亮光从左向右，慢慢填满双眼。', 2.8, 1.62),
  alerting: expression('工作', '忽然抬眼，再轻点一下，等你注意到。', 3.4, 0.62),
  'powering-down': expression('工作', '双眼收束，停一瞬，光才熄灭。', 2.6, 0.73),

  loading: expression('反馈', '左右眼交替提亮，像在接力。', 3.6, 0.64),
  success: expression('反馈', '放松眼睑，弯起笑眼，轻轻点头。', 3, 0.61),
  warning: expression('反馈', '一眼亮起感叹号，另一眼看着你。', 3, 0.84),
  failure: expression('反馈', '一眼失去信号，另一眼也垂了下去。', 3, 0.9),
  offline: expression('反馈', '眼里的光断开，球身安静地低下来。', 3, 0.82),
  retry: expression('反馈', '两道追光绕回原点，准备再试一次。', 3.45, 0.86),

  orbit: expression('星际', '目光追着一颗看不见的小卫星。', 4.5, 1.28),
  radar: expression('星际', '一眼亮起扫过的扇面，另一眼锁住方向。', 2.35, 0.81),
  charging: expression('星际', '眼底蓄起微光，渐渐充满双眼。', 2.4, 1.23),
  lowPower: expression('星际', '眼皮撑不起来，微光还在慢慢呼吸。', 3.8, 1.19),
  warp: expression('星际', '双眼化作短促的光痕，顺着去势前倾。', 2.7, 0.77),
  jump: expression('星际', '双眼收起后突然睁开，亮环向外散去。', 2.96, 0.65),
  research: expression('星际', '一眼放大观察，另一眼收窄对焦。', 3.3, 0.85),
  overload: expression('星际', '双眼突然绷紧，短短一颤后努力稳住。', 3.1, 0.73),
} satisfies Record<PetState, ReturnType<typeof expression>>

export const states = Object.keys(expressions) as PetState[]

// =============== 连续演出与短动作 ===============
// 说明：连演使用独立节拍，短动作仍由共用时间线取样，不改变陪伴或任务宿主。
export type Clip = readonly [state: PetState, duration: number]
export type Story = {readonly title: string; readonly clips: readonly Clip[]}

export const stories: readonly Story[] = [
  {
    title: '偷看被发现',
    clips: [['sneaking', 1.53], ['surprised', 0.88], ['shy', 2.35], ['happy', 1.69], ['idle', 1.05]],
  },
  {
    title: '再睡一会',
    clips: [['snore', 3.5], ['peeking', 1.78], ['snooze', 1.85], ['sleeping', 1.63]],
  },
  {
    title: '不服气',
    clips: [['suspicious', 1.55], ['disgusted', 1.16], ['speechless', 1.16], ['proud', 1.84], ['tongue', 1.15]],
  },
  {
    title: '终于搞定',
    clips: [['thinking', 1.48], ['working', 1.45], ['failure', 1.08], ['retry', 1.56], ['success', 1.28], ['celebrate', 1.5]],
  },
]

export const actionInfo = {
  blink: {name: '眨眼', note: '快速闭眼，再稍慢一点睁开。', duration: 1.55, sample: .065},
  greet: {name: '打招呼', note: '抬起视线，笑着打个招呼。', duration: 2.5, sample: .44},
  bounce: {name: '弹跳', note: '先下沉蓄力，再向上轻弹。', duration: 1.55, sample: .43},
  spin: {name: '旋转', note: '整个球面转一周，双眼绕到背面再回来。', duration: 1.85, sample: .31},
  burst: {name: '爆发', note: '一小簇光从球体两侧散开。', duration: 1.55, sample: .36},
} satisfies Record<PetAction, {name: string; note: string; duration: number; sample: number}>
