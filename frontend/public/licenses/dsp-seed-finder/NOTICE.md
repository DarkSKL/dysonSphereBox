# DSP-Seed-Finder 许可与来源说明

本目录随应用离线打包，可在页面“来源与许可”对话框中查看。

## 上游项目

- 项目：DSP-Seed-Finder
- 仓库：https://github.com/DoubleUTH/DSP-Seed-Finder
- 许可证：Apache License 2.0，全文见同目录 `LICENSE.txt`
- 本地预构建产物不是在本仓库中由 Rust 源码重新编译得到，而是随功能实现直接引入的预构建批次。

## 产物来源（如实记录）

本批次预构建文件为 `dsp_seed_finder.js`、`dsp_seed_finder_bg.wasm`、`dsp_seed_finder.d.ts` 与 `dsp_seed_finder_bg.wasm.d.ts`。产物本身未内嵌可核验的 Git 提交、Rust 工具链或 wasm-pack 版本信息。

上游源码候选参考提交 `49c02c55471cc2343365355da11d63e61dd9d527`；但实际产物缺少新版本的部分导出与字段（例如不支持 `useActualVeins` 与 `HiveCount`），因此不能确认该提交就是本批次的精确构建来源。可核验身份以 `manifest.json` 记录的文件摘要为准。

同目录 `upstream-Cargo.lock` 是在整理许可材料时从上游仓库获取的锁文件参考（SHA-256 `b4bfc247b3f82cedc63c3566793ec44f3d49ed08bafc537896148da417e1a7b4`），仅用于记录依赖清单，不代表实际 WASM 的构建锁定状态。

## 修改说明

应用对第三方产物的使用方式与改动边界见 `MODIFICATIONS.md` 和包内 `README.md`。应用源码封装与上游算法的许可互不影响；分发本应用时一并保留 `LICENSE.txt` 与本说明。

## 依赖

第三方预构建产物包含的 Rust 依赖以 wasm 二进制形式内嵌，其许可元数据不在产物内逐一展开；上游锁文件参考、主要依赖与其常规许可证见 `DEPENDENCIES.md`。如后续取得该批次确切的构建锁文件与 NOTICE，应整体替换本目录材料并更新清单。
