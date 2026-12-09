// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"
)

const (
	tmplDelimLeft  = "${{"
	tmplDelimRight = "}}"
)

// FuncMap returns the curated hermetic function set for v1alpha2 templates.
func FuncMap() template.FuncMap {
	return template.FuncMap{
		// Defaults and checks
		"default":  fnDefault,
		"required": fnRequired,
		"empty":    fnEmpty,
		"coalesce": fnCoalesce,
		"ternary":  fnTernary,
		"fail":     fnFail,

		// Strings
		"join":       fnJoin,
		"split":      fnSplit,
		"upper":      strings.ToUpper,
		"lower":      strings.ToLower,
		"trim":       strings.TrimSpace,
		"trimPrefix": func(prefix, s string) string { return strings.TrimPrefix(s, prefix) },
		"trimSuffix": func(suffix, s string) string { return strings.TrimSuffix(s, suffix) },
		"replace":    func(old, newStr, s string) string { return strings.ReplaceAll(s, old, newStr) },
		"contains":   func(substr, s string) bool { return strings.Contains(s, substr) },
		"hasPrefix":  func(prefix, s string) bool { return strings.HasPrefix(s, prefix) },
		"hasSuffix":  func(suffix, s string) bool { return strings.HasSuffix(s, suffix) },
		"printf":     fmt.Sprintf,
		"indent":     fnIndent,
		"nindent":    fnNindent,

		// Quoting and encoding
		"shellQuote": fnShellQuote,
		"quote":      fnQuote,
		"squote":     fnSquote,
		"toJson":     fnToJSON,
		"toYaml":     fnToYAML,
		"fromJson":   fnFromJSON,
		"fromYaml":   fnFromYAML,
		"b64enc":     func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
		"b64dec":     fnB64Dec,

		// Lists and maps
		"list":      fnList,
		"dict":      fnDict,
		"concat":    fnConcat,
		"first":     fnFirst,
		"last":      fnLast,
		"rest":      fnRest,
		"initial":   fnInitial,
		"uniq":      fnUniq,
		"sortAlpha": fnSortAlpha,
		"has":       fnHas,
		"hasKey":    fnHasKey,
		"keys":      fnKeys,
		"pluck":     fnPluck,

		// Nodes
		"where":     fnNodesWhere,
		"whereIn":   fnNodesWhereIn,
		"exclude":   fnNodesExclude,
		"ips":       fnNodesIPs,
		"publicIPs": fnNodesPublicIPs,
		"zones":     fnNodesZones,
		"byName":    fnNodesByName,

		// Numbers
		"add":      fnAdd,
		"sub":      fnSub,
		"mul":      fnMul,
		"div":      fnDiv,
		"mod":      fnMod,
		"max":      fnMax,
		"min":      fnMin,
		"atoi":     fnAtoi,
		"toString": fnToString,

		// Network
		"cidrHost":     fnCIDRHost,
		"cidrContains": fnCIDRContains,

		// Hashing
		"sha256sum": fnSHA256Sum,
	}
}

// RenderString expands a v1alpha2 ${{ }} template string in strict mode.
func RenderString(tmpl string, env map[string]any) (string, error) {
	if !strings.Contains(tmpl, tmplDelimLeft) {
		return tmpl, nil
	}
	t, err := template.New("nimbus").
		Delims(tmplDelimLeft, tmplDelimRight).
		Option("missingkey=error").
		Funcs(FuncMap()).
		Parse(tmpl)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, env); err != nil {
		return "", fmt.Errorf("execute template: %w", err)
	}
	return buf.String(), nil
}

// EvalExpr evaluates a bare pipeline expression and returns its native Go value.
func EvalExpr(expr string, env map[string]any) (any, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, nil
	}
	var captured any
	funcs := FuncMap()
	funcs["__nimbus_capture"] = func(v any) string {
		captured = v
		return ""
	}
	wrapped := tmplDelimLeft + " __nimbus_capture (" + expr + ") " + tmplDelimRight
	t, err := template.New("nimbus-expr").
		Delims(tmplDelimLeft, tmplDelimRight).
		Option("missingkey=error").
		Funcs(funcs).
		Parse(wrapped)
	if err != nil {
		return nil, fmt.Errorf("parse expression %q: %w", expr, err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, env); err != nil {
		return nil, fmt.Errorf("execute expression %q: %w", expr, err)
	}
	return captured, nil
}

