package app_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

// runWithRC type-checks the sample source, writes rc as ./.structalignrc (an
// empty HOME keeps the user's own RC out) and runs the app with args.
func runWithRC(t *testing.T, rc string, args ...string) (stdout, stderr string) {
	t.Helper()
	tgt := testutil.Target(t, src) // chdirs into a fresh temp dir
	t.Setenv("HOME", t.TempDir())
	require.NoError(t, os.WriteFile(".structalignrc", []byte(rc), 0o600))

	var out, errb bytes.Buffer

	a := summaryApp(t, []common.Target{tgt}, &out, &errb)
	_ = a.Run(append([]string{"-color=never"}, args...))

	return out.String(), errb.String()
}

// A bad value from a higher layer must only warn: it may not reset a valid
// value from a lower layer to the zero value.
func TestRunBadLayerValueKeepsLowerLayer(t *testing.T) {
	t.Run("enum", func(t *testing.T) {
		t.Setenv("STRUCTALIGN_DIFF", "sid")
		stdout, stderr := runWithRC(t, "diff = side\nwidth = 40\n", "-type=Mixed", "pkg")
		assert.Contains(t, stderr, "env: diff:")
		assert.Contains(t, stdout, "│ proposed", "side-by-side from the RC survives the bad env value")
	})
	t.Run("bool", func(t *testing.T) {
		t.Setenv("STRUCTALIGN_SUMMARY", "maybe")
		stdout, stderr := runWithRC(t, "summary = true\n", "-type=Mixed", "pkg")
		assert.Contains(t, stderr, "env: summary:")
		assert.Contains(t, stdout, "Summary:", "summary from the RC survives the bad env value")
	})
}
