package main

import (
	"context"
	"errors"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"os"
	"path/filepath"
	"strings"
)

func linuxPeripherals(ctx context.Context, root string) ([]inventory.Peripheral, error) {
	devices := []inventory.Peripheral{}
	var collectionErr error
	read := func(path string) string {
		raw, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				collectionErr = err
			}
			return ""
		}
		return strings.TrimSpace(strings.ToValidUTF8(string(raw), ""))
	}
	usb, err := os.ReadDir(filepath.Join(root, "bus/usb/devices"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	input, errInput := os.ReadDir(filepath.Join(root, "class/input"))
	if errInput != nil && !errors.Is(errInput, os.ErrNotExist) {
		return nil, errInput
	}
	if err != nil || errInput != nil {
		return nil, errors.New("sysfs device inventory unavailable")
	}
	for _, entry := range usb {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if strings.Contains(entry.Name(), ":") {
			continue
		}
		base := filepath.Join(root, "bus/usb/devices", entry.Name())
		vendor := read(filepath.Join(base, "idVendor"))
		product := read(filepath.Join(base, "idProduct"))
		if vendor == "" || product == "" {
			continue
		}
		name := read(filepath.Join(base, "product"))
		if name == "" {
			name = "USB " + vendor + ":" + product
		}
		serial := read(filepath.Join(base, "serial"))
		key := vendor + ":" + product + ":" + serial
		if serial == "" {
			key += ":" + entry.Name()
		}
		health := "ok"
		if read(filepath.Join(base, "authorized")) == "0" {
			health = "error"
		}
		devices = append(devices, inventory.Peripheral{ID: peripheralID("usb", key), Name: name, Class: peripheralClass(name), Transport: "usb", Manufacturer: read(filepath.Join(base, "manufacturer")), Serial: serial, Health: health})
	}
	for _, entry := range input {
		if !strings.HasPrefix(entry.Name(), "event") {
			continue
		}
		base := filepath.Join(root, "class/input", entry.Name(), "device")
		name := read(filepath.Join(base, "name"))
		if name == "" {
			continue
		}
		phys := read(filepath.Join(base, "phys"))
		uniq := read(filepath.Join(base, "uniq"))
		key := name + ":" + phys + ":" + uniq
		if phys == "" && uniq == "" {
			key += ":" + entry.Name()
		}
		bus := read(filepath.Join(base, "id/bustype"))
		transport := "input"
		if bus == "0003" {
			transport = "usb"
		} else if bus == "0005" {
			transport = "bluetooth"
		}
		devices = append(devices, inventory.Peripheral{ID: peripheralID("input", key), Name: name, Class: peripheralClass(name), Transport: transport, Serial: uniq, Health: "unknown"})
	}
	if collectionErr != nil {
		return nil, collectionErr
	}
	return devices, nil
}
