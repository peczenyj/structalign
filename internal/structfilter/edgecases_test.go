package structfilter_test

import (
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/structfilter"
	"github.com/peczenyj/structalign/internal/testutil"
)

//nolint:paralleltest // testutil.Target calls t.Chdir
func TestHasCacheLinePadPlainStruct(t *testing.T) {
	tgt := testutil.Target(t, "package sample\n\ntype Plain struct {\n\tA bool\n\tB int64\n}\n")
	st, ok := tgt.Types.Scope().Lookup("Plain").Type().Underlying().(*types.Struct)
	require.True(t, ok, "Plain is a struct")
	require.False(t, structfilter.HasCacheLinePad(st), "a struct of basic fields has no cache-line pad")
}

//nolint:paralleltest // testutil.Target calls t.Chdir
func TestInGeneratedFileOutOfRange(t *testing.T) {
	tgt := testutil.Target(t, "package sample\n\ntype X struct{ A bool }\n")
	// A position that belongs to no syntax file is treated as not generated.
	require.False(t, structfilter.InGeneratedFile(tgt, token.NoPos))
}
