package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	cooldoc "github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
	"github.com/aqcool/cool-doc-go/internal/xps/xpstest"
)

func visioParts() map[string]string {
	const v = ` xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	rels := func(kind string, names ...string) string {
		s := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
		for i, n := range names {
			s += fmt.Sprintf(`<Relationship Id="r%d" Type="http://schemas.microsoft.com/visio/2010/relationships/%s" Target="%s"/>`, i, kind, n)
		}
		return s + "</Relationships>"
	}
	return map[string]string{
		"_rels/.rels":                      rels("document", "visio/document.xml"),
		"visio/document.xml":               "<VisioDocument" + v + "/>",
		"visio/_rels/document.xml.rels":    rels("pages", "pages/pages.xml"),
		"visio/pages/pages.xml":            `<Pages` + v + `><Page ID="0" Name="工序"><PageSheet><Cell N="PageWidth" V="8"/><Cell N="PageHeight" V="10"/></PageSheet><Rel r:id="r0"/></Page><Page ID="1" Name="空白"><Rel r:id="r1"/></Page></Pages>`,
		"visio/pages/_rels/pages.xml.rels": rels("page", "page2.xml", "page1.xml"),
		"visio/pages/page1.xml":            "<PageContents" + v + "/>",
		"visio/pages/page2.xml":            `<PageContents` + v + `><Shapes><Shape ID="1" Type="Shape"><Cell N="PinX" V="3"/><Cell N="PinY" V="7"/><Cell N="Width" V="2"/><Cell N="Height" V="1"/><Cell N="LocPinX" V="1"/><Cell N="LocPinY" V="0.5"/><Text>采购<cp IX="0"/>审批</Text><Section N="Property"><Row N="Code"><Cell N="Label" V="编号"/><Cell N="Value" V="001"/></Row></Section></Shape></Shapes></PageContents>`,
	}
}

func TestVisio(t *testing.T) {
	parts := visioParts()
	data := testutil.Zip(t, parts)
	for _, ext := range strings.Fields("vsdx vsdm vstx vstm vssx vssm") {
		d := parseFormat(t, "a."+ext, data, "采购审批", "001")
		if len(d.Pages) != 2 || d.Pages[0].Name != "工序" || d.Pages[1].Name != "空白" || len(d.Blocks) != 2 || layout.PageNumber(d.Blocks[0]) != 1 || d.Blocks[0].Regions[0].Box == nil || d.Blocks[1].Table == nil {
			t.Fatalf("%+v", d)
		}
	}
	delete(parts, "visio/pages/page2.xml")
	if _, err := cooldoc.ParseVisio(testutil.Zip(t, parts)); err == nil {
		t.Error("missing page accepted")
	}
}

func TestFixedDocument(t *testing.T) {
	for _, ns := range []string{xpstest.XPS, xpstest.OpenXPS} {
		glyph := fmt.Sprintf(`<Glyphs FontUri="%s" FontRenderingEmSize="16" OriginX="20" OriginY="80" Fill="#000000" Indices="%d;%d"/>`, xpstest.FontName, xpstest.Glyph('H'), xpstest.Glyph('i'))
		body := `<Canvas RenderTransform="1,0,0,1,10,0">` + xpstest.Glyphs(10, 30, 16, "中文 ﬁ", "") + "</Canvas>" + glyph
		pkg := xpstest.Document(ns, xpstest.Page(ns, 200, 100, body), xpstest.Page(ns, 150, 300, ""))
		ext := "xps"
		if ns == xpstest.OpenXPS {
			ext = "oxps"
		}
		d := parseFormat(t, "a."+ext, pkg.Bytes(), "中文 fi", "Hi")
		if len(d.Pages) != 2 || d.Pages[0].Width != 150 || d.Pages[1].Height != 225 || len(d.Blocks) != 2 || layout.PageNumber(d.Blocks[0]) != 1 || d.Blocks[0].Regions[0].Box == nil || d.Blocks[0].Regions[0].Box[0] != 0.1 {
			t.Fatalf("%+v", d)
		}
		pkg.Remove("Documents/1/Pages/2.fpage")
		if _, err := cooldoc.ParseXPS(pkg.Bytes()); err == nil {
			t.Fatal("missing page accepted")
		}
	}
}

func TestFixedTable(t *testing.T) {
	ns := xpstest.XPS
	var body string
	for i, v := range []string{"001", "001", "合计"} {
		body += xpstest.Glyphs(15, float64(20+20*i), 12, v, fmt.Sprintf(`Name="x%d"`, i))
	}
	pkg := xpstest.Document(ns, xpstest.Page(ns, 200, 100, body))
	pkg.Add("Documents/1/Pages/_rels/1.fpage.rels", []byte(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="R1" Type="`+ns+`/storyfragments" Target="../Structure/1.frag"/></Relationships>`))
	pkg.Add("Documents/1/Structure/1.frag", []byte(`<StoryFragments xmlns="`+ns+`/documentstructure"><StoryFragment FragmentType="Content"><TableStructure><TableRowStructure><TableCellStructure ColumnSpan="2"><NamedElement NameReference="x2"/></TableCellStructure></TableRowStructure><TableRowStructure><TableCellStructure><NamedElement NameReference="x0"/></TableCellStructure><TableCellStructure><NamedElement NameReference="x1"/></TableCellStructure></TableRowStructure></TableStructure></StoryFragment></StoryFragments>`))
	d := parseFormat(t, "a.xps", pkg.Bytes(), "| 001 | 001 |")
	if len(d.Blocks) != 1 || d.Blocks[0].Table == nil || !slices.Equal(d.Blocks[0].Table.Merges, [][4]int{{0, 0, 1, 2}}) {
		t.Fatalf("%+v", d)
	}
}

