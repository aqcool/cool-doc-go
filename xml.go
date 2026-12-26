package cooldoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"math"
	"strings"

	"golang.org/x/net/html/charset"
)

// 包内只按名字读取成员，不落盘。重复引用同一资源也计入总预算。
type xmlPackage struct {
	files   map[string]*zip.File
	left    int64
	maxPart int64
}

func openXMLPackage(data []byte, maxDecoded, maxPart int64) (*xmlPackage, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(z.File) > 10000 {
		return nil, fmt.Errorf("cooldoc: 文件成员过多")
	}
	pkg := &xmlPackage{files: make(map[string]*zip.File), left: maxDecoded, maxPart: maxPart}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !fs.ValidPath(f.Name) || strings.Contains(f.Name, "\\") || pkg.files[f.Name] != nil {
			return nil, fmt.Errorf("cooldoc: 非法或重复的成员路径 %q", f.Name)
		}
		pkg.files[f.Name] = f
	}
	return pkg, nil
}

func (pkg *xmlPackage) read(name string, limit int64) ([]byte, error) {
	f := pkg.files[name]
	if f == nil {
		return nil, fmt.Errorf("cooldoc: 缺少 %s", name)
	}
	limit = min(limit, pkg.left)
	if pkg.maxPart > 0 {
		limit = min(limit, pkg.maxPart)
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("cooldoc: %s 超过解压限制", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, min(limit, math.MaxInt64-1)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("cooldoc: %s 超过解压限制", name)
	}
	pkg.left -= int64(len(data))
	return data, nil
}

// 文本节点和元素按原顺序保存，便于读取段落内的多段样式文本。
type xmlElement struct {
	name     string
	space    string
	attrs    []xml.Attr
	text     string
	children []*xmlElement
}

func (n *xmlElement) attr(k string) string { return xmlAttrVal(n.attrs, k) }
func (n *xmlElement) child(k string) *xmlElement {
	for _, c := range n.children {
		if c.name == k {
			return c
		}
	}
	return nil
}
func (n *xmlElement) content() string {
	var s strings.Builder
	var visit func(*xmlElement)
	visit = func(e *xmlElement) {
		s.WriteString(e.text)
		for _, c := range e.children {
			visit(c)
		}
	}
	visit(n)
	return strings.TrimSpace(s.String())
}

func readXML(data []byte) (*xmlElement, error) {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	d.CharsetReader = charset.NewReaderLabel
	root := new(xmlElement)
	stack := []*xmlElement{root}
	for left := 1_000_000; ; {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		parent := stack[len(stack)-1]
		switch v := t.(type) {
		case xml.StartElement:
			left -= 1 + len(v.Attr)
			if len(stack) > 128 || left < 0 {
				return nil, fmt.Errorf("cooldoc: XML 嵌套过深或节点过多")
			}
			e := &xmlElement{name: v.Name.Local, space: v.Name.Space, attrs: v.Attr}
			parent.children = append(parent.children, e)
			stack = append(stack, e)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 1 && len(bytes.TrimSpace(v)) == 0 {
				continue
			}
			left--
			if left < 0 {
				return nil, fmt.Errorf("cooldoc: XML 文本节点过多")
			}
			parent.children = append(parent.children, &xmlElement{text: string(v)})
		}
	}
	if len(root.children) != 1 || root.children[0].name == "" {
		return nil, fmt.Errorf("cooldoc: XML 需要单一根元素")
	}
	return root.children[0], nil
}

// ParseXML 以元素名保留上下文，属性和混合内容按原顺序读取。
func ParseXML(data []byte) (*Document, error) { return parseDefault("xml", data) }

func parseXML(data []byte) (*Document, error) {
	root, err := readXML(data)
	if err != nil {
		return nil, err
	}
	doc := NewDocument()
	var walk func(*xmlElement, int) error
	walk = func(e *xmlElement, depth int) error {
		if len(doc.Blocks) > 100000 {
			return fmt.Errorf("cooldoc: XML 内容块过多")
		}
		var title strings.Builder
		title.WriteString(e.name)
		for _, a := range e.attrs {
			if a.Name.Space != "xmlns" && a.Name.Local != "xmlns" {
				title.WriteString(" " + a.Name.Local + "=" + a.Value)
			}
		}
		branch, mixed := false, false
		for _, c := range e.children {
			if c.name != "" {
				branch = true
			} else if strings.TrimSpace(c.text) != "" {
				mixed = true
			}
		}
		if !branch || mixed {
			if v := e.content(); v != "" {
				title.WriteString(": " + v)
			}
			doc.add(Block{Type: BlockText, Text: title.String()})
			return nil
		}
		doc.add(Block{Type: BlockHeading, Level: depth, Text: title.String()})
		for _, c := range e.children {
			if c.name != "" {
				if err := walk(c, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, 1); err != nil {
		return nil, err
	}
	return doc, nil
}
