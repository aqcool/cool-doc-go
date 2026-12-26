// bench_test.go 多格式真实样本批量评测（TASK-112 评测基准）：
// 对 eval-samples 样本库（pdf/md/docx/xlsx）批量执行 cooldoc 解析，
// 产出逐文档与汇总指标（解析成功率/乱码率分布/label 分布/表格产出/耗时），
// 用于质量优化前后对比解析效果的量化验证。
//
// 运行方式（样本库不进 git，位于 .temp/eval-samples/）：
//
//	DOCPARSE_EVAL_SAMPLE_DIR=/home/ubuntu/saas/.temp/eval-samples \
//	  go test . -run TestBenchmarkSamples -count=1 -v
//
// 未设置环境变量时跳过（默认单测不依赖本地样本库）。
package cooldoc

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// benchDocStats 单文档解析指标。
type benchDocStats struct {
	File               string         `json:"file"`                           // File 是样本文件名。
	Format             string         `json:"format"`                         // Format 是样本扩展名。
	OK                 bool           `json:"ok"`                             // OK 表示解析是否成功。
	Error              string         `json:"error,omitempty"`                // Error 是解析失败原因。
	MS                 int64          `json:"ms"`                             // MS 是解析耗时毫秒数。
	Texts              int            `json:"texts"`                          // Texts 是文本元素数。
	Tables             int            `json:"tables"`                         // Tables 是结构化表格数。
	Pictures           int            `json:"pictures"`                       // Pictures 是图片元素数。
	PicturesWithURI    int            `json:"pictures_with_uri,omitempty"`    // PicturesWithURI 是携带可用资产 URI 的图片数。
	PictureBytes       int64          `json:"picture_bytes,omitempty"`        // PictureBytes 是可解码 data URI 的原始字节总数。
	MaxPictureCoverage float64        `json:"max_picture_coverage,omitempty"` // MaxPictureCoverage 是单图最大页面覆盖率。
	Formulas           int            `json:"formulas,omitempty"`             // Formulas 是公式元素数。
	FormulaChars       int            `json:"formula_chars,omitempty"`        // FormulaChars 是公式 LaTeX 字符总数。
	FormulaCells       int            `json:"formula_cells,omitempty"`        // FormulaCells 是保留原始公式的表格单元格数。
	Pages              int            `json:"pages"`                          // Pages 是页面数。
	Labels             map[string]int `json:"labels,omitempty"`               // Labels 是文本标签计数。
	Garbage            float64        `json:"garbage,omitempty"`              // Garbage 是全文乱码率。
	TableRows          int64          `json:"table_rows,omitempty"`           // TableRows 是最大表格行数。
	TableCols          int64          `json:"table_cols,omitempty"`           // TableCols 是最大表格列数。
	TableCells         int            `json:"table_cells,omitempty"`          // TableCells 是全部显式表格单元格数。
	MergedTableCells   int            `json:"merged_table_cells,omitempty"`   // MergedTableCells 是跨行或跨列单元格数。
	Bytes              int            `json:"bytes"`                          // Bytes 是输入文件字节数。
}

// collectBenchDocumentStats 从解析结果收集与格式无关的质量指标。
func collectBenchDocumentStats(stats *benchDocStats, doc *Document) {
	if stats == nil || doc == nil {
		return
	}
	stats.OK = true
	stats.Pages = len(doc.Pages)
	stats.Labels = map[string]int{}
	for _, b := range doc.Blocks {
		stats.Labels[string(b.Type)]++
		switch b.Type {
		case BlockImage, BlockChart:
			stats.Pictures++
			if b.URI != "" {
				stats.PicturesWithURI++
				stats.PictureBytes += benchDataURIBytes(b.URI)
			}
			for _, r := range b.Regions {
				if box := r.Box; box != nil {
					stats.MaxPictureCoverage = max(stats.MaxPictureCoverage, float64((box[2]-box[0])*(box[3]-box[1])))
				}
			}
		case BlockTable:
			stats.Tables++
		default:
			stats.Texts++
		}
		if b.Type == BlockFormula {
			stats.Formulas++
			stats.FormulaChars += len([]rune(strings.TrimSpace(b.Text)))
		}
		if t := b.Table; t != nil {
			stats.MergedTableCells += len(t.Merges)
			for _, row := range t.Rows {
				stats.TableCells += len(row)
			}
			if int64(len(t.Rows)) > stats.TableRows {
				stats.TableRows = int64(len(t.Rows))
				stats.TableCols = int64(len(t.Rows[0]))
			}
		}
	}
}

// benchDataURIBytes 返回合法 base64 data URI 的原始字节数。
func benchDataURIBytes(uri string) int64 {
	comma := strings.IndexByte(uri, ',')
	if comma < 0 || !strings.HasSuffix(strings.ToLower(uri[:comma]), ";base64") {
		return 0
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(uri[comma+1:]))
	if err != nil {
		return 0
	}
	return int64(len(data))
}

