# CoolDoc Go

简体中文 · [English](README_EN.md)

CoolDoc Go 是一个纯 Go 文档解析库。它把不同格式的文件解析成统一的 结构化数据，按阅读顺序保留标题、段落、表格、图片及其来源位置。可以直接导出 Markdown、HTML 或 JSON，也可以按章节分块。

## 快速开始

需要 Go 1.26 或更高版本。Go 包和命令行工具均名为 `cooldoc`。在已有 Go 模块中安装库

```bash
go get github.com/aqcool/cool-doc-go
```

```go
package main

import (
	"fmt"
	"log"

	"github.com/aqcool/cool-doc-go"
)

func main() {
	data := []byte("Item,ID,ID\nBolt,001,001\nNut,001,001\n")
	doc, err := cooldoc.ParseByExt("stock.csv", data)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(doc.ToMarkdown())
}
```

`ParseByExt` 根据文件名选择解析器。在仓库根目录运行以下命令，即可用当前源码和[随附样例](examples/README.md)试用 CLI。

```bash
go install ./cmd/cooldoc
cooldoc formats
cooldoc parse examples/docx/sample.docx --format outline
cooldoc parse examples/xls/merged.xls --sheet 库存 --format md
```

上例的[库存工作表](examples/xls/merged.xls)中，两列编号和连续两行的数量都相同。普通重复值全部保留，合并区域只在左上角显示内容。

```md
| 物料 | 编号 | 编号 | 数量 |
| --- | --- | --- | --- |
| 螺丝 | 001 | 001 | 12 |
|  | 001 | 001 | 12 |
| 合计 |  |  | 24 |
```

从标准输入读取时用 `--name` 指定文件名。`--sheet` 按首级分组名过滤，`--section` 按章节路径前缀过滤，两者适用于 `md` 和 `content-list`。

## 支持的格式

| 类型 | 扩展名 |
|---|---|
| Word | `.doc` `.dot` `.docx` `.docm` `.dotx` `.dotm` `.rtf` |
| 表格 | `.xls` `.xlt` `.xla` `.xlsx` `.xlsm` `.xltx` `.xltm` `.csv` `.tsv` |
| 演示文稿 | `.ppt` `.pps` `.pot` `.pptx` `.pptm` `.ppsx` `.ppsm` `.potx` `.potm` |
| OpenDocument | `.odt` `.ods` `.odp` `.odg` `.fodt` `.fods` `.fodp` `.fodg` `.ott` `.ots` `.otp` `.otg` |
| Visio | `.vsdx` `.vsdm` `.vstx` `.vstm` `.vssx` `.vssm` |
| 固定版式 | `.xps` `.oxps` |
| 电子书和帮助文件 | `.epub` `.chm` |
| 邮件、日历和联系人 | `.eml` `.mbox` `.msg` `.tnef` `.ics` `.vcf` `.vcard` |
| 网页和文本 | `.html` `.htm` `.md` `.markdown` `.adoc` `.asciidoc` `.txt` `.xml` `.ipynb` `.srt` `.vtt` |
| 图片 | `.png` `.jpg` `.jpeg` `.bmp` `.webp` `.svg` |
| CAD 图纸 | `.dwg` `.dxf` `.dxfb` |
| 三维模型 | `.glb` |
| Document 回读 | `.json` |

- 旧版 Office 文件直接用 Go 解析，无需安装 Office 或 LibreOffice。Word 6/95 以文本为主，XLS 支持 BIFF5/8，PPT 支持 97–2003。解析时不执行宏。
- Visio 支持上表中的 XML 格式，不支持二进制 VSD。XPS/OXPS 优先使用声明的阅读顺序和表格结构。纯图像页保留图片，不识别像素中的文字。
- TNEF 也可用文件名 `winmail.dat` 识别。GLB 2.0 只读取场景、节点、网格和材质等元数据。JSON 输入只接受本库的 Document 结构。

## 输出格式与用途

