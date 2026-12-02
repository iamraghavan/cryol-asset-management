package main

import (
	"fmt"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"howett.net/plist"
)

func parseDarwinPeripherals(raw []byte, class string) ([]inventory.Peripheral, error) {
	var records []map[string]any
	if _, err := plist.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	devices := []inventory.Peripheral{}
	seen := map[string]bool{}
	for _, record := range records {
		text := func(keys ...string) string {
			for _, key := range keys {
				if value, ok := record[key].(string); ok && value != "" {
					return value
				}
			}
			return ""
		}
		name := text("USB Product Name", "Product", "IORegistryEntryName")
		if name == "" {
			name = class
		}
		serial := text("USB Serial Number", "SerialNumber")
		transport := text("Transport")
		if transport == "" {
			transport = "usb"
			if class == "IOHIDDevice" {
				transport = "hid"
			}
		}
		key := fmt.Sprint(record["idVendor"], ":", record["idProduct"], ":", record["VendorID"], ":", record["ProductID"], ":", serial)
		if serial == "" {
			key += fmt.Sprint(":", record["locationID"], ":", record["LocationID"], ":", record["IORegistryEntryID"])
		}
		id := peripheralID(class, key)
		if seen[id] {
			continue
		}
		seen[id] = true
		devices = append(devices, inventory.Peripheral{ID: id, Name: name, Class: peripheralClass(name), Transport: transport, Manufacturer: text("USB Vendor Name", "Manufacturer"), Serial: serial, Health: "unknown"})
	}
	return devices, nil
}
