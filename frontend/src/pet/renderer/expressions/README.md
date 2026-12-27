# 小球表情维护

新增普通表情只需修改注册表和一个分类文件。预览页按 [catalog.ts](../catalog.ts) 中的 `stateLabels` 顺序列出所有表情。

## 示例：新增「不安」

1. 在 `stateLabels` 中加入 `uneasy: '不安',`。标识同时用于业务指令和桌面同步，发布后应保持稳定。
2. 在 [emotion.ts](emotion.ts) 的 `emotion` 对象内添加以下方法。

```ts
uneasy({ p, both, lids, breathe, go }) {
  const settle = go(.08, .48)
  both(.26, .48 + .014 * breathe)
  lids(.12 * settle, -.11 * settle)
  p.lift -= .04 * settle
  p.roll += .06 * settle
},
```

3. 根据需要在注册表中调整行为。默认支持自动眨眼和视线跟随。`OWN_BLINK` 适用于自带眨眼或笑眼的表情，`STILL_EYES` 适用于固定视线且不眨眼的状态。只有希望随机出现时才加入 `COMPANION_STATES`。陪伴池会排除上次表情和冷却中的好奇，需保留足够候选。
4. 在 frontend 目录运行 `npm run build`，再从「游戏设置 → 悬浮宠物 → 表情预览与调试」搜索标识。检查重播、视线、眨眼、不同尺寸和日夜主题，最后切换到其他表情检查过渡。

## 文件分工

| 文件 | 内容 |
| --- | --- |
| [emotion.ts](emotion.ts) | 情绪反应，如开心、害羞、生气 |
| [daily.ts](daily.ts) | 待机、好奇、无聊、玩耍、哼唱 |
| [sleep.ts](sleep.ts) | 睡眠、做梦、唤醒与赖床 |
| [mischief.ts](mischief.ts) | 吐舌、鬼脸、装死、偷看、翻白眼、晕圈 |
| [affection.ts](affection.ts) | 贴贴、撒娇、脸红、比心、蹭蹭 |
| [feedback.ts](feedback.ts) | 成功、失败、警告、加载、断网、重试 |
| [dyson.ts](dyson.ts) | 充能、缺电、曲速、跃迁、研究、过载 |
| [orb-marks.ts](../orb-marks.ts) | 静态预览也需要显示的点阵标记，如爱心、能量条、螺旋眼 |
| [working.ts](working.ts) | 倾听、思考、任务和通信 |
| [special.ts](special.ts) | 庆祝、出现、关机和仪表状态 |
| [context.ts](context.ts) | 基础姿态、眼型和时间函数 |
| [index.ts](index.ts) | 汇总分类，编译时检查是否覆盖全部 PetState |

每个标识只在一个分类实现。增加整个分类时才需要修改汇总文件。方法只修改本帧的姿态 p 和双眼 l、r。t 从进入表情时开始计秒，time 连续计秒，gaze 是水平视线。不要在方法里开启计时器或保存跨帧状态。

自动切换与短动作由 [timeline.ts](../timeline.ts) 调度，姿态混合和主动入睡由 [orb-motion.ts](../orb-motion.ts) 处理。新增眼型、装饰或信号时分别查看 [orb-eyes.ts](../orb-eyes.ts)、[orb-effects.ts](../orb-effects.ts) 和 [orb-signals.ts](../orb-signals.ts)。
