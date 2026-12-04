// SPDX-License-Identifier: GPL-3.0-only

package version

// Build-time variables set via -ldflags.
var (
	Version      = "dev"
	Commit       = "unknown"
	Date         = "unknown"
	AgentVersion = "dev"
)

// Info holds version metadata for both binaries.
type Info struct {
	Version      string `json:"version" yaml:"version"`
	Commit       string `json:"commit" yaml:"commit"`
	Date         string `json:"date" yaml:"date"`
	AgentVersion string `json:"agentVersion,omitempty" yaml:"agentVersion,omitempty"`
}

// Current returns the stamped build info for the CLI.
func Current() Info {
	return Info{
		Version:      Version,
		Commit:       Commit,
		Date:         Date,
		AgentVersion: AgentVersion,
	}
}

// Agent returns the stamped build info for the agent binary.
func Agent() Info {
	return Info{
		Version: AgentVersion,
		Commit:  Commit,
		Date:    Date,
	}
}
