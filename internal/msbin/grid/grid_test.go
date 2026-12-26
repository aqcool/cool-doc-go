package grid

import "testing"

func TestMergeBridgesBlankRowsAndColumns(t *testing.T) {
	sh := Sheet{
		Cells:  []Cell{{Row: 0, Col: 0, Text: "A"}, {Row: 0, Col: 3, Text: "B"}, {Row: 3, Col: 0, Text: "C"}, {Row: 5, Col: 0, Text: "D"}},
		Merges: []Rect{{R0: 0, C0: 0, R1: 2, C1: 2}},
	}
	blocks := sh.Regions(nil)
	if len(blocks) != 2 || blocks[0].Block.Loc.Range != "A1:D4" || blocks[1].Row != 5 {
		t.Fatalf("regions = %+v", blocks)
	}
	tb := blocks[0].Block.Table
	if len(tb.Merges) != 1 || tb.Rows[0][3] != "B" || tb.Rows[3][0] != "C" {
		t.Fatalf("table = %+v", tb)
	}
}
