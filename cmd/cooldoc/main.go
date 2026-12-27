// cooldoc CLI：把文档解析为 outline / markdown / content-list / Document JSON
// 四种形态。
//
// 用法：
//
//	cooldoc parse <file|-> [--format outline|md|content-list|json]
//	                   [--section 前缀] [--sheet 名] [--layers body,furniture]
//	                   [--out 文件] [--name stdin文件名]
//	cooldoc batch <files...> [-j N] [--format json|md] [--out new.jsonl]
//	cooldoc formats
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/aqcool/cool-doc-go"
	"github.com/aqcool/cool-doc-go/cli"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run 是 CLI 主入口，参数与输出注入便于测试。
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "batch":
		return runBatch(args[1:], stdout, stderr)
	case "parse":
		return runParse(args[1:], stdout, stderr)
	case "formats":
		for _, e := range cooldoc.SupportedFormats() {
			fmt.Fprintln(stdout, e)
		}
		return 0
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "未知命令 %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

// parseFlags 收集 parse 子命令的参数。
type parseFlags struct {
	options cooldoc.ParseOptions
	format  string
	section string
	sheet   string
	layers  string
	out     string
	name    string
}

func documentSizeFlags(fs *flag.FlagSet, opts *cooldoc.ParseOptions) {
	fs.Int64Var(&opts.MaxFileBytes, "max-file-bytes", 0, "单个文档的原始字节上限，0 使用格式默认值")
	fs.Int64Var(&opts.MaxDecodedBytes, "max-decoded-bytes", 0, "文档内部累计解码字节上限，0 使用格式默认值")
	fs.Int64Var(&opts.MaxCADPagePixels, "max-cad-page-pixels", 0, "CAD 单页画布像素上限，0 为 4 亿")
	fs.Int64Var(&opts.MaxImageBytes, "max-image-bytes", 0, "单张内嵌图片原始字节上限，0 为 8 MiB")
	fs.Int64Var(&opts.MaxXLSXCells, "max-xlsx-cells", 0, "XLSX 工作簿展开单元格总数上限，0 为 400 万")
	fs.Int64Var(&opts.MaxPartBytes, "max-part-bytes", 0, "文档内部单个部件字节上限，0 使用格式默认值")
}

func invalidSizes(opts cooldoc.ParseOptions) bool {
	return min(opts.MaxFileBytes, opts.MaxDecodedBytes, opts.MaxPartBytes, opts.MaxXLSXCells, opts.MaxImageBytes, opts.MaxCADPagePixels) < 0
}

// runParse 执行解析与格式化输出。
func runParse(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	opts := &parseFlags{}
	documentSizeFlags(fs, &opts.options)
	fs.StringVar(&opts.format, "format", "json", "输出格式: outline|md|content-list|json")
	fs.StringVar(&opts.section, "section", "", "按章节路径前缀过滤(md/content-list)")
	fs.StringVar(&opts.sheet, "sheet", "", "按首级分组名(如工作表)过滤(md/content-list)")
	fs.StringVar(&opts.layers, "layers", "body", "markdown 内容层,逗号分隔: body,furniture,notes,invisible,background")
	fs.StringVar(&opts.out, "out", "", "输出到文件(默认 stdout)")
	fs.StringVar(&opts.name, "name", "", "从 stdin 读取时的文件名(决定解析器)")
	flagArgs, positional := splitArgs(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if invalidSizes(opts.options) {
		fmt.Fprintln(stderr, "文档大小限制不能为负数")
		return 2
	}
	rest := positional
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "用法: cooldoc parse <file|-> [flags]")
		return 2
	}
	if err := parseAndWrite(rest[0], opts, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "cooldoc: %s\n", strings.TrimPrefix(err.Error(), "cooldoc: "))
		return 1
	}
	return 0
}

