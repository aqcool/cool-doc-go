// 本文件把电子书与帮助文件转换为统一的 Document。
package cooldoc

import (
	"archive/zip"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/aqcool/cool-doc-go/internal/chm"
	"github.com/raitucarp/epub"
	"golang.org/x/net/html/charset"
)

// ParseEPUB 按 EPUB spine 顺序提取 XHTML 章节及其标题和正文。
func ParseEPUB(data []byte) (*Document, error) { return parseDefault("epub", data) }

func (options ParseOptions) parseEPUB(data []byte) (*Document, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("cooldoc: EPUB 文件为空")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("cooldoc: EPUB ZIP 容器无效: %w", err)
	}
	left := uint64(cmp.Or(options.MaxDecodedBytes, 64<<20))
	for _, file := range archive.File {
		if file.UncompressedSize64 > left || options.MaxPartBytes > 0 && file.UncompressedSize64 > uint64(options.MaxPartBytes) {
			return nil, fmt.Errorf("cooldoc: EPUB 解压内容超限: %s", file.Name)
		}
		left -= file.UncompressedSize64
	}
	reader, err := epub.NewReader(data)
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 解析 EPUB 失败: %w", err)
	}
	doc := NewDocument()
	for _, item := range reader.Spine() {
		if !strings.Contains(item.MIMEType, "html") || len(item.Content) == 0 {
			continue
		}
		section, parseErr := ParseHTML(item.Content)
		if parseErr != nil {
			return nil, fmt.Errorf("cooldoc: 解析 EPUB 章节 %s 失败: %w", item.Href, parseErr)
		}
		doc.appendSection(section)
	}
	return doc, nil
}

// ParseCHM 按帮助文件主题目录提取 HTML 正文；缺少目录时按归档顺序读取主题页。
func ParseCHM(data []byte) (*Document, error) { return parseDefault("chm", data) }

func (options ParseOptions) parseCHM(data []byte) (*Document, error) {
	archive, err := chm.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("cooldoc: 解析 CHM 失败: %w", err)
	}
	maxPart := cmp.Or(options.MaxPartBytes, 64<<20)
	left := cmp.Or(options.MaxDecodedBytes, 64<<20)
	paths := archive.Paths()
	ordered := make([]string, 0, len(paths))
	for _, name := range paths {
		if strings.HasSuffix(strings.ToLower(name), ".hhc") {
			contents, readErr := archive.ReadFile(name, min(maxPart, left))
			if errors.Is(readErr, chm.ErrPartLimit) && (options.MaxPartBytes > 0 || options.MaxDecodedBytes > 0) {
				return nil, readErr
			}
			if readErr == nil {
				// 默认额度只统计主题页，显式设置的额度也覆盖目录。
				if options.MaxDecodedBytes > 0 {
					left -= int64(len(contents))
				}
				ordered = append(ordered, chmTOCPaths(contents)...)
			}
		}
	}
	seen := make(map[string]bool)
	for _, name := range paths {
		if isCHMHTML(name) {
			ordered = append(ordered, name)
		}
	}
	doc := NewDocument()
	for _, name := range ordered {
		name = strings.TrimPrefix(path.Clean("/"+name), "/")
		if seen[strings.ToLower(name)] || !isCHMHTML(name) {
			continue
		}
		seen[strings.ToLower(name)] = true
		if len(seen) > 4096 {
			return nil, fmt.Errorf("cooldoc: CHM 主题页超过 4096 页")
		}
		contents, readErr := archive.ReadFile(name, min(maxPart, left))
		if errors.Is(readErr, chm.ErrPartLimit) {
			return nil, readErr
		}
		if readErr != nil {
			continue
		}
		left -= int64(len(contents))
		decoded, decodeErr := charset.NewReader(bytes.NewReader(contents), "text/html")
		if decodeErr != nil {
			continue
		}
		buf := new(bytes.Buffer)
		if _, decodeErr = buf.ReadFrom(decoded); decodeErr != nil {
			continue
		}
		section, parseErr := ParseHTML(buf.Bytes())
		if parseErr != nil {
			continue
		}
		// 帮助文件的 HTML 源码常在代码行末保留空格。
		for i, block := range section.Blocks {
			if strings.Contains(block.Text, "\n") {
				lines := strings.Split(block.Text, "\n")
				for j, line := range lines {
					lines[j] = strings.TrimRight(line, " \t")
				}
				section.Blocks[i].Text = strings.Join(lines, "\n")
			}
		}
		doc.appendSection(section)
	}
	return doc, nil
}

// isCHMHTML 判断条目是否为可检索的主题 HTML 页面。
func isCHMHTML(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".htm", ".html", ".xhtml", ".shtml":
		return true
	}
	return false
}

// chmTOCPaths 按 HHC 中 Local 参数的出现顺序读取主题路径。
func chmTOCPaths(data []byte) []string {
	// CHM 的 HHC 是宽松 HTML，提取 Local 参数无需依赖导航节点的嵌套形状。
	root, err := charset.NewReader(bytes.NewReader(data), "text/html")
	if err != nil {
		return nil
	}
	buf := new(bytes.Buffer)
	if _, err = buf.ReadFrom(root); err != nil {
		return nil
	}
	lower := strings.ToLower(buf.String())
	var result []string
	for pos := 0; pos < len(lower); {
		start := strings.Index(lower[pos:], "<param")
		if start < 0 {
			break
		}
		start += pos
		end := strings.IndexByte(lower[start:], '>')
		if end < 0 {
			break
		}
		end += start
		tag := buf.String()[start:end]
		if strings.Contains(strings.ToLower(tag), "local") {
			for _, quote := range []byte{'"', '\''} {
				key := "value=" + string(quote)
				if at := strings.Index(strings.ToLower(tag), key); at >= 0 {
					value := tag[at+len(key):]
					if stop := strings.IndexByte(value, quote); stop >= 0 {
						result = append(result, strings.SplitN(value[:stop], "#", 2)[0])
					}
					break
				}
			}
		}
		pos = end + 1
	}
	return result
}
