// SPDX-License-Identifier: GPL-3.0-only

package log

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	logger = slog.Default()
)

// Options configure the process logger.
type Options struct {
	Level    slog.Level
	Format   string // "text" or "json"
	Verbose  bool
	Debug    bool
	LogDir   string // empty = default XDG state dir
	ToStderr bool
	Writer   io.Writer // optional override (tests)
}

// Setup initializes the global slog logger and optional rotating file log.
func Setup(opts Options) (*slog.Logger, error) {
	level := opts.Level
	if opts.Debug {
		level = slog.LevelDebug
	} else if opts.Verbose {
		level = slog.LevelInfo
	}

	var writers []io.Writer
	if opts.Writer != nil {
		writers = append(writers, opts.Writer)
	} else {
		writers = append(writers, os.Stderr)
	}

	logDir := opts.LogDir
	if logDir == "" {
		var err error
		logDir, err = DefaultLogDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	if err := pruneOldLogs(logDir, 7); err != nil {
		return nil, err
	}
	day := time.Now().UTC().Format("2006-01-02")
	f, err := os.OpenFile(
		filepath.Join(logDir, "nimbus-"+day+".log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0o644,
	)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	writers = append(writers, f)

	w := io.MultiWriter(writers...)
	var handler slog.Handler
	handlerOpts := &slog.HandlerOptions{Level: level}
	switch strings.ToLower(opts.Format) {
	case "json":
		handler = slog.NewJSONHandler(w, handlerOpts)
	default:
		handler = slog.NewTextHandler(w, handlerOpts)
	}

	l := slog.New(handler)
	mu.Lock()
	logger = l
	mu.Unlock()
	slog.SetDefault(l)
	return l, nil
}

// L returns the process logger.
func L() *slog.Logger {
	mu.Lock()
	defer mu.Unlock()
	return logger
}

// DefaultLogDir returns $XDG_STATE_HOME/nimbus/logs (platform-aware).
func DefaultLogDir() (string, error) {
	if v := os.Getenv("NIMBUS_LOG_DIR"); v != "" {
		return v, nil
	}
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "nimbus", "logs"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch {
	case fileExists(filepath.Join(home, "Library")):
		return filepath.Join(home, "Library", "Logs", "nimbus"), nil
	case os.Getenv("LOCALAPPDATA") != "":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "nimbus", "logs"), nil
	default:
		return filepath.Join(home, ".local", "state", "nimbus", "logs"), nil
	}
}

func pruneOldLogs(dir string, keepDays int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -keepDays)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "nimbus-") || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
