// SPDX-License-Identifier: GPL-3.0-only

package cmdrun

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
)

// RunOpts configures a command execution with environment, working directory, and user.
type RunOpts struct {
	Name string
	Args []string
	Env  map[string]string
	Dir  string
	User string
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
	if len(opts.Env) > 0 {
		env := os.Environ()
		hostPath := os.Getenv("PATH")
		for k, v := range opts.Env {
			if k == "PATH" && strings.Contains(hostPath, "/snap/bin") && !strings.Contains(v, "/snap/bin") {
				if fi, err := os.Stat("/snap/bin"); err == nil && fi.IsDir() {
					v = v + ":/snap/bin"
				}
			}
			env = append(env, k+"="+v)
		}
		cmd.Env = env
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

// RecordedCall is one invocation captured by Fake.
type RecordedCall struct {
	Name string
	Args []string
	Env  map[string]string
	Dir  string
	User string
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
		Name: opts.Name,
		Args: append([]string(nil), opts.Args...),
		Env:  opts.Env,
		Dir:  opts.Dir,
		User: opts.User,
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
