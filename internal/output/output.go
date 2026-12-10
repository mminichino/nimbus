// SPDX-License-Identifier: GPL-3.0-only

package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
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

// Encode writes v using the configured format.
// For table output, slices of objects render as a multi-column table and single objects
// render as a FIELD/VALUE key-value table.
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
		return e.encodeTable(v)
	}
}

func (e *Encoder) encodeTable(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err
	}
	switch val := generic.(type) {
	case nil:
		_, err := io.WriteString(e.W, "(none)\n")
		return err
	case []any:
		if len(val) == 0 {
			_, err := io.WriteString(e.W, "(none)\n")
			return err
		}
		if _, isObj := val[0].(map[string]any); isObj {
			keySet := map[string]struct{}{}
			for _, item := range val {
				if m, ok := item.(map[string]any); ok {
					for k := range m {
						keySet[k] = struct{}{}
					}
				}
			}
			keys := make([]string, 0, len(keySet))
			for k := range keySet {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			headers := make([]string, len(keys))
			for i, k := range keys {
				headers[i] = strings.ToUpper(k)
			}
			rows := make([][]string, 0, len(val))
			for _, item := range val {
				row := make([]string, len(keys))
				if m, ok := item.(map[string]any); ok {
					for i, k := range keys {
						row[i] = formatCell(m[k])
					}
				}
				rows = append(rows, row)
			}
			return e.Table(headers, rows)
		}
		rows := make([][]string, 0, len(val))
		for _, item := range val {
			rows = append(rows, []string{formatCell(item)})
		}
		return e.Table([]string{"VALUE"}, rows)
	case map[string]any:
		if len(val) == 0 {
			_, err := io.WriteString(e.W, "(none)\n")
			return err
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		rows := make([][]string, 0, len(keys))
		for _, k := range keys {
			rows = append(rows, []string{k, formatCell(val[k])})
		}
		return e.Table([]string{"FIELD", "VALUE"}, rows)
	default:
		_, err := fmt.Fprintf(e.W, "%s\n", formatCell(val))
		return err
	}
}

func formatCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		s := string(b)
		if len(s) > 100 {
			return s[:97] + "..."
		}
		return s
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
