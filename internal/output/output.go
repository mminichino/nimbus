// SPDX-License-Identifier: GPL-3.0-only

package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"go.yaml.in/yaml/v3"
)

// Format is the user-facing output format.
type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
	FormatYAML  Format = "yaml"
)

// ParseFormat validates an -o value.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "table":
		return FormatTable, nil
	case "json":
		return FormatJSON, nil
	case "yaml", "yml":
		return FormatYAML, nil
	default:
		return "", fmt.Errorf("unsupported output format %q (want table|json|yaml)", s)
	}
}

// Encoder writes structured results.
type Encoder struct {
	W      io.Writer
	Format Format
	Color  bool
}

// New returns an encoder writing to stdout.
func New(format Format, color bool) *Encoder {
	return &Encoder{W: os.Stdout, Format: format, Color: color}
}

// Encode writes v using the configured format. For table, headers/rows must be provided via Table.
func (e *Encoder) Encode(v any) error {
	switch e.Format {
	case FormatJSON:
		enc := json.NewEncoder(e.W)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	case FormatYAML:
		enc := yaml.NewEncoder(e.W)
		enc.SetIndent(2)
		defer enc.Close() //nolint:errcheck
		return enc.Encode(v)
	default:
		return fmt.Errorf("table format requires Table()")
	}
}

// Table writes a simple aligned table (or JSON/YAML of the row maps).
func (e *Encoder) Table(headers []string, rows [][]string) error {
	if e.Format == FormatJSON || e.Format == FormatYAML {
		out := make([]map[string]string, 0, len(rows))
		for _, row := range rows {
			m := make(map[string]string, len(headers))
			for i, h := range headers {
				if i < len(row) {
					m[h] = row[i]
				}
			}
			out = append(out, m)
		}
		return e.Encode(out)
	}

	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	headerStyle := lipgloss.NewStyle().Bold(true)
	var b strings.Builder
	for i, h := range headers {
		if i > 0 {
			b.WriteString("  ")
		}
		cell := pad(h, widths[i])
		if e.Color {
			cell = headerStyle.Render(cell)
		}
		b.WriteString(cell)
	}
	b.WriteByte('\n')
	for _, row := range rows {
		for i := range headers {
			if i > 0 {
				b.WriteString("  ")
			}
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			b.WriteString(pad(cell, widths[i]))
		}
		b.WriteByte('\n')
	}
	_, err := io.WriteString(e.W, b.String())
	return err
}

func pad(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(s))
}
