package ui_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/peczenyj/structalign/internal/ui"
	"github.com/peczenyj/structalign/pkg/common"
)

func embeddedLayout() common.Layout {
	return common.Layout{
		Name:  "E",
		Total: 24,
		Align: 8,
		Fields: []common.LayoutField{
			{Name: "Mutex", Type: "sync.Mutex", Embedded: true, Size: 8, Align: 4},
			{Name: "Inner", Type: "*Inner", Embedded: true, Offset: 8, Size: 8, Align: 8},
			{Name: "ok", Type: "bool", Offset: 16, Size: 1, Align: 1, Padding: 7},
		},
	}
}

func TestRenderLayoutEmbeddedFields(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	p := &ui.Printer{Out: &buf}
	p.RenderLayouts([]common.Layout{embeddedLayout()}, false, false)

	out := buf.String()
	assert.Contains(t, out, "\tsync.Mutex ")
	assert.Contains(t, out, "\t*Inner ")
	assert.Contains(t, out, "\tok bool ")
	assert.NotContains(t, out, "Mutex sync.Mutex")
	assert.NotContains(t, out, "Inner *Inner")
}

func TestRenderJSONEmbeddedFields(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	p := &ui.Printer{Out: &buf}
	p.RenderJSON("test", true, nil, []common.Layout{embeddedLayout()}, false)

	var doc struct {
		Layouts []struct {
			Fields []map[string]any `json:"fields"`
		} `json:"layouts"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &doc))
	require.Len(t, doc.Layouts, 1)
	f := doc.Layouts[0].Fields
	require.Len(t, f, 3)
	assert.Equal(t, true, f[0]["embedded"])
	assert.Equal(t, "Mutex", f[0]["name"])
	assert.NotContains(t, f[2], "embedded", "omitted for a named field")
}
