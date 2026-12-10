// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// DiskConfig is the with block for the native disk resource.
type DiskConfig struct {
	Device    string   `json:"device,omitempty"`    // explicit /dev/... or "auto"
	Logical   string   `json:"logical,omitempty"`   // logical disk name (e.g. "data-0")
	LUN       *int     `json:"lun,omitempty"`       // Azure SCSI/NVMe LUN index
	GCPName   string   `json:"gcpName,omitempty"`   // GCP persistent disk device name
	VolumeID  string   `json:"volumeID,omitempty"`  // AWS EBS volume ID (e.g. vol-0123...)
	Partition string   `json:"partition,omitempty"` // gpt (default) | none
	FSType    string   `json:"fsType,omitempty"`    // ext4 (default) | xfs
	Label     string   `json:"label,omitempty"`     // optional filesystem label
	MkfsArgs  []string `json:"mkfsArgs,omitempty"`  // extra mkfs flags
	Optional  bool     `json:"optional,omitempty"`  // no-op when auto-discovery finds no unmounted data disk
}

// Disk partitions and formats an attached block device idempotently.
type Disk struct {
	Meta
	Cfg        DiskConfig
	Runner     cmdrun.Runner
	FS         afero.Fs
	published  map[string]any
	lastResult recipe.ResourceResult
}

func (d *Disk) Validate(_ facts.Facts) error {
	part := d.partitionMode()
	if part != "gpt" && part != "none" {
		return fmt.Errorf("disk: partition must be gpt or none, got %q", part)
	}
	fsType := d.fsType()
	if fsType != "ext4" && fsType != "xfs" {
		return fmt.Errorf("disk: fsType must be ext4 or xfs, got %q", fsType)
	}
	if d.Cfg.Device == "" && d.Cfg.Logical == "" && d.Cfg.LUN == nil && d.Cfg.GCPName == "" && d.Cfg.VolumeID == "" {
		return fmt.Errorf("disk: one of device, logical, lun, gcpName, or volumeID is required")
	}
	if d.Cfg.Device != "" && d.Cfg.Device != "auto" && !strings.HasPrefix(d.Cfg.Device, "/dev/") {
		return fmt.Errorf("disk: device %q must be 'auto' or start with /dev/", d.Cfg.Device)
	}
	if len(d.Cfg.Label) > 16 || (fsType == "xfs" && len(d.Cfg.Label) > 12) {
		return fmt.Errorf("disk: label %q exceeds max length for %s", d.Cfg.Label, fsType)
	}
	return nil
}

func (d *Disk) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

// PublishedFacts exposes resolved device path, UUID, and fstype for downstream mount resources.
func (d *Disk) PublishedFacts() map[string]any { return d.published }

// ResourceResult returns summary output for register:.
func (d *Disk) ResourceResult() recipe.ResourceResult { return d.lastResult }

func (d *Disk) partitionMode() string {
	if strings.TrimSpace(d.Cfg.Partition) == "" {
		return "gpt"
	}
	return strings.ToLower(strings.TrimSpace(d.Cfg.Partition))
}

func (d *Disk) fsType() string {
	if strings.TrimSpace(d.Cfg.FSType) == "" {
		return "ext4"
	}
	return strings.ToLower(strings.TrimSpace(d.Cfg.FSType))
}

