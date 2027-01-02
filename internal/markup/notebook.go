package markup

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/media"
)

type notebookText string

func (s *notebookText) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		var lines []string
		if err := json.Unmarshal(b, &lines); err != nil {
			return err
		}
		*s = notebookText(strings.Join(lines, ""))
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = notebookText(v)
	return nil
}

func ParseNotebook(data []byte, maxImageBytes int64) (*layout.Document, error) {
	var nb struct {
		Version  int `json:"nbformat"`
		Metadata struct {
			Language struct{ Name string } `json:"language_info"`
		}
		Cells []struct {
			Kind    string `json:"cell_type"`
			Source  notebookText
			Outputs []struct {
				Text          notebookText
				Data          map[string]json.RawMessage
				EName, EValue string
			}
		}
	}
	if err := json.Unmarshal(data, &nb); err != nil {
		return nil, err
	}
	if nb.Version != 4 || nb.Cells == nil || len(nb.Cells) > 100000 {
		return nil, fmt.Errorf("cooldoc: 需要 nbformat 4 的 cells 数组，最多 10 万项")
	}
	doc := layout.NewDocument()
	lang := nb.Metadata.Language.Name
	if len(lang) > 64 || strings.ContainsAny(lang, "\r\n\x60") {
		lang = ""
	}
	for _, cell := range nb.Cells {
		s := string(cell.Source)
		switch cell.Kind {
		case "markdown":
			part, err := ParseMarkdown([]byte(s))
			if err != nil {
				return nil, err
			}
			layout.AppendSection(doc, part)
		case "raw":
			if s != "" {
				layout.Add(doc, layout.Block{Type: layout.BlockText, Text: s})
			}
		case "code":
			if s != "" {
				layout.Add(doc, layout.Block{Type: layout.BlockCode, Text: strings.TrimSuffix(s, "\n")})
				layout.SetStyle(doc, doc.Blocks[len(doc.Blocks)-1].ID, layout.BlockStyle{Lang: lang})
			}
			for _, output := range cell.Outputs {
				value := output.Text
				if output.EName != "" {
					value = notebookText(output.EName + ": " + output.EValue)
				}
				// 同一结果的不同 MIME 表示只输出一份。
				for _, mime := range []string{"image/png", "image/jpeg", "text/markdown", "text/plain", "text/html"} {
					raw, ok := output.Data[mime]
					if !ok {
						continue
					}
					if err := json.Unmarshal(raw, &value); err != nil {
						return nil, err
					}
					switch mime {
					case "image/png", "image/jpeg":
						b, err := base64.StdEncoding.DecodeString(string(value))
						if err != nil {
							return nil, err
						}
						uri := media.DataURI(mime, b, maxImageBytes)
						if uri == "" {
							return nil, fmt.Errorf("cooldoc: Notebook 图片为空或超限")
						}
						layout.Add(doc, layout.Block{Type: layout.BlockImage, URI: uri})
						value = ""
					case "text/markdown", "text/html":
						parse := ParseMarkdown
						if mime == "text/html" {
							parse = ParseHTML
						}
						sub, err := parse([]byte(value))
						if err != nil {
							return nil, err
						}
						layout.AppendSection(doc, sub)
						value = ""
					}
					break
				}
				if value != "" {
					layout.Add(doc, layout.Block{Type: layout.BlockCode, Text: strings.TrimSuffix(string(value), "\n")})
				}
			}
		default:
			return nil, fmt.Errorf("cooldoc: 不支持的 Notebook 单元格类型 %q", cell.Kind)
		}
	}
	return doc, nil
}
