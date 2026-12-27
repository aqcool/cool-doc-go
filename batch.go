package cooldoc

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sync"

	"github.com/aqcool/cool-doc-go/internal/archive"
)

// BatchInput 用 Path 指定本地文件，或用 Name 和 Data 指定内存中的文件。
// Name 只用于识别格式和报告来源，永远不会作为路径打开。
type BatchInput struct {
	Path string
	Name string
	Data []byte
}

// BatchOptions 控制并行度、输出格式和归档展开限制。
type BatchOptions struct {
	// Workers 为零时使用至多四个工作协程。
	Workers      int
	ParseOptions ParseOptions
	// Markdown 为 true 时只返回渲染结果，完成后即可释放 Document。
	Markdown bool
	// 大小限制按字节计，零使用默认值，负值无效。各格式自身的限制仍生效。
	MaxInputBytes   int64 // 单个顶层输入（文件或内存），默认 128 MiB
	MaxMemberBytes  int64 // 单个归档成员展开后，默认 128 MiB
	MaxArchiveBytes int64 // 每个顶层归档及其嵌套归档共享的展开额度，默认 256 MiB
}

// BatchResult 是单个输入文件或归档成员的转换结果。
type BatchResult struct {
	Source   string
	Document *Document
	Markdown string
	Err      error
}

// ParseBatch 按输入和归档成员顺序串行调用 yield。单个文件的错误由
// BatchResult.Err 报告。上下文取消或 yield 返回错误将停止整个批次。
func ParseBatch(ctx context.Context, inputs []BatchInput, opts BatchOptions, yield func(BatchResult) error) error {
	n := opts.Workers
	if n == 0 {
		n = min(4, runtime.GOMAXPROCS(0))
	}
	if n < 1 || n > 32 || yield == nil {
		return fmt.Errorf("cooldoc: 需要结果回调，Workers 必须为 0 到 32")
	}
	if opts.MaxInputBytes < 0 || opts.MaxMemberBytes < 0 || opts.MaxArchiveBytes < 0 {
		return fmt.Errorf("cooldoc: 批量解析的大小限制不能为负数")
	}
	if err := opts.ParseOptions.validateSizes(); err != nil {
		return err
	}
	maxInput := cmp.Or(opts.MaxInputBytes, 128<<20)
	maxMember := cmp.Or(opts.MaxMemberBytes, 128<<20)
	maxArchive := cmp.Or(opts.MaxArchiveBytes, 256<<20)
	ctx, cancel := context.WithCancel(ctx)
	type task struct {
		entry  archive.Entry
		result chan BatchResult
	}
	jobs := make(chan task)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		close(jobs)
		wg.Wait()
	}()
	for range n {
		wg.Go(func() {
			for job := range jobs {
				if ctx.Err() != nil {
					return
				}
				job.result <- opts.convert(job.entry)
			}
		})
	}
	// 一个有界窗口同时限制在途文件和等待前序任务完成的结果。
	pending := make(chan chan BatchResult, n)
	var stopped error
	next := func() {
		out := <-pending
		select {
		case r := <-out:
			if ctx.Err() == nil {
				stopped = yield(r)
				if stopped != nil {
					cancel()
				}
			}
		case <-ctx.Done():
		}
	}
	submit := func(e archive.Entry) {
		if len(pending) == n {
			next()
		}
		if ctx.Err() != nil {
			return
		}
		out := make(chan BatchResult, 1)
		select {
		case jobs <- task{entry: e, result: out}:
			pending <- out
		case <-ctx.Done():
		}
	}
	for _, input := range inputs {
		if ctx.Err() != nil {
			break
		}
		name, data, err := input.read(maxInput)
		if err != nil {
			submit(archive.Entry{Source: name, Err: err})
			continue
		}
		archive.Walk(ctx, name, data, maxMember, maxArchive, submit)
	}
	for len(pending) > 0 && ctx.Err() == nil {
		next()
	}
	if stopped != nil {
		return stopped
	}
	return ctx.Err()
}

func (opts BatchOptions) convert(entry archive.Entry) BatchResult {
	result := BatchResult{Source: entry.Source, Err: entry.Err}
	if result.Err != nil {
		return result
	}
	result.Document, result.Err = ParseByExtWithOptions(entry.Name, entry.Data, opts.ParseOptions)
	if result.Err == nil && opts.Markdown {
		result.Markdown = result.Document.ToMarkdown()
		result.Document = nil
	}
	return result
}

func (in BatchInput) read(limit int64) (string, []byte, error) {
	if in.Path == "" {
		if in.Name == "" {
			return "", nil, fmt.Errorf("cooldoc: 缺少文件名")
		}
		if int64(len(in.Data)) > limit {
			return in.Name, nil, fmt.Errorf("cooldoc: 输入超过 %d 字节", limit)
		}
		return in.Name, in.Data, nil
	}
	if in.Name != "" || in.Data != nil {
		return in.Path, nil, fmt.Errorf("cooldoc: Path 与 Name/Data 不能同时指定")
	}
	f, err := os.Open(in.Path)
	if err != nil {
		return in.Path, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return in.Path, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return in.Path, nil, fmt.Errorf("cooldoc: 需要不超过 %d 字节的普通文件", limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, min(limit, math.MaxInt64-1)+1))
	if int64(len(data)) > limit {
		return in.Path, nil, fmt.Errorf("cooldoc: 输入超过 %d 字节", limit)
	}
	return in.Path, data, err
}
