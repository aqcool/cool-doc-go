# CoolDoc Go — 纯 Go 文档解析库

[English](README_EN.md) | 简体中文

> 把任何文档喂给你的大模型 —— 纯 Go 单二进制,快 1~2 个数量级,复杂页可挂大模型增强。

`cooldoc` 将 PDF、DOC/DOCX、PPT/PPTX、BIFF5/8 XLS/XLSX、OpenDocument、RTF、EPUB、CHM、CSV/TSV、HTML、Markdown、AsciiDoc、邮件、图片、纯文本、CAD 图纸(DWG/DXF)与 GLB 2.0 三维模型解析为统一的 **Document** 布局，便于检索、分块和导出。

> 模块路径为 `github.com/aqcool/cool-doc-go`，Go 包名和命令行工具均为 `cooldoc`。

## 支持的输入格式与解析范围

| 输入类型 | 支持范围与说明 |
|----------|----------------|
| PDF | 文本、页面结构与表格；扫描页可配置 OCR/视觉 Hook。 |
| Word | `.doc`、`.dot`、`.docx`、`.docm`、`.dotx`、`.dotm`、`.rtf`。Word 6/95 以文本提取为主，97–2003 可读取标题、段落、表格和图片。 |
| 演示文稿 | `.ppt`、`.pps`、`.pot`、`.pptx`、`.pptm`、`.ppsx`、`.ppsm`、`.potx`、`.potm`。二进制格式支持 PowerPoint 97–2003。 |
| 表格与数据 | `.xls`、`.xlt`、`.xla`（BIFF5/8）、`.xlsx`、`.xlsm`、`.xltx`、`.xltm`、`.csv`、`.tsv`。XLS 读取公式缓存和常见数字格式。 |
| 电子书与帮助文件 | `.epub` 按 spine 阅读顺序提取章节；`.chm` 按目录主题页提取 HTML 正文。 |
| Visio | VSDX、VSDM、VSTX、VSTM、VSSX、VSSM。读取绘图页、模具、形状文字、属性表和图片。 |
| 固定版式 | XPS、OXPS。读取页面、字形、内嵌图片和标记表格。 |
| 批量输入 | `batch` 可混合读取单文档、ZIP、TAR、GZIP、TGZ 和 TAR.GZ。 |
| OpenDocument | ODT、ODS、ODP、ODG 及对应的平面 XML 和模板格式。 |
| 邮件、日历与联系人 | EML、MBOX、Outlook MSG、TNEF（含 `winmail.dat`）、ICS、VCF、vCard。 |
| 网页与文本 | HTML、Markdown、AsciiDoc、通用 XML、Jupyter Notebook、SRT 和 WebVTT。 |
| CAD 图纸 | DWG（R9–R2018）及 ASCII/二进制 DXF；按图框拆页并提取图框文字。 |
| 三维模型 | GLB 2.0；提取场景、节点、网格、材质及已有属性，不渲染几何或推测工程参数。 |
| 图片 | PNG、JPEG、BMP、WEBP、SVG；栅格图片可选配 OCR。 |
| 其他 | 纯文本及 Document JSON 回读。 |

CAD 预览默认使用内置的 [CoolDoc CAD 字体](assets/cad/README.md)，支持中文和常用工程符号。每份图纸临时解压一份约 10 MiB 的字体文件，所有图框共用，解析结束后删除。临时目录不可写时尝试系统字体，预览可能缺字。文字直接从图纸提取，不依赖预览。

## 输出格式与用途

| 输出 | 内容与适用场景 | API / CLI |
|------|----------------|-----------|
| Markdown | 适合阅读、检索和直接写入知识库；标题、列表、表格等转为 Markdown。 | `ToMarkdown` / `--format md` |
| HTML | 保留结构化文档的网页展示形式。 | `ToHTML` |
| Document JSON | 按原文顺序保存页面和布局块。CLI 默认输出。 | `--format json` |
| `content_list` JSON | 将布局块转为检索条目并保留类型、层级等元数据，适合知识库切片与向量化。 | `ToContentList` / `--format content-list` |
| Outline | 按章节快速查看文档结构。 | `--format outline` |

## 文档布局

命令行和 Go 解析器共用 [Document 定义](document.go)。用 `ParseDocument` 或 `ParseByExt("file.json", data)` 读回。旧 Docling JSON 会返回错误。文件名、哈希等来源信息由调用方另存。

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

`pages` 保留空白页和空工作表。页码从 1 开始，`box` 以左上角为原点，按左、上、右、下排列，归一化到 [0, 1]。工作表用 A1 地址。合并范围依次为从 0 开始的行、列、跨行数和跨列数。合并区域只在左上角存值，普通重复值全部保留。XLSX 优先保存缓存显示值，无缓存时保留公式文本。

图片资源写入 `uri`，说明和脚注通过 `target_id` 关联布局块，分块结果可按块 ID 和位置回查。复杂格式在内存中处理分组和坐标，导出和分块直接消费布局块。

Go 模块路径保持不变。自定义 PDF 视觉钩子使用 `SourceBox` 和 `TableCell` 表示原始坐标和单元格偏移。这些钩子输入只在解析阶段使用。

**JSON 可能包含隐藏工作表和备注。** 可见性、列表符号和代码语言只用于本地渲染，读回 JSON 后按现有字段渲染。分享前请过滤敏感内容。

## 为什么开发这个库

一句话:**让任何文档都能被大模型可靠地读懂——不拖一台 Python 模型服务下水。**

把文档喂给 LLM/RAG 前,先要回答四个问题:

