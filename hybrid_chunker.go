package cooldoc

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultHybridMaxTokens 是 HybridChunks 未显式配置时的 token 上限。
	DefaultHybridMaxTokens = 512
	// 同一标题下的分块用空行分隔。
	hybridChunkDelimiter = "\n\n"
)

// HybridChunkOptions 控制 token 感知分块。
type HybridChunkOptions struct {
	// MaxTokens 是每个“标题上下文 + 正文”的 token 上限；非正数使用 512。
	MaxTokens int
	// CountTokens 返回文本的 token 数，应与下游 embedding 模型一致；nil 时按 rune 数估算。
	CountTokens func(text string) int
	// DisablePeerMerge 关闭同标题下相邻小块的贪心合并。
	DisablePeerMerge bool
	// DisableTableHeaderRepeat 关闭大表切分后的 Markdown 表头重复。
	DisableTableHeaderRepeat bool
}

// normalizedHybridChunkOptions 是已填充默认值的内部选项。
type normalizedHybridChunkOptions struct {
	runeCount         bool
	maxTokens         int              // maxTokens 是上下文化后的硬上限。
	countTokens       func(string) int // countTokens 是已具备异常值回退的计数函数。
	mergePeers        bool             // mergePeers 表示是否合并同标题相邻块。
	repeatTableHeader bool             // repeatTableHeader 表示是否重复表头。
}

// HybridChunks 先调用 HierarchicalChunks 生成文档语义块，再按用户
// tokenizer 切分超限块，最后尽量合并具有相同标题的相邻小块。
func HybridChunks(doc *Document, options HybridChunkOptions) []DocChunk {
	base := HierarchicalChunks(doc)
	if len(base) == 0 {
		return nil
	}
	normalized := normalizeHybridChunkOptions(options)
	refined := make([]DocChunk, 0, len(base))
	for _, chunk := range base {
		refined = append(refined, splitHybridChunk(chunk, normalized)...)
	}
	if !normalized.mergePeers {
		return refined
	}
	return mergeHybridPeerChunks(refined, normalized)
}

// ContextualizeDocChunk 把标题路径与正文组合为 embedding 模型应消费的文本。
func ContextualizeDocChunk(chunk DocChunk) string {
	parts := make([]string, 0, len(chunk.Meta.Headings)+1)
	for _, heading := range chunk.Meta.Headings {
		if heading = strings.TrimSpace(heading); heading != "" {
			parts = append(parts, heading)
		}
	}
	if chunk.Text != "" {
		parts = append(parts, chunk.Text)
	}
	return strings.Join(parts, "\n")
}

// normalizeHybridChunkOptions 填充默认预算和保守计数器。
func normalizeHybridChunkOptions(options HybridChunkOptions) normalizedHybridChunkOptions {
	maxTokens := options.MaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultHybridMaxTokens
	}
	counter := options.CountTokens
	if counter == nil {
		counter = utf8.RuneCountInString
	}
	safeCounter := func(text string) int {
		count := counter(text)
		if count < 0 {
			return 0
		}
		if count == 0 && text != "" {
			return utf8.RuneCountInString(text)
		}
		return count
	}
	return normalizedHybridChunkOptions{
		maxTokens: maxTokens, countTokens: safeCounter, runeCount: options.CountTokens == nil,
		mergePeers: !options.DisablePeerMerge, repeatTableHeader: !options.DisableTableHeaderRepeat,
	}
}

