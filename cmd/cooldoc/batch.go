package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/aqcool/cool-doc-go"
)

func runBatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("batch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts cooldoc.BatchOptions
	documentSizeFlags(fs, &opts.ParseOptions)
	fs.IntVar(&opts.Workers, "j", 0, "并行任务数，0 为自动")
	fs.Int64Var(&opts.MaxInputBytes, "max-input-bytes", 0, "顶层输入字节上限，0 为 128 MiB")
	fs.Int64Var(&opts.MaxMemberBytes, "max-member-bytes", 0, "单个成员展开字节上限，0 为 128 MiB")
	fs.Int64Var(&opts.MaxArchiveBytes, "max-archive-bytes", 0, "每个压缩包累计展开字节上限，0 为 256 MiB")
	format := fs.String("format", "json", "json 或 md，每个结果占一行")
	out := fs.String("out", "", "输出到新文件，默认 stdout")
	flags, files := splitArgs(args, nil)
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(files) == 0 || (*format != "json" && *format != "md") || opts.Workers < 0 || opts.Workers > 32 {
		fmt.Fprintln(stderr, "用法: cooldoc batch <文件...> [-j 1..32] [--format json|md] [--out 新文件]")
		return 2
	}
	if opts.MaxInputBytes < 0 || opts.MaxMemberBytes < 0 || opts.MaxArchiveBytes < 0 || invalidSizes(opts.ParseOptions) {
		fmt.Fprintln(stderr, "批量解析的大小限制不能为负数")
		return 2
	}
	inputs := make([]cooldoc.BatchInput, len(files))
	for i, name := range files {
		inputs[i].Path = name
	}
	var dest *os.File
	if *out != "" {
		f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		dest, stdout = f, f
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	failed := false
	opts.Markdown = *format == "md"
	err := cooldoc.ParseBatch(context.Background(), inputs, opts, func(r cooldoc.BatchResult) error {
		record := struct {
			Source   string            `json:"source"`
			Document *cooldoc.Document `json:"document,omitempty"`
			Markdown *string           `json:"markdown,omitempty"`
			Error    string            `json:"error,omitempty"`
		}{Source: r.Source}
		switch {
		case r.Err != nil:
			failed = true
			record.Error = r.Err.Error()
		case opts.Markdown:
			record.Markdown = &r.Markdown
		default:
			record.Document = r.Document
		}
		return enc.Encode(record)
	})
	if dest != nil {
		if closeErr := dest.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if failed {
		return 1
	}
	return 0
}
