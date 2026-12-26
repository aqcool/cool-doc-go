package warn

import (
	"github.com/aqcool/cool-doc-go/internal/msbin/core"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/blocktext"
	"github.com/aqcool/cool-doc-go/internal/msbin/core/clean"
)

// Built is what a paragraph builder's cleaning has counted so far: the
// control characters it removed and the code points from U+0080 to
// U+009F it read as windows-1252 characters or replaced by U+FFFD.
func Built(bt *blocktext.Builder) clean.Counts {
	return clean.Counts{Removed: bt.Removed, Mapped: bt.Mapped, Replaced: bt.Replaced}
}

// Since is what the builder has counted since before was taken (Built).
func Since(bt *blocktext.Builder, before clean.Counts) clean.Counts {
	return clean.Counts{
		Removed:  bt.Removed - before.Removed,
		Mapped:   bt.Mapped - before.Mapped,
		Replaced: bt.Replaced - before.Replaced,
	}
}

// Cleaned raises what cleaning did to text, in the words every library
// of the series uses: core.WarnTextControlCharactersRemoved for
// the control characters removed, and
// core.WarnTextC1ReadAsWindows1252 for the code points from U+0080
// to U+009F read as windows-1252 characters or replaced by U+FFFD. where
// says what text ("the shared strings"); an empty where is "the text".
// It raises nothing for a count of zero.
func Cleaned(raise func(severity core.Severity, code, message string), n clean.Counts, where string) {
	if msg := core.ControlCharactersRemovedMessage(n.Removed, where); msg != "" {
		raise(core.SeverityInfo, core.WarnTextControlCharactersRemoved, msg)
	}
	if msg := core.C1ReadAsWindows1252Message(n.Mapped, n.Replaced, where); msg != "" {
		raise(core.SeverityWarning, core.WarnTextC1ReadAsWindows1252, msg)
	}
}
