// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"os"

	"github.com/mminichino/nimbus/internal/config"
	"golang.org/x/term"
)

func wantInteractive(cfg config.GlobalConfig, nonInteractive bool, specFile string) bool {
	if nonInteractive || specFile != "" {
		return false
	}
	switch cfg.UI.Interactive {
	case "never":
		return false
	case "always":
		return true
	default:
		return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	}
}
