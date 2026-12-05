// Package layout computes the memory layout of named structs in a Target,
// returning the per-field offset/size/align/padding as data (no rendering).
package layout

import (
	"cmp"
	"go/types"
	"slices"
	"strings"

	"github.com/peczenyj/structalign/internal/match"
	"github.com/peczenyj/structalign/internal/structfilter"
	"github.com/peczenyj/structalign/pkg/common"
)

// Inspector implements common.Inspector.
type Inspector struct{}

// New returns an Inspector.
func New() *Inspector { return &Inspector{} }

// Layouts returns the layout of each named struct in t controlled by opts
// (nil patterns = all), ordered by name and then source position. A generic
// type has no concrete layout until it is instantiated, so it is measured with
// each type parameter replaced by a representative type (its constraint's core
// type, else interface{}) and the returned Layout carries a Note disclaiming
// the approximation.
func (i *Inspector) Layouts(t common.Target, opts common.Options) []common.Layout {
	if t.Types == nil || t.Sizes == nil || t.TypesInfo == nil {
		return nil
	}

	var out []common.Layout

	for _, tn := range structTypeNames(t, opts.Patterns) {
		if l, ok := i.buildLayout(t, tn.Name(), tn, opts); ok {
			out = append(out, l)
		}
	}

	return out
}

// structTypeNames returns every named struct type declared in t that matches
// patterns (nil = all), ordered by name and then by position, so types that
// share a name (function-local types, or a local type shadowing a
// package-level one) come out in source order on every run. It reads
// types.Info.Defs rather than the package scope so local types inside
// function bodies are found too.
func structTypeNames(t common.Target, patterns []string) []*types.TypeName {
	var tns []*types.TypeName

	for _, obj := range t.TypesInfo.Defs {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}

		if _, ok := tn.Type().Underlying().(*types.Struct); !ok {
			continue
		}

		if len(patterns) > 0 && !match.MatchAny(patterns, tn.Name()) {
			continue
		}

		tns = append(tns, tn)
	}

	slices.SortFunc(tns, func(a, b *types.TypeName) int {
		if c := strings.Compare(a.Name(), b.Name()); c != 0 {
			return c
		}

		return cmp.Compare(a.Pos(), b.Pos())
	})

	return tns
}

func (i *Inspector) buildLayout(
	t common.Target, n string, tn *types.TypeName, opts common.Options,
) (common.Layout, bool) {
	named, _ := tn.Type().(*types.Named)

	st, display, typeParams, note, assumed := resolveStruct(named, tn.Type())
	if st == nil {
		return common.Layout{}, false
	}

	if !structfilter.InRequestedFile(t, tn.Pos()) {
		return common.Layout{}, false
	}

	if !opts.IncludeGenerated && structfilter.InGeneratedFile(t, tn.Pos()) {
		return common.Layout{}, false
	}

	if opts.SkipCachePadded && structfilter.HasCacheLinePad(st) {
		return common.Layout{}, false
	}

	l := computeLayout(n, st, display, assumed, t.Sizes)
	l.Package = t.PkgPath
	l.TypeParams = typeParams
	l.Note = note

	return l, true
}

// resolveStruct returns the struct to measure (st) and the struct whose field
// types drive the rendered declarations (display), plus — for a generic type —
// its type-parameter names, a disclaimer note, and the assumed substitution per
// parameter (indexed by TypeParam.Index, e.g. ["T=any"]). A generic type is
// instantiated with a representative type per parameter so st has a concrete
// layout, while display stays the origin (un-substituted) struct so fields read
// as written (`Value T`, not `Value any`). For a non-generic type, display == st
// and assumed is nil. Returns a nil st when typ is not a struct or cannot be
// instantiated.
func resolveStruct(
	named *types.Named, typ types.Type,
) (st, display *types.Struct, typeParams, note string, assumed []string) {
	if named == nil || named.TypeParams().Len() == 0 {
		st, _ = typ.Underlying().(*types.Struct)

		return st, st, "", "", nil
	}

	tps := named.TypeParams()
	args := make([]types.Type, tps.Len())
	pnames := make([]string, tps.Len())

	assumed = make([]string, tps.Len())
	for i := range tps.Len() {
		rep := representativeType(tps.At(i))
		// A core type built from another type parameter (V ~[2]K) is no
		// concrete stand-in: go/types cannot size it, so assume any instead.
		if mentionsTypeParam(rep, tps.Len()) {
			rep = types.Universe.Lookup("any").Type()
		}

		args[i] = rep
		pnames[i] = tps.At(i).Obj().Name()
		assumed[i] = tps.At(i).Obj().Name() + "=" + types.TypeString(rep, nil)
	}

	inst, err := types.Instantiate(nil, named.Origin(), args, false)
	if err != nil {
		return nil, nil, "", "", nil
	}

	st, ok := inst.Underlying().(*types.Struct)
	if !ok {
		return nil, nil, "", "", nil
	}

	display, _ = named.Origin().Underlying().(*types.Struct)
	typeParams = "[" + strings.Join(pnames, ", ") + "]"
	note = "generic type — layout assumes " + strings.Join(assumed, ", ") +
		"; the real layout depends on the type argument(s)"

	return st, display, typeParams, note, assumed
}

// representativeType picks a concrete stand-in for a type parameter: its
// constraint's single core type (e.g. int for `~int`, also through embedded
// constraint interfaces like `interface{ Ord }`), or interface{} when the
// constraint has no single core type (e.g. `any`, `comparable`, unions).
func representativeType(tp *types.TypeParam) types.Type {
	c, ok := tp.Constraint().Underlying().(*types.Interface)
	if ok && !c.Empty() {
		if core := singleTypeTerm(c); core != nil {
			return core
		}
	}

	return types.Universe.Lookup("any").Type()
}

