// Adapted from go-cad by aqcool and contributors. See internal/cad/NOTICE and LICENSE.
package drawing

import (
	"bytes"
	"fmt"
	"os"
	"sort"

	"github.com/aqcool/cool-doc-go/internal/cad/bitstream"
	"github.com/aqcool/cool-doc-go/internal/cad/container"
	"github.com/aqcool/cool-doc-go/internal/cad/entity"
	"github.com/aqcool/cool-doc-go/internal/cad/object"
	"github.com/aqcool/cool-doc-go/internal/cad/objrec"
)

// Entity 对外暴露的图元接口（几何访问用于渲染与包围盒计算）。
type Entity interface {
	// Geometry 输出图元的描边段（折线近似；弧按弦高离散）与文字占位。
	bounds() Box2
}

// TextInfo 提取的图纸文本及位置（世界坐标）。
type TextInfo struct {
	Text  string
	Layer uint64
	X, Y  float64
}

// Document 解析完成的 DWG 文档模型。
type Document struct {
	Ver         container.DwgVersion
	Codepage    uint16
	ModelSpace  []any                        // 模型空间图元（entmode==2）
	Blocks      map[uint64][]any             // 块定义：BLOCK_HEADER handle → 块内图元
	Attribs     map[uint64]*entity.EntAttrib // ATTRIB handle → 属性
	LayerColors map[uint64]LayerColor
	// lightingUnits NOD 字典 LIGHTINGUNITS 条目的 DICTIONARYVAR 值（预扫描
	// 产物，主循环前探测），=="2" 时 LIGHT 实体按光度分支解码
	LightingUnits string
	// pspaceSpace pre-R13 图纸空间实体（HAS_PSPACE 位，LibreDWG entmode=1）：
	// pre-R13 的图纸空间实体位于主实体区，与 R13+（图纸空间内容在
	// blocks 的 PAPER_SPACE 块头内）不同，需要单独存档；不参与模型空间
	// 渲染，仅保证解码结果可见（审计/对照）。
	PspaceSpace []any
	// R2013+ 内部对象：命名字典与扩展记录（键 = 对象句柄）
	Dictionaries map[uint64]*object.ObjDictionary
	InternalObjs map[uint64]*object.ObjGeneric
	Xrecs        map[uint64]*object.ObjXrecord // LAYER handle → 颜色
	skipped      int                           // 解码失败被跳过的对象数
	ByHandle     map[uint64]any                // 实体句柄 → 实体对象（审计/round-trip 用）
	// debugFailures 调试：按句柄记录解码失败原因。
	debugFailures map[uint64]string
}

// Version 返回 DWG 版本串（如 AC1032）。
func (d *Document) Version() string { return d.Ver.VerString() }

// EntityByHandle 按句柄取实体对象（未找到返回 nil）。
func (d *Document) EntityByHandle(h uint64) any { return d.ByHandle[h] }

// objRecordR2010Plus 当前版本的记录是否为 R2010+ 布局。
func (d *Document) objRecordR2010Plus() bool { return d.Ver.R2010Plus() }

// InternalObjects 返回通用内部对象解码结果（SCALE/DICTIONARYVAR/APPID 等）。
func (d *Document) InternalObjects() map[uint64]*object.ObjGeneric { return d.InternalObjs }

// decodeInternalObjectOK 判断类型码/类名是否命中通用内部对象解码器。
func decodeInternalObjectOK(typeCode uint16, className string) bool {
	// DICTIONARYWDFLT（固定码 0x2B 或类名路由）
	if typeCode == 0x2B || className == "ACDBDICTIONARYWDFLT" || className == "DICTIONARYWDFLT" {
		return true
	}
	// UNKNOWN_OBJ 兜底：类类型（≥500）且无专门解码器的对象，
	// LibreDWG 同样以 UNKNOWN_OBJ 兜底（仅记录 unknown_bits）
	if typeCode >= 500 || className == "UNKNOWN_OBJ" || className == "ACDBASSOCPERSSUBENTMANAGER" {
		return true
	}
	if _, ok := object.InternalFixedDecoders[typeCode]; ok {
		return true
	}
	if className != "" {
		if _, ok := object.InternalClassDecoders[className]; ok {
			return true
		}
	}
	return false
}

