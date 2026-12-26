package ppt

import "testing"

func TestOverlappingCellShapesKeepText(t *testing.T) {
	table := tableOf([]item{
		{placed: true, at: rect{0, 0, 100, 20}, paras: []para{{text: "A"}}},
		{placed: true, at: rect{50, 0, 100, 20}, paras: []para{{text: "B"}}},
	}).table
	if len(table.Merges) != 0 || table.Rows[0][1] != "B" {
		t.Fatalf("table = %+v", table)
	}
}
