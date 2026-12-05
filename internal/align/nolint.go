package align

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

// directiveRE matches the text of a //nolint directive once the comment markers
// are stripped: "nolint", an optional ":linter,list", and an optional
// "// explanation" (golangci-lint's machine-readable form). Prose that merely
// starts with the word, like "nolint directives are documented", does not
// match.
var directiveRE = regexp.MustCompile(`^nolint(?::\s*([\w-]+(?:\s*,\s*[\w-]+)*))?\s*(?://.*)?$`)

// nolintInfo records the //nolint directive found on a struct type declaration.
type nolintInfo struct {
	bare   bool                // a bare //nolint (suppresses all linters)
	tokens map[string]struct{} // named tokens, e.g. {"fieldalignment"}
}

// suppressed reports whether this directive suppresses a finding given the set
// of honored named linters. A bare //nolint always suppresses.
func (info nolintInfo) suppressed(linters []string) bool {
	if info.bare {
		return true
	}

	for _, l := range linters {
		if _, ok := info.tokens[l]; ok {
			return true
		}
	}

	return false
}

// empty reports whether info carries no directive.
func (info nolintInfo) empty() bool { return !info.bare && len(info.tokens) == 0 }

// with returns the union of info and other (bare wins, tokens unioned) without
// modifying either, so an enclosing declaration's directive can be passed down
// to nested ones.
func (info nolintInfo) with(other nolintInfo) nolintInfo {
	if other.empty() {
		return info
	}

	out := nolintInfo{bare: info.bare || other.bare}
	if len(info.tokens)+len(other.tokens) > 0 {
		out.tokens = make(map[string]struct{}, len(info.tokens)+len(other.tokens))
		for tok := range info.tokens {
			out.tokens[tok] = struct{}{}
		}

		for tok := range other.tokens {
			out.tokens[tok] = struct{}{}
		}
	}

	return out
}

// nolintIndex maps the StructType.Pos() of every struct in files (the position
// the analyzer reports at) to the //nolint directive that covers it, if any.
//
// Like golangci-lint, a directive covers the whole declaration it annotates: a
// doc or trailing comment on a function, a type/var declaration (grouped or
// not, package-level or function-local), a type or var spec, or a struct field
// applies to every struct nested inside it. A directive anywhere on a struct's
// opening line (e.g. a trailing `type T struct { //nolint`, which the AST does
// not attach to TypeSpec.Comment) applies to that struct and those nested in
// it.
func nolintIndex(files []*ast.File, fset *token.FileSet) map[token.Pos]nolintInfo {
	index := make(map[token.Pos]nolintInfo)
	for _, f := range files {
		// Directives keyed by source line, from every comment in the file —
		// used to catch a trailing directive on a struct's opening line.
		byLine := make(map[int]nolintInfo)

		for _, cg := range f.Comments {
			for _, c := range cg.List {
				line := fset.Position(c.Pos()).Line
				info := byLine[line]
				parseNolint(c.Text, &info)
				byLine[line] = info
			}
		}

		w := nolintWalker{fset: fset, byLine: byLine, index: index}
		w.walk(f, nolintInfo{})
	}

	return index
}

// nolintWalker records, for each struct under a node, the directives of the
// declarations enclosing it.
type nolintWalker struct {
	fset   *token.FileSet
	byLine map[int]nolintInfo
	index  map[token.Pos]nolintInfo
}

// walk visits root's subtree with inherited as the directive of the
// declarations enclosing root. A nested declaration carrying comments starts a
// recursive walk with its own directive added.
func (w nolintWalker) walk(root ast.Node, inherited nolintInfo) {
	ast.Inspect(root, func(n ast.Node) bool {
		var docs []*ast.CommentGroup

		switch x := n.(type) {
		case *ast.FuncDecl:
			docs = []*ast.CommentGroup{x.Doc}
		case *ast.GenDecl:
			docs = []*ast.CommentGroup{x.Doc}
		case *ast.TypeSpec:
			docs = []*ast.CommentGroup{x.Doc, x.Comment}
		case *ast.ValueSpec:
			docs = []*ast.CommentGroup{x.Doc, x.Comment}
		case *ast.Field:
			docs = []*ast.CommentGroup{x.Doc, x.Comment}
		case *ast.StructType:
			line := w.byLine[w.fset.Position(x.Pos()).Line]

			info := inherited.with(line)
			if !info.empty() {
				w.index[x.Pos()] = info
			}

			if n != root && !line.empty() {
				w.walk(x, info) // nested structs inherit the opening-line directive

				return false
			}

			return true
		}

		if n == root || docs == nil {
			return true
		}

		if info := collectNolint(docs...); !info.empty() {
			w.walk(n, inherited.with(info))

			return false
		}

		return true
	})
}

// collectNolint scans the given comment groups for //nolint directives.
func collectNolint(groups ...*ast.CommentGroup) nolintInfo {
	var info nolintInfo

	for _, g := range groups {
		if g == nil {
			continue
		}

		for _, c := range g.List {
			parseNolint(c.Text, &info)
		}
	}

	return info
}

// parseNolint reads one "//nolint", "//nolint:a,b,c" or "//nolint:a // why"
// comment (also as a /* */ block) into info. "//nolint" alone, or followed only
// by an explanation, is bare; "//nolint:list" adds named tokens. Anything else
// ("//nolintfoo", "// nolint directives are documented") is not a directive.
func parseNolint(text string, info *nolintInfo) {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "//"):
		text = strings.TrimPrefix(text, "//")
	case strings.HasPrefix(text, "/*") && strings.HasSuffix(text, "*/"):
		text = strings.TrimPrefix(text, "/*")
		text = strings.TrimSuffix(text, "*/")
		// For block comments, also strip leading '*' and whitespace from each
		// line (e.g. standard "/* * nolint */" or multiline forms).
		lines := strings.Split(text, "\n")
		for i, ln := range lines {
			ln = strings.TrimSpace(ln)
			lines[i] = strings.TrimPrefix(ln, "*")
		}

		text = strings.Join(lines, " ")
	default:
		return
	}

	m := directiveRE.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return
	}

	if m[1] == "" {
		info.bare = true

		return
	}

	for tok := range strings.SplitSeq(m[1], ",") {
		if info.tokens == nil {
			info.tokens = make(map[string]struct{})
		}

		info.tokens[strings.TrimSpace(tok)] = struct{}{}
	}
}
