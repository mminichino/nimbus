// SPDX-License-Identifier: GPL-3.0-only

package state

import "time"

// ResourceStatus is the lifecycle state of a cloud resource record.
type ResourceStatus string

const (
	StatusPending  ResourceStatus = "pending"
	StatusReady    ResourceStatus = "ready"
	StatusDeleting ResourceStatus = "deleting"
	StatusDeleted  ResourceStatus = "deleted"
	StatusFailed   ResourceStatus = "failed"
	StatusOrphan   ResourceStatus = "orphan"
)

// ResourceRecord is the persisted cloud resource tracking entry.
type ResourceRecord struct {
	SchemaVersion    int            `json:"schemaVersion"`
	Kind             string         `json:"kind"`
	LogicalID        string         `json:"logicalId"`
	CloudID          string         `json:"cloudId,omitempty"`
	Status           ResourceStatus `json:"status"`
	Attrs            map[string]any `json:"attrs,omitempty"`
	IdempotencyToken string         `json:"idempotencyToken,omitempty"`
	Revision         uint64         `json:"revision,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
}

// SetStatus tracks high-level set phase info.
type SetStatus struct {
	SchemaVersion int       `json:"schemaVersion"`
	Phase         string    `json:"phase"`
	LastOp        string    `json:"lastOp,omitempty"`
	LastRefresh   time.Time `json:"lastRefresh,omitempty"`
}

// NodeRecord tracks a provisioned instance.
type NodeRecord struct {
	SchemaVersion int            `json:"schemaVersion"`
	Name          string         `json:"name"`
	Group         string         `json:"group,omitempty"`
	InstanceID    string         `json:"instanceId,omitempty"`
	PublicIP      string         `json:"publicIp,omitempty"`
	PrivateIP     string         `json:"privateIp,omitempty"`
	SSHUser       string         `json:"sshUser,omitempty"`
	Zone          string         `json:"zone,omitempty"`
	HostKey       string         `json:"hostKey,omitempty"` // base64 SSH public key for TOFU
	InitStatus    string         `json:"initStatus,omitempty"`
	Init          *NodeInit      `json:"init,omitempty"`
	Facts         map[string]any `json:"facts,omitempty"`
	UpdatedAt     time.Time      `json:"updatedAt,omitempty"`
}

// NodeInit captures the last agent run on a node.
type NodeInit struct {
	Status         string    `json:"status"`
	Profile        string    `json:"profile,omitempty"`
	BundleHash     string    `json:"bundleHash,omitempty"`
	AgentVersion   string    `json:"agentVersion,omitempty"`
	RunID          string    `json:"runID,omitempty"`
	StartedAt      time.Time `json:"startedAt,omitempty"`
	FinishedAt     time.Time `json:"finishedAt,omitempty"`
	Changed        int       `json:"changed,omitempty"`
	Failed         []string  `json:"failed,omitempty"`
	AppliedRecipes []string  `json:"appliedRecipes,omitempty"`
}

// Operation is a recorded deploy/destroy/etc run.
type Operation struct {
	SchemaVersion int       `json:"schemaVersion"`
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	StartedAt     time.Time `json:"startedAt"`
	FinishedAt    time.Time `json:"finishedAt,omitempty"`
	Steps         []OpStep  `json:"steps,omitempty"`
	Result        string    `json:"result,omitempty"`
}

// OpStep is one step inside an Operation.
type OpStep struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// MetaSchema is stored at meta/schema.
type MetaSchema struct {
	Version int `json:"version"`
}
