package align

import (
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/peczenyj/structalign/pkg/common"
)

func TestNormalizeMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		msg             string
		want            string
		actual, optimal int64
		pointerOnly     bool
	}{
		// golang.org/x/tools >= v0.50.0 wording.
		{
			name: "size, exact size classes",
			msg:  "Mixed has size 24 but the optimal size is 16 leading to a waste of 8 bytes (33%)",
			want: "struct of size 24 could be 16", actual: 24, optimal: 16,
		},
		{
			name: "size, rounded to allocator size classes",
			msg:  "Big has size 40 (allocator size class 48) but the optimal size is 24 leading to a waste of 24 bytes (50%)",
			want: "struct of size 40 could be 24", actual: 40, optimal: 24,
		},
		{
			name: "size, both rounded, no wastage",
			msg:  "S1 has size 41 (allocator size class 48) but the optimal size is 33 (allocator size class 48)",
			want: "struct of size 41 could be 33", actual: 41, optimal: 33,
		},
		{
			name: "size, global allocator",
			msg:  "Huge has size 40000 (uses global allocator) but the optimal size is 39992 leading to a waste of 8 bytes (0%)",
			want: "struct of size 40000 could be 39992", actual: 40000, optimal: 39992,
		},
		{
			name: "size, anonymous struct with digits in name",
			msg:  "struct has size 24 but the optimal size is 16 leading to a waste of 8 bytes (33%)",
			want: "struct of size 24 could be 16", actual: 24, optimal: 16,
		},
		{
			name: "pointer bytes",
			msg:  "V2 has 16 leading bytes of pointer data but optimal value is 8",
			want: "struct with 16 pointer bytes could be 8", actual: 16, optimal: 8, pointerOnly: true,
		},
		// golang.org/x/tools < v0.50.0 wording is already canonical.
		{
			name: "legacy size",
			msg:  "struct of size 24 could be 16",
			want: "struct of size 24 could be 16", actual: 24, optimal: 16,
		},
		{
			name: "legacy pointer bytes",
			msg:  "struct with 16 pointer bytes could be 8",
			want: "struct with 16 pointer bytes could be 8", actual: 16, optimal: 8, pointerOnly: true,
		},
		{
			name: "unknown wording passes through",
			msg:  "something else entirely",
			want: "something else entirely",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			msg, actual, optimal, pointerOnly := normalizeMessage(tt.msg)
			assert.Equal(t, tt.want, msg)
			assert.Equal(t, tt.actual, actual, "actual size")
			assert.Equal(t, tt.optimal, optimal, "optimal size")
			assert.Equal(t, tt.pointerOnly, pointerOnly, "pointerOnly")
		})
	}
}

func TestFindingSizes(t *testing.T) {
	t.Parallel()

	tgt := common.Target{Sizes: types.SizesFor("gc", "amd64")}
	st := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "A", types.Typ[types.Int64], false),
		types.NewField(token.NoPos, nil, "B", types.NewPointer(types.Typ[types.Int]), false),
	}, nil)

	oldSize, newSize := findingSizes(tgt, st, 24, 16, false)
	assert.Equal(t, []int64{24, 16}, []int64{oldSize, newSize}, "size findings keep the reported sizes")

	oldSize, newSize = findingSizes(tgt, st, 16, 8, true)
	assert.Equal(t, []int64{16, 16}, []int64{oldSize, newSize}, "pointer-only findings report the unchanged struct size")

	oldSize, newSize = findingSizes(tgt, nil, 16, 8, true)
	assert.Equal(t, []int64{0, 0}, []int64{oldSize, newSize}, "unknown struct yields no sizes")
}
