package email

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"

	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"

	"github.com/aqcool/cool-doc-go/internal/layout"
	"github.com/aqcool/cool-doc-go/internal/markup"
)

// emlMaxDepth MIME 嵌套深度上限（multipart/message 递归层数），防御构造
// 恶意的深嵌套邮件；超过深度的部分跳过。
const emlMaxDepth = 16

// ParseEML 解析 EML 邮件（RFC 5322 头 + MIME 正文）为 Document。
// 产出结构：Subject 标题项 → From/To/Date 引用头键值文本项 → 各 part 正文
// （按 MIME 顺序并入 body）；顶层头解析失败返回 error，正文 part 解析失败
// 时跳过该 part（不视为错误）。
func ParseEML(data []byte) (*layout.Document, error) { return parseEML(data, 0) }

// parseEML ParseEML 的递归入口：depth 用于嵌套深度防护（message/rfc822
// 附件递归时 +1）。
func parseEML(data []byte, depth int) (*layout.Document, error) {
	if depth > emlMaxDepth {
		return nil, fmt.Errorf("cooldoc: eml 嵌套深度超过 %d 层", emlMaxDepth)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 解析 eml 头失败: %w", err)
	}
	doc := layout.NewDocument()
	w := &emlWalker{doc: doc}
	w.parseHeaders(msg.Header)
	// 正文各 part 失败在 parsePart 内部消化：整体不因单个 part 失败而报错
	_ = w.parsePart(msg.Body, msg.Header, depth)
	return doc, nil
}

// emlWalker EML 解析状态：目标文档。
type emlWalker struct {
	doc *layout.Document
}

func (w *emlWalker) parseHeaders(h mail.Header) {
	if subject := emlDecodeHeader(h.Get("Subject")); subject != "" {
		layout.Add(w.doc, layout.Block{Type: layout.BlockTitle, Text: subject})
	}
	// 引用头以键值文本项产出，保留邮件可追溯性（谁发的/发给谁/何时）
	for _, kv := range []struct{ key, val string }{
		{"From", emlDecodeHeader(h.Get("From"))},
		{"To", emlDecodeHeader(h.Get("To"))},
		{"Date", emlDecodeHeader(h.Get("Date"))},
	} {
		if kv.val != "" {
			layout.Add(w.doc, layout.Block{Type: layout.BlockText, Text: kv.key + ": " + kv.val})
		}
	}
}

// parsePart 处理单个 MIME part 的正文（header 携带该 part 的
// Content-Type/Content-Transfer-Encoding）：multipart 逐子 part 递归，
// message/rfc822 递归 parseEML，text/html / text/plain 复用对应解析器，
// 其余类型（二进制附件等）跳过。
// 参数 body 为该 part 的原始内容流（未解码），depth 为当前 MIME 深度。
func (w *emlWalker) parsePart(body io.Reader, header mail.Header, depth int) error {
	if depth > emlMaxDepth {
		return fmt.Errorf("cooldoc: eml MIME 嵌套超过 %d 层", emlMaxDepth)
	}
	mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(header.Get("Content-Type")))
	if err != nil {
		// Content-Type 缺失或畸形：按 text/plain 兜底（RFC 5322 默认语义）
		mediaType, params = "text/plain", nil
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return fmt.Errorf("cooldoc: eml multipart 缺少 boundary")
		}
		return w.walkMultipart(body, mediaType, boundary, depth)
	}
	// 附件负载不作为正文解析，只保留解码后的文件名和 MIME，避免 text/plain
	// 附件污染正文，同时保持邮件内容可追溯。
	if filename := emlAttachmentFilename(header, params); filename != "" {
		layout.Add(w.doc, layout.Block{Type: layout.BlockText, Text: filename + " (" + mediaType + ")"})
		return nil
	}
	// 叶子 part：先按 CTE 解码，再按类型分派
	decoded := emlDecodeTransfer(body, header.Get("Content-Transfer-Encoding"))
	switch {
	case mediaType == "message/rfc822":
		subData, readErr := io.ReadAll(decoded)
		if readErr != nil {
			return readErr
		}
		sub, subErr := parseEML(subData, depth+1)
		if subErr != nil {
			return subErr
		}
		layout.AppendSection(w.doc, sub)
		return nil
	case mediaType == "text/html":
		subData, readErr := emlReadText(decoded, params["charset"])
		if readErr != nil {
			return readErr
		}
		sub, subErr := markup.ParseHTML(subData)
		if subErr != nil {
			return subErr
		}
		layout.AppendSection(w.doc, sub)
		return nil
	case mediaType == "text/plain":
		subData, readErr := emlReadText(decoded, params["charset"])
		if readErr != nil {
			return readErr
		}
		if text := markup.PlainText(subData); text != "" {
			layout.Add(w.doc, layout.Block{Type: layout.BlockText, Text: text})
		}
		return nil
	default:
		// 其余类型（二进制附件等）跳过：知识库场景仅消费文本正文
		return nil
	}
}

