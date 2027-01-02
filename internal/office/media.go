package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// officeRelNS OOXML relationships 属性命名空间（r:embed/r:id 等引用属性）。
const officeRelNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

// ooxmlCorePropsMeta 从 OOXML zip 容器读取 docProps/core.xml 并解析为
// sourceMeta；部件缺失或读取失败返回 nil（元数据尽力而为，不影响主解析）。
func ooxmlCorePropsMeta(reader *zip.Reader) *layout.SourceMeta {
	raw, err := readZipFileBytes(reader, "docProps/core.xml")
	if err != nil {
		return nil
	}
	return parseOOXMLCoreProps(raw)
}

// parseOOXMLCoreProps 解析 OOXML docProps/core.xml（DC/DCTERMS 命名空间）为
// sourceMeta：dc:title/dc:creator/dc:subject/dc:language/dcterms:created；
// 畸形 XML 返回已解析部分，全部字段为空时返回 nil（避免空 meta 对象序列化）。
func parseOOXMLCoreProps(xmlBytes []byte) *layout.SourceMeta {
	if len(xmlBytes) == 0 {
		return nil
	}
	var meta layout.SourceMeta
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var inTitle, inCreator, inSubject, inLanguage, inCreated bool
	for {
		tok, err := dec.Token()
		if err != nil {
			break // 含 io.EOF 与畸形 XML：已解析字段照常返回
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "title":
				inTitle = true
			case "creator":
				inCreator = true
			case "subject":
				inSubject = true
			case "language":
				inLanguage = true
			case "created":
				inCreated = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "title":
				inTitle = false
			case "creator":
				inCreator = false
			case "subject":
				inSubject = false
			case "language":
				inLanguage = false
			case "created":
				inCreated = false
			}
		case xml.CharData:
			switch {
			case inTitle:
				meta.Title += string(t)
			case inCreator:
				meta.Author += string(t)
			case inSubject:
				meta.Subject += string(t)
			case inLanguage:
				meta.Language += string(t)
			case inCreated:
				meta.CreatedAt += string(t)
			}
		}
	}
	if meta == (layout.SourceMeta{}) {
		return nil
	}
	return &meta
}

// xmlAttrNS 按属性命名空间 URL 与 local 名取属性值，不存在时返回空串。
func xmlAttrNS(attrs []xml.Attr, space, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local && a.Name.Space == space {
			return a.Value
		}
	}
	return ""
}
