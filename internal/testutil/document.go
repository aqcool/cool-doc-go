package testutil

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

func CountBlocks(blocks []layout.Block, kind layout.BlockType) int {
	n := 0
	for _, b := range blocks {
		if b.Type == kind {
			n++
		}
	}
	return n
}

func CheckLayout(t *testing.T, name string, s *layout.Builder) {
	t.Helper()
	CheckDocument(t, name, s.Document())
}

func CheckDocument(t *testing.T, name string, d *layout.Document) {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	got, err := layout.ParseDocument(raw)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !reflect.DeepEqual(got.Blocks, d.Blocks) || !reflect.DeepEqual(got.Pages, d.Pages) {
		t.Fatalf("%s: round trip mismatch", name)
	}
	for _, key := range []string{"schema_name", "$ref", "table_cells", "grid", "self_ref"} {
		if bytes.Contains(raw, []byte("\""+key+"\":")) {
			t.Fatalf("unexpected field %q", key)
		}
	}
}
