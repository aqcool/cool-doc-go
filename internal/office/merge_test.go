package office

import (
	"reflect"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

func TestOfficeMergeBounds(t *testing.T) {
	src := core.Block{Kind: core.KindTable, Table: &core.Table{
		Rows:   [][]string{{"A", "A", "A"}, {"A", "B", "B"}},
		Merges: []core.Merge{{Row: 0, Col: 1, RowSpan: 2, ColSpan: 2}},
	}}
	b, _, err := officeBlock(&src)
	if err != nil || !reflect.DeepEqual(b.Table.Rows, [][]string{{"A", "A", ""}, {"A", "", ""}}) {
		t.Fatalf("merge: %+v, %v", b.Table, err)
	}
	src.Table.Rows[1] = []string{"A"}
	if _, _, err := officeBlock(&src); err == nil {
		t.Fatal("out-of-bounds merge accepted")
	}
}
