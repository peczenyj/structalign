package layout_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/layout"
	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

// Embedded fields are flagged so they render as written (`sync.Mutex`, not
// `Mutex sync.Mutex`).
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestLayoutsMarksEmbeddedFields(t *testing.T) {
	src := "package sample\n\nimport \"sync\"\n\ntype Inner struct{ x int }\n\ntype E struct {\n" +
		"\tsync.Mutex\n\t*Inner\n\tok bool\n}\n"
	tgt := testutil.Target(t, src)

	got := layout.New().Layouts(tgt, common.Options{Patterns: []string{"E"}})
	require.Len(t, got, 1)
	f := got[0].Fields
	require.Len(t, f, 3)
	assert.True(t, f[0].Embedded)
	assert.Equal(t, "Mutex", f[0].Name)
	assert.Equal(t, "sync.Mutex", f[0].Type)
	assert.True(t, f[1].Embedded)
	assert.Equal(t, "*Inner", f[1].Type)
	assert.False(t, f[2].Embedded)
}
