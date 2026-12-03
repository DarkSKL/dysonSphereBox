# 量化产线与蓝图工作流回归

在应用根目录构建后运行。工具直接调用 `quant.Solve` 和 `build.Generate`，复用原版数据集和公开 YAML 工作流。运行无需桌面前端或游戏。

```powershell
$exe = Join-Path $env:TEMP 'blueprint-workflow-regression.exe'
$report = Join-Path $env:TEMP 'blueprint-workflow-current.jsonl'
go build -o $exe ./cmd/blueprint-workflow-regression
& $exe -seed 20261202 -timeout 20s -label current -output $report
```

每组用相同的量化、带宽、设备和塔种配置运行普通与超密度各一次，共 60 条记录。十类产线分别在小、中、大三个规模抽样，覆盖冶炼和装配、原油联产、化工、对撞机、研究站、原料外供和多目标。产量、目标顺序及部分设备设置由固定种子生成。普通模式使用自动球面落点，超密度使用赤道选区，两种模式均允许相邻纬带。`-from 11 -to 11` 可重放单组。样本在运行前确定，失败及超时均写入报告。固定种子保证输入可重放，搜索预算可能影响获选布局。

使用 `-suite mixed` 可抽取 60 种不同主产物。四种公开物流模式各占 15 组，普通和超密度各占 30 组。超密度从全部 27 个建造位置洗牌取样，普通覆盖自动球面和兼容平面。每组独立抽取速率、设备和供应方式，并组合供电设施、缓存、监测器、星际塔补充翘曲器、加速或额外产出。每条记录包含原始请求，其中 `quant.targets` 使用件/分钟。

```powershell
& $exe -suite mixed -seed 20261203 -timeout 30s -output mixed.jsonl
& $exe -suite mixed -seed 20261203 -from 20 -to 20 -timeout 30s
```

`generateMs` 是调用蓝图生成入口的墙钟时间，`totalMs` 还包括量化与发布后核验。跨版本比较应固定种子、候选并发和时限并核对输入。面积可比较 `gridLayout.rectangleAreaGrid2` 和 `gridLayout.rectangleUtilization`，分别为各有实体区域的紧致投影矩形面积之和，以及占用格并集占该面积的比例。单个区域的宽高在 `gridLayout.areas` 中。球面物理长宽比及对应形状上限见 `envelopeAspectRatio` 和 `shapeAspectLimit`。

每条 JSONL 记录保存完整输入及可用的量化、生成和核验结果。成功需要严格校验蓝图 MD5F，核对最终实体、物流塔原型及数量，复核球面硬规则，并以解码实体的设备、配方与台数重算每条产线的额定能力。`envelopeAreaGrid2` 是各蓝图区域包络格面积之和，`occupiedAreaGrid2` 是最终设施及线路投影的占地近似，`buildingFootprintAreaGrid2` 是固定设施投影的占地近似。`envelopeAspectRatio` 对应引擎从最终实体得到的物理包络比例。`engineValidationMs` 是引擎按阶段记录的累计核验时间，`verifyMs` 是生成返回后严格解码及独立核对的墙钟时间。工具测量离线数值规则与配置额定能力。

`inputCapacityMs` 从 `input.validate-production@1` 开始计时，到首个 `input.compose-transport@1` 完成为止，涵盖物料、设备端口、档位试算和运输准备。生成成功样本还须在 10 秒内完成该阶段。

对照旧版本时，在应用根目录执行以下命令。`$revision` 指定待比较的提交，`$source` 指向从该提交提取的独立源码。

```powershell
$revision = '005aed79254e2cafb18c559be5ed181a324096ab'
$source = Join-Path $env:TEMP ("blueprint-workflow-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $source | Out-Null
$archive = Join-Path $source 'head.tar'
git archive -o $archive $revision
tar -xf $archive -C $source
Copy-Item cmd/blueprint-workflow-regression (Join-Path $source 'cmd') -Recurse
Push-Location $source
try {
    go build -o baseline.exe ./cmd/blueprint-workflow-regression
    if ($LASTEXITCODE -eq 0) {
        .\baseline.exe -seed 20261202 -timeout 20s -label $revision -output baseline.jsonl
    }
} finally {
    Pop-Location
}
```

两次运行使用相同的种子、超时、候选并发和机器环境。按 `input.case` 与 `input.density` 配对，核对输入及 `planId`，对照成功状态、失败详情、塔数、占地与计时。退出码 `0` 表示所有运行项通过，`1` 表示至少一项失败，`2` 表示工具参数或报告写入错误。
