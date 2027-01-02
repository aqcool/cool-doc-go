package email

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/quotedprintable"
	"regexp"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/email/vobj"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/markup"
)

var mboxFrom = regexp.MustCompile(`(?m)^From \S+[ \t]+(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun)[ \t]+[A-Za-z]{3}[ \t]+[0-9]{1,2}[ \t]+[0-9]{1,2}:[0-9]{2}(:[0-9]{2})?[^\r\n]*\r?\n`)
var mboxQuoted = regexp.MustCompile(`(?m)^>(>*From )`)

func ParseMBOX(data []byte) (*layout.Document, error) {
	lines := mboxFrom.FindAllIndex(data, 10001)
	if len(lines) == 0 || len(lines) > 10000 || len(bytes.TrimSpace(data[:lines[0][0]])) > 0 {
		return nil, fmt.Errorf("cooldoc: 无效的 mbox 或邮件数超限")
	}
	d := layout.NewDocument()
	for i, l := range lines {
		end := len(data)
		if i+1 < len(lines) {
			end = lines[i+1][0]
		}
		msg, err := ParseEML(mboxQuoted.ReplaceAll(data[l[1]:end], []byte("$1")))
		if err != nil {
			return nil, fmt.Errorf("mbox 邮件 %d: %w", i+1, err)
		}
		if len(msg.Blocks) == 0 || msg.Blocks[0].Type != layout.BlockTitle {
			layout.Add(d, layout.Block{Type: layout.BlockHeading, Level: 1, Text: strings.TrimSpace(string(data[l[0]:l[1]]))})
		}
		layout.AppendSection(d, msg)
	}
	return d, nil
}

func ParseVObject(data []byte, root string) (*layout.Document, error) {
	p := vobj.NewParser(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	d := layout.NewDocument()
	var fields []string
	var title string
	var depth int
	for e, ok := p.Next(); ok; e, ok = p.Next() {
		switch e.Kind {
		case vobj.Begin:
			if e.Depth == 1 && e.Name != root {
				return nil, fmt.Errorf("cooldoc: 需要 %s", root)
			}
			if e.Depth == 1 && e.Name == "VCARD" || e.Depth == 2 && root == "VCALENDAR" && (e.Name == "VEVENT" || e.Name == "VTODO" || e.Name == "VJOURNAL") {
				depth = e.Depth
			}
		case vobj.End:
			if depth == 0 || e.Depth != depth {
				continue
			}
			if title == "" {
				title = e.Name
			}
			layout.Add(d, layout.Block{Type: layout.BlockHeading, Level: 1, Text: title})
			for _, s := range fields {
				layout.Add(d, layout.Block{Type: layout.BlockText, Text: s})
			}
			fields = nil
			title = ""
			depth = 0
		case vobj.Prop:
			if depth == 0 || e.Depth != depth {
				continue
			}
			a := e.Prop
			switch a.Name {
			case "SUMMARY", "FN", "DTSTART", "DTEND", "DUE", "RRULE", "LOCATION", "DESCRIPTION", "ORGANIZER", "ATTENDEE", "STATUS", "EMAIL", "TEL", "ORG", "TITLE", "NOTE", "ADR", "URL", "N", "BDAY":
			default:
				continue
			}
			raw := []byte(a.Value)
			switch a.Encoding() {
			case "QUOTED-PRINTABLE":
				b, err := emlReadText(quotedprintable.NewReader(bytes.NewReader(raw)), a.Param("CHARSET"))
				if err != nil {
					return nil, err
				}
				raw = b
			case "B":
				b, err := base64.StdEncoding.DecodeString(a.Value)
				if err != nil {
					return nil, err
				}
				raw = b
			}
			if a.Encoding() != "QUOTED-PRINTABLE" && a.Param("CHARSET") != "" {
				b, err := emlReadText(bytes.NewReader(raw), a.Param("CHARSET"))
				if err != nil {
					return nil, err
				}
				raw = b
			}
			s := markup.SanitizeText(vobj.Unescape(string(raw)))
			if s == "" {
				continue
			}
			if a.Name == "SUMMARY" || a.Name == "FN" {
				title = s
				continue
			}
			key := a.Name
			if tz := a.Param("TZID"); tz != "" {
				key += " (" + tz + ")"
			}
			if cn := a.Param("CN"); cn != "" {
				key += " (" + cn + ")"
			}
			fields = append(fields, key+": "+s)
		}
	}
	if p.Problems.MissingEnd != 0 || p.Problems.TooDeep != 0 || p.Problems.LongLines != 0 || len(d.Blocks) == 0 {
		return nil, fmt.Errorf("cooldoc: %s 不完整、超限或没有可读取的记录", root)
	}
	return d, nil
}
