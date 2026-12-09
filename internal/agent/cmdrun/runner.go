// SPDX-License-Identifier: GPL-3.0-only

package cmdrun

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// RunOpts configures a command execution with environment, working directory, and user.
type RunOpts struct {
	Name        string
	Args        []string
	Env         map[string]string
	PathPrepend []string
	Dir         string
	User        string
}

// Runner executes shell commands (real or fake in tests).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr string, exitCode int, err error)
}

// OptionsRunner is an optional extension of Runner supporting env, cwd, and user.
type OptionsRunner interface {
	Runner
	RunWithOptions(ctx context.Context, opts RunOpts) (stdout, stderr string, exitCode int, err error)
}

// RunOptsExec calls RunWithOptions when supported, falling back to Runner.Run.
func RunOptsExec(ctx context.Context, r Runner, opts RunOpts) (string, string, int, error) {
	if or, ok := r.(OptionsRunner); ok {
		return or.RunWithOptions(ctx, opts)
	}
	return r.Run(ctx, opts.Name, opts.Args...)
}

// Exec runs commands on the real host.
type Exec struct{}

// Run implements Runner.
func (Exec) Run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	return (Exec{}).RunWithOptions(ctx, RunOpts{Name: name, Args: args})
}

// RunWithOptions implements OptionsRunner.
func (Exec) RunWithOptions(ctx context.Context, opts RunOpts) (string, string, int, error) {
	name := opts.Name
	args := opts.Args
	if opts.User != "" && opts.User != "root" {
		// Delegate to sudo -u <user> -- <name> <args...>
		newArgs := append([]string{"-n", "-u", opts.User, "--", name}, args...)
		name = "sudo"
		args = newArgs
	}
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // intentional host command execution
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if len(opts.Env) > 0 || len(opts.PathPrepend) > 0 {
		snapDirExists := false
		if fi, err := os.Stat("/snap/bin"); err == nil && fi.IsDir() {
			snapDirExists = true
		}
		cmd.Env = mergeEnv(os.Environ(), opts.Env, opts.PathPrepend, snapDirExists)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			return outBuf.String(), errBuf.String(), -1, err
		}
	}
	return outBuf.String(), errBuf.String(), code, nil
}

// MergeEnv merges base KEY=VALUE environment entries with overrides and pathPrepend,
// deduplicating keys (so PATH never appears twice) and deduplicating PATH segments.
func MergeEnv(base []string, overrides map[string]string, pathPrepend []string) []string {
	return mergeEnv(base, overrides, pathPrepend, false)
}

func mergeEnv(base []string, overrides map[string]string, pathPrepend []string, preserveSnapBin bool) []string {
	kv := make(map[string]string, len(base)+len(overrides)+1)
	for _, entry := range base {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			continue
		}
		kv[k] = v
	}
	basePath := kv["PATH"]
	for k, v := range overrides {
		if k == "PATH" && preserveSnapBin && strings.Contains(basePath, "/snap/bin") && !strings.Contains(v, "/snap/bin") {
			v = v + ":/snap/bin"
		}
		kv[k] = v
	}
	if len(pathPrepend) > 0 {
		var parts []string
		seen := map[string]struct{}{}
		add := func(seg string) {
			seg = strings.TrimSpace(seg)
			if seg == "" {
				return
			}
			if _, ok := seen[seg]; ok {
				return
			}
			seen[seg] = struct{}{}
			parts = append(parts, seg)
		}
		for _, p := range pathPrepend {
			add(p)
		}
		for _, seg := range strings.Split(kv["PATH"], ":") {
			add(seg)
		}
		kv["PATH"] = strings.Join(parts, ":")
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+kv[k])
	}
	return out
}

// RecordedCall is one invocation captured by Fake.
type RecordedCall struct {
	Name        string
	Args        []string
	Env         map[string]string
	PathPrepend []string
	Dir         string
	User        string
}

// Fake returns scripted results per command key.
type Fake struct {
	Responses map[string]Response
	Handler   func(ctx context.Context, opts RunOpts) (string, string, int, error)
	Calls     []RecordedCall
}

// Response is stdout/stderr/exit for a command key.
type Response struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
}

func cmdKey(name string, args ...string) string {
	b := bytes.NewBufferString(name)
	for _, a := range args {
		b.WriteByte(0)
		b.WriteString(a)
	}
	return b.String()
}

// Run implements Runner.
func (f *Fake) Run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	return f.RunWithOptions(ctx, RunOpts{Name: name, Args: args})
}

// RunWithOptions implements OptionsRunner.
func (f *Fake) RunWithOptions(ctx context.Context, opts RunOpts) (string, string, int, error) {
	f.Calls = append(f.Calls, RecordedCall{
		Name:        opts.Name,
		Args:        append([]string(nil), opts.Args...),
		Env:         opts.Env,
		PathPrepend: append([]string(nil), opts.PathPrepend...),
		Dir:         opts.Dir,
		User:        opts.User,
	})
	if f.Handler != nil {
		return f.Handler(ctx, opts)
	}
	key := cmdKey(opts.Name, opts.Args...)
	if resp, ok := f.Responses[key]; ok {
		return resp.Stdout, resp.Stderr, resp.ExitCode, resp.Err
	}
	if resp, ok := f.Responses[opts.Name]; ok {
		return resp.Stdout, resp.Stderr, resp.ExitCode, resp.Err
	}
	return "", "", 127, nil
}
