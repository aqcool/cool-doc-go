package msbin

import (
	"errors"
	"os"
	"testing"

	"github.com/aqcool/cool-doc-go/internal/msbin/core"
)

func TestReadStopsAtConsumerError(t *testing.T) {
	data, err := os.ReadFile("../../examples/xls/merged.xls")
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	calls := 0
	err = Read(data, "xls", "", 0, 0, func(p *core.Part) error {
		calls++
		if p.Number != 1 || p.Name != "库存" {
			t.Fatalf("first sheet: %d %q", p.Number, p.Name)
		}
		return stop
	})
	if calls != 1 || !errors.Is(err, stop) {
		t.Fatalf("emitted %d sheets, err = %v", calls, err)
	}
}

func TestReadWarnings(t *testing.T) {
	for _, tc := range []struct {
		w    core.Warning
		want error
	}{
		{core.Warning{Code: core.WarnInputRepaired, Severity: core.SeverityInfo}, nil},
		{core.Warning{Code: core.WarnInputRepaired, Severity: core.SeverityWarning}, core.ErrMalformed},
		{core.Warning{Code: core.WarnInputStreamDamaged}, core.ErrMalformed},
		{core.Warning{Code: core.WarnPartFailed, Severity: core.SeverityError}, core.ErrMalformed},
		{core.Warning{Code: core.WarnLimitExceeded}, core.ErrLimitExceeded},
	} {
		if err := checkWarnings([]core.Warning{tc.w}); !errors.Is(err, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.w, err, tc.want)
		}
	}
}
