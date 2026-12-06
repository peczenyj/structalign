package app_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/app"
)

func TestNew(t *testing.T) {
	t.Parallel()

	a := app.New(os.Stdout, os.Stderr)
	// Loader is nil in production; it is resolved lazily inside Run from the -tests flag.
	require.Nil(t, a.Loader)
	require.NotNil(t, a.Aligner)
	require.NotNil(t, a.Inspector)
}

func TestRunNoArgsExitsTwo(t *testing.T) {
	t.Parallel()

	var out, errb bytes.Buffer

	a := &app.App{Stdout: &out, Stderr: &errb}
	assert.Equal(t, 2, a.Run(nil), "no packages -> usage error, exit 2")
	assert.Contains(t, errb.String(), "usage:")
}
