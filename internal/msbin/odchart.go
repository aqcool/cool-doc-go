package msbin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/cfb"
	"github.com/aqcool/cool-doc-go/internal/msbin/unit"
)

// LibreOffice embeds a chart as an ODF package alongside the preview.
// Only read the local data table, never follow links or unpack attachments.
func odChart(ctx context.Context, cf *cfb.File, path ...string) (blocks []core.Block, cut, ok bool) {
	s, err := cf.Open(append(path, "package_stream")...)
	if err != nil || s.Size() > 2<<20 {
		return nil, false, false
	}
	if !core.DecodeBudgetFrom(ctx).Take(s.Size()) {
		return nil, true, true
	}
	data, _, err := unit.ReadAll(s, s.Size())
	if err != nil {
		return nil, false, false
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, false, false
	}
	read := func(name string, maxSize uint64) []byte {
		for _, f := range z.File {
			if f.Name != name || f.UncompressedSize64 > maxSize {
				continue
			}
			if !core.DecodeBudgetFrom(ctx).Take(int64(f.UncompressedSize64)) {
				cut = true
				return nil
			}
			r, err := f.Open()
			if err != nil {
				return nil
			}
			defer r.Close()
			buf, err := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
			if err == nil && len(buf) == int(f.UncompressedSize64) {
				return buf
			}
			return nil
		}
		return nil
	}
	if string(read("mimetype", 128)) != "application/vnd.oasis.opendocument.chart" {
		return nil, cut, cut
	}
	data = read("content.xml", 2<<20)
	if cut {
		return nil, true, true
	}
	t := odChartTable(data)
	if t == nil {
		return nil, false, false
	}
	cost := core.BlockCost
	for _, row := range t.Rows {
		cost += core.RowCost + len(row)*core.CellCost
		for _, v := range row {
			cost += len(v)
		}
	}
	if !core.TextBudgetFrom(ctx).Take(cost) {
		return nil, true, true
	}
	return []core.Block{{Kind: core.KindTable, Table: t, Attrs: map[string]string{core.AttrRole: core.RoleChart}}}, false, true
}

func odChartTable(data []byte) *core.Table {
	type row struct {
		Repeat string `xml:"number-rows-repeated,attr"`
		Cells  []struct {
			Repeat string `xml:"number-columns-repeated,attr"`
			Text   string `xml:"p"`
			Value  string `xml:"value,attr"`
		} `xml:"table-cell"`
	}
	var doc struct {
		Header []row `xml:"body>chart>chart>table>table-header-rows>table-row"`
		Data   []row `xml:"body>chart>chart>table>table-rows>table-row"`
	}
	if xml.Unmarshal(data, &doc) != nil || len(doc.Data) == 0 || len(doc.Data[0].Cells) == 0 {
		return nil
	}
	t := &core.Table{HeaderRows: len(doc.Header)}
	for _, r := range append(doc.Header, doc.Data...) {
		if r.Repeat != "" || len(r.Cells) != len(doc.Data[0].Cells) {
			return nil
		}
		values := make([]string, len(r.Cells))
		for i, c := range r.Cells {
			if c.Repeat != "" {
				return nil
			}
			values[i] = c.Text
			if values[i] == "" {
				values[i] = c.Value
			}
		}
		t.Rows = append(t.Rows, values)
	}
	return t
}
