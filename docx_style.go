package cooldoc

import (
	"bytes"
	"encoding/xml"
	"regexp"
	"strconv"
	"strings"
)

// wordStyleDef 样式表中的段落样式定义。
type wordStyleDef struct {
	name       string // w:name 显示名
	basedOn    string // w:basedOn 父样式 id（空表示无）
	outlineLvl int64  // w:outlineLvl 大纲级别原始值（0 起算）
	hasOutline bool   // 是否定义了 outlineLvl（区分"未定义"与"级别 0"）
}

// 样式文件损坏时保留已读到的样式，继续解析正文。
func parseWordStyles(xmlBytes []byte) map[string]wordStyleDef {
	styles := map[string]wordStyleDef{}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	curID := ""
	inStyle := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "style" && !inStyle {
				curID = xmlAttrVal(t.Attr, "styleId")
				styles[curID] = wordStyleDef{}
				inStyle = true
				continue
			}
			if !inStyle {
				continue
			}
			def := styles[curID]
			switch t.Name.Local {
			case "name":
				def.name = xmlAttrVal(t.Attr, "val")
			case "basedOn":
				def.basedOn = xmlAttrVal(t.Attr, "val")
			case "outlineLvl":
				def.outlineLvl = xmlAttrInt(t.Attr, "val", 0)
				def.hasOutline = true
			}
			styles[curID] = def
		case xml.EndElement:
			if t.Name.Local == "style" && inStyle {
				inStyle = false
				curID = ""
			}
		}
	}
	return styles
}

type wordStyleKind int

const (
	wordStyleText wordStyleKind = iota
	wordStyleTitle
	wordStyleHeading
	wordStyleCode
)

var wordCodeStyleNames = map[string]bool{
	"source code":       true,
	"code":              true,
	"code block":        true,
	"code listing":      true,
	"html preformatted": true,
	"preformatted text": true,
	"preformatted":      true,
	"verbatim":          true,
}

var wordCodeStyleIDs = map[string]bool{
	"sourcecode":       true,
	"source_code":      true,
	"code":             true,
	"codeblock":        true,
	"codelisting":      true,
	"htmlpreformatted": true,
	"preformattedtext": true,
	"preformatted":     true,
	"verbatim":         true,
}

// 标题样式优先使用大纲级别，再按当前样式和父样式的 ID、名称查找 Heading N。
func (w *docxWalker) classifyParagraphStyle(styleID string) (wordStyleKind, int64) {
	styleID = strings.TrimSpace(styleID)
	if styleID == "" {
		return wordStyleText, 0
	}
	def := w.styles[styleID]
	var outline int64
	if def.hasOutline && def.outlineLvl >= 0 && def.outlineLvl < 9 {
		outline = def.outlineLvl + 1
	}

	labels := [4]string{styleID, def.name, def.basedOn}
	if def.basedOn != "" {
		labels[3] = w.styles[def.basedOn].name
	}
	var hasHeading, hasTitle bool
	for _, label := range labels {
		lower := strings.ToLower(label)
		hasTitle = hasTitle || strings.Contains(lower, "title")
		if !strings.Contains(lower, "heading") {
			continue
		}
		if outline > 0 {
			return wordStyleHeading, outline
		}
		if level := parseWordHeadingLevel(label); level > 0 {
			return wordStyleHeading, level
		}
		hasHeading = true
	}
	if hasHeading {
		return wordStyleHeading, 1
	}
	if w.isWordCodeStyle(styleID) {
		return wordStyleCode, 0
	}
	// 带大纲级别的文档标题不应被当成章节。
	if outline > 0 && !hasTitle {
		return wordStyleHeading, outline
	}
	if strings.EqualFold(styleID, "Title") || strings.EqualFold(def.name, "Title") {
		return wordStyleTitle, 0
	}
	return wordStyleText, 0
}

// 最多追溯 10 层，避免样式循环引用。
func (w *docxWalker) isWordCodeStyle(styleID string) bool {
	id := strings.TrimSpace(styleID)
	for depth := 0; id != "" && depth < 10; depth++ {
		def := w.styles[id]
		if wordCodeStyleNames[strings.ToLower(strings.TrimSpace(def.name))] ||
			wordCodeStyleIDs[strings.ToLower(id)] {
			return true
		}
		if def.basedOn == "" || def.basedOn == id {
			break
		}
		id = def.basedOn
	}
	return false
}

// wordHeadingLevelRe 匹配 Word 标题样式 id/name 的 "Heading N" 形态
// （不区分大小写，允许空格分隔，不设层级上限）。
var wordHeadingLevelRe = regexp.MustCompile(`(?i)^heading\s*(\d+)$`)

// 未匹配 Heading N 时返回 0，Heading 0 归入一级标题。
func parseWordHeadingLevel(style string) int64 {
	style = strings.TrimSpace(style)
	m := wordHeadingLevelRe.FindStringSubmatch(style)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	return max(n, 1)
}

// wordNumbering numbering.xml 解析产物：numId → abstractNumId → ilvl → numFmt。
type wordNumbering struct {
	abstractNums map[string]map[int64]string // abstractNumId → ilvl → numFmt
	nums         map[string]string           // numId → abstractNumId
}

// wordVisibleNumberingFormats 包含会产生可见编号的格式。
var wordVisibleNumberingFormats = map[string]bool{
	"decimal":     true,
	"lowerRoman":  true,
	"upperRoman":  true,
	"lowerLetter": true,
	"upperLetter": true,
	"decimalZero": true,
}

// 编号实例通过 abstractNumId 复用各层的编号格式。
func parseWordNumbering(xmlBytes []byte) *wordNumbering {
	n := &wordNumbering{
		abstractNums: map[string]map[int64]string{},
		nums:         map[string]string{},
	}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var (
		abstractID string
		lvls       map[int64]string
		curLvl     int64
		curNumID   string // 当前 w:num 的 numId（abstractNumId 关联目标）
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "abstractNum":
				abstractID = xmlAttrVal(t.Attr, "abstractNumId")
				lvls = map[int64]string{}
			case "lvl":
				if lvls != nil {
					curLvl = xmlAttrInt(t.Attr, "ilvl", 0)
				}
			case "numFmt":
				if lvls != nil {
					lvls[curLvl] = xmlAttrVal(t.Attr, "val")
				}
			case "num":
				curNumID = xmlAttrVal(t.Attr, "numId")
			case "abstractNumId":
				// 只记录当前编号实例第一次引用的定义。
				if abstractID == "" && curNumID != "" && n.nums[curNumID] == "" {
					n.nums[curNumID] = xmlAttrVal(t.Attr, "val")
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "abstractNum":
				if abstractID != "" {
					n.abstractNums[abstractID] = lvls
				}
				abstractID = ""
				lvls = nil
			case "num":
				curNumID = ""
			}
		}
	}
	return n
}

func (n *wordNumbering) hasVisibleNumberingFormat(numID int64, ilvl int64) bool {
	abstractID, ok := n.nums[strconv.FormatInt(numID, 10)]
	if !ok {
		return false
	}
	return wordVisibleNumberingFormats[n.abstractNums[abstractID][ilvl]]
}
