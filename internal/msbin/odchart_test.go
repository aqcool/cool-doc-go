package msbin

import (
	"reflect"
	"strings"
	"testing"
)

func TestEmbeddedChartData(t *testing.T) {
	const input = `<office:document-content xmlns:office="office" xmlns:table="table" xmlns:text="text" xmlns:chart="chart">
	<office:body><office:chart><chart:chart><table:table>
	<table:table-header-rows><table:table-row><table:table-cell/><table:table-cell><text:p>销售</text:p></table:table-cell></table:table-row></table:table-header-rows>
	<table:table-rows><table:table-row><table:table-cell><text:p>Q1</text:p></table:table-cell><table:table-cell office:value="8.2"/></table:table-row></table:table-rows>
	</table:table></chart:chart></office:chart></office:body></office:document-content>`
	chart := odChartTable([]byte(input))
	if chart == nil || chart.HeaderRows != 1 || !reflect.DeepEqual(chart.Rows, [][]string{{"", "销售"}, {"Q1", "8.2"}}) {
		t.Fatalf("chart = %+v", chart)
	}
	for _, bad := range []string{input[:len(input)/2], strings.Replace(input, "<table:table-cell/>", "", 1), strings.Replace(input, "<table:table-cell/>", `<table:table-cell table:number-columns-repeated="1000000"/>`, 1)} {
		if odChartTable([]byte(bad)) != nil {
			t.Fatal("malformed or unsupported chart accepted")
		}
	}
}
