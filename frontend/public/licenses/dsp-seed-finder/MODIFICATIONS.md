# 原生移植与修改说明

地图种子算法源于 DoubleUTH 的 [DSP-Seed-Finder](https://github.com/DoubleUTH/DSP-Seed-Finder/tree/c050ff02ac59923ae318e04c613c98ecf92ee9f8)，采用 Apache License 2.0。许可全文见同目录 LICENSE.txt。

项目用纯 Go 重写了随机数、星系生成、行星地形和资源模拟、规则编译与搜索。桌面服务直接使用原生多核扫描并保存 SQLite 档案。前端只接收结果与进度，不再随包分发 Rust WebAssembly、JavaScript 加载器或浏览器计算线程。

原生版本保留公转和自转相位，使用 64 位整数累计资源，增加有效矿群、节点、奇观与按需适建区域，并对出生资源的安全上界进行修正。上游原生黄金数据和历史 WebAssembly 差分结果详见源码 helper/seed/engine/VERIFICATION.md。

部分浮点运算参考 FreeBSD msun，声明见同目录 LICENSE-msun.txt。
