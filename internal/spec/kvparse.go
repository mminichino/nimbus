// SPDX-License-Identifier: GPL-3.0-only

package spec

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type ParseError struct {
	Input  string
	Column int
	Msg    string
}

func (e *ParseError) Error() string {
	if e.Column <= 0 || e.Column > len(e.Input) {
		return fmt.Sprintf("parse error: %s", e.Msg)
	}
	runeCol := utf8.RuneCountInString(e.Input[:e.Column-1]) + 1
	var b strings.Builder
	fmt.Fprintf(&b, "parse error at column %d: %s\n", runeCol, e.Msg)
	fmt.Fprintf(&b, "  %s\n", e.Input)
	fmt.Fprintf(&b, "  %s^", strings.Repeat(" ", runeCol-1))
	return b.String()
}

func parseKVList(input string, allowed map[string]struct{}) (map[string]string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, &ParseError{Input: input, Column: 1, Msg: "empty input"}
	}
	out := map[string]string{}
	i := 0
	for i < len(input) {
		for i < len(input) && input[i] == ',' {
			i++
		}
		if i >= len(input) {
			break
		}
		eq := strings.IndexByte(input[i:], '=')
		if eq < 0 {
			return nil, &ParseError{Input: input, Column: i + 1, Msg: "expected key=value"}
		}
		key := strings.TrimSpace(input[i : i+eq])
		if key == "" {
			return nil, &ParseError{Input: input, Column: i + 1, Msg: "empty key"}
		}
		i += eq + 1
		valStart := i
		for i < len(input) && input[i] != ',' {
			i++
		}
		val := strings.TrimSpace(input[valStart:i])
		if val == "" {
			return nil, &ParseError{Input: input, Column: valStart + 1, Msg: fmt.Sprintf("empty value for key %q", key)}
		}
		if allowed != nil {
			if _, ok := allowed[key]; !ok {
				return nil, &ParseError{Input: input, Column: valStart - len(key) - 1, Msg: fmt.Sprintf("unknown key %q", key)}
			}
		}
		if _, dup := out[key]; dup {
			return nil, &ParseError{Input: input, Column: valStart - len(key) - 1, Msg: fmt.Sprintf("duplicate key %q", key)}
		}
		out[key] = val
	}
	return out, nil
}
