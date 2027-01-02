package markup

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/layout"
)

var cueTime = regexp.MustCompile("^((?:[0-9]{2,}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})[ \t]+-->[ \t]+((?:[0-9]{2,}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})(?:[ \t].*)?$")
var cueTags = regexp.MustCompile("(?i)</?(?:b|i|u|font|c|v|lang|ruby|rt)(?:[ .][^>]*)?>|<[0-9:.]+>")
var cueVoice = regexp.MustCompile("<v ([^>]+)>")

func ParseSubtitles(data []byte) (*layout.Document, error) {
	doc := layout.NewDocument()
	s := strings.ReplaceAll(PlainText(data), "\r\n", "\n")
	var group []string
	flush := func() error {
		if len(group) == 0 {
			return nil
		}
		first := group[0]
		if first == "WEBVTT" || strings.HasPrefix(first, "WEBVTT ") || first == "NOTE" || strings.HasPrefix(first, "NOTE ") || first == "REGION" || first == "STYLE" {
			return nil
		}
		if !strings.Contains(first, "-->") {
			group = group[1:]
		}
		if len(group) == 0 {
			return fmt.Errorf("cooldoc: 字幕缺少时间范围")
		}
		m := cueTime.FindStringSubmatch(group[0])
		if m == nil {
			return fmt.Errorf("cooldoc: 无效的字幕时间范围")
		}
		text := cueVoice.ReplaceAllString(strings.Join(group[1:], "\n"), "$1: ")
		text = html.UnescapeString(cueTags.ReplaceAllString(text, ""))
		if text != "" {
			layout.Add(doc, layout.Block{Type: layout.BlockText, Text: "[" + m[1] + " --> " + m[2] + "] " + text})
		}
		return nil
	}
	for line := range strings.SplitSeq(s+"\n\n", "\n") {
		if strings.TrimSpace(line) != "" {
			group = append(group, line)
			continue
		}
		if err := flush(); err != nil {
			return nil, err
		}
		group = nil
	}
	if len(doc.Blocks) == 0 {
		return nil, fmt.Errorf("cooldoc: 缺少字幕内容")
	}
	return doc, nil
}
