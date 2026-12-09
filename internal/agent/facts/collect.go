// SPDX-License-Identifier: GPL-3.0-only

package facts

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Collector gathers host facts using injectable readers (real or fake).
type Collector struct {
	ReadFile func(string) ([]byte, error)
	ReadDir  func(string) ([]os.DirEntry, error)
	LookPath func(string) (string, error)
	Stat     func(string) (os.FileInfo, error)
	Getenv   func(string) string
	Run      func(name string, args ...string) (stdout string, err error)
}

// Collect builds Facts using the collector hooks.
func (c Collector) Collect() (Facts, error) {
	if c.ReadFile == nil {
		c.ReadFile = os.ReadFile
	}
	if c.ReadDir == nil {
		c.ReadDir = os.ReadDir
	}
	if c.LookPath == nil {
		c.LookPath = exec.LookPath
	}
	if c.Stat == nil {
		c.Stat = os.Stat
	}
	if c.Getenv == nil {
		c.Getenv = os.Getenv
	}
	f := Facts{Init: "systemd", Arch: runtime.GOARCH}
	f.parseOSRelease(c.ReadFile)
	f.PkgManager = detectPkgManager(c.LookPath)
	f.Container = detectContainer(c.Stat)
	f.Cloud = detectCloud(c.ReadFile)
	f.CPUCount = runtime.NumCPU()
	if h, err := os.Hostname(); err == nil {
		f.Hostname = h
	}
	if mem, err := readMemTotal(c.ReadFile); err == nil {
		f.MemBytes = mem
	}
	f.Env = collectSafeEnv(c.Getenv)
	f.Mounts = readMounts(c.ReadFile)
	f.BlockDev, f.Disks = readBlockDevices(c.ReadDir, c.ReadFile)
	return f, nil
}

func collectSafeEnv(getenv func(string) string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"PATH", "LANG", "LC_ALL"} {
		if v := getenv(k); v != "" {
			out[k] = v
		}
	}
	return out
}

func readMounts(read func(string) ([]byte, error)) []string {
	data, err := read("/proc/mounts")
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		mp := fields[1]
		if _, ok := seen[mp]; !ok {
			seen[mp] = struct{}{}
			out = append(out, mp)
		}
	}
	sort.Strings(out)
	return out
}

func readBlockDevices(readDir func(string) ([]os.DirEntry, error), readFile func(string) ([]byte, error)) ([]string, []BlockDeviceInfo) {
	entries, err := readDir("/sys/block")
	if err != nil {
		return nil, nil
	}
	var names []string
	var disks []BlockDeviceInfo
	for _, e := range entries {
		name := e.Name()
		if !isRealBlockDevice(name) {
			continue
		}
		devPath := "/dev/" + name
		names = append(names, devPath)
		info := BlockDeviceInfo{Name: name, Path: devPath}
		if raw, err := readFile(filepath.Join("/sys/block", name, "size")); err == nil {
			if sectors, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && sectors > 0 {
				info.SizeGB = (sectors * 512) / (1024 * 1024 * 1024)
			}
		}
		if raw, err := readFile(filepath.Join("/sys/block", name, "device", "serial")); err == nil {
			info.Serial = strings.TrimSpace(string(raw))
		}
		if raw, err := readFile(filepath.Join("/sys/block", name, "device", "model")); err == nil {
			info.Model = strings.TrimSpace(string(raw))
		}
		disks = append(disks, info)
	}
	sort.Strings(names)
	sort.Slice(disks, func(i, j int) bool { return disks[i].Name < disks[j].Name })
	return names, disks
}

func isRealBlockDevice(name string) bool {
	for _, p := range []string{"sd", "vd", "xvd", "nvme"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func detectContainer(stat func(string) (os.FileInfo, error)) bool {
	for _, p := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := stat(p); err == nil {
			return true
		}
	}
	return false
}

func detectPkgManager(look func(string) (string, error)) string {
	if _, err := look("apt-get"); err == nil {
		return "apt"
	}
	if _, err := look("dnf"); err == nil {
		return "dnf"
	}
	return "unknown"
}

func (f *Facts) parseOSRelease(read func(string) ([]byte, error)) {
	data, err := read("/etc/os-release")
	if err != nil {
		f.OS = OSInfo{ID: "unknown", Family: "unknown"}
		return
	}
	vals := parseKeyValues(string(data))
	id := strings.ToLower(vals["ID"])
	f.OS = OSInfo{
		ID:       id,
		Version:  vals["VERSION_ID"],
		Codename: vals["VERSION_CODENAME"],
	}
	f.OS.Major = parseMajor(f.OS.Version)
	f.OS.Family = osFamily(id)
}

func osFamily(id string) string {
	switch id {
	case "ubuntu", "debian":
		return "debian"
	case "rhel", "centos", "rocky", "almalinux", "ol":
		return "redhat"
	default:
		if strings.Contains(id, "rhel") {
			return "redhat"
		}
		return "unknown"
	}
}

func parseMajor(v string) int {
	parts := strings.SplitN(v, ".", 2)
	if len(parts) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(parts[0])
	return n
}

func parseKeyValues(content string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		v = strings.Trim(v, `"`)
		out[k] = v
	}
	return out
}

func detectCloud(read func(string) ([]byte, error)) CloudInfo {
	vendorBytes, _ := read("/sys/class/dmi/id/sys_vendor")
	productBytes, _ := read("/sys/class/dmi/id/product_name")
	vendor := strings.TrimSpace(string(vendorBytes))
	product := strings.TrimSpace(string(productBytes))
	c := CloudInfo{Vendor: vendor, Product: product}
	low := strings.ToLower(vendor + " " + product)
	switch {
	case strings.Contains(low, "amazon") || strings.Contains(low, "ec2"):
		c.Provider = "aws"
	case strings.Contains(low, "google"):
		c.Provider = "gcp"
	case strings.Contains(low, "microsoft"):
		c.Provider = "azure"
	}
	return c
}

func readMemTotal(read func(string) ([]byte, error)) (uint64, error) {
	data, err := read("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, err := strconv.ParseUint(fields[1], 10, 64)
				if err != nil {
					return 0, err
				}
				return kb * 1024, nil
			}
		}
	}
	return 0, os.ErrNotExist
}

// DefaultCollect uses live host paths.
func DefaultCollect() (Facts, error) {
	return Collector{}.Collect()
}