func TestFixedImages(t *testing.T) {
	ns := xpstest.XPS
	body := `<Path Data="M 10,10 L 60,10 L 60,40 L 10,40 Z" AutomationProperties.HelpText="示意图"><Path.Fill><ImageBrush ImageSource="/Resources/a.png" Viewbox="0,0,1,1" Viewport="0,0,1,1"/></Path.Fill></Path>`
	pkg := xpstest.Document(ns, xpstest.Page(ns, 200, 100, body)).Add("Resources/a.png", testutil.PNG)
	d := parseFormat(t, "image.xps", pkg.Bytes(), "示意图")
	if len(d.Blocks) != 2 || d.Blocks[0].Regions[0].Box == nil || !strings.HasPrefix(d.Blocks[0].URI, "data:image/png;base64,") || d.Blocks[1].TargetID != d.Blocks[0].ID {
		t.Fatalf("%+v", d)
	}
	parts := visioParts()
	parts["visio/pages/page2.xml"] = strings.Replace(parts["visio/pages/page2.xml"], "</Shapes>", `<Shape ID="2" Type="Foreign"><Cell N="Width" V="2"/><Cell N="Height" V="2"/><ForeignData ForeignType="Bitmap"><Rel r:id="pic"/></ForeignData></Shape></Shapes>`, 1)
	parts["visio/pages/_rels/page2.xml.rels"] = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="pic" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/p.png"/></Relationships>`
	parts["visio/media/p.png"] = string(testutil.PNG)
	parts["[Content_Types].xml"] = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="png" ContentType="image/png"/><Override PartName="/visio/document.xml" ContentType="application/vnd.ms-visio.drawing.main+xml"/></Types>`
	vsdx := testutil.Zip(t, parts)
	for name, data := range map[string][]byte{"image.xps": pkg.Bytes(), "image.vsdx": vsdx} {
		if _, err := cooldoc.ParseByExtWithOptions(name, data, cooldoc.ParseOptions{MaxImageBytes: int64(len(testutil.PNG) - 1)}); err == nil {
			t.Errorf("%s ignored MaxImageBytes", name)
		}
	}
	d = parseFormat(t, "image.vsdx", vsdx)
	for _, b := range d.Blocks {
		if b.Type == cooldoc.BlockImage && strings.HasPrefix(b.URI, "data:image/png;base64,") {
			return
		}
	}
	t.Fatalf("missing Visio image %+v", d)
}

func TestVisioStencil(t *testing.T) {
	parts := visioParts()
	parts["[Content_Types].xml"] = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/visio/document.xml" ContentType="application/vnd.ms-visio.stencil.main+xml"/></Types>`
	parts["visio/_rels/document.xml.rels"] = strings.NewReplacer("/pages\"", "/masters\"", "pages/pages.xml", "masters/masters.xml").Replace(parts["visio/_rels/document.xml.rels"])
	parts["visio/masters/masters.xml"] = `<Masters xmlns="http://schemas.microsoft.com/office/visio/2012/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><Master ID="1" Name="设备"><Rel r:id="r0"/></Master></Masters>`
	parts["visio/masters/_rels/masters.xml.rels"] = strings.NewReplacer("/page\"", "/master\"", "page2.xml", "m.xml").Replace(parts["visio/pages/_rels/pages.xml.rels"])
	parts["visio/masters/m.xml"] = strings.ReplaceAll(parts["visio/pages/page2.xml"], "PageContents", "MasterContents")
	d := parseFormat(t, "drawing.vssx", testutil.Zip(t, parts), "采购审批")
	if len(d.Pages) != 1 || d.Pages[0].Name != "设备" {
		t.Fatal(d.Pages)
	}
}
