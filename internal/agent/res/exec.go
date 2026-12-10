// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/recipe"
)

const maxRegisteredStdout = 64 * 1024 // 64 KiB cap per proposal

// ExecRetries configures retry behavior for an exec resource.
type ExecRetries struct {
	Count int    `json:"count"`
	Delay string `json:"delay,omitempty"`
	Until string `json:"until,omitempty"`
}

// ExecConfig is the with block for exec.
type ExecConfig struct {
	Command     string            `json:"command,omitempty"`
	Argv        []string          `json:"argv,omitempty"`
	Script      string            `json:"script,omitempty"`
	Interpreter string            `json:"interpreter,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	User        string            `json:"user,omitempty"`
	Cwd         string            `json:"cwd,omitempty"`
	Timeout     string            `json:"timeout,omitempty"`
	Retries     *ExecRetries      `json:"retries,omitempty"`
	Creates     string            `json:"creates,omitempty"`
	Unless      string            `json:"unless,omitempty"`
	OnlyIf      string            `json:"onlyIf,omitempty"`
	Sensitive   bool              `json:"sensitive,omitempty"`
}

// Exec runs a guarded command, argv, or script.
type Exec struct {
	Meta
	Cfg         ExecConfig
	DefaultEnv  map[string]string
	PathPrepend []string
	Runner      cmdrun.Runner
	FS          afero.Fs
	LastResult  recipe.ResourceResult
}

func (e *Exec) Validate(_ facts.Facts) error {
	set := 0
	if strings.TrimSpace(e.Cfg.Command) != "" {
		set++
	}
	if len(e.Cfg.Argv) > 0 {
		set++
	}
	if strings.TrimSpace(e.Cfg.Script) != "" {
		set++
	}
	if set == 0 {
		return fmt.Errorf("exec: one of command, argv, or script is required")
	}
	if set > 1 {
		return fmt.Errorf("exec: only one of command, argv, or script may be set")
	}
	if e.Cfg.Timeout != "" {
		if _, err := time.ParseDuration(e.Cfg.Timeout); err != nil {
			return fmt.Errorf("exec: invalid timeout %q: %w", e.Cfg.Timeout, err)
		}
	}
	if e.Cfg.Retries != nil && e.Cfg.Retries.Delay != "" {
		if _, err := time.ParseDuration(e.Cfg.Retries.Delay); err != nil {
			return fmt.Errorf("exec: invalid retries.delay %q: %w", e.Cfg.Retries.Delay, err)
		}
	}
	return nil
}

func (e *Exec) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

// ResourceResult returns the last captured execution output for register:.
func (e *Exec) ResourceResult() recipe.ResourceResult { return e.LastResult }

func (e *Exec) mergedEnv() map[string]string {
	if len(e.DefaultEnv) == 0 && len(e.Cfg.Env) == 0 {
		return nil
	}
	out := make(map[string]string, len(e.DefaultEnv)+len(e.Cfg.Env))
	maps.Copy(out, e.DefaultEnv)
	maps.Copy(out, e.Cfg.Env)
	return out
}

func (e *Exec) CheckApply(ctx context.Context, _ facts.Facts, apply bool) (bool, error) {
	env := e.mergedEnv()
	if e.Cfg.Creates != "" {
		if _, err := e.FS.Stat(e.Cfg.Creates); err == nil {
			e.LastResult = recipe.ResourceResult{RC: 0, Changed: false, Sensitive: e.Cfg.Sensitive}
			return true, nil
		}
	}
	if e.Cfg.Unless != "" {
		_, _, code, err := cmdrun.RunOptsExec(ctx, e.Runner, cmdrun.RunOpts{
			Name: "sh", Args: []string{"-c", e.Cfg.Unless}, Env: env, PathPrepend: e.PathPrepend, Dir: e.Cfg.Cwd, User: e.Cfg.User,
		})
		if err != nil {
			return false, err
		}
		if code == 0 {
			e.LastResult = recipe.ResourceResult{RC: 0, Changed: false, Sensitive: e.Cfg.Sensitive}
			return true, nil
		}
	}
	if e.Cfg.OnlyIf != "" {
		_, _, code, err := cmdrun.RunOptsExec(ctx, e.Runner, cmdrun.RunOpts{
			Name: "sh", Args: []string{"-c", e.Cfg.OnlyIf}, Env: env, PathPrepend: e.PathPrepend, Dir: e.Cfg.Cwd, User: e.Cfg.User,
		})
		if err != nil {
			return false, err
		}
		if code != 0 {
			e.LastResult = recipe.ResourceResult{RC: 0, Changed: false, Sensitive: e.Cfg.Sensitive}
			return true, nil
		}
	}
	if !apply {
		return false, nil
	}

	timeout := 10 * time.Minute
	if e.Cfg.Timeout != "" {
		if d, err := time.ParseDuration(e.Cfg.Timeout); err == nil && d > 0 {
			timeout = d
		}
	}
	attempts := 1
	var delay time.Duration
	var untilExpr string
	if e.Cfg.Retries != nil {
		if e.Cfg.Retries.Count > 1 {
			attempts = e.Cfg.Retries.Count
		}
		if e.Cfg.Retries.Delay != "" {
			delay, _ = time.ParseDuration(e.Cfg.Retries.Delay)
		}
		untilExpr = strings.TrimSpace(e.Cfg.Retries.Until)
	}

	var lastOut, lastErrStr string
	var lastCode int
	var lastRunErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		stdout, stderr, code, err := e.runOnce(runCtx, env)
		cancel()

		lastOut, lastErrStr, lastCode, lastRunErr = stdout, stderr, code, err
		if err == nil {
			ok := code == 0
			if untilExpr != "" {
				evalOK, evalErr := recipe.EvalBoolExpr(untilExpr, map[string]any{
					"result": map[string]any{
						"rc":     code,
						"stdout": stdout,
						"stderr": stderr,
					},
				})
				if evalErr != nil {
					return false, fmt.Errorf("exec retries.until: %w", evalErr)
				}
				ok = evalOK
			}
			if ok {
				e.LastResult = recipe.ResourceResult{
					RC:        code,
					Stdout:    capStdout(stdout, e.Cfg.Sensitive),
					Stderr:    capStdout(stderr, e.Cfg.Sensitive),
					Changed:   true,
					Sensitive: e.Cfg.Sensitive,
				}
				return false, nil
			}
		}
		if attempt < attempts && delay > 0 {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(delay):
			}
		}
	}

	e.LastResult = recipe.ResourceResult{
		RC:        lastCode,
		Stdout:    capStdout(lastOut, e.Cfg.Sensitive),
		Stderr:    capStdout(lastErrStr, e.Cfg.Sensitive),
		Changed:   false,
		Sensitive: e.Cfg.Sensitive,
	}
	if lastRunErr != nil {
		if e.Cfg.Sensitive {
			return false, fmt.Errorf("exec failed (sensitive output redacted)")
		}
		return false, lastRunErr
	}
	if e.Cfg.Sensitive {
		return false, fmt.Errorf("exec failed (exit %d, sensitive output redacted)", lastCode)
	}
	errMsg := strings.TrimSpace(log.Redact(lastErrStr))
	outMsg := strings.TrimSpace(log.Redact(lastOut))
	if len(outMsg) > 512 {
		outMsg = "..." + outMsg[len(outMsg)-512:]
	}
	switch {
	case errMsg != "" && outMsg != "":
		return false, fmt.Errorf("exec failed (exit %d): %s | stdout: %s", lastCode, errMsg, outMsg)
	case errMsg != "":
		return false, fmt.Errorf("exec failed (exit %d): %s", lastCode, errMsg)
	case outMsg != "":
		return false, fmt.Errorf("exec failed (exit %d): %s", lastCode, outMsg)
	default:
		return false, fmt.Errorf("exec failed (exit %d)", lastCode)
	}
}

func (e *Exec) runOnce(ctx context.Context, env map[string]string) (string, string, int, error) {
	switch {
	case len(e.Cfg.Argv) > 0:
		return cmdrun.RunOptsExec(ctx, e.Runner, cmdrun.RunOpts{
			Name:        e.Cfg.Argv[0],
			Args:        e.Cfg.Argv[1:],
			Env:         env,
			PathPrepend: e.PathPrepend,
			Dir:         e.Cfg.Cwd,
			User:        e.Cfg.User,
		})
	case strings.TrimSpace(e.Cfg.Script) != "":
		interp := strings.Fields(strings.TrimSpace(e.Cfg.Interpreter))
		if len(interp) == 0 {
			interp = []string{"/bin/sh", "-e"}
		}
		name := interp[0]
		args := append(interp[1:], "-c", e.Cfg.Script)
		return cmdrun.RunOptsExec(ctx, e.Runner, cmdrun.RunOpts{
			Name:        name,
			Args:        args,
			Env:         env,
			PathPrepend: e.PathPrepend,
			Dir:         e.Cfg.Cwd,
			User:        e.Cfg.User,
		})
	default:
		return cmdrun.RunOptsExec(ctx, e.Runner, cmdrun.RunOpts{
			Name:        "sh",
			Args:        []string{"-c", e.Cfg.Command},
			Env:         env,
			PathPrepend: e.PathPrepend,
			Dir:         e.Cfg.Cwd,
			User:        e.Cfg.User,
		})
	}
}

func capStdout(s string, sensitive bool) string {
	if !sensitive {
		s = log.Redact(s)
	}
	if len(s) > maxRegisteredStdout {
		return s[:maxRegisteredStdout]
	}
	return s
}

// GuardFileExists helper for tests.
func GuardFileExists(fs afero.Fs, path string) bool {
	_, err := fs.Stat(path)
	return err == nil && !os.IsNotExist(err)
}
