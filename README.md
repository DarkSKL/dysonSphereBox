<p align="center">
  <img src="frontend/src/assets/images/appicon.png" width="88" height="88" alt="戴森球盒子图标">
</p>

<h1 align="center">戴森球盒子 DysonSphereBox</h1>

<p align="center">
  《戴森球计划》的开源桌面工具。管理模组、规划产线、生成蓝图、开服联机。
</p>

<p align="center">
  <a href="https://dysonbox.cn/#download"><strong>Windows 下载</strong></a> ·
  <a href="guide/player.md">玩家指南</a> ·
  <a href="guide/development.md">开发指南</a>
</p>

[![每分钟生产 60 个电动机。旋转球面查看建筑与传送带的布局，再切换到平面回放和量化分析。](guide/images/production-line.gif)](guide/images/production-line.gif)

<p align="center"><em>电动机产线 · 每分钟 60 个 · 14 座设施 · 额定功率 4.34 MW</em> · <a href="guide/images/motor-analysis.png">查看分析大图</a></p>

## 下载与启动

适用于 **Windows 10 / 11**。从[官网下载](https://dysonbox.cn/#download)，也可以到 [Gitee Releases](https://gitee.com/Dark-Skl/dyson-sphere-box/releases) 或 [GitHub Releases](https://github.com/DarkSKL/dysonSphereBox/releases) 选择发行附件。两个渠道的发布时间可能不同，请核对版本号。

**x64**（Intel 或 AMD 64 位电脑）<br>
`DysonSphereBox_windows_amd64.zip`

**ARM64**（ARM 架构的 64 位电脑）<br>
`DysonSphereBox_windows_arm64.zip`

不确定架构时，在 Windows「设置 → 系统 → 关于」的「设备规格」下查看「系统类型」。将对应的 ZIP 解压到独立、可写的文件夹，双击 **`DysonSphereBox.exe`**。如果系统缺少 [WebView2 运行时](https://developer.microsoft.com/microsoft-edge/webview2/)，请先安装。

## 第一次使用

- **想先试算一条产线**　打开「戴森球 → 量化与蓝图」，在物品库点选「电动机」，把目标设为每分钟 60 个。切换到「联动蓝图」即可查看布局。量化和图鉴都能离线使用，无需登录或配置游戏目录。
- **想安装第一个模组**　先关闭游戏和本地服务器。在「戴森球 → 游戏设置」自动获取或选择包含 `DSPGAME.exe` 的文件夹，按提示安装 BepInEx，再到「模组」搜索并安装。

> **手动升级前请先退出盒子并备份。** 在原目录替换程序，保留 `dyson-sphere-box.db` 和 `appData/`。游戏存档、游戏侧蓝图和 BepInEx 目录需要另外备份。[查看数据位置与恢复方法](guide/player.md#备份与升级)

## 常用功能

| 想做什么 | 从哪里开始 |
| --- | --- |
| 调整配方、设备和喷涂，反算已有蓝图的理论产量 | [戴森球 → 量化与蓝图](guide/player.md#量化与蓝图) |
| 浏览 Thunderstore、检查依赖，切换本机模组和 r2modman 配置 | [戴森球 → 模组 / 资源](guide/player.md#安装与切换模组) |
| 导入和管理模组、蓝图、存档、机甲与球壳 | [戴森球 → 资源](guide/player.md#五类资源的去向) |
| 离线查建筑、物品、科技、战斗和成就 | [戴森球 → 图鉴](guide/player.md#离线图鉴) |
| 配置 Nebula 无头服务器，查看进程、网络和日志 | [戴森球 → 开服](guide/player.md#开服与联机) |
| 邀请朋友进房间，检查直连或中继状态 | [社区 → 联机](guide/player.md#开服与联机) |
| 看攻略、用分享码找资源、保存草稿和发布作品 | [社区 → 论坛 / 资源市场 / 创作台](guide/player.md#社区与创作) |
| 编写主题，预览后更换布局、顶部栏、导航和整窗静态或动态背景 | [顶部栏 → 我的主题 → 主题编写手册](guide/themes/主题编写手册.md) |

浏览和下载 Thunderstore 模组时，盒子直接访问该平台。翻译模组简介或进入社区需要登录。蓝图按内置原版数据计算，请在游戏内试放。

第一档赞助起可导入主题。将 [环星观测站示例](guide/themes/示例/星空) 与其中的 `assets` 一起下载，选择 `环星观测站.json`，预览后点「确认应用」。第二档起还可以从盒内或解压目录中的 `主题设计器.exe` 打开独立画布。两档都能在盒内切换作品和恢复官方界面。

## 悬浮宠物

悬浮宠物默认开启，大小为中档。最小化盒子后，小球会出现在桌面上。恢复主窗时自动收回。想让它留下，打开「戴森球 → 游戏设置 → 悬浮宠物」里的「独立悬浮」。

<p align="center">
  <img src="guide/images/pet-overlay.gif" width="354" alt="拖动悬浮球，单击展开轮盘，打开蓝图助手示例卡片，再收回小球">
</p>

单击展开轮盘，拖动调整位置，右键可切换大小或鼠标穿透。三档尺寸会同步调整球体、按钮、文字和卡片。启用穿透后，可从游戏设置关闭，或按默认快捷键 <kbd>Ctrl</kbd> + <kbd>Alt</kbd> + <kbd>O</kbd> 恢复交互。[查看备用快捷键](guide/player.md#悬浮宠物)

两段动图录自当前开发分支。悬浮宠物的六个工具卡片和「主控」对话目前只展示示例内容。已发布版本的功能以对应发行说明为准。

## 帮助与反馈

- 遇到启动、安装或恢复问题，先看[常见问题](guide/player.md#常见问题)和[官网文档](https://dysonbox.cn/docs)。
- 登录后可在「社区 → 反馈星系」右键星图，选择「提意见」，通过「我的星星」跟踪进展。也可以提交 [GitHub Issue](https://github.com/DarkSKL/dysonSphereBox/issues)。
- 报错时请附盒子版本、系统架构、复现步骤和错误提示。可从左下角菜单进入「日志」导出诊断包，分享前请检查隐私信息。请勿公开数据库或整个程序目录。

## 参与开发

客户端使用 Go、Wails v2、Vue 3 和 TypeScript。欢迎提交问题、改进文档或发起 Pull Request。

[本地启动与构建](guide/development.md) · [前端目录与命令](frontend/README.md) · [模组安装引擎](helper/modDependence/engine/README.md) · [蓝图生成器](helper/blueprint/build/generator/README.md) · [更新记录](CHANGELOG.md)

## 许可与致谢

由 [DarkSKL](https://github.com/DarkSKL) 和社区贡献者维护，项目代码采用 [MIT 许可证](LICENSE)。第三方资源遵循各自许可，游戏素材、名称和商标归原权利人所有，详见[数据来源与署名](guide/player.md#数据来源与署名)。

本项目由玩家独立开发，与 Youthcat Studio、Gamera Games、Steam、Thunderstore、BepInEx、Nebula 和 FactorioLab 无隶属关系。

<details>
<summary>交流与联系</summary>

- QQ 群：779182569
- 微信：DarkSKL
- 邮箱：18214780622@163.com

</details>
