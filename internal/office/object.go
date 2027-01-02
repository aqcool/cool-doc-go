package office

import (
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// officeObjectRecord 是 OOXML 复杂对象的中间表示。
type officeObjectRecord struct {
	kind         string
	name         string
	text         string
	relationship string
	target       string
	program      string
	geometry     string
	preview      *layout.ImageRef
}

// officeObjectClassName 返回复杂对象在图片分类元数据中的稳定类别。
func officeObjectClassName(kind string) string {
	switch strings.ToLower(kind) {
	case "smartart":
		return "smartart"
	case "wordart":
		return "wordart"
	case "shape":
		return "shape"
	case "ole", "embedded_object":
		return "embedded_object"
	default:
		return "office_object"
	}
}

// officeObjectCaption 生成用于检索的对象说明，优先保留对象中的可见文本。
func officeObjectCaption(record officeObjectRecord) string {
	if text := strings.TrimSpace(record.text); text != "" {
		return text
	}
	if name := strings.TrimSpace(record.name); name != "" {
		return name
	}
	if record.program != "" {
		return record.program
	}
	if record.target != "" {
		return path.Base(record.target)
	}
	return officeObjectClassName(record.kind)
}

// addOfficeObjectPicture 把复杂 Office 对象追加为图片节点，并把
// 可见语义放入 caption 引用，保证 content_list 与分块链路可以检索。
func addOfficeObjectPicture(doc *layout.Builder, record officeObjectRecord, prov []layout.SourcePosition, parent *layout.NodeRef, layer layout.ContentLayer) layout.NodeRef {
	confidence := 1.0
	if record.preview == nil {
		record.preview = renderOfficeObjectSVG(record)
	}
	ref := doc.AddPicture(record.preview, prov, parent)
	picture := &doc.Pictures[ref.Idx]
	picture.ContentLayer = layer
	picture.Meta = &layout.PictureMeta{
		Classification: &layout.PictureClassificationMetaField{Predictions: []layout.PictureClassificationPrediction{{
			PredictionMeta: layout.PredictionMeta{Confidence: &confidence, CreatedBy: "cooldoc-ooxml"},
			ClassName:      officeObjectClassName(record.kind),
		}}},
		ObjectTarget: record.target,
	}
	doc.AddCaption(ref, officeObjectCaption(record), nil)
	return ref
}

// collectDrawingMLText 提取 DrawingML/DiagramML 子树内的可见文本并去重。
func collectDrawingMLText(data []byte) string {
	parts := collectXMLTextByLocalNames(data, map[string]bool{"t": true})
	seen := map[string]bool{}
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		result = append(result, part)
	}
	return strings.Join(result, "\n")
}

// collectXMLTextByLocalNames 收集指定 local name 元素中的字符数据。
func collectXMLTextByLocalNames(data []byte, names map[string]bool) []string {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var (
		active string
		parts  []string
	)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return parts
		}
		if err != nil {
			return parts
		}
		switch value := token.(type) {
		case xml.StartElement:
			if names[value.Name.Local] {
				active = value.Name.Local
			}
		case xml.EndElement:
			if value.Name.Local == active {
				active = ""
			}
		case xml.CharData:
			if active != "" {
				parts = append(parts, string(value))
			}
		}
	}
}