// EvalBoolExpr evaluates a bare expression and converts its result to bool.
func EvalBoolExpr(expr string, env map[string]any) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil
	}
	val, err := EvalExpr(expr, env)
	if err != nil {
		return false, err
	}
	return isTruthy(val), nil
}

// RenderValue recursively renders any string scalar at any depth inside val.
// A string that is a single ${{ ... }} action preserves its native Go type.
func RenderValue(val any, env map[string]any) (any, error) {
	return renderValueAt(val, env, "")
}

// RenderValueInContext renders val and annotates errors with recipe/resource/field.
func RenderValueInContext(val any, env map[string]any, recipeName, resID, field string) (any, error) {
	out, err := renderValueAt(val, env, field)
	if err != nil {
		prefix := recipeName
		if resID != "" {
			if prefix != "" {
				prefix += "/" + resID
			} else {
				prefix = resID
			}
		}
		if prefix != "" {
			return nil, fmt.Errorf("%s: %w", prefix, err)
		}
		return nil, err
	}
	return out, nil
}

func renderValueAt(val any, env map[string]any, field string) (any, error) {
	switch v := val.(type) {
	case string:
		if !strings.Contains(v, tmplDelimLeft) {
			return v, nil
		}
		if inner, ok := singleActionExpr(v); ok {
			res, err := EvalExpr(inner, env)
			if err != nil {
				return nil, wrapFieldErr(field, err)
			}
			return res, nil
		}
		s, err := RenderString(v, env)
		if err != nil {
			return nil, wrapFieldErr(field, err)
		}
		return s, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			childField := k
			if field != "" {
				childField = field + "." + k
			}
			rendered, err := renderValueAt(item, env, childField)
			if err != nil {
				return nil, err
			}
			out[k] = rendered
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			childField := fmt.Sprintf("%s[%d]", field, i)
			rendered, err := renderValueAt(item, env, childField)
			if err != nil {
				return nil, err
			}
			out[i] = rendered
		}
		return out, nil
	case []string:
		out := make([]any, len(v))
		allStrings := true
		for i, item := range v {
			childField := fmt.Sprintf("%s[%d]", field, i)
			rendered, err := renderValueAt(item, env, childField)
			if err != nil {
				return nil, err
			}
			out[i] = rendered
			if _, ok := rendered.(string); !ok {
				allStrings = false
			}
		}
		if allStrings {
			strOut := make([]string, len(out))
			for i, item := range out {
				strOut[i] = item.(string)
			}
			return strOut, nil
		}
		return out, nil
	default:
		return val, nil
	}
}

func wrapFieldErr(field string, err error) error {
	if field == "" {
		return err
	}
	return fmt.Errorf("%s: %w", field, err)
}

// singleActionExpr returns the inner pipeline if s is exactly one ${{ ... }} action
// (and not a control keyword like if/range/with/define/template/block/end).
func singleActionExpr(s string) (string, bool) {
	trim := strings.TrimSpace(s)
	if !strings.HasPrefix(trim, tmplDelimLeft) || !strings.HasSuffix(trim, tmplDelimRight) {
		return "", false
	}
	inner := trim[len(tmplDelimLeft) : len(trim)-len(tmplDelimRight)]
	if strings.Contains(inner, tmplDelimLeft) || strings.Contains(inner, tmplDelimRight) {
		return "", false
	}
	inner = strings.TrimPrefix(inner, "-")
	inner = strings.TrimSuffix(inner, "-")
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return "", false
	}
	firstWord := inner
	if idx := strings.IndexAny(inner, " \t\n("); idx >= 0 {
		firstWord = inner[:idx]
	}
	switch firstWord {
	case "if", "else", "end", "range", "with", "define", "template", "block", "/*":
		return "", false
	}
	return inner, true
}

// ParseTemplateCheck validates template syntax and function names without executing.
func ParseTemplateCheck(tmpl string) error {
	if !strings.Contains(tmpl, tmplDelimLeft) {
		return nil
	}
	_, err := template.New("check").
		Delims(tmplDelimLeft, tmplDelimRight).
		Funcs(FuncMap()).
		Parse(tmpl)
	return err
}

