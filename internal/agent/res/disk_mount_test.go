// SPDX-License-Identifier: GPL-3.0-only

package res_test

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/agent/res"
)

func TestPartitionPath(t *testing.T) {
	t.Parallel()
	require.Equal(t, "/dev/sdb1", res.PartitionPath("/dev/sdb"))
	require.Equal(t, "/dev/xvdf1", res.PartitionPath("/dev/xvdf"))
	require.Equal(t, "/dev/nvme1n1p1", res.PartitionPath("/dev/nvme1n1"))
}

func TestResolveBlockDeviceCloudHints(t *testing.T) {
	t.Parallel()
	mem := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(mem, "/dev/disk/azure/data/by-lun/0", nil, 0o600))
	require.NoError(t, afero.WriteFile(mem, "/dev/disk/by-id/google-cb-data", nil, 0o600))
	require.NoError(t, afero.WriteFile(mem, "/dev/nvme1n1", nil, 0o600))
	require.NoError(t, afero.WriteFile(mem, "/proc/mounts", []byte("/dev/nvme0n1p1 / ext4 rw 0 0\n"), 0o644))

	f := facts.Facts{
		Disks: []facts.BlockDeviceInfo{
			{Name: "nvme0n1", Path: "/dev/nvme0n1", Serial: "volroot"},
			{Name: "nvme1n1", Path: "/dev/nvme1n1", Serial: "vol0abc123def"},
		},
	}

	// Azure LUN via logical data-0.
	lun0 := 0
	got, err := res.ResolveBlockDevice(mem, f, res.DiskConfig{LUN: &lun0})
	require.NoError(t, err)
	require.Equal(t, "/dev/disk/azure/data/by-lun/0", got)

	// GCP by-id.
	got, err = res.ResolveBlockDevice(mem, f, res.DiskConfig{GCPName: "cb-data"})
	require.NoError(t, err)
	require.Equal(t, "/dev/disk/by-id/google-cb-data", got)

	// AWS NVMe serial matching.
	got, err = res.ResolveBlockDevice(mem, f, res.DiskConfig{VolumeID: "vol-0abc123def"})
	require.NoError(t, err)
	require.Equal(t, "/dev/nvme1n1", got)

	// Auto discovery skips mounted root disk /dev/nvme0n1 and picks /dev/nvme1n1.
	got, err = res.ResolveBlockDevice(mem, f, res.DiskConfig{Device: "auto"})
	require.NoError(t, err)
	require.Equal(t, "/dev/nvme1n1", got)
}

func TestDiskRefusesRootDevice(t *testing.T) {
	t.Parallel()
	mem := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(mem, "/dev/sda", nil, 0o600))
	require.NoError(t, afero.WriteFile(mem, "/proc/mounts", []byte("/dev/sda1 / ext4 rw 0 0\n"), 0o644))

	d := &res.Disk{
		Meta:   res.Meta{KindName: "disk", ResID: "bad"},
		Cfg:    res.DiskConfig{Device: "/dev/sda", FSType: "ext4"},
		Runner: &cmdrun.Fake{},
		FS:     mem,
	}
	_, err := d.CheckApply(context.Background(), facts.Facts{}, true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "refusing to partition/format")
}

