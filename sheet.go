package cooldoc

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/aqcool/cool-doc-go/internal/msbin/core/xmlscan"
	"github.com/aqcool/cool-doc-go/internal/ooxml"
)

// 无法从损坏的工作簿展开共享公式时，保留显式标记。
const xlsxSharedFormulaPlaceholder = "SHARED_FORMULA"

// cellKey 表示从零开始的行列坐标。
type cellKey struct {
	row int
	col int
}

// sheetMerge 合并单元格的 0-based 锚点与跨度（行数/列数，对应 end 开区间偏移）。
type sheetMerge struct {
	anchorRow int
	anchorCol int
	rowSpan   int
	colSpan   int
}

// 工作表的补充信息只扫描一次，显示值和共享公式仍由 Excelize 处理。
type xlsxSheetInfo struct {
	extra                       map[cellKey]string // 稀疏单元格的显示值，以及没有缓存值时的公式
	shared                      map[cellKey]string
	columns                     []int
	references                  map[string]bool
	objects                     []officeObjectRecord
	merges                      []sheetMerge
	fallbackMerges, hasPictures bool
}

func (s *xlsxSheet) scanSheet(r io.Reader) xlsxSheetInfo {
	info := xlsxSheetInfo{
		extra: map[cellKey]string{}, shared: map[cellKey]string{}, references: map[string]bool{},
	}
	dec := xmlscan.New(r, nil)
	defer dec.Release()
	attr := func(name string) string {
		value, _ := dec.AttrAny(name)
		return string(value)
	}
	var axis string
	mergeEnd := make(map[int]int)
	// Excelize 按列读取时每列扫描一次 XML，只考虑少数远列、行号紧凑的表。
	columns := []int{}
	var row, lastCol, rowCount int
	for {
		tok := dec.Next()
		if tok == xmlscan.EOF {
			// 部件不完整时仍尝试由 Excelize 提取合并区域和图片。
			if dec.Err() != nil || dec.Stats.Cuts() != 0 {
				info.fallbackMerges, info.hasPictures = true, true
			} else if len(columns) > 0 && slices.Max(columns) >= 512*len(columns) && row <= 4*rowCount {
				info.columns = columns
			}
			return info
		}
		if tok == xmlscan.End && string(dec.Local()) == "c" {
			axis = ""
		}
		if tok != xmlscan.Start {
			continue
		}
		id, _ := dec.AttrURI(officeRelNS, "id")
		if len(id) > 0 {
			info.references[string(id)] = true
		}
		switch string(dec.Local()) {
		case "row":
			if columns != nil {
				n, err := strconv.Atoi(attr("r"))
				if err != nil || n <= row || n > excelize.TotalRows {
					columns = nil
				}
				row, lastCol = n, 0
				rowCount++
			}
		case "c":
			axis = attr("r")
			if attr("vm") != "" {
				info.hasPictures = true
			}
			if columns == nil {
				continue
			}
			col, r, err := excelize.CellNameToCoordinates(axis)
			if err != nil || r != row || col <= lastCol {
				columns = nil
				continue
			}
			lastCol = col
			if !slices.Contains(columns, col) {
				columns = append(columns, col)
				if len(columns) > 4 {
					columns = nil
				}
			}
		case "f":
			if axis == "" {
				continue
			}
			shared, si := attr("t") == "shared", attr("si")
			formula := string(dec.AppendText(nil))
			if dec.Err() != nil {
				info.fallbackMerges, info.hasPictures = true, true
				return info
			}
			col, row, err := excelize.CellNameToCoordinates(axis)
			if err != nil || row < 1 || col < 1 {
				continue
			}
			if strings.Contains(formula, "DISPIMG") {
				info.hasPictures = true
			}
			key := cellKey{row - 1, col - 1}
			if shared {
				info.shared[key] = axis
			}
			formula = strings.TrimSpace(formula)
			if formula == "" {
				formula = xlsxSharedFormulaPlaceholder
				if shared && si != "" {
					formula += "[" + si + "]"
				}
			}
			info.extra[key] = "=" + strings.TrimPrefix(formula, "=")
		case "mergeCell":
			if info.fallbackMerges {
				continue
			}
			ref := attr("ref")
			r, c, endR, endC, ok := parseXLSXCellRange(ref)
			if !ok || endR <= r || endC <= c || strings.ContainsAny(ref, "! \t\r\n") {
				info.fallbackMerges = true
				continue
			}
			// 同列合并区重叠或逆序时，沿用 Excelize 的范围归并规则。
			for col := c; col < endC; col++ {
				if mergeEnd[col] > r {
					info.fallbackMerges = true
					break
				}
				mergeEnd[col] = endR
			}
			info.merges = append(info.merges, sheetMerge{r, c, endR - r, endC - c})
		case "drawing":
			info.hasPictures = true
		case "oleObject":
			info.objects = append(info.objects, officeObjectRecord{
				kind: "ole", relationship: string(id),
				program: attr("progId"), name: attr("shapeId"),
			})
		}
	}
}

// xlsxSheetPart 记录 workbook.xml 中工作表对应的 OOXML 部件路径与类型。
type xlsxSheetPart struct {
	path       string
	chartSheet bool
}

// xlsxDrawingChart 表示工作表 DrawingML 内的图表关系及单元格锚点。
type xlsxDrawingChart struct {
	relID          string
	row, col       int
	endRow, endCol int
}

// xlsxPivotFieldMeta 保存数据透视表一个行、列、值或筛选字段。
type xlsxPivotFieldMeta struct {
	Data          string   `json:"data"`                     // Data 是源数据字段名。
	Name          string   `json:"name,omitempty"`           // Name 是透视表中的自定义显示名。
	Subtotal      string   `json:"subtotal,omitempty"`       // Subtotal 是值字段的聚合方式。
	SelectedItems []string `json:"selected_items,omitempty"` // SelectedItems 是当前保留的筛选成员。
	ShowValuesAs  int      `json:"show_values_as,omitempty"` // ShowValuesAs 是 excelize 定义的值展示计算类型。
	BaseField     string   `json:"base_field,omitempty"`     // BaseField 是比较或累计计算的基准字段。
	BaseItem      string   `json:"base_item,omitempty"`      // BaseItem 是比较计算的基准项。
}