// splitHybridChunk 保留完整元数据地切分一个超限层级块。
func splitHybridChunk(chunk DocChunk, options normalizedHybridChunkOptions) []DocChunk {
	chunk = cloneHybridDocChunk(chunk)
	if options.countTokens(ContextualizeDocChunk(chunk)) <= options.maxTokens {
		return []DocChunk{chunk}
	}
	// 标题占满预算时优先保留正文。
	emptyBody := chunk
	emptyBody.Text = ""
	if options.countTokens(ContextualizeDocChunk(emptyBody)) >= options.maxTokens {
		chunk.Meta.Headings = nil
	}
	if options.repeatTableHeader && hybridChunkContainsTable(chunk) {
		if segments := splitHybridTableText(chunk, options); len(segments) > 1 {
			return segments
		}
	}
	texts := splitHybridText(chunk.Text, options.bodyRunes(chunk, ""), func(candidate string) bool {
		probe := chunk
		probe.Text = candidate
		return options.countTokens(ContextualizeDocChunk(probe)) <= options.maxTokens
	})
	return hybridChunksWithTexts(chunk, texts)
}

// splitHybridTableText 按 Markdown 行切分单表块，每段重复表头，表前说明只保留在首段。
func splitHybridTableText(chunk DocChunk, options normalizedHybridChunkOptions) []DocChunk {
	lines := strings.Split(chunk.Text, "\n")
	separator := -1
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if index > 0 && strings.HasPrefix(trimmed, "|") && strings.Contains(trimmed, "---") {
			separator = index
			break
		}
	}
	if separator <= 0 || !strings.HasPrefix(strings.TrimSpace(lines[separator-1]), "|") || separator+1 >= len(lines) {
		return nil
	}
	headerStart := separator - 1
	preamble := strings.TrimSpace(strings.Join(lines[:headerStart], "\n"))
	header := strings.Join(lines[headerStart:separator+1], "\n")
	bodyLines := lines[separator+1:]
	makeText := func(first bool, body []string) string {
		prefix := header
		if first && preamble != "" {
			prefix = preamble + "\n\n" + header
		}
		if len(body) == 0 {
			return prefix
		}
		return prefix + "\n" + strings.Join(body, "\n")
	}
	fits := func(text string) bool {
		probe := chunk
		probe.Text = text
		return options.countTokens(ContextualizeDocChunk(probe)) <= options.maxTokens
	}
	if !fits(makeText(false, nil)) || (preamble != "" && !fits(makeText(true, nil))) {
		return nil
	}
	var texts []string
	current := make([]string, 0)
	first := true
	for _, line := range bodyLines {
		candidate := append(current, line)
		if fits(makeText(first, candidate)) {
			current = candidate
			continue
		}
		if len(current) > 0 {
			texts = append(texts, makeText(first, current))
			first = false
			current = nil
		}
		if fits(makeText(first, []string{line})) {
			current = []string{line}
			continue
		}
		// 单行也超限时在行内做硬切；表头仍重复，文本不丢失。
		prefix := makeText(first, nil) + "\n"
		lineParts := splitHybridText(line, options.bodyRunes(chunk, prefix), func(part string) bool { return fits(prefix + part) })
		for _, part := range lineParts {
			texts = append(texts, makeText(first, []string{part}))
			first = false
		}
	}
	if len(current) > 0 {
		texts = append(texts, makeText(first, current))
	}
	return hybridChunksWithTexts(chunk, texts)
}

// 默认计数器可直接扣除标题、表头和换行。自定义计数器仍需按完整文本判断。
func (o normalizedHybridChunkOptions) bodyRunes(chunk DocChunk, prefix string) int {
	if !o.runeCount {
		return 0
	}
	chunk.Text = ""
	budget := o.maxTokens - utf8.RuneCountInString(prefix)
	if headings := ContextualizeDocChunk(chunk); headings != "" {
		budget -= utf8.RuneCountInString(headings) + 1
	}
	return max(1, budget)
}