// ParseExprCheck validates a bare expression without executing.
func ParseExprCheck(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil
	}
	funcs := FuncMap()
	funcs["__nimbus_capture"] = func(_ any) string { return "" }
	wrapped := tmplDelimLeft + " __nimbus_capture (" + expr + ") " + tmplDelimRight
	_, err := template.New("check-expr").
		Delims(tmplDelimLeft, tmplDelimRight).
		Funcs(funcs).
		Parse(wrapped)
	return err
}

// ReferencesRuntimeState reports whether a value or expression references .results or .changed.
func ReferencesRuntimeState(val any) bool {
	switch v := val.(type) {
	case string:
		return strings.Contains(v, ".results") || strings.Contains(v, ".changed")
	case map[string]any:
		for _, item := range v {
			if ReferencesRuntimeState(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if ReferencesRuntimeState(item) {
				return true
			}
		}
	case []string:
		for _, item := range v {
			if ReferencesRuntimeState(item) {
				return true
			}
		}
	}
	return false
}

// --- Function implementations ---

func fnEmpty(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Bool:
		return !rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() == 0
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	default:
		return false
	}
}

func isTruthy(v any) bool {
	return !fnEmpty(v)
}

func fnDefault(def any, given ...any) any {
	if len(given) == 0 || fnEmpty(given[0]) {
		return def
	}
	return given[0]
}