| 输出 | 内容与适用场景 | API / CLI |
|------|----------------|-----------|
| Markdown | 保留标题、列表和表格，适合阅读与检索。 | `ToMarkdown` / `--format md` |
| HTML | 保留结构化文档的网页展示形式。 | `ToHTML` |
| Document JSON | 按原文顺序保存页面和布局块。CLI 默认输出。 | `--format json` |
| `content_list` JSON | 将布局块转为检索条目并保留类型、层级等元数据，适合知识库切片与向量化。 | `ToContentList` / `--format content-list` |
| Outline | 按章节快速查看文档结构。 | `--format outline` |

## 文档布局

命令行和 Go 解析器共用 [Document 定义](internal/layout/document.go)。用 `ParseDocument` 或 `ParseByExt("file.json", data)` 读回。文件名、哈希等来源信息由调用方另存。

~~~json
{
  "pages": [{"name":"库存"},{}],
  "blocks": [
    {"id":"t","type":"table","regions":[{"page":1,"range":"A1:B2"}],
     "table":{"rows":[["编号",""],["001","001"]],"header_rows":1,"merges":[[0,0,1,2]]}},
    {"id":"c","type":"caption","target_id":"t","text":"期末库存"}
  ]
}
~~~

无固定分页时可省略 `pages`。分页文档保留空白页和空工作表。页码从 1 开始，`box` 以左上角为原点，按左、上、右、下排列，归一化到 [0, 1]。工作表用 A1 地址。合并范围依次为从 0 开始的行、列、跨行数和跨列数。合并区域只在左上角存值，普通重复值全部保留。XLSX 优先保存缓存显示值，无缓存时保留公式文本。

图片资源写入 `uri`，说明和脚注通过 `target_id` 关联布局块，分块结果可按块 ID 和位置回查。复杂格式在内存中处理分组和坐标，导出和分块直接消费布局块。

**Document JSON 保留隐藏工作表和备注，分享前请过滤敏感内容。** 隐藏工作表标记为 `"hidden": true`。默认 Markdown、HTML、检索条目、分块和大纲会跳过这些工作表，读回 JSON 后同样生效。旧 JSON 没有隐藏标记，请从原文件重新解析。列表符号和代码语言只用于本地渲染。

## 图片与图纸

- 位图输入保留原始数据和像素尺寸。SVG 提取已有的文字、标题和描述，并保留净化后的图形。
- CAD 按图框分页，保留图名、渲染图和文本。调用 `ParseCADWithOptions` 时可通过 `CADOptions.Filename` 指定来源文件名。

CAD 文字直接从图纸实体提取。各图框复用同一次图元展开结果，按原有自适应分辨率生成 PNG。颜色不超过 256 种时使用无损索引色，更多颜色使用真彩色。内置的 [CoolDoc CAD 字体](assets/cad/README.md)支持中文和常用工程符号，首次使用时在内存中解压，后续解析共享只读字体。

`ParseOptions` 和 `CADOptions` 均支持以下设置。

- `MaxCADPagePixels` 默认每页 4 亿像素，按实际画布宽 × 高计算。初始画布超限时返回错误。自动放大将超限时保留当前分辨率。
- `MaxImageBytes` 默认每张 PNG 8 MiB，按 Base64 编码前的 PNG 字节数计算。超限时保留页面、文字和图片块，`uri` 留空。

## 分块

`HierarchicalChunks` 按章节分块。`HybridChunks` 在此基础上按长度拆分或合并，默认上限为 512。未传入计数函数时按 Unicode 字符数估算。

已有文档时，调用 `cooldoc.ChunkDocument(doc, cooldoc.ContentChunkOptions{TableMaxRows: 100})`。普通表格直接按数据行切分，每段保留表头和说明。含行内 Markdown 或 HTML 标记的表格可能沿用 Markdown 解析，以保持文本一致。已有检索条目时，使用 `ChunkContentList`。

[查看解析与导出流程图](assets/architecture.svg)

## 压缩包和并行转换

