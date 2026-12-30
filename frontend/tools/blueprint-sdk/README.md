# 蓝图建造 · 接入说明 v1

在解压目录运行 `node serve.mjs`，打开 [本机嵌入示例](http://127.0.0.1:61427/)。端口被占用时可用 `node serve.mjs 61500`。服务器只监听本机。也可以把目录直接放到自己的静态站点。示例没有外部依赖。

- `blueprint-builder.html` 是完整编辑器，包含模型、图鉴和游戏码编解码器，可单独双击使用。
- `builder-client.js` 提供 iframe 连接，`builder-client.d.ts` 包含每条命令、参数、返回值、事件和错误类型。
- `index.html` 与 `example.js` 展示了宿主页双向编辑物流站、切换动画、注入读数、订阅变化及保存文件的方式。

## 连接编辑器

```html
<iframe id="builder" title="蓝图建造" src="./blueprint-builder.html?embed=1"
  style="width:100%;height:80vh;border:0" allow="fullscreen"></iframe>
<script type="module">
  import {connectBuilder} from './builder-client.js'
  const api = await connectBuilder(document.querySelector('#builder'))
  const off = api.on('change', event => console.log(event.label, event.revision))
  const state = await api.call('project.new', {example:'station'})
  await api.call('ui.open', {panel:'entity', id:2, inventory:true})
  console.log(await api.call('station.get', {id:2}))
  console.log(api.version, api.commands, api.events)
  window.addEventListener('pagehide', () => { off(); api.close() }, {once:true})
</script>
```

握手仅接受直接父页。默认要求双方同源，协议、主机和端口都要相同。跨源部署时，在构建编辑器时将 `VITE_BLUEPRINT_HOST_ORIGIN` 设为额外信任的完整 HTTP(S) 来源，例如 `https://box.example.org`，不带路径、尾斜线和通配符。`file:` 和匿名来源不能建立消息通道。每个 iframe 同时接受一个连接，重连会释放旧订阅。所有请求与订阅都走独立 MessagePort。

原生 WebView 可以直接加载 `blueprint-builder.html?embed=1`，等待 window 的 `dyson-blueprint-builder` 事件，或者先检查 `window.DysonBlueprintBuilder` 是否已存在。拿到对象后等待 `await api.ready`。嵌入已有 Vue 页面时可经 `BuilderWorkspace` 组件 ref 的 `api` 访问同一接口，传入 `isolated` 开启会话隔离。保留了原有桌面打开蓝图的入口。

所有 iframe 和带 `?embed=1` 的页面启动为空白工程，每个实例只使用自己的内存，不读取也不覆盖普通窗口的自动存档、偏好和快捷栏。`project.save` 在隔离模式下只保存会话版本，刷新或关闭前请让宿主持久化 `project.file` 或 `project.export` 的结果。普通顶层页面仍使用本地工程库。

## 蓝图设置和动画

```js
await api.call('ui.open', {panel:'file', tab:'cover'})
const project = await api.call('project.set', {
  name:'磁线圈组装 · 360',
  description:'输入铁块、铜块与磁铁。',
  cover:{icons:[1101,1104,1301,2303,1202],layout:50}
})
console.log(project.cover, project.customCover)
await api.call('settings.set', {uiAnimations:false, animations:true, enhancements:true})
const {rows} = await api.call('entity.list', {item:2003})
if (rows.length) await api.call('entity.display', {ids:[rows[0].id], patch:{animations:false}})
```

封面可放 1–5 个互不重复的物品 ID。`layout` 留空时按图标数量自动选择。传 `cover:{icons:[]}` 清空，`cover:null` 恢复导入时的原图。原图中的非物品信号、空槽和未知布局在未改封面时保留。名称、说明与封面支持一起撤销。名称最多 100 字，说明最多 1000 字。界面里点已有图标可以换位，右键删除，或按当前净产出取前五项。

- `uiAnimations` 影响窗口、标签、货位刻度和电量变化。初始值遵循系统减少动态效果的偏好。
- `animations` 控制建筑和传送带动画，`enhancements` 控制额外视觉效果。`entity.display` 可对一组建筑分别开关动画、视觉增强和标记。关闭全局开关会保留单体配置。
- `settings.set` 改当前编辑器偏好。单体显示设置随工程保存。以上偏好与显示设置都不会写入游戏码。
- `ui.open` 可直接打开 `{panel:'entity',id:2,stationTab:'ports'}` 的端口设置或 `{panel:'entity',id:2,stationTab:'settings'}` 的仓储和充能设置。物品清单在宽屏并排，窄屏可用 E 切换。

## 读取分拣器接驳状态

打开[分拣器练习](http://127.0.0.1:61427/?example=sorter)，点击量子化工厂靠近传送带一侧的白色槽位。青色框锁定第一次点击的位置，浅绿色圆点提示附近可达的设备槽和传送带位置。再点传送带完成接驳。按 R 对调取货、卸货角色，按 Tab 轮换多产物过滤，右键退回上一步。示例在独立会话中运行。

```js
await api.call('project.new', {example: 'sorter'})
function display(tool) {
  const s = tool.sorter
  if (!s) return
  const {phase, first, target, reversed, filter, reason} = s
  const input = reversed ? target : first
  const output = reversed ? first : target
  if (phase === 'ready') console.log({input, output, filter})
  if (phase === 'blocked') console.log(reason)
}
const stop = api.on('tool', display)
display(await api.call('tool.get'))
// 宿主退出这个界面时调用 stop()
```

- `tool.get`、`editor.state.tool` 与 `tool` 事件共用同一份状态。仅在分拣器模式下提供 `sorter`。相机转动时，端口和设置不变就不重复通知。
- `phase` 依次可为 `free` 待选、`aim` 瞄准或改选、`locked` 已选首端、`ready` 可提交、`blocked` 冲突。只有 `ready` 表示预览通过，实际建造后再读 `change`。
- `first` 是首端，`target` 是当前指向的端口。两者可为空，也可在指针停留时相同。端口的 `id` 为建筑编号，`slot` 从 0 开始，传送带为 −1。按 R 后 `reversed` 改变，端点保留点击顺序。`filter` 为生效的物品编号，0 表示无过滤。
- 在几种分拣器之间切换会保留首端。要彻底退出，调用 `api.call('tool.set', {mode:'select'})`。鼠标预览和切换型号不会写入蓝图。

## 修改物流站

```js
const {revision} = await api.call('editor.state')
const station = await api.call('station.update', {
  id: 2,
  patch: {
    storage: [
      {slot:0, itemId:1101, local:'supply', max:5000, keep:true},
      {slot:1, itemId:1104, local:'demand', max:1400}
    ],
    chargePower:12000000, storageBonus:0, pilerLevel:4, pilerCount:3
  }
}, {ifRevision:revision})
console.log(station.storage, station.effectiveStack, station.ports)
```

槽位和端口从 0 开始。物品 ID 为 0 表示清空。供需用 `supply`、`demand` 或 `none`。星际站额外支持 `remote` 和 `includeOrbitCollector`。货位上限以 100 为步长。只改仓容科技不会覆盖已有上限。界面中可拖动、用方向键或点击读数输入，点 MAX 设为当前规划仓容。

充能功率单位为 W。行星站为 6 至 60 MW，步长 0.6 MW。星际站为 30 至 300 MW，步长 3 MW。`pilerCount` 为 0 表示跟随科技，1 至 4 指定原生输出层数。`pilerLevel` 为 1 至 4，`storageBonus` 为 0 至 10000，步长 500，这两项仅用于工程试算。输出过滤用 `ports:[{slot:10,filter:2}]`，表示第 11 号输出口取第二栏，filter 为 0 取消过滤。只有接了输出带的端口才能设过滤。单次 station.update 全部校验通过后才一次性提交，支持一次撤销。

```js
await api.call('station.telemetry', {id:2, reading:{
  powered:true, energy:132000000, capacity:240000000,
  storage:[{slot:1,itemId:1104,current:830,transit:-160}]
}})
await api.call('station.telemetry', {id:2, reading:null})
```

读数由宿主提供，示例数字仅用于演示。每次传入一份快照，能量单位为 J，负在途表示待出库。读数缺失时显示横线，供电状态回退到工程电网试算。更换物品时清除对应读数，删除站点或换图也会自动清理。读数不产生撤销记录，不写入工程、游戏蓝图或已绑定的文件。编辑器不会连接正在运行的游戏进程。

## 读取与修改建筑

`entity.get` 返回 `filter` 和对应的 `device`。`entity.configure` 可在一次调用中改多个字段，任何一个参数无效都会取消整次修改。`params` 是只读快照。传送带标记、分拣器、配送器、监测器或分流器用顶层 `filter` 指定物品，0 表示清除。下面的示例只修改找到的第一座小型储物仓。

```js
const [store] = (await api.call('entity.list',{item:2101,limit:1})).rows
if (store) {
  const {device} = await api.call('entity.configure', {
    id:store.id, patch:{device:{
      kind:'storage', automatedSlots:24,
      filters:[{slot:0,itemId:1101},{slot:1,itemId:0}]
    }}
  })
  console.log(device)
}
```

| device.kind | 可修改字段 |
| --- | --- |
| belt | `markerCount` 设置标记数值。`lineStack` 按 1–4 层设置整条带线，遇汇流停止，null 恢复自动。手动层数只随工程保存。 |
| splitter | `priorityInput` 和 `priorityOutput` 指定已接带的对应端口，null 取消优先。设置输出过滤前需有优先输出口。 |
| storage | `automatedSlots` 设置自动化可用格。`filters` 只改传入的格子，itemId 为 0 清除。 |
| base | 除仓储字段外，支持 `chargePower`、`collect`、`combat`、`rebuild`，分别对应充能功率、自动拾取、允许战斗和自动重建。 |
| tank | `allowInput` 与 `allowOutput` 分别允许输入和输出。 |
| distributor | `warehouse` 依次为仓储、供应、需求。`delivery` 依次为无、回收、双向、供应。两者均从 0 开始。`chargePower` 单位 W。 |
| monitor | `amount` 目标件数，步长 0.1。`seconds` 为周期秒数。`compare` 按 =、≠、≥、≤、>、< 排序。`alarm` 依次为关闭、达标、未达标。`sandbox` 依次为关闭、生成、消耗。选项均从 0 开始。 |
| ejector | `orbit` 轨道号 0–20，`boost` 增效开关。 |
| beacon | `text` 信标文字，最多 128 字。 |

对生产设备传 `patch:{target:45,matchTarget:true}` 可按每分钟 45 件主产物反算负荷。超过单机产能时保留目标，负荷封顶 100%，`capacity.machines` 返回所需台数。指定匹配负荷时请省略 `utilization`。`alarm` 控制工程中的建筑警报。发电设施的 `power` 是规划功率，单位 W，设为 null 则恢复图鉴值。射线接收站须处于发电模式。变更这些规划不改变游戏中的建筑运行状态。

## 编辑、预检与导出

```js
await api.call('project.new')
const p = await api.call('grid.fromDegrees', {longitude:120,latitude:82.8})
const request = {item:2205,at:{x:p.x,y:p.y}}
const check = await api.call('entity.place', {...request,preview:true})
if (check.valid) {
  const result = await api.call('entity.place', request, {ifRevision:check.revision})
  if (result.committed) await api.call('view.focus', {ids:result.created})
}
const code = await api.call('blueprint.export')
const file = await api.call('project.file')
const checkFile = await api.call('project.validate',{data:file})
console.log(code.slice(0,10), file.type, checkFile.count)
```

所有命令返回 Promise。可在第三个参数传 `{ifRevision}`。同一实例的请求顺序执行，版本在实际执行前核对。冲突会以 `CONFLICT` 拒绝，先刷新再决定要改哪些字段。参数错误、未知命令、读写繁忙、未激活和销毁等分别返回 `INVALID`、`UNKNOWN`、`BUSY`、`INACTIVE` 和 `DISPOSED`。客户端等待握手默认 30 秒，等待结果默认 120 秒，支持传入毫秒单位的 `timeout` 和 `callTimeout`。超时后先查当前状态，避免重复建造。

- `editor.state` 读取工程、单调递增的版本号、选区、窗口、相机、工具和性能。`history.undo/redo` 对宿主和手工修改使用同一份历史。
- `project.new/open/validate/set/export/file/save` 管理工程。示例键为 new、line、connect、ramp、station、polar。open 和 validate 支持游戏码、工程 JSON、File 或 Blob。validate 只解析。set 改名称、说明与封面，export 返回完整工程 JSON，file 返回普通或 gzip 压缩的工程 Blob。
- `blueprint.export` 返回可写入 .txt 的游戏蓝图字符串，传 `{selection:true}` 导出当前选区。工程保留摄像机、动画覆盖、产能规划与科技假设。原生游戏码只包含游戏支持的设置。`sync.status/flush` 查询状态并刷新已经确认绑定的整图，返回值以 phase 为准。文件选择、覆盖确认和权限仍由用户在编辑器中操作，接口不返回路径。
- `catalog.buildings/items/recipes` 读取本机图鉴。`entity.list` 按物品或选区过滤，每页最多 500 个，`entity.get/ports` 查设备与接驳口。`entity.configure` 改配方、喷涂、加速、利用率、产量目标、燃料等。利用率 0 至 1，目标为每分钟产量。`entity.copySettings/display` 按 ID 集合应用配置或单体显示覆盖。
- `entity.place/upgrade/reverse/delete`、`belt.build`、`sorter.connect` 共用施工预检。`preview:true` 只试排。检查返回的 valid、error 和 committed，实际新编号读 created。槽位用 `{id,slot}`，分拣器的带端槽位为 -1，铺带接已有带用 `{belt:id}`。跨越高度时指定终点 h。
- `selection.get/set` 和 `tool.get/set` 控制选区与建造工具。`view.get/set/focus/globe/settle/capture` 控制相机与不含面板的 PNG 截图。settle 等待取景内的模型、相机和画布完成更新，默认最多等 15 秒。capture 已含这一步。相机设置返回目标姿态，传 instant 为 true 可立即定位。`grid.snap/fromDegrees/pick/project` 提供吸附、经纬度转换与屏幕投影。赤道每格 0.36°，x 东正、y 北正，h 为高度层。屏幕坐标相对于画布左上角，单位是 CSS 像素。
- `stats.production/inspect` 返回产能台账与分帧检查结果，功率单位 W，物流量为件/分钟。`settings.get/set` 读写全局画面与交互偏好。uiAnimations 控制界面动效，animations 控制建筑动画，enhancements 控制视觉增强。`ui.open` 打开设置、生产统计、工程管理或建筑窗口，panel 为 none 时关闭。
- `api.on(name, callback)` 返回取消订阅函数。事件有 change、selection、camera、tool、panel、settings、sync、resize、telemetry。订阅后按需读一次初始状态。返回值为副本，修改副本不会改动编辑器。
- `change.affected` 列出本次变更和相邻端点的 `{id,from,to}`。from 和 to 是变更前后的物品 ID，新增时 from 为 0，删除时 to 为 0。仅改蓝图信息时数组为空。换图或受影响对象超过 256 个时为 null，宿主可重新分页读取。`change.displayOnly` 标识只改显示的事务。
