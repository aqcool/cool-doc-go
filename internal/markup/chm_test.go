package markup

import "testing"

func TestCHMTOCPaths(t *testing.T) {
	toc := `<meta charset="utf-8"><PARAM NAME="Name" VALUE="标题">
		<param name="Local" value="Guide/Intro.HTML#part1">
		<PARAM name='LOCAL' VALUE='章节/例子.htm'>`
	got := chmTOCPaths([]byte(toc))
	if len(got) != 2 || got[0] != "Guide/Intro.HTML" || got[1] != "章节/例子.htm" {
		t.Fatalf("目录路径或顺序错误: %v", got)
	}
}