// xlsxPivotTableMeta 保存数据透视表的数据源、布局和字段语义。
type xlsxPivotTableMeta struct {
	Name         string               `json:"name"`                // Name 是数据透视表名称。
	DataRange    string               `json:"data_range"`          // DataRange 是源数据区域或命名区域。
	PivotRange   string               `json:"pivot_range"`         // PivotRange 是结果在工作表中的范围。
	Rows         []xlsxPivotFieldMeta `json:"rows,omitempty"`      // Rows 是行字段。
	Columns      []xlsxPivotFieldMeta `json:"columns,omitempty"`   // Columns 是列字段。
	Data         []xlsxPivotFieldMeta `json:"data,omitempty"`      // Data 是聚合值字段。
	Filters      []xlsxPivotFieldMeta `json:"filters,omitempty"`   // Filters 是页筛选字段。
	Style        string               `json:"style,omitempty"`     // Style 是内置数据透视表样式名。
	RowTotals    bool                 `json:"row_grand_totals"`    // RowTotals 表示是否显示行总计。
	ColumnTotals bool                 `json:"column_grand_totals"` // ColumnTotals 表示是否显示列总计。
}

// ParseXLSX 每张工作表对应一页，按连通区域拆分表格，保留图片、图表和批注。
// 隐藏工作表保留在布局中，默认导出时隐藏。
func ParseXLSX(data []byte) (*Document, error) { return finishLayout(buildXLSX(data)) }

func buildXLSX(data []byte) (*layoutBuilder, error) {
	return ParseOptions{}.buildXLSX(data)
}

func (options ParseOptions) buildXLSX(data []byte) (*layoutBuilder, error) {
	var err error
	data, err = ooxml.NormalizeStrictOOXMLPackage(data, options.MaxPartBytes, options.MaxDecodedBytes)
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 归一化 Strict XLSX 失败: %w", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: options.MaxDecodedBytes})
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	doc := newLayout("xlsx")
	var reader *zip.Reader
	// 文档元数据（docProps/core.xml，增强能力：缺失不影响主解析）
	if zipReader, zipErr := zip.NewReader(bytes.NewReader(data), int64(len(data))); zipErr == nil {
		reader = zipReader
		doc.Meta = ooxmlCorePropsMeta(reader)
	}
	sheetParts := parseXLSXSheetParts(reader)
	remaining := cmp.Or(options.MaxXLSXCells, 4_000_000)
	names := f.GetSheetList()
	for i, name := range names {
		layer := LayerBody
		visible, err := f.GetSheetVisible(name)
		if err != nil {
			return nil, fmt.Errorf("cooldoc: 工作表 %q 可见性: %w", name, err)
		}
		if !visible {
			layer = LayerInvisible
		}
		sheet := xlsxSheet{
			maxImageBytes: options.MaxImageBytes,
			doc:           doc, file: f, reader: reader, part: sheetParts[name],
			name: name, pageNo: int64(i + 1), layer: layer,
			group: doc.addGroup(groupNode{Label: GroupLabelSheet, Name: name, ContentLayer: layer}, nil),
		}
		if err := sheet.parse(&remaining); err != nil {
			return nil, fmt.Errorf("cooldoc: 工作表 %q: %w", name, err)
		}
	}
	if doc.Meta == nil && len(names) > 0 {
		doc.Meta = &sourceMeta{}
	}
	if doc.Meta != nil {
		doc.Meta.PageCount = len(names)
	}
	return doc, nil
}

// xlsxSheet 保存当前工作表的解析状态。宽高按单元格计，包含图表和批注。
type xlsxSheet struct {
	maxImageBytes int64
	doc           *layoutBuilder
	file          *excelize.File
	reader        *zip.Reader
	part          xlsxSheetPart
	name          string
	group         nodeRef
	layer         ContentLayer
	pageNo        int64
	width, height int
}

func (s *xlsxSheet) include(endRow, endCol int) {
	s.width = max(s.width, endCol)
	s.height = max(s.height, endRow)
}

func (s *xlsxSheet) parse(remaining *int64) error {
	info := xlsxSheetInfo{fallbackMerges: true, hasPictures: true, extra: map[cellKey]string{}}
	if s.part.path != "" {
		if file, err := s.reader.Open(s.part.path); err == nil {
			info = s.scanSheet(file)
			file.Close()
		}
	}
	if s.part.chartSheet {
		s.addCharts(info.references)
		if len(s.doc.Groups[s.group.Idx].Children) == 0 {
			s.addChartPlaceholder()
		}
	} else {
		rows, err := s.readRows(&info, *remaining)
		if err != nil {
			return err
		}
		// 读取显示值之后再展开共享公式，避免 Excelize 重新编码整个工作表。
		for key, axis := range info.shared {
			if expanded, err := s.file.GetCellFormula(s.name, axis); err == nil && strings.TrimSpace(expanded) != "" {
				info.extra[key] = "=" + strings.TrimPrefix(strings.TrimSpace(expanded), "=")
			}
		}
		if err := s.addTables(rows, &info, remaining); err != nil {
			return err
		}
		s.addPivotTables()
		if info.hasPictures {
			s.addPictures()
		}
		s.addCharts(info.references)
		s.addOfficeObjects(info.objects)
		threaded := s.addThreadedComments()
		s.addComments(threaded)
	}
	sortXLSXGroupChildren(s.doc, s.group)
	s.doc.AddPage(s.pageNo, float64(s.width), float64(s.height))
	s.doc.Pages[s.pageNo-1].Name = s.name
	s.doc.Pages[s.pageNo-1].Hidden = s.layer == LayerInvisible
	return nil
}

