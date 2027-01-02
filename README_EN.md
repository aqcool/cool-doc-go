# CoolDoc Go

[简体中文](README.md) · English

CoolDoc Go parses documents into a single [Document](document.go) type using pure Go. It keeps headings, paragraphs, tables and images in reading order, with source locations when available. Export Markdown, HTML or JSON, or split content by section.

## Quick start

Use Go 1.26 or later. The package and CLI are both named `cooldoc`. To install the library in an existing Go module, run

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

`ParseByExt` selects a parser by filename. Run these commands from the repository root to try the current checkout with the [included samples](examples/README.md).

```bash
go install ./cmd/cooldoc
cooldoc formats
cooldoc parse examples/docx/sample.docx --format outline
cooldoc parse examples/xls/merged.xls --sheet 库存 --format md
```

The [sample workbook](examples/xls/merged.xls) has two identical ID columns and two consecutive rows with the same quantity. Both repetitions survive. Only the top-left cell of a merged range displays its value.

```md
| 物料 | 编号 | 编号 | 数量 |
| --- | --- | --- | --- |
| 螺丝 | 001 | 001 | 12 |
|  | 001 | 001 | 12 |
| 合计 |  |  | 24 |
```

When reading from stdin, pass a filename with `--name`. For `md` and `content-list`, use `--sheet` to select a top-level group or `--section` to filter by section path prefix.

## Supported formats

| Type | Extensions |
|---|---|
| Word | `.doc` `.dot` `.docx` `.docm` `.dotx` `.dotm` `.rtf` |
| Spreadsheets | `.xls` `.xlt` `.xla` `.xlsx` `.xlsm` `.xltx` `.xltm` `.csv` `.tsv` |
| Presentations | `.ppt` `.pps` `.pot` `.pptx` `.pptm` `.ppsx` `.ppsm` `.potx` `.potm` |
| OpenDocument | `.odt` `.ods` `.odp` `.odg` `.fodt` `.fods` `.fodp` `.fodg` `.ott` `.ots` `.otp` `.otg` |
| Visio | `.vsdx` `.vsdm` `.vstx` `.vstm` `.vssx` `.vssm` |
| Fixed layout | `.xps` `.oxps` |
| E-books and help | `.epub` `.chm` |
| Mail, calendars and contacts | `.eml` `.mbox` `.msg` `.tnef` `.ics` `.vcf` `.vcard` |
| Web and text | `.html` `.htm` `.md` `.markdown` `.adoc` `.asciidoc` `.txt` `.xml` `.ipynb` `.srt` `.vtt` |
| Images | `.png` `.jpg` `.jpeg` `.bmp` `.webp` `.svg` |
| CAD drawings | `.dwg` `.dxf` `.dxfb` |
| 3D models | `.glb` |
| Document read-back | `.json` |

- Legacy Office parsing runs in Go without Office or LibreOffice. Word 6/95 support focuses on text. XLS supports BIFF5/8 and PPT supports 97–2003. Parsing does not execute macros.
- Visio supports the XML formats above. Binary VSD is unsupported. XPS/OXPS uses declared reading order and tagged tables when available. Image-only pages retain images without extracting text from pixels.
- TNEF also accepts the filename `winmail.dat`. GLB 2.0 parsing reads metadata such as scenes, nodes, meshes and materials. JSON input must match this library’s Document structure.

## Output formats and use cases

| Output | Content and use | API / CLI |
|--------|----------------|-----------|
| Markdown | Readable text for search and knowledge bases, with headings, lists and tables converted to Markdown. | `ToMarkdown` / `--format md` |
| HTML | Web-friendly rendering of the structured document. | `ToHTML` |
| Document JSON | Pages and blocks in reading order. CLI default. | `--format json` |
| `content_list` JSON | Turns blocks into retrieval items while keeping type and hierarchy metadata for chunking and embedding. | `ToContentList` / `--format content-list` |
| Outline | Quick view of document structure. | `--format outline` |

## Document layout

The CLI and Go parsers share the [Document type](internal/layout/document.go). Pass the resulting JSON to `ParseDocument` or `ParseByExt("file.json", data)`. Applications supply source names and hashes separately.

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

`pages` can be omitted for unpaginated content. Otherwise it includes blank pages and sheets. Region page numbers start at 1. Boxes use normalized left, top, right and bottom coordinates from the top left. Sheets use A1 addresses. Merges store zero-based row and column followed by height and width. Only the top-left cell holds text. Repeated values outside merges are preserved. XLSX uses cached display values, falling back to the formula when no value is available.