// Skipped 返回解析失败被跳过的对象数量。
func (d *Document) Skipped() int { return d.skipped }

// Xrecords 返回全部 XRECORD 对象（含结构化 xdata）。
func (d *Document) Xrecords() map[uint64]*object.ObjXrecord { return d.Xrecs }

// Parse 解析 DWG 字节流。首版支持 AC1032（R2018）。
func Parse(data []byte) (*Document, error) {
	version, err := container.DetectVersion(data)
	if err != nil {
		return nil, err
	}
	if version == container.VerR2000 || version == container.VerR14 || version == container.VerR13 {
		// R13/R14 与 R2000 共用段目录式容器
		return parseR2000Document(data)
	}
	if version.PreR13() {
		// pre-R13 家族（R9/R10/R11）：固定偏移表驱动的字节布局，
		// 无对象图/句柄流，走独立解析路径（r11.go）
		return parsePreR13Document(data)
	}
	doc := &Document{
		Ver:          version,
		Codepage:     container.ReadCodepage(data),
		Blocks:       make(map[uint64][]any),
		Attribs:      make(map[uint64]*entity.EntAttrib),
		LayerColors:  make(map[uint64]LayerColor),
		Dictionaries: make(map[uint64]*object.ObjDictionary),
		Xrecs:        make(map[uint64]*object.ObjXrecord),
		InternalObjs: make(map[uint64]*object.ObjGeneric),
	}
	if err := doc.decodeObjects(data); err != nil {
		return nil, err
	}
	return doc, nil
}

// probeLightingUnits 预扫描对象图，定位 LIGHTINGUNITS 条目的值：
// 仅解码 DICTIONARY（0x2A）与 DICTIONARYVAR（类路由）两类对象（远小于
// 全量解码的代价），在任一字典的条目名中匹配 LIGHTINGUNITS 后返回对应
// DICTIONARYVAR 的 strvalue（LibreDWG dwg_variable_dict 查询语义；
// 该条目名在图纸变量字典中唯一，无需回溯 NOD→ROOT 链）。
// LIGHT 实体的光度分支由该值 =="2" 触发，须在实体主体解码前可知。
// 失败静默返回空串（按非光度基线解码）。
func probeLightingUnits(refs []objrec.ObjectRef, objectsData []byte, d *Document, dynamicTypes map[uint16]string) string {
	vars := map[uint64]string{}
	dicts := map[uint64]*object.ObjDictionary{}
	for _, ref := range refs {
		rec, err := objrec.ParseObjectRecord(objectsData, ref, d.objRecordR2010Plus())
		if err != nil {
			continue
		}
		h, err := objrec.ParseObjHeader(rec)
		if err != nil {
			continue
		}
		r := rec.BodyBitStream()
		switch h.TypeCode {
		case 0x2A:
			r.SetBitPos(h.DataStartBit)
			if dd, err := object.DecodeDictionaryObject(r, rec, d.Ver, d.Ver >= container.VerR2013); err == nil {
				dicts[ref.Handle] = dd
			}
		default:
			if objrec.EntityTypeName(h.TypeCode, dynamicTypes) == "DICTIONARYVAR" {
				r.SetBitPos(h.DataStartBit)
				if g, err := object.DecodeInternalObject(r, rec, d.Ver, d.Ver >= container.VerR2013, h.TypeCode, "DICTIONARYVAR", d.Codepage); err == nil {
					if v, ok := g.Field("strvalue").(string); ok {
						vars[ref.Handle] = v
					}
				}
			}
		}
	}
	for _, dic := range dicts {
		for i, txt := range dic.Texts {
			if txt != "LIGHTINGUNITS" || i >= len(dic.ItemHandles) {
				continue
			}
			if v, ok := vars[dic.ItemHandles[i]]; ok {
				return v
			}
		}
	}
	return ""
}

