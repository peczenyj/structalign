package align

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseNolintInternal(t *testing.T) {
	t.Parallel()

	var info nolintInfo
	// Case default: not a comment
	parseNolint("not a comment", &info)
	assert.False(t, info.bare)
}

// Block comments may be single-line (/* nolint */) or, in their canonical
// gofmt'd multiline form, carry a leading "*" on each continuation line
// (/*\n * nolint\n */). parseNolint must strip those per-line stars so the
// directive is recognized in either shape.
func TestParseNolintBlockComment(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		text  string
		bare  bool
		token string // "" means no named token expected
	}{
		{"single-line bare", "/* nolint */", true, ""},
		{"single-line with token", "/* nolint:fieldalignment */", false, "fieldalignment"},
		{"multiline star-prefixed bare", "/*\n * nolint\n */", true, ""},
		{"multiline star-prefixed token", "/*\n * nolint:fieldalignment\n */", false, "fieldalignment"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var info nolintInfo
			parseNolint(c.text, &info)
			assert.Equal(t, c.bare, info.bare, "bare")

			if c.token == "" {
				assert.Empty(t, info.tokens, "no named tokens expected")
			} else {
				_, ok := info.tokens[c.token]
				assert.True(t, ok, "expected token %q in %v", c.token, info.tokens)
			}
		})
	}
}

// The canonical golangci-lint form carries an explanation after the linter
// list ("//nolint:fieldalignment // reason"); the explanation must not leak
// into the last token.
func TestParseNolintExplanation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		text   string
		tokens []string
	}{
		{"single token", "//nolint:fieldalignment // padding kept on purpose", []string{"fieldalignment"}},
		{"several tokens", "//nolint:govet,fieldalignment // why", []string{"govet", "fieldalignment"}},
		{"no space before explanation", "//nolint:fieldalignment//why", []string{"fieldalignment"}},
		{"block comment", "/* nolint:fieldalignment // why */", []string{"fieldalignment"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var info nolintInfo
			parseNolint(c.text, &info)
			assert.False(t, info.bare)
			assert.Len(t, info.tokens, len(c.tokens))

			for _, tok := range c.tokens {
				assert.Contains(t, info.tokens, tok)
			}
		})
	}
}

// Only a well-formed directive counts: "nolint", optionally followed by a
// ":list" and/or a "// explanation". Anything else is prose.
func TestParseNolintDirectiveShape(t *testing.T) {
	t.Parallel()

	cases := []struct {
		text   string
		bare   bool
		tokens []string
	}{
		{"//nolint", true, nil},
		{"// nolint", true, nil},
		{"//nolint // reason", true, nil},
		{"//nolint:a, b", false, []string{"a", "b"}},
		{"// nolint directives are documented in README.", false, nil},
		{"//nolint because reasons", false, nil},
		{"//nolint:fieldalignment because reasons", false, nil},
		{"//nolint:", false, nil},
		{"/* nolint is great */", false, nil},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			t.Parallel()

			var info nolintInfo
			parseNolint(c.text, &info)
			assert.Equal(t, c.bare, info.bare, "bare")
			assert.Len(t, info.tokens, len(c.tokens))

			for _, tok := range c.tokens {
				assert.Contains(t, info.tokens, tok)
			}
		})
	}
}
