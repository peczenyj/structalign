// Package align runs the upstream fieldalignment analyzer over a Target and
// returns the suggested struct reorderings as data (no rendering).
package align

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/fieldalignment"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"

	"github.com/peczenyj/structalign/internal/match"
	"github.com/peczenyj/structalign/internal/structfilter"
	"github.com/peczenyj/structalign/pkg/common"
)

// Patterns for the upstream fieldalignment diagnostic. golang.org/x/tools
// v0.50.0 reworded it (adding the type name and allocator size classes), so
// both the legacy and the current wording are recognized and normalized back
// to the legacy form, which is structalign's documented output.
var (
	// "struct of size 24 could be 16" (x/tools < v0.50.0).
	legacySizeRE = regexp.MustCompile(`^struct of size (\d+) could be (\d+)$`)
	// "struct with 16 pointer bytes could be 8" (x/tools < v0.50.0).
	legacyPtrRE = regexp.MustCompile(`^struct with (\d+) pointer bytes could be (\d+)$`)
	// "Big has size 40 (allocator size class 48) but the optimal size is 24
	// leading to a waste of 24 bytes (50%)" (x/tools >= v0.50.0).
	sizeRE = regexp.MustCompile(`^\S+ has size (\d+)(?: \([^)]*\))? but the optimal size is (\d+)\b`)
	// "V has 16 leading bytes of pointer data but optimal value is 8"
	// (x/tools >= v0.50.0).
	ptrRE = regexp.MustCompile(`^\S+ has (\d+) leading bytes of pointer data but optimal value is (\d+)$`)
)

// Aligner implements common.Aligner.
type Aligner struct{}

// New returns an Aligner.
func New() *Aligner { return &Aligner{} }

// Findings runs the analyzer over t and returns one Finding per suggested
// reordering, controlled by opts.
func (a *Aligner) Findings(t common.Target, opts common.Options) ([]common.Finding, error) {
	if len(t.Syntax) == 0 {
		return nil, nil
	}

	names := structNameIndex(t.Syntax, t.TypesInfo)
	structs := structTypeIndex(t.Syntax, t.TypesInfo)
	nolints := nolintIndex(t.Syntax, t.Fset)
	insp := inspector.New(t.Syntax)

	var findings []common.Finding

	pass := &analysis.Pass{
		Analyzer:   fieldalignment.Analyzer,
		Fset:       t.Fset,
		Files:      t.Syntax,
		Pkg:        t.Types,
		TypesInfo:  t.TypesInfo,
		TypesSizes: t.Sizes, // common.Sizes satisfies types.Sizes
		ResultOf:   map[*analysis.Analyzer]any{inspect.Analyzer: insp},
		Report: func(d analysis.Diagnostic) {
			f := buildFinding(t, d, names, structs, nolints, opts)
			if f == nil {
				return
			}

			findings = append(findings, *f)
		},
	}
	if _, err := fieldalignment.Analyzer.Run(pass); err != nil {
		return nil, fmt.Errorf("%s: analyzer: %w", t.PkgPath, err)
	}

	slices.SortFunc(findings, func(a, b common.Finding) int {
		pa, pb := t.Fset.Position(a.Pos), t.Fset.Position(b.Pos)
		if pa.Filename != pb.Filename {
			return strings.Compare(pa.Filename, pb.Filename)
		}

		return pa.Offset - pb.Offset
	})

	return findings, nil
}

