# DSP-Seed-Finder 许可与来源说明

本目录随应用离线打包，可在页面“规则参考与来源”对话框中查看。

## 上游项目

- 项目：DSP-Seed-Finder
- 仓库：https://github.com/DoubleUTH/DSP-Seed-Finder
- 许可证：Apache License 2.0，全文见同目录 `LICENSE.txt`
- 本地产物由固定上游提交 `c050ff02ac59923ae318e04c613c98ecf92ee9f8` 应用桌面适配补丁后构建。

## 产物来源（如实记录）

本批次预构建文件为 `dsp_seed_finder.js`、`dsp_seed_finder_bg.wasm`、`dsp_seed_finder.d.ts` 与 `dsp_seed_finder_bg.wasm.d.ts`。版本标识、文件摘要与来源记录见算法包的 `manifest.json`。

同目录 `upstream-Cargo.lock` 是构建使用的锁文件副本。桌面适配补丁及复建方法见 `MODIFICATIONS.md` 和算法包的 `README.md`。

## 修改说明

应用对第三方产物的使用方式与改动边界见 `MODIFICATIONS.md` 和包内 `README.md`。应用源码封装与上游算法的许可互不影响；分发本应用时一并保留 `LICENSE.txt` 与本说明。

## 依赖

第三方预构建产物包含的 Rust 依赖以 WASM 二进制形式内嵌，其主要依赖与常规许可证见 `DEPENDENCIES.md`。