// parseAndWrite 读取输入、解析并按格式写出。
func parseAndWrite(source string, opts *parseFlags, stdout, stderr io.Writer) error {
	name, data, err := readSource(source, opts.name, opts.options.MaxFileBytes)
	if err != nil {
		return err
	}
	doc, err := cooldoc.ParseByExtWithOptions(name, data, opts.options)
	if err != nil {
		return err
	}

	var output []byte
	switch opts.format {
	case "outline":
		output = []byte(cli.Outline(doc))
	case "md":
		if opts.section == "" && opts.sheet == "" {
			output = []byte(doc.ToMarkdownWithOptions(cooldoc.ExportOptions{Layers: cli.ParseLayers(opts.layers)}))
		} else {
			items := cli.FilterItems(cooldoc.ToContentList(doc, cooldoc.SourceGolight), opts.section, opts.sheet)
			output = []byte(cli.RenderItemsMarkdown(items))
		}
	case "content-list":
		items := cooldoc.ToContentList(doc, cooldoc.SourceGolight)
		if opts.section != "" || opts.sheet != "" {
			items = cli.FilterItems(items, opts.section, opts.sheet)
		}
		output, err = marshalIndent(items)
		if err != nil {
			return err
		}
	case "json":
		// json 始终输出完整布局；--section/--sheet 不生效,用 jq 钻取。
		if opts.section != "" || opts.sheet != "" {
			fmt.Fprintln(stderr, "提示: json 格式不受 --section/--sheet 影响,请用 jq 查询")
		}
		output, err = marshalIndent(doc)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("未知格式 %q(可选 outline|md|content-list|json)", opts.format)
	}

	if opts.out == "" {
		_, err = stdout.Write(output)
		if !strings.HasSuffix(string(output), "\n") {
			stdout.Write([]byte("\n"))
		}
		return err
	}
	return os.WriteFile(opts.out, output, 0o644)
}

// readSource 读取文件或 stdin;stdin 需通过 --name 提供带扩展名的文件名。
func readSource(source, name string, limit int64) (string, []byte, error) {
	f := os.Stdin
	if source == "-" {
		if name == "" {
			return "", nil, fmt.Errorf("stdin 模式需要 --name 提供文件名(如 report.xlsx)")
		}
	} else {
		if limit == 0 {
			data, err := os.ReadFile(source)
			return source, data, err
		}
		var err error
		f, err = os.Open(source)
		if err != nil {
			return "", nil, err
		}
		defer f.Close()
		if info, err := f.Stat(); err != nil {
			return "", nil, err
		} else if info.Size() > limit {
			return "", nil, fmt.Errorf("输入超过 %d 字节", limit)
		}
		name = source
	}
	var r io.Reader = f
	if limit > 0 {
		r = io.LimitReader(f, min(limit, math.MaxInt64-1)+1)
	}
	data, err := io.ReadAll(r)
	if limit > 0 && int64(len(data)) > limit {
		return "", nil, fmt.Errorf("输入超过 %d 字节", limit)
	}
	return name, data, err
}

// marshalIndent 带尾行换行的缩进 JSON 输出。
func marshalIndent(v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// printUsage 输出帮助。
func printUsage(w io.Writer) {
	fmt.Fprint(w, `cooldoc — 纯 Go 文档解析 CLI

用法:
  cooldoc parse <file|-> [flags]
      --format outline|md|content-list|json   输出格式(默认 json)
      --section 前缀                          按章节路径过滤(md/content-list)
      --sheet 名                              按首级分组过滤(md/content-list)
      --layers body,furniture                 markdown 内容层
      --out 文件                              写文件(默认 stdout)
      --name 文件名                           stdin 模式的文件名
  cooldoc batch <文件...> [-j 并行数] [--format json|md] [--out 新文件]
      支持 ZIP、TAR、GZIP、TGZ 和 TAR.GZ，按输入顺序输出 JSONL
      --max-input-bytes N   --max-member-bytes N   --max-archive-bytes N
      分别限制顶层输入、单个成员和累计展开字节数，0 使用默认值
  parse 和 batch 均支持以下单文档限制，0 沿用格式默认值
      --max-file-bytes N   --max-decoded-bytes N   --max-part-bytes N
      --max-cad-page-pixels N  CAD 单页画布像素数，默认 4 亿
      --max-image-bytes N      单张内嵌图片原始字节数，默认 8 MiB
      --max-xlsx-cells N       XLSX 工作簿展开单元格总数，默认 400 万
  cooldoc formats                             列出支持的单文档格式

示例:
  cooldoc parse report.docx --format outline
  cooldoc parse report.xlsx --format json --out doc.json && jq '.blocks' doc.json
  cooldoc parse book.epub --format md --section 第四章
`)
}

// flag 包遇到首个位置参数即停止,先重排:flag 在前、位置参数在后。
func splitArgs(args []string) (flagArgs, positional []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flagArgs = append(flagArgs, arg)
			if !strings.Contains(arg, "=") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	return flagArgs, positional
}