| 痛点 | cooldoc(Go)的答案 |
|------|---------------------|
| 文档格式异构:PDF、Office、网页、邮件、图片各有一套解析栈,拼起来维护成本极高 | 统一入口返回按阅读顺序排列的布局块 |
| 现有高质方案(Python 模型管线)部署重:Python 服务 + 数 GB 布局/表格模型,批量入库、CI、边缘节点很难落地 | 纯 Go 单二进制,`go get` 即用,毫秒~秒级解析,零外部服务 |
| 全靠模型太贵太慢,全靠规则质量有上限 | 混合架构:规则引擎保底,扫描件/图片表格/公式密集页按质量信号自动路由给大模型——模型只用在刀刃上 |
| 模型转写会"幻觉"改数据,入库结果不可信 | 不伪造结果:图表数据从文档自带缓存精确还原,规则不确定的内容保留原始信号并明示,而非猜一个 |

若你的场景是"高保真审阅、扫描件密集",Python 官方 Docling 仍是首选,见下方[差距说明](#与-python-docling-的差距如实说明)。

## 为什么是 cooldoc(Go)

现代文档解析的主流方案是 Python 模型管线(如 Docling):质量高,但需要 Python 服务、加载布局模型,转换一个文档动辄几十秒。**cooldoc(Go)给出另一种工程取舍**:

- ⚡ **快 1~2 个数量级**:纯 Go 规则引擎处理文本型文档毫秒到秒级完成(实测见下),批量摄入十万级文档不再需要 GPU 集群
- 📦 **单二进制部署**:纯 Go 实现,零 Python/零外部服务,`go get` 即用;CI、边缘节点、嵌入式场景同样可跑
- 🧠 **现代混合架构**:规则引擎覆盖结构化内容,扫描件、图片表格、公式密集页自动按页路由给大模型(`OCRHook`/`PDFVisualHook`)——把模型用在刀刃上,而不是每个页面
- 🔒 **不伪造结果**:解析器不确定的内容保留原始信号进入视觉回退,而不是猜一个结构
- 从 `Document` 直接读取页面、表格、图片和说明。

## 架构创新:一个模型接口,替代五组件识别管线

传统文档解析管线的复杂度来自"专用组件堆叠"——识别、布局、表格、公式、阅读顺序各配一个专用模型/引擎:

| 能力 | 传统管线 | cooldoc(Go) |
|------|----------|--------------|
| 文字识别(OCR) | tesseract 等 OCR 引擎 | 规则层:字体/CMap 恢复;识别类 → **大模型钩子** |
| 版面布局 | 布局模型(如 LayoutLMv3) | 规则层:递归 XY-cut 多栏;歧义页 → **大模型钩子** |
| 表格结构 | 表格模型(如 TableFormer) | 规则层:坐标网格恢复(含无边框/跨页);图片表格 → **大模型钩子** |
| 公式识别 | 公式模型 | 规则层:OMML→LaTeX;图片公式 → **大模型钩子** |
| 阅读顺序 | 顺序模型 | 规则层:栏切分 + 锚点排序 |

**确定性结构交给规则引擎**(不需要模型,精确且快),**识别类任务全部收敛到一个多模态大模型接口**(`OCRHook`/`PDFVisualHook`):依赖从"OCR 引擎 + 4 个模型文件"变成"0 个内置模型 + 1 个可选模型接口",部署与升级随之大幅简化——换更强的大模型,整条识别链路一起升级。

## 架构

<p align="center">
  <img src="assets/architecture.svg" alt="cooldoc 架构图" width="100%"/>
</p>

> 架构图右侧的大模型旁路,就是上表全部"识别类"能力的统一接入点。解析器对每页计算质量信号(乱码率、表格候选、公式密度、栏位歧义),只有命中的疑难页才路由给大模型;模型返回结果经强校验与规则文本几何去重合并,失败保留纯 Go 结果——**模型只用在刀刃上,增强永远不破坏既有输出**。

## 性能实测

同一台机器、同一批真实 PDF(Apache-2.0 测试样本),`cooldoc`(Go,无模型)对 Docling `2.x`(CPU 模型管线,同进程预热后计时):

| 文档 | cooldoc(Go) | Python Docling(CPU) | 加速比 |
|------|----------|----------------|--------|
| 学术论文(141 KB,10 页) | **0.31s** | 10.5s | **34×** |
| 技术书稿(1.2 MB,图文混排) | **0.73s** | 111.7s | **153×** |

```mermaid
xychart-beta
    title "PDF 转换耗时(秒,越低越好)"
    x-axis ["论文 141KB", "书稿 1.2MB"]
    y-axis "耗时(秒)" 0 --> 120
    bar [10.5, 111.7]
    bar [0.31, 0.73]
```

> 柱状序列依次为 Python Docling(CPU 模型管线)与 cooldoc(Go 纯规则)。Python 版耗时包含布局/表格模型推理;Go 版不加载任何模型。
>
> **质量取舍请诚实对待**:Docling 的模型管线在复杂版面、图片理解上仍是上限;cooldoc(Go)的策略是规则引擎保底 + 关键页大模型增强,两者互补而非互斥。

## 解析能力对比

| 能力 | cooldoc(纯 Go) | Python Docling | cooldoc + 大模型钩子 |
|------|------------------|----------------|------------------------|
| 文本型 PDF 文字与坐标 | ✅ 纯 Go | ✅ | ✅ |
| 缺 ToUnicode 字体乱码恢复(CJK CMap/嵌入字体) | ✅ 纯 Go | ✅ | ✅ |
| 表格还原(线框/稀疏无边框/跨页合并) | ✅ 纯 Go | ✅ 模型 | ✅(复杂图片表格走视觉) |
| 多栏阅读顺序(递归 XY-cut) | ✅ 纯 Go | ✅ 模型 | ✅ |
| 扫描件 OCR | ➖ 需配置 | ✅ 内置 | ✅ OCRHook 接任意模型 |
| 图片表格 / 公式密集 / 版面歧义页 | ➖ 视觉回退 | ✅ 模型 | ✅ PDFVisualHook 按页增强 |
| 内嵌图片解码(含 JPEG2000/JBIG2/软蒙版) | ✅ 纯 Go | ✅ | ✅ |
| DOCX/PPTX/XLSX 批注·公式·修订·图表·SmartArt | ✅ 纯 Go | ⚠️ 部分 | ✅ |
| JSON 输出 | Document | Python Docling | Document |
| 部署形态 | 单二进制 | Python 服务 + 模型文件 | 单二进制 + 模型 API |

PDF 字体恢复依赖可用的 CMap 或嵌入字体映射。纯 Go 路径会移除已确认的解码伪字符并保留原坐标。可用的 `pdftotext` 可为高乱码率页面或仍有坏字且缺少坐标的页面提供回退。标题判定会把坏字和碎行留在正文，文本提取会合并中文逐字排版产生的合成字距。

## 输入格式对比

| 输入格式 | cooldoc(Go) | Python Docling |
|----------|--------------|-----------------|
| PDF | ✅ | ✅ |
| Word (DOC/DOCX) | ✅ | ✅ |
| PPT / PPTX | ✅ | ✅ |
| Excel (BIFF5/8 XLS/XLSX) / CSV | ✅（XLS 使用公式缓存值） | ✅ |
| HTML | ✅ | ✅ |
| Markdown | ✅ | ✅ |
| AsciiDoc | ✅ | ❌ |
| EML / MSG | ✅ | ✅ |
| CAD 图纸(DWG R9~R2018 / DXF) | ✅(智能拆图,每图框一页) | ❌ |
| GLB 三维模型(GLB 2.0) | ✅(场景、节点、网格、材质与已有属性；不渲染几何) | ❌ |
| 图片 PNG/JPEG/BMP/WEBP/SVG | ✅ | ✅(另支持 TIFF) |
| 纯文本 | ✅ | ✅ |
| Document JSON 回读 | ✅ | — |
| 音频转写(WAV/MP3 ASR) | ❌ 规划中 | ✅ |
| EPUB / CHM | ✅（按章节或主题页提取） | ✅ |
| Apple Pages | ❌ 规划中 | ✅ |
| XML(XBRL/JATS/USPTO)/ usda | 支持通用 XML，专用语义与 usda 待支持 | ✅ |
| LaTeX | ❌ 规划中 | ✅ |
| ZIP 压缩包 | ✅ `batch` | ✅ |

## 输出格式对比

| 输出格式 | cooldoc(Go) | Python Docling |
|----------|--------------|-----------------|
| Markdown | ✅ | ✅ |
| HTML | ✅ | ✅ |
| Document JSON | ✅ | — |
| content_list(检索扁平内容列表) | ✅ | ⚠️ 类似能力 |
| 层级分块(Hierarchical / Hybrid) | ✅ | ✅ |
| 知识库分块(长度/表格/多模态策略) | ✅ | ❌ |
| DocTags | ❌ 规划中 | ✅ |
| 纯文本 | ✅ | ✅ |
| WebVTT(音频字幕) | ❌ | ✅ |

## 支持的格式

| 格式 | 入口函数 | 说明 |
|------|----------|------|
| 按扩展名自动分发 | `ParseByExt` / `ParseByExtWithOptions` | 不知道格式时的首选入口 |
| PDF | `ParsePDF` / `ParsePDFWithOptions` | 坐标归一化、词/行 bbox、字体恢复、内嵌位图、表格、跨页续表、递归 XY-cut;可选 Poppler、OCR 与视觉 Hook |
| Word | `ParseDocx` | Transitional/Strict OOXML、批注回复链、脚注/尾注、修订与域、OMML 公式、图表与 SmartArt/OLE |
| 旧版 Word | `ParseDOC` | 提取正文、标题和结构化表格，缺少可靠分页时省略页码 |
| 旧版 PowerPoint | `ParsePPT` | 保留放映顺序、空白页、图文位置和讲者备注 |
| PPTX | `ParsePPTX` | notes、批注回复链、母版回退、组合元素、图表与复杂 Office 对象 |
| Excel / CSV / TSV | `ParseXLSX` / `ParseCSV` / `ParseTSV` | 隐藏表、threaded comments、显示值与合并范围、透视表、图表工作表 |
| 旧版 Excel | `ParseXLS` | 保留工作表、区域地址、数值和合并范围，公式取缓存值，不重新计算 |
| 电子书 / 帮助文件 | `ParseEPUB` / `ParseCHM` | EPUB 按 spine 阅读顺序、CHM 按目录主题页提取 HTML 正文 |
| HTML | `ParseHTML` | furniture、平铺标题、图片占位、富表格 |
| Markdown | `ParseMarkdown` | 平铺标题、图片占位、GFM 表格 |
| AsciiDoc | `ParseAsciiDoc` | 标题树、列表、字面/源码块 |
| EML 邮件 | `ParseEML` | RFC 5322 头、正文择优、常见字符集、附件名称 |
| CAD 图纸 | `ParseCAD` | DWG(R9~R2018)/DXF(ASCII/二进制)自动识别、智能图框拆分逐框一页(图名标题+渲染图+图框文本)、GBK/UTF-16 中文解码 |
| 三维模型 GLB | `ParseGLB` | GLB 2.0 场景、节点父子关系、网格/渲染材质名称与已有自定义属性;保留节点索引来源,不渲染几何或推测工程参数 |
| 图片 | `ParseImage` | PNG/JPEG/BMP/WEBP/SVG;配置 OCR 后追加识别结构 |
| 纯文本 | `ParseText` | BOM 与控制字符清理 |
| Document JSON | `ParseDocument` | 读取已保存的文档布局 |
| Visio | `ParseVisio` | 2013 及更高版本的 OPC 文件。旧二进制 VSD 暂不支持 |
| XPS / OpenXPS | `ParseXPS` | 按文档序列读取，保留空白页。无 Unicode 文本时尝试从内嵌字体映射字形 |
| 批量解析 | `ParseBatch` | 并行解析、按输入顺序逐项回调 |
| OpenDocument | `ParseODF` | 读取标题、列表、表格、内嵌图片与图表数据，保留工作表、幻灯片、绘图页和备注 |
| RTF | `ParseRTF` | 读取代码页、Unicode、段落、列表、图片和合并表格 |
| 邮件 | `ParseMBOX` / `ParseMSG` / `ParseTNEF` | mboxrd 按信封顺序读取，Outlook 正文优先选择 HTML，其次纯文本和 RTF，仅列出附件名 |
| 日历与联系人 | `ParseICS` / `ParseVCard` | 读取日程、待办、联系人及常用字段，保留时区和重复规则原文 |
| 通用 XML | `ParseXML` | 提取元素名、属性和文本，混合内容按原顺序合并 |
| Jupyter | `ParseNotebook` | nbformat 4，读取 Markdown、代码和已保存的输出 |
| SRT / WebVTT | `ParseSubtitles` | 保留时间范围、字幕和说话人 |

`cooldoc.SupportedFormats()` 和 `cooldoc formats` 使用同一份扩展名列表。`winmail.dat` 按完整文件名识别。`.json` 专用于回读本库的 `Document`。CSV 和 TSV 补齐后最多 400 万个单元格。TSV 固定使用制表符。

解析不会运行 Office 宏或 Notebook 代码。OpenDocument 只读取包内和内嵌资源，ODS 优先保留单元格显示值。RTF 中只有图片的图表保留为图片，缺少大纲标记的段落可能按正文输出。RTF 和邮件底层解码代码在库内维护，见 [RTF 来源](internal/rtf/README.md) 和 [邮件来源](internal/email/README.md)。

### 二进制 Office 文档

使用 Go 1.26 或更高版本构建。[本地解析器](internal/msbin/README.md) 按正文、工作表或幻灯片直接写入 `Document`。构建和解析无需 Office、LibreOffice 或 cgo。

- XLS 每张工作表对应一页，包括空表。整行或整列空白可分隔多个表格，各自保留原始地址。普通重复值全部保留，真实合并范围只有左上角保留值。自定义数字格式可能与 Excel 不完全一致。
- PPT 每张幻灯片对应一页。默认 Markdown 省略备注，`Document` 仍包含备注。JSON 也可能包含隐藏内容，请在分享前检查。
- 支持的加密文件可通过 `ParseByExtWithOptions` 传入 `ParseOptions{OfficePassword: password}`。解析时不执行宏，不下载外部资源。
- 默认输入上限为 128 MiB，最多 4096 张工作表或幻灯片，XLS 工作簿最多保留 100 万个单元格。超限返回错误。

可选的 [LibreOffice 差异测试](internal/msbin/README.md#与-libreoffice-对照) 比较正文、表格、合并范围、图表数据和讲者备注，并交叉验证压缩版与平面版 OpenDocument 的 JSON，以及 RTF 的文字、表格和图片数量。

### EPUB、CHM 真实样本对照

以下是[固定样本](examples/README.md#新增真实样本来源)与 Apache Tika 3.2.2 纯文本输出的历史对照。词项按忽略大小写的英文单词（至少 4 个字母）和数字（至少 2 位）去重统计。

| 样本 | 与 Tika 共有的词项 | 可见效果差异 |
|------|-------------------|--------------|
| EPUB | 12/12 | 按 spine 顺序输出导航页及章节，列表转为 Markdown。 |
| CHM | 4722/4737 | 按目录主题页输出标题、列表和正文；部分 HTML 内容被过滤，与 Tika 纯文本输出并不逐字相同。 |

对照工具只在开发验证时使用；cooldoc 的运行与构建不依赖 Java、Tika 或 cgo。

## 快速上手

```bash
go get github.com/aqcool/cool-doc-go
```

```go
import "github.com/aqcool/cool-doc-go"
```

```go
doc, err := cooldoc.ParseByExt("report.docx", data)
if err != nil {
    return err
}
raw, err := json.Marshal(doc)
if err != nil {
    return err
}
saved, err := cooldoc.ParseDocument(raw)
if err != nil {
    return err
}
fmt.Println(saved.ToMarkdown())
fmt.Println(cooldoc.HierarchicalChunks(saved))
```

旧版文档同样走统一入口，[样本说明](examples/README.md) 列出了来源和测试内容。

```bash
cooldoc parse examples/doc/sample.doc --format md
cooldoc parse examples/xls/merged.xls --format md
cooldoc parse examples/ppt/sample.ppt --format md
cooldoc parse examples/epub/sample.epub --format md
cooldoc parse examples/chm/sample.chm --format md
```

### GLB：提取模型信息

GLB 2.0 可走同一解析入口，输出 Markdown、Document JSON 和 content_list。场景、节点、网格、渲染材质分别组织成章节；节点父子关系、名称和文件已有的自定义属性进入可检索正文。

```go
// data 是已读取的 GLB 文件字节。
doc, err := cooldoc.ParseByExt("设备.glb", data)
if err != nil {
    return err
}

// 可阅读的模型信息，以及按对象章节组织的知识库切片。
md := doc.ToMarkdown()
items := cooldoc.ToContentList(doc, cooldoc.SourceGolight)
chunks := cooldoc.ChunkContentList(items, cooldoc.ContentChunkOptions{})
```

对象名称同时带索引，如 `节点[1] 电机`；属性正文保留 `#/nodes/1/extras` 等 JSON 指针，切片保留对应章节路径。即使节点重名，也能回到原模型核对。设备编号等大整数保持原始 JSON 精度。

默认输入上限为 **128 MiB**，其中 JSON 块最多 **16 MiB**、节点最多 **10,000** 个。当前提取结构与已有属性，不加载外部几何/纹理资源、不解码压缩网格、不生成三维预览，也不根据外观推测尺寸、型号、工程材料或 BOM。

结构、属性精度、统一输出和非法引用处理由 `glb_test.go` 验证；另外已使用标准二进制样本 BoxVertexColors 和 OrientationTest 核验 CLI 的三种输出。上述验证不代表完整几何兼容性验收。

GLB 支持从 **v1.5.0** 开始提供，使用前请升级依赖；v1.4.0 及更早版本不包含此功能。

### 挂载大模型:现代混合解析

```go
doc, err := cooldoc.ParsePDFWithOptions(data, cooldoc.PDFOptions{
    GarbageThreshold: 0.4, // 乱码率超过该值的页触发 OCR
    OCRHook: func(req cooldoc.OCRRequest) (string, error) {
        return myLLMOCR(req) // 接任意 OCR / 多模态模型
    },
    VisualHook: func(req cooldoc.PDFVisualRequest) (cooldoc.PDFVisualResult, error) {
        // req.Prompt 是内置的严格 JSON 提示词;把多模态模型返回解码即可。
        return myStructuredVision(req)
    },
    MaxVisualPages: 20,
})
```

组件对钩子返回值做强校验(标签、置信度、bbox、表格拓扑、防拒答/防复读),无效结果自动重试一次;有效结果与规则文本按几何去重合并,失败则保留纯 Go 结果——**模型增强永远不破坏既有输出**。

### PDF 安全边界

`ParsePDF` 和 `ParseByExt` 默认拒绝超过 50 MiB 或 2000 页的 PDF，并在文本解析前使用 pdfcpu 对对象、XRef、压缩流、图片和递归深度做有界校验。结构超限返回可通过 `errors.Is(err, cooldoc.ErrPDFResourceLimit)` 判断的错误；单张损坏或超限图片只会被跳过，不影响正文。

```go
doc, err := cooldoc.ParsePDFWithOptions(data, cooldoc.PDFOptions{
    Limits: cooldoc.PDFLimits{MaxFileBytes: 100 << 20, MaxPages: 5000},
})
```

未设置或设置为非正值时使用 `DefaultPDFLimits()`，不会关闭限制。OCR 与视觉钩子可优先读取请求中的 `PageData`（安全抽取的单页 PDF），并保留 `Data` 作为原文件兼容字段。

## 单文档大小限制

`ParseByExtWithOptions` 与 `BatchOptions.ParseOptions` 使用相同的 `ParseOptions`。单位为字节，零沿用格式默认值，负数报错。按调用生效，不影响其他任务。直接使用 `ParseXLS`、`ParseXML` 等无选项入口时仍采用默认值。

| 参数 | `parse` 和 `batch` 的命令行参数 | 作用 |
|---|---|---|
| `MaxFileBytes` | `--max-file-bytes` | 每份原始文档，包括从归档展开的文档。所有格式都可设置 |
| `MaxDecodedBytes` | `--max-decoded-bytes` | 下表列出的文档内解压、解码或读取总量 |
| `MaxPartBytes` | `--max-part-bytes` | 单个文档部件，例如 ZIP 条目、GLB JSON 块、CHM 主题或 MSG 属性 |

| 原文件默认上限 | 格式及其扩展名变体 |
|---|---|
| 32 MiB | ICS、VCF、SRT、VTT |
| 48 MiB | XML、平面 OpenDocument（FODT 等） |
| 50 MiB | PDF。若另设正值 `PDFLimits.MaxFileBytes`，两项显式限制取较小值 |
| 64 MiB | TNEF（含 winmail.dat）、IPYNB |
| 128 MiB | DOC、XLS、PPT、RTF、Visio、压缩 OpenDocument、XPS/OXPS、MSG、MBOX、GLB |

其余格式默认沿用原解析器行为。设置 `MaxFileBytes` 可统一提高或降低原文件上限。批量输入、归档成员和文档内部额度分别生效，例如从 ZIP 中读取 150 MiB 的 DOC 需要同时提高 `MaxMemberBytes` 和 `MaxFileBytes`。

| 格式 | 内部累计额度默认值 | 单部件限制说明 |
|---|---|---|
| EPUB、CHM、MSG | 64 MiB，分别统计解压内容、主题页、所读属性 | CHM 默认每项 64 MiB，显式总额度也统计目录 |
| 压缩 OpenDocument | 128 MiB | 正文 XML 默认 48 MiB，嵌入对象 XML 默认 2 MiB |
| DOC、XLS、PPT、RTF、Visio、XPS/OXPS | 256 MiB 解码预算 | Visio、XPS/OXPS 可限制 ZIP 条目 |
| DOCX、XLSX、PPTX | Strict 包默认 2 GiB，普通包可显式设置 | Strict 默认每项 512 MiB，根关系探测默认 64 KiB |
| GLB | 无额外解压 | JSON 块默认 16 MiB |

这些选项不调整图片内嵌输出、文本长度、页数、节点数、PDF 底层解码器等独立限制，也不保证进程内存峰值。

```go
opts := cooldoc.ParseOptions{
    MaxFileBytes:    256 << 20,
    MaxDecodedBytes: 512 << 20,
    MaxPartBytes:     64 << 20,
}
doc, err := cooldoc.ParseByExtWithOptions(name, data, opts)
```

```bash
cooldoc parse report.pdf --max-file-bytes 104857600
cooldoc batch docs.zip --max-member-bytes 268435456 --max-file-bytes 268435456
```

## 压缩包和并行转换

```bash
cooldoc parse flow.vsdx --format md
cooldoc parse book.oxps --out book.json
cooldoc batch archive.zip report.docx drawings.tar.gz -j 4 --out result.jsonl
cooldoc batch archive.zip --max-input-bytes 268435456 --max-member-bytes 67108864 --max-archive-bytes 536870912
cooldoc batch slides.pptx data.tsv.gz --format md | jq -r '.markdown // .error'
```

```go
inputs := []cooldoc.BatchInput{
    {Path: "archive.zip"},
    {Name: "plan.vsdx", Data: data},
}
opts := cooldoc.BatchOptions{
    Workers: 4,
    MaxInputBytes: 256 << 20,
    MaxMemberBytes: 64 << 20,
    MaxArchiveBytes: 512 << 20,
}
err := cooldoc.ParseBatch(ctx, inputs, opts, func(r cooldoc.BatchResult) error {
    if r.Err != nil {
        log.Printf("%s %v", r.Source, r.Err)
        return nil
    }
    return save(r.Source, r.Document)
})
```

每个输入文件或压缩包成员独立生成一条 JSONL 记录，包含 `source` 和 `document`、`markdown` 或 `error` 中的一项。成员来源形如 `archive.zip!/dir/plan.vsdx`。批量外层记录只标识来源和结果，`document` 可直接回读。单文件 `parse` 保持原有输出。批量 `--out` 只创建新文件。

- 回调按输入顺序串行执行，压缩包按成员顺序展开。单项失败后继续，CLI 最终返回 1。Go 调用者检查每项的 `Err`。回调返回错误或取消上下文会停止派发并等待在途解析结束。
- `Workers` 为 0 时采用 `min(4, GOMAXPROCS)`，最多 32。自定义解析钩子需支持并发。设置 `Markdown: true` 后在工作协程中导出，只返回 Markdown。
- 大小限制按字节配置，零使用默认值，负值会在读取前报错。每个顶层包独立计数，嵌套包共享额度。最多 10,000 个成员、3 层嵌套。成员不落盘，拒绝路径穿越、链接和加密成员。提高批量限额后，各格式解析器自身的限制仍然生效。

| Go `BatchOptions` | CLI `batch` | 默认值 | 作用范围 |
|---|---|---|---|
| `MaxInputBytes` | `--max-input-bytes` | 128 MiB | 单个顶层文件或内存输入，压缩包按原文件大小计算 |
| `MaxMemberBytes` | `--max-member-bytes` | 128 MiB | 单个成员展开后的大小，包括内嵌压缩包文件 |
| `MaxArchiveBytes` | `--max-archive-bytes` | 256 MiB | 每个顶层归档累计展开量，包括嵌套展开。TGZ 按解出的 TAR 流计，TAR 成员不重复扣减 |

- Visio 和 XPS 提取可检索内容，不渲染矢量页面。XPS 优先使用声明的阅读顺序和表格结构，未标记表格保留文字。纯图像或轮廓文字没有自动 OCR。

解码与调度逻辑的来源见 [Visio](internal/visio/README.md)、[XPS](internal/xps/README.md) 和 [压缩包](internal/archive/README.md)。

## 命令行工具(CLI)

不想写代码?开箱即用的 `cooldoc` 命令(同为纯 Go 单二进制):

```bash
# 在项目根目录安装当前代码
go install ./cmd/cooldoc

# 新模块发布后也可以直接安装
go install github.com/aqcool/cool-doc-go/cmd/cooldoc@latest

# 渐进式:先看结构地图(章节树/表格/图片,几百字节)
cooldoc parse report.pdf --format outline
# GLB 模型结构与属性：可阅读正文或知识库内容列表
cooldoc parse equipment.glb --format md
cooldoc parse equipment.glb --format content-list --out model.content-list.json
# 通读全文,或按章节精取
cooldoc parse report.pdf --format md
cooldoc parse report.pdf --format md --section 第四章
cooldoc parse report.xlsx --out doc.json
jq '.blocks[] | select(.type == "table") | {regions,table}' doc.json
cooldoc parse doc.json --format md
```

### 大模型 OCR(可选)

```bash
OPENAI_API_KEY=sk-xxx cooldoc parse scan.pdf --format md --ocr
# 更多:OPENAI_BASE_URL(自定义网关)、COOLDOC_OCR_MODEL(模型名,默认 gpt-4o)、--ocr-max-pages(页数预算)
```

`--ocr` 同时挂载逐字 OCR 与结构化视觉两个钩子:扫描页/乱码页/图片表格/公式密集页自动送模型,识别失败自动回退纯 Go 结果,页数预算防失控。任意 OpenAI 兼容多模态模型(vLLM、GLM、Qwen-VL 等)均可使用。

## examples:成果示例(原文 ↔ 识别后的 Markdown)

[`examples/`](examples/) 为常用格式提供"样例源文件 ↔ Markdown 期望输出"的成对对照。以下全部展示**真实世界文档**的实际识别结果:

### Word · 微软官方测试文档(6 个原生图表)

真实 Office 生成的多系列柱状图/折线图文档(微软 Open XML SDK 官方测试资产,MIT 授权):

<p align="center">
  <img src="assets/examples/real-word-chart.png" alt="Word 原生图表文档" width="440"/>
</p>

识别后的 Markdown(节选):图表数据按系列精确还原为可检索表格,缺失单元格如实留空,并附 SVG 语义预览:

````markdown
| 类别 | Series 1 | Series 2 | Series 3 |
| --- | --- | --- | --- |
| Category 1 | 4.3 | 2.4 | 2 |
| Category 2 | 2.5 | 4.4 |  |
| Category 3 | 3.5 | 1.8 | 3 |
| Category 4 | 4.5 | 2.8 | 5 |
````

### PPT · 微软官方演示(3D 饼图)

<p align="center">
  <img src="assets/examples/real-ppt-3dpie.png" alt="PPT 3D 饼图" width="440"/>
</p>

识别后的 Markdown(节选):3D 饼图的季度数据完整还原:

````markdown
| 类别 | Sales |
| --- | --- |
| 1st Qtr | 8.2 |
| 2nd Qtr | 3.2 |
| 3rd Qtr | 1.4 |
| 4th Qtr | 1.2 |
````

### Excel · 微软官方工作簿(OLE 嵌入对象)

<p align="center">
  <img src="assets/examples/real-xlsx-ole.png" alt="Excel OLE 嵌入对象" width="440"/>
</p>

工作簿中的 OLE 嵌入对象按语义分类记录(目标路径、程序标识入 meta,**载荷不执行**)。

### PDF · 真实学术论文(196 页 + 双栏会议论文)

<p align="center">
  <img src="assets/examples/thesis.png" alt="196 页硕士论文" width="380"/>
  <img src="assets/examples/gohotdraw.png" alt="10 页双栏会议论文" width="380"/>
</p>

识别后的 Markdown(节选;两份论文 200+ 页纯 Go 解析约 30 秒):

````markdown
## Evaluating the GO

## Programming Language with

## Design Patterns

by

### Frank Schmager

A thesis
submitted to the Victoria University of Wellington
in partial fulfilment of the requirements for the degree of
Master of Science in Computer Science.

### Abstract

GO is a new object-oriented programming language developed at Google
by Rob Pike, Ken Thompson, and others. ...
````

右侧的 10 页双栏会议论文([gohotdraw-paper.pdf](examples/pdf/gohotdraw-paper.pdf))展示**双栏阅读顺序还原**。

### TXT / CSV / EML · 真实文本类文档

《汤姆·索亚历险记》全书(380KB)、x86 指令集表(3700+ 行)、CPython 标准库的真实 MIME 退信邮件:

````markdown
# Banned file: auto__mail.python.bat in mail from you

From: MAILER DAEMON <>

To: <webmaster@python.org>

Date: Fri, 26 Nov 2004 19:41:44 -0800 (PST)

BANNED FILENAME ALERT

Your message to: xxxxxxx@dot.ca.gov, ...
was blocked by our Spam Firewall. The email you sent with the following
subject has NOT BEEN DELIVERED:
````

邮件头、multipart 正文择优、收件人列表逐项还原;CSV 表与长文本按原样结构化。

### 构造样例(rich-\*)

对 SmartArt、OMML 公式、艺术字、组合图等**复杂对象**提供确定性对照(代码构造、可再生产):公式转 LaTeX(`{E}^{2}=mc`)、SmartArt 流程转语义 SVG 且节点文字进入可检索 caption、组合图按系列类型分列渲染——见 [examples/](examples/) 与 [`examples/README.md`](examples/README.md)。

### 各格式真实样例总览

| 格式 | 真实样本 | 来源 |
|------|----------|------|
| PDF | 196 页硕士论文 + 10 页双栏会议论文 | Victoria University of Wellington(公开论文) |
| Word | 含 6 个原生图表的官方测试文档 | 微软 Open XML SDK 测试资产(MIT) |
| PPT | 含 3D 饼图的官方测试演示 | 微软 Open XML SDK 测试资产(MIT) |
| Excel | 含 OLE 嵌入对象的工作簿 | 微软 Open XML SDK 测试资产(MIT) |
| EML | 真实 MIME 多段退信邮件 | CPython 标准库测试数据(PSF 授权) |
| 纯文本 | 《汤姆·索亚历险记》全书(380KB) | 公版书(pdfcpu testdata) |
| CSV | x86 指令集描述表(3700+ 行) | golang.org/x/arch |
| Markdown | goldmark 项目 README | yuin/goldmark(MIT) |
| AsciiDoc | lzip-go 项目 CHANGELOG | sorairolake/lzip-go(CC-BY-4.0) |
| HTML | Go net/http 包文档页(godoc) | Go 官方文档快照 |

### 亲自跑一遍(无需任何外部服务)

```bash
git clone https://github.com/aqcool/cool-doc-go.git
cd cool-doc-go
go test ./... -run TestExamplesGolden -v   # 常规样例逐字回归
go test . -run 'TestCAD|TestExamplesCadGolden' -v   # CAD 字体、文字、图框、PNG 和渲染效果
```

或在你的代码里直接解析复杂样例:

```go
// go get github.com/aqcool/cool-doc-go
data, _ := os.ReadFile("examples/docx/rich.docx")
md, err := cooldoc.ParseByExtToMarkdown("rich.docx", data)
fmt.Println(md) // 公式 LaTeX、SmartArt 流程 SVG、艺术字与 OLE 分类一目了然
```


## 与 anydoc 的对比(Firecrawl 的 Rust 转换库)

[anydoc](https://github.com/firecrawl/anydoc)(Rust,MIT,1.7 万 Star)与 cooldoc 同属"文档 → LLM 就绪数据"这一层,但取舍不同——anydoc 把**转换层做到极简极快**(14 种格式 → GFM Markdown,中位 4.4ms,无模型无外部服务,扫描 PDF 直接报错 Unsupported);cooldoc 走**结构化深度 + RAG 完整度**路线:

| 维度 | anydoc(Rust) | cooldoc(Go) |
|------|----------------|----------------|
| 定位 | 纯转换层:不做 OCR/chunking/图表语义 | 转换 + 结构化 + RAG 分块,一站到检索 |
| 格式 | 14 种(强在旧二进制 .doc/.ppt/.xls、ODF、RTF、EPUB) | 多种(HTML、Markdown、AsciiDoc、EML、图片、CAD、GLB、DOC、XLS、PPT、ODF、RTF、EPUB、CHM、Document JSON) |
| 输出 | 仅 GFM Markdown | Markdown / HTML / Document JSON/ content_list + 三种分块器 |
| PDF 深度 | 文本型直接提取;扫描件返回 Unsupported(OCR 走 Firecrawl 托管 API) | 文本型深度解析(跨页表格/多栏/字体乱码恢复/JPEG2000-JBIG2-软蒙版);扫描页可挂**自部署**大模型钩子 |
| 图表 | 不解析图表语义 | OOXML 图表数据回填为可检索表格 + SVG 预览 |
| 速度 | 中位 4.4ms(Office 文档,浅转换) | 论文 0.31s / 书稿 0.73s(深度解析口径,比 Python Docling 快 34~153 倍) |
| 失败哲学 | 正确转换或大声失败(明确报错) | 不伪造结果(缺失单元格留空、不确定保留原始信号) |

> 速度口径提示:4.4ms 与 0.31s 不可直接对轰——前者是 Office 文档浅转换,后者是 PDF 深度解析(表格结构/阅读顺序/字体恢复)。两者哲学相近(明确失败优于静默污染),选型看你要"最快拿到干净 Markdown"还是"结构化深度 + RAG 就绪"。

## 与 Python Docling 的差距(如实说明)

以下比较解析质量和部署方式。

### 我们领先的(纯 Go 规则引擎的优势)

- **速度与部署**:文本型文档快 34~153 倍,单二进制零依赖;官方版需要 Python 服务与模型文件(布局/表格/公式模型动辄数 GB)
- **Office 结构化深度**:批注回复链、修订记录、OMML 公式、透视表语义、SmartArt/艺术字/OLE 分类——官方版对 Office 的覆盖相对有限(如修订与部分图表语义不还原)
- **文档内图表数据**:OOXML 图表的缓存数据与公式区域回填为可检索表格;官方版图表理解走视觉模型,数据精度依赖模型
- **额外输出**:content_list 检索列表与知识库分块策略为 RAG 场景定制,官方版无对应物

### 官方版领先的(模型管线的能力上限)

- **扫描件与图片型文档**:官方版内置 OCR 模型管线开箱即用;我们未配置 OCRHook 时对纯扫描页无法产出文字(实测 mountain/VectorApple 等图片型 PDF 只能输出图片资产)
- **复杂版面理解**:像素级布局分割、非矩形版面、旋转扫描页(实测 ITU-T.81 标准封面为旋转扫描,需配置 PDFVisualHook 才能按正确方向读取)——官方模型管线原生处理
- **图片内表格/公式**:官方 TableFormer 模型可直接识别图片表格;我们依赖 VisualHook 按页路由,未配置时保留几何信号不猜结果
- **输入覆盖**:DOC、XLS、EPUB、CHM 已支持内容提取；音频 ASR、Apple Pages、XML 系列(XBRL/JATS/USPTO)、LaTeX 等官方版已支持,我们规划中
- **极端字体文档**:嵌入 CID-keyed CFF 且无映射、加密字体等无法证明字符含义的情况,官方视觉模型仍可"认出"文字,我们保留替换符

### 何时选谁

| 场景 | 建议 |
|------|------|
| 批量文本型文档入库、RAG 切片、CI/边缘部署 | **cooldoc(Go)**:毫秒级、零依赖 |
| 高保真审阅、扫描件密集、图片表格/公式密集 | Python Docling,或 cooldoc(Go)+ 大模型钩子 |
| 两者都要 | 双引擎并用:Go 做基线与路由,Python/模型做疑难页增强 |

> 一句话:**规则能确定的结构我们用纯 Go 做到极致;规则不确定的,我们诚实回退并留好模型接入点,而不是猜一个结果。**

## 目录结构

```
cool-doc-go/
├── cmd/cooldoc/         # 命令行工具
├── cooldoc.go           # 门面:Item、ParseByExt、ParseByExtToMarkdown
├── document.go layout.go # 布局类型与 JSON 读回
├── builder.go          # 解析过程中的临时状态
├── export*.go           # Markdown / HTML 导出
├── contentlist.go       # ToContentList(RAG 内容列表)
├── chunker.go hybrid_chunker.go content_chunk.go # 三种分块策略
├── pdf*.go              # PDF:文本/布局/表格/视觉路由/图片编排
├── docx*.go pptx.go sheet.go # Word / PPT / Excel 解析
├── msbin.go internal/msbin/ # 二进制 DOC / XLS / PPT 解析
├── html.go markdown.go asciidoc.go eml.go image.go text.go table.go cad.go
├── glb.go               # GLB 2.0 模型结构、已有属性与节点来源
├── internal/pdfenc/     # PDF 字节编码层:ToUnicode/CMap/SFNT 恢复、JPX/JBIG2 解码、软蒙版 alpha
├── internal/ooxml/      # Strict OOXML → Transitional 归一化
├── examples/            # 各格式样例源文件 ↔ Markdown 期望输出对照集
└── *_test.go            # 单元、布局及端到端测试
```

## 依赖与致谢

- [pdfcpu](https://github.com/pdfcpu/pdfcpu)(Apache-2.0)— PDF 像素解码基础
- [excelize](https://github.com/qax-os/excelize)(BSD-3-Clause)— XLSX 读写与图表公式回填
- [ledongthuc/pdf](https://github.com/ledongthuc/pdf)(MIT)— PDF 文本坐标基础
- [go-jpeg2000](https://github.com/mrjoshuak/go-jpeg2000)(Apache-2.0)— 纯 Go JPEG 2000 解码
- [gobig2](https://github.com/dkrisman/gobig2)(Apache-2.0)— 纯 Go JBIG2 解码
- [goldmark](https://github.com/yuin/goldmark)(MIT)、[golang.org/x/net](https://pkg.go.dev/golang.org/x/net)、[golang.org/x/text](https://pkg.go.dev/golang.org/x/text)、[golang.org/x/image](https://pkg.go.dev/golang.org/x/image)
- [qmuntal/gltf](https://github.com/qmuntal/gltf)(BSD-2-Clause)— 纯 Go glTF 元数据类型,本入口不加载几何
- [Docling](https://github.com/docling-project/docling)(MIT)— 分块语义的参考实现

## 参与开发

可在 [aqcool/cool-doc-go](https://github.com/aqcool/cool-doc-go) 提交 Issue 或 Pull Request。

## License

[MIT](LICENSE)