// buildFinding converts one analyzer diagnostic into a Finding, applying tag
// stripping and all active filters. Returns nil when the finding should be
// suppressed.
func buildFinding(
	t common.Target,
	d analysis.Diagnostic,
	names map[token.Pos]structName,
	structs map[token.Pos]*types.Struct,
	nolints map[token.Pos]nolintInfo,
	opts common.Options,
) *common.Finding {
	f := common.Finding{Package: t.PkgPath, Fset: t.Fset, Pos: d.Pos}

	var (
		actual, optimal int64
		pointerOnly     bool
	)

	f.Message, actual, optimal, pointerOnly = normalizeMessage(d.Message)
	if len(d.SuggestedFixes) > 0 && len(d.SuggestedFixes[0].TextEdits) > 0 {
		e := d.SuggestedFixes[0].TextEdits[0]
		f.Pos = e.Pos
		f.Proposed = string(e.NewText)
		f.Original = readSource(t.Fset, e.Pos, e.End)
		// Upstream fieldalignment discards per-field comments from the proposed
		// text (it clears each field's Doc/Comment; see golang/go#20744). Run
		// the original through the same normalization so the side-by-side diff
		// shows only the reordering, not phantom comment deletions. Tags are
		// kept on both sides only when KeepTags is set.
		if s, err := normalizeStruct(f.Original, opts.KeepTags); err == nil {
			f.Original = s
		}

		if s, err := normalizeStruct(f.Proposed, opts.KeepTags); err == nil {
			f.Proposed = s
		}
	}

	f.OldSize, f.NewSize = findingSizes(t, structs[f.Pos], actual, optimal, pointerOnly)
	name := names[f.Pos]
	f.Name = name.name
	f.TypeParams = typeParamNames(name.obj)

	if len(opts.Patterns) > 0 && !match.MatchAny(opts.Patterns, f.Name) {
		return nil
	}

	if !structfilter.InRequestedFile(t, f.Pos) {
		return nil
	}

	if !opts.IncludeGenerated && structfilter.InGeneratedFile(t, f.Pos) {
		return nil
	}

	if opts.SkipCachePadded && isCachePadded(f.Pos, name.obj, structs) {
		return nil
	}

	if opts.RespectNolint {
		if info, ok := nolints[f.Pos]; ok && info.suppressed(opts.NolintLinters) {
			return nil
		}
	}

	return &f
}

// findingSizes returns the old and new struct sizes for a diagnostic whose
// normalized integers are actual and optimal. For a pointer-only finding they
// are pointer-byte counts: moving pointers earlier helps the GC but leaves the
// struct's size unchanged, so both sizes are the struct's actual size and
// nothing counts as saved. The size is unknown (0) when st is unknown or its
// size depends on a type parameter, which go/types cannot size.
func findingSizes(t common.Target, st *types.Struct, actual, optimal int64, pointerOnly bool) (oldSize, newSize int64) {
	if !pointerOnly {
		return actual, optimal
	}

	if st == nil || sizeDependsOnTypeParam(st) {
		return 0, 0
	}

	size := t.Sizes.Sizeof(st)

	return size, size
}

// sizeDependsOnTypeParam reports whether typ's size depends on a type
// parameter: a type parameter itself, or an array, struct or generic
// instantiation that holds one by value. Pointers, slices, maps, channels,
// functions and interfaces have a fixed size, so they are not followed, which
// also keeps recursive generic types (a *List[T] field) from looping.
func sizeDependsOnTypeParam(typ types.Type) bool {
	switch t := types.Unalias(typ).(type) {
	case *types.TypeParam:
		return true
	case *types.Array:
		return sizeDependsOnTypeParam(t.Elem())
	case *types.Struct:
		for field := range t.Fields() {
			if sizeDependsOnTypeParam(field.Type()) {
				return true
			}
		}
	case *types.Named:
		// A generic instantiation's underlying struct has its type arguments
		// substituted, so it is sized by what it holds; a plain named type
		// cannot mention a type parameter.
		return t.TypeArgs().Len() > 0 && sizeDependsOnTypeParam(t.Underlying())
	}

	return false
}

// isCachePadded reports whether the struct at pos (or, failing that, the type
// tn declares) contains a cpu.CacheLinePad field.
func isCachePadded(pos token.Pos, tn *types.TypeName, structs map[token.Pos]*types.Struct) bool {
	if st, ok := structs[pos]; ok {
		return structfilter.HasCacheLinePad(st)
	}

	if tn == nil {
		return false
	}

	st, ok := tn.Type().Underlying().(*types.Struct)

	return ok && structfilter.HasCacheLinePad(st)
}

// typeParamNames returns the bracketed type-parameter names of the type tn
// declares, e.g. "[T]" or "[K, V]"; empty for a non-generic or anonymous type.
func typeParamNames(tn *types.TypeName) string {
	if tn == nil {
		return ""
	}

	typ := types.Unalias(tn.Type())

	named, ok := typ.(*types.Named)
	if !ok {
		return ""
	}

	tps := named.TypeParams()
	if tps == nil || tps.Len() == 0 {
		return ""
	}

	parts := make([]string, tps.Len())
	for i := range tps.Len() {
		parts[i] = tps.At(i).Obj().Name()
	}

	return "[" + strings.Join(parts, ", ") + "]"
}