func (d *Disk) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if skip, _ := ContainerSkip(f, "disk"); skip {
		return true, nil
	}
	fs := d.FS
	if fs == nil {
		fs = afero.NewOsFs()
	}

	rawDev, err := ResolveBlockDevice(fs, f, d.Cfg)
	if err != nil {
		if d.Cfg.Optional {
			return true, nil
		}
		return false, err
	}

	if err := refuseProtectedDevice(fs, rawDev); err != nil {
		return false, err
	}

	targetDev := rawDev
	if d.partitionMode() == "gpt" {
		targetDev = PartitionPath(rawDev)
	}

	// Inspect existing filesystem signature via blkid.
	existingFS, existingUUID := d.probeBlkid(ctx, targetDev)
	if existingFS == "" && targetDev != rawDev {
		// Also check if the raw disk itself already has a filesystem (avoid wiping an unpartitioned data disk).
		if rawFS, rawUUID := d.probeBlkid(ctx, rawDev); rawFS != "" {
			if rawFS == d.fsType() {
				d.recordFacts(rawDev, rawUUID, rawFS)
				d.lastResult = recipe.ResourceResult{RC: 0, Stdout: rawDev, Changed: false}
				return true, nil
			}
			return false, fmt.Errorf("disk: %s already has filesystem %q (expected %q); refusing to overwrite", rawDev, rawFS, d.fsType())
		}
	}

	if existingFS != "" {
		if existingFS != d.fsType() {
			return false, fmt.Errorf("disk: %s already has filesystem %q (expected %q); refusing to overwrite", targetDev, existingFS, d.fsType())
		}
		d.recordFacts(targetDev, existingUUID, existingFS)
		d.lastResult = recipe.ResourceResult{RC: 0, Stdout: targetDev, Changed: false}
		return true, nil
	}

	if !apply {
		return false, nil
	}

	// Partition with GPT if requested and partition device does not yet exist.
	if d.partitionMode() == "gpt" {
		if _, statErr := fs.Stat(targetDev); statErr != nil {
			_, stderr, code, err := d.Runner.Run(ctx, "parted", "-s", rawDev, "mklabel", "gpt", "mkpart", "primary", "0%", "100%")
			if err != nil || code != 0 {
				return false, fmt.Errorf("disk: parted %s failed (exit %d): %s %v", rawDev, code, strings.TrimSpace(stderr), err)
			}
			_, _, _, _ = d.Runner.Run(ctx, "udevadm", "settle")
		}
	}

	// Format target device.
	mkfsBin, mkfsArgs := d.buildMkfsCmd(targetDev)
	_, stderr, code, err := d.Runner.Run(ctx, mkfsBin, mkfsArgs...)
	if err != nil || code != 0 {
		return false, fmt.Errorf("disk: %s %s failed (exit %d): %s %v", mkfsBin, targetDev, code, strings.TrimSpace(stderr), err)
	}

	_, uuid := d.probeBlkid(ctx, targetDev)
	d.recordFacts(targetDev, uuid, d.fsType())
	d.lastResult = recipe.ResourceResult{RC: 0, Stdout: targetDev, Changed: true}
	return false, nil
}

func (d *Disk) buildMkfsCmd(targetDev string) (string, []string) {
	fsType := d.fsType()
	args := []string{}
	switch fsType {
	case "xfs":
		args = append(args, "-f")
	default:
		args = append(args, "-F")
	}
	if d.Cfg.Label != "" {
		args = append(args, "-L", d.Cfg.Label)
	}
	args = append(args, d.Cfg.MkfsArgs...)
	args = append(args, targetDev)
	return "mkfs." + fsType, args
}

func (d *Disk) probeBlkid(ctx context.Context, dev string) (fsType, uuid string) {
	outType, _, code, err := d.Runner.Run(ctx, "blkid", "-o", "value", "-s", "TYPE", dev)
	if err != nil || code != 0 {
		return "", ""
	}
	fsType = strings.TrimSpace(outType)
	outUUID, _, codeU, errU := d.Runner.Run(ctx, "blkid", "-o", "value", "-s", "UUID", dev)
	if errU == nil && codeU == 0 {
		uuid = strings.TrimSpace(outUUID)
	}
	return fsType, uuid
}

func (d *Disk) recordFacts(dev, uuid, fsType string) {
	prefix := "disk." + d.ID() + "."
	d.published = map[string]any{
		prefix + "device": dev,
		prefix + "uuid":   uuid,
		prefix + "fstype": fsType,
	}
}

// PartitionPath returns the first partition path for a block device (/dev/sdb -> /dev/sdb1, /dev/nvme1n1 -> /dev/nvme1n1p1).
func PartitionPath(dev string) string {
	if len(dev) == 0 {
		return dev
	}
	last := dev[len(dev)-1]
	if last >= '0' && last <= '9' {
		return dev + "p1"
	}
	return dev + "1"
}