// 实际有值的单元格是展开量的下界，读到超限即可停止。空行只用于保留原坐标。
func (s *xlsxSheet) readRows(info *xlsxSheetInfo, limit int64) ([][]string, error) {
	if len(info.columns) > 0 {
		return nil, s.readSparseColumns(info, limit)
	}
	iter, err := s.file.Rows(s.name)
	if err != nil {
		return nil, err
	}
	defer iter.Close()
	var rows [][]string
	for r := 0; iter.Next(); r++ {
		row, err := iter.Columns()
		if err != nil {
			return nil, err
		}
		if len(row) == 0 {
			continue
		}
		count := 0
		for _, value := range row {
			if value != "" {
				count++
			}
		}
		limit -= int64(count)
		if limit < 0 {
			return nil, errXLSXCells
		}
		// 宽而稀疏的行只保留有效坐标，及时释放左侧补齐的空字符串。
		if len(row) >= 256 && count*16 < len(row) {
			for c, value := range row {
				if value != "" {
					info.storeValue(cellKey{r, c}, value)
				}
			}
			continue
		}
		if r > len(rows) {
			rows = append(rows, make([][]string, r-len(rows))...)
		}
		rows = append(rows, row)
	}
	return rows, iter.Error()
}

func (info *xlsxSheetInfo) storeValue(key cellKey, value string) {
	info.extra[key] = value
	delete(info.shared, key)
}

func (s *xlsxSheet) readSparseColumns(info *xlsxSheetInfo, limit int64) error {
	cols, err := s.file.Cols(s.name)
	if err != nil {
		return err
	}
	for c := 1; cols.Next(); c++ {
		if !slices.Contains(info.columns, c) {
			continue
		}
		values, err := cols.Rows()
		if err != nil {
			return err
		}
		for r, value := range values {
			if value == "" {
				continue
			}
			limit--
			if limit < 0 {
				return errXLSXCells
			}
			info.storeValue(cellKey{r, c - 1}, value)
		}
	}
	return cols.Error()
}

func (s *xlsxSheet) addTables(rows [][]string, info *xlsxSheetInfo, remaining *int64) error {
	merges := info.merges
	if info.fallbackMerges {
		merges = parseSheetMerges(s.file, s.name)
	}

	// 无空洞的矩形本身就是一个连通区，直接使用 Excelize 的显示值。
	if len(info.extra) == 0 && !info.fallbackMerges && denseSheet(rows, merges) {
		height, width := len(rows), len(rows[0])
		if int64(height) > *remaining/int64(width) {
			return errXLSXCells
		}
		*remaining -= int64(height) * int64(width)
		t := &Table{Rows: rows, HeaderRows: 1}
		for _, m := range merges {
			t.addMerge(m.anchorRow, m.anchorCol, m.rowSpan, m.colSpan)
		}
		s.addSheetTable(t, 0, 0, height, width)
		return nil
	}

	occupied := make(map[cellKey]bool)
	for r, row := range rows {
		for c, text := range row {
			if text != "" {
				occupied[cellKey{r, c}] = true
			}
		}
	}
	for key := range info.extra {
		occupied[key] = true
	}
	if int64(len(occupied)) > *remaining {
		return errXLSXCells
	}
	for _, m := range merges {
		if m.rowSpan <= 0 || m.colSpan <= 0 {
			continue
		}
		if int64(m.rowSpan) > *remaining/int64(m.colSpan) {
			return errXLSXCells
		}
		for r := m.anchorRow; r < m.anchorRow+m.rowSpan; r++ {
			for c := m.anchorCol; c < m.anchorCol+m.colSpan; c++ {
				occupied[cellKey{r, c}] = true
			}
			if int64(len(occupied)) > *remaining {
				return errXLSXCells
			}
		}
	}
	keys := slices.AppendSeq(make([]cellKey, 0, len(occupied)), maps.Keys(occupied))
	slices.SortFunc(keys, compareCells)
	for _, start := range keys {
		if !occupied[start] {
			continue
		}
		first, last := takeRegion(start, occupied)
		height, width := int64(last.row-first.row+1), int64(last.col-first.col+1)
		if height > *remaining/width {
			return errXLSXCells
		}
		*remaining -= height * width
		s.addRegion(first, last, rows, info.extra, merges)
	}
	return nil
}

var errXLSXCells = errors.New("工作簿展开后的单元格数量超过 MaxXLSXCells 上限")

func denseSheet(rows [][]string, merges []sheetMerge) bool {
	if len(rows) == 0 || len(rows[0]) == 0 {
		return false
	}
	// scanSheet 已排除重叠合并区，合并范围内的空格也算已占用。
	empty := 0
	for _, row := range rows {
		if len(row) != len(rows[0]) {
			return false
		}
		for _, value := range row {
			if value == "" {
				empty++
			}
		}
	}
	for _, m := range merges {
		if m.anchorRow+m.rowSpan > len(rows) || m.anchorCol+m.colSpan > len(rows[0]) {
			return false
		}
		for _, row := range rows[m.anchorRow : m.anchorRow+m.rowSpan] {
			for _, value := range row[m.anchorCol : m.anchorCol+m.colSpan] {
				if value == "" {
					empty--
				}
			}
		}
	}
	return empty == 0
}

func compareCells(a, b cellKey) int {
	return cmp.Or(cmp.Compare(a.row, b.row), cmp.Compare(a.col, b.col))
}

// 优先关联透视表已有的结果区域。缺少缓存时，用字段信息补一张表。
func (s *xlsxSheet) addPivotTables() {
	pivots, err := s.file.GetPivotTables(s.name)
	if err != nil {
		return
	}
	sort.SliceStable(pivots, func(i, j int) bool {
		iRow, iCol, _, _, iOK := parseXLSXCellRange(pivots[i].PivotTableRange)
		jRow, jCol, _, _, jOK := parseXLSXCellRange(pivots[j].PivotTableRange)
		if iOK != jOK {
			return iOK
		}
		if iRow != jRow {
			return iRow < jRow
		}
		if iCol != jCol {
			return iCol < jCol
		}
		return pivots[i].Name < pivots[j].Name
	})
	for _, pivot := range pivots {
		metadata := newXLSXPivotTableMeta(pivot)
		startRow, startCol, endRow, endCol, ok := parseXLSXCellRange(pivot.PivotTableRange)
		if !ok {
			startRow, startCol, endRow, endCol = s.height, 0, s.height+1, 2
		}
		ref, found := s.tableAt(startRow, startCol)
		if !found {
			cells, rows, cols := xlsxPivotSemanticCells(metadata)
			prov := s.position(startRow, startCol, max(startRow+int(rows), endRow), max(startCol+int(cols), endCol))
			ref = s.doc.AddTable(cells, rows, cols, prov, &s.group)
			s.doc.Tables[ref.Idx].ContentLayer = s.layer
		}
		s.doc.Tables[ref.Idx].Pivot = &metadata
		if caption := xlsxPivotCaption(metadata); caption != "" {
			prov := s.position(startRow, startCol, startRow+1, max(startCol+1, endCol))
			s.doc.addCaption(ref, caption, prov)
		}
		s.include(endRow, endCol)
	}
}

