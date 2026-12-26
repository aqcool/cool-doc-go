# 二进制 Office 读取器

本目录内的 Go 源码在本仓库编译，二进制 Office 解码器位于 `internal/msbin`，RTF 入口复用相同预算并调用 [本地 RTF 解码器](../rtf/README.md)。更新 Go 模块不会自动更新这部分代码。

## 来源

- [go-fast-msbin v0.19.0](https://github.com/go-fast-docs/go-fast-msbin/tree/v0.19.0) 的 DOC、XLS、PPT 解码器及其共用逻辑，见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
- [go-fast-core v0.15.3](https://github.com/go-fast-docs/go-fast-core/tree/v0.15.3) 的 CFB、字符集、数字格式、图像和其他解码辅助逻辑，见 [core/LICENSE](core/LICENSE)、[core/NOTICE](core/NOTICE) 和 [core/LICENSE-UNICODE](core/LICENSE-UNICODE)。

两份上游源码均采用 MIT 许可证，版权归 Andrew O'Shei。上游 NOTICE 保留了原始的文件名、数据表来源和归属说明，其中部分组件未迁入。

## 本地实现

`Read` 识别容器、核对格式，按顺序处理正文、工作表或幻灯片。每个单元解码为临时的 `core.Part`，完成图片处理后交给根包的 `msbin.go` 写入 `Document`。表格直接接收原始行切片。没有上游 CLI、整份文档模型、JSON 中转或独立的导出器。

常规读取跳过存储区，不执行宏，不抓取链接，也不递归提取附件。支持的加密类型可由调用者提供打开密码。损坏的输入流、格式不匹配和超限情况会返回错误。

`read.go` 限制输入大小、正文开销、解码开销、工作簿单元格总量和页数。根包另限制每张图片为 8 MiB，所有图片 URI 合计为 256 MiB（含复用）。这些限制按处理阶段计量，不能当作进程内存上限。

回归样本位于 `examples/doc`、`examples/xls`、`examples/ppt` 和 `testdata/legacy`。从仓库根目录运行 `go test ./... -run 'Test(Binary|Legacy|LibreOffice|OfficeMerge|ParseBinaryPPT|ReadStopsAtConsumerError|ReadWarnings|EmbeddedChart|MergeBridges|OverlappingCell)|^TestExamplesGolden$/^(doc|xls|ppt)$'`。

## 与 LibreOffice 对照

从仓库根目录运行 `python3 testdata/legacy/compare_libreoffice.py`。需要 Python 3.8 或更新版本、Go 和 PATH 中的 `soffice`。脚本使用独立的临时用户配置，所有转换结果写到临时目录。普通 Go 测试和解析不调用 LibreOffice。

脚本比较 10 个固定二进制文件，另将仓库里的 `real-charts.docx`、`real-ole.xlsx`、`real-3dpie.pptx` 转存为旧格式。对每个二进制文件，LibreOffice 导出平面 ODF，Go CLI 导出 Document JSON。对照项目包括以下内容。

- DOC 正文顺序、标题层级、表格与图片数量。
- XLS 工作表名称与顺序、按原始地址定位的单元格、非空锚点的合并范围。
- PPT 幻灯片顺序与内容、讲者备注、表格和图片数量。手写数字属于备注，独立的自动页码字段不属于备注。
- 表格和图表对照非空单元格的值与位置。二进制 Office 的日期按 ISO 值比较，布尔公式的 0 和 1 统一为 FALSE 和 TRUE。文本比较忽略首尾空白和段落内连续空白差异。
- 同一批源文件还转存为压缩和平面 OpenDocument，两者的完整 JSON 应当一致。ODS 与原始 XML 对照时保留日期和布尔值的显示文本。四个 Word 样本另存为 RTF 后，核对文本顺序、表格和图片数量。RTF 转存可能丢失大纲级别或仅保留图表预览。

LibreOffice 26.8.0.3 上的 13 个样本覆盖 246 个非空单元格（含图表数据）和 10 个有值的合并区域。只统计有内容的表格，不要求保留纯空白的格式区域。图片核对资源数量，不比较像素、字体或分页效果。加密样本由独立的 Go 测试覆盖。

PPT 仅在表格单元格边界对齐、未覆盖其他文字时恢复合并范围。DOC/PPT 可读取 LibreOffice 嵌入的 ODF 图表本地数据表，同时保留图像。仅检查小型嵌入包（2 MiB 以内），不获取外链数据。缺失本地表格、不规则行或使用重复行列编码时，保留可用的原图。