// decodeObjects 遍历对象数据库，解码实体、图层颜色与属性。
func (d *Document) decodeObjects(fileData []byte) error {
	objectsData, err := container.LoadNamedSectionData(fileData, "AcDb:AcDbObjects")
	if err != nil {
		return fmt.Errorf("cad: 加载对象数据段失败: %w", err)
	}
	index, err := object.BuildObjectIndex(fileData)
	if err != nil {
		return fmt.Errorf("cad: 加载对象索引段失败: %w", err)
	}
	dynamicTypes, _ := d.LoadDynamicTypes(fileData)
	EnsureFixedEntityTypes(dynamicTypes)
	// 按对象图条目数预聚合容器容量（大图纸数千~数万条目，实体占多数，
	// classify 逐条写入时免 map 逐次扩容 rehash）
	d.ByHandle = make(map[uint64]any, len(index))
	// 光度判定预扫描：NOD 字典 LIGHTINGUNITS 的 DICTIONARYVAR 值须在
	// LIGHT 实体主体解码前可知（影响位流长度），先于主循环探测
	d.LightingUnits = probeLightingUnits(index, objectsData, d, dynamicTypes)

	for _, ref := range index {
		rec, err := objrec.ParseObjectRecord(objectsData, ref, d.objRecordR2010Plus())
		if err != nil {
			d.skipped++
			continue
		}
		h, err := objrec.ParseObjHeader(rec)
		if err != nil {
			d.skipped++
			continue
		}
		switch h.TypeCode {
		case 0x33: // LAYER
			if lc, err := decodeLayerRecord(rec, ref.Handle, d.Ver); err == nil {
				d.LayerColors[ref.Handle] = lc
			}
			continue
		case 0x2A: // DICTIONARY
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if dd, err := object.DecodeDictionaryObject(r, rec, d.Ver, d.Ver >= container.VerR2013); err == nil {
				d.Dictionaries[ref.Handle] = dd
			} else if os.Getenv("CAD_DECODE_DBG") != "" {
				fmt.Fprintf(os.Stderr, "[dic] h=%d %v\n", ref.Handle, err)
			}
			continue
		case 0x4F: // XRECORD
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if xx, err := object.DecodeXrecordObject(r, rec, d.Ver, d.Ver >= container.VerR2013); err == nil {
				d.Xrecs[ref.Handle] = xx
			} else if os.Getenv("CAD_DECODE_DBG") != "" {
				fmt.Fprintf(os.Stderr, "[xrec] h=%d %v\n", ref.Handle, err)
			}
			continue
		}
		name := objrec.EntityTypeName(h.TypeCode, dynamicTypes)
		// 实体判定优先（WIPEOUT/LIGHT 等实体类不再被 UNKNOWN 对象兜底截走）
		if name == "" || !objrec.IsEntityType(h.TypeCode, dynamicTypes) {
			if decodeInternalObjectOK(h.TypeCode, name) {
				r := rec.BodyBitStream()
				r.SetBitPos(h.DataStartBit)
				if g, err := object.DecodeInternalObject(r, rec, d.Ver, d.Ver >= container.VerR2013, h.TypeCode, name, d.Codepage); err == nil {
					d.InternalObjs[ref.Handle] = g
				} else if os.Getenv("CAD_DECODE_DBG") != "" {
					fmt.Fprintf(os.Stderr, "[obj] h=%d type=%X %v\n", ref.Handle, h.TypeCode, err)
				}
			}
			continue
		}
		if name == "ATTDEF" {
			// 定义类标记：不参与渲染与文本，静默跳过
			continue
		}
		r := rec.BodyBitStream()
		r.SetBitPos(h.DataStartBit)
		if IsVersionedEntityKind(name) {
			// ACIS 系/WIPEOUT：版本感知专用解码（纳管进 entityByHandle）
			ent, err := DecodeVersionedEntity(r, h, ref.Handle, name, d.Ver)
			if err != nil {
				d.FailBy(ref, fmt.Errorf("%s: %w", name, err))
				d.skipped++
				continue
			}
			d.Classify(ent)
			continue
		}
		ent, err := entity.DecodeEntityFieldsVer(r, h, ref.Handle, h.Rec.Size, objrec.EntityTypeName(h.TypeCode, dynamicTypes), h.TypeCode, d.Ver, d.Codepage, dynamicTypes, d.LightingUnits)
		if err != nil {
			d.FailBy(ref, fmt.Errorf("%s: %w", objrec.EntityTypeName(h.TypeCode, dynamicTypes), err))
			d.skipped++
			continue
		}
		d.Classify(ent)
	}
	// 对象图遍历完成后聚合 POLYLINE 顶点（VERTEX 子实体按 owner 归属）
	d.AssemblePolylineChildren()
	return nil
}

