package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"path"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

// xlsxThreadedComment 保存一个 Excel 现代批注或回复。
type xlsxThreadedComment struct {
	ID       string
	ParentID string
	Cell     string
	PersonID string
	Created  string
	Resolved *bool
	Text     string
	Mentions []layout.OfficeCommentMention
}

// parseXLSXCommentAuthors 从 workbook 的 person 关系或标准部件路径读取人员表。
func parseXLSXCommentAuthors(reader *zip.Reader) map[string]layout.OfficeCommentAuthor {
	authors := map[string]layout.OfficeCommentAuthor{}
	if reader == nil {
		return authors
	}
	personPath := "xl/persons/person.xml"
	relsXML, _ := readZipFileBytes(reader, "xl/_rels/workbook.xml.rels")
	for _, target := range parseOOXMLRelationships(relsXML, "/person", "xl") {
		personPath = target
		break
	}
	data, _ := readZipFileBytes(reader, personPath)
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.Token()
		if err != nil {
			return authors
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "person" {
			continue
		}
		author := layout.OfficeCommentAuthor{
			ID: xmlAttrVal(start.Attr, "id"), Name: xmlAttrVal(start.Attr, "displayName"),
			UserID: xmlAttrVal(start.Attr, "userId"), ProviderID: xmlAttrVal(start.Attr, "providerId"),
		}
		if author.ID != "" {
			authors[author.ID] = author
		}
	}
}

// parseXLSXThreadedComments 读取一个 worksheet 对应的 threadedComment 部件。
func parseXLSXThreadedComments(reader *zip.Reader, sheetPart string) []xlsxThreadedComment {
	if reader == nil || sheetPart == "" {
		return nil
	}
	relsPath := path.Join(path.Dir(sheetPart), "_rels", path.Base(sheetPart)+".rels")
	relsXML, _ := readZipFileBytes(reader, relsPath)
	targets := parseOOXMLRelationships(relsXML, "/threadedComment", path.Dir(sheetPart))
	var comments []xlsxThreadedComment
	for _, target := range targets {
		data, _ := readZipFileBytes(reader, target)
		comments = append(comments, parseXLSXThreadedCommentPart(data)...)
	}
	return comments
}

// parseXLSXThreadedCommentPart 解析 ThreadedComments XML，未知扩展安全忽略。
func parseXLSXThreadedCommentPart(data []byte) []xlsxThreadedComment {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var comments []xlsxThreadedComment
	for {
		token, err := dec.Token()
		if err != nil {
			return comments
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "threadedComment" {
			continue
		}
		raw, err := collectSubTree(dec, start)
		if err != nil {
			return comments
		}
		comment := xlsxThreadedComment{
			ID: xmlAttrVal(start.Attr, "id"), ParentID: xmlAttrVal(start.Attr, "parentId"),
			Cell: xmlAttrVal(start.Attr, "ref"), PersonID: xmlAttrVal(start.Attr, "personId"),
			Created: xmlAttrVal(start.Attr, "dT"), Resolved: officeResolvedStatus(xmlAttrVal(start.Attr, "done")),
		}
		comment.Text, comment.Mentions = parseXLSXThreadedCommentBody(raw)
		if comment.ID != "" && strings.TrimSpace(comment.Text) != "" {
			comments = append(comments, comment)
		}
	}
}

// parseXLSXThreadedCommentBody 提取现代批注正文及 @mention 字符范围。
func parseXLSXThreadedCommentBody(raw []byte) (string, []layout.OfficeCommentMention) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	text := ""
	var mentions []layout.OfficeCommentMention
	for {
		token, err := dec.Token()
		if err != nil {
			return strings.TrimSpace(text), mentions
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "text":
				var part string
				if err := dec.DecodeElement(&part, &value); err == nil {
					text += part
				}
			case "mention":
				start, _ := strconv.ParseInt(xmlAttrVal(value.Attr, "startIndex"), 10, 64)
				length, _ := strconv.ParseInt(xmlAttrVal(value.Attr, "length"), 10, 64)
				mentions = append(mentions, layout.OfficeCommentMention{
					PersonID: xmlAttrVal(value.Attr, "mentionpersonId"), MentionID: xmlAttrVal(value.Attr, "mentionId"),
					Start: start, Length: length,
				})
			}
		}
	}
}

func (s *xlsxSheet) noteLayer() layout.ContentLayer {
	if s.layer == layout.LayerInvisible {
		return layout.LayerInvisible
	}
	return layout.LayerNotes
}

func (s *xlsxSheet) linkComment(row, col int, comment layout.NodeRef) bool {
	ref, ok := s.tableAt(row, col)
	if ok {
		table := &s.doc.Tables[ref.Idx]
		table.Comments = append(table.Comments, layout.CommentRef{NodeRef: comment})
	}
	return ok
}

// 返回已有回复链的单元格，跳过 Excel 为旧客户端保存的占位批注。
func (s *xlsxSheet) addThreadedComments() map[string]bool {
	comments := parseXLSXThreadedComments(s.reader, s.part.path)
	if len(comments) == 0 {
		return nil
	}
	authors := parseXLSXCommentAuthors(s.reader)
	commentedCells := map[string]bool{}
	byID := make(map[string]xlsxThreadedComment, len(comments))
	parents := make(map[string]string, len(comments))
	for _, comment := range comments {
		byID[comment.ID] = comment
		parents[comment.ID] = comment.ParentID
		if comment.Cell != "" {
			commentedCells[comment.Cell] = true
		}
	}
	roots := commentRoots(parents)
	groups := map[string]layout.NodeRef{}
	for _, comment := range comments {
		root := roots[comment.ID]
		if _, exists := groups[root]; exists {
			continue
		}
		rootComment := byID[root]
		groups[root] = s.doc.AddGroup(layout.GroupNode{
			ContentLayer: s.noteLayer(),
			Label:        layout.GroupLabelCommentSection, Name: "comment-" + root,
			Comment: &layout.OfficeCommentData{
				ID: rootComment.ID, Author: authors[rootComment.PersonID], Created: rootComment.Created,
				Resolved: rootComment.Resolved, Cell: rootComment.Cell,
			},
		}, &s.group)
	}
	linkedRoots := map[string]bool{}
	for _, comment := range comments {
		root := roots[comment.ID]
		groupRef := groups[root]
		cell := comment.Cell
		if cell == "" && comment.ParentID != "" {
			cell = byID[root].Cell
		}
		col, row, err := excelCellCoordinates(cell)
		var prov []layout.SourcePosition
		if err == nil {
			prov = s.position(row, col, row+1, col+1)
			s.include(row+1, col+1)
			if !linkedRoots[root] {
				linkedRoots[root] = s.linkComment(row, col, groupRef)
			}
		}
		noteRef := s.doc.AddText(layout.LabelText, strings.TrimSpace(comment.Text), prov, &groupRef)
		s.doc.Texts[noteRef.Idx].ContentLayer = s.noteLayer()
		s.doc.Texts[noteRef.Idx].Comment = &layout.OfficeCommentData{
			ID: comment.ID, ParentID: comment.ParentID, Author: authors[comment.PersonID],
			Created: comment.Created, Resolved: comment.Resolved, Cell: cell, Mentions: comment.Mentions,
		}
	}
	return commentedCells
}

// excelCellCoordinates 把 A1 坐标转换为 0 起行列，非法坐标返回错误。
func excelCellCoordinates(cell string) (int, int, error) {
	col, row, err := excelize.CellNameToCoordinates(cell)
	return col - 1, row - 1, err
}