`batch` 支持混合输入普通文件、ZIP、TAR、GZIP、TGZ 和 TAR.GZ。

```bash
cooldoc batch examples/docx/sample.docx examples/ppt/sample.ppt -j 2 --format md
```

每个输入文件或压缩包成员独立生成一条 JSONL 记录，包含 `source` 和 `document`、`markdown` 或 `error` 中的一项。成员来源形如 `archive.zip!/dir/plan.vsdx`。批量外层记录只标识来源和结果，`document` 可直接回读。批量 `--out` 只创建新文件。

- `ParseBatch` 的回调按输入顺序串行执行，压缩包按成员顺序展开。单项失败后继续，CLI 最终返回 1。Go 调用者检查每项的 `Err`。回调返回错误或取消上下文会停止派发并等待在途解析结束。
- `Workers` 为 0 时采用 `min(4, GOMAXPROCS)`，最多 32。设置 `Markdown: true` 后在工作协程中导出，只返回 Markdown。
- 大小限制按字节配置，零使用默认值，负值会在读取前报错。每个顶层包独立计数，嵌套包共享额度。最多 10,000 个成员、3 层嵌套。成员不落盘，拒绝路径穿越、链接和加密成员。提高批量限额后，各格式解析器自身的限制仍然生效。

| Go `BatchOptions` | CLI `batch` | 默认值 | 作用范围 |
|---|---|---|---|
| `MaxInputBytes` | `--max-input-bytes` | 128 MiB | 单个顶层文件或内存输入，压缩包按原文件大小计算 |
| `MaxMemberBytes` | `--max-member-bytes` | 128 MiB | 单个成员展开后的大小，包括内嵌压缩包文件 |
| `MaxArchiveBytes` | `--max-archive-bytes` | 256 MiB | 每个顶层归档累计展开量，包括嵌套展开。TGZ 按解出的 TAR 流计，TAR 成员不重复扣减 |

## 单文档大小限制

`ParseByExtWithOptions` 与 `BatchOptions.ParseOptions` 使用相同的 `ParseOptions`。字节数、像素数和单元格数均为整数，零沿用格式默认值，负数报错。按调用生效，不影响其他任务。直接使用 `ParseXLS`、`ParseXML` 等无选项入口时仍采用默认值。

| 参数 | `parse` 和 `batch` 的命令行参数 | 作用 |
|---|---|---|
| `MaxFileBytes` | `--max-file-bytes` | 每份原始文档，包括从归档展开的文档。所有格式都可设置 |
| `MaxDecodedBytes` | `--max-decoded-bytes` | 下表列出的文档内解压、解码或读取总量 |
| `MaxPartBytes` | `--max-part-bytes` | 单个文档部件，例如 ZIP 条目、GLB JSON 块、CHM 主题或 MSG 属性 |
| `MaxCADPagePixels` | `--max-cad-page-pixels` | DWG、DXF 单页画布像素数，默认 4 亿 |
| `MaxImageBytes` | `--max-image-bytes` | 单张内嵌图片在 Base64 编码前的字节数，默认 8 MiB |
| `MaxXLSXCells` | `--max-xlsx-cells` | XLSX 工作簿数据区展开后的总格数，默认 400 万 |

| 原文件默认上限 | 格式及其扩展名变体 |
|---|---|
| 32 MiB | ICS、VCF、SRT、VTT |
| 48 MiB | XML、平面 OpenDocument（FODT 等） |
| 64 MiB | TNEF（含 winmail.dat）、IPYNB |
| 128 MiB | DOC、XLS、PPT、RTF、Visio、压缩 OpenDocument、XPS/OXPS、MSG、MBOX、GLB |

设置 `MaxFileBytes` 可统一提高或降低原文件上限。批量输入、归档成员和文档内部额度分别生效，例如从 ZIP 中读取 150 MiB 的 DOC 需要同时提高 `MaxMemberBytes` 和 `MaxFileBytes`。

