// SPDX-License-Identifier: GPL-3.0-only

package action

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/secret"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

type localAgentExecutor struct {
	fsByNode   map[string]afero.Fs
	cmdsByNode map[string][]string
	failNode   string
	tmpDir     string
}

func (e *localAgentExecutor) RunBundle(ctx context.Context, node state.NodeRecord, bundle recipe.Bundle, secrets map[string]string, dryRun bool) (agent.RunReport, error) {
	if e.failNode == node.Name {
		return agent.RunReport{RunID: bundle.RunID, Success: false}, fmt.Errorf("simulated failure on %s", node.Name)
	}
	fs := e.fsByNode[node.Name]
	if fs == nil {
		fs = afero.NewMemMapFs()
		e.fsByNode[node.Name] = fs
	}
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			if opts.Name == "sh" && len(opts.Args) == 2 {
				e.cmdsByNode[node.Name] = append(e.cmdsByNode[node.Name], opts.Args[1])
				return "rev-42\n", "", 0, nil
			}
			if opts.Name == "systemctl" {
				return "active\n", "", 0, nil
			}
			return "", "", 0, nil
		},
	}
	var buf bytes.Buffer
	return agent.Run(ctx, agent.RunOptions{
		Bundle:     bundle,
		Facts:      facts.Facts{Init: "systemd", PkgManager: "apt", CPUCount: 8, OS: facts.OSInfo{ID: "ubuntu", Family: "debian"}},
		Deps:       agent.Deps{Runner: fake, FS: fs},
		Secrets:    secrets,
		DryRun:     dryRun,
		Events:     agent.NewEventWriter(&buf, true),
		ReportPath: filepath.Join(e.tmpDir, bundle.RunID+".json"),
		SkipLock:   true,
	})
}

func (e *localAgentExecutor) FetchFacts(_ context.Context, _ state.NodeRecord) (map[string]any, error) {
	return facts.Facts{CPUCount: 8, OS: facts.OSInfo{ID: "ubuntu", Family: "debian"}}.ToMap(), nil
}

