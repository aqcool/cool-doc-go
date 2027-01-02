package cooldoc

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/testutil"
)

func TestDocumentReadBack(t *testing.T) {
	const input = `{"pages":[{"name":"一"},{},{"rotation":90}],"blocks":[
		{"id":"t","type":"table","table":{"rows":[["编码",""],["001","001"]],"header_rows":1,"merges":[[0,0,1,2]]},"regions":[{"page":1,"range":"A1:B2"}]},
		{"id":"c","type":"caption","target_id":"t","text":"库存"},
		{"id":"u","type":"table","continued_from":"t","confidence":0,"regions":[{"page":3,"box":[0,0,1,1]}],"table":{"html":"<table></table>"}}
	]}`
	doc, err := ParseByExt("saved.json", []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	testutil.CheckDocument(t, "saved.json", (*layout.Document)(doc))
	if len(doc.Pages) != 3 || doc.Pages[1] != (Page{}) || doc.Pages[2].Rotation != 90 || len(doc.Blocks) != 3 {
		t.Fatalf("layout: %+v", doc)
	}
	u := doc.Blocks[2]
	if u.ContinuedFrom != "t" || u.Confidence == nil || *u.Confidence != 0 || doc.Blocks[0].Confidence != nil || layout.PageNumber(u) != 3 {
		t.Fatalf("continuation: %+v", u)
	}
	if md := doc.ToMarkdown(); !strings.Contains(md, "库存\n\n| 编码 |  |\n| --- | --- |\n| 001 | 001 |") {
		t.Fatalf("table caption or repeat lost: %s", md)
	}
}

func TestDocumentRejectsInvalidLayouts(t *testing.T) {
	for _, input := range []string{
		`{}`, `{"blocks":null}`, `{"schema_name":"OtherDocument","blocks":[]}`,
		`{"blocks":[{"id":"a","type":"text","$ref":"#/texts/0"}]}`,
		`{"blocks":[{"id":"a","type":"text"},{"id":"a","type":"text"}]}`,
		`{"blocks":[{"id":"a","type":"unknown"}]}`,
		`{"blocks":[{"id":"a","type":"note","target_id":"missing"}]}`,
		`{"blocks":[{"id":"a","type":"text","continued_from":"a"}]}`,
		`{"blocks":[{"id":"a","type":"text","confidence":1.2}]}`,
		`{"pages":[{}],"blocks":[{"id":"a","type":"text","regions":[{"page":2}]}]}`,
		`{"blocks":[{"id":"a","type":"text","regions":[{"page":1,"box":[0,1,1,0]}]}]}`,
		`{"blocks":[{"id":"a","type":"table","table":{"rows":[["1"]],"merges":[[0,0,1,2]]}}]}`,
	} {
		if _, err := ParseDocument([]byte(input)); err == nil {
			t.Errorf("accepted invalid layout %s", input)
		}
	}
}

func TestDocumentHTMLSectionReferences(t *testing.T) {
	part, err := ParseHTML([]byte(`<h1>目录</h1><figure><img src="stock.png"><figcaption>库存图</figcaption></figure><table><tr><th colspan="2">编码</th></tr><tr><td>001</td><td>001</td></tr></table>`))
	if err != nil {
		t.Fatal(err)
	}
	doc := NewDocument()
	layout.AppendSection((*layout.Document)(doc), (*layout.Document)(part))
	layout.AppendSection((*layout.Document)(doc), (*layout.Document)(part))
	testutil.CheckDocument(t, "chapters", (*layout.Document)(doc))
	if len(doc.Blocks) != 8 {
		t.Fatalf("unexpected blocks: %+v", doc.Blocks)
	}
	for _, blocks := range [][]Block{doc.Blocks[:4], doc.Blocks[4:]} {
		img, cap, table := blocks[1], blocks[2], blocks[3].Table
		if img.Type != BlockImage || img.URI != "stock.png" || cap.Type != BlockCaption || cap.Text != "库存图" || cap.TargetID != img.ID {
			t.Fatalf("image or caption: %+v %+v", img, cap)
		}
		want := &Table{Rows: [][]string{{"编码", ""}, {"001", "001"}}, HeaderRows: 1, Merges: [][4]int{{0, 0, 1, 2}}}
		if !reflect.DeepEqual(table, want) {
			t.Fatalf("table: %+v", table)
		}
	}
}

func TestDocumentCoordinatesAndCaptionPage(t *testing.T) {
	s := layout.NewBuilder("coords")
	s.AddPage(2, 200, 100)
	r := s.AddPicture(&ImageRef{URI: "asset.png"}, []layout.SourcePosition{{PageNo: 2, BBox: &SourceBox{L: 20, T: 80, R: 180, B: 10, CoordOrigin: CoordOriginBottomLeft}}}, nil)
	c := s.AddText(LabelCaption, "示意图", nil, &r)
	s.Pictures[r.Idx].Captions = []layout.NodeRef{c}
	doc := s.Document()
	testutil.CheckDocument(t, "coords", doc)
	if got := doc.Blocks[0].Regions; !reflect.DeepEqual(got, []Region{{Page: 2, Box: &[4]float32{.1, .2, .9, .9}}}) {
		t.Fatalf("regions: %+v", got)
	}
	if cap := doc.Blocks[1]; cap.TargetID != doc.Blocks[0].ID || layout.PageNumber(cap) != 2 || cap.Regions[0].Box != nil {
		t.Fatalf("caption: %+v", cap)
	}
}
