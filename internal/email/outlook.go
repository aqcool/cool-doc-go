package email

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	htmlcharset "golang.org/x/net/html/charset"

	"github.com/aqcool/cool-doc-go/internal/email/rtfcp"
	"github.com/aqcool/cool-doc-go/internal/email/tnef"
	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/markup"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/cfb"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/charset"
	"github.com/aqcool/cool-doc-go/internal/office"
)

// MSG 和 TNEF 使用相同的 MAPI 属性标记，高 16 位为 ID，低 16 位为类型。
type mailProps map[uint32][]byte

func (p mailProps) codepage() int {
	for _, tag := range []uint32{0x3ffd0003, 0x3fde0003} {
		if b := p[tag]; len(b) >= 4 {
			cp := int(binary.LittleEndian.Uint32(b))
			if _, ok := charset.CodePage(cp); ok {
				return cp
			}
		}
	}
	return 1252
}

func (p mailProps) text(id uint32) string {
	b, cp := p[id<<16|0x1f], 1200
	if len(b) == 0 {
		b, cp = p[id<<16|0x1e], p.codepage()
	}
	if len(b) == 0 {
		return ""
	}
	s, _ := charset.DecodeCodePage(cp, b)
	return strings.TrimSpace(markup.SanitizeText(strings.TrimRight(s, "\x00")))
}

func (p mailProps) address(name, addr uint32) string {
	n, a := p.text(name), p.text(addr)
	if n == "" || n == a {
		return a
	}
	if a == "" {
		return n
	}
	return n + " <" + a + ">"
}

func (p mailProps) document(names, recipients, copies []string) (*layout.Document, error) {
	d := layout.NewDocument()
	if s := p.text(0x37); s != "" {
		layout.Add(d, layout.Block{Type: layout.BlockTitle, Text: s})
	}
	add := func(label, value string) {
		if value != "" {
			layout.Add(d, layout.Block{Type: layout.BlockText, Text: label + ": " + value})
		}
	}
	add("From", p.address(0x0c1a, 0x0c1f))
	to := p.text(0x0e04)
	if to == "" {
		to = strings.Join(recipients, ", ")
	}
	add("To", to)
	cc := p.text(0x0e03)
	if cc == "" {
		cc = strings.Join(copies, ", ")
	}
	add("Cc", cc)
	for _, key := range []uint32{0x00390040, 0x0e060040} {
		if b := p[key]; len(b) == 8 {
			ticks := binary.LittleEndian.Uint64(b)
			if ticks > 0 {
				add("Date", time.Unix(int64(ticks/10000000)-11644473600, 0).UTC().Format(time.RFC3339))
				break
			}
		}
	}
	html := p[0x10130102]
	if len(html) > 0 {
		if enc, _, certain := htmlcharset.DetermineEncoding(html, ""); certain || bytes.Contains(bytes.ToLower(html[:min(len(html), 1024)]), []byte("charset=")) {
			decoded, err := enc.NewDecoder().Bytes(html)
			if err != nil {
				return nil, err
			}
			html = decoded
		} else if !utf8.Valid(html) {
			decoded, _ := charset.DecodeCodePage(p.codepage(), html)
			html = []byte(decoded)
		}
	}
	if len(html) == 0 {
		html = []byte(p.text(0x1013))
	}
	var body *layout.Document
	var err error
	if len(html) != 0 {
		body, err = markup.ParseHTML(bytes.TrimRight(html, "\x00"))
	}
	if body == nil || len(body.Blocks) == 0 {
		if s := p.text(0x1000); s != "" {
			body, err = markup.ParseText([]byte(s))
		} else if r := p[0x10090102]; len(r) > 0 {
			raw, short, e := rtfcp.Decompress(r, 32<<20)
			if e != nil {
				return nil, e
			}
			if short.Any() {
				return nil, fmt.Errorf("cooldoc: Outlook RTF 数据截断")
			}
			body, err = (office.Options{}).ParseMSBin(bytes.TrimRight(raw, "\x00"), "rtf")
		}
	}
	if err != nil {
		return nil, err
	}
	if body != nil {
		layout.AppendSection(d, body)
	}
	for _, name := range names {
		add("Attachment", name)
	}
	if len(d.Blocks) == 0 {
		return nil, fmt.Errorf("cooldoc: 未发现可读取的邮件内容")
	}
	return d, nil
}

