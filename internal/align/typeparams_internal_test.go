package align

import (
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/peczenyj/structalign/internal/testutil"
)

//nolint:paralleltest // testutil.Target calls t.Chdir
func TestTypeParamNames(t *testing.T) {
	//nolint:dupword // Go source: "K K" and "V V" are a field name and its type
	src := "package sample\n\n" +
		"type Generic[T any] struct{ V T }\n" +
		"type Pair[K comparable, V any] struct{ K K; V V }\n" +
		"type Plain struct{ A int }\n" +
		"type Alias = int\n"
	tgt := testutil.Target(t, src)

	lookup := func(name string) *types.TypeName {
		tn, _ := tgt.Types.Scope().Lookup(name).(*types.TypeName)

		return tn
	}

	assert.Equal(t, "[T]", typeParamNames(lookup("Generic")), "single type parameter")
	assert.Equal(t, "[K, V]", typeParamNames(lookup("Pair")), "multiple type parameters")
	assert.Empty(t, typeParamNames(lookup("Plain")), "non-generic named type")
	assert.Empty(t, typeParamNames(nil), "anonymous (no type name)")
	assert.Empty(t, typeParamNames(lookup("Alias")), "alias resolves to a non-Named type")
}
