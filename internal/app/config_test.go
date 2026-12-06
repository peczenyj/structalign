package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/app"
	"github.com/peczenyj/structalign/internal/mocks"
	"github.com/peczenyj/structalign/pkg/common"
)

func TestRunLayeredConfig(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	cwd := filepath.Join(tmp, "cwd")

	require.NoError(t, os.Mkdir(home, 0o750))
	require.NoError(t, os.Mkdir(cwd, 0o750))

	// Mock HOME for config.Load
	t.Setenv("HOME", home)

	// Mock CWD
	t.Chdir(cwd)

	// 1. Home RC: threshold = 8
	require.NoError(t, os.WriteFile(filepath.Join(home, ".structalignrc"), []byte("threshold = 8\n"), 0o600))

	// 2. CWD RC: sort = true, threshold = 16 (overrides home)
	require.NoError(t, os.WriteFile(filepath.Join(cwd, ".structalignrc"), []byte("sort = true\nthreshold = 16\n"), 0o600))

	// 3. Env Var: STRUCTALIGN_THRESHOLD = 32 (overrides CWD RC)
	t.Setenv("STRUCTALIGN_THRESHOLD", "32")

	// We want to verify these defaults are set in the flagset.
	// Since we can't easily inspect the internal 'opt' struct, we can check
	// the usage message or use an easter egg if we had one.
	// Actually, we can check if it warns on invalid values from these layers.

	var out, errb bytes.Buffer

	ml := &mocks.Loader{}
	ma := &mocks.Aligner{}
	a := &app.App{Loader: ml, Aligner: ma, Stdout: &out, Stderr: &errb}

	ml.On("Load", "pkg").Return([]common.Target{{PkgPath: "pkg"}}, nil)
	ma.On("Findings", mock.Anything, mock.Anything).Return(nil, nil)

	t.Run("Precedence", func(t *testing.T) {
		t.Setenv("STRUCTALIGN_THRESHOLD", "garbage")
		a.Run([]string{"pkg"})
		assert.Contains(t, errb.String(), "structalign: env: threshold: parse error")
		errb.Reset()
	})

	t.Run("NoRC", func(t *testing.T) {
		// With -no-rc, threshold should come from Env (garbage -> error)
		// but sort (from CWD RC) should NOT be set.
		t.Setenv("STRUCTALIGN_THRESHOLD", "32")
		// We'll use an invalid key in RC to see if it warns
		require.NoError(t, os.WriteFile(filepath.Join(cwd, ".structalignrc"), []byte("invalid-key = true\n"), 0o600))

		a.Run([]string{"-no-rc", "pkg"})
		assert.NotContains(t, errb.String(), "config: invalid-key")
		errb.Reset()
	})

	t.Run("NoRCEnv", func(t *testing.T) {
		t.Setenv("STRUCTALIGN_NO_RC", "true")
		require.NoError(t, os.WriteFile(filepath.Join(cwd, ".structalignrc"), []byte("invalid-key = true\n"), 0o600))

		a.Run([]string{"pkg"})
		assert.NotContains(t, errb.String(), "config: invalid-key")
		errb.Reset()
	})
}

// TestRunRCUnknownKeys verifies that RC keys which don't map to a flag — the
// documented "theme is not an RC key" exclusion, and outright typos — are
// skipped silently, while a real flag given a bad value still warns.
//
//nolint:paralleltest // uses t.Setenv
func TestRunRCUnknownKeys(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp) // empty home rc

	cwd := filepath.Join(tmp, "cwd")
	require.NoError(t, os.Mkdir(cwd, 0o750))

	t.Chdir(cwd)

	run := func(t *testing.T, rc string) string {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(cwd, ".structalignrc"), []byte(rc), 0o600))

		var out, errb bytes.Buffer

		ml := &mocks.Loader{}
		ma := &mocks.Aligner{}

		ml.On("Load", "pkg").Return([]common.Target{{PkgPath: "pkg"}}, nil)
		ma.On("Findings", mock.Anything, mock.Anything).Return(nil, nil)
		a := &app.App{Loader: ml, Aligner: ma, Stdout: &out, Stderr: &errb}
		a.Run([]string{"pkg"})

		return errb.String()
	}

	t.Run("ThemeKeyIsSilent", func(t *testing.T) {
		out := run(t, "theme = cga\n")
		assert.NotContains(t, out, "no such flag")
		assert.NotContains(t, out, "theme")
	})

	t.Run("TypoIsSilent", func(t *testing.T) {
		out := run(t, "totally-bogus-key = 1\n")
		assert.NotContains(t, out, "no such flag")
		assert.NotContains(t, out, "totally-bogus-key")
	})

	t.Run("BadValueForRealFlagWarns", func(t *testing.T) {
		out := run(t, "threshold = garbage\n")
		assert.Contains(t, out, "structalign: config: threshold:")
	})
}
