// SPDX-License-Identifier: GPL-3.0-only

package cmdrun

import (
	"bytes"
	"context"
	"os/exec"
)

// Runner executes shell commands (real or fake in tests).
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (stdout, stderr string, exitCode int, err error)
}

// Exec runs commands on the real host.
type Exec struct{}

// Run implements Runner.
func (Exec) Run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // intentional host package/service commands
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
}

// Fake returns scripted results per command key.
type Fake struct {
	Responses map[string]Response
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
	f.Calls = append(f.Calls, RecordedCall{Name: name, Args: append([]string(nil), args...)})
	key := cmdKey(name, args...)
	if resp, ok := f.Responses[key]; ok {
		return resp.Stdout, resp.Stderr, resp.ExitCode, resp.Err
	}
	if resp, ok := f.Responses[name]; ok {
		return resp.Stdout, resp.Stderr, resp.ExitCode, resp.Err
	}
	return "", "", 127, nil
}
