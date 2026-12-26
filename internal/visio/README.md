# visio 本地实现

源自 [go-fast-ooxml v0.19.3](https://github.com/go-fast-docs/go-fast-ooxml/tree/f1f8e567f2809523eca99a68c7f8b92eb05a8fbf)，保留 [MIT 许可证](LICENSE) 和 [原始声明](NOTICE)。复用本地 [go-fast-core 解码组件](../msbin/README.md)，没有外部 go-fast 模块依赖。

从 internal/vsd 及其依赖中保留图形、主控形状、背景页、图层、评论、图片与属性表的读取逻辑。使用本库 Office 的解码预算、图片交付和临时 core.Part，不提取宏或存储的自定义 XML。