// TestBenchmarkSamples 批量评测样本库并输出汇总 JSON 报告。
func TestBenchmarkSamples(t *testing.T) {
	root := os.Getenv("DOCPARSE_EVAL_SAMPLE_DIR")
	if root == "" {
		t.Skip("DOCPARSE_EVAL_SAMPLE_DIR 未设置，跳过批量评测（默认不依赖本地样本库）")
	}
	formats := []string{"pdf", "md", "docx", "xlsx"}
	var all []benchDocStats
	for _, format := range formats {
		dir := filepath.Join(root, format)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Logf("跳过格式 %s：%v", format, err)
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), "."+format) {
				continue
			}
			path := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("读取 %s 失败: %v", path, err)
				continue
			}
			stats := benchDocStats{File: e.Name(), Format: format, Bytes: len(data)}
			start := time.Now()
			doc, err := ParseByExt(path, data)
			stats.MS = time.Since(start).Milliseconds()
			if err != nil {
				stats.Error = err.Error()
				all = append(all, stats)
				continue
			}
			collectBenchDocumentStats(&stats, doc)
			if format == "pdf" {
				stats.Garbage = textGarbageRatio(doc.Text())
			}
			all = append(all, stats)
		}
	}
	if len(all) == 0 {
		t.Skip("样本库为空")
	}
	// 汇总
	byFormat := map[string][]benchDocStats{}
	for _, s := range all {
		byFormat[s.Format] = append(byFormat[s.Format], s)
	}
	formatsSeen := make([]string, 0, len(byFormat))
	for f := range byFormat {
		formatsSeen = append(formatsSeen, f)
	}
	sort.Strings(formatsSeen)
	var summary []string
	for _, f := range formatsSeen {
		ss := byFormat[f]
		okCount, totalMS := 0, int64(0)
		var maxMS int64
		for _, s := range ss {
			if s.OK {
				okCount++
			}
			totalMS += s.MS
			if s.MS > maxMS {
				maxMS = s.MS
			}
		}
		summary = append(summary, fmt.Sprintf(
			"%s: %d/%d 成功, 平均 %dms, 最大 %dms",
			f, okCount, len(ss), totalMS/int64(len(ss)), maxMS))
	}
	t.Logf("评测样本 %d 篇\n汇总: %s", len(all), strings.Join(summary, "; "))
	// 报告落盘（便于优化前后对比）
	out := filepath.Join(root, "bench-report.json")
	data, _ := json.MarshalIndent(all, "", "  ")
	if err := os.WriteFile(out, data, 0644); err != nil {
		t.Errorf("写报告失败: %v", err)
	} else {
		t.Logf("逐文档报告: %s", out)
	}
	// 失败明细
	for _, s := range all {
		if !s.OK {
			t.Errorf("解析失败 %s/%s: %s", s.Format, s.File, s.Error)
		}
	}
}

// TestCollectBenchDocumentStats 验证公式、合并单元格和图片资产指标可重复计算。
func TestCollectBenchDocumentStats(t *testing.T) {
	doc := newLayout("bench")
	doc.AddPage(1, 100, 200)
	doc.AddFormula(`x^{2}`, nil, nil)
	doc.AddTable([]TableCell{{
		Text: "标题", RowSpan: 1, ColSpan: 2,
		StartRowOffsetIdx: 0, EndRowOffsetIdx: 1,
		StartColOffsetIdx: 0, EndColOffsetIdx: 2,
	}}, 2, 2, nil, nil)
	doc.AddPicture(&ImageRef{
		Mimetype: "image/png", Dpi: 72, Size: &ImageSize{Width: 10, Height: 10},
		URI: "data:image/png;base64,AQID",
	}, []sourcePosition{{
		PageNo: 1,
		BBox:   &SourceBox{L: 0, B: 0, R: 50, T: 100, CoordOrigin: CoordOriginBottomLeft},
	}}, nil)

	stats := benchDocStats{}
	collectBenchDocumentStats(&stats, doc.document())
	if !stats.OK || stats.Formulas != 1 || stats.FormulaChars != 5 {
		t.Fatalf("formula stats = %+v", stats)
	}
	if stats.TableCells != 4 || stats.MergedTableCells != 1 || stats.TableRows != 2 || stats.TableCols != 2 {
		t.Fatalf("table stats = %+v", stats)
	}
	if stats.Pictures != 1 || stats.PicturesWithURI != 1 || stats.PictureBytes != 3 || stats.MaxPictureCoverage != 0.25 {
		t.Fatalf("picture stats = %+v", stats)
	}
}
