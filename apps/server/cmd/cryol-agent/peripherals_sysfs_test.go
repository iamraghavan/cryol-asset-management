package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxPeripheralSysfs(t *testing.T) {
	root := t.TempDir()
	put := func(path, value string) {
		t.Helper()
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("bus/usb/devices/1-2/idVendor", "abcd")
	put("bus/usb/devices/1-2/idProduct", "1234")
	put("bus/usb/devices/1-2/product", "USB Keyboard")
	put("bus/usb/devices/1-2/serial", "keyboard-1")
	put("class/input/event1/device/name", "Bluetooth Mouse")
	put("class/input/event1/device/phys", "bluetooth/input0")
	put("class/input/event1/device/id/bustype", "0005")
	devices, err := linuxPeripherals(context.Background(), root)
	if err != nil || len(devices) != 2 {
		t.Fatalf("sysfs collection: %v, %v", devices, err)
	}
	if devices[0].Class != "keyboard" || devices[1].Class != "mouse" || devices[1].Transport != "bluetooth" {
		t.Fatal("incorrect classification", devices)
	}
}