// singleTypeTerm is a best-effort core type: when c embeds exactly one type it
// returns that type's underlying type, unwrapping a one-term union (`~int`)
// and following an embedded constraint interface (`interface{ Ord }`). It
// covers `T ~int`, `T int`, `T MyInt` and `T Ord`; nil means no single type.
func singleTypeTerm(c *types.Interface) types.Type {
	if c.NumEmbeddeds() != 1 {
		return nil
	}

	switch u := c.EmbeddedType(0).Underlying().(type) {
	case *types.Union:
		if u.Len() == 1 {
			return u.Term(0).Type().Underlying()
		}

		return nil
	case *types.Interface:
		return singleTypeTerm(u)
	default:
		return u
	}
}

// mentionsTypeParam reports whether typ references any of a generic type's n
// type parameters.
func mentionsTypeParam(typ types.Type, n int) bool {
	used := make([]bool, n)
	collectTypeParams(typ, used, make(map[types.Type]bool))

	return slices.Contains(used, true)
}

// computeLayout sizes st (the instantiated struct) but renders field types and
// assumption markers from display (the origin struct, equal to st when not
// generic). assumed holds the per-parameter substitution text used by the
// markers; it is nil for a non-generic struct.
func computeLayout(name string, st, display *types.Struct, assumed []string, s common.Sizes) common.Layout {
	nf := st.NumFields()

	vars := make([]*types.Var, nf)
	for i := range nf {
		vars[i] = st.Field(i)
	}

	offsets := s.Offsetsof(vars)
	total := s.Sizeof(st)
	align := s.Alignof(st)

	fields := make([]common.LayoutField, nf)

	var totalPad int64

	for i := range nf {
		fsize := s.Sizeof(vars[i].Type())
		dv := display.Field(i) // origin field: drives the rendered type + marker
		lf := common.LayoutField{
			Name:     vars[i].Name(),
			Type:     types.TypeString(dv.Type(), qualifierForLayout(dv)),
			Tag:      st.Tag(i),
			Assume:   fieldAssume(dv.Type(), assumed),
			Embedded: dv.Embedded(),
			Offset:   offsets[i],
			Size:     fsize,
			Align:    s.Alignof(vars[i].Type()),
		}
		end := offsets[i] + fsize

		next := total
		if i+1 < nf {
			next = offsets[i+1]
		}

		if next > end {
			lf.Padding = next - end
		}

		totalPad += lf.Padding
		fields[i] = lf
	}

	return common.Layout{Name: name, Total: total, Align: align, Padding: totalPad, Fields: fields}
}

// fieldAssume reports the assumed substitutions for the type parameters a field
// type references, in declaration order (e.g. "T=any" for `Value T`, or
// "K=any, V=any" for `map[K]V`). Returns "" when typ references no type
// parameter, or for a non-generic struct (assumed is nil).
func fieldAssume(typ types.Type, assumed []string) string {
	if len(assumed) == 0 {
		return ""
	}

	used := make([]bool, len(assumed))
	collectTypeParams(typ, used, make(map[types.Type]bool))
	parts := make([]string, 0, len(assumed))

	for i, on := range used {
		if on {
			parts = append(parts, assumed[i])
		}
	}

	return strings.Join(parts, ", ")
}

// collectTypeParams marks used[tp.Index()] for every type parameter referenced
// (directly or nested) by typ. seen guards against cycles in recursive types.
//
//nolint:gocyclo // traversing Go AST type structures naturally involves many type cases
func collectTypeParams(typ types.Type, used []bool, seen map[types.Type]bool) {
	if typ == nil {
		return
	}

	typ = types.Unalias(typ)
	if seen[typ] {
		return
	}

	seen[typ] = true
	switch t := typ.(type) {
	case *types.TypeParam:
		if idx := t.Index(); idx >= 0 && idx < len(used) {
			used[idx] = true
		}
	case *types.Map:
		collectTypeParams(t.Key(), used, seen)
		collectTypeParams(t.Elem(), used, seen)
	case interface{ Elem() types.Type }: // *Pointer, *Slice, *Array, *Chan
		collectTypeParams(t.Elem(), used, seen)
	case *types.Named:
		targs := t.TypeArgs()
		for t := range targs.Types() {
			collectTypeParams(t, used, seen)
		}
	case *types.Struct:
		for field := range t.Fields() {
			collectTypeParams(field.Type(), used, seen)
		}
	case *types.Signature:
		collectTupleTypeParams(t.Params(), used, seen)
		collectTupleTypeParams(t.Results(), used, seen)
	case *types.Interface:
		for method := range t.ExplicitMethods() {
			collectTypeParams(method.Type(), used, seen)
		}

		for etyp := range t.EmbeddedTypes() {
			collectTypeParams(etyp, used, seen)
		}
	}
}

// collectTupleTypeParams marks type parameters referenced by any element of a
// signature tuple (params or results); a nil tuple is a no-op.
func collectTupleTypeParams(tup *types.Tuple, used []bool, seen map[types.Type]bool) {
	if tup == nil {
		return
	}

	for v := range tup.Variables() {
		collectTypeParams(v.Type(), used, seen)
	}
}

func qualifierForLayout(v *types.Var) types.Qualifier {
	home := v.Pkg()

	return func(p *types.Package) string {
		if p == home {
			return ""
		}

		return p.Name()
	}
}
