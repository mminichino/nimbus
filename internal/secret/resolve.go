// SPDX-License-Identifier: GPL-3.0-only

package secret

import (
	"context"
	"fmt"

	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/spec"
)

// Resolver resolves declared secrets for a recipe or action against all 5 backends.
type Resolver struct {
	Manager *Manager
	Cloud   CloudFetcher
}

// NewResolver creates a Resolver with live cloud backends.
func NewResolver(mgr *Manager) *Resolver {
	return &Resolver{Manager: mgr, Cloud: &LiveCloudFetcher{}}
}

// ResolveBinding resolves a single SecretBinding to its plaintext value.
func (r *Resolver) ResolveBinding(ctx context.Context, set *spec.ResourceSet, secretName string, b spec.SecretBinding) (string, error) {
	cloud := r.Cloud
	if cloud == nil {
		cloud = &LiveCloudFetcher{}
	}
	var val string
	var err error
	switch {
	case b.AWS != nil:
		val, err = cloud.FetchAWS(ctx, set, *b.AWS)
		if err != nil {
			return "", fmt.Errorf("secret %q (aws): %w", secretName, err)
		}
	case b.GCP != nil:
		val, err = cloud.FetchGCP(ctx, set, *b.GCP)
		if err != nil {
			return "", fmt.Errorf("secret %q (gcp): %w", secretName, err)
		}
	case b.Azure != nil:
		val, err = cloud.FetchAzure(ctx, set, *b.Azure)
		if err != nil {
			return "", fmt.Errorf("secret %q (azure): %w", secretName, err)
		}
	case b.Nimbus != "":
		scope := ""
		if set != nil {
			scope = set.Name
		}
		val, err = r.Manager.Get(ctx, scope, b.Nimbus)
		if err != nil {
			return "", fmt.Errorf("secret %q (nimbus): %w", secretName, err)
		}
	default:
		return "", fmt.Errorf("secret %q: no backend configured in binding", secretName)
	}
	log.RegisterSecret(val)
	return val, nil
}

// ResolveDeclared resolves all declared secrets for an action or recipe.
// actionMap maps declared secret name -> set secret name (optional; defaults to same name).
func (r *Resolver) ResolveDeclared(
	ctx context.Context,
	set *spec.ResourceSet,
	ownerName string,
	decls map[string]recipe.SecretDecl,
	actionMap map[string]string,
) (map[string]string, error) {
	if len(decls) == 0 {
		return nil, nil
	}
	resolved := make(map[string]string, len(decls))
	setName := ""
	if set != nil {
		setName = set.Name
	}

	for name, decl := range decls {
		setKey := name
		if mapped, ok := actionMap[name]; ok && mapped != "" {
			setKey = mapped
		}
		if set != nil {
			if binding, ok := set.Secrets[setKey]; ok {
				val, err := r.ResolveBinding(ctx, set, name, binding)
				if err != nil {
					return nil, err
				}
				resolved[name] = val
				continue
			}
		}
		// Unbound secret: generate on first use if declared with generate:.
		if decl.Generate != nil {
			autoName := fmt.Sprintf("%s/%s/%s", setName, ownerName, name)
			val, err := r.Manager.Get(ctx, setName, autoName)
			if err != nil {
				val, err = r.Manager.Generate(ctx, setName, autoName, decl.Generate.Length, decl.Generate.Charset)
				if err != nil {
					return nil, fmt.Errorf("secret %q (generate): %w", name, err)
				}
			}
			log.RegisterSecret(val)
			resolved[name] = val
			continue
		}
		if decl.Required {
			return nil, fmt.Errorf("secret %q is required by %s but not bound in set %q", name, ownerName, setName)
		}
	}
	return resolved, nil
}