func fnRequired(msg string, val any) (any, error) {
	if fnEmpty(val) {
		if msg == "" {
			msg = "required value is empty"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return val, nil
}

func fnCoalesce(vals ...any) any {
	for _, v := range vals {
		if !fnEmpty(v) {
			return v
		}
	}
	return nil
}

func fnTernary(tVal, fVal any, cond bool) any {
	if cond {
		return tVal
	}
	return fVal
}

func fnFail(msg string) (string, error) {
	return "", fmt.Errorf("%s", msg)
}

func fnJoin(sep string, v any) string {
	strs := toStringSlice(v)
	return strings.Join(strs, sep)
}

func fnSplit(sep, s string) []string {
	return strings.Split(s, sep)
}

func fnIndent(spaces int, s string) string {
	if spaces <= 0 {
		return s
	}
	pad := strings.Repeat(" ", spaces)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}

func fnNindent(spaces int, s string) string {
	return "\n" + fnIndent(spaces, s)
}

func fnShellQuote(v any) string {
	s := fnToString(v)
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func fnQuote(vals ...any) string {
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		parts = append(parts, fmt.Sprintf("%q", fnToString(v)))
	}
	return strings.Join(parts, " ")
}

func fnSquote(vals ...any) string {
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		parts = append(parts, "'"+fnToString(v)+"'")
	}
	return strings.Join(parts, " ")
}

func fnToJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func fnToYAML(v any) (string, error) {
	b, err := yaml.Marshal(v)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

func fnFromJSON(s string) (any, error) {
	var out any
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func fnFromYAML(s string) (any, error) {
	var out any
	if err := yaml.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func fnB64Dec(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func fnList(vals ...any) []any {
	if vals == nil {
		return []any{}
	}
	return vals
}

func fnDict(kvs ...any) (map[string]any, error) {
	if len(kvs)%2 != 0 {
		return nil, fmt.Errorf("dict requires an even number of arguments")
	}
	out := make(map[string]any, len(kvs)/2)
	for i := 0; i < len(kvs); i += 2 {
		out[fnToString(kvs[i])] = kvs[i+1]
	}
	return out, nil
}

func fnConcat(lists ...any) []any {
	var out []any
	for _, l := range lists {
		out = append(out, toAnySlice(l)...)
	}
	if out == nil {
		return []any{}
	}
	return out
}

func fnFirst(list any) any {
	s := toAnySlice(list)
	if len(s) == 0 {
		return nil
	}
	return s[0]
}

func fnLast(list any) any {
	s := toAnySlice(list)
	if len(s) == 0 {
		return nil
	}
	return s[len(s)-1]
}

func fnRest(list any) []any {
	s := toAnySlice(list)
	if len(s) <= 1 {
		return []any{}
	}
	return s[1:]
}

func fnInitial(list any) []any {
	s := toAnySlice(list)
	if len(s) <= 1 {
		return []any{}
	}
	return s[:len(s)-1]
}

func fnUniq(list any) []any {
	s := toAnySlice(list)
	out := make([]any, 0, len(s))
	for _, item := range s {
		found := false
		for _, existing := range out {
			if reflect.DeepEqual(existing, item) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, item)
		}
	}
	return out
}

func fnSortAlpha(list any) []string {
	s := toStringSlice(list)
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func fnHas(needle any, haystack any) bool {
	for _, item := range toAnySlice(haystack) {
		if reflect.DeepEqual(item, needle) || fnToString(item) == fnToString(needle) {
			return true
		}
	}
	return false
}

func fnHasKey(m any, key string) bool {
	if m == nil {
		return false
	}
	rv := reflect.ValueOf(m)
	if rv.Kind() != reflect.Map {
		return false
	}
	val := rv.MapIndex(reflect.ValueOf(key))
	return val.IsValid()
}

func fnKeys(ms ...any) []string {
	seen := map[string]struct{}{}
	for _, m := range ms {
		if m == nil {
			continue
		}
		rv := reflect.ValueOf(m)
		if rv.Kind() != reflect.Map {
			continue
		}
		for _, k := range rv.MapKeys() {
			seen[fnToString(k.Interface())] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func fnPluck(key string, ms ...any) []any {
	var out []any
	for _, arg := range ms {
		if arg == nil {
			continue
		}
		rv := reflect.ValueOf(arg)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			for i := 0; i < rv.Len(); i++ {
				if val, ok := mapOrFieldLookup(rv.Index(i).Interface(), key); ok {
					out = append(out, val)
				}
			}
			continue
		}
		if val, ok := mapOrFieldLookup(arg, key); ok {
			out = append(out, val)
		}
	}
	if out == nil {
		return []any{}
	}
	return out
}

// --- Node helper functions ---

func fnNodesWhere(nodes any, field string, want any) []any {
	items := toAnySlice(nodes)
	out := make([]any, 0, len(items))
	for _, n := range items {
		val, ok := mapOrFieldLookup(n, field)
		if ok && (reflect.DeepEqual(val, want) || fnToString(val) == fnToString(want)) {
			out = append(out, n)
		}
	}
	return out
}

func fnNodesWhereIn(nodes any, field string, wants any) []any {
	items := toAnySlice(nodes)
	wantList := toAnySlice(wants)
	out := make([]any, 0, len(items))
	for _, n := range items {
		val, ok := mapOrFieldLookup(n, field)
		if !ok {
			continue
		}
		for _, w := range wantList {
			if reflect.DeepEqual(val, w) || fnToString(val) == fnToString(w) {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

func fnNodesExclude(nodes any, target any) []any {
	items := toAnySlice(nodes)
	targetName := nodeNameOf(target)
	out := make([]any, 0, len(items))
	for _, n := range items {
		if targetName != "" && nodeNameOf(n) == targetName {
			continue
		}
		if reflect.DeepEqual(n, target) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func fnNodesIPs(nodes any) []string {
	items := toAnySlice(nodes)
	out := make([]string, 0, len(items))
	for _, n := range items {
		if v, ok := mapOrFieldLookup(n, "privateIP"); ok && fnToString(v) != "" {
			out = append(out, fnToString(v))
		}
	}
	return out
}

func fnNodesPublicIPs(nodes any) []string {
	items := toAnySlice(nodes)
	out := make([]string, 0, len(items))
	for _, n := range items {
		if v, ok := mapOrFieldLookup(n, "publicIP"); ok && fnToString(v) != "" {
			out = append(out, fnToString(v))
		}
	}
	return out
}

func fnNodesZones(nodes any) []string {
	items := toAnySlice(nodes)
	seen := map[string]struct{}{}
	out := make([]string, 0, len(items))
	for _, n := range items {
		if v, ok := mapOrFieldLookup(n, "zone"); ok {
			z := fnToString(v)
			if z != "" {
				if _, dup := seen[z]; !dup {
					seen[z] = struct{}{}
					out = append(out, z)
				}
			}
		}
	}
	return out
}

func fnNodesByName(nodes any, name string) any {
	for _, n := range toAnySlice(nodes) {
		if nodeNameOf(n) == name {
			return n
		}
	}
	return nil
}

func nodeNameOf(n any) string {
	if s, ok := n.(string); ok {
		return s
	}
	if v, ok := mapOrFieldLookup(n, "name"); ok {
		return fnToString(v)
	}
	return ""
}

// --- Number functions ---

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int8:
		return int64(n)
	case int16:
		return int64(n)
	case int32:
		return int64(n)
	case int64:
		return n
	case uint:
		return int64(n)
	case uint8:
		return int64(n)
	case uint16:
		return int64(n)
	case uint32:
		return int64(n)
	case uint64:
		return int64(n)
	case float32:
		return int64(n)
	case float64:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return i
	default:
		return 0
	}
}

func fnAdd(nums ...any) int64 {
	var sum int64
	for _, n := range nums {
		sum += toInt64(n)
	}
	return sum
}

func fnSub(a, b any) int64 { return toInt64(a) - toInt64(b) }

func fnMul(a any, rest ...any) int64 {
	prod := toInt64(a)
	for _, n := range rest {
		prod *= toInt64(n)
	}
	return prod
}

func fnDiv(a, b any) (int64, error) {
	bv := toInt64(b)
	if bv == 0 {
		return 0, fmt.Errorf("division by zero")
	}
	return toInt64(a) / bv, nil
}

func fnMod(a, b any) (int64, error) {
	bv := toInt64(b)
	if bv == 0 {
		return 0, fmt.Errorf("modulo by zero")
	}
	return toInt64(a) % bv, nil
}

func fnMax(a any, rest ...any) int64 {
	m := toInt64(a)
	for _, n := range rest {
		if v := toInt64(n); v > m {
			m = v
		}
	}
	return m
}

func fnMin(a any, rest ...any) int64 {
	m := toInt64(a)
	for _, n := range rest {
		if v := toInt64(n); v < m {
			m = v
		}
	}
	return m
}

func fnAtoi(s string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(s))
}

func fnToString(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	case fmt.Stringer:
		return s.String()
	default:
		return fmt.Sprint(v)
	}
}

// --- Network functions ---

func fnCIDRHost(cidr string, hostNum int) (string, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return "", fmt.Errorf("cidrHost: invalid cidr %q: %w", cidr, err)
	}
	addr := prefix.Masked().Addr()
	if !addr.Is4() {
		return "", fmt.Errorf("cidrHost: only IPv4 supported, got %q", cidr)
	}
	b := addr.As4()
	base := binary.BigEndian.Uint32(b[:])
	hostBits := 32 - prefix.Bits()
	var maxHosts uint64 = 1 << uint(hostBits)
	var offset uint64
	if hostNum >= 0 {
		offset = uint64(hostNum)
	} else {
		if uint64(-hostNum) > maxHosts {
			return "", fmt.Errorf("cidrHost: host index %d out of range for %s", hostNum, cidr)
		}
		offset = maxHosts - uint64(-hostNum)
	}
	if offset >= maxHosts {
		return "", fmt.Errorf("cidrHost: host index %d out of range for %s", hostNum, cidr)
	}
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], base+uint32(offset))
	return netip.AddrFrom4(out).String(), nil
}

func fnCIDRContains(cidr, ipStr string) (bool, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return false, fmt.Errorf("cidrContains: invalid cidr %q: %w", cidr, err)
	}
	addr, err := netip.ParseAddr(ipStr)
	if err != nil {
		return false, fmt.Errorf("cidrContains: invalid ip %q: %w", ipStr, err)
	}
	return prefix.Contains(addr), nil
}

// --- Hashing ---

func fnSHA256Sum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// --- Helpers ---

func toAnySlice(v any) []any {
	if v == nil {
		return nil
	}
	if s, ok := v.([]any); ok {
		return s
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return []any{v}
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

func toStringSlice(v any) []string {
	if v == nil {
		return nil
	}
	if s, ok := v.([]string); ok {
		return s
	}
	items := toAnySlice(v)
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = fnToString(it)
	}
	return out
}

func mapOrFieldLookup(obj any, key string) (any, bool) {
	if obj == nil {
		return nil, false
	}
	if m, ok := obj.(map[string]any); ok {
		v, exists := m[key]
		return v, exists
	}
	rv := reflect.ValueOf(obj)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		val := rv.MapIndex(reflect.ValueOf(key))
		if val.IsValid() {
			return val.Interface(), true
		}
		return nil, false
	case reflect.Struct:
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			if !f.IsExported() {
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")[0]
			if tag == key || strings.EqualFold(f.Name, key) {
				return rv.Field(i).Interface(), true
			}
		}
	}
	return nil, false
}

// CloneEnv makes a shallow copy of a template environment map.
func CloneEnv(env map[string]any) map[string]any {
	out := make(map[string]any, len(env)+2)
	maps.Copy(out, env)
	return out
}
