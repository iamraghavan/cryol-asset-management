package main

import (
	"context"
	"encoding/json"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestPeripheralQueueRetriesSameObservationAndRetainsChanges(t *testing.T) {
	var mu sync.Mutex
	var received []string
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var report inventory.PeripheralReport
		if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		attempts++
		received = append(received, report.RunID)
		if attempts == 1 {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	calls := 0
	collect := func(context.Context) inventory.PeripheralReport {
		calls++
		devices := []inventory.Peripheral{}
		if calls == 1 {
			devices = append(devices, inventory.Peripheral{ID: "keyboard", Name: "Keyboard", Class: "keyboard", Transport: "usb", Health: "ok"})
		}
		return inventory.PeripheralReport{RunID: inventory.NewID(), ScannedAt: time.Now().UTC(), Status: "complete", Devices: devices}
	}
	done := make(chan error, 1)
	go func() {
		done <- monitorPeripheralsWithCollector(ctx, server.Client(), identity{Server: server.URL, Credential: "test"}, dir, 10*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)), collect)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(filepath.Join(dir, "peripheral-queue.json"))
		var state peripheralQueue
		if err == nil && json.Unmarshal(raw, &state) == nil && len(state.Reports) == 0 {
			mu.Lock()
			ready := len(received) == 3 && received[0] == received[1] && received[1] != received[2]
			mu.Unlock()
			if ready {
				cancel()
				<-done
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	t.Fatal("retry did not preserve the observation ID and subsequent disconnect")
}
