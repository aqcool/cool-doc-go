# archive 本地实现

源自 [go-fast v0.17.0](https://github.com/go-fast-docs/go-fast/tree/ef9837638a2732874babec72b8d17556b35b6c7d)，保留 [MIT 许可证](LICENSE) 和 [原始声明](NOTICE)。复用本地 [go-fast-core 解码组件](../msbin/README.md)，没有外部 go-fast 模块依赖。

移植 archive.go 的 ZIP 成员重叠检查、稀疏 TAR 识别、ZIP 文件名和 GZIP 内层名称处理。按本项目的路径与容量限制调整遍历，根包 batch.go 参考 cmd/gofast 的并行工作池和顺序输出，改用有限数量的在途结果通道。
