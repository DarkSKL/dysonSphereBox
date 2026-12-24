# DSP-Seed-Finder 本地算法包

本目录保存地图种子查找器所需的预构建 WebAssembly 引擎、TypeScript 封装与校验清单。桌面应用只读取随安装包发布的本地资源，不连接外部种子服务，也不在常规构建中调用 Rust。

## 当前产物与来源

- 固定产物目录名沿用仓库中实际交付的 `frontend/src/packages/DSP-Seed-Finder/`，文件名为实际批次 `dsp_seed_finder.js`、`dsp_seed_finder_bg.wasm`、`dsp_seed_finder.d.ts`、`dsp_seed_finder_bg.wasm.d.ts`；方案文档中的全小写 `dsp-seed-finder/dist/worldgen.*` 为拟议命名，并未用于本批次。
- 上游项目：<https://github.com/DoubleUTH/DSP-Seed-Finder>，Apache-2.0。候选源码提交参考 `49c02c55471cc2343365355da11d63e61dd9d527`，但现有预构建产物未携带可核验的提交/工具链元数据，且其导出与规则能力与参考源码存在差异，因此不将参考提交当作本批次的确定构建来源。
- 真实完整性依据为 `manifest.json` 中逐文件的字节数与 SHA-256，以及 `frontend/tools/seed/verify-package.mjs` 的构建校验。许可证、来源、修改记录与依赖清单位于 `frontend/public/licenses/dsp-seed-finder/`。
- 已按本机 Node 运行验证实际导出签名：默认导出 `init(BufferSource)`；`generate(gameDesc)`；`findStars(gameDesc, rule)` 通过全局 `worldgen.found(result)` 异步回调。批量回调必须始终返回 Promise，解析值为下一个待查种子编号，解析为 `null` 结束循环。

## 能力与限制（以实际产物为准）

- 支持：单种子星系生成；按规则筛选当前种子命中的恒星索引；含首尾区间 `[start, end]` 的分批搜索、暂停/继续/取消、失败保留已确认结果、重试和历史结果浏览。
- 仅支持估算矿量口径：Worker 从原始 `veins` 按 `minGroup * minPatch * minAmount`、`maxGroup * maxPatch * maxAmount`、三组中点和乘积 / 8 汇总。实际产物不包含 `actualVeins` 字段，也不存在 `useActualVeins` 参数，因此界面不提供实际矿量模式，相关数值均标注为估算。
- 实际产物不包含 `HiveCount` 规则，向其传 `HiveCount` 会触发 WASM 异常，因此本包与页面均不提供该规则。界面仅支持 `rules.ts` 白名单内的规则与组合。
- 当前产物原始行星类型使用 `Vocano` 拼写，投影层原样保留；展示标签在页面层转换为中文。
- 原油规则阈值在界面按每秒产量录入，提交前统一乘以 `25000` 转换为内部单位；展示内部值乘 `0.00004` 得到每秒产量。转换只在规则编译时执行一次。
- 全部计算在专用模块 Worker 中进行，页面、仓库与其他主线程模块不得直接导入 `engine.ts`、WASM 文件或 Worker 文件。

## 公开入口

业务代码从本目录 `index.ts` 导入：

```ts
import {
  createSeedEngine,
  parseSeedText,
  formatSeed,
  compileRuleDraft,
  ENGINE_VERSION,
  PROTOCOL_VERSION,
  RULE_VERSION,
} from '../../packages/DSP-Seed-Finder'

const engine = createSeedEngine()
const galaxy = await engine.generate({
  seed: parseSeedText('00000001'),
  starCount: 64,
  resourceMultiplier: 1,
  hiveInitialColonize: 1,
  hiveMaxDensity: 1,
})
const rule = compileRuleDraft({
  combine: 'And',
  conditions: [{kind: 'StarType', starTypes: ['GiantStar']}],
})
const task = engine.findRange({start: 0, end: 63}, galaxy.params, rule, {batchSize: 32})
```

- 引擎默认惰性创建唯一 Worker；初始化超时 10 秒，单查/单批超时 30 秒，结束握手回收超时 5 秒。
- 单查遵循最后提交优先：已有活动单查时，最多保留一个待替换请求；旧待处理请求以 `SUPERSEDED` 拒绝。批量任务进行中拒绝新的单查；单查进行中拒绝启动批量。
- 区间长度上限 1,000,000；命中列表最多保留前 1,000 个种子，命中总数继续统计并设置 `truncated`。
- 暂停等待期间停用批次超时看门狗；恢复时重新计时。取消与故障分别使用 `cancelled`、`failed` 终态，并保留已提交批次覆盖范围。

## 更新与重建步骤

1. 从固定上游提交准备与当前封装兼容的 wasm-bindgen `web` 产物，先在隔离暂存目录编译与测试。
2. 用新产物整体替换四个 `dsp_seed_finder*` 文件，不得只替换 WASM 或手改生成的 JS/声明。
3. 同步更新 `src/version.ts` 的 `ENGINE_VERSION`（规则/协议变化时同步 `RULE_VERSION`/`PROTOCOL_VERSION`）、`manifest.json` 的哈希与来源说明、README 与许可材料。
4. 如上游规则结构变化，同步更新 `src/rules.ts`、`src/engine.ts` 与校验协议；确认不存在能力声明与实际产物不一致。
5. 运行 `cd frontend && npm run build` 与 `node --test tools/seed/verify-package.test.mjs`。构建前校验产物、清单与许可，构建后校验输出 WASM 与许可副本；任何失败均返回非零，禁止使用旧 `dist` 继续发布。
6. 桌面端真机验证单查、筛选、批量暂停/取消、切页回收、断网加载与双架构打包；这些运行态验收不由 Node 校验替代。

## 回退

本包与 `manifest.json`、许可目录、封装源码处于同一仓库提交边界。发布后发现问题时，整体回退到上一份验证通过的提交并重新构建，禁止仅替换二进制或仅回退前端页面。规则版本或引擎版本变化后，页面查询键包含版本号，旧结果不会被静默复用。