// newXLSXPivotTableMeta 把 excelize 的数据透视表选项转为稳定 JSON 结构。
func newXLSXPivotTableMeta(pivot excelize.PivotTableOptions) xlsxPivotTableMeta {
	return xlsxPivotTableMeta{
		Name: pivot.Name, DataRange: pivot.DataRange, PivotRange: pivot.PivotTableRange,
		Rows: xlsxPivotFieldMetas(pivot.Rows), Columns: xlsxPivotFieldMetas(pivot.Columns),
		Data: xlsxPivotFieldMetas(pivot.Data), Filters: xlsxPivotFieldMetas(pivot.Filter),
		Style: pivot.PivotTableStyleName, RowTotals: pivot.RowGrandTotals, ColumnTotals: pivot.ColGrandTotals,
	}
}

// xlsxPivotFieldMetas 复制字段并隔离 SelectedItems 切片。
func xlsxPivotFieldMetas(fields []excelize.PivotTableField) []xlsxPivotFieldMeta {
	if len(fields) == 0 {
		return nil
	}
	result := make([]xlsxPivotFieldMeta, 0, len(fields))
	for _, field := range fields {
		result = append(result, xlsxPivotFieldMeta{
			Data: field.Data, Name: field.Name, Subtotal: field.Subtotal,
			SelectedItems: append([]string(nil), field.SelectedItems...),
			ShowValuesAs:  int(field.ShowValuesAs.Type), BaseField: field.ShowValuesAs.BaseField,
			BaseItem: field.ShowValuesAs.BaseItem,
		})
	}
	return result
}

// parseXLSXCellRange 把可带工作表名和绝对引用的 A1 范围转为
// 0 起始、结束开区间坐标。
func parseXLSXCellRange(reference string) (startRow, startCol, endRow, endCol int, ok bool) {
	if separator := strings.LastIndex(reference, "!"); separator >= 0 {
		reference = reference[separator+1:]
	}
	reference = strings.ReplaceAll(strings.TrimSpace(reference), "$", "")
	parts := strings.SplitN(reference, ":", 2)
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return 0, 0, 0, 0, false
	}
	startColumn, startLine, err := excelize.CellNameToCoordinates(strings.TrimSpace(parts[0]))
	if err != nil || startColumn <= 0 || startLine <= 0 {
		return 0, 0, 0, 0, false
	}
	endColumn, endLine := startColumn, startLine
	if len(parts) == 2 {
		endColumn, endLine, err = excelize.CellNameToCoordinates(strings.TrimSpace(parts[1]))
		if err != nil || endColumn <= 0 || endLine <= 0 {
			return 0, 0, 0, 0, false
		}
	}
	return startLine - 1, startColumn - 1, endLine, endColumn, true
}

// tableAt 只查找当前工作表中的表格，供透视表和批注关联使用。
func (s *xlsxSheet) tableAt(row, col int) (nodeRef, bool) {
	for _, ref := range s.doc.Groups[s.group.Idx].Children {
		if ref.Kind != refTables {
			continue
		}
		for _, pos := range s.doc.Tables[ref.Idx].Prov {
			box := pos.BBox
			if box != nil && float64(col) >= box.L && float64(col) < box.R &&
				float64(row) >= box.T && float64(row) < box.B {
				return ref, true
			}
		}
	}
	return nodeRef{}, false
}

// xlsxPivotSemanticCells 生成未缓存透视表的可检索属性表。
func xlsxPivotSemanticCells(metadata xlsxPivotTableMeta) ([]TableCell, int64, int64) {
	rows := [][]string{{"属性", "内容"}}
	for _, entry := range [][2]string{
		{"名称", metadata.Name}, {"源数据", metadata.DataRange}, {"结果范围", metadata.PivotRange},
		{"行字段", xlsxPivotFieldsText(metadata.Rows)}, {"列字段", xlsxPivotFieldsText(metadata.Columns)},
		{"值字段", xlsxPivotFieldsText(metadata.Data)}, {"筛选字段", xlsxPivotFieldsText(metadata.Filters)},
	} {
		if strings.TrimSpace(entry[1]) != "" {
			rows = append(rows, []string{entry[0], entry[1]})
		}
	}
	cells := make([]TableCell, 0, len(rows)*2)
	for rowIndex, row := range rows {
		for colIndex, text := range row {
			cells = append(cells, TableCell{
				Text: text, RowSpan: 1, ColSpan: 1,
				StartRowOffsetIdx: int64(rowIndex), EndRowOffsetIdx: int64(rowIndex + 1),
				StartColOffsetIdx: int64(colIndex), EndColOffsetIdx: int64(colIndex + 1),
				ColumnHeader: rowIndex == 0,
			})
		}
	}
	return cells, int64(len(rows)), 2
}

// xlsxPivotCaption 构造能直接进入 Markdown、content_list 和向量检索的语义说明。
func xlsxPivotCaption(metadata xlsxPivotTableMeta) string {
	parts := []string{"\u6570\u636e\u900f\u89c6\u8868\uff1a" + strings.TrimSpace(metadata.Name)}
	for _, entry := range [][2]string{
		{"行字段", xlsxPivotFieldsText(metadata.Rows)}, {"列字段", xlsxPivotFieldsText(metadata.Columns)},
		{"值字段", xlsxPivotFieldsText(metadata.Data)}, {"筛选字段", xlsxPivotFieldsText(metadata.Filters)},
	} {
		if entry[1] != "" {
			parts = append(parts, entry[0]+"："+entry[1])
		}
	}
	if len(parts) == 1 && strings.TrimSpace(metadata.Name) == "" {
		return ""
	}
	return strings.Join(parts, "；")
}

