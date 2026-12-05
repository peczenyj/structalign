package loader_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/loader"
	"github.com/peczenyj/structalign/pkg/common"
)

func TestLoadSingleFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := "package sample\n\ntype Mixed struct {\n\tA bool\n\tB int64\n\tC bool\n}\n"
	file := filepath.Join(dir, "types.go")
	require.NoError(t, os.WriteFile(file, []byte(src), 0o600))

	// A bare .go path is loaded through a file= query (see splitArgs).
	targets, err := loader.New(false).Load(file)
	require.NoError(t, err)
	require.NotEmpty(t, targets)

	tgt := targets[0]
	require.NotNil(t, tgt.Types, "target should carry a typed package")
	require.NotNil(t, tgt.Sizes, "target should carry sizes")
	assert.NotNil(t, tgt.Types.Scope().Lookup("Mixed"), "loaded package should define type Mixed")
}

func TestLoadReturnsErrorForInvalidQuery(t *testing.T) {
	t.Parallel()

	// An unrecognized "name=value" query makes go/packages fail at the driver
	// level (a top-level error, not a per-package one).
	_, err := loader.New(false).Load("bogus=x")
	require.Error(t, err)
}

func TestLoadCapturesPackageErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// A type error (undefined type) surfaces as a package-level error, which the
	// loader maps onto Target.Errors rather than failing the whole load.
	src := "package sample\n\ntype Bad struct {\n\tX NoSuchType\n}\n"
	file := filepath.Join(dir, "bad.go")
	require.NoError(t, os.WriteFile(file, []byte(src), 0o600))

	targets, err := loader.New(false).Load(file)
	require.NoError(t, err)
	require.NotEmpty(t, targets)
	assert.NotEmpty(t, targets[0].Errors, "type error should be captured in Target.Errors")
}

func TestLoadTestsFlag(t *testing.T) {
	dir := t.TempDir()

	// A go.mod is required so that go/packages can resolve test-variant packages.
	gomod := "module example.com/sample\n\ngo 1.21\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o600))

	mainSrc := "package sample\n\ntype Mixed struct {\n\tA bool\n\tB int64\n\tC bool\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "types.go"), []byte(mainSrc), 0o600))

	testSrc := "package sample\n\ntype InTest struct {\n\tX bool\n\tY int64\n\tZ bool\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "types_test.go"), []byte(testSrc), 0o600))

	// Change into dir so that ./... resolves against the temp module.
	t.Chdir(dir)

	// With tests=true, InTest defined in the _test.go file should be visible in
	// the test-augmented package variant (the one with both types.go and types_test.go).
	targetsWithTests, err := loader.New(true).Load("./...")
	require.NoError(t, err)
	require.NotEmpty(t, targetsWithTests)

	foundInTest := false

	for _, tgt := range targetsWithTests {
		if tgt.Types != nil && tgt.Types.Scope().Lookup("InTest") != nil {
			foundInTest = true

			break
		}
	}

	assert.True(t, foundInTest, "InTest should be visible when tests=true")

	// With tests=false, InTest should not appear in any target.
	targetsWithoutTests, err := loader.New(false).Load("./...")
	require.NoError(t, err)

	for _, tgt := range targetsWithoutTests {
		if tgt.Types != nil {
			assert.Nil(t, tgt.Types.Scope().Lookup("InTest"), "InTest should not be visible when tests=false")
		}
	}
}

// writeModule creates a throwaway module in a temp dir, chdirs into it and
// writes the given files (name -> source).
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/sample\n\ngo 1.27\n"), 0o600))

	for name, src := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
	}

	t.Chdir(dir)

	return dir
}

// countDefs returns how many loaded targets define the named type.
func countDefs(targets []common.Target, name string) int {
	n := 0

	for _, tgt := range targets {
		if tgt.Types != nil && tgt.Types.Scope().Lookup(name) != nil {
			n++
		}
	}

	return n
}

// With tests on, go/packages returns both the package and its test variant
// ("p [p.test]"), which share a PkgPath and every non-test file. Only the test
// variant may survive, or each struct is reported twice.
//
//nolint:paralleltest // writeModule: uses t.Chdir
func TestLoadTestsDeduplicatesTestVariant(t *testing.T) {
	writeModule(t, map[string]string{
		"types.go":      "package sample\n\ntype Mixed struct {\n\tA bool\n\tB int64\n\tC bool\n}\n",
		"types_test.go": "package sample\n\ntype InTest struct {\n\tX bool\n\tY int64\n\tZ bool\n}\n",
	})

	targets, err := loader.New(true).Load("./...")
	require.NoError(t, err)
	assert.Equal(t, 1, countDefs(targets, "Mixed"), "non-test struct must be loaded once")
	assert.Equal(t, 1, countDefs(targets, "InTest"), "test struct must be loaded once")
}

// A package named by more than one pattern (a directory and a file in it) must
// be loaded once.
//
//nolint:paralleltest // writeModule: uses t.Chdir
func TestLoadDeduplicatesOverlappingPatterns(t *testing.T) {
	writeModule(t, map[string]string{
		"types.go": "package sample\n\ntype Mixed struct {\n\tA bool\n\tB int64\n\tC bool\n}\n",
	})

	targets, err := loader.New(false).Load(".", "types.go")
	require.NoError(t, err)
	assert.Equal(t, 1, countDefs(targets, "Mixed"))
}

// A bare .go argument loads its whole package (to type-check it) but records
// the file so analysis can be scoped to it; package patterns are unscoped.
//
//nolint:paralleltest // writeModule: uses t.Chdir
func TestLoadRecordsRequestedFiles(t *testing.T) {
	dir := writeModule(t, map[string]string{
		"a.go": "package sample\n\ntype A struct{ X int }\n",
		"b.go": "package sample\n\ntype B struct{ X int }\n",
	})

	targets, err := loader.New(false).Load("b.go")
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Len(t, targets[0].Files, 1)
	assert.Equal(t, "b.go", filepath.Base(targets[0].Files[0]))
	assert.True(t, filepath.IsAbs(targets[0].Files[0]))

	targets, err = loader.New(false).Load(".", filepath.Join(dir, "b.go"))
	require.NoError(t, err)
	require.Len(t, targets, 1)
	assert.Empty(t, targets[0].Files, "the directory pattern covers the whole package")
}
