// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"fmt"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/res"
	"github.com/mminichino/nimbus/internal/recipe"
)

// BuildResources materializes recipe specs into Resource values.
func BuildResources(deps Deps, recipeName string, specs []recipe.ResourceSpec) ([]Resource, error) {
	if deps.Runner == nil {
		deps.Runner = cmdrun.Exec{}
	}
	if deps.FS == nil {
		deps.FS = afero.NewOsFs()
	}
	var out []Resource
	for _, spec := range specs {
		spec.RecipeName = recipeName
		r, err := buildOne(deps, spec)
		if err != nil {
			return nil, fmt.Errorf("resource %q: %w", spec.ID, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func buildOne(deps Deps, spec recipe.ResourceSpec) (Resource, error) {
	if deps.Runner == nil {
		deps.Runner = cmdrun.Exec{}
	}
	if deps.FS == nil {
		deps.FS = afero.NewOsFs()
	}
	meta := res.Meta{
		KindName:       spec.Type,
		ResID:          spec.ID,
		RecipeName:     spec.RecipeName,
		ContinueOnFail: spec.OnFailure == "continue",
	}
	for _, req := range spec.Requires {
		meta.Req = append(meta.Req, recipe.Ref{Recipe: spec.RecipeName, ID: req})
	}
	for _, n := range spec.Notify {
		meta.Notify = append(meta.Notify, recipe.Ref{Recipe: spec.RecipeName, ID: n})
	}

	switch spec.Type {
	case "package":
		var cfg res.PackageConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Package{Meta: meta, Cfg: cfg, Runner: deps.Runner}, nil
	case "package.update":
		var cfg res.PackageUpdateConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.PackageUpdate{Meta: meta, Cfg: cfg, Runner: deps.Runner, FS: deps.FS}, nil
	case "file":
		var cfg res.FileConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.File{Meta: meta, Cfg: cfg, FS: deps.FS, Runner: deps.Runner, BundleFiles: deps.BundleFiles}, nil
	case "file.block":
		var cfg res.FileBlockConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.FileBlock{Meta: meta, Cfg: cfg, FS: deps.FS}, nil
	case "directory":
		var cfg res.FileConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Directory{Meta: meta, Cfg: cfg, FS: deps.FS}, nil
	case "sysctl":
		var cfg res.SysctlConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Sysctl{Meta: meta, Cfg: cfg, FS: deps.FS, Runner: deps.Runner}, nil
	case "service":
		var cfg res.ServiceConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Service{Meta: meta, Cfg: cfg, Runner: deps.Runner}, nil
	case "time":
		var cfg res.TimeConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Time{Meta: meta, Cfg: cfg, Runner: deps.Runner}, nil
	case "exec":
		var cfg res.ExecConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Exec{Meta: meta, Cfg: cfg, DefaultEnv: deps.DefaultEnv, PathPrepend: deps.PathPrepend, Runner: deps.Runner, FS: deps.FS}, nil
	case "disk":
		var cfg res.DiskConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Disk{Meta: meta, Cfg: cfg, Runner: deps.Runner, FS: deps.FS}, nil
	case "mount":
		var cfg res.MountConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Mount{Meta: meta, Cfg: cfg, Runner: deps.Runner, FS: deps.FS}, nil
	case "download":
		var cfg res.DownloadConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Download{Meta: meta, Cfg: cfg, FS: deps.FS, HTTPClient: deps.HTTPClient, StateDir: deps.StateDir}, nil
	case "fact":
		var cfg res.FactConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Fact{Meta: meta, Cfg: cfg, Runner: deps.Runner}, nil
	case "assert":
		var cfg res.AssertConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Assert{Meta: meta, Cfg: cfg, Env: deps.TemplateEnv}, nil
	case "wait":
		var cfg res.WaitConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Wait{Meta: meta, Cfg: cfg, Runner: deps.Runner, HTTPClient: deps.HTTPClient}, nil
	case "firewall":
		var cfg res.FirewallConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.Firewall{Meta: meta, Cfg: cfg, Runner: deps.Runner}, nil
	case "thp":
		var cfg res.THPConfig
		if err := spec.DecodeWith(&cfg); err != nil {
			return nil, err
		}
		return &res.THP{Meta: meta, Cfg: cfg, FS: deps.FS, Runner: deps.Runner}, nil
	case "package.url", "package.file", "repository":
		return nil, fmt.Errorf("type %s not implemented yet", spec.Type)
	default:
		return nil, fmt.Errorf("unknown type %q", spec.Type)
	}
}

// FlattenBundle expands recipes into resources.
func FlattenBundle(bundle recipe.Bundle, deps Deps) ([]Resource, error) {
	var all []Resource
	for _, r := range bundle.Recipes {
		if err := recipe.ValidateRecipe(r); err != nil {
			return nil, err
		}
		deps.Vars = MergeVars(bundle, r)
		deps.DefaultEnv = r.Spec.Env
		deps.PathPrepend = r.Spec.PathPrepend
		resources, err := BuildResources(deps, r.Metadata.Name, r.Spec.Resources)
		if err != nil {
			return nil, err
		}
		all = append(all, resources...)
	}
	return all, nil
}

// ValidateAll runs static validation on resources.
func ValidateAll(resources []Resource, f facts.Facts) error {
	for _, r := range resources {
		if err := r.Validate(f); err != nil {
			return fmt.Errorf("%s/%s: %w", r.Recipe(), r.ID(), err)
		}
	}
	return nil
}