// xlsxPivotFieldsText 把字段显示名、聚合方式和已选成员序列化为简短文本。
func xlsxPivotFieldsText(fields []xlsxPivotFieldMeta) string {
	values := make([]string, 0, len(fields))
	for _, field := range fields {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			name = strings.TrimSpace(field.Data)
		}
		var qualifiers []string
		if subtotal := strings.TrimSpace(field.Subtotal); subtotal != "" {
			qualifiers = append(qualifiers, subtotal)
		}
		if len(field.SelectedItems) > 0 {
			qualifiers = append(qualifiers, strings.Join(field.SelectedItems, "、"))
		}
		if len(qualifiers) > 0 {
			name += "（" + strings.Join(qualifiers, "；") + "）"
		}
		if name != "" {
			values = append(values, name)
		}
	}
	return strings.Join(values, "、")
}

// xlsxAnchoredOfficeObject 保存工作表复杂对象及其左上角单元格锚点。
type xlsxAnchoredOfficeObject struct {
	record   officeObjectRecord
	row, col int
}

// addOfficeObjects 提取 drawing 中的形状/SmartArt 与 worksheet 中的
// OLE 对象。嵌入对象只保留语义和关系目标，绝不加载或执行二进制载荷。
func (s *xlsxSheet) addOfficeObjects(objects []officeObjectRecord) {
	if s.part.path == "" {
		return
	}
	dir, name := path.Split(s.part.path)
	relsXML, _ := readZipFileBytes(s.reader, path.Join(dir, "_rels", name+".rels"))
	drawingTargets := parseOOXMLRelationships(relsXML, "/drawing", path.Clean(dir))
	oleTargets := parseOOXMLRelationships(relsXML, "/oleObject", path.Clean(dir))

	for _, id := range slices.Sorted(maps.Keys(drawingTargets)) {
		target := drawingTargets[id]
		drawingXML, _ := readZipFileBytes(s.reader, target)
		drawingDir, drawingName := path.Split(target)
		drawingRels, _ := readZipFileBytes(s.reader, path.Join(drawingDir, "_rels", drawingName+".rels"))
		diagramTargets := parseOOXMLRelationships(drawingRels, "/diagramData", path.Clean(drawingDir))
		for _, object := range parseXLSXDrawingObjects(drawingXML) {
			if officeObjectClassName(object.record.kind) == "smartart" {
				object.record.target = diagramTargets[object.record.relationship]
				if data, err := readZipFileBytes(s.reader, object.record.target); err == nil && len(data) > 0 {
					object.record.text = collectDrawingMLText(data)
				}
			}
			prov := s.position(object.row, object.col, object.row+1, object.col+1)
			addOfficeObjectPicture(s.doc, object.record, prov, &s.group, s.layer)
			s.include(object.row+1, object.col+1)
		}
	}
	for _, record := range objects {
		record.target = oleTargets[record.relationship]
		addOfficeObjectPicture(s.doc, record, s.position(0, 0, 1, 1), &s.group, s.layer)
		s.include(1, 1)
	}
}

// parseXLSXDrawingObjects 解析 drawing 锚点中的形状和 SmartArt。
func parseXLSXDrawingObjects(data []byte) []xlsxAnchoredOfficeObject {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var objects []xlsxAnchoredOfficeObject
	for {
		token, err := decoder.Token()
		if err != nil {
			return objects
		}
		start, ok := token.(xml.StartElement)
		if !ok || (start.Name.Local != "twoCellAnchor" && start.Name.Local != "oneCellAnchor" && start.Name.Local != "absoluteAnchor") {
			continue
		}
		raw, err := collectSubTree(decoder, start)
		if err != nil {
			return objects
		}
		objects = append(objects, parseXLSXAnchorObjects(raw)...)
	}
}

// parseXLSXAnchorObjects 解析一个 drawing 锚点中的对象及起始坐标。
func parseXLSXAnchorObjects(data []byte) []xlsxAnchoredOfficeObject {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	row, col := 0, 0
	inFrom, inRow, inCol := false, false, false
	var objects []xlsxAnchoredOfficeObject
	var shape *officeObjectRecord
	inText := false
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "from":
				inFrom = true
			case "row":
				inRow = inFrom
			case "col":
				inCol = inFrom
			case "sp":
				shape = &officeObjectRecord{kind: "shape"}
			case "cNvPr":
				if shape != nil {
					shape.name = xmlAttrVal(value.Attr, "name")
				}
			case "prstGeom":
				if shape != nil {
					shape.geometry = xmlAttrVal(value.Attr, "prst")
				}
			case "relIds":
				objects = append(objects, xlsxAnchoredOfficeObject{record: officeObjectRecord{
					kind: "smartart", relationship: xmlAttrNS(value.Attr, officeRelNS, "dm"),
				}, row: row, col: col})
			case "t":
				inText = shape != nil
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "from":
				inFrom = false
			case "row":
				inRow = false
			case "col":
				inCol = false
			case "sp":
				if shape != nil {
					shape.text = strings.TrimSpace(shape.text)
					objects = append(objects, xlsxAnchoredOfficeObject{record: *shape, row: row, col: col})
				}
				shape = nil
			case "t":
				inText = false
			}
		case xml.CharData:
			text := strings.TrimSpace(string(value))
			if inRow && text != "" {
				row, _ = strconv.Atoi(text)
			}
			if inCol && text != "" {
				col, _ = strconv.Atoi(text)
			}
			if inText && shape != nil {
				shape.text += string(value)
			}
		}
	}
	return objects
}

