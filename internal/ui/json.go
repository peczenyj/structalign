package ui

import (
	"encoding/json"
	"fmt"

	"github.com/peczenyj/structalign/pkg/common"
)

type jsonDocument struct {
	Version  string        `json:"version"`
	Mode     string        `json:"mode"`
	Findings []jsonFinding `json:"findings,omitempty"`
	Layouts  []jsonLayout  `json:"layouts,omitempty"`
	Summary  *jsonSummary  `json:"summary,omitempty"`
}

type jsonFinding struct {
	Package    string `json:"package"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Column     int    `json:"column"`
	Name       string `json:"name"`
	TypeParams string `json:"typeParams,omitempty"`
	Message    string `json:"message"`
	OldSize    int64  `json:"oldSize"`
	NewSize    int64  `json:"newSize"`
	BytesSaved int64  `json:"bytesSaved"`
	Original   string `json:"original"`
	Proposed   string `json:"proposed"`
}

type jsonSummary struct {
	StructsAffected int   `json:"structsAffected"`
	BytesSaved      int64 `json:"bytesSaved"`
}

type jsonLayout struct {
	Package    string            `json:"package"`
	Name       string            `json:"name"`
	TypeParams string            `json:"typeParams,omitempty"`
	Note       string            `json:"note,omitempty"`
	Size       int64             `json:"size"`
	Align      int64             `json:"align"`
	Padding    int64             `json:"padding"`
	Fields     []jsonLayoutField `json:"fields"`
}

type jsonLayoutField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Tag      string `json:"tag,omitempty"`
	Assume   string `json:"assume,omitempty"`
	Embedded bool   `json:"embedded,omitempty"`
	Offset   int64  `json:"offset"`
	Size     int64  `json:"size"`
	Align    int64  `json:"align"`
	Padding  int64  `json:"padding"`
}

// RenderJSON emits a structured JSON document for findings or layouts. When
// keepTags is false, struct field tags are omitted from inspect-mode layouts
// (mirroring the text inspect behavior); diff-mode findings carry tags inside
// `original` / `proposed` only when the upstream align phase preserved them.
func (p *Printer) RenderJSON(
	version string, inspect bool, findings []common.Finding, layouts []common.Layout, keepTags bool,
) {
	doc := jsonDocument{
		Version: version,
	}

	if inspect {
		doc.Mode = "inspect"
		doc.Layouts = jsonLayouts(layouts, keepTags)
	} else {
		doc.Mode = "diff"
		doc.Findings, doc.Summary = jsonFindings(findings)
	}

	enc := json.NewEncoder(p.Out)
	enc.SetIndent("", "  ")

	if err := enc.Encode(doc); err != nil {
		fmt.Fprintf(p.err(), "structalign: json encode: %v\n", err)
	}
}

// jsonLayouts converts inspect-mode layouts, dropping field tags unless
// keepTags is set.
func jsonLayouts(layouts []common.Layout, keepTags bool) []jsonLayout {
	out := make([]jsonLayout, len(layouts))
	for i, l := range layouts {
		out[i] = jsonLayout{
			Package:    l.Package,
			Name:       l.Name,
			TypeParams: l.TypeParams,
			Note:       l.Note,
			Size:       l.Total,
			Align:      l.Align,
			Padding:    l.Padding,
			Fields:     make([]jsonLayoutField, len(l.Fields)),
		}
		for j, f := range l.Fields {
			tag := f.Tag
			if !keepTags {
				tag = ""
			}

			out[i].Fields[j] = jsonLayoutField{
				Name:     f.Name,
				Type:     f.Type,
				Tag:      tag,
				Assume:   f.Assume,
				Embedded: f.Embedded,
				Offset:   f.Offset,
				Size:     f.Size,
				Align:    f.Align,
				Padding:  f.Padding,
			}
		}
	}

	return out
}

// jsonFindings converts diff-mode findings and totals them into the summary.
func jsonFindings(findings []common.Finding) ([]jsonFinding, *jsonSummary) {
	out := make([]jsonFinding, len(findings))

	var totalSaved int64

	for i, f := range findings {
		pos := f.Fset.Position(f.Pos)
		saved := max(f.OldSize-f.NewSize, 0)
		totalSaved += saved
		out[i] = jsonFinding{
			Package:    f.Package,
			File:       relPath(pos.Filename),
			Line:       pos.Line,
			Column:     pos.Column,
			Name:       f.Name,
			TypeParams: f.TypeParams,
			Message:    f.Message,
			OldSize:    f.OldSize,
			NewSize:    f.NewSize,
			BytesSaved: saved,
			Original:   f.Original,
			Proposed:   f.Proposed,
		}
	}

	return out, &jsonSummary{
		StructsAffected: len(findings),
		BytesSaved:      totalSaved,
	}
}
