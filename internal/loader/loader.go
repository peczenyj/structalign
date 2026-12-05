// Package loader resolves Go package patterns into typed common.Targets using
// golang.org/x/tools/go/packages.
package loader

import (
	"go/token"
	"os"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/peczenyj/structalign/internal/sizes"
	"github.com/peczenyj/structalign/pkg/common"
)

// Loader implements common.Loader over go/packages.
type Loader struct{ tests bool }

// New returns a Loader. When tests is true, _test.go files (and test-variant
// packages) are loaded too.
func New(tests bool) *Loader { return &Loader{tests: tests} }

// Load resolves the patterns (./..., import paths, directories, "file=" queries,
// or bare .go file paths) into typed Targets.
//
// A bare .go file loads its whole package, which type-checking needs, but the
// Target records the requested file(s) in Files so analysis is scoped to them,
// as the go tool does for file arguments. A package that another pattern
// names in full (e.g. `. a.go`) is not scoped.
func (l *Loader) Load(patterns ...string) ([]common.Target, error) {
	pkgPatterns, files := splitArgs(patterns)

	var pkgs []*packages.Package

	if len(pkgPatterns) > 0 || len(files) == 0 {
		loaded, err := l.load(pkgPatterns...)
		if err != nil {
			return nil, err
		}

		pkgs = loaded
	}

	// scope maps the ID of a package loaded only for file arguments to the
	// requested files it contains.
	scope := make(map[string][]string)
	if len(files) > 0 {
		whole := make(map[string]bool, len(pkgs))
		for _, p := range pkgs {
			whole[p.ID] = true
		}

		queries := make([]string, len(files))
		for i, f := range files {
			queries[i] = "file=" + f
		}

		loaded, err := l.load(queries...)
		if err != nil {
			return nil, err
		}

		for _, p := range loaded {
			if whole[p.ID] {
				continue
			}

			requested := requestedFiles(p, files)
			if len(requested) == 0 {
				// The file is not compiled in (e.g. excluded by build
				// constraints), so there is nothing to analyze.
				continue
			}

			scope[p.ID] = requested
			pkgs = append(pkgs, p)
		}
	}

	return targets(dedupe(pkgs), scope), nil
}

// targets converts the loaded packages into Targets; scope gives the files a
// package loaded only for file arguments is restricted to.
func targets(pkgs []*packages.Package, scope map[string][]string) []common.Target {
	out := make([]common.Target, 0, len(pkgs))
	for _, p := range pkgs {
		t := common.Target{
			PkgPath:   p.PkgPath,
			Fset:      p.Fset,
			Syntax:    p.Syntax,
			Types:     p.Types,
			TypesInfo: p.TypesInfo,
			Files:     scope[p.ID],
		}
		if p.TypesSizes != nil {
			t.Sizes = sizes.New(p.TypesSizes)
		}

		for _, e := range p.Errors {
			t.Errors = append(t.Errors, e)
		}

		out = append(out, t)
	}

	return out
}

// load runs one go/packages query.
func (l *Loader) load(patterns ...string) ([]*packages.Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedImports | packages.NeedDeps | packages.NeedTypes |
			packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo |
			packages.NeedForTest,
		Fset:  token.NewFileSet(),
		Tests: l.tests,
	}

	//nolint:wrapcheck // the app prints go/packages' message as is: wrapping would change the CLI's error text
	return packages.Load(cfg, patterns...)
}

// requestedFiles returns the entries of p.GoFiles (the paths positions in the
// package report) that are one of the requested files.
func requestedFiles(p *packages.Package, files []string) []string {
	var out []string

	for _, gf := range p.GoFiles {
		gi, err := os.Stat(gf)
		if err != nil {
			continue
		}

		for _, f := range files {
			if fi, err := os.Stat(f); err == nil && os.SameFile(gi, fi) {
				out = append(out, gf)

				break
			}
		}
	}

	return out
}

// dedupe drops packages that would make the same structs be analyzed twice: a
// package reached by more than one pattern (same ID), and a package whose
// in-package test variant ("p [p.test]", loaded with Tests) is also present,
// since that variant holds every one of the package's own files as well as its
// _test.go files.
func dedupe(pkgs []*packages.Package) []*packages.Package {
	tested := make(map[string]bool)

	for _, p := range pkgs {
		if p.ForTest != "" && p.ForTest == p.PkgPath {
			tested[p.PkgPath] = true
		}
	}

	seen := make(map[string]bool, len(pkgs))

	out := pkgs[:0]
	for _, p := range pkgs {
		if seen[p.ID] || (p.ForTest == "" && tested[p.PkgPath]) {
			continue
		}

		seen[p.ID] = true
		out = append(out, p)
	}

	return out
}

// splitArgs separates bare paths to existing .go files from the other
// patterns, which go/packages resolves as given.
func splitArgs(args []string) (pkgPatterns, files []string) {
	for _, a := range args {
		if strings.HasSuffix(a, ".go") {
			if fi, err := os.Stat(a); err == nil && !fi.IsDir() {
				files = append(files, a)

				continue
			}
		}

		pkgPatterns = append(pkgPatterns, a)
	}

	return pkgPatterns, files
}
