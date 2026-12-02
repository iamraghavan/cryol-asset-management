package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
)

func peripheralID(source, key string) string {
	sum := sha256.Sum256([]byte(source + ":" + key))
	return source + ":" + hex.EncodeToString(sum[:])
}
func peripheralClass(name string) string {
	n := strings.ToLower(name)
	for _, pair := range [][2]string{{"keyboard", "keyboard"}, {"mouse", "mouse"}, {"touchpad", "mouse"}, {"trackpad", "mouse"}, {"printer", "printer"}, {"camera", "camera"}, {"webcam", "camera"}, {"audio", "audio"}, {"headset", "audio"}, {"speaker", "audio"}, {"microphone", "audio"}, {"monitor", "display"}, {"display", "display"}, {"storage", "storage"}, {"disk", "storage"}, {"hub", "hub"}, {"bluetooth", "bluetooth"}} {
		if strings.Contains(n, pair[0]) {
			return pair[1]
		}
	}
	return "other"
}

type peripheralOutput struct{ bytes.Buffer }

func (b *peripheralOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 2<<20 {
		return 0, errors.New("peripheral output exceeds limit")
	}
	return b.Buffer.Write(p)
}
func peripheralCommand(ctx context.Context, path string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	return peripheralRun(cmd)
}
func peripheralRun(cmd *exec.Cmd) ([]byte, error) {
	var out peripheralOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func collectPeripheralReport(ctx context.Context) inventory.PeripheralReport {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	devices, err := collectPeripherals(ctx)
	report := inventory.PeripheralReport{RunID: inventory.NewID(), ScannedAt: time.Now().UTC(), Status: "unavailable", Devices: []inventory.Peripheral{}}
	if err != nil {
		return report
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].ID < devices[j].ID })
	report.Status = "complete"
	report.Devices = devices
	if report.Validate(time.Now()) != nil {
		report.Status = "unavailable"
		report.Devices = []inventory.Peripheral{}
	}
	return report
}

type peripheralQueue struct {
	Fingerprint string                       `json:"fingerprint"`
	CollectedAt time.Time                    `json:"collectedAt"`
	Reports     []inventory.PeripheralReport `json:"reports"`
}

func monitorPeripherals(ctx context.Context, client *http.Client, id identity, dir string, interval time.Duration, log *slog.Logger) error {
	return monitorPeripheralsWithCollector(ctx, client, id, dir, interval, log, collectPeripheralReport)
}

func monitorPeripheralsWithCollector(ctx context.Context, client *http.Client, id identity, dir string, interval time.Duration, log *slog.Logger, collectReport func(context.Context) inventory.PeripheralReport) error {
	path := filepath.Join(dir, "peripheral-queue.json")
	state := peripheralQueue{}
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &state); err != nil {
			return errors.New("invalid saved peripheral queue; preserve it for recovery")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	flush := func() error {
		for count := 0; len(state.Reports) > 0 && count < 16; count++ {
			raw, _ := json.Marshal(state.Reports[0])
			if _, err := post(ctx, client, id.Server, "peripherals", id.Credential, raw); err != nil {
				if permanent(err) {
					return err
				}
				log.Warn("peripheral observations pending", "error", err)
				return nil
			}
			state.Reports = state.Reports[1:]
			saved, _ := json.Marshal(state)
			if err := atomicWrite(path, saved); err != nil {
				return err
			}
		}
		return nil
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A previously full queue must be drained before testing capacity again.
		if len(state.Reports) >= 512 {
			if err := flush(); err != nil {
				return err
			}
		}
		report := collectReport(ctx)
		payload, _ := json.Marshal(struct {
			Status  string
			Devices []inventory.Peripheral
		}{report.Status, report.Devices})
		digest := sha256.Sum256(payload)
		fingerprint := hex.EncodeToString(digest[:])
		if fingerprint != state.Fingerprint || time.Since(state.CollectedAt) >= 5*time.Minute {
			if len(state.Reports) >= 512 {
				return errors.New("peripheral queue is full (512 observations); restore connectivity before restarting")
			}
			state.Reports = append(state.Reports, report)
			state.Fingerprint = fingerprint
			state.CollectedAt = report.ScannedAt
			raw, _ := json.Marshal(state)
			if err := atomicWrite(path, raw); err != nil {
				return err
			}
		}
		if err := flush(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