Images use `uri`. Captions and footnotes link to block IDs. Chunk metadata carries block IDs and regions. Complex parsers resolve groups and positions in memory. Exports consume the resulting blocks directly.

**Document JSON retains hidden sheets and notes. Filter sensitive content before sharing.** Hidden sheets carry `"hidden": true`. Default Markdown and HTML exports, content lists, chunks and outlines skip these sheets, including after JSON read-back. Older JSON lacks this flag, so reparse the original workbook. List markers and code languages are local rendering hints.

## Images and CAD drawings

- Raster images retain their original bytes and pixel dimensions. SVG parsing extracts text, titles and descriptions and preserves a sanitized graphic.
- CAD parsing preserves the title, rendered image and text of each drawing frame on its own page. Set `CADOptions.Filename` when calling `ParseCADWithOptions` to supply a source filename.

CAD text comes directly from drawing entities. Frame detection, text extraction and rendering share the same geometry. Each frame retains its adaptive resolution and uses lossless indexed PNG for up to 256 colors or truecolor PNG for more. The embedded [CoolDoc CAD font](assets/cad/README.md) supports Chinese and common engineering symbols. It loads once in memory and is shared read-only across drawings.

Both `ParseOptions` and `CADOptions` support these settings.

- `MaxCADPagePixels` defaults to 400 million pixels per page, measured as canvas width × height. An oversized initial canvas returns an error. If doubling the resolution would exceed the limit, rendering keeps the current size.
- `MaxImageBytes` defaults to 8 MiB per PNG before Base64 encoding. Larger images retain the page, text and image block with an empty `uri`.

## Chunking

`HierarchicalChunks` splits by section. `HybridChunks` also splits and merges by length. The default budget is 512, measured in Unicode code points unless a token counter is supplied.

With a parsed document, use `cooldoc.ChunkDocument(doc, cooldoc.ContentChunkOptions{TableMaxRows: 100})`. It splits plain tables directly by row and repeats the header and caption. Tables containing inline Markdown or HTML may use the Markdown parser to keep the same text. For an existing list of retrieval items, use `ChunkContentList`.

[Parsing and export diagram](assets/architecture.svg)

## Archives and parallel conversion

`batch` accepts a mix of documents and ZIP, TAR, GZIP, TGZ or TAR.GZ archives.

```bash
cooldoc batch examples/docx/sample.docx examples/ppt/sample.ppt -j 2 --format md
```

Each JSONL record has a `source` such as `archive.zip!/dir/plan.vsdx` and one of `document`, `markdown` or `error`. The nested document uses the single-file layout. Batch `--out` creates a new file exclusively.

- `ParseBatch` invokes callbacks serially in input and archive member order. An item failure leaves later files in the queue and sets CLI exit status 1. Inspect each `Err` in Go. Returning an error from the callback or canceling the context stops dispatch and waits for in-flight parsers.
- Zero workers selects `min(4, GOMAXPROCS)`, with a maximum of 32 workers. With `Markdown: true` workers render Markdown and release the document.
- Set byte limits per batch. Zero selects the default and negative values fail before reading. Each top-level archive has its own budget shared with nested archives, up to 10,000 entries and three nesting levels. Entries remain in memory. Traversal paths, links and encrypted members are rejected. Individual format limits still apply.

| Go `BatchOptions` | CLI `batch` | Default | Scope |
|---|---|---|---|
| `MaxInputBytes` | `--max-input-bytes` | 128 MiB | Each top-level file or in-memory input, measured before expansion |
| `MaxMemberBytes` | `--max-member-bytes` | 128 MiB | Each expanded member, including nested archive files |
| `MaxArchiveBytes` | `--max-archive-bytes` | 256 MiB | Total expansion of a top-level archive, including nested expansion. TGZ charges the decoded TAR stream once, without counting TAR members again |

## Per-document size limits

`ParseByExtWithOptions` and `BatchOptions.ParseOptions` share the same `ParseOptions`. Limits apply to one call. Zero keeps the format default. Negative values return an error. Functions without options such as `ParseXLS` and `ParseXML` keep their defaults.

| Option | Flag for both `parse` and `batch` | Scope |
|---|---|---|
| `MaxFileBytes` | `--max-file-bytes` | Each original document, including extracted archive members, for all formats |
| `MaxDecodedBytes` | `--max-decoded-bytes` | Cumulative document decoding or reads for the formats below |
| `MaxPartBytes` | `--max-part-bytes` | One document part such as a ZIP entry, GLB JSON chunk, CHM topic or MSG property |
| `MaxCADPagePixels` | `--max-cad-page-pixels` | Pixels per DWG or DXF canvas, default 400 million |
| `MaxImageBytes` | `--max-image-bytes` | Bytes per embedded image before Base64 encoding, default 8 MiB |
| `MaxXLSXCells` | `--max-xlsx-cells` | Total expanded cells per XLSX workbook, default 4 million |

