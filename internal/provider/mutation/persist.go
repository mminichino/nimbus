// SPDX-License-Identifier: GPL-3.0-only

package mutation

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type foundationDTO struct {
	Kind  string            `json:"kind"`
	Tags  map[string]string `json:"tags"`
	Attrs map[string]any    `json:"attrs"`
}

type instanceDTO struct {
	Tags      map[string]string `json:"tags"`
	Attrs     map[string]any    `json:"attrs"`
	Zone      string            `json:"zone"`
	PublicIP  string            `json:"publicIp"`
	PrivateIP string            `json:"privateIp"`
}

type snapshot struct {
	IDPrefix   string                   `json:"idPrefix"`
	NextOctet  int                      `json:"nextOctet"`
	Foundation map[string]foundationDTO `json:"foundation"`
	Instances  map[string]instanceDTO   `json:"instances"`
}

// SetPersistPath enables automatic save after each mutation.
func (s *Store) SetPersistPath(path string) {
	s.mu.Lock()
	s.persistPath = path
	s.mu.Unlock()
}

// LoadFromFile restores store contents from JSON written by SaveToFile.
func (s *Store) LoadFromFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if snap.IDPrefix != "" {
		s.idPrefix = snap.IDPrefix
	}
	s.nextOctet = snap.NextOctet
	s.foundation = map[string]foundationRec{}
	for id, dto := range snap.Foundation {
		s.foundation[id] = foundationRec{kind: dto.Kind, tags: cloneTags(dto.Tags), attrs: cloneAny(dto.Attrs)}
	}
	s.instances = map[string]instanceRec{}
	for id, dto := range snap.Instances {
		s.instances[id] = instanceRec{
			tags: cloneTags(dto.Tags), attrs: cloneAny(dto.Attrs), zone: dto.Zone,
			publicIP: dto.PublicIP, privateIP: dto.PrivateIP,
		}
	}
	return nil
}

// SaveToFile writes the current store to path atomically.
func (s *Store) SaveToFile(path string) error {
	s.mu.RLock()
	snap := s.snapshotDTO()
	s.mu.RUnlock()
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) snapshotDTO() snapshot {
	foundation := make(map[string]foundationDTO, len(s.foundation))
	for id, r := range s.foundation {
		foundation[id] = foundationDTO{Kind: r.kind, Tags: cloneTags(r.tags), Attrs: cloneAny(r.attrs)}
	}
	instances := make(map[string]instanceDTO, len(s.instances))
	for id, r := range s.instances {
		instances[id] = instanceDTO{
			Tags: cloneTags(r.tags), Attrs: cloneAny(r.attrs), Zone: r.zone,
			PublicIP: r.publicIP, PrivateIP: r.privateIP,
		}
	}
	return snapshot{
		IDPrefix: s.idPrefix, NextOctet: s.nextOctet,
		Foundation: foundation, Instances: instances,
	}
}

// persistLocked snapshots and writes; caller must hold s.mu (write lock).
func (s *Store) persistLocked() {
	path := s.persistPath
	if path == "" {
		return
	}
	data, err := json.Marshal(s.snapshotDTO())
	if err != nil {
		return
	}
	dir := filepath.Dir(path)
	_ = os.MkdirAll(dir, 0o755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}
