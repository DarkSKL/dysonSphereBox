# 前端架构

[返回目录](README.md) · [后端与数据](backend.md)

## 启动与页面生命周期

[`frontend/src/main.ts`](../frontend/src/main.ts) 在挂载前安装诊断和文件拖放保护，注册账号、通知、模组、社区缓存与悬浮窗命令的监听。随后装载共享 `queryClient` 与 Router，再异步恢复账号。开发热更新会释放这些监听。

[`router.ts`](../frontend/src/router.ts) 使用 hash 路由、`src/pages` 自动路由及旧共创链接重定向。[`App.vue`](../frontend/src/App.vue) 按路由元数据与工作区选择布局及缓存策略，使用 `RouterView` 插槽的 `route` 来决定组件身份：工作区页面按 `route.path`，其他页面依 `meta.keepAlive` 与 `route.fullPath`。缓存页重新激活时需要重新核对外部状态；路由卸载或热更新时释放不再使用的监听、定时器和计算资源。

| 页面入口 | 关联实现 |
| --- | --- |
| [`pages/dysonSphere`](../frontend/src/pages/dysonSphere/) | 游戏设置、模组市场、资源、蓝图工作台、图鉴、种子、开服、联机入口 |
| [`pages/community`](../frontend/src/pages/community/) | 社区首页、论坛、资源市场、反馈、资料、活动详情、工作室与联机 |
| [`pages/system`](../frontend/src/pages/system/) | 全局设置、仪表盘、运行日志、关于和鸣谢 |
| [主控对话](../frontend/src/pages/dysonSphere/control/chat.vue) | 版本化聊天、游戏审批、共享黑板及模型分工 |

## 状态、桥接与组件分工

| 目录或入口 | 分工 |
| --- | --- |
| [`src/components`](../frontend/src/components/) 与 [`src/layouts`](../frontend/src/layouts/) | 可复用展示、布局、导航与窗口外壳 |
| [`src/composables`](../frontend/src/composables/) | 页面编排、生命周期、响应式状态、事件订阅；跨页状态需看是否定义在模块作用域 |
| [`src/services`](../frontend/src/services/) | 共享 Wails 调用包装、查询 repository、进度与缓存同步、文件拖放、原生种子服务封装 |
| [悬浮页](../frontend/src/pet/) | 独立渲染球体与卡片，通过白名单上报命令，复用主控的显示规则 |
| [`src/types`](../frontend/src/types/) 与 [`frontend/wailsjs`](../frontend/wailsjs/) | 手写领域类型与生成的 Go 方法/DTO/runtime 桥接文件 |
| [`style.scss`](../frontend/src/style.scss)、[`App.vue`](../frontend/src/App.vue) | 全局样式和主题变量、Naive UI 主题配置；主题由 [`useThemeMode`](../frontend/src/composables/useThemeMode.ts) 同步到 `html[data-theme]` 与系统配置 |

典型读取链为「页面或 composable → repository → 生成的 Wails 方法 → Go 服务」。远端列表和详情常经 [`services/query.ts`](../frontend/src/services/query.ts) 中的共享查询客户端；[`community-cache-updates.ts`](../frontend/src/services/community/community-cache-updates.ts) 消费后端缓存更新通知，按作用域刷新。活跃模组任务由 [`mod-operation-repository.ts`](../frontend/src/services/dysonSphere/mod/mod-operation-repository.ts) 融合事件和快照，再供 [`useModPageState.ts`](../frontend/src/composables/dysonSphere/useModPageState.ts) 等页面逻辑消费。

## 主控和独立悬浮窗

主窗通过 [useGameControl](../frontend/src/composables/agent/useGameControl.ts) 读取同一游戏桥的快照、注册表、当前聊天的审批记录和黑板，接收 Wails 事件。切换到免确认档位需要明确确认。审批卡片只向后端提交原操作号。[聊天会话](../frontend/src/composables/agent/useChat.ts) 按 `generation` 和 `revision` 合并文本与终态，首屏、切换或丢序时才回读快照。停用页面时撤销订阅并清除活动会话。

[主窗桥状态提示](../frontend/src/components/dysonSphere/control/game-controls.vue) 和 [悬浮监控卡](../frontend/src/pet/tools/monitor-card.vue) 共用 [显示规则](../frontend/src/services/game-display.ts)。协商运行时遥测后，位置摘要优先显示星球名，若处于太空则显示“星系 A”等恒星位置，没有恒星名时显示“太空”。旧桥仅有星球编号时仍可定位。读数缺失显示空缺，不能把未协商遥测当作无警报。

[SurfaceHub](../service/system/petoverlay/surface.go) 把同源变更投递到独立 [STA 邮箱](../helper/system/petwindow/surface.go)，每批最多 32 项或 1 MiB。窗口隐藏时停止投递，收起时只同步变化的表情。展开智脑、监控或计划卡片时先读当前快照，再按窗口代次和序号合并更新。丢序时 [页面接收端](../frontend/src/pet/overlay/surface.ts) 重新报告当前焦点，禁止重放用户命令。

外窗通过白名单上传操作，主控服务重新验证用户、会话和数据库记录。急停使用独立队列。首次挂载的 `Options.Snapshot` 只恢复布局与本地便签，正文和遥测都走独立通道。输入只在用户点击可编辑卡片后获得原生焦点。

## 预览与随包资源

- **资源蓝图预览**：[`viewer-panel.vue`](../frontend/src/components/dysonSphere/blueprint/viewer-panel.vue) → [`useBlueprintViewer`](../frontend/src/composables/useBlueprintViewer.ts) → [`blueprint-editor-bridge.ts`](../frontend/src/services/dysonSphere/blueprint-editor-bridge.ts) → 内置 [`dsp-blueprint-editor`](../frontend/src/packages/dsp-blueprint-editor/)。桥接层集中管理编辑器加载和全局主题副作用；预览与完整蓝图生成页有不同的生命周期。
- **工厂和场景**：[`algorithm-viz`](../frontend/src/packages/algorithm-viz/) 可视化生成阶段与实体；[`blueprint-charts`](../frontend/src/packages/blueprint-charts/) 支持蓝图统计与图表；[`dyson-sphere`](../frontend/src/packages/dyson-sphere/) 提供星球/戴森球场景。工厂报告与生成状态另见[工厂章节](factory-seed-agent.md)。
- **图鉴与种子**：图鉴页从 [`services/encyclopedia`](../frontend/src/services/encyclopedia/) 加载打包目录，数据来源与生成见 [`scripts/encyclopedia`](../scripts/encyclopedia/README.md)。种子页通过 [`useSeedScanner`](../frontend/src/composables/dysonSphere/useSeedScanner.ts) 和 [种子服务](../frontend/src/services/dysonSphere/seed.ts) 控制原生扫描，切回页面时用服务快照恢复进度。

## 构建与生成文件

[`vite.config.ts`](../frontend/vite.config.ts) 配置自动路由、目录组件命名空间、Naive UI 自动导入、模型资产处理与开发期 `/blueprint/models/` 映射。开发期路由与组件声明写入 `frontend/src`，生产构建使用 `frontend/.cache/build` 的独立声明。修改路由从页面源文件入手；修改 Go 绑定从服务和 DTO 入手。`frontend/wailsjs/**`、`typed-router.d.ts`、`components.d.ts` 均由工具生成。
