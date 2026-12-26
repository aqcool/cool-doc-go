# EMAIL 本地解码代码

源自 [go-fast-email v0.17.0](https://github.com/go-fast-docs/go-fast-email/tree/6309b1b52b4e0c375b4b9826dbbf49007d30be07)，按 MIT 许可保留 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。共享解码代码的来源见 [msbin](../msbin/README.md)。

保留 TNEF、RTF 压缩流、vCard / iCalendar 分词及测试数据构造代码。MSG 使用本地 Office CFB 和字符集读取器。邮件正文复用本项目的 HTML、纯文本和 RTF 入口。