func TestDeployAction_GateStepsSkipForceAndOnRemove(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := state.Open(ctx, state.OpenOptions{Dir: filepath.Join(tmp, "state")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	set := &spec.ResourceSet{
		Name:   "shop",
		Cloud:  spec.CloudFake,
		Region: "us-east-2",
		InstanceGroups: []spec.InstanceGroup{
			{Name: "db", Count: 2},
			{Name: "app", Count: 2},
		},
		Secrets: map[string]spec.SecretBinding{
			"dbPassword": {Nimbus: "db-pw"},
		},
	}

	secMgr := secret.NewManager(st)
	secMgr.KeyFilePath = filepath.Join(tmp, "master.key")
	_, err = secMgr.Set(ctx, "shop", "db-pw", "s3cr3t-value")
	require.NoError(t, err)

	// Seed 4 nodes: db-0, db-1, app-0, app-1. Start with app-1 NOT ok to test gate.
	nodes := []state.NodeRecord{
		{Name: "db-0", Group: "db", PrivateIP: "10.0.1.10", Zone: "us-east-2a", Init: &state.NodeInit{Status: "ok", AppliedRecipes: []string{"base@1.0.0"}}},
		{Name: "db-1", Group: "db", PrivateIP: "10.0.1.11", Zone: "us-east-2b", Init: &state.NodeInit{Status: "ok", AppliedRecipes: []string{"base@1.0.0"}}},
		{Name: "app-0", Group: "app", PrivateIP: "10.0.2.10", Zone: "us-east-2a", Init: &state.NodeInit{Status: "ok", AppliedRecipes: []string{"base@1.0.0"}}},
		{Name: "app-1", Group: "app", PrivateIP: "10.0.2.11", Zone: "us-east-2b", InitStatus: "pending"},
	}
	for _, n := range nodes {
		_, err := state.PutJSON(ctx, st, state.SetNodeKey("shop", n.Name), n, 0)
		require.NoError(t, err)
	}

	actionYAML := []byte(`apiVersion: nimbus.dev/v1alpha2
kind: DeployAction
metadata:
  name: app-rollout
  version: 1.0.0
spec:
  requires:
    - base@^1.0
  params:
    appVersion:
      type: string
      required: true
  secrets:
    dbPassword:
      required: true
  facts: refresh
  steps:
    - id: migrate
      on:
        groups: [db]
        select: first
      resources:
        - id: schema
          type: exec
          once: inputs
          register: migrate
          with:
            env:
              DB_PASSWORD: ${{ .secrets.dbPassword }}
            command: migrate --to ${{ .params.appVersion }}
    - id: configure
      on: group:app
      resources:
        - id: app-cfg
          type: file
          with:
            path: /etc/app.yaml
            content: |
              version: ${{ .params.appVersion }}
              schema: ${{ (index .steps.migrate.nodes 0).results.migrate.stdout | trim }}
              db0: ${{ .groups.db.first.privateIP }}
              workers: ${{ div .node.facts.cpuCount 2 | max 1 }}
    - id: health
      on: all
      resources:
        - id: ok
          type: exec
          with:
            command: check ${{ .node.name }}
  onRemove:
    steps:
      - id: drain
        on: primary
        resources:
          - id: remove-nodes
            type: exec
            with:
              command: drain ${{ join "," (ips .removed) }}
`)
	a, err := LoadAction(actionYAML)
	require.NoError(t, err)

	execMock := &localAgentExecutor{
		fsByNode:   map[string]afero.Fs{},
		cmdsByNode: map[string][]string{},
		tmpDir:     tmp,
	}
	runner := &Runner{
		Store:    st,
		Secrets:  secret.NewResolver(secMgr),
		Executor: execMock,
	}
	binding := spec.ActionBinding{
		Name:   "app-rollout",
		Params: map[string]any{"appVersion": "4.2.0"},
	}

	// 1. Gate blocks because app-1 is pending.
	recBlocked, err := runner.RunAction(ctx, set, binding, a, "", RunOptions{})
	require.NoError(t, err)
	require.Equal(t, "blocked", recBlocked.Status)
	require.NotEmpty(t, recBlocked.BlockedBy)

	// Mark app-1 ok with base@1.0.0.
	cur, rev, err := state.GetJSON[state.NodeRecord](ctx, st, state.SetNodeKey("shop", "app-1"))
	require.NoError(t, err)
	cur.Init = &state.NodeInit{Status: "ok", AppliedRecipes: []string{"base@1.0.0"}}
	_, err = state.PutJSON(ctx, st, state.SetNodeKey("shop", "app-1"), cur, rev)
	require.NoError(t, err)

	// 2. Full run succeeds: migrate on db-0 only, configure on app-0 & app-1, health on all 4.
	recOK, err := runner.RunAction(ctx, set, binding, a, "", RunOptions{})
	require.NoError(t, err)
	require.Equal(t, "ok", recOK.Status)
	require.Equal(t, []string{"migrate --to 4.2.0", "check db-0"}, execMock.cmdsByNode["db-0"])
	require.Equal(t, []string{"check db-1"}, execMock.cmdsByNode["db-1"])
	require.Equal(t, []string{"check app-0"}, execMock.cmdsByNode["app-0"])
	require.Equal(t, []string{"check app-1"}, execMock.cmdsByNode["app-1"])

	cfgApp0, err := afero.ReadFile(execMock.fsByNode["app-0"], "/etc/app.yaml")
	require.NoError(t, err)
	require.Contains(t, string(cfgApp0), "version: 4.2.0")
	require.Contains(t, string(cfgApp0), "schema: rev-42")
	require.Contains(t, string(cfgApp0), "db0: 10.0.1.10")
	require.Contains(t, string(cfgApp0), "workers: 4")

	// 3. Second run with unchanged hash skips.
	execMock.cmdsByNode = map[string][]string{}
	recSkip, err := runner.RunAction(ctx, set, binding, a, "", RunOptions{})
	require.NoError(t, err)
	require.Equal(t, "skipped", recSkip.Status)
	require.Empty(t, execMock.cmdsByNode)

	// 4. --force reruns (but migrate is still skipped by once: inputs since appVersion didn't change!).
	recForce, err := runner.RunAction(ctx, set, binding, a, "", RunOptions{Force: true})
	require.NoError(t, err)
	require.Equal(t, "ok", recForce.Status)
	require.Equal(t, []string{"check db-0"}, execMock.cmdsByNode["db-0"])

	// 5. onRemove hook runs before deleting app-1 with .removed = [app-1].
	require.NoError(t, runner.ImportToCatalog(ctx, a))
	set.Actions = []spec.ActionBinding{binding}
	execMock.cmdsByNode = map[string][]string{}
	require.NoError(t, runner.RunRemoveHooks(ctx, set, []string{"app-1"}, RunOptions{}))
	require.Equal(t, []string{"drain 10.0.2.11"}, execMock.cmdsByNode["db-0"])

	// 6. onRemove failure stops removal unless --force-remove is set.
	execMock.failNode = "db-0"
	err = runner.RunRemoveHooks(ctx, set, []string{"app-1"}, RunOptions{})
	require.ErrorContains(t, err, "--force-remove")
	require.NoError(t, runner.RunRemoveHooks(ctx, set, []string{"app-1"}, RunOptions{ForceRemove: true}))
}
