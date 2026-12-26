# xps 本地实现

源自 [go-fast-pdf v0.18.0](https://github.com/go-fast-docs/go-fast-pdf/tree/598b04fd30d603392612a4538ec8891aa515a662)，保留 [MIT 许可证](LICENSE) 和 [原始声明](NOTICE)。复用本地 [go-fast-core 解码组件](../msbin/README.md)，没有外部 go-fast 模块依赖。

保留 XPS 包、字体映射、页面和 StoryFragments 解码，包含测试构造器与相关单元测试。以按页的文字和图像记录替换上游 PDF 排版引擎，直接写入本库的 Document。保留 Unicode 数据的许可说明。