// emlAttachmentFilename 按 Content-Disposition filename、Content-Type name
// 的顺序提取附件名，并解码 RFC 2047 编码字。
func emlAttachmentFilename(header mail.Header, contentTypeParams map[string]string) string {
	disposition, params, _ := mime.ParseMediaType(strings.TrimSpace(header.Get("Content-Disposition")))
	filename := strings.TrimSpace(params["filename"])
	if filename == "" && strings.EqualFold(disposition, "attachment") {
		filename = strings.TrimSpace(contentTypeParams["name"])
	}
	if filename == "" && !strings.EqualFold(disposition, "attachment") {
		return ""
	}
	if filename == "" {
		return "attachment"
	}
	return emlDecodeHeader(filename)
}

// emlReadText 读取 MIME 文本并按 charset 转为 UTF-8；未知字符集回退原始
// 字节，由下游文本清洗保证解析不中断。
func emlReadText(reader io.Reader, charset string) ([]byte, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	charset = strings.TrimSpace(charset)
	if charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii") {
		return data, nil
	}
	encoding, err := htmlindex.Get(charset)
	if err != nil || encoding == nil {
		return data, nil
	}
	decoded, _, err := transform.Bytes(encoding.NewDecoder(), data)
	if err != nil {
		return data, nil
	}
	return decoded, nil
}

// walkMultipart 逐个解析 multipart 的子 part 并递归 parsePart；
// 单个子 part 解码/解析失败仅跳过该 part，继续处理后续 part。
// multipart/alternative 单独处理（各 part 为同一内容的不同表示，只取一份）。
func (w *emlWalker) walkMultipart(body io.Reader, mediaType, boundary string, depth int) error {
	if strings.EqualFold(mediaType, "multipart/alternative") {
		return w.walkAlternative(body, boundary, depth)
	}
	mr := multipart.NewReader(body, boundary)
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// 单个子 part 失败不阻断：跳过继续
		_ = w.parsePart(part, mail.Header(part.Header), depth+1)
	}
}

// walkAlternative 处理 multipart/alternative：各 part 是同一正文的不同保真度
// 表示（按惯例保真度递增排列），只解析"最佳"一份（multipart/related >
// text/html > text/plain），避免同一正文重复并入文档。
func (w *emlWalker) walkAlternative(body io.Reader, boundary string, depth int) error {
	mr := multipart.NewReader(body, boundary)
	var bestHeader mail.Header
	var bestBody []byte
	bestScore := -1
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(part)
		if readErr != nil {
			continue // 单个表示读取失败：尝试下一个
		}
		score := 1 // 未知类型按 text/plain 同级兜底
		ct, _, ctErr := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if ctErr == nil {
			switch {
			case strings.HasPrefix(ct, "multipart/"):
				score = 3 // multipart/related（HTML 正文 + 内嵌资源）保真度最高
			case ct == "text/html":
				score = 2
			}
		}
		if score >= bestScore {
			bestScore, bestHeader, bestBody = score, mail.Header(part.Header), data
		}
	}
	if bestScore < 0 {
		return nil
	}
	return w.parsePart(bytes.NewReader(bestBody), bestHeader, depth+1)
}

// emlDecodeTransfer 按 Content-Transfer-Encoding 包一层解码读取器：
// base64 / quoted-printable 显式解码，7bit/8bit/binary/未知保持原样。
func emlDecodeTransfer(r io.Reader, encoding string) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	default:
		return r
	}
}

// emlDecodeHeader 解码 RFC 2047 编码头（=?charset?B/Q?...?= 形态）；
// 无编码头或解码失败时返回原值。
func emlDecodeHeader(s string) string {
	if !strings.Contains(s, "=?") {
		return s
	}
	dec := &mime.WordDecoder{CharsetReader: emlCharsetReader}
	if out, err := dec.DecodeHeader(s); err == nil {
		return out
	}
	return s
}

// emlCharsetReader 使用 x/text HTML 字符集索引支持常见邮件头编码。
func emlCharsetReader(charset string, input io.Reader) (io.Reader, error) {
	charset = strings.TrimSpace(charset)
	if charset == "" || strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii") {
		return input, nil
	}
	encoding, err := htmlindex.Get(charset)
	if err != nil || encoding == nil {
		return nil, fmt.Errorf("cooldoc: 不支持的邮件字符集 %s", charset)
	}
	return transform.NewReader(input, encoding.NewDecoder()), nil
}