// ResolveBlockDevice resolves a DiskConfig to a concrete /dev/... path using cloud-stable symlinks or facts.
func ResolveBlockDevice(fs afero.Fs, f facts.Facts, cfg DiskConfig) (string, error) {
	if fs == nil {
		fs = afero.NewOsFs()
	}

	resolveLink := func(p string) (string, bool) {
		if _, err := fs.Stat(p); err != nil {
			return "", false
		}
		if _, isOS := fs.(*afero.OsFs); isOS {
			if realPath, err := filepath.EvalSymlinks(p); err == nil && realPath != "" {
				return realPath, true
			}
		}
		return p, true
	}

	// 1. Explicit device path.
	if cfg.Device != "" && cfg.Device != "auto" {
		if resolved, ok := resolveLink(cfg.Device); ok {
			return resolved, nil
		}
		return "", fmt.Errorf("disk: device %q not found", cfg.Device)
	}

	// 2. Azure stable LUN symlinks.
	lun := -1
	if cfg.LUN != nil {
		lun = *cfg.LUN
	} else if strings.HasPrefix(cfg.Logical, "data-") {
		if n, err := strconv.Atoi(strings.TrimPrefix(cfg.Logical, "data-")); err == nil && n >= 0 {
			lun = n
		}
	}
	if lun >= 0 {
		for _, cand := range []string{
			fmt.Sprintf("/dev/disk/azure/data/by-lun/%d", lun),
			fmt.Sprintf("/dev/disk/azure/scsi1/lun%d", lun),
		} {
			if resolved, ok := resolveLink(cand); ok {
				return resolved, nil
			}
		}
	}

	// 3. GCP stable by-id symlinks.
	for _, gName := range []string{cfg.GCPName, cfg.Logical} {
		if gName == "" {
			continue
		}
		if resolved, ok := resolveLink("/dev/disk/by-id/google-" + gName); ok {
			return resolved, nil
		}
	}

	// 4. AWS Nitro NVMe volume ID serial matching.
	if cfg.VolumeID != "" {
		wantSerial := strings.ToLower(strings.ReplaceAll(cfg.VolumeID, "-", ""))
		for _, d := range f.Disks {
			got := strings.ToLower(strings.ReplaceAll(d.Serial, "-", ""))
			if got != "" && got == wantSerial {
				return d.Path, nil
			}
		}
	}

	// 5. Fallback auto-discovery: first non-protected block device in facts.Disks (or facts.BlockDev).
	if cfg.Device == "auto" || cfg.Logical != "" {
		mountedBases := mountedBaseDevices(fs)
		var candidates []string
		for _, d := range f.Disks {
			candidates = append(candidates, d.Path)
		}
		if len(candidates) == 0 {
			candidates = append(candidates, f.BlockDev...)
		}
		for _, cand := range candidates {
			base := baseBlockDevice(cand)
			if mountedBases[base] {
				continue
			}
			if _, err := fs.Stat(cand); err == nil {
				return cand, nil
			}
		}
	}

	return "", fmt.Errorf("disk: unable to resolve block device (device=%q logical=%q)", cfg.Device, cfg.Logical)
}

func refuseProtectedDevice(fs afero.Fs, dev string) error {
	base := baseBlockDevice(dev)
	protected := protectedBaseDevices(fs)
	if reason, ok := protected[base]; ok {
		return fmt.Errorf("disk: refusing to partition/format %s because %s is mounted on %s", dev, base, reason)
	}
	return nil
}

func protectedBaseDevices(fs afero.Fs) map[string]string {
	out := map[string]string{}
	data, err := afero.ReadFile(fs, "/proc/mounts")
	if err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(data)))
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			src, mp := fields[0], fields[1]
			if !strings.HasPrefix(src, "/dev/") {
				continue
			}
			if mp == "/" || mp == "/boot" || mp == "/boot/efi" || strings.HasPrefix(mp, "/boot/") {
				out[baseBlockDevice(src)] = mp
			}
		}
	}
	if swaps, err := afero.ReadFile(fs, "/proc/swaps"); err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(swaps)))
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) > 0 && strings.HasPrefix(fields[0], "/dev/") {
				out[baseBlockDevice(fields[0])] = "swap"
			}
		}
	}
	return out
}

func mountedBaseDevices(fs afero.Fs) map[string]bool {
	out := map[string]bool{}
	data, err := afero.ReadFile(fs, "/proc/mounts")
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "/dev/") {
			continue
		}
		out[baseBlockDevice(fields[0])] = true
	}
	return out
}

// baseBlockDevice strips a trailing partition suffix: /dev/sda1 -> /dev/sda, /dev/nvme0n1p1 -> /dev/nvme0n1.
func baseBlockDevice(dev string) string {
	dev = path.Clean(dev)
	if idx := strings.LastIndex(dev, "p"); idx > 0 && strings.Contains(dev, "nvme") {
		suffix := dev[idx+1:]
		if suffix != "" && allDigits(suffix) {
			return dev[:idx]
		}
	}
	// Trim trailing digits for sdX1, vdX1, xvdX1.
	if strings.HasPrefix(dev, "/dev/sd") || strings.HasPrefix(dev, "/dev/vd") || strings.HasPrefix(dev, "/dev/xvd") {
		i := len(dev)
		for i > 0 && dev[i-1] >= '0' && dev[i-1] <= '9' {
			i--
		}
		if i < len(dev) {
			return dev[:i]
		}
	}
	return dev
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// Ensure os import is used for mode helpers if needed.
var _ = os.ErrNotExist
