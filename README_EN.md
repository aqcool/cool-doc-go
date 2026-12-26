# CoolDoc Go — Pure-Go Document Parsing

English | [简体中文](README.md)

> Feed any document to your LLM — a single pure-Go binary, 1–2 orders of magnitude faster, with optional LLM enhancement for the hard pages.

`cooldoc` converts PDF, DOC/DOCX, PPT/PPTX, BIFF5/8 XLS/XLSX, OpenDocument, RTF, EPUB, CHM, CSV/TSV, HTML, Markdown, AsciiDoc, email, images, plain text, CAD drawings (DWG/DXF) and GLB 2.0 3D models into a shared **Document** layout.

> The Go module is `github.com/aqcool/cool-doc-go`. The package and CLI are both named `cooldoc`.

## Supported input formats and scope

| Input type | Supported scope |
|------------|-----------------|
| PDF | Text, page structure and tables; OCR/vision hooks can be configured for scanned pages. |
| Word | `.doc`, `.dot`, `.docx`, `.docm`, `.dotx`, `.dotm`, `.rtf`. Word 6/95 support focuses on text. Word 97–2003 can include headings, tables and images. |
| Presentations | `.ppt`, `.pps`, `.pot` (PowerPoint 97–2003), `.pptx`, `.pptm`, `.ppsx`, `.ppsm`, `.potx`, `.potm`. |
| Spreadsheets and data | `.xls`, `.xlt`, `.xla` (BIFF5/8), `.xlsx`, `.xlsm`, `.xltx`, `.xltm`, `.csv`, `.tsv`. XLS reads cached results and common number formats. |
| Ebooks and help files | `.epub` chapters in spine reading order; `.chm` HTML topics in table-of-contents order. |
| Visio | VSDX, VSDM, VSTX, VSTM, VSSX and VSSM. Pages, stencil masters, shape text, properties and pictures. |
| Fixed layout | XPS and OXPS pages, glyph runs, embedded images and tagged tables. |
| Batch input | `batch` accepts documents, ZIP, TAR, GZIP, TGZ and TAR.GZ together. |
| OpenDocument | ODT, ODS, ODP and ODG, including flat XML and template variants. |
| Email, calendars and contacts | EML, MBOX, Outlook MSG, TNEF (including `winmail.dat`), ICS, VCF and vCard. |
| Web and text | HTML, Markdown, AsciiDoc, generic XML, Jupyter notebooks, SRT and WebVTT. |
| CAD drawings | DWG (R9–R2018) and ASCII/binary DXF; splits by drawing frame and extracts frame text. |
| 3D models | GLB 2.0 scenes, nodes, meshes, materials and existing properties; no geometry rendering or engineering inference. |
| Images | PNG, JPEG, BMP, WEBP and SVG; OCR can be configured for raster images. |
| Other | Plain text and Document JSON read-back. |

CAD previews use the embedded [CoolDoc CAD font](assets/cad/README.md) for Chinese text and common engineering symbols. All sheets share a temporary font file of about 10 MiB per drawing. Parsing removes the file on return. If the temporary directory is unwritable, the renderer tries system fonts, which may lack some glyphs. Text extraction reads drawing entities independently of the preview.

## Output formats and use cases

| Output | Content and use | API / CLI |
|--------|----------------|-----------|
| Markdown | Readable text for search and knowledge bases, with headings, lists and tables converted to Markdown. | `ToMarkdown` / `--format md` |
| HTML | Web-friendly rendering of the structured document. | `ToHTML` |
| Document JSON | Pages and blocks in reading order. CLI default. | `--format json` |
| `content_list` JSON | Turns blocks into retrieval items while keeping type and hierarchy metadata for chunking and embedding. | `ToContentList` / `--format content-list` |
| Outline | Quick view of document structure. | `--format outline` |

## Document layout

The CLI and Go parsers share the [Document type](document.go). Pass the resulting JSON to `ParseDocument` or `ParseByExt("file.json", data)`. The reader rejects the old Docling schema. Applications supply source names and hashes separately.

~~~json
{
  "pages": [{"name":"Stock"},{}],
  "blocks": [
    {"id":"t","type":"table","regions":[{"page":1,"range":"A1:B2"}],
     "table":{"rows":[["ID",""],["001","001"]],"header_rows":1,"merges":[[0,0,1,2]]}},
    {"id":"c","type":"caption","target_id":"t","text":"Closing stock"}
  ]
}
~~~

Pages include blank pages and sheets. Region page numbers start at 1. Boxes use normalized left, top, right and bottom coordinates from the top left. Sheets use A1 addresses. Merges store zero-based row and column followed by height and width. Only the top-left cell holds text. Repeated values outside merges are preserved. XLSX uses cached display values, falling back to the formula when no value is available.

Images use `uri`. Captions and footnotes link to block IDs. Chunk metadata carries block IDs and regions. Complex parsers resolve groups and positions in memory. Exports consume the resulting blocks directly.

The Go module path is unchanged. Custom PDF visual hooks use `SourceBox` and `TableCell` for the original coordinates and cell offsets. These hook inputs stay separate from the document format.

