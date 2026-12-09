// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTemplateFunctions(t *testing.T) {
	nodes := []map[string]any{
		{"name": "db-0", "group": "db", "privateIP": "10.0.1.10", "publicIP": "1.2.3.10", "zone": "us-east-2a"},
		{"name": "db-1", "group": "db", "privateIP": "10.0.1.11", "publicIP": "1.2.3.11", "zone": "us-east-2b"},
		{"name": "app-0", "group": "app", "privateIP": "10.0.2.10", "publicIP": "1.2.3.20", "zone": "us-east-2a"},
	}
	env := map[string]any{
		"nodes":   nodes,
		"primary": nodes[0],
		"params": map[string]any{
			"empty": "",
			"val":   "hello",
			"nums":  []any{"b", "a", "a"},
			"m":     map[string]any{"k1": "v1", "k2": "v2"},
			"cpu":   8,
		},
	}

	cases := []struct {
		name string
		tmpl string
		want string
	}{
		// Defaults and checks
		{"default_empty", `${{ default "fb" .params.empty }}`, "fb"},
		{"default_set", `${{ default "fb" .params.val }}`, "hello"},
		{"required_ok", `${{ required "need val" .params.val }}`, "hello"},
		{"empty_true", `${{ empty .params.empty }}`, "true"},
		{"empty_false", `${{ empty .params.val }}`, "false"},
		{"coalesce", `${{ coalesce "" nil .params.val "x" }}`, "hello"},
		{"ternary_t", `${{ ternary "yes" "no" true }}`, "yes"},
		{"ternary_f", `${{ ternary "yes" "no" false }}`, "no"},

		// Strings
		{"join", `${{ join "," (list "a" "b" "c") }}`, "a,b,c"},
		{"split", `${{ index (split "," "a,b,c") 1 }}`, "b"},
		{"upper", `${{ upper "abc" }}`, "ABC"},
		{"lower", `${{ lower "ABC" }}`, "abc"},
		{"trim", `${{ trim "  hi  " }}`, "hi"},
		{"trimPrefix", `${{ trimPrefix "v" "v1.2.3" }}`, "1.2.3"},
		{"trimSuffix", `${{ trimSuffix ".tar.gz" "app.tar.gz" }}`, "app"},
		{"replace", `${{ replace "-" "_" "a-b-c" }}`, "a_b_c"},
		{"contains", `${{ contains "ell" "hello" }}`, "true"},
		{"hasPrefix", `${{ hasPrefix "he" "hello" }}`, "true"},
		{"hasSuffix", `${{ hasSuffix "lo" "hello" }}`, "true"},
		{"printf", `${{ printf "%s:%d" "host" 8080 }}`, "host:8080"},
		{"indent", `${{ indent 2 "a\nb" }}`, "  a\n  b"},
		{"nindent", `${{ nindent 2 "a" }}`, "\n  a"},

		// Quoting and encoding
		{"shellQuote", `${{ shellQuote "it's ok" }}`, `'it'\''s ok'`},
		{"quote", `${{ quote "hi" }}`, `"hi"`},
		{"squote", `${{ squote "hi" }}`, `'hi'`},
		{"toJson", `${{ toJson (list "a" "b") }}`, `["a","b"]`},
		{"fromJson", `${{ index (fromJson "{\"a\":\"b\"}") "a" }}`, "b"},
		{"toYaml", `${{ toYaml (dict "a" "b") }}`, "a: b"},
		{"fromYaml", `${{ index (fromYaml "a: b") "a" }}`, "b"},
		{"b64enc", `${{ b64enc "hello" }}`, "aGVsbG8="},
		{"b64dec", `${{ b64dec "aGVsbG8=" }}`, "hello"},

		// Lists and maps
		{"concat", `${{ join "," (concat (list "a") (list "b" "c")) }}`, "a,b,c"},
		{"first", `${{ first (list "x" "y") }}`, "x"},
		{"last", `${{ last (list "x" "y") }}`, "y"},
		{"rest", `${{ join "," (rest (list "x" "y" "z")) }}`, "y,z"},
		{"initial", `${{ join "," (initial (list "x" "y" "z")) }}`, "x,y"},
		{"uniq", `${{ join "," (uniq .params.nums) }}`, "b,a"},
		{"sortAlpha", `${{ join "," (sortAlpha .params.nums) }}`, "a,a,b"},
		{"has", `${{ has "a" .params.nums }}`, "true"},
		{"hasKey", `${{ hasKey .params.m "k1" }}`, "true"},
		{"keys", `${{ join "," (keys .params.m) }}`, "k1,k2"},
		{"pluck", `${{ join "," (pluck "name" .nodes) }}`, "db-0,db-1,app-0"},

		// Nodes
		{"where", `${{ join "," (ips (where .nodes "group" "db")) }}`, "10.0.1.10,10.0.1.11"},
		{"whereIn", `${{ len (whereIn .nodes "zone" (list "us-east-2a")) }}`, "2"},
		{"exclude", `${{ join "," (ips (exclude .nodes .primary)) }}`, "10.0.1.11,10.0.2.10"},
		{"publicIPs", `${{ join "," (publicIPs .nodes) }}`, "1.2.3.10,1.2.3.11,1.2.3.20"},
		{"zones", `${{ join "," (zones .nodes) }}`, "us-east-2a,us-east-2b"},
		{"byName", `${{ (byName .nodes "app-0").privateIP }}`, "10.0.2.10"},

		// Numbers
		{"add", `${{ add 1 2 3 }}`, "6"},
		{"sub", `${{ sub 10 3 }}`, "7"},
		{"mul", `${{ mul 3 4 }}`, "12"},
		{"div", `${{ div .params.cpu 2 | max 1 }}`, "4"},
		{"mod", `${{ mod 10 3 }}`, "1"},
		{"min", `${{ min 5 2 9 }}`, "2"},
		{"atoi", `${{ add (atoi "41") 1 }}`, "42"},
		{"toString", `${{ toString 123 }}`, "123"},

		// Network
		{"cidrHost", `${{ cidrHost "10.0.0.0/16" 5 }}`, "10.0.0.5"},
		{"cidrContains", `${{ cidrContains "10.0.0.0/16" "10.0.1.5" }}`, "true"},

		// Hashing
		{"sha256sum", `${{ sha256sum "abc" }}`, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},

		// Shell variables pass through untouched
		{"shell_passthrough", `echo ${HOME} $USER ${{ .params.val }}`, `echo ${HOME} $USER hello`},
		{"literal_delim", `${{ "${{" }}`, `${{`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RenderString(tc.tmpl, env)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	_, err := RenderString(`${{ required "must set" "" }}`, env)
	require.ErrorContains(t, err, "must set")

	_, err = RenderString(`${{ fail "boom" }}`, env)
	require.ErrorContains(t, err, "boom")
}

func TestNativeValuePreservation(t *testing.T) {
	env := map[string]any{
		"params": map[string]any{
			"packages": []any{"curl", "jq"},
			"count":    4,
		},
	}
	v, err := RenderValue(`${{ concat (list "wget") .params.packages }}`, env)
	require.NoError(t, err)
	list, ok := v.([]any)
	require.True(t, ok, "expected []any, got %T", v)
	require.Equal(t, []any{"wget", "curl", "jq"}, list)

	n, err := RenderValue(`${{ .params.count }}`, env)
	require.NoError(t, err)
	require.Equal(t, 4, n)
}

func TestStrictModeErrorNamesContext(t *testing.T) {
	env := map[string]any{
		"groups": map[string]any{},
	}
	_, err := RenderValueInContext(map[string]any{
		"content": "host: ${{ .groups.db.first.privateIP }}",
	}, env, "app-rollout", "configure", "with")
	require.Error(t, err)
	require.Contains(t, err.Error(), "app-rollout/configure")
	require.Contains(t, err.Error(), "with.content")
	require.Contains(t, err.Error(), "db")
}

func TestExpandLoop(t *testing.T) {
	env := map[string]any{
		"others": []map[string]any{
			{"name": "node-1", "privateIP": "10.0.0.2"},
			{"name": "node-2", "privateIP": "10.0.0.3"},
		},
	}
	spec := ResourceSpec{
		ID:   "join",
		Type: "exec",
		Loop: ".others",
		With: map[string]any{"command": "join ${{ .item.privateIP }}"},
	}
	items, err := ExpandLoop(spec, env, "cb")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "join[node-1]", items[0].Spec.ID)
	require.Equal(t, "join[node-2]", items[1].Spec.ID)
	require.Equal(t, true, items[0].LoopEnv["loop"].(map[string]any)["first"])
	require.Equal(t, true, items[1].LoopEnv["loop"].(map[string]any)["last"])

	// Empty loop returns empty slice without error
	emptySpec := ResourceSpec{ID: "noop", Type: "exec", Loop: "list", With: map[string]any{}}
	emptyItems, err := ExpandLoop(emptySpec, env, "cb")
	require.NoError(t, err)
	require.Empty(t, emptyItems)
}

