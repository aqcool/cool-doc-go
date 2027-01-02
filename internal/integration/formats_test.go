package integration

import (
	"encoding/binary"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/email/msgtest"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
)

func parseFormat(t *testing.T, name string, data []byte, want ...string) *cooldoc.Document {
	t.Helper()
	d, err := cooldoc.ParseByExt(name, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	testutil.CheckDocument(t, name, (*layout.Document)(d))
	md := d.ToMarkdown()
	for _, v := range want {
		if !strings.Contains(md, v) {
			t.Errorf("%s missing %q in %q", name, v, md)
		}
	}
	return d
}

func TestFormatRegistry(t *testing.T) {
	formats := cooldoc.SupportedFormats()
	if slices.Contains(formats, "pdf") {
		t.Fatal("PDF should not be advertised")
	}
	if doc, err := cooldoc.ParseByExt("file.PDF", []byte("%PDF-1.7")); doc != nil || err == nil || !strings.Contains(err.Error(), "不支持的文件类型") {
		t.Fatalf("expected unsupported format, got %v, %v", doc, err)
	}
	if !slices.IsSorted(formats) {
		t.Fatal(formats)
	}
	for _, ext := range formats {
		if _, err := cooldoc.ParseByExt("a."+strings.ToUpper(ext), nil); err != nil && strings.Contains(err.Error(), "不支持的文件类型") {
			t.Errorf("%s: %v", ext, err)
		}
	}
	for ext, src := range map[string]string{"dotm": "docx", "xlsm": "xlsx", "ppsx": "pptx"} {
		data, err := os.ReadFile("../../examples/" + src + "/sample." + src)
		if err != nil {
			t.Fatal(err)
		}
		parseFormat(t, "a."+ext, data)
	}
}

func TestFormatLibreOffice(t *testing.T) {
	read := func(name string) *cooldoc.Document {
		t.Helper()
		data, err := os.ReadFile("../../testdata/office/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return parseFormat(t, name, data)
	}
	odt, rtf := read("detail.odt"), read("detail.rtf")
	for _, d := range []*cooldoc.Document{odt, rtf, read("table.odp")} {
		var table *cooldoc.Table
		for _, b := range d.Blocks {
			if b.Type == cooldoc.BlockTable {
				table = b.Table
				break
			}
		}
		if table == nil || len(table.Rows) != 4 || !slices.Equal(table.Rows[3], []string{"合计", "", "24"}) || !slices.Equal(table.Merges, [][4]int{{1, 0, 2, 1}, {3, 0, 1, 2}}) {
			t.Fatalf("%+v", table)
		}
	}
	if !reflect.DeepEqual(odt.Blocks, rtf.Blocks) || !strings.Contains(rtf.ToMarkdown(), "|  | 螺母 | 12 |") {
		t.Fatal(rtf.ToMarkdown())
	}
	ods := read("formats.ods")
	if len(ods.Pages) != 2 || !strings.Contains(ods.ToMarkdown(), "| 编码 | 单价 | 单价 |") || strings.Count(ods.ToMarkdown(), "| 000007 | 0.00 | 12.50 | 12.5% |") != 2 {
		t.Fatal(ods.ToMarkdown())
	}
	if strings.Contains(ods.ToMarkdown(), "## 隐藏\n") || strings.Contains(ods.Text(), "隐藏内容") {
		t.Error("hidden ODS sheet exported")
	}
	odp := read("table.odp")
	if len(odp.Pages) != 2 || testutil.CountBlocks(odp.Blocks, cooldoc.BlockNote) == 0 || layout.PageNumber(odp.Blocks[len(odp.Blocks)-1]) != 2 {
		t.Fatal(odp)
	}
}

func TestFormatODF(t *testing.T) {
	const start = `<o:document xmlns:o="urn:oasis:names:tc:opendocument:xmlns:office:1.0"><o:body>`
	const end = `</o:body></o:document>`
	const sheets = `<o:spreadsheet><table name="清单"><table-row number-rows-repeated="2"><table-cell number-columns-repeated="2"><p>001</p></table-cell></table-row><table-row number-rows-repeated="1048574"><table-cell number-columns-repeated="1024"/></table-row></table></o:spreadsheet>`
	data := start + sheets + end
	flat := parseFormat(t, "sheet.FODS", []byte(data))
	zip := parseFormat(t, "sheet.ots", testutil.Zip(t, map[string]string{"content.xml": data}))
	if !reflect.DeepEqual(flat.Blocks, zip.Blocks) || len(flat.Blocks) != 1 || strings.Count(flat.ToMarkdown(), "001") != 4 {
		t.Fatal(flat.ToMarkdown())
	}
	draw := start + `<o:drawing><page name="图纸"><p>中文<s c="2"/>说明</p><frame><image><binary-data>
  YWJj
 </binary-data></image></frame><image href="https://example.invalid/image"/></page><page/></o:drawing>` + end
	d := parseFormat(t, "a.fodg", []byte(draw))
	if len(d.Pages) != 2 || testutil.CountBlocks(d.Blocks, cooldoc.BlockImage) != 1 || d.Blocks[0].Text != "中文  说明" || !strings.HasSuffix(d.Blocks[1].URI, ",YWJj") {
		t.Fatalf("%+v", d)
	}
	for _, bad := range [][]byte{[]byte(strings.Replace(data, `repeated="2"`, `repeated="999999999"`, 1)), []byte(draw), testutil.Zip(t, map[string]string{"content.xml": data, "../name": "x"})} {
		if _, err := cooldoc.ParseByExt("bad.ods", bad); err == nil {
			t.Error("accepted invalid ODS")
		}
	}
}

func TestFormatMail(t *testing.T) {
	props := []msgtest.Prop{{ID: 0x37, Value: "主题"}, {ID: 0x1000, Value: "正文"}}
	msg := msgtest.Build(msgtest.Msg{Props: props, Recipients: [][]msgtest.Prop{
		{{ID: 0x3003, Value: "a@example.org"}},
		{{ID: 0x3003, Value: "cc@example.org"}, {ID: 0x0c15, Value: int32(2)}},
		{{ID: 0x3003, Value: "hidden@example.org"}, {ID: 0x0c15, Value: int32(3)}},
	}, Attachments: []msgtest.Attachment{{Props: []msgtest.Prop{{ID: 0x3707, Value: "文件.txt"}, {ID: 0x3701, Value: []byte("secret")}}}}})
	d := parseFormat(t, "a.MSG", msg, "主题", "正文", "To: a@example.org", "Cc: cc@example.org", "文件.txt")
	if strings.Contains(d.ToMarkdown(), "secret") || strings.Contains(d.ToMarkdown(), "hidden") {
		t.Fatal(d.ToMarkdown())
	}
	tnef := msgtest.TNEF(msgtest.TNEFAttr(1, 0x00069003, msgtest.TNEFProps(msgtest.TNEFOf(props)...)))
	for _, name := range []string{"a.tnef", "mail/WINMAIL.DAT"} {
		parseFormat(t, name, tnef, "主题", "正文")
	}
	h := msgtest.Build(msgtest.Msg{Props: append(props, msgtest.Prop{ID: 0x1013, Value: []byte("<p>caf\xe9</p>")})})
	if strings.Contains(parseFormat(t, "a.msg", h, "café").ToMarkdown(), "正文") {
		t.Fatal("duplicate alternative")
	}
	raw := []byte(`{\rtf1\ansi\ansicpg936 \'d6\'d0\'ce\'c4}`)
	mela := make([]byte, 16)
	binary.LittleEndian.PutUint32(mela, uint32(len(raw)+12))
	binary.LittleEndian.PutUint32(mela[4:], uint32(len(raw)))
	copy(mela[8:], "MELA")
	parseFormat(t, "rtf.msg", msgtest.Build(msgtest.Msg{Props: []msgtest.Prop{{ID: 0x1009, Value: append(mela, raw...)}}}), "中文")
}

func TestFormatDelimitedLimits(t *testing.T) {
	if _, err := cooldoc.ParseTSV([]byte(strings.Repeat("\t", 2000) + strings.Repeat("\nx", 2000))); err == nil {
		t.Fatal("unbounded padding")
	}
	parseFormat(t, "a.csv", []byte("a;b\n1;2\n3;4\n"), "| a | b |", "| 3 | 4 |")
}

func TestFormatText(t *testing.T) {
	const from = "From a@example.org Sat Jan  1 00:00:00 2022\n"
	parseFormat(t, "a.mbox", []byte(from+"Subject: One\n\n>From example\nFrom here at 13:20\n\n"+from+"Subject: Two\n\nsecond"), "One", "From example", "From here at 13:20", "Two", "second")
	parseFormat(t, "a.ics", []byte("BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:周会\r\nDTSTART;TZID=Asia/Shanghai:20230101T103000\r\nDESCRIPTION:part\r\n two\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"), "周会", "Asia/Shanghai", "parttwo")
	parseFormat(t, "a.vcard", []byte("BEGIN:VCARD\nFN;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:=E5=BC=A0\nTEL:12345\nEND:VCARD\n"), "张", "12345")
	parseFormat(t, "a.tsv", []byte("A\tA\n\"x,y\"\t\"x,y\"\n"), "| A | A |", "| x,y | x,y |")
	parseFormat(t, "a.xml", []byte(`<items><item id="7">A<b>B</b> C</item></items>`), "id=7", "AB C")
	parseFormat(t, "a.srt", []byte("1\r\n00:00:01,000 --> 00:00:02,000\r\n<i>你好</i>"), "你好", "00:00:02,000")
	v := parseFormat(t, "a.vtt", []byte("WEBVTT\n\nNOTE comment\n\n00:01.000 --> 00:03.000 line:20%\n<v Alice>Hi &amp; bye"), "Alice: Hi & bye")
	if len(v.Blocks) != 1 {
		t.Fatal(v)
	}
	n := parseFormat(t, "a.ipynb", []byte(`{"nbformat":4,"metadata":{"language_info":{"name":"python"}},"cells":[{"cell_type":"markdown","source":["# 标题\n"]},{"cell_type":"code","source":"print(1)","outputs":[{"text":["1\n"]},{"data":{"image/png":"YWJj","text/plain":"duplicate"}},{"ename":"Error","evalue":"oops"}]}]}`), "标题", "print(1)", "Error: oops")
	if testutil.CountBlocks(n.Blocks, cooldoc.BlockCode) != 3 || testutil.CountBlocks(n.Blocks, cooldoc.BlockImage) != 1 || strings.Contains(n.ToMarkdown(), "duplicate") {
		t.Fatal(n)
	}
	for _, ext := range strings.Fields("msg tnef mbox vcf ics xml ipynb vtt srt odt rtf") {
		if _, err := cooldoc.ParseByExt("bad."+ext, []byte("bad")); err == nil {
			t.Errorf("accepted invalid %s", ext)
		}
	}
}