**JSON can include hidden sheets and notes.** Visibility, list markers and code languages are local rendering hints. After JSON read-back, rendering uses the fields available in the document. Filter sensitive content before sharing.

## Why this library exists

One sentence: **make any document reliably readable by LLMs — without dragging a Python model
service along.**

Before feeding documents to an LLM/RAG pipeline, four questions must be answered:

| Pain point | cooldoc (Go)'s answer |
|------------|------------------------|
| Heterogeneous formats: PDF, Office, web, email and images each need their own parsing stack, and stitching them together is expensive to maintain | One API returns ordered blocks for all formats. |
| High-quality options (Python model pipelines) are heavy: a Python service plus multi-GB layout/table models — hard to run for bulk ingestion, CI and edge nodes | Pure Go, single binary, `go get` and go; millisecond-to-second parsing with zero external services |
| All-model is slow and costly; all-rules caps the quality | Hybrid architecture: a rule-engine baseline, with scanned pages, image tables and formula-dense pages auto-routed to your LLM by quality signals — the model is spent only where it matters |
| Model transcription "hallucinates" data, so ingested results cannot be trusted | Never fabricate: chart data is restored exactly from the document's own caches; content the rules cannot determine keeps its raw signal explicitly instead of a guess |

If your scenario is high-fidelity review or scan-heavy corpora, the Python original remains the
first choice — see the [gaps section](#gaps-vs-python-docling-stated-honestly) below.

## Why cooldoc (Go)

The mainstream approach to modern document parsing is a Python model pipeline (e.g. Docling): high quality, but it needs a Python service, loads layout models, and can take tens of seconds per document. **cooldoc (Go) makes a different engineering trade-off**:

- ⚡ **1–2 orders of magnitude faster**: the pure-Go rule engine handles text-based documents in milliseconds to seconds (benchmarks below); ingesting millions of documents no longer requires a GPU fleet
- 📦 **Single-binary deployment**: pure Go, zero Python, zero external services — `go get` and go; runs equally well in CI, on edge nodes and in embedded settings
- 🧠 **Modern hybrid architecture**: the rule engine covers structured content, while scanned pages, image tables and formula-dense pages are automatically routed to your LLM page by page (`OCRHook`/`PDFVisualHook`) — spend model tokens where they matter, not on every page
- 🔒 **Never fabricates**: content the parser is unsure about keeps its raw signal and falls back to vision, instead of guessing a structure
- Read pages, tables, images and captions directly from `Document`.

## Architecture innovation: one model interface replaces a five-component pipeline

The complexity of traditional document-parsing pipelines comes from stacking specialized
components — one engine or model each for recognition, layout, tables, formulas and reading
order:

| Capability | Traditional pipeline | cooldoc (Go) |
|------------|----------------------|--------------|
| Text recognition (OCR) | OCR engines like tesseract | Rules: font/CMap recovery; recognition → **LLM hook** |
| Page layout | layout models (e.g. LayoutLMv3) | Rules: recursive XY-cut columns; ambiguous pages → **LLM hook** |
| Table structure | table models (e.g. TableFormer) | Rules: coordinate grid recovery (borderless & cross-page); image tables → **LLM hook** |
| Formula recognition | formula models | Rules: OMML→LaTeX; image formulas → **LLM hook** |
| Reading order | order models | Rules: column splitting + anchor sorting |

**Deterministic structure goes to the rule engine** (no models needed — exact and fast);
**recognition tasks converge into a single multimodal-LLM interface** (`OCRHook`/`PDFVisualHook`):
dependencies drop from "an OCR engine plus 4 model files" to "zero built-in models plus one
optional model interface", so deployment and upgrades simplify accordingly — swap in a stronger
LLM and the whole recognition chain upgrades together.

## Architecture

<p align="center">
  <img src="assets/architecture.svg" alt="cooldoc architecture" width="100%"/>
</p>

> The LLM side path on the right of the diagram is the single entry point for every "recognition"
> capability in the table above. The parser computes per-page quality signals (garbage ratio, table candidates, formula density,
> column ambiguity) and routes only the hard pages to your LLM. Model results are strictly
> validated and merged with rule text by geometry; failures keep the pure-Go output —
> **the model is spent only where it matters and never breaks existing results**.

## Benchmarks

Same machine, same real-world PDFs (Apache-2.0 test samples). `cooldoc` (Go, no models) vs Docling `2.x` (CPU model pipeline, timed in-process after warm-up):

| Document | cooldoc (Go) | Python Docling (CPU) | Speed-up |
|----------|----------|---------------|----------|
| Research paper (141 KB, 10 pages) | **0.31s** | 10.5s | **34×** |
| Technical book (1.2 MB, mixed text & images) | **0.73s** | 111.7s | **153×** |

```mermaid
xychart-beta
    title "PDF conversion time (seconds, lower is better)"
    x-axis ["Paper 141KB", "Book 1.2MB"]
    y-axis "Time (seconds)" 0 --> 120
    bar [10.5, 111.7]
    bar [0.31, 0.73]
```

> Bar series: Python Docling (CPU model pipeline) then cooldoc (Go rule engine). The Python time includes layout/table model inference; the Go version loads no models.
>
> **An honest note on quality**: Docling's model pipeline is still the ceiling for complex layouts and image understanding. cooldoc (Go)'s strategy is a rule-engine baseline plus LLM enhancement on the pages that need it — the two are complementary, not mutually exclusive.

## Parsing capability comparison

| Capability | cooldoc (Go) | Python Docling | cooldoc (Go) + LLM hooks |
|------|--------------------|----------------|----------------------|
| Text-based PDF words with coordinates | ✅ pure Go | ✅ | ✅ |
| Garbled-font recovery (CJK CMap / embedded fonts) | ✅ pure Go | ✅ | ✅ |
| Table recovery (ruled / borderless / cross-page merge) | ✅ pure Go | ✅ model | ✅ (image tables via vision) |
| Multi-column reading order (recursive XY-cut) | ✅ pure Go | ✅ model | ✅ |
| OCR for scanned pages | ➖ opt-in | ✅ built-in | ✅ OCRHook with any model |
| Image tables / formula-dense / ambiguous layouts | ➖ vision fallback | ✅ model | ✅ PDFVisualHook per page |
| Embedded image decoding (JPEG2000/JBIG2/soft masks) | ✅ pure Go | ✅ | ✅ |
| DOCX/PPTX/XLSX comments·formulas·revisions·charts·SmartArt | ✅ pure Go | ⚠️ partial | ✅ |
| JSON | Document | Python Docling | Document |
| Deployment | single binary | Python service + models | single binary + model API |

PDF font recovery depends on the available CMaps or embedded font mappings. The Go parser removes confirmed decoding artifacts while preserving surrounding text coordinates. If available, `pdftotext` can recover pages with a high error rate or pages whose recovered text still has undecoded glyphs and lacks coordinates. Heading detection leaves malformed text and fragments in the body, and text extraction joins Chinese characters separated by generated layout spacing.

## Supported input formats

| Input format | cooldoc (Go) | Python Docling |
|--------------|--------------|-----------------|
| PDF | ✅ | ✅ |
| Word (DOC/DOCX) | ✅ | ✅ |
| PPT / PPTX | ✅ | ✅ |
| Excel (BIFF5/8 XLS/XLSX) / CSV | ✅ (XLS cached values) | ✅ |
| HTML | ✅ | ✅ |
| Markdown | ✅ | ✅ |
| AsciiDoc | ✅ | ❌ |
| EML / MSG | ✅ | ✅ |
| CAD drawings (DWG R9–R2018 / DXF) | ✅ (smart sheet split, one page per frame) | ❌ |
| GLB 3D models (GLB 2.0) | ✅ (scenes, nodes, meshes, materials and existing properties; no geometry rendering) | ❌ |
| Images PNG/JPEG/BMP/WEBP/SVG | ✅ | ✅ (also TIFF) |
| Plain text | ✅ | ✅ |
| Document JSON (read back) | ✅ | — |
| Audio transcription (WAV/MP3 ASR) | ❌ planned | ✅ |
| EPUB / CHM | ✅ (chapter/topic extraction) | ✅ |
| Apple Pages | ❌ planned | ✅ |
| XML (XBRL/JATS/USPTO) / usda | Generic XML only | ✅ |
| LaTeX | ❌ planned | ✅ |
| ZIP archives | ✅ `batch` | ✅ |

## Supported output formats

| Output format | cooldoc (Go) | Python Docling |
|---------------|--------------|-----------------|
| Markdown | ✅ | ✅ |
| HTML | ✅ | ✅ |
| Document JSON | ✅ | — |
| content_list (flat retrieval list) | ✅ | ⚠️ similar |
| Hierarchical / Hybrid chunking | ✅ | ✅ |
| Knowledge-base chunking (length/table/multimodal strategy) | ✅ | ❌ |
| DocTags | ❌ planned | ✅ |
| Plain text | ✅ | ✅ |
| WebVTT (audio captions) | ❌ | ✅ |

## Supported Formats

| Format | Entry functions | Notes |
|--------|-----------------|-------|
| Auto-detect by extension | `ParseByExt` / `ParseByExtWithOptions` | Preferred entry when the format is unknown |
| PDF | `ParsePDF` / `ParsePDFWithOptions` | Coordinate normalization, word/line bboxes, font recovery, embedded bitmaps, tables, cross-page merging, recursive XY-cut; optional Poppler, OCR and vision hooks |
| Word | `ParseDocx` | Transitional/Strict OOXML, comment threads, footnotes/endnotes, tracked changes & fields, OMML formulas, charts and SmartArt/OLE |
| Binary Word | `ParseDOC` | Body text, headings and structured tables. Page numbers are omitted when unavailable. |
| Binary PowerPoint | `ParsePPT` | Slide order, blank slides, image placement and speaker notes |
| PPTX | `ParsePPTX` | Notes, comment threads, layout/master fallback, grouped shapes, charts and complex Office objects |
| Excel / CSV / TSV | `ParseXLSX` / `ParseCSV` / `ParseTSV` | Hidden sheets, threaded comments, display values and merges, pivot tables, chart sheets |
| Binary Excel | `ParseXLS` | Sheets, ranges, merged cells and cached formula results. Formulas are not recalculated. |
| Ebooks / help files | `ParseEPUB` / `ParseCHM` | EPUB spine order and CHM HTML topic extraction |
| HTML | `ParseHTML` | Furniture, flattened headings, image placeholders, rich tables |
| Markdown | `ParseMarkdown` | Flattened headings, image placeholders, GFM tables |
| AsciiDoc | `ParseAsciiDoc` | Heading tree, lists, literal/source blocks |
| EML | `ParseEML` | RFC 5322 headers, best-body selection, common charsets, attachment names |
| CAD drawings | `ParseCAD` | DWG (R9–R2018) / DXF (ASCII/binary) auto-detection, smart sheet splitting with one page per frame (sheet title + rendered image + frame texts), GBK/UTF-16 CJK decoding |
| GLB 3D models | `ParseGLB` | GLB 2.0 scenes, node relationships, mesh/render material names and existing custom properties; preserves indexed object sources without geometry rendering or engineering inference |
| Images | `ParseImage` | PNG/JPEG/BMP/WEBP/SVG; adds recognition results when OCR is configured |
| Plain text | `ParseText` | BOM and control-character cleanup |
| Document JSON | `ParseDocument` | Read a saved layout |
| Visio | `ParseVisio` | OPC packages from Visio 2013 onwards. Legacy binary VSD is unsupported. |
| XPS / OpenXPS | `ParseXPS` | Fixed-document order, blank pages and glyph lookup from embedded fonts when Unicode text is missing |
| Batch | `ParseBatch` | Parallel parsing with a serial callback in input order |
| OpenDocument | `ParseODF` | Headings, lists, tables, embedded images, chart data, sheets, slides, drawing pages and notes |
| RTF | `ParseRTF` | Code pages, Unicode, paragraphs, lists, images and merged tables |
| Mail | `ParseMBOX` / `ParseMSG` / `ParseTNEF` | mboxrd in envelope order. Outlook prefers HTML, then plain text, then RTF. Attachments are listed by name only. |
| Calendar and contacts | `ParseICS` / `ParseVCard` | Events, tasks, contact fields, time zones and recurrence rules |
| Generic XML | `ParseXML` | Element names, attributes and text with mixed content in reading order |
| Jupyter | `ParseNotebook` | nbformat 4 Markdown, code and saved outputs |
| SRT / WebVTT | `ParseSubtitles` | Timestamps, cues and speaker names |

`cooldoc.SupportedFormats()` and `cooldoc formats` share a registry. The parser recognizes `winmail.dat` by its full filename. The `.json` extension is reserved for saved `Document` layouts. CSV and TSV tables can contain up to four million cells after padding. TSV always uses tabs.

Office macros and notebook code are never executed. OpenDocument reads only embedded or in-package resources. ODS prefers displayed values. RTF charts exported as pictures remain pictures, and paragraphs without outline metadata may appear as body text. See the local [RTF](internal/rtf/README.md) and [mail](internal/email/README.md) decoder notes for attribution.

### Binary Office files

Build with Go 1.26 or later. The [local reader](internal/msbin/README.md) fills `Document` one body, worksheet or slide at a time. It runs without Office, LibreOffice or cgo.

- Each sheet or slide has a page, including blank ones. Blank rows or columns can separate tables, each with its original range. Repeated cell values are preserved. Only the top-left cell of a merge carries a value. Custom number formats may differ from Excel.
- Default Markdown omits speaker notes. Document JSON can include notes and hidden content. Review it before sharing.
- For supported encrypted files, pass `ParseOptions{OfficePassword: password}` to `ParseByExtWithOptions`. The reader does not run macros or download external resources.
- By default, the reader rejects inputs over 128 MiB, more than 4,096 sheets or slides, and workbooks exceeding one million retained cells.

Run `python3 testdata/legacy/compare_libreoffice.py` for an optional comparison against LibreOffice. The test compares text, tables, merged ranges, chart data and speaker notes. It also checks packed and flat OpenDocument JSON for equality and compares RTF text, tables and image counts.

## Quick Start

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

### GLB: model metadata for knowledge bases

GLB 2.0 uses the same entry point and produces Markdown, Document JSON and content-list output. Scenes, nodes, meshes and rendering materials become separate sections; names, node relationships and existing custom properties become searchable text.

```go
// data contains the GLB bytes.
doc, err := cooldoc.ParseByExt("equipment.glb", data)
if err != nil {
    return err
}

// Readable metadata and knowledge-base chunks grouped by object section.
md := doc.ToMarkdown()
items := cooldoc.ToContentList(doc, cooldoc.SourceGolight)
chunks := cooldoc.ChunkContentList(items, cooldoc.ContentChunkOptions{})
```

Objects retain their indices alongside names. Property text includes JSON pointers such as `#/nodes/1/extras`, and chunks retain section paths, so duplicate names remain distinguishable. Large integer identifiers preserve their original JSON precision.

The default input limit is **128 MiB**, with at most **16 MiB** of JSON and **10,000 nodes**. This parser extracts structure and existing properties. It does not load external geometry/textures, decompress meshes, render 3D previews or infer dimensions, model numbers, engineering materials or BOMs from appearance.

`glb_test.go` covers structure, property precision, unified outputs and invalid references. The standard binary samples BoxVertexColors and OrientationTest have also been checked through all three CLI output formats. These checks do not establish complete geometry compatibility.

GLB support is available from **v1.5.0**. Upgrade the dependency before use; v1.4.0 and earlier versions do not include this feature.

### Attach an LLM: modern hybrid parsing

```go
doc, err := cooldoc.ParsePDFWithOptions(data, cooldoc.PDFOptions{
    GarbageThreshold: 0.4, // pages above this garbage ratio trigger OCR
    OCRHook: func(req cooldoc.OCRRequest) (string, error) {
        return myLLMOCR(req) // plug in any OCR / multimodal model
    },
    VisualHook: func(req cooldoc.PDFVisualRequest) (cooldoc.PDFVisualResult, error) {
        // req.Prompt is the built-in strict JSON prompt; decode the model output into the struct.
        return myStructuredVision(req)
    },
    MaxVisualPages: 20,
})
```

Hook results are strictly validated (labels, confidence, bboxes, table topology, anti-refusal and
anti-repetition) with one automatic retry; valid objects are merged with rule text by geometry and
failures keep the pure-Go result — **model enhancement never breaks existing output**.

### PDF safety limits

`ParsePDF` and `ParseByExt` reject PDFs larger than 50 MiB or 2,000 pages by default. Before text
extraction, pdfcpu validates object, XRef, stream, image, and recursion limits. Structural limit
errors match `errors.Is(err, cooldoc.ErrPDFResourceLimit)`; a corrupt or oversized individual image
is skipped without discarding text.

```go
doc, err := cooldoc.ParsePDFWithOptions(data, cooldoc.PDFOptions{
    Limits: cooldoc.PDFLimits{MaxFileBytes: 100 << 20, MaxPages: 5000},
})
```

Unset or non-positive fields use `DefaultPDFLimits()` and never disable protection. OCR and vision
hooks can prefer `PageData`, the safely extracted single-page PDF, while `Data` remains the original
file for backward compatibility.

## Per-document size limits

`ParseByExtWithOptions` and `BatchOptions.ParseOptions` share the same `ParseOptions`. Limits are in bytes and apply to one call. Zero keeps the format default. Negative values return an error. Functions without options such as `ParseXLS` and `ParseXML` keep their defaults.

| Option | Flag for both `parse` and `batch` | Scope |
|---|---|---|
| `MaxFileBytes` | `--max-file-bytes` | Each original document, including extracted archive members, for all formats |
| `MaxDecodedBytes` | `--max-decoded-bytes` | Cumulative document decoding or reads for the formats below |
| `MaxPartBytes` | `--max-part-bytes` | One document part such as a ZIP entry, GLB JSON chunk, CHM topic or MSG property |

| Default input limit | Formats and their variants |
|---|---|
| 32 MiB | ICS, VCF, SRT, VTT |
| 48 MiB | XML and flat OpenDocument files such as FODT |
| 50 MiB | PDF. If both this option and `PDFLimits.MaxFileBytes` are explicitly positive, the smaller value applies |
| 64 MiB | TNEF including winmail.dat, IPYNB |
| 128 MiB | DOC, XLS, PPT, RTF, Visio, packaged OpenDocument, XPS/OXPS, MSG, MBOX, GLB |

Other formats retain their previous defaults. `MaxFileBytes` can raise or lower input limits. Batch input, archive member and document limits apply independently. For a 150 MiB DOC in a ZIP, raise both `MaxMemberBytes` and `MaxFileBytes`.

| Format | Default cumulative budget | Part limits |
|---|---|---|
| EPUB, CHM, MSG | 64 MiB for expanded entries, topic pages or selected properties respectively | CHM defaults to 64 MiB per part. Explicit totals include the table of contents |
| Packaged OpenDocument | 128 MiB | 48 MiB for content XML, 2 MiB for embedded object XML |
| DOC, XLS, PPT, RTF, Visio, XPS/OXPS | 256 MiB decoding budget | ZIP entries can be limited for Visio and XPS/OXPS |
| DOCX, XLSX, PPTX | 2 GiB for Strict packages. Explicit limits apply to regular packages too | Strict defaults to 512 MiB per entry. The root relationships probe defaults to 64 KiB |
| GLB | No separate decompression | 16 MiB JSON chunk |

Image embedding, text, page and node counts, and low-level PDF decoder limits remain independent. These settings do not cap peak process memory.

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

## Archives and parallel conversion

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

Each JSONL record has a `source` such as `archive.zip!/dir/plan.vsdx` and one of `document`, `markdown` or `error`. The nested document uses the single-file layout. The `parse` command keeps its existing output. Batch `--out` creates a new file exclusively.

- Callbacks run serially in input and archive member order. An item failure leaves later files in the queue and sets CLI exit status 1. Inspect each `Err` in Go. Returning an error from the callback or canceling the context stops dispatch and waits for in-flight parsers.
- Zero workers selects `min(4, GOMAXPROCS)`, with a maximum of 32 workers. Hooks must be concurrency-safe. With `Markdown: true` workers render Markdown and release the document.
- Set byte limits per batch. Zero selects the default and negative values fail before reading. Each top-level archive has its own budget shared with nested archives, up to 10,000 entries and three nesting levels. Entries remain in memory. Traversal paths, links and encrypted members are rejected. Individual format limits still apply.

| Go `BatchOptions` | CLI `batch` | Default | Scope |
|---|---|---|---|
| `MaxInputBytes` | `--max-input-bytes` | 128 MiB | Each top-level file or in-memory input, measured before expansion |
| `MaxMemberBytes` | `--max-member-bytes` | 128 MiB | Each expanded member, including nested archive files |
| `MaxArchiveBytes` | `--max-archive-bytes` | 256 MiB | Total expansion of a top-level archive, including nested expansion. TGZ charges the decoded TAR stream once, without counting TAR members again |

- Visio and XPS extract searchable content without rendering vector pages. XPS uses declared reading order and tagged tables when available. Untagged tables yield text. There is no automatic OCR for images or outlined lettering.

See the [Visio](internal/visio/README.md), [XPS](internal/xps/README.md) and [archive](internal/archive/README.md) source notes.

## Command Line Tool (CLI)

Prefer a terminal? The `cooldoc` command ships in the same pure-Go single binary:

```bash
# Install from the repository root
go install ./cmd/cooldoc

# Once the new module is published
go install github.com/aqcool/cool-doc-go/cmd/cooldoc@latest

# Progressive disclosure: a tiny structure map first (headings/tables/images)
cooldoc parse report.pdf --format outline
# GLB structure and properties: readable text or knowledge-base content list
cooldoc parse equipment.glb --format md
cooldoc parse equipment.glb --format content-list --out model.content-list.json
# Full read, or drill into one chapter
cooldoc parse report.pdf --format md
cooldoc parse report.pdf --format md --section 第四章
cooldoc parse report.xlsx --out doc.json
jq '.blocks[] | select(.type == "table") | {regions,table}' doc.json
cooldoc parse doc.json --format md
```

### Optional LLM-powered OCR

```bash
OPENAI_API_KEY=sk-xxx cooldoc parse scan.pdf --format md --ocr
# More: OPENAI_BASE_URL (custom gateway), COOLDOC_OCR_MODEL (default gpt-4o), --ocr-max-pages (page budget)
```

`--ocr` mounts both hooks (verbatim OCR + structured vision): scanned pages, garbled pages, image tables and formula-dense pages route to the model automatically; failures fall back to pure-Go results, and a page budget keeps costs sane. Any OpenAI-compatible multimodal model (vLLM, GLM, Qwen-VL, ...) works.

## examples: results showcase (source ↔ recognized Markdown)

[`examples/`](examples/) ships a "source file ↔ expected Markdown" pair per supported format.
Everything below shows recognition results on **real-world documents**:

### Word · Microsoft official test document (6 native charts)

A multi-series column/line chart document produced by real Office (Microsoft Open XML SDK
official test assets, MIT licensed):

<p align="center">
  <img src="assets/examples/real-word-chart.png" alt="Word native charts" width="440"/>
</p>

Recognized Markdown (excerpt): chart data restored per series as a searchable table, missing
cells left honestly empty, plus an SVG semantic preview:

````markdown
| 类别 | Series 1 | Series 2 | Series 3 |
| --- | --- | --- | --- |
| Category 1 | 4.3 | 2.4 | 2 |
| Category 2 | 2.5 | 4.4 |  |
| Category 3 | 3.5 | 1.8 | 3 |
| Category 4 | 4.5 | 2.8 | 5 |
````

### PPT · Microsoft official deck (3D pie)

<p align="center">
  <img src="assets/examples/real-ppt-3dpie.png" alt="PPT 3D pie" width="440"/>
</p>

Recognized Markdown (excerpt): quarterly data of the 3D pie fully restored:

````markdown
| 类别 | Sales |
| --- | --- |
| 1st Qtr | 8.2 |
| 2nd Qtr | 3.2 |
| 3rd Qtr | 1.4 |
| 4th Qtr | 1.2 |
````

### Excel · Microsoft official workbook (OLE embedded objects)

<p align="center">
  <img src="assets/examples/real-xlsx-ole.png" alt="Excel OLE objects" width="440"/>
</p>

OLE embedded objects are recorded by semantic classification (target path and program id go
into meta; **payloads are never executed**).

### PDF · real academic papers (196-page thesis + two-column paper)

<p align="center">
  <img src="assets/examples/thesis.png" alt="196-page thesis" width="380"/>
  <img src="assets/examples/gohotdraw.png" alt="10-page two-column paper" width="380"/>
</p>

Recognized Markdown (excerpt; both papers, 200+ pages, parse in ~30s in pure Go):

````markdown
## Evaluating the GO

## Programming Language with

## Design Patterns

by

### Frank Schmager

A thesis
submitted to the Victoria University of Wellington
...

### Abstract

GO is a new object-oriented programming language developed at Google
by Rob Pike, Ken Thompson, and others. ...
````

The 10-page two-column conference paper on the right
([gohotdraw-paper.pdf](examples/pdf/gohotdraw-paper.pdf)) demonstrates **multi-column
reading-order recovery**.

### TXT / CSV / EML · real text documents

The Adventures of Tom Sawyer (full book, 380KB), the x86 instruction-set table (3,700+ rows)
and a real MIME bounce mail from the CPython stdlib:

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

Headers, best-body selection from multipart and recipient lists are restored item by item;
CSV tables and long text keep their structure.

### Constructed samples (rich-*)

For SmartArt, OMML formulas, WordArt and combo charts we provide deterministic pairs (built
from code, reproducible): formulas become LaTeX (`{E}^{2}=mc`), SmartArt flows become semantic
SVGs with node text in searchable captions, combo charts render per series type — see
[examples/](examples/) and [`examples/README.md`](examples/README.md).

### Real-world samples per format

| Format | Real sample | Source |
|--------|-------------|--------|
| PDF | 196-page master's thesis + 10-page two-column paper | Victoria University of Wellington (public thesis) |
| Word | official test document with 6 native charts | Microsoft Open XML SDK test assets (MIT) |
| PPT | official test deck with a 3D pie chart | Microsoft Open XML SDK test assets (MIT) |
| Excel | workbook with OLE embedded objects | Microsoft Open XML SDK test assets (MIT) |
| EML | real MIME multipart bounce mail | CPython stdlib test data (PSF licensed) |
| Plain text | The Adventures of Tom Sawyer, full book (380KB) | public domain (pdfcpu testdata) |
| CSV | x86 instruction set table (3,700+ rows) | golang.org/x/arch |
| Markdown | goldmark project README | yuin/goldmark (MIT) |
| AsciiDoc | lzip-go project CHANGELOG | sorairolake/lzip-go (CC-BY-4.0) |
| HTML | Go net/http package doc page (godoc) | Go official docs snapshot |

### Run it yourself (no external services needed)

```bash
git clone https://github.com/aqcool/cool-doc-go.git
cd cool-doc-go
go test ./... -run TestExamplesGolden -v   # exact Markdown checks for regular samples
go test . -run 'TestCAD|TestExamplesCadGolden' -v   # CAD fonts, text, sheets, PNG and rendering
```

Or parse the complex samples directly in your own code:

```go
// go get github.com/aqcool/cool-doc-go
data, _ := os.ReadFile("examples/docx/rich.docx")
md, err := cooldoc.ParseByExtToMarkdown("rich.docx", data)
fmt.Println(md) // formula LaTeX, SmartArt flow SVG, WordArt & OLE classification at a glance
```


## Comparison with anydoc (Firecrawl's Rust converter)

[anydoc](https://github.com/firecrawl/anydoc) (Rust, MIT, 17k stars) and cooldoc both serve the
"documents → LLM-ready data" layer, with different trade-offs — anydoc pushes the **conversion
layer to be minimal and blazing fast** (14 formats → GFM Markdown, 4.4ms median, no models, no
external services, scanned PDFs rejected with Unsupported); cooldoc takes the **structural depth
+ RAG completeness** route:

| Dimension | anydoc (Rust) | cooldoc (Go) |
|-----------|----------------|----------------|
| Positioning | Pure conversion: no OCR, no chunking, no chart semantics | Conversion + structure + RAG chunking, one stop to retrieval |
| Formats | 14 (strong on legacy binary .doc/.ppt/.xls, ODF, RTF, EPUB) | Multiple (HTML, Markdown, AsciiDoc, EML, images, CAD, GLB, DOC, XLS, PPT, ODF, RTF, EPUB, CHM and Document JSON) |
| Output | GFM Markdown only | Markdown / HTML / Document JSON / content_list + three chunkers |
| PDF depth | Text PDFs extracted directly; scans rejected with Unsupported (OCR via Firecrawl's hosted API) | Deep text-PDF parsing (cross-page tables / multi-column / font recovery / JPEG2000-JBIG2-soft masks); scanned pages route to **self-hosted** LLM hooks |
| Charts | No chart semantics | OOXML chart data backfilled as searchable tables + SVG previews |
| Speed | 4.4ms median (Office docs, shallow) | 0.31s paper / 0.73s book (deep-parsing workload; 34–153× faster than Python Docling) |
| Failure philosophy | Convert correctly or fail loudly | Never fabricate (missing cells left empty, uncertainty keeps raw signal) |

> A note on speed: 4.4ms vs 0.31s is not apples-to-apples — the former is shallow Office-doc
conversion, the latter deep PDF parsing (table structure / reading order / font recovery). The
philosophies are close (loud failure beats silent pollution); pick "fastest clean Markdown" or
"structural depth + RAG readiness" accordingly.

## Gaps vs Python Docling (stated honestly)

The comparison below covers parsing quality and deployment.

### Where we lead (pure-Go rule engine)

- **Speed & deployment**: 34–153× faster on text-based documents, single binary, zero deps;
  the Python original needs a service plus multi-GB layout/table/formula model files
- **Office structural depth**: comment reply chains, tracked changes, OMML formulas,
  pivot-table semantics, SmartArt/WordArt/OLE classification — the original's
  Office coverage is thinner (e.g. revisions and some chart semantics are not restored)
- **In-document chart data**: OOXML chart caches and formula-range backfill become searchable
  tables; the original reads charts through vision models, so data accuracy depends on the model
- **Extra outputs**: content_list retrieval format and knowledge-base chunking are built for
  RAG; the original has no counterpart

### Where the Python original leads (model-pipeline ceiling)

- **Scanned & image-only documents**: the original ships an OCR model pipeline out of the box;
  without an OCRHook configured we cannot produce text for pure scans (measured: image-only
  PDFs like mountain/VectorApple yield image assets only)
- **Complex layout understanding**: pixel-level layout segmentation, non-rectangular layouts,
  rotated scans (measured: the ITU-T.81 cover is a rotated scan and needs the PDFVisualHook to
  read in the right orientation) — native to the model pipeline
- **Tables/formulas inside images**: TableFormer recognizes image tables directly; we route
  such pages through the VisualHook, and without it we keep geometric signals rather than guess
- **Input coverage**: audio ASR, Apple Pages, XML families (XBRL/JATS/USPTO) and LaTeX are
  supported by the original and still on our roadmap
- **Extreme fonts**: for embedded CID-keyed CFF without mappings or encrypted fonts, the
  original's vision model can still "read" the text; we keep replacement characters

### Which one to pick

| Scenario | Recommendation |
|----------|----------------|
| Bulk text-document ingestion, RAG chunking, CI/edge | **cooldoc (Go)**: milliseconds, zero deps |
| High-fidelity review, scan-heavy, image table/formula dense | Python Docling, or cooldoc (Go) + LLM hooks |
| Both | Dual engine: Go as the baseline & router, Python/models for the hard pages |

> One sentence: **structures the rules can determine are pushed to the limit in pure Go; what
> rules cannot determine falls back honestly with model hooks ready — we never guess.**

## Repository layout

```
cool-doc-go/
├── cmd/cooldoc/         # Command line tool
├── cooldoc.go           # facade: Item, ParseByExt, ParseByExtToMarkdown
├── document.go layout.go # layout types and JSON reader
├── builder.go          # temporary parser state
├── export*.go           # Markdown / HTML exporters
├── contentlist.go       # ToContentList (RAG content list)
├── chunker.go hybrid_chunker.go content_chunk.go # three chunking strategies
├── pdf*.go              # PDF: text/layout/tables/vision routing/image orchestration
├── docx*.go pptx.go sheet.go # Word / PPT / Excel parsing
├── msbin.go internal/msbin/ # Binary DOC / XLS / PPT parsing
├── html.go markdown.go asciidoc.go eml.go image.go text.go table.go cad.go
├── glb.go               # GLB 2.0 structure, existing properties and indexed sources
├── internal/pdfenc/     # PDF byte-encoding layer: ToUnicode/CMap/SFNT recovery, JPX/JBIG2 decoding, soft-mask alpha
├── internal/ooxml/      # Strict OOXML → Transitional normalization
├── examples/            # per-format sample sources paired with expected Markdown
└── *_test.go            # unit, layout and end-to-end tests
```

## Dependencies & acknowledgements

- [pdfcpu](https://github.com/pdfcpu/pdfcpu) (Apache-2.0) — PDF pixel decoding foundation
- [excelize](https://github.com/qax-os/excelize) (BSD-3-Clause) — XLSX reading and chart formula backfill
- [ledongthuc/pdf](https://github.com/ledongthuc/pdf) (MIT) — PDF text coordinates foundation
- [go-jpeg2000](https://github.com/mrjoshuak/go-jpeg2000) (Apache-2.0) — pure Go JPEG 2000 decoding
- [gobig2](https://github.com/dkrisman/gobig2) (Apache-2.0) — pure Go JBIG2 decoding
- [goldmark](https://github.com/yuin/goldmark) (MIT), [golang.org/x/net](https://pkg.go.dev/golang.org/x/net), [golang.org/x/text](https://pkg.go.dev/golang.org/x/text), [golang.org/x/image](https://pkg.go.dev/golang.org/x/image)
- [qmuntal/gltf](https://github.com/qmuntal/gltf) (BSD-2-Clause) — pure Go glTF metadata types; geometry is not loaded
- [Docling](https://github.com/docling-project/docling) (MIT) — reference for chunking semantics

## Contributing

Open issues and pull requests in [aqcool/cool-doc-go](https://github.com/aqcool/cool-doc-go).

## License

[MIT](LICENSE)