// parseXLSXSheetParts 把 workbook.xml 的 sheet r:id 映射到 worksheet/
// chartsheet 部件；容器不完整时返回空映射，主解析仍由 excelize 降级完成。
func parseXLSXSheetParts(reader *zip.Reader) map[string]xlsxSheetPart {
	parts := map[string]xlsxSheetPart{}
	if reader == nil {
		return parts
	}
	workbookXML, err := readZipFileBytes(reader, "xl/workbook.xml")
	if err != nil || len(workbookXML) == 0 {
		return parts
	}
	relsXML, _ := readZipFileBytes(reader, "xl/_rels/workbook.xml.rels")
	worksheets := parseOOXMLRelationships(relsXML, "/worksheet", "xl")
	chartSheets := parseOOXMLRelationships(relsXML, "/chartsheet", "xl")
	var workbook struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(workbookXML, &workbook); err != nil {
		return parts
	}
	for _, sheet := range workbook.Sheets {
		if partPath := worksheets[sheet.RID]; partPath != "" {
			parts[sheet.Name] = xlsxSheetPart{path: partPath}
			continue
		}
		if partPath := chartSheets[sheet.RID]; partPath != "" {
			parts[sheet.Name] = xlsxSheetPart{path: partPath, chartSheet: true}
		}
	}
	return parts
}

// 无法读取图表部件时，保留图表工作表及其名称。
func (s *xlsxSheet) addChartPlaceholder() {
	meta := fallbackXLSXChartMeta(s.name)
	ref := s.doc.AddPicture(renderOOXMLChartSVG(meta), s.position(0, 0, 1, 1), &s.group)
	picture := &s.doc.Pictures[ref.Idx]
	picture.ContentLayer, picture.Meta = s.layer, meta
	s.include(1, 1)
}

// fallbackXLSXChartMeta 为无法读取 chart XML 的图表工作表构造
// 最小图表元数据，ChartData 留为空网格供后续解析增量填充。
func fallbackXLSXChartMeta(title string) *PictureMeta {
	return &PictureMeta{
		Classification: &PictureClassificationMetaField{Predictions: []PictureClassificationPrediction{{
			PredictionMeta: PredictionMeta{CreatedBy: "cooldoc-xlsx"},
			ClassName:      "chart",
		}}},
		TabularChart: &TabularChartMetaField{
			PredictionMeta: PredictionMeta{CreatedBy: "cooldoc-xlsx"},
			Title:          title,
			ChartData:      &TableData{TableCells: []TableCell{}, Orientation: TableOrientation0},
		},
	}
}

// addPictures 按锚点单元格顺序产出工作表内图片，
// ImageRef 保留 MIME、像素尺寸、DPI 与内嵌 data URI。
func (s *xlsxSheet) addPictures() {
	cells, err := s.file.GetPictureCells(s.name)
	if err != nil {
		return
	}
	unique := make(map[string]cellKey, len(cells))
	for _, cell := range cells {
		col, row, coordErr := excelize.CellNameToCoordinates(cell)
		if coordErr == nil {
			unique[cell] = cellKey{row: row - 1, col: col - 1}
		}
	}
	cells = cells[:0]
	for cell := range unique {
		cells = append(cells, cell)
	}
	slices.SortFunc(cells, func(a, b string) int { return compareCells(unique[a], unique[b]) })
	for _, cell := range cells {
		anchor := unique[cell]
		pictures, pictureErr := s.file.GetPictures(s.name, cell)
		if pictureErr != nil {
			continue
		}
		for _, picture := range pictures {
			size := &ImageSize{}
			if config, _, decodeErr := image.DecodeConfig(bytes.NewReader(picture.File)); decodeErr == nil {
				size.Width, size.Height = float64(config.Width), float64(config.Height)
			}
			prov := s.position(anchor.row, anchor.col, anchor.row+1, anchor.col+1)
			mime := ooxmlMediaMime(picture.Extension)
			ref := s.doc.AddPicture(&ImageRef{
				Mimetype: mime,
				Dpi:      defaultImageDPI,
				Size:     size,
				URI:      mediaDataURI(mime, picture.File, s.maxImageBytes),
			}, prov, &s.group)
			s.doc.Pictures[ref.Idx].ContentLayer = s.layer
			if picture.Format != nil {
				s.doc.addCaption(ref, strings.TrimSpace(picture.Format.AltText), nil)
			}
		}
		s.include(anchor.row+1, anchor.col+1)
	}
}

// addComments 把单元格批注产出为 notes 层文本，并在
// 坐标命中的 tableNode.comments 中建立细粒度引用。
func (s *xlsxSheet) addComments(threaded map[string]bool) {
	comments, err := s.file.GetComments(s.name)
	if err != nil {
		return
	}
	sort.SliceStable(comments, func(i, j int) bool {
		ic, ir, _ := excelize.CellNameToCoordinates(comments[i].Cell)
		jc, jr, _ := excelize.CellNameToCoordinates(comments[j].Cell)
		if ir != jr {
			return ir < jr
		}
		return ic < jc
	})
	for _, comment := range comments {
		if threaded[comment.Cell] {
			// Excel 会为 threaded comment 留下兼容旧客户端的占位批注；现代
			// 部件已经提供完整回复链时不重复输出该占位内容。
			continue
		}
		col, row, coordErr := excelize.CellNameToCoordinates(comment.Cell)
		if coordErr != nil {
			continue
		}
		col--
		row--
		text := strings.TrimSpace(comment.Text)
		if text == "" {
			var parts []string
			for _, run := range comment.Paragraph {
				parts = append(parts, run.Text)
			}
			text = strings.TrimSpace(strings.Join(parts, ""))
		}
		if text == "" {
			continue
		}
		prov := s.position(row, col, row+1, col+1)
		ref := s.doc.AddText(LabelText, text, prov, &s.group)
		s.doc.Texts[ref.Idx].ContentLayer = s.noteLayer()
		s.doc.Texts[ref.Idx].Comment = &officeCommentData{Cell: comment.Cell, Author: officeCommentAuthor{Name: comment.Author}}
		s.linkComment(row, col, ref)
		s.include(row+1, col+1)
	}
}

// 行列从零开始，结束位置不包含在内。
func (s *xlsxSheet) position(row, col, endRow, endCol int) []sourcePosition {
	return []sourcePosition{{
		PageNo: s.pageNo,
		BBox: &SourceBox{
			L: float64(col), T: float64(row), R: float64(endCol), B: float64(endRow),
			CoordOrigin: CoordOriginTopLeft,
		},
	}}
}