func TestDiskAndMountLifecycleIdempotent(t *testing.T) {
	t.Parallel()
	mem := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(mem, "/dev/sdb", nil, 0o600))
	require.NoError(t, afero.WriteFile(mem, "/proc/mounts", []byte("/dev/sda1 / ext4 rw 0 0\n"), 0o644))
	require.NoError(t, afero.WriteFile(mem, "/etc/fstab", []byte("UUID=root-uuid / ext4 defaults 0 1\n"), 0o644))

	formatted := false
	mounted := false
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			switch opts.Name {
			case "blkid":
				if !formatted {
					return "", "", 2, nil
				}
				if strings.Contains(strings.Join(opts.Args, " "), "-s TYPE") {
					return "ext4\n", "", 0, nil
				}
				return "1111-2222-3333\n", "", 0, nil
			case "parted":
				_ = afero.WriteFile(mem, "/dev/sdb1", nil, 0o600)
				return "", "", 0, nil
			case "udevadm":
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
			case "umount":
				mounted = false
				return "", "", 0, nil
			default:
				return "", "", 0, nil
			}
		},
	}

	f := facts.Facts{Custom: map[string]any{}}
	d := &res.Disk{
		Meta:   res.Meta{KindName: "disk", ResID: "data0"},
		Cfg:    res.DiskConfig{Device: "/dev/sdb", Partition: "gpt", FSType: "ext4", Label: "cb-data"},
		Runner: fake,
		FS:     mem,
	}
	require.NoError(t, d.Validate(f))

	// First run formats & publishes UUID.
	conv, err := d.CheckApply(context.Background(), f, true)
	require.NoError(t, err)
	require.False(t, conv)
	for k, v := range d.PublishedFacts() {
		f.Custom[k] = v
	}
	require.Equal(t, "/dev/sdb1", f.Custom["disk.data0.device"])
	require.Equal(t, "1111-2222-3333", f.Custom["disk.data0.uuid"])

	// Second run is idempotent.
	conv, err = d.CheckApply(context.Background(), f, true)
	require.NoError(t, err)
	require.True(t, conv)

	// Mount resource auto-edges to disk:data0 and persists UUID in /etc/fstab.
	m := &res.Mount{
		Meta:   res.Meta{KindName: "mount", ResID: "mount0", RecipeName: "data-disks"},
		Cfg:    res.MountConfig{Source: "disk:data0", Path: "/data", FSType: "ext4"},
		Runner: fake,
		FS:     mem,
	}
	require.NoError(t, m.Validate(f))
	edges := m.AutoEdges([]peer.Info{{Kind: "disk", ID: "data0", Recipe: "data-disks"}})
	require.Len(t, edges, 1)
	require.Equal(t, "data0", edges[0].ID)

	conv, err = m.CheckApply(context.Background(), f, true)
	require.NoError(t, err)
	require.False(t, conv)

	fstab, err := afero.ReadFile(mem, "/etc/fstab")
	require.NoError(t, err)
	require.Contains(t, string(fstab), "UUID=1111-2222-3333 /data ext4 defaults,nofail 0 2")
	require.Contains(t, string(fstab), "UUID=root-uuid / ext4 defaults 0 1")

	// Second run of mount is idempotent.
	conv, err = m.CheckApply(context.Background(), f, true)
	require.NoError(t, err)
	require.True(t, conv)

	// State absent unmounts and cleans /etc/fstab.
	m.Cfg.State = "absent"
	conv, err = m.CheckApply(context.Background(), f, true)
	require.NoError(t, err)
	require.False(t, conv)
	fstab, _ = afero.ReadFile(mem, "/etc/fstab")
	require.NotContains(t, string(fstab), "/data")
}

func TestDiskAndMountContainerNoopAndOptional(t *testing.T) {
	t.Parallel()
	mem := afero.NewMemMapFs()
	d := &res.Disk{
		Meta:   res.Meta{KindName: "disk", ResID: "opt"},
		Cfg:    res.DiskConfig{Device: "auto", Optional: true},
		Runner: &cmdrun.Fake{},
		FS:     mem,
	}
	// Optional auto-discovery with no disks is a clean no-op.
	conv, err := d.CheckApply(context.Background(), facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)

	// Container skip.
	d2 := &res.Disk{
		Meta:   res.Meta{KindName: "disk", ResID: "cont"},
		Cfg:    res.DiskConfig{Device: "/dev/nonexistent"},
		Runner: &cmdrun.Fake{},
		FS:     mem,
	}
	conv, err = d2.CheckApply(context.Background(), facts.Facts{Container: true}, true)
	require.NoError(t, err)
	require.True(t, conv)

	m := &res.Mount{
		Meta:   res.Meta{KindName: "mount", ResID: "mcont"},
		Cfg:    res.MountConfig{Source: "disk:cont", Path: "/data"},
		Runner: &cmdrun.Fake{},
		FS:     mem,
	}
	conv, err = m.CheckApply(context.Background(), facts.Facts{Container: true}, true)
	require.NoError(t, err)
	require.True(t, conv)
}
