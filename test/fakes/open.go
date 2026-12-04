// SPDX-License-Identifier: GPL-3.0-only

package fakes

import (
	"errors"
	"os"

	"github.com/mminichino/nimbus/internal/provider"
)

func init() {
	provider.Register("fake", openFake)
}

func openFake(ctx provider.CloudContext) (provider.Cloud, error) {
	mc := AsMutation(DefaultFake(ctx))
	path := os.Getenv("NIMBUS_FAKE_STORE")
	if path == "" {
		return mc, nil
	}
	if err := mc.LoadFromFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	mc.SetPersistPath(path)
	return mc, nil
}
