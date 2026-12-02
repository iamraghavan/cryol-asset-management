package main

import (
	"context"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
)

func collectPeripherals(ctx context.Context) ([]inventory.Peripheral, error) {
	return linuxPeripherals(ctx, "/sys")
}
