// 文件职责：声明种子查找器本地引擎、Worker 协议与规则转换的版本标识。
// 使用：主线程、Worker 与构建校验工具共同读取这些常量，并在握手与查询键中携带对应版本。
// 边界：不包含算法实现、WASM 资源或界面状态；升级预构建产物时必须同步 manifest.json。

// 版本标识只描述本仓库封装的预构建产物批次，不代表已经核实过的上游构建提交。
export const ENGINE_VERSION = 'dsp-seed-finder-prebuilt-2'
export const PROTOCOL_VERSION = 1
export const RULE_VERSION = 1
