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

func TestEngineV1Alpha2_PathPrependFactsEnvAndDiskMount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/dev/sdb", nil, 0o600))
	require.NoError(t, afero.WriteFile(fs, "/proc/mounts", []byte("/dev/sda1 / ext4 rw 0 0\n"), 0o644))
	require.NoError(t, afero.WriteFile(fs, "/etc/fstab", []byte("UUID=root / ext4 defaults 0 1\n"), 0o644))

	var capturedPrepend []string
	var capturedEcho string
	formatted := false
	mounted := false
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			switch opts.Name {
			case "sh":
				if len(opts.Args) >= 2 && opts.Args[0] == "-c" {
					capturedPrepend = append([]string(nil), opts.PathPrepend...)
					capturedEcho = opts.Args[1]
				}
				return "ok", "", 0, nil
			case "blkid":
				if !formatted {
					return "", "", 2, nil
				}
				if len(opts.Args) > 0 && opts.Args[len(opts.Args)-2] == "TYPE" {
					return "ext4\n", "", 0, nil
				}
				return "aaaa-bbbb\n", "", 0, nil
			case "parted":
				_ = afero.WriteFile(fs, "/dev/sdb1", nil, 0o600)
				return "", "", 0, nil
			case "mkfs.ext4":
				formatted = true
				return "", "", 0, nil
			case "mountpoint":
				if mounted {
					return "", "", 0, nil
				}
				return "", "", 1, nil
			case "mount":
				mounted = true
				return "", "", 0, nil
			default:
				return "", "", 0, nil
			}
		},
	}

	b := recipe.Bundle{
		RunID: "run-v020",
		Recipes: []recipe.Recipe{
			{
				APIVersion: recipe.APIVersionV1Alpha2,
				Kind:       recipe.KindNodeRecipe,
				Metadata:   recipe.RecipeMeta{Name: "prep", Version: "0.2.0"},
				Spec: recipe.RecipeSpec{
					PathPrepend: []string{"/opt/couchbase/bin"},
					Resources: []recipe.ResourceSpec{
						{
							ID:   "check-env",
							Type: "exec",
							With: map[string]any{
								"command": "echo ${{ .facts.env.PATH }}",
							},
						},
						{
							ID:   "data0",
							Type: "disk",
							With: map[string]any{
								"device": "/dev/sdb",
								"fsType": "ext4",
							},
						},
						{
							ID:   "mount0",
							Type: "mount",
							With: map[string]any{
								"source": "disk:data0",
								"path":   "/data",
							},
						},
					},
				},
			},
		},
	}

	f := facts.Facts{
		OS:  facts.OSInfo{ID: "ubuntu", Family: "debian", Major: 24},
		Env: map[string]string{"PATH": "/usr/local/bin:/usr/bin:/snap/bin"},
	}
	var evBuf bytes.Buffer
	rep, err := Run(ctx, RunOptions{
		Bundle:     b,
		Facts:      f,
		Deps:       Deps{Runner: fake, FS: fs},
		Events:     NewEventWriter(&evBuf, true),
		ReportPath: filepath.Join(t.TempDir(), "rep.json"),
		SkipLock:   true,
	})
	require.NoError(t, err)
	require.True(t, rep.Success)
	require.Equal(t, []string{"/opt/couchbase/bin"}, capturedPrepend)
	require.Equal(t, "echo /usr/local/bin:/usr/bin:/snap/bin", capturedEcho)
	fstab, err := afero.ReadFile(fs, "/etc/fstab")
	require.NoError(t, err)
	require.Contains(t, string(fstab), "UUID=aaaa-bbbb /data ext4 defaults,nofail 0 2")
}
