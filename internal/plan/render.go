// SPDX-License-Identifier: GPL-3.0-only

package plan

import "github.com/mminichino/nimbus/internal/output"

func RenderTable(enc *output.Encoder, p *Plan) error {
	headers := []string{"", "kind", "logical_id", "action", "reason"}
	var rows [][]string
	for _, a := range p.Actions {
		if a.Action == ActionNoop {
			continue
		}
		rows = append(rows, []string{a.Symbol(), a.Kind, a.LogicalID, string(a.Action), a.Reason})
	}
	if len(rows) == 0 {
		rows = [][]string{{" ", "—", "—", "noop", "no changes"}}
	}
	return enc.Table(headers, rows)
}