// classify 按实体归属归类：entmode==2 → 模型空间；否则按 owner 归属块定义。
func (d *Document) Classify(ent any) {
	ec, ok := ent.(entity.EntityCommon)
	if !ok {
		return
	}
	if d.ByHandle == nil {
		d.ByHandle = make(map[uint64]any)
	}
	if h := ec.Common().Handle; h != 0 {
		d.ByHandle[h] = ent
	}
	switch e := ent.(type) {
	case *entity.EntAttrib:
		d.Attribs[e.Handle] = e
	}
	switch {
	case ec.Common().Mode == 1:
		// 图纸空间实体：不进模型空间渲染
	case ec.Common().Mode == 0:
		// 块定义内容：按 owner 归属（模型空间块头的内容渲染时按最大块启发式并入）
		if owner := ec.Common().Owner; owner != 0 {
			d.Blocks[owner] = append(d.Blocks[owner], ent)
		} else {
			d.ModelSpace = append(d.ModelSpace, ent)
		}
	default:
		// mode 2（模型空间）与 mode 3（未定归属）都进模型空间（对齐参考实现）
		d.ModelSpace = append(d.ModelSpace, ent)
	}
}

// Texts 提取图纸全部文本：模型空间直接文本 + INSERT 属性文本（递归展开块）。
func (d *Document) Texts() []TextInfo {
	var out []TextInfo
	seen := make(map[uint64]bool)
	var collect func(ent any)
	collect = func(ent any) {
		switch e := ent.(type) {
		case *entity.EntText:
			out = append(out, TextInfo{Text: StripMTextFormat(e.Text), Layer: e.Layer, X: e.Insertion.X, Y: e.Insertion.Y})
		case *entity.EntMText:
			out = append(out, TextInfo{Text: StripMTextFormat(e.Text), Layer: e.Layer, X: e.Insertion.X, Y: e.Insertion.Y})
		case *entity.EntAttrib:
			if !seen[e.Handle] {
				seen[e.Handle] = true
				out = append(out, TextInfo{Text: StripMTextFormat(e.Text), Layer: e.Layer, X: e.Insertion.X, Y: e.Insertion.Y})
			}
		case *entity.EntInsert:
			if seen[e.Handle] {
				return
			}
			seen[e.Handle] = true
			for _, ah := range e.Attribs {
				if a, ok := d.Attribs[ah]; ok {
					collect(a)
				}
			}
			for _, inner := range d.Blocks[e.BlockHeader] {
				collect(inner)
			}
		}
	}
	for _, ent := range d.ModelSpace {
		collect(ent)
	}
	return out
}

// loadDynamicTypes 解析 AcDb:Classes 动态类名表（≥500 类型码）。
// 解析失败时返回空表（基础图元类型码固定，不依赖该表）。
func (d *Document) LoadDynamicTypes(fileData []byte) (map[uint16]string, error) {
	data, err := container.LoadNamedSectionData(fileData, "AcDb:Classes")
	if err != nil {
		return nil, err
	}
	return container.ParseClassesSection(data, d.Ver)
}

