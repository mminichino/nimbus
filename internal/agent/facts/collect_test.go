// SPDX-License-Identifier: GPL-3.0-only

package facts_test

import (
	"io/fs"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/facts"
)

type fakeDirEntry struct{ name string }

func (d fakeDirEntry) Name() string               { return d.name }
func (d fakeDirEntry) IsDir() bool                { return true }
func (d fakeDirEntry) Type() fs.FileMode          { return fs.ModeDir }
func (d fakeDirEntry) Info() (fs.FileInfo, error) { return nil, nil }

func TestCollectorEnvMountsAndBlockDevices(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"/etc/os-release":                  "ID=ubuntu\nVERSION_ID=\"24.04\"\n",
		"/proc/meminfo":                    "MemTotal:       16384000 kB\n",
		"/proc/mounts":                     "/dev/nvme0n1p1 / ext4 rw 0 0\n/dev/nvme1n1p1 /data ext4 rw 0 0\n",
		"/sys/block/nvme0n1/size":          "268435456\n",
		"/sys/block/nvme0n1/device/serial": "vol000000root\n",
		"/sys/block/nvme1n1/size":          "209715200\n",
		"/sys/block/nvme1n1/device/serial": "vol0123456789abcdef\n",
	}
	env := map[string]string{
		"PATH":      "/usr/local/bin:/usr/bin:/snap/bin",
		"LANG":      "en_US.UTF-8",
		"SECRET_PW": "must-not-leak",
	}

	c := facts.Collector{
		ReadFile: func(p string) ([]byte, error) {
			v, ok := files[p]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(v), nil
		},
		ReadDir: func(p string) ([]os.DirEntry, error) {
			if p == "/sys/block" {
				return []os.DirEntry{
					fakeDirEntry{name: "loop0"},
					fakeDirEntry{name: "nvme0n1"},
					fakeDirEntry{name: "nvme1n1"},
				}, nil
			}
			return nil, os.ErrNotExist
		},
		LookPath: func(bin string) (string, error) {
			if bin == "apt-get" {
				return "/usr/bin/apt-get", nil
			}
			return "", os.ErrNotExist
		},
		Stat: func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		Getenv: func(k string) string {
			return env[k]
		},
	}

	f, err := c.Collect()
	require.NoError(t, err)
	require.Equal(t, "/usr/local/bin:/usr/bin:/snap/bin", f.Env["PATH"])
	require.Equal(t, "en_US.UTF-8", f.Env["LANG"])
	require.NotContains(t, f.Env, "SECRET_PW", "allowlist must not leak arbitrary host env vars")
	require.Equal(t, []string{"/", "/data"}, f.Mounts)
	require.Equal(t, []string{"/dev/nvme0n1", "/dev/nvme1n1"}, f.BlockDev)
	require.Len(t, f.Disks, 2)
	require.Equal(t, int64(100), f.Disks[1].SizeGB)
	require.Equal(t, "vol0123456789abcdef", f.Disks[1].Serial)

	m := f.ToMap()
	envOut, ok := m["env"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "/usr/local/bin:/usr/bin:/snap/bin", envOut["PATH"])
}
