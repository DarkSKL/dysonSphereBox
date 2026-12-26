# 修改与集成记录

本文件记录 DysonSphereBox 对 DSP-Seed-Finder 预构建产物的集成方式与边界。

- 构建方式：在固定上游提交上应用 `frontend/tools/seed/upstream-c050ff0.patch`，生成 WASM、JS 绑定及类型声明。补丁恢复行星的公转和自转初始相位字段，并添加返回恒星索引的扫描回调；沿用上游的地图生成与规则判断。
- 运行环境：仅在浏览器/WebView2 专用模块 Worker 中加载本地 WASM 与 JS 绑定；资源地址由 Vite `?url` 解析，不访问外部网络服务。
- 封装层：
  - `src/engine.ts` 负责本地字节读取、WASM 魔数与长度校验、原始结果结构校验及向有界页面视图的投影。
  - `src/worldgen.worker.ts` 安装 `worldgen.found` 回调，为单查与分批搜索提供异步桥接、严格消息解析和异常终止。
  - `src/scheduler.ts` 负责单 Worker 生命周期、单查串行、最新优先、批次提交、暂停/继续、取消、超时与结果保留上限。
  - `src/rules.ts` 负责输入范围、规则白名单编译、原油阈值乘 25000 的单次换算与矿量汇总。
  - `src/protocol.ts` 负责主线程与 Worker 双向消息及投影结果的运行时校验。
- 矿量口径：搜索条件可选择估算或模拟；星系查看及资源汇总沿用估算口径。模拟矿量是第三方模拟结果，仍可能偏离游戏实测。
- 新增文档与校验：`manifest.json`、`README.md`、`frontend/public/licenses/dsp-seed-finder/`、`frontend/tools/seed/`。

以上封装属于本应用原创代码，不改变第三方上游项目的原始许可证归属。
