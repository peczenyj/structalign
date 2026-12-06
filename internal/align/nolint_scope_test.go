package align_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/align"
	"github.com/peczenyj/structalign/internal/testutil"
	"github.com/peczenyj/structalign/pkg/common"
)

func nolintFindings(t *testing.T, src string) []common.Finding {
	t.Helper()
	tgt := testutil.Target(t, src)
	findings, err := align.New().Findings(tgt, common.Options{
		RespectNolint: true,
		NolintLinters: []string{"fieldalignment"},
	})
	require.NoError(t, err)

	return findings
}

// A //nolint directive applies to every struct the analyzer reports inside
// the annotated declaration, wherever it is declared.
//
//nolint:paralleltest // nolintFindings: testutil.Target calls t.Chdir
func TestFindingsNolintScopes(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"function-local type", "package sample\n\nfunc F() {\n\t//nolint:fieldalignment\n\ttype Local struct {\n" +
			"\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n\t_ = Local{}\n}\n"},
		{"package-level var", "package sample\n\n//nolint:fieldalignment\nvar Global struct {\n\ta bool\n\tb int64\n" +
			"\tc bool\n}\n"},
		{"nested anonymous struct", "package sample\n\n//nolint:fieldalignment\ntype Outer struct {\n\tIn struct {\n" +
			"\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n}\n"},
		{"annotated field", "package sample\n\ntype Outer struct {\n\t//nolint:fieldalignment\n\tIn struct {\n" +
			"\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n}\n"},
		{"annotated function", "package sample\n\n//nolint:fieldalignment\nfunc F() {\n\tvar s struct {\n\t\ta bool\n" +
			"\t\tb int64\n\t\tc bool\n\t}\n\t_ = s\n}\n"},
		{"trailing on an anonymous struct", "package sample\n\nvar s = struct { //nolint:fieldalignment\n" +
			"\ta bool\n\tb int64\n\tc bool\n}{}\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Empty(t, nolintFindings(t, c.src))
		})
	}
}

// A directive on one declaration does not leak to its siblings.
//
//nolint:paralleltest // nolintFindings: testutil.Target calls t.Chdir
func TestFindingsNolintDoesNotLeak(t *testing.T) {
	src := "package sample\n\ntype Outer struct {\n\t//nolint:fieldalignment\n\tIn struct {\n" +
		"\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n\tOut struct {\n\t\ta bool\n\t\tb int64\n" +
		"\t\tc bool\n\t}\n}\n\nfunc F() {\n\t//nolint:fieldalignment\n\ttype A struct {\n\t\ta bool\n" +
		"\t\tb int64\n\t\tc bool\n\t}\n\ttype B struct {\n\t\ta bool\n\t\tb int64\n\t\tc bool\n\t}\n" +
		"\t_, _ = A{}, B{}\n}\n"
	findings := nolintFindings(t, src)
	require.Len(t, findings, 2)
	assert.Empty(t, findings[0].Name, "Outer.Out (anonymous) is still reported")
	assert.Equal(t, "B", findings[1].Name)
}

// Prose in a doc comment that merely starts with the word "nolint" is not a
// directive.
//
//nolint:paralleltest // nolintFindings: testutil.Target calls t.Chdir
func TestFindingsNolintProseIsNotADirective(t *testing.T) {
	src := "package sample\n\n// Settings holds config.\n" +
		"// nolint directives are documented in README.\ntype Settings struct {\n\ta bool\n" +
		"\tb int64\n\tc bool\n}\n"
	findings := nolintFindings(t, src)
	require.Len(t, findings, 1)
	assert.Equal(t, "Settings", findings[0].Name)
}
