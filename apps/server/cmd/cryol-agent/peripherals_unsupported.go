//go:build !windows && !linux && !darwin

package main

import (
	"context"
	"errors"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
)

func collectPeripherals(context.Context) ([]inventory.Peripheral, error) {
	return nil, errors.New("unsupported platform")
}
