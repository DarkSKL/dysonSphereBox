# 地图种子扫描规则

[返回种子查找](factory-seed-agent.md#种子查找) · [本地产物清单](../frontend/src/packages/DSP-Seed-Finder/manifest.json) · [上游规则定义（c050ff0）](https://github.com/DoubleUTH/DSP-Seed-Finder/blob/c050ff02ac59923ae318e04c613c98ecf92ee9f8/src/transform_rules.rs) · [上游数值比较源码（c050ff0）](https://github.com/DoubleUTH/DSP-Seed-Finder/blob/c050ff02ac59923ae318e04c613c98ecf92ee9f8/src/data/rule.rs)

本文按附件《搜索规则.md》《DSP-rules.json》对照当前客户端。内置 WASM 由对应的上游提交 `c050ff0` 加[桌面适配补丁](../frontend/tools/seed/upstream-c050ff0.patch)构建。客户端接受的规则以[规则校验](../frontend/src/packages/DSP-Seed-Finder/src/rules.ts)和[扫描计划](../frontend/src/packages/DSP-Seed-Finder/src/search-plan.ts)为准。

## 扫描参数

| 参数 | 当前客户端范围 | 新建页面默认 |
| --- | --- | --- |
| 起止种子 `start` / `end` | `00000000`–`99999999`，包含首尾，起点不得大于终点 | 全区间 |
| 恒星数 `starCount` | `32`–`64` 的整数 | `64` |
| 资源倍率 `resourceMultiplier` | `0.1`（极少）、`0.5`、`0.8`、`1`、`1.5`、`2`、`3`、`5`、`8`、`100`（无限资源） | `1` |
| 黑雾初始占领率 `hiveInitialColonize` | `0.01`、`0.25`、`0.5`、`0.75`、`1`、`1.5`、`2`；`1` 表示 `100%` | `1` |
| 黑雾巢穴最大密度 `hiveMaxDensity` | `1`、`1.5`、`2`、`2.5`、`3` 倍 | `1` |

页面和 AI 的区间扫描共用本地引擎。页面支持连续区间与指定种子列表，两者均可保存、暂停和续搜。旧引擎的档案可查看并导出历史命中；使用新版引擎时需新建搜索，避免混用两版结果。AI 的返回数量和提前停搜参数另见[种子工具契约](../service/system/seed_contracts.go)。

## 条件如何组合

- **编辑器结构**：条件集和星系统计组都使用两层列表，块与块之间是「与」，每块内的多行是「或」。在块内点击「添加或规则」只向该块增加一行，点击「添加与规则」新建一个必须同时满足的块；不会创建第三层嵌套。旧规则若可等价展开则转为这种结构，展开后超过条数上限的复杂旧式规则保留只读原式，可清空后重填。
- **找恒星**：对每个恒星系独立判断；每个「与」块的所有「或」行中至少一行成立，且所有块都成立。恒星系内的「有水世界」「有可燃冰」「有潮汐锁定」可以由不同的行星分别满足。
- **找星系**：每个「或」行分别统计满足其条件集的恒星系，同一恒星可计入多行；同一块满足任一行即可，所有块必须同时满足。页面最多 16 个统计行，每行数量比较使用 `Eq` / `Gte` / `Lte`，数量为 `0` 到本次生成的恒星总数。点击统计行的「此条件集」打开该行的条件集编辑器，添加方式与恒星条件集一致。
- **普通数值条件**：支持 `Eq`、`Neq`、`Lt`、`Lte`、`Gt`、`Gte`、`Between`、`NotBetween`。区间内包含端点，区间外排除端点。引擎使用 `{type, value}`，区间的 `value` 为 `[min, max]`；页面草稿使用 `min` 和 `max` 字段。

## 基础条件参数

以下是引擎 JSON 字段，所有规则都需要 `type`。页面草稿字段有时不同，例如 `starTypes`、`spectrs` 和 `iceMode`。

| 条件 | 额外字段与口径 |
| --- | --- |
| `Birth` 出生恒星系 | 无额外字段。 |
| `StarType` 恒星类型 | `starType` 为非空数组；可选 `MainSeqStar`、`GiantStar`、`WhiteDwarf`、`NeutronStar`、`BlackHole`，任一匹配即可。 |
| `Spectr` 光谱 | `spectr` 为非空数组；可选 `O/B/A/F/G/K/M/X`，任一匹配即可。 |
| `Luminosity` 光度、`DysonRadius` 戴森球半径 | `condition`；光度以 L 表示，戴森球半径以米表示。 |
| `BirthDistance` 出生地距离 | `condition`，单位光年。 |
| `XDistance` 黑洞/中子星距离 | `all`（`true` 全部、`false` 任一）和距离 `condition`（光年）；不含白矮星。目标恰好是被筛的黑洞或中子星时，自身距离 `0` 会参与比较。 |
| `SpectrDistance` 周围恒星 | `spectr` 是单个字符串，另有 `countCondition` 与 `distanceCondition`（光年）。排除当前恒星。数量和距离分别支持全部八种数值比较；数量须为非负整数，距离须为非负数。 |
| `PlanetCount` 行星数 | `excludeGiant`、`condition`。计入卫星；排除巨行星时，其卫星仍计入。 |
| `SatelliteCount` 卫星数、`TidalLockCount` 潮汐锁定数 | `condition`。统计整个恒星系的卫星或完全同步锁定行星；多颗卫星可分属不同母行星。 |
| `PlanetInDysonCount` 球内行星数 | `includeGiant`、`condition`；是否纳入巨行星需显式指定。 |
| `GasCount` 巨行星数 | `condition`、可选 `ice`；省略 `ice` 表示合计，`false` 仅气态、`true` 仅冰巨星。导入时会将上游示例的 `ice: null` 规范为省略。 |
| `ThemeId` 行星主题 | `themeIds` 为 `1`–`25` 的非空数组，默认任一主题存在即命中；`negate: true` 要求该恒星系不存在任何所选主题。沿用客户端名称，主题 `7` 为「灰烬冻土」、主题 `20` 为「猩红冰湖」。 |
| `OceanType` 海洋类型 | `oceanType`：无海洋 `0`、冰 `-2`、熔岩 `-1`、水 `1000`、硫酸 `1116`。 |
| `GasRate` 气体采集速率 | `gasType`：氢 `1120`、重氢 `1121`、可燃冰 `1011`；`condition` 比较恒星系合计速率（`/s`）。 |
| `AverageVeinAmount` 恒星系估算矿量 | `vein`、`condition`。先估算每颗行星的矿量，再按恒星系求和。保留旧规则名称以兼容已有档案。 |
| `VeinAmount` 恒星系模拟矿量 | `vein`、`useActual`、`condition`。`useActual: true` 运行上游矿脉模拟并按恒星系合计；`false` 等价于估算规则。两种矿量规则都支持[14 个矿种](../frontend/src/packages/DSP-Seed-Finder/src/types.ts)，原油输入为 `/s`，转换为引擎阈值时乘 `25,000`。 |
| `HiveCount` 黑雾巢穴数量 | `initial: true` 统计初始巢穴，`false` 统计最大巢穴；`condition` 使用非负整数阈值。 |

下面是可在「找星系」导入的引擎规则：至少两颗光度大于等于 `2 L` 的 O 型或 B 型恒星。

```json
{
  "type": "Composite",
  "condition": {"type": "Gte", "value": 2},
  "rule": {
    "type": "And",
    "rules": [
      {"type": "Spectr", "spectr": ["O", "B"]},
      {"type": "Luminosity", "condition": {"type": "Gte", "value": 2}}
    ]
  }
}
```

## 导入与导出

- **指定种子列表**：可多选 UTF-8 的 TXT、CSV 或 TSV，文件合计最多 10 MiB，去重后最多 100 万颗种子。TXT 每行一个种子，CSV/TSV 使用第一列，可有 `seed`、`种子` 等表头。校验失败会指出文件及行号并保留原草稿。导出当前列表、导出命中结果均为逐行八位种子的 TXT；导出命中结果包含已保存的全部结果而不限于当前页。
- **规则 JSON**：支持客户端导出的 `dsbox-seed-rules-v1`、单个引擎规则对象，以及附件格式中对应「找恒星」或「找星系」的 `engineStarRule` / `engineGalaxyRule`。只替换规则草稿；不会自动改动范围、生成参数或保存档案。引擎 JSON 中的原油阈值已换算成内部单位，导入时还原为页面 `/s`，再次执行时只换算一次。附件中的 `simpleRules` 是独立示例合集，不作为一条组合规则执行。

## 本地样例核对

用升级后的随包 WASM 运行 `12345678`、64 颗恒星、1 倍资源、初始占领率 100%、最大密度 1 倍：初始巢穴数 ≥ 1 的恒星系有 31 个，含水世界的恒星系有 1 个、排除水世界后有 63 个。出生恒星系第一颗行星的铁矿模拟量为 `22,304,726`，与该行星的估算量 `21,780,000` 不同。模拟可用于筛选，星系查看仍展示估算资源数据；这些数值未与游戏实机对照。