func ParseMSG(data []byte, maxDecodedBytes, maxPartBytes int64) (*layout.Document, error) {
	cf, err := cfb.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if cf.Damaged != "" || !cf.Has("__properties_version1.0") {
		return nil, fmt.Errorf("cooldoc: 无效的 MSG 文件")
	}
	left := cmp.Or(maxDecodedBytes, 64<<20)
	read := func(dir ...string) (mailProps, error) {
		p := mailProps{}
		for _, name := range cf.List(dir...) {
			var tag uint32
			if name != "__properties_version1.0" {
				suffix, ok := strings.CutPrefix(name, "__substg1.0_")
				if !ok || len(suffix) != 8 {
					continue
				}
				num, e := strconv.ParseUint(suffix, 16, 32)
				if e != nil {
					continue
				}
				tag = uint32(num)
				switch tag >> 16 {
				case 0x37, 0x0c1a, 0x0c1f, 0x0e04, 0x0e03, 0x3001, 0x3003, 0x3704, 0x3707:
				case 0x1000, 0x1009, 0x1013:
					if len(dir) > 0 {
						continue
					}
				default:
					continue
				}
			}
			s, e := cf.Open(append(dir, name)...)
			if e != nil {
				return nil, e
			}
			if s.Size() > left || maxPartBytes > 0 && s.Size() > maxPartBytes {
				return nil, fmt.Errorf("cooldoc: MSG 属性超限")
			}
			left -= s.Size()
			b, e := io.ReadAll(io.NewSectionReader(s, 0, s.Size()))
			if e != nil || int64(len(b)) != s.Size() {
				return nil, fmt.Errorf("cooldoc: MSG 属性 %s 截断", name)
			}
			if tag != 0 {
				p[tag] = b
				continue
			}
			head := 32
			if len(dir) > 0 {
				head = 8
			}
			if len(b) < head || (len(b)-head)%16 != 0 {
				return nil, fmt.Errorf("cooldoc: 无效的 MSG 属性表")
			}
			for i := head; i < len(b); i += 16 {
				k := binary.LittleEndian.Uint32(b[i:])
				switch k {
				case 0x0c150003, 0x3ffd0003, 0x3fde0003, 0x00390040, 0x0e060040:
					p[k] = b[i+8 : i+16]
				}
			}
		}
		return p, nil
	}
	p, err := read()
	if err != nil {
		return nil, err
	}
	var names, to, cc []string
	dirs := cf.Names()
	slices.Sort(dirs)
	for _, dir := range dirs {
		attach := strings.HasPrefix(dir, "__attach_version1.0_#")
		if !attach && !strings.HasPrefix(dir, "__recip_version1.0_#") {
			continue
		}
		sub, e := read(dir)
		if e != nil {
			return nil, e
		}
		if sub[0x3ffd0003] == nil {
			sub[0x3ffd0003] = p[0x3ffd0003]
			sub[0x3fde0003] = p[0x3fde0003]
		}
		if attach {
			if name := sub.fileName(); name != "" {
				names = append(names, name)
			}
		} else if addr := sub.address(0x3001, 0x3003); addr != "" {
			kind := uint32(1)
			if b := sub[0x0c150003]; len(b) >= 4 {
				kind = binary.LittleEndian.Uint32(b)
			}
			switch kind {
			case 1:
				to = append(to, addr)
			case 2:
				cc = append(cc, addr)
			}
		}
	}
	return p.document(names, to, cc)
}

func (p mailProps) fileName() string {
	if n := p.text(0x3707); n != "" {
		return n
	}
	return p.text(0x3704)
}

func ParseTNEF(data []byte) (*layout.Document, error) {
	m, err := tnef.Parse(data)
	if err != nil {
		return nil, err
	}
	if m.Damaged || m.More {
		return nil, fmt.Errorf("cooldoc: TNEF 内容损坏或超限")
	}
	props := func(items []tnef.Prop) mailProps {
		p := mailProps{0x3ffd0003: binary.LittleEndian.AppendUint32(nil, m.Codepage)}
		for _, item := range items {
			p[uint32(item.ID)<<16|uint32(item.Type)] = item.Value
		}
		return p
	}
	p := props(m.Props)
	if p[0x0037001e] == nil {
		p[0x0037001e] = m.Subject
	}
	if p[0x1000001e] == nil {
		p[0x1000001e] = m.Body
	}
	var names []string
	for _, a := range m.Attachments {
		n := props(a.Props).fileName()
		if n == "" {
			n, _ = charset.DecodeCodePage(p.codepage(), []byte(a.Title))
		}
		if n != "" {
			names = append(names, n)
		}
	}
	return p.document(names, nil, nil)
}
