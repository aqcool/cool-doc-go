# Office 回归样本

这些文件由 LibreOffice 26.8.0.3 从本项目的合成样本转存，供 `TestFormatLibreOffice` 直接读取，测试不启动 LibreOffice。

| 来源 | 转存文件 | 检查内容 |
| --- | --- | --- |
| `../legacy/detail.doc` | `detail.odt`、`detail.rtf` | 标题、列表、重复值、垂直和水平合并、换行 |
| `../legacy/formats.xls` | `formats.ods` | 前导零、重复表头和数据、日期、百分比、合并与工作表 |
| `../legacy/table.ppt` | `table.odp` | 页码、表格、备注 |

重新生成临时样本和交叉验证的方法见[与 LibreOffice 对照](../../internal/msbin/README.md#与-libreoffice-对照)。