// ensureFixedEntityTypes 补录 objTypeCode 静态表缺失的固定实体类型码
// （REGION=0x25/3DSOLID=0x26/BODY=0x27、HATCH=0x4E 在 R2000+ 为固定码但
// 静态表未收录；OLEFRAME=0x2B/OLE2FRAME=0x4A 为固定码），使 entityTypeName
// 与 isEntityType 能将这些对象路由到实体解码器而非静默跳过。仅在动态类名表
// 无同名映射时注入，不覆盖类段解析结果。dynamic 可为 nil（CLASSES 段
// 损坏时类表不可用），此时自建映射保证固定类型码解码不受影响。
func EnsureFixedEntityTypes(dynamic map[uint16]string) {
	if dynamic == nil {
		// CLASSES 段损坏（变异/畸形输入）时类表为 nil，自建映射
		// 继续注入固定类型码（批次 Q/T 模糊测试实证 nil 直接写会 panic）
		dynamic = map[uint16]string{}
	}
	fixed := map[uint16]string{
		0x25:  "REGION",
		0x26:  "3DSOLID",
		0x27:  "BODY",
		0x4E:  "HATCH", // R2000+ 固定码（R13/R14 为动态类，由类名表提供）
		0x2B:  "OLEFRAME",
		0x4A:  "OLE2FRAME",
		0x1F2: "PROXY_ENTITY",
	}
	for code, name := range fixed {
		if _, ok := dynamic[code]; !ok {
			dynamic[code] = name
		}
	}
}

// isVersionedEntityKind 判断实体类型是否需要版本感知的专用解码路径
// （ACIS 系与 WIPEOUT：entities.go 的类型分发无对应版本参数，由 cad.go
// 特判调用 decodeAcisVer/decodeWipeoutVer 后纳入 entityByHandle）。
func IsVersionedEntityKind(name string) bool {
	switch name {
	case "REGION", "3DSOLID", "BODY", "WIPEOUT", "TOLERANCE", "VIEWPORT":
		return true
	}
	return false
}

// decodeVersionedEntity 版本感知实体的扫描解码：与 decodeEntityFieldsVer
// 同一候选扫描框架，主体解码按类型分发到 ACIS 系/WIPEOUT 专用解码器。
func DecodeVersionedEntity(r *bitstream.BitStream, h objrec.ObjHeader, objHandle uint64, typeName string, ver container.DwgVersion) (any, error) {
	dataEnd := h.Rec.DataEndBit()
	startByte, startBit := r.Cursor()
	base := uint64(startByte)*8 + uint64(startBit)
	parsers := entity.HeadParsersForVersion(ver)
	ent, _, err := entity.ScanEntityBest(r, base, dataEnd, entity.HdlSizeFieldBits(h), parsers, objHandle, h.Rec.Size, typeName, h.TypeCode, func(r *bitstream.BitStream, head *entity.CommonEntityHead) (any, error) {
		switch typeName {
		case "WIPEOUT":
			return entity.DecodeWipeoutVer(r, head, ver)
		case "TOLERANCE":
			return entity.DecodeToleranceVer(r, head, ver)
		case "VIEWPORT":
			return entity.DecodeViewportVer(r, head, ver)
		}
		return entity.DecodeAcisVer(r, head, typeName, ver, ver)
	})
	return ent, err
}

// assemblePolylineChildren 将顶点子实体聚合到所属多段线（渲染/对照用），
// 在 classify 之后由 decodeObjects 统一调用。
// R2004+ 的顶点句柄已在 decodePolyline* 的 handle 流中解码（ownedHandles
// 非空，按流内顺序），不重复聚合；R13~R2000 通过 VERTEX.owner 归属收集，
// 按 handle 升序排列（顶点句柄连续分配，升序即 first→last 链序）。
func (d *Document) AssemblePolylineChildren() {
	parent2 := map[uint64]*entity.EntPolyline2d{}
	parent3 := map[uint64]*entity.EntPolyline3d{}
	link := func(list []any) {
		for _, e := range list {
			switch t := e.(type) {
			case *entity.EntPolyline2d:
				parent2[t.Handle] = t
			case *entity.EntPolyline3d:
				parent3[t.Handle] = t
			}
		}
	}
	link(d.ModelSpace)
	for _, list := range d.Blocks {
		link(list)
	}
	// verts2d/verts3d 按 owner 收集顶点句柄（升序由最终 sort 保证）
	verts2d := map[uint64][]uint64{}
	verts3d := map[uint64][]uint64{}
	gather := func(list []any) {
		for _, e := range list {
			switch v := e.(type) {
			case *entity.EntVertex2d:
				if v.Owner != 0 {
					verts2d[v.Owner] = append(verts2d[v.Owner], v.Handle)
				}
			case *entity.EntVertex3d:
				if v.Owner != 0 {
					verts3d[v.Owner] = append(verts3d[v.Owner], v.Handle)
				}
			}
		}
	}
	gather(d.ModelSpace)
	for _, list := range d.Blocks {
		gather(list)
	}
	for h, p := range parent2 {
		if len(p.OwnedHandles) > 0 {
			continue
		}
		p.OwnedHandles = append(p.OwnedHandles, verts2d[h]...)
		sortHandles(p.OwnedHandles)
	}
	for h, p := range parent3 {
		if len(p.OwnedHandles) > 0 {
			continue
		}
		p.OwnedHandles = append(p.OwnedHandles, verts3d[h]...)
		sortHandles(p.OwnedHandles)
	}
}

