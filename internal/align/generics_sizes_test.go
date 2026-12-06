package align_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/align"
	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

// A generic struct whose size depends on a type parameter used to panic in
// go/types ("assertion failed") when a pointer-only finding was sized. The
// finding must still be reported, with unknown (zero) sizes and no savings.
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestFindingsGenericPointerOnlyDoesNotPanic(t *testing.T) {
	src := "package sample\n\ntype G[T any] struct {\n\tn int64\n\tv T\n}\n"
	tgt := testutil.Target(t, src)

	var findings []common.Finding

	require.NotPanics(t, func() {
		var err error

		findings, err = align.New().Findings(tgt, common.Options{})
		require.NoError(t, err)
	})
	require.Len(t, findings, 1)
	f := findings[0]
	assert.Equal(t, "G", f.Name)
	assert.Equal(t, "struct with 24 pointer bytes could be 16", f.Message)
	assert.Zero(t, f.OldSize, "size depends on T, so it is unknown")
	assert.Zero(t, f.NewSize, "size depends on T, so it is unknown")
}

// The same applies to an anonymous struct declared inside a generic function,
// whose type parameters belong to the function rather than a named type.
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestFindingsGenericFuncAnonymousStructDoesNotPanic(t *testing.T) {
	src := "package sample\n\nfunc F[T any]() any {\n\tvar s struct {\n\t\tn int64\n\t\tv T\n\t}\n\treturn s\n}\n"
	tgt := testutil.Target(t, src)

	var findings []common.Finding

	require.NotPanics(t, func() {
		var err error

		findings, err = align.New().Findings(tgt, common.Options{})
		require.NoError(t, err)
	})
	require.Len(t, findings, 1)
	assert.Zero(t, findings[0].OldSize)
	assert.Zero(t, findings[0].NewSize)
}

// When the type parameter only appears behind a pointer the struct's size is
// known, so a pointer-only finding still carries it.
//
//nolint:paralleltest // testutil.Target calls t.Chdir
func TestFindingsGenericPointerOnlyKnownSize(t *testing.T) {
	src := "package sample\n\ntype P[T any] struct {\n\tn int64\n\tp *T\n\tq *T\n}\n"
	tgt := testutil.Target(t, src)

	findings, err := align.New().Findings(tgt, common.Options{})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, int64(24), findings[0].OldSize)
	assert.Equal(t, int64(24), findings[0].NewSize)
}