| 格式 | 内部累计额度默认值 | 单部件限制说明 |
|---|---|---|
| EPUB、CHM、MSG | 64 MiB，分别统计解压内容、主题页、所读属性 | CHM 默认每项 64 MiB，显式总额度也统计目录 |
| 压缩 OpenDocument | 128 MiB | 正文 XML 默认 48 MiB，嵌入对象 XML 默认 2 MiB |
| DOC、XLS、PPT、RTF、Visio、XPS/OXPS | 256 MiB 解码预算 | Visio、XPS/OXPS 可限制 ZIP 条目 |
| DOCX、XLSX、PPTX | Strict 包默认 2 GiB，普通包可显式设置 | Strict 默认每项 512 MiB，根关系探测默认 64 KiB |
| GLB | 无额外解压 | JSON 块默认 16 MiB |

单图超过 `MaxImageBytes` 时，CAD、DOCX、XLSX 和 PPTX 保留图片块并将 `uri` 留空。SVG 跳过预览，保留文字。旧版 Office、RTF、Visio、OpenDocument、XPS/OXPS 和 Notebook 返回错误。独立位图文件使用 `MaxFileBytes`。单图、文档累计额度和解压限制分别生效。

这些设置不限制进程峰值内存。CAD 只为绘制过的区域分配 RGB 像素块，逐行生成索引色 PNG。提高像素上限或并行数会增加内存需求。

XLSX 及其变体的各连通区域分别按行数乘列数计算，计入区域内的空格位和合并占位。超限时返回错误，不截断文档。处理更大的工作簿时可显式提高上限。

## 源码目录

根目录保留 Go 公共 API 和批量解析入口。`cmd/cooldoc` 是命令行入口，`cli` 负责输出展示。
各格式的解析器在 [internal](internal/) 下，Word、Excel 和 PowerPoint 共用 [office](internal/office/)。
[layout](internal/layout/) 负责文档布局、导出和分块。单元测试跟随实现，跨格式测试放在 [integration](internal/integration/)。

## 测试

在仓库根目录运行 `go test ./...`。只检查[样例](examples/README.md)与预期 Markdown 是否一致时，运行 `go test . -run '^TestExamples(Cad)?Golden$'`。

[性能基准](performance_test.go)在计时前准备样本，覆盖 CAD、CHM、HTML、PPTX、DOCX、Excel 密集表、合并区域、稀疏远列、长文本、连续列表和表格分块。CAD 基准包含完整渲染和图片内嵌，`PNG-B/op` 表示每份图纸中所有 PNG 的原始字节数之和。

```bash
go test . -run '^$' -bench 'Benchmark(XLSX|HybridLongText|TableChunks|ListChunks|Parsers|CAD)' -benchmem -count=3
```

## 致谢

感谢 [go-fast-docs](https://github.com/go-fast-docs) 的 Andrew O'Shei 及贡献者。本项目移植并调整了其中的[旧版 Office 和共用解码器](internal/msbin/README.md)、[RTF](internal/rtf/README.md)、[邮件](internal/email/README.md)、[Visio](internal/visio/README.md)、[XPS](internal/xps/README.md) 和[压缩包处理](internal/archive/README.md)代码。

感谢 [folio](https://github.com/gen2brain/folio) 提供 CHM 解析实现，以及 [Excelize](https://github.com/qax-os/excelize)、[goldmark](https://github.com/yuin/goldmark)、[epub](https://github.com/raitucarp/epub) 和 [gltf](https://github.com/qmuntal/gltf) 等项目的维护者。

感谢 [go-cad](https://github.com/unitedrhino/go-cad) 项目的贡献者。[CAD 读取和渲染代码](internal/cad/NOTICE)由该项目移植和修改，保留 [Apache 2.0 许可证](internal/cad/LICENSE)。

## 许可证

本项目采用 [MIT 许可证](LICENSE)。第三方代码、[字体](assets/cad/README.md)和[样例](examples/NOTICE)的来源及许可见各自目录。