// normalizeMessage rewrites a fieldalignment diagnostic into structalign's
// stable wording and extracts the two integers it reports, e.g.
// "Big has size 40 (allocator size class 48) but the optimal size is 24 ..."
// -> ("struct of size 40 could be 24", 40, 24, false). For the pointer-bytes
// variant pointerOnly is true and the integers are pointer-byte counts, not
// sizes. An unrecognized message is returned unchanged with (0, 0, false).
func normalizeMessage(msg string) (canonical string, actual, optimal int64, pointerOnly bool) {
	for _, p := range []struct {
		re          *regexp.Regexp
		format      string
		pointerOnly bool
	}{
		{legacySizeRE, "struct of size %d could be %d", false},
		{sizeRE, "struct of size %d could be %d", false},
		{legacyPtrRE, "struct with %d pointer bytes could be %d", true},
		{ptrRE, "struct with %d pointer bytes could be %d", true},
	} {
		m := p.re.FindStringSubmatch(msg)
		if m == nil {
			continue
		}

		actual, _ = strconv.ParseInt(m[1], 10, 64)
		optimal, _ = strconv.ParseInt(m[2], 10, 64)

		return fmt.Sprintf(p.format, actual, optimal), actual, optimal, p.pointerOnly
	}

	return msg, 0, 0, false
}

// structName is the declared name of a named struct type and the TypeName
// object it declares (nil when type information is missing).
type structName struct {
	obj  *types.TypeName
	name string
}

// structNameIndex maps the position of each named struct type's StructType node
// to its declaration, for both `type Foo struct{...}` and grouped
// `type ( Foo struct{...}; Bar struct{...} )` declarations, at package level or
// inside a function. The fieldalignment analyzer reports diagnostics at
// StructType.Pos(), so this lets us label and filter findings by type name.
// The TypeName comes from the declaring identifier rather than a scope lookup,
// so a function-local type is never confused with a package-level one of the
// same name. Anonymous structs and struct literals are not indexed (they have
// no name).
func structNameIndex(files []*ast.File, info *types.Info) map[token.Pos]structName {
	index := make(map[token.Pos]structName)

	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}

			if st, ok := ts.Type.(*ast.StructType); ok {
				sn := structName{name: ts.Name.Name}
				if info != nil {
					sn.obj, _ = info.Defs[ts.Name].(*types.TypeName)
				}

				index[st.Pos()] = sn
			}

			return true
		})
	}

	return index
}

// structTypeIndex maps the position of every StructType node in the syntax to
// its underlying types.Struct, for both named and anonymous structs.
func structTypeIndex(files []*ast.File, info *types.Info) map[token.Pos]*types.Struct {
	index := make(map[token.Pos]*types.Struct)

	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if st, ok := n.(*ast.StructType); ok {
				if tv, ok := info.Types[st]; ok {
					if s, ok := tv.Type.Underlying().(*types.Struct); ok {
						index[st.Pos()] = s
					}
				}
			}

			return true
		})
	}

	return index
}

// readSource returns the raw source text between two positions.
func readSource(fset *token.FileSet, pos, end token.Pos) string {
	pf := fset.File(pos)
	if pf == nil {
		return ""
	}

	data, err := os.ReadFile(pf.Name())
	if err != nil {
		return ""
	}

	start := pf.Offset(pos)

	stop := pf.Offset(end)
	if start < 0 || stop > len(data) || start > stop {
		return ""
	}

	return string(data[start:stop])
}

// errNoStructType is normalizeStruct's error for source that is not a struct.
var errNoStructType = errors.New("no struct type found")

// normalizeStruct reprints a struct type's source text with per-field comments
// removed and, unless keepTags is set, field tags cleared. Comments are dropped
// by parsing without parser.ParseComments, so they never enter the AST and
// go/format does not emit them; the reprint also re-aligns the fields. This
// mirrors the normalization upstream fieldalignment applies to the proposed
// text, keeping both sides of the diff symmetric. On any parse/format error it
// returns the error so the caller can fall back to the original text.
func normalizeStruct(src string, keepTags bool) (string, error) {
	wrapped := "package p\ntype _ " + src
	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "", wrapped, parser.SkipObjectResolution)
	if err != nil {
		return "", fmt.Errorf("parse struct: %w", err)
	}

	var st *ast.StructType

	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.StructType); ok && st == nil {
			st = s

			return false
		}

		return true
	})

	if st == nil {
		return "", errNoStructType
	}

	if !keepTags && st.Fields != nil {
		for _, fld := range st.Fields.List {
			fld.Tag = nil
		}
	}

	var buf bytes.Buffer
	if err := format.Node(&buf, fset, st); err != nil {
		return "", fmt.Errorf("format struct: %w", err)
	}

	return buf.String(), nil
}
