package align_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/align"
	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

// A function-local type that shares its name with a package-level generic
// type must not borrow that type's parameters.
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestFindingsLocalTypeShadowingGeneric(t *testing.T) {
	src := "package sample\n\ntype Box[T any] struct{ v T }\n\nfunc G() {\n\ttype Box struct {\n" +
		"\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n\t_ = Box{}\n}\n"
	tgt := testutil.Target(t, src)

	findings, err := align.New().Findings(tgt, common.Options{})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, "Box", findings[0].Name)
	assert.Empty(t, findings[0].TypeParams)
}
