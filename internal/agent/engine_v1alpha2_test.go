// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
)

func TestEngineV1Alpha2_LoopsHandlersOnceRegister(t *testing.T) {
	ctx := context.Background()
	fs := afero.NewMemMapFs()
	tmpDir := t.TempDir()

	var executed []string
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			if opts.Name == "systemctl" && len(opts.Args) >= 1 && opts.Args[0] == "restart" {
				executed = append(executed, "restart:"+opts.Args[1])
				return "", "", 0, nil
			}
			if opts.Name == "systemctl" {
				return "active\n", "", 0, nil
			}
			if opts.Name == "sh" && len(opts.Args) == 2 {
				executed = append(executed, opts.Args[1])
				return "out:" + opts.Args[1], "", 0, nil
			}
			return "", "", 0, nil
		},
	}

	rawRecipe := []byte(`apiVersion: nimbus.dev/v1alpha2
kind: NodeRecipe
metadata:
  name: demo
  version: 1.0.0
spec:
  params:
    ver:
      type: string
      required: true
  resources:
    - id: cfg
      type: file
      notify: [restart-app]
      with:
        path: /etc/app.conf
        content: version=${{ .params.ver }}
    - id: join
      type: exec
      once: true
      loop: .others
      with:
        command: join ${{ .item.privateIP }}
    - id: rebalance
      type: exec
      requires: [join]
      when: .changed.join
      register: rebal
      with:
        command: rebalance
    - id: restart-app
      type: service
      handler: true
      with:
        name: app
        state: restarted
`)
	r, err := recipe.LoadRecipe(rawRecipe)
	require.NoError(t, err)

	bundle := recipe.Bundle{
		RunID:  "run-1",
		Params: map[string]any{"ver": "1.2.3"},
		Node:   recipe.NodeContext{Name: "n0", InstanceID: "i-0", PrivateIP: "10.0.0.1"},
		Others: []recipe.NodeContext{
			{Name: "n1", PrivateIP: "10.0.0.2"},
			{Name: "n2", PrivateIP: "10.0.0.3"},
		},
		Recipes: []recipe.Recipe{r},
	}

	f := facts.Facts{Init: "systemd", PkgManager: "apt", OS: facts.OSInfo{ID: "ubuntu", Family: "debian"}}
	var eventBuf bytes.Buffer
	rep1, err := Run(ctx, RunOptions{
		Bundle:     bundle,
		Facts:      f,
		Deps:       Deps{Runner: fake, FS: fs},
		Events:     NewEventWriter(&eventBuf, true),
		ReportPath: filepath.Join(tmpDir, "r1.json"),
		OnceDir:    "/once",
		SkipLock:   true,
	})
	require.NoError(t, err)
	require.True(t, rep1.Success)
	// First run: cfg changed -> notified restart-app once; join[n1] and join[n2] ran -> rebalance ran.
	require.Contains(t, executed, "join 10.0.0.2")
	require.Contains(t, executed, "join 10.0.0.3")
	require.Contains(t, executed, "rebalance")
	require.Contains(t, executed, "restart:app")
	require.Equal(t, "out:rebalance", rep1.Results["rebal"].Stdout)

	// Second run: cfg unchanged (no handler!), join skipped by once, rebalance skipped because .changed.join is false!
	executed = nil
	rep2, err := Run(ctx, RunOptions{
		Bundle:     bundle,
		Facts:      f,
		Deps:       Deps{Runner: fake, FS: fs},
		Events:     NewEventWriter(&eventBuf, true),
		ReportPath: filepath.Join(tmpDir, "r2.json"),
		OnceDir:    "/once",
		SkipLock:   true,
	})
	require.NoError(t, err)
	require.True(t, rep2.Success)
	require.Equal(t, 0, rep2.Changed)
	require.Empty(t, executed)
}