// sortHandles 句柄升序排序（顶点句柄连续分配时等价于 first→last 链序）。
func sortHandles(hs []uint64) {
	sort.Slice(hs, func(i, j int) bool { return hs[i] < hs[j] })
}

// stripMTextFormat 剥离 MTEXT 行内格式控制码（\\P 换行、{...} 分组、\\X 等）。
func StripMTextFormat(s string) string {
	var buf bytes.Buffer
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			next := s[i+1]
			switch next {
			case 'P': // 段落换行
				buf.WriteByte('\n')
				i++
			case '~': // 不换行空格
				buf.WriteByte(' ')
				i++
			case 'X': // 列分隔
				buf.WriteByte(' ')
				i++
			case 'A', 'C', 'c', 'F', 'f', 'H', 'L', 'l', 'O', 'o', 'Q', 'S', 'T', 'W':
				// 带参数指令：跳过指令字符与其参数（到 ';' 结束）
				i++
				for i < len(s) && s[i] != ';' {
					i++
				}
			case '\\':
				buf.WriteByte('\\')
				i++
			default:
				i++
			}
		case c == '{' || c == '}':
			// 分组括号剥离
		default:
			buf.WriteByte(c)
		}
	}
	return buf.String()
}

// failBy 记录单个对象的失败原因（调试辅助）。
func (d *Document) FailBy(ref objrec.ObjectRef, err error) {
	if d.debugFailures == nil {
		d.debugFailures = map[uint64]string{}
	}
	d.debugFailures[ref.Handle] = err.Error()
}

// DebugFailures 返回按句柄的失败原因（调试辅助）。
func (d *Document) DebugFailures() map[uint64]string { return d.debugFailures }

// EntityCount 返回模型空间实体数量（含最大块启发式并入的内容）。
func (d *Document) EntityCount() int {
	n := len(d.ModelSpace)
	for _, list := range d.Blocks {
		n += len(list)
	}
	return n
}