// addCharts 解析 sheet 部件指向的 DrawingML，把其中图表
// 按锚点顺序转为 pictureNode，数据与分类由共享 OOXML helper 构造。
func (s *xlsxSheet) addCharts(references map[string]bool) {
	drawingRels := referencedTargets(s.reader, s.part.path, references, "/drawing")
	for _, drawingID := range slices.Sorted(maps.Keys(drawingRels)) {
		drawingPath := drawingRels[drawingID]
		drawingXML, readErr := readZipFileBytes(s.reader, drawingPath)
		if readErr != nil {
			continue
		}
		charts := parseXLSXDrawingCharts(drawingXML)
		chartIDs := make(map[string]bool, len(charts))
		for _, chart := range charts {
			chartIDs[chart.relID] = true
		}
		chartTargets := referencedTargets(s.reader, drawingPath, chartIDs, "/chart")
		sort.SliceStable(charts, func(i, j int) bool {
			if charts[i].row != charts[j].row {
				return charts[i].row < charts[j].row
			}
			if charts[i].col != charts[j].col {
				return charts[i].col < charts[j].col
			}
			return charts[i].relID < charts[j].relID
		})
		resolver := newExcelizeChartFormulaResolver(s.file)
		for _, chart := range charts {
			target := chartTargets[chart.relID]
			if target == "" {
				continue
			}
			endRow := max(chart.endRow, chart.row+1)
			endCol := max(chart.endCol, chart.col+1)
			prov := s.position(chart.row, chart.col, endRow, endCol)
			ref, ok := addOOXMLChartPictureFromPart(s.doc, s.reader, target, resolver, prov, &s.group)
			if !ok {
				continue
			}
			picture := &s.doc.Pictures[ref.Idx]
			picture.ContentLayer = s.layer
			if s.part.chartSheet && picture.Meta != nil {
				if chart := picture.Meta.TabularChart; chart != nil && chart.Title == "" {
					chart.Title = s.name
				}
			}
			s.include(endRow, endCol)
		}
	}
}

func referencedTargets(reader *zip.Reader, partPath string, referenced map[string]bool, relTypeSuffix string) map[string]string {
	if len(referenced) == 0 {
		return nil
	}
	result := map[string]string{}
	relsPath := path.Join(path.Dir(partPath), "_rels", path.Base(partPath)+".rels")
	relsXML, _ := readZipFileBytes(reader, relsPath)
	for id, target := range parseOOXMLRelationships(relsXML, relTypeSuffix, path.Dir(partPath)) {
		if referenced[id] {
			result[id] = target
		}
	}
	return result
}

// parseXLSXDrawingCharts 解析 DrawingML 中的单元格锚点与 chart r:id；
// chartsheet 使用 absoluteAnchor，其无单元格坐标时回退到 0,0,1,1。
func parseXLSXDrawingCharts(data []byte) []xlsxDrawingChart {
	if len(data) == 0 {
		return nil
	}
	type marker struct {
		Col int `xml:"col"`
		Row int `xml:"row"`
	}
	type chartRef struct {
		RID string `xml:"id,attr"`
	}
	type graphicData struct {
		Chart chartRef `xml:"chart"`
	}
	type graphic struct {
		Data graphicData `xml:"graphicData"`
	}
	type graphicFrame struct {
		Graphic graphic `xml:"graphic"`
	}
	type anchor struct {
		From         *marker      `xml:"from"`
		To           *marker      `xml:"to"`
		GraphicFrame graphicFrame `xml:"graphicFrame"`
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var charts []xlsxDrawingChart
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || (start.Name.Local != "oneCellAnchor" && start.Name.Local != "twoCellAnchor" && start.Name.Local != "absoluteAnchor") {
			continue
		}
		var item anchor
		if decoder.DecodeElement(&item, &start) != nil || item.GraphicFrame.Graphic.Data.Chart.RID == "" {
			continue
		}
		chart := xlsxDrawingChart{relID: item.GraphicFrame.Graphic.Data.Chart.RID, endRow: 1, endCol: 1}
		if item.From != nil {
			chart.row, chart.col = item.From.Row, item.From.Col
			chart.endRow, chart.endCol = chart.row+1, chart.col+1
		}
		if item.To != nil {
			chart.endRow, chart.endCol = item.To.Row, item.To.Col
		}
		charts = append(charts, chart)
	}
	return charts
}

// sortXLSXGroupChildren 按 prov 的顶边、左边与元素类型对 sheet
// 直接子节点稳定排序，使表格/图片/图表/批注的读取顺序可重现。
func sortXLSXGroupChildren(doc *layoutBuilder, group nodeRef) {
	children := doc.Groups[group.Idx].Children
	sort.SliceStable(children, func(i, j int) bool {
		iTop, iLeft, iRank, iOK := xlsxRefPosition(doc, children[i])
		jTop, jLeft, jRank, jOK := xlsxRefPosition(doc, children[j])
		if iOK != jOK {
			return iOK
		}
		if iTop != jTop {
			return iTop < jTop
		}
		if iLeft != jLeft {
			return iLeft < jLeft
		}
		return iRank < jRank
	})
}

// xlsxRefPosition 返回参引元素首个 bbox 的顶边、左边与平局排序权重。
func xlsxRefPosition(doc *layoutBuilder, ref nodeRef) (float64, float64, int, bool) {
	var prov []sourcePosition
	rank := 3
	switch ref.Kind {
	case refTables:
		if ref.Idx >= 0 && ref.Idx < int64(len(doc.Tables)) {
			prov, rank = doc.Tables[ref.Idx].Prov, 0
		}
	case refPictures:
		if ref.Idx >= 0 && ref.Idx < int64(len(doc.Pictures)) {
			prov, rank = doc.Pictures[ref.Idx].Prov, 1
		}
	case refTexts:
		if ref.Idx >= 0 && ref.Idx < int64(len(doc.Texts)) {
			prov, rank = doc.Texts[ref.Idx].Prov, 2
		}
	}
	if len(prov) == 0 || prov[0].BBox == nil {
		return 0, 0, rank, false
	}
	return prov[0].BBox.T, prov[0].BBox.L, rank, true
}

