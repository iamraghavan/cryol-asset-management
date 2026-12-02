package main

import (
	"context"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
)

func collectPeripherals(ctx context.Context) ([]inventory.Peripheral, error) {
	devices := []inventory.Peripheral{}
	for _, class := range []string{"IOUSBHostDevice", "IOHIDDevice"} {
		raw, err := peripheralCommand(ctx, "/usr/sbin/ioreg", "-r", "-c", class, "-a", "-l")
		if err != nil {
			return nil, err
		}
		parsed, err := parseDarwinPeripherals(raw, class)
		if err != nil {
			return nil, err
		}
		devices = append(devices, parsed...)
	}
	return devices, nil
}
