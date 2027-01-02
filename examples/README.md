# examples — 样例与转换输出对照集

每个子目录按格式存放源文件和对应的 Markdown 预期输出。

| 文件 | 说明 |
|------|------|
| `sample.<ext>` | 样例源文件 |
| `sample.expected.md` | `ParseByExtToMarkdown` 对该样例的完整期望输出 |

并排对照两个文件，即可直观了解该格式的转换效果。

## 样例类型

- `sample.<ext>`：最小典型样例，展示基础结构映射；
- `rich.docx` / `rich.pptx` / `rich-chart.xlsx`：复杂对象样例 —— SmartArt 流程图、
  艺术字、OLE 嵌入对象、OMML 公式（LaTeX 输出）、原生图表（数据表格 + SVG 语义预览）、
  母版继承与组合形状。全部为代码构造的完整合法 OOXML 包，可直接用 Office/LibreOffice
  打开与 `*.expected.md` 并排对照。
- 真实世界样本（源文件不参与 `-update` 重建，仅刷新期望输出）：
  - `xls/merged.xls` 和 `ppt/sample.ppt` 是本地合成样本，由 LibreOffice 一次性转存。前者覆盖横纵合并、重复值、前导零、公式缓存和空表，后者覆盖空白页、备注和跨页复用图片。运行测试无需 LibreOffice。
  - `doc/sample.doc`、`doc/simple-table.doc`、`xls/sample.xls`、`xls/DateFormats.xls`、`epub/sample.epub`、`chm/sample.chm`：在线取得的旧版 Office、EPUB 与 CHM 文件；覆盖常见段落、DOC 表格结构、XLS 百分比和日期格式，以及章节和主题页。
  - `docx/real-charts.docx`、`pptx/real-3dpie.pptx`、`xlsx/real-ole.xlsx`——微软
    Open XML SDK 官方测试资产（MIT），真实 Office 生成的原生图表与 OLE 对象；
  - `eml/real-bounce.eml`——多段 MIME 退信，见[样例来源](NOTICE)。
  - `txt/tom-sawyer.txt`——《汤姆·索亚历险记》全书（380KB 公版书）；
  - `csv/x86-instructions.csv`——x86 指令集描述表（3700+ 行）；
  - `markdown/goldmark-readme.md`、`adoc/lzip-changelog.adoc`、`html/go-homepage.html`
    ——真实开源项目文档与 Go 官方包文档页。

## 回归测试

在仓库根目录执行以下命令，核对普通样例与 CAD 图纸。

```bash
go test . -run '^TestExamples(Cad)?Golden$'
```

[普通样例测试](../examples_test.go)逐字比较 Markdown。[CAD 测试](../cad_test.go)单独检查图框、文字和图片位置，允许预览图的编码结果变化。

确认需要更新预期输出时，在上述命令末尾加 `-update`。这会覆盖预期 Markdown，重建有构造器的 `sample.*` 源文件，并补齐缺失的合成样例。固定样本的源文件保持不变。

### LibreOffice 差异测试

`testdata/legacy` 中的 `detail.doc`、`formats.xls`、`table.ppt` 是本地合成的测试文件。分别使用 HTML、XLSX、PPTX 构造内容，经 LibreOffice 26.8 转存为旧格式，覆盖中文列表和表格、数字格式、尾部合并、隐藏行、自动页码与手写数字备注。[对照说明](../internal/msbin/README.md#与-libreoffice-对照) 包含运行方法和检查范围。

## 新增真实样本来源

| 文件 | 来源与固定版本 | SHA-256 | 许可依据 |
|------|----------------|---------|----------|
| `doc/sample.doc` | [Apache POI `Bug49820.doc`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/document/Bug49820.doc) | `7f9900a5689f1368f5dad718a433dd64b2ec57a47d4c1d9ca3ffc8771ceca040` | Apache POI 仓库 `legal/LICENSE`（Apache-2.0） |
| `doc/simple-table.doc` | [Apache POI `simple-table.doc`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/document/simple-table.doc) | `67d7fe8e0555c16516354498a5935f24eeef90beb5efbf526f93a1d6c734da43` | Apache POI 仓库 `legal/LICENSE`（Apache-2.0） |
| `xls/sample.xls` | [Apache POI `15375.xls`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/spreadsheet/15375.xls) | `fe3cf3887dd99024231ff103f221f6bb0cc4c5cc65cf46959dd1fcb73e12b4d5` | 同上 |
| `xls/DateFormats.xls` | [Apache POI `DateFormats.xls`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/spreadsheet/DateFormats.xls) | `f3ac7e6f0f23e638cfeb0d34543e18f3b07cd93edd1e7a71be907c73a767310c` | 同上 |
| `epub/sample.epub` | [W3C EPUB 测试 `nav-spine_in-spine.epub`](https://w3c.github.io/epub-tests/tests/nav-spine_in-spine.epub)，源仓版本 `54092b4233253e9aac80e93ec4782b380b4b3403` | `1a0adf78e0a79fe9079a4c8f70ac239e5f98fb2ff7ba994eec3bea0e70c569da` | [W3C Software and Document License](https://github.com/w3c/epub-tests/blob/main/LICENSE.md) |
| `chm/sample.chm` | [pylibmspack `sample.chm`](https://github.com/bwhitn/pylibmspack/blob/3cf1091492467ec100f0435e786eb29136ffc080/tests/fixtures/sample.chm) | `3ab384cdc93ff8fab8eb518f39af50d0cf1d5784a31d05e31a6328a72cf435e7` | NSIS 文档，zlib/libpng 许可，见来源仓 README |
| `../testdata/legacy/biff5.xls` | [Apache POI `testEXCEL_95.xls`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/spreadsheet/testEXCEL_95.xls) | `ac0ce3a2eff43e32e56d6b789df6aaa1645ae846d22fa3a2fe3057391d0f1cae` | Apache POI 仓库 `legal/LICENSE`（Apache-2.0） |
| `../testdata/legacy/encrypted.doc` | [Apache POI `PasswordProtected.doc`](https://github.com/apache/poi/blob/18d4128d956f9436bfe06c10cfdd457fca6a61de/test-data/document/PasswordProtected.doc) | `863d2216a6f5bb4cec0ea4131a05ae0822dbce347e2940155ef638c6d64935fe` | Apache POI 仓库 `legal/LICENSE`（Apache-2.0） |

## 新增格式样例

在 [examples_test.go](../examples_test.go) 的 `examplesSources()` 登记目录和文件名。合成样例还需提供 `build` 函数。运行更新命令后检查源文件与对应的 `*.expected.md`。

图片资源、尺寸和 SVG 文本节点由 [image_test.go](../internal/media/image_test.go) 和 [svg_test.go](../internal/media/svg_test.go) 覆盖。
