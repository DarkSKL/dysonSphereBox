# 第三方依赖与许可清单（参考）

本清单根据随附的上游 `upstream-Cargo.lock` 参考文件整理，仅用于许可审查与来源记录。锁文件记录 64 个 Rust 包（含应用自身 `dsp_seed_finder 0.1.0`）。这些依赖的实际版本可能与生成现有 WASM 时的版本不同。

## 主要直接/间接依赖

| 依赖 | 参考版本 | 常见许可证 |
| --- | --- | --- |
| wasm-bindgen / wasm-bindgen-futures 及相关宏 | 0.2.120 / 0.4.70 | MIT OR Apache-2.0 |
| serde / serde_json / serde-wasm-bindgen | 1.0.228 / 1.0.149 / 0.6.5 | MIT OR Apache-2.0 |
| js-sys / web-sys（如适用） | 0.3.97 | MIT OR Apache-2.0 |
| futures-util / futures-core 等 futures 组件 | 0.3.32 | MIT OR Apache-2.0 |
| tokio / mio / socket2 | 1.52.2 / 1.2.0 / 0.6.3 | MIT |
| tokio-tungstenite / tungstenite | 0.29.0 | MIT OR Apache-2.0 |
| rand / rand_chacha / rand_core | 0.9.4 / 0.9.0 / 0.9.5 | MIT OR Apache-2.0 |
| thiserror / thiserror-impl | 2.0.18 | MIT OR Apache-2.0 |
| sha1 / digest / block-buffer | 0.10.6 / 0.10.7 / 0.10.4 | MIT OR Apache-2.0 |
| log / cfg-if / once_cell | 0.4.20 / 1.0.0 / 1.21.4 | MIT OR Apache-2.0 |
| http / httparse / bytes | 1.0.0 / 1.8.0 / 1.11.1 | MIT OR Apache-2.0 |
| getrandom / wasi / wasip2 / wit-bindgen | 0.3.4 / 0.11.0 / 1.0.3 / 0.57.1 | MIT OR Apache-2.0（部分含 BSD/Unicode 等附加条款） |

其余传递依赖见 `upstream-Cargo.lock`。完整许可以各 crate 发布包内 `LICENSE`/`COPYING` 文件为准。上游项目自身采用 Apache License 2.0，根目录 `LICENSE.txt` 为上游仓库分发的许可证全文。

如需对外发布正式合规材料，请依据确切构建批次的锁文件与依赖许可文本重新生成此清单；本应用构建不联网拉取或替换这些许可文件。