func TestLintFlowCollections(t *testing.T) {
	bad := []byte("with:\n  names: [wget, ${{ .params.pkg }}]\n")
	err := LintFlowCollections(bad)
	require.Error(t, err)
	require.Contains(t, err.Error(), "line 2")

	good := []byte("with:\n  names:\n    - wget\n    - ${{ .params.pkg }}\n")
	require.NoError(t, LintFlowCollections(good))
}

func TestValidateV1Alpha2Recipe(t *testing.T) {
	raw := []byte(`apiVersion: nimbus.dev/v1alpha2
kind: NodeRecipe
metadata:
  name: cb-prep
  version: 1.0.0
spec:
  params:
    ver:
      type: string
      required: true
  resources:
    - id: check
      type: assert
      with:
        that: eq .facts.os.family "debian"
        message: bad os
    - id: run
      type: exec
      once: true
      with:
        command: echo ${{ .secrets.pw }}
`)
	r, err := LoadRecipe(raw)
	require.NoError(t, err)
	require.NoError(t, ValidateRecipe(r))
	require.Equal(t, OnceTrue, r.Spec.Resources[1].Once)

	warns := LintSecretWarnings(r.Metadata.Name, r.Spec.Resources)
	require.Len(t, warns, 1)
	require.Contains(t, warns[0].Message, "env")
}