// 优先在句末和换行处分段。超长句切分后的尾段可与下一句合并。
func splitHybridText(text string, limit int, fits func(string) bool) []string {
	if text == "" {
		return nil
	}
	if fits(text) {
		return []string{text}
	}
	if !utf8.ValidString(text) {
		text = string([]rune(text))
	}
	var parts []string
	start, sentence := 0, 0
	for i, r := range text {
		end := i + utf8.RuneLen(r)
		if end != len(text) && !strings.ContainsRune("\n。！？；.!?;", r) {
			continue
		}
		if fits(text[start:end]) {
			sentence = end
			continue
		}
		if start < sentence {
			parts = append(parts, text[start:sentence])
		}
		start = sentence
		unit := text[start:end]
		if !fits(unit) {
			pieces := splitHybridUnit(unit, limit, fits)
			parts = append(parts, pieces[:len(pieces)-1]...)
			start = end - len(pieces[len(pieces)-1])
		}
		sentence = end
	}
	if start < len(text) {
		parts = append(parts, text[start:])
	}
	return parts
}

func splitHybridUnit(text string, limit int, fits func(string) bool) []string {
	if limit > 0 {
		return splitContentChunkText(text, limit)
	}

	// 自定义计数器只为超长句建一次索引，二分时直接取原字符串切片。
	offsets := make([]int, 0, utf8.RuneCountInString(text)+1)
	for i := range text {
		offsets = append(offsets, i)
	}
	offsets = append(offsets, len(text))
	var parts []string
	for len(offsets) > 1 && !fits(text[offsets[0]:]) {
		lo, hi := 1, len(offsets)-1
		for lo <= hi {
			mid := (lo + hi) / 2
			if fits(text[offsets[0]:offsets[mid]]) {
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		n := max(1, hi)
		parts = append(parts, text[offsets[0]:offsets[n]])
		offsets = offsets[n:]
	}
	return append(parts, text[offsets[0]:])
}

func hybridChunksWithTexts(base DocChunk, texts []string) []DocChunk {
	chunks := make([]DocChunk, 0, len(texts))
	for _, text := range texts {
		if text == "" {
			continue
		}
		chunk := cloneHybridDocChunk(base)
		chunk.Text = text
		chunks = append(chunks, chunk)
	}
	return chunks
}

// mergeHybridPeerChunks 贪心合并标题上下文一致且组合后不超限的相邻块。
func mergeHybridPeerChunks(chunks []DocChunk, options normalizedHybridChunkOptions) []DocChunk {
	if len(chunks) < 2 {
		return chunks
	}
	result := make([]DocChunk, 0, len(chunks))
	current := cloneHybridDocChunk(chunks[0])
	for _, next := range chunks[1:] {
		if !slices.Equal(current.Meta.Headings, next.Meta.Headings) {
			result = append(result, current)
			current = cloneHybridDocChunk(next)
			continue
		}
		candidate := mergeHybridChunks(current, next)
		if options.countTokens(ContextualizeDocChunk(candidate)) > options.maxTokens {
			result = append(result, current)
			current = cloneHybridDocChunk(next)
			continue
		}
		current = candidate
	}
	return append(result, current)
}

// mergeHybridChunks 合并两个 peer 的文本、引用和页面来源。
func mergeHybridChunks(left, right DocChunk) DocChunk {
	merged := cloneHybridDocChunk(left)
	merged.Text = left.Text + hybridChunkDelimiter + right.Text
	merged.Meta.BlockIDs = append(merged.Meta.BlockIDs, right.Meta.BlockIDs...)
	merged.Meta.Regions = append(merged.Meta.Regions, cloneRegions(right.Meta.Regions)...)
	return merged
}

func hybridChunkContainsTable(chunk DocChunk) bool {
	return strings.Contains(chunk.Text, "\n| --- |")
}

// cloneHybridDocChunk 深拷贝 Hybrid 流程会追加的切片和来源对象。
func cloneHybridDocChunk(chunk DocChunk) DocChunk {
	chunk.Meta.BlockIDs = append([]string(nil), chunk.Meta.BlockIDs...)
	chunk.Meta.Headings = append([]string(nil), chunk.Meta.Headings...)
	chunk.Meta.Regions = cloneRegions(chunk.Meta.Regions)
	return chunk
}
