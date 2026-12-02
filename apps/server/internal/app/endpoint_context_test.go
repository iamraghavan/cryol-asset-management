package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/cryol/cryol-asset-management/apps/server/internal/database"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"github.com/go-chi/chi/v5"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestEndpointContextAndLiveAlerts(t *testing.T) {
	url := os.Getenv("CRYOL_CONTEXT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires disposable empty CRYOL_CONTEXT_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, pool, "admin", []byte("endpoint context test password")); err != nil {
		t.Fatal(err)
	}
	token, err := auth.Login(ctx, pool, "admin", "endpoint context test password", "")
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "test", "", func(r chi.Router) { MountIdentity(r, pool, &SSO{}); MountAssets(r, pool); MountAgents(r, pool) })
	call := func(method, path string, body any, want int, credential string) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://cryol.test"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		} else {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	api := func(method, path string, body any, want int) *httptest.ResponseRecorder {
		return call(method, "/api/v1"+path, body, want, "")
	}
	api("PUT", "/organization/profile", map[string]any{"name": "Context Test", "timezone": "UTC", "currency": "INR", "financialYearMonth": 4, "assetPrefix": "CTX"}, 200)
	if !strings.Contains(api("GET", "/classification-options", nil, 200).Body.String(), "Human resources") {
		t.Fatal("classification defaults missing")
	}
	api("POST", "/classification-categories", map[string]string{"code": "cost-center", "label": "Cost center"}, 201)
	api("POST", "/classification-categories", map[string]string{"code": "cost-center", "label": "Duplicate"}, 409)
	api("POST", "/classification-options", map[string]string{"category": "cost-center", "value": "cc104", "label": "CC104"}, 201)
	api("POST", "/classification-options", map[string]string{"category": "cost-center", "value": "cc104", "label": "CC104"}, 409)
	if !strings.Contains(api("GET", "/classification-options", nil, 200).Body.String(), "cost-center:cc104") {
		t.Fatal("dynamic category value did not persist")
	}
	var asset assetRecord
	_ = json.Unmarshal(api("POST", "/assets", map[string]any{"name": "Finance desktop", "tags": []string{"department:finance"}}, 201).Body.Bytes(), &asset)
	var enrollment struct{ Token string }
	_ = json.Unmarshal(api("POST", "/agents/enrollment-tokens", nil, 201).Body.Bytes(), &enrollment)
	agentID := inventory.NewID()
	var agent struct{ Credential string }
	_ = json.Unmarshal(call("POST", "/api/agent/v1/enroll", map[string]string{"installationId": agentID}, 201, enrollment.Token).Body.Bytes(), &agent)
	api("PUT", "/agents/"+agentID+"/asset", map[string]string{"assetId": asset.ID}, 200)
	api("PATCH", "/agents/"+agentID+"/tags", map[string]any{"tags": []string{"LOCATION:Chennai"}, "revision": 2}, 200)
	api("PATCH", "/agents/"+agentID+"/tags", map[string]any{"tags": []string{"stale"}, "revision": 2}, 409)
	keyboard := inventory.Peripheral{ID: "pnp:keyboard", Name: "Office keyboard", Class: "keyboard", Transport: "usb", Health: "ok"}
	mouse := inventory.Peripheral{ID: "pnp:mouse", Name: "Office mouse", Class: "mouse", Transport: "usb", Health: "ok"}
	start := time.Now().UTC().Add(-time.Minute)
	snapshot := inventory.Snapshot{Version: 1, RunID: inventory.NewID(), ScannedAt: start, AgentVersion: "test", Hostname: "FINANCE-PC", OSFamily: "windows", OSName: "Windows test", Architecture: "amd64", LogicalCPUs: 4, SoftwareStatus: "unavailable", PeripheralStatus: "complete", Peripherals: []inventory.Peripheral{keyboard, mouse}}
	call("POST", "/api/agent/v1/inventory", snapshot, 200, agent.Credential)
	var endpoint struct {
		ID, Hostname                         string
		Tags, InheritedTags, EffectiveTags   []string
		Revision, ConnectedCount, AlertCount int
	}
	_ = json.Unmarshal(api("GET", "/agents/"+agentID, nil, 200).Body.Bytes(), &endpoint)
	if endpoint.Hostname != "FINANCE-PC" || endpoint.ConnectedCount != 2 || endpoint.Revision != 3 || len(endpoint.EffectiveTags) != 2 {
		t.Fatalf("incorrect endpoint context: %+v", endpoint)
	}
	if !strings.Contains(api("GET", "/agents?tag=department:finance&q=FINANCE", nil, 200).Body.String(), agentID) {
		t.Fatal("endpoint classification filter failed")
	}
	api("PATCH", "/agents/"+agentID+"/peripherals/pnp%3Akeyboard/tags", map[string]any{"tags": []string{"critical", "type:keyboard"}, "revision": 1}, 200)
	api("PATCH", "/agents/"+agentID+"/peripherals/pnp:keyboard/tags", map[string]any{"tags": []string{"stale"}, "revision": 1}, 409)
	api("PATCH", "/agents/"+agentID+"/peripherals/pnp:mouse/tags", map[string]any{"tags": []string{"bad tag"}, "revision": 1}, 422)
	devices := api("GET", "/peripherals?agent="+agentID+"&tag=department:finance", nil, 200).Body.String()
	if !strings.Contains(devices, "Office keyboard") || !strings.Contains(devices, "location:chennai") {
		t.Fatal("peripheral inheritance missing", devices)
	}
	if strings.Contains(api("GET", "/peripherals?agent="+agentID+"&class=mouse", nil, 200).Body.String(), "Office keyboard") {
		t.Fatal("device type filter failed")
	}
	if !strings.Contains(api("GET", "/assets/"+asset.ID+"/endpoints", nil, 200).Body.String(), "FINANCE-PC") {
		t.Fatal("asset monitoring link missing")
	}
	if !strings.Contains(api("GET", "/classification-tags", nil, 200).Body.String(), `"peripheralCount":2`) {
		t.Fatal("classification catalog counts missing")
	}
	report := inventory.PeripheralReport{RunID: inventory.NewID(), ScannedAt: start.Add(5 * time.Second), Status: "complete", Devices: []inventory.Peripheral{mouse}}
	send := func() { call("POST", "/api/agent/v1/peripherals", report, 200, agent.Credential) }
	send()
	var events struct {
		Items []struct {
			ID, Kind, Severity  string
			IsNew               *bool
			ResolvedAt          *time.Time
			Tags, InheritedTags []string
		}
	}
	_ = json.Unmarshal(api("GET", "/peripheral-events?agent="+agentID+"&state=unacknowledged", nil, 200).Body.Bytes(), &events)
	if len(events.Items) != 1 || events.Items[0].Severity != "critical" {
		t.Fatalf("critical disconnect not classified: %+v", events)
	}
	disconnectID := events.Items[0].ID
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(10 * time.Second)
	report.Devices = []inventory.Peripheral{keyboard, mouse}
	send()
	_ = json.Unmarshal(api("GET", "/peripheral-events?agent="+agentID+"&state=unacknowledged", nil, 200).Body.Bytes(), &events)
	if len(events.Items) != 1 || events.Items[0].Kind != "connected" || events.Items[0].IsNew == nil || *events.Items[0].IsNew {
		t.Fatal("reconnection classification or stale alert resolution failed", events)
	}
	api("POST", "/peripheral-events/"+disconnectID+"/acknowledge", nil, 409)
	api("POST", "/peripheral-events/acknowledge", map[string]any{"ids": []string{events.Items[0].ID}, "note": "Approved keyboard reconnection"}, 200)
	history := api("GET", "/peripheral-events?agent="+agentID+"&device=pnp:keyboard", nil, 200).Body.String()
	if !strings.Contains(history, "Approved keyboard reconnection") || !strings.Contains(history, "critical") {
		t.Fatal("review note and classification history missing")
	}
	// A live stream publishes newly committed, endpoint-scoped connection changes.
	server := httptest.NewServer(handler)
	defer server.Close()
	streamCtx, stopStream := context.WithTimeout(ctx, 8*time.Second)
	defer stopStream()
	req, _ := http.NewRequestWithContext(streamCtx, "GET", server.URL+"/api/v1/peripheral-events/stream?agent="+agentID, nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	scanner := bufio.NewScanner(response.Body)
	ready := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), `"ready":true`) {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("live stream did not become ready")
	}
	printer := inventory.Peripheral{ID: "usb:printer", Name: "New office printer", Class: "printer", Transport: "usb", Health: "ok"}
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(15 * time.Second)
	report.Devices = []inventory.Peripheral{keyboard, mouse, printer}
	send()
	live := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			var update struct {
				Name  string `json:"name"`
				IsNew bool   `json:"isNew"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &update) == nil && update.Name == "New office printer" && update.IsNew {
				live = true
				break
			}
		}
	}
	if !live {
		t.Fatal("new-device notification not delivered", scanner.Err())
	}
	stopStream()
	_ = response.Body.Close()
	hub := inventory.Peripheral{ID: "usb:hub", Name: "OS USB controller", Class: "hub", Transport: "usb", Health: "ok"}
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(20 * time.Second)
	report.Devices = append(report.Devices, hub)
	send()
	if strings.Contains(api("GET", "/peripherals?agent="+agentID+"&view=user", nil, 200).Body.String(), "OS USB controller") {
		t.Fatal("user view contains infrastructure")
	}
	if !strings.Contains(api("GET", "/peripherals?agent="+agentID+"&view=system", nil, 200).Body.String(), "OS USB controller") {
		t.Fatal("system inventory was lost")
	}
	if strings.Contains(api("GET", "/peripheral-events?agent="+agentID+"&view=user&state=unacknowledged", nil, 200).Body.String(), "OS USB controller") {
		t.Fatal("system event polluted user alerts")
	}
	var summary struct{ Connected, Unacknowledged, SystemCount int }
	_ = json.Unmarshal(api("GET", "/peripherals/summary?agent="+agentID+"&view=user", nil, 200).Body.Bytes(), &summary)
	if summary.Connected != 3 || summary.SystemCount != 1 || summary.Unacknowledged != 1 {
		t.Fatalf("inconsistent scoped peripheral counts: %+v", summary)
	}
	if !strings.Contains(api("GET", "/agents?state=alerts", nil, 200).Body.String(), agentID) {
		t.Fatal("endpoint alert filter missing")
	}
	// History keeps labels at the time of observation, even after reclassification.
	api("PATCH", "/agents/"+agentID+"/tags", map[string]any{"tags": []string{"location:delhi"}, "revision": 3}, 200)
	if !strings.Contains(api("GET", "/peripheral-events?tag=location:chennai", nil, 200).Body.String(), "New office printer") {
		t.Fatal("historical classification was lost")
	}
	if strings.Contains(api("GET", "/peripherals?tag=location:chennai", nil, 200).Body.String(), "New office printer") {
		t.Fatal("current classification was not updated")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM role_permission WHERE permission_code IN ('assets.read','agents.read')"); err != nil {
		t.Fatal(err)
	}
	safe := api("GET", "/peripheral-events", nil, 200).Body.String()
	if strings.Contains(safe, "department:finance") || strings.Contains(safe, "location:chennai") {
		t.Fatal("history leaked inherited classifications without read permissions")
	}
	api("PATCH", "/agents/"+agentID+"/tags", map[string]any{"tags": []string{"forbidden"}, "revision": 4}, 403)
}
