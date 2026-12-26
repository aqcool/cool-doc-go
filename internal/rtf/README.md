# RTF 本地解码代码

源自 [go-fast-rtf v0.16.2](https://github.com/go-fast-docs/go-fast-rtf/tree/8ee9c4fb1641f7ab95476dee8b4e013815f2caff)，按 MIT 许可保留 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。共享解码代码的来源见 [msbin](../msbin/README.md)。

保留分词、字符规范化和正文读取，复用本地 Office 字符集、图片处理和资源预算。正文按内部 Part 交给统一布局入口。补充了 LibreOffice 用单元格右边界表达的横向合并。
