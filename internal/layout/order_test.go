package layout_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/layout"
	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

// Types that share a name (local types in different functions, or a local
// type shadowing a package-level one) are listed in source order, every run.
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestLayoutsSameNameInSourceOrder(t *testing.T) {
	src := "package sample\n\ntype T struct{ pkg int8 }\n\nfunc A() {\n\ttype T struct{ a int16 }\n" +
		"\t_ = T{}\n}\n\nfunc B() {\n\ttype T struct{ b int32 }\n\t_ = T{}\n}\n\nfunc C() {\n" +
		"\ttype T struct{ c int64 }\n\t_ = T{}\n}\n"
	tgt := testutil.Target(t, src)

	for range 20 {
		got := layout.New().Layouts(tgt, common.Options{Patterns: []string{"T"}})
		require.Len(t, got, 4)

		names := make([]string, len(got))
		for i, l := range got {
			require.Len(t, l.Fields, 1)
			names[i] = l.Fields[0].Name
		}

		require.Equal(t, []string{"pkg", "a", "b", "c"}, names)
	}
}