// parseR2000Document 解析 R2000(AC1015)/R14(AC1014) 文档：段数据不压缩，
// 对象图为 2 号段，对象记录偏移指向文件主体。
func parseR2000Document(data []byte) (*Document, error) {
	version, err := container.DetectVersion(data)
	if err != nil {
		return nil, err
	}
	doc := &Document{
		Ver:         version,
		Codepage:    container.ReadCodepage(data),
		Blocks:      make(map[uint64][]any),
		Attribs:     make(map[uint64]*entity.EntAttrib),
		LayerColors: make(map[uint64]LayerColor),
	}
	doc.Dictionaries = make(map[uint64]*object.ObjDictionary)
	doc.Xrecs = make(map[uint64]*object.ObjXrecord)
	doc.InternalObjs = make(map[uint64]*object.ObjGeneric)
	objectMap, err := container.ReadR2000Section(data, container.R2000SecObjectMap)
	if err != nil {
		return nil, fmt.Errorf("cad: 加载对象图失败: %w", err)
	}
	refs, err := objrec.ParseObjectMapHandles(objectMap)
	if err != nil {
		return nil, fmt.Errorf("cad: 解析 R2000 对象图失败: %w", err)
	}
	dynamicTypes, _ := doc.LoadR2000Classes(data)
	EnsureFixedEntityTypes(dynamicTypes)
	// 按对象图条目数预聚合实体句柄索引容量（同 decodeObjects）
	doc.ByHandle = make(map[uint64]any, len(refs))
	doc.LightingUnits = probeLightingUnits(refs, data, doc, dynamicTypes)

	for _, ref := range refs {
		rec, err := objrec.ParseObjectRecord(data, ref, false) // R2000 记录无 UMC/OT 前缀，偏移即文件内位置
		if err != nil {
			doc.skipped++
			continue
		}
		h, err := objrec.ParseObjHeader(rec)
		if err != nil {
			doc.skipped++
			continue
		}
		switch h.TypeCode {
		case 0x33: // LAYER
			if lc, err := decodeLayerRecord(rec, ref.Handle, doc.Ver); err == nil {
				doc.LayerColors[ref.Handle] = lc
			}
			continue
		case 0x2A: // DICTIONARY
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if dd, err := object.DecodeDictionaryObject(r, rec, doc.Ver, false); err == nil {
				doc.Dictionaries[ref.Handle] = dd
			}
			continue
		case 0x4F: // XRECORD
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if xx, err := object.DecodeXrecordObject(r, rec, doc.Ver, false); err == nil {
				doc.Xrecs[ref.Handle] = xx
			}
			continue
		}
		name := objrec.EntityTypeName(h.TypeCode, dynamicTypes)
		if name == "XRECORD" {
			// R13/R14 的 XRECORD 为类类型（type≥500 经类名表解析），非固定 0x4F
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if xx, err := object.DecodeXrecordObject(r, rec, doc.Ver, false); err == nil {
				doc.Xrecs[ref.Handle] = xx
			}
			continue
		}
		// 实体判定优先（同 decodeObjects）
		if name != "" && objrec.IsEntityType(h.TypeCode, dynamicTypes) {
			// 落到下方实体解码
		} else if decodeInternalObjectOK(h.TypeCode, name) {
			r := rec.BodyBitStream()
			r.SetBitPos(h.DataStartBit)
			if g, err := object.DecodeInternalObject(r, rec, doc.Ver, false, h.TypeCode, name, doc.Codepage); err == nil {
				doc.InternalObjs[ref.Handle] = g
			} else if os.Getenv("CAD_DECODE_DBG") != "" {
				fmt.Fprintf(os.Stderr, "[obj] h=%d type=%X %v\n", ref.Handle, h.TypeCode, err)
			}
			continue
		} else if name == "" {
			continue
		}
		r := rec.BodyBitStream()
		r.SetBitPos(h.DataStartBit)
		if IsVersionedEntityKind(name) {
			// ACIS 系/WIPEOUT：版本感知专用解码（纳管进 entityByHandle）
			ent, err := DecodeVersionedEntity(r, h, ref.Handle, name, doc.Ver)
			if err != nil {
				doc.FailBy(ref, fmt.Errorf("%s: %w", name, err))
				doc.skipped++
				continue
			}
			doc.Classify(ent)
			continue
		}
		ent, err := entity.DecodeEntityFieldsVer(r, h, ref.Handle, h.Rec.Size, objrec.EntityTypeName(h.TypeCode, dynamicTypes), h.TypeCode, doc.Ver, doc.Codepage, dynamicTypes, doc.LightingUnits)
		if err != nil {
			doc.FailBy(ref, fmt.Errorf("%s: %w", objrec.EntityTypeName(h.TypeCode, dynamicTypes), err))
			doc.skipped++
			continue
		}
		doc.Classify(ent)
	}
	// 对象图遍历完成后聚合 POLYLINE 顶点（VERTEX 子实体按 owner 归属）
	doc.AssemblePolylineChildren()
	return doc, nil
}

// loadR2000Classes R2000 类名表：名字以 TV 直接在主流。
func (d *Document) LoadR2000Classes(data []byte) (map[uint16]string, error) {
	classData, err := container.ReadR2000Section(data, container.R2000SecClasses)
	if err != nil {
		return nil, err
	}
	return container.ParseClassesSectionR13R15(classData)
}
