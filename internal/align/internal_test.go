package align

import (
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/pkg/common"
)

func TestIsCachePaddedFallback(t *testing.T) {
	t.Parallel()

	pkg := types.NewPackage("golang.org/x/sys/cpu", "cpu")
	padName := types.NewTypeName(token.NoPos, pkg, "CacheLinePad", nil)
	padType := types.NewNamed(padName, types.Universe.Lookup("int").Type(), nil)
	field := types.NewField(token.NoPos, pkg, "_", padType, false)
	st := types.NewStruct([]*types.Var{field}, nil)

	samplePkg := types.NewPackage("sample", "sample")
	withPad := types.NewTypeName(token.NoPos, samplePkg, "WithPad", nil)
	types.NewNamed(withPad, st, nil)

	plain := types.NewTypeName(token.NoPos, samplePkg, "Plain", nil)
	types.NewNamed(plain, types.NewStruct(nil, nil), nil)

	structs := make(map[token.Pos]*types.Struct)
	// Empty map ensures we hit the fallback.

	// Named type with a pad
	assert.True(t, isCachePadded(token.NoPos, withPad, structs))

	// Named type without one
	assert.False(t, isCachePadded(token.NoPos, plain, structs))

	// Anonymous fallback
	assert.False(t, isCachePadded(token.NoPos, nil, structs))
}

func TestNormalizeStructError(t *testing.T) {
	t.Parallel()

	_, err := normalizeStruct("invalid struct {", false)
	require.Error(t, err)

	_, err = normalizeStruct("int", false) // not a struct
	require.ErrorIs(t, err, errNoStructType)
}

func TestNormalizeStructStripsComments(t *testing.T) {
	t.Parallel()

	src := "struct {\n\tA string // trailing\n\t// leading\n\tB int64\n}"

	got, err := normalizeStruct(src, false)
	require.NoError(t, err)
	assert.NotContains(t, got, "// trailing")
	assert.NotContains(t, got, "// leading")
	assert.Contains(t, got, "A string")
	assert.Contains(t, got, "B int64")
}

func TestFindingsNoSyntax(t *testing.T) {
	t.Parallel()

	a := Aligner{}
	f, err := a.Findings(common.Target{}, common.Options{})
	require.NoError(t, err)
	assert.Nil(t, f)
}

func TestReadSourceErrors(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	// pf == nil
	assert.Empty(t, readSource(fset, token.NoPos, token.NoPos))

	f := fset.AddFile("missing.go", -1, 10)
	// os.ReadFile error
	assert.Empty(t, readSource(fset, f.Pos(0), f.Pos(5)))

	// The remaining bounds guards (start < 0, start > stop, stop > len(data))
	// are intentionally not covered here: readSource derives both offsets from
	// valid token.Pos values off the same file, so they can't be provoked
	// without a corrupt FileSet. The guards stay as defense in depth.
}
