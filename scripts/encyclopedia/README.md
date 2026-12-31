# 客户端游戏图鉴

在 `client/` 运行。已在 Windows、Python 3.14.4、UnityPy 1.25.4、Pillow 12.2.0 和 TypeTreeGeneratorAPI 0.0.10 上验证。脚本只读取 Steam 原版安装资源。客户端运行和日常构建均直接使用已经生成的文件。

```powershell
$game = '<Steam 库目录>/steamapps/common/Dyson Sphere Program'
$env:PYTHONUTF8 = '1'
$env:PYTHONDONTWRITEBYTECODE = '1'
python -B scripts/encyclopedia/generate.py --game-dir "$game"
```

- 追加 `--check` 逐字节核对生成结果，发现差异时返回非零退出码，保留现有文件。
- 追加 `--dump-dir "<完整提取目录>"` 只读复用原型、译文、图标和 `power.json`。生成器会核对本机原型、两种语言的译文和每张图标的像素。省略该参数时自动在临时目录运行 `scripts/quant/extract-vanilla.py` 与 `scripts/factory/extract-statistics-facts.py`。
- 输出为 `frontend/src/data/encyclopedia/` 下的五种实体分片、`achievements.json`、`manifest.json` 和 `frontend/public/encyclopedia-icons/icons.webp`。分类图标独立维护。

## 更新原版版本

1. 核对游戏版本、Steam 构建号、资源和四份语言文件的 SHA-256，更新 `source-lock.json`。清单的 `generatedAt` 使用首次核实的快照时间 `snapshotAt`。核对新版 `Assembly-CSharp.dll` 中的设备和成就规则后，同步更新 `equipment.py` 的 `_ASSEMBLY_SHA256` 与 `achievements.py` 的 `ASSEMBLY_SHA256`。
2. 按游戏 ID 核对 `item-ids.json`、`technology-ids.json`、独立配方链接和成就关联。物品的 `cell` 是图集从左到右、从上到下的零基格号，每行 23 格。蓝图绘制依赖现有格位，量化工具另占用第 520 格。
3. 更新时复核采集来源、分馏编码、科技等级与消耗公式、基础配方集合、设备和成就规则。生成后用 `--check` 复验。只有游戏实际存在的配方进入配方分片，方向相反的研究用途和配方前置由生成器补齐。

历史链接和图集格位沿用旧图鉴的兼容标识。原始标识来自 [FactorioLab DSP](https://github.com/factoriolab/factoriolab/tree/d3a6e0eeb98a415a85ed544ee66ff7b8cde1810f/public/data/dsp)，对应许可见 [LICENSE-FactorioLab.txt](./LICENSE-FactorioLab.txt)。当前属性、配方、研究数据、文本和实体图片均来自本机原版。