// parseSheetMerges 解析 sheet 全部合并区域为 0-based 锚点 + 跨度
// （excelize 的起止坐标为 1-based 闭区间，此处转换为行数/列数）。
func parseSheetMerges(f *excelize.File, sheetName string) []sheetMerge {
	raw, err := f.GetMergeCells(sheetName, true)
	if err != nil {
		return nil
	}
	merges := make([]sheetMerge, 0, len(raw))
	for _, m := range raw {
		startCol, startRow, errStart := excelize.CellNameToCoordinates(m.GetStartAxis())
		endCol, endRow, errEnd := excelize.CellNameToCoordinates(m.GetEndAxis())
		if errStart != nil || errEnd != nil {
			continue
		}
		merges = append(merges, sheetMerge{
			anchorRow: startRow - 1,
			anchorCol: startCol - 1,
			rowSpan:   endRow - startRow + 1,
			colSpan:   endCol - startCol + 1,
		})
	}
	return merges
}

// takeRegion 沿上下左右查找相邻单元格，只保留区域边界。
func takeRegion(start cellKey, occupied map[cellKey]bool) (first, last cellKey) {
	first, last = start, start
	delete(occupied, start)
	stack := []cellKey{start}
	for len(stack) > 0 {
		lastIndex := len(stack) - 1
		cell := stack[lastIndex]
		stack = stack[:lastIndex]
		for _, delta := range [...]cellKey{{0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
			next := cellKey{cell.row + delta.row, cell.col + delta.col}
			if !occupied[next] {
				continue
			}
			delete(occupied, next)
			stack = append(stack, next)
			first.row, first.col = min(first.row, next.row), min(first.col, next.col)
			last.row, last.col = max(last.row, next.row), max(last.col, next.col)
		}
	}
	return first, last
}

func (s *xlsxSheet) addRegion(first, last cellKey, rows [][]string, extra map[cellKey]string, merges []sheetMerge) {
	minR, minC := first.row, first.col
	maxR, maxC := last.row, last.col
	// 直接写显示值和相对于表格的合并范围。没有缓存时保留原公式，不在解析器中求值。
	t := &Table{Rows: make([][]string, maxR-minR+1), HeaderRows: 1}
	for r := range t.Rows {
		t.Rows[r] = make([]string, maxC-minC+1)
		for c := range t.Rows[r] {
			text := sheetCellText(rows, r+minR, c+minC)
			if text == "" {
				text = extra[cellKey{r + minR, c + minC}]
			}
			t.Rows[r][c] = text
		}
	}
	for _, m := range merges {
		r, c := m.anchorRow-minR, m.anchorCol-minC
		t.addMerge(r, c, m.rowSpan, m.colSpan)
	}
	s.addSheetTable(t, minR, minC, maxR+1, maxC+1)
}

func (s *xlsxSheet) addSheetTable(t *Table, minR, minC, endRow, endCol int) {
	if title := splitSheetTitle(t); title != "" {
		ref := s.doc.AddText(LabelText, title, s.position(minR, minC, minR+1, endCol), &s.group)
		s.doc.Texts[ref.Idx].ContentLayer = s.layer
		minR++
	}
	ref := s.doc.addRowTable(t, s.position(minR, minC, endRow, endCol), &s.group)
	s.doc.Tables[ref.Idx].ContentLayer = s.layer
	s.include(endRow, endCol)
}

// 首行合并整行且下一行至少有两个表头时，单独输出标题。
func splitSheetTitle(t *Table) string {
	if len(t.Rows) < 2 || strings.TrimSpace(t.Rows[0][0]) == "" {
		return ""
	}
	i := slices.Index(t.Merges, [4]int{0, 0, 1, len(t.Rows[0])})
	if i < 0 {
		return ""
	}
	headers := 0
	for _, text := range t.Rows[1] {
		if strings.TrimSpace(text) != "" {
			headers++
		}
	}
	if headers < 2 {
		return ""
	}
	title := t.Rows[0][0]
	t.Rows = t.Rows[1:]
	t.Merges = slices.Delete(t.Merges, i, i+1)
	if len(t.Merges) == 0 {
		t.Merges = nil
	}
	for j := range t.Merges {
		t.Merges[j][0]--
	}
	return title
}

// sheetCellText 取 sheet 值网格 (r,c) 的缓存值，越界视为空
// （GetRows 会裁剪行尾空 cell，包围盒补空洞时依赖此兜底）。
func sheetCellText(rows [][]string, r, c int) string {
	if r >= len(rows) || c >= len(rows[r]) {
		return ""
	}
	return rows[r][c]
}

// csvDelimiters 的顺序决定候选分隔符得分相同时的优先级。
var csvDelimiters = []rune{',', ';', '\t', '|', ':'}

// ParseCSV 直接保留显示值，短行补齐至最大列宽。
func ParseCSV(data []byte) (*Document, error) {
	content := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	return parseDelimited(content, sniffCSVDelimiter(content))
}

func ParseTSV(data []byte) (*Document, error) {
	return parseDelimited(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), '\t')
}

func parseDelimited(content []byte, delim rune) (*Document, error) {
	reader := csv.NewReader(bytes.NewReader(content))
	reader.Comma = delim
	reader.FieldsPerRecord = -1
	var rows [][]string
	width := 0
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		width = max(width, len(row))
		if width > 0 && len(rows)+1 > 4_000_000/width {
			return nil, fmt.Errorf("cooldoc: 分隔表格展开后超过 400 万个单元格")
		}
		rows = append(rows, row)
	}
	doc := NewDocument()
	if len(rows) == 0 {
		return doc, nil
	}
	for i, row := range rows {
		if len(row) < width {
			rows[i] = append(row, make([]string, width-len(row))...)
		}
	}
	doc.add(Block{Type: BlockTable, Table: &Table{Rows: rows, HeaderRows: 1}})
	return doc, nil
}

// 仅为最终选中的分隔符构建表格。候选的列数不一致时立即淘汰。
func sniffCSVDelimiter(data []byte) rune {
	best, bestCols := ',', 1
	for _, d := range csvDelimiters {
		reader := csv.NewReader(bytes.NewReader(data))
		reader.Comma = d
		reader.ReuseRecord = true
		row, err := reader.Read()
		width := len(row)
		if err != nil || width <= bestCols {
			continue
		}
		for err == nil {
			_, err = reader.Read()
		}
		if err == io.EOF {
			best, bestCols = d, width
		}
	}
	return best
}
