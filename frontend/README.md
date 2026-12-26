# 戴森球盒子前端

前端与 [Wails 客户端](../README.md)一起交付。主窗和桌面悬浮页共享客户端源码，分别挂载。使用 npm 管理依赖，锁文件为 [package-lock.json](package-lock.json)。

第一次搭建环境，请先看[开发指南](../guide/development.md)。查找界面入口和用户操作，请看[玩家指南](../guide/player.md)。

## 启动和检查

在**客户端根目录**运行 `.\scripts\dev.bat`，同时启动桌面应用和开发服务器，按需生成绑定。手动刷新绑定时，在同一目录执行 `wails generate module`。

以下命令在 **`frontend/`** 目录执行。

| 命令 | 用途 |
| --- | --- |
| `npm install` | 安装前端依赖 |
| `npm run dev` | 在浏览器开发主窗界面，桌面能力需要 Wails 宿主 |
| `npm run typecheck` | 用开发态声明检查 Vue 和 TypeScript |
| `npm run build:pet` | 单独生成用于透明窗口的 `dist/pet-overlay.html` |
| `npm run build` | 构建主窗、悬浮页，再用本轮生成的声明检查类型 |

全新检出时先安装依赖并生成所需绑定。常规 Go 构建会嵌入前端产物，应在 `npm run build` 成功后执行。开发态组件和路由声明位于 `src/`，发布构建的声明位于 `.cache/build/`。这些声明和 `wailsjs/` 由工具生成。

## 如何定位代码

| 目录 | 维护范围 |
| --- | --- |
| [pages](src/pages/) | 文件路由和页面装配。旧地址跳转集中查阅 [router.ts](src/router.ts) |
| [layouts](src/layouts/) 与 [components/layout](src/components/layout/) | 工作区导航、窗口外壳、页面切换和停靠 |
| [components](src/components/) | 可复用界面，按功能域组织。论坛的编辑器、正文、详情和资源选择各有独立目录 |
| [composables](src/composables/) | 页面交互、草稿、生命周期和订阅 |
| [services](src/services/) | Wails 调用、业务查询与共享状态。缓存边界见[前端共享数据仓库](docs/前端共享数据仓库.md) |
| [utils](src/utils/) 与 [types](src/types/) | 纯计算、格式化、共享类型与事件定义 |
| [pet](src/pet/) | 球体渲染、悬浮交互、尺寸表和 Vue 占位卡片 |
| [packages](src/packages/) | 内置渲染库、算法可视化、蓝图报告和第三方预览桥所需资源 |

页面读取业务数据时优先使用对应的共享仓库。账号和服务器访问由 Go 服务处理。资源详情的 3D 预览经过[查看器组合式函数](src/composables/useBlueprintViewer.ts)和[预览桥](src/services/dysonSphere/blueprint-editor-bridge.ts)，保留主题隔离和组件停用时的清理。

## 更新蓝图预览资源

预览器在运行时从 [public/blueprint](public/blueprint/) 加载模型、解码器和图片。球面会单独加载 [地表贴图](public/blueprint/img/texture-3522.png)，建造网格由渲染器绘制。仓库使用原创的浅灰色平铺纹理，日夜主题共用这一张图。

更换预览库或更新资源后，运行 `npm run build`，检查 `dist/blueprint/img/texture-3522.png`。在「量化与蓝图 → 联动蓝图」切换日夜主题，缩放并旋转球面。贴图缺失时仍能看到网格和建筑，请同时确认贴图请求返回 PNG，控制台没有地表加载失败提示。