| Default input limit | Formats and their variants |
|---|---|
| 32 MiB | ICS, VCF, SRT, VTT |
| 48 MiB | XML and flat OpenDocument files such as FODT |
| 64 MiB | TNEF including winmail.dat, IPYNB |
| 128 MiB | DOC, XLS, PPT, RTF, Visio, packaged OpenDocument, XPS/OXPS, MSG, MBOX, GLB |

`MaxFileBytes` can raise or lower input limits. Batch input, archive member and document limits apply independently. For a 150 MiB DOC in a ZIP, raise both `MaxMemberBytes` and `MaxFileBytes`.

| Format | Default cumulative budget | Part limits |
|---|---|---|
| EPUB, CHM, MSG | 64 MiB for expanded entries, topic pages or selected properties respectively | CHM defaults to 64 MiB per part. Explicit totals include the table of contents |
| Packaged OpenDocument | 128 MiB | 48 MiB for content XML, 2 MiB for embedded object XML |
| DOC, XLS, PPT, RTF, Visio, XPS/OXPS | 256 MiB decoding budget | ZIP entries can be limited for Visio and XPS/OXPS |
| DOCX, XLSX, PPTX | 2 GiB for Strict packages. Explicit limits apply to regular packages too | Strict defaults to 512 MiB per entry. The root relationships probe defaults to 64 KiB |
| GLB | No separate decompression | 16 MiB JSON chunk |

When an image exceeds `MaxImageBytes`, CAD, DOCX, XLSX and PPTX keep its block with an empty `uri`. SVG skips the preview and preserves text. Legacy Office, RTF, Visio, OpenDocument, XPS/OXPS and Notebook return an error. Standalone raster images use `MaxFileBytes`. Per-image, aggregate document and decompression limits apply independently.

These settings do not cap peak process memory. CAD allocates RGB tiles only where it draws and encodes indexed PNGs one row at a time. Increasing the pixel limit or concurrency can increase memory use.

For XLSX and its variants, each region counts as height × width, including blank and merged cells. Separate regions are counted independently. Exceeding the limit returns an error without truncating the document. Set a higher value explicitly for larger workbooks.

## Source layout

The root package exposes the Go API and handles batch parsing. The command lives in `cmd/cooldoc`, with output formatting in `cli`.
Format parsers live under [internal](internal/). Word, Excel and PowerPoint share [office](internal/office/).
The [layout](internal/layout/) package handles document layout, export and chunking. Unit tests sit alongside the code they cover. Cross-format tests live in [integration](internal/integration/).

## Tests

Run `go test ./...` from the repository root. To compare only the [samples](examples/README.md) with their expected Markdown, run `go test . -run '^TestExamples(Cad)?Golden$'`.

The [performance benchmarks](performance_test.go) cover CAD, CHM, HTML, PPTX, DOCX, spreadsheets and chunking. Sample loading and generation are excluded from timing. CAD timings include full rendering and image embedding. `PNG-B/op` reports the total PNG bytes per drawing before Base64 encoding.

```bash
go test . -run '^$' -bench 'Benchmark(XLSX|HybridLongText|TableChunks|ListChunks|Parsers|CAD)' -benchmem -count=3
```

## Acknowledgements

Thanks to Andrew O'Shei and the [go-fast-docs](https://github.com/go-fast-docs) contributors. CoolDoc Go adapts their [legacy Office and shared decoders](internal/msbin/README.md), [RTF](internal/rtf/README.md), [email](internal/email/README.md), [Visio](internal/visio/README.md), [XPS](internal/xps/README.md) and [archive](internal/archive/README.md) code.

Thanks to [folio](https://github.com/gen2brain/folio) for its CHM implementation and to the maintainers of [Excelize](https://github.com/qax-os/excelize), [goldmark](https://github.com/yuin/goldmark), [epub](https://github.com/raitucarp/epub) and [gltf](https://github.com/qmuntal/gltf).

Thanks to the [go-cad](https://github.com/unitedrhino/go-cad) contributors. The [CAD reader and renderer](internal/cad/NOTICE) were adapted from that project and retain the [Apache 2.0 license](internal/cad/LICENSE).

## License

CoolDoc Go uses the [MIT License](LICENSE). Third-party code, [fonts](assets/cad/README.md) and [samples](examples/NOTICE) have their own source and license notices in their respective directories.
