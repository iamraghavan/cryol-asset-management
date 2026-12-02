package main

import (
	"context"
	"howett.net/plist"
	"os"
	"testing"
	"time"
)

func TestMacOSPeripheralPlist(t *testing.T) {
	raw, err := plist.Marshal([]map[string]any{{"USB Product Name": "USB Keyboard", "USB Serial Number": "KBD-001", "USB Vendor Name": "Example", "idVendor": uint64(123), "idProduct": uint64(456), "irrelevantBinary": []byte{0, 1, 2}}}, plist.XMLFormat)
	if err != nil {
		t.Fatal(err)
	}
	devices, err := parseDarwinPeripherals(raw, "IOUSBHostDevice")
	if err != nil || len(devices) != 1 {
		t.Fatal("plist parse failed", err)
	}
	if devices[0].Class != "keyboard" || devices[0].Serial != "KBD-001" || devices[0].Manufacturer != "Example" {
		t.Fatalf("incorrect device: %+v", devices[0])
	}
	if _, err := parseDarwinPeripherals([]byte("not a plist"), "IOHIDDevice"); err == nil {
		t.Fatal("invalid plist accepted")
	}
}

func TestLocalPeripheralCollector(t *testing.T) {
	if os.Getenv("CRYOL_TEST_LOCAL_PERIPHERALS") != "1" {
		t.Skip("set CRYOL_TEST_LOCAL_PERIPHERALS=1 to inspect the local OS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	report := collectPeripheralReport(ctx)
	if report.Status != "complete" {
		t.Fatal("local peripheral collector unavailable")
	}
	t.Logf("Collected %d OS-reported peripheral nodes", len(report.Devices))
	classes := map[string]int{}
	for _, d := range report.Devices {
		classes[d.Class]++
	}
	t.Logf("Device classes: %v", classes)
}
