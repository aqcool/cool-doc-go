package format

import (
	"maps"
	"slices"
	"strings"
)

var inputFormats = map[string]struct{ kind, mime string }{
	".adoc":     {"adoc", "text/asciidoc"},
	".asciidoc": {"adoc", "text/asciidoc"},
	".bmp":      {"bmp", "image/bmp"},
	".chm":      {"chm", "application/vnd.ms-htmlhelp"},
	".csv":      {"csv", "text/csv"},
	".doc":      {"doc", "application/msword"},
	".docm":     {"docx", "application/vnd.ms-word.document.macroEnabled.12"},
	".docx":     {"docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	".dot":      {"doc", "application/msword"},
	".dotm":     {"docx", "application/vnd.ms-word.template.macroEnabled.12"},
	".dotx":     {"docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.template"},
	".dwg":      {"dwg", "image/vnd.dwg"},
	".dxf":      {"dxf", "image/vnd.dxf"},
	".dxfb":     {"dxf", "image/vnd.dxf"},
	".eml":      {"eml", "message/rfc822"},
	".epub":     {"epub", "application/epub+zip"},
	".fodg":     {"odg", "application/vnd.oasis.opendocument.graphics"},
	".fodp":     {"odp", "application/vnd.oasis.opendocument.presentation"},
	".fods":     {"ods", "application/vnd.oasis.opendocument.spreadsheet"},
	".fodt":     {"odt", "application/vnd.oasis.opendocument.text"},
	".glb":      {"glb", "model/gltf-binary"},
	".htm":      {"html", "text/html"},
	".html":     {"html", "text/html"},
	".ics":      {"ics", "text/calendar"},
	".ipynb":    {"ipynb", "application/x-ipynb+json"},
	".jpeg":     {"jpg", "image/jpeg"},
	".jpg":      {"jpg", "image/jpeg"},
	".json":     {"json", "application/json"},
	".markdown": {"md", "text/markdown"},
	".mbox":     {"mbox", "application/mbox"},
	".md":       {"md", "text/markdown"},
	".msg":      {"msg", "application/vnd.ms-outlook"},
	".odg":      {"odg", "application/vnd.oasis.opendocument.graphics"},
	".odp":      {"odp", "application/vnd.oasis.opendocument.presentation"},
	".ods":      {"ods", "application/vnd.oasis.opendocument.spreadsheet"},
	".odt":      {"odt", "application/vnd.oasis.opendocument.text"},
	".otg":      {"odg", "application/vnd.oasis.opendocument.graphics-template"},
	".otp":      {"odp", "application/vnd.oasis.opendocument.presentation-template"},
	".ots":      {"ods", "application/vnd.oasis.opendocument.spreadsheet-template"},
	".ott":      {"odt", "application/vnd.oasis.opendocument.text-template"},
	".oxps":     {"xps", "application/oxps"},
	".png":      {"png", "image/png"},
	".pot":      {"ppt", "application/vnd.ms-powerpoint"},
	".potm":     {"pptx", "application/vnd.ms-powerpoint.template.macroEnabled.12"},
	".potx":     {"pptx", "application/vnd.openxmlformats-officedocument.presentationml.template"},
	".pps":      {"ppt", "application/vnd.ms-powerpoint"},
	".ppsm":     {"pptx", "application/vnd.ms-powerpoint.slideshow.macroEnabled.12"},
	".ppsx":     {"pptx", "application/vnd.openxmlformats-officedocument.presentationml.slideshow"},
	".ppt":      {"ppt", "application/vnd.ms-powerpoint"},
	".pptm":     {"pptx", "application/vnd.ms-powerpoint.presentation.macroEnabled.12"},
	".pptx":     {"pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
	".rtf":      {"rtf", "application/rtf"},
	".srt":      {"srt", "application/x-subrip"},
	".svg":      {"svg", "image/svg+xml"},
	".tnef":     {"tnef", "application/ms-tnef"},
	".tsv":      {"tsv", "text/tab-separated-values"},
	".txt":      {"txt", "text/plain"},
	".vcard":    {"vcf", "text/vcard"},
	".vcf":      {"vcf", "text/vcard"},
	".vsdm":     {"vsdx", "application/vnd.ms-visio.drawing.macroEnabled.12"},
	".vsdx":     {"vsdx", "application/vnd.ms-visio.drawing"},
	".vssm":     {"vsdx", "application/vnd.ms-visio.stencil.macroEnabled.12"},
	".vssx":     {"vsdx", "application/vnd.ms-visio.stencil"},
	".vstm":     {"vsdx", "application/vnd.ms-visio.template.macroEnabled.12"},
	".vstx":     {"vsdx", "application/vnd.ms-visio.template"},
	".vtt":      {"vtt", "text/vtt"},
	".webp":     {"webp", "image/webp"},
	".xla":      {"xls", "application/vnd.ms-excel"},
	".xls":      {"xls", "application/vnd.ms-excel"},
	".xlsm":     {"xlsx", "application/vnd.ms-excel.sheet.macroEnabled.12"},
	".xlsx":     {"xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	".xlt":      {"xls", "application/vnd.ms-excel"},
	".xltm":     {"xlsx", "application/vnd.ms-excel.template.macroEnabled.12"},
	".xltx":     {"xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.template"},
	".xml":      {"xml", "application/xml"},
	".xps":      {"xps", "application/vnd.ms-xpsdocument"},
}

// SupportedFormats 返回按字母排序且不带点的扩展名。调用者可自由修改返回值。
func SupportedFormats() []string {
	exts := slices.Sorted(maps.Keys(inputFormats))
	for i, v := range exts {
		exts[i] = v[1:]
	}
	return exts
}

func MIME(ext string) string {
	if f, ok := inputFormats[strings.ToLower(ext)]; ok {
		return f.mime
	}
	return "application/octet-stream"
}

func Kind(ext string) string { return inputFormats[strings.ToLower(ext)].kind }
