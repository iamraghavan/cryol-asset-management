package main

import (
	"context"
	"encoding/json"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// PresentOnly queries the same Plug and Play inventory used by Device Manager.
func collectPeripherals(ctx context.Context) ([]inventory.Peripheral, error) {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=New-Object System.Text.UTF8Encoding; $devices=@(Get-PnpDevice -PresentOnly | Where-Object { $_.Class -in @('Keyboard','Mouse','HIDClass','USB','Bluetooth','Monitor','AudioEndpoint','Media','Camera','Image','Printer','PrintQueue','DiskDrive','Ports','SmartCardReader') } | Select-Object InstanceId,FriendlyName,Class,Status); ConvertTo-Json -InputObject $devices -Compress`
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	raw, err := peripheralRun(cmd)
	if err != nil {
		return nil, err
	}
	var records []struct {
		InstanceID   string
		FriendlyName string
		Class        string
		Status       string
	}
	if err := json.Unmarshal(bytesTrimBOM(raw), &records); err != nil {
		return nil, err
	}
	devices := []inventory.Peripheral{}
	for _, r := range records {
		name := r.FriendlyName
		if name == "" {
			name = r.Class
		}
		if name == "" {
			name = "PnP device"
		}
		health := "unknown"
		if r.Status == "OK" {
			health = "ok"
		} else if r.Status == "Error" || r.Status == "Degraded" {
			health = "error"
		}
		transport := "system"
		for _, bus := range []string{"USB", "HID", "BTH", "ACPI", "PCI", "SWD"} {
			if strings.HasPrefix(strings.ToUpper(r.InstanceID), bus) {
				transport = strings.ToLower(bus)
				break
			}
		}
		class := peripheralClass(r.Class + " " + name)
		if r.Class == "HIDClass" && class == "other" {
			class = "hid"
		}
		devices = append(devices, inventory.Peripheral{ID: peripheralID("pnp", r.InstanceID), Name: name, Class: class, Transport: transport, Health: health})
	}
	return devices, nil
}

func bytesTrimBOM(raw []byte) []byte { return []byte(strings.TrimPrefix(string(raw), "\ufeff")) }
