package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/cryol/cryol-asset-management/apps/server/internal/database"
	"github.com/cryol/cryol-asset-management/apps/server/internal/inventory"
	"github.com/go-chi/chi/v5"
)

func TestAssetOperationsAndPeripheralHistory(t *testing.T) {
	url := os.Getenv("CRYOL_OPERATIONS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires a disposable empty CRYOL_OPERATIONS_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, pool, "admin", []byte("operations integration test password")); err != nil {
		t.Fatal(err)
	}
	session, err := auth.Login(ctx, pool, "admin", "operations integration test password", "")
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "test", "", func(r chi.Router) {
		MountIdentity(r, pool, true)
		MountAssets(r, pool)
		MountAgents(r, pool)
		MountSearch(r, pool)
	})
	call := func(method, path string, body any, want int, credential string) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://cryol.test"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		} else {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	api := func(method, path string, body any, want int) *httptest.ResponseRecorder {
		return call(method, "/api/v1"+path, body, want, "")
	}
	api("PUT", "/organization/profile", map[string]any{"name": "Operations Test", "timezone": "UTC", "currency": "INR", "financialYearMonth": 4, "assetPrefix": "OPS"}, 200)
	create := func(name string, tags []string) assetRecord {
		t.Helper()
		var a assetRecord
		if err := json.Unmarshal(api("POST", "/assets", map[string]any{"name": name, "tags": tags}, 201).Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := create("Finance laptop", []string{"TYPE:Laptop", "department:finance", "type:laptop"})
	b := create("Spare workstation", nil)
	if len(a.Tags) != 2 || a.Tags[1] != "type:laptop" {
		t.Fatalf("tags not normalized: %+v", a.Tags)
	}
	createBad := map[string]any{"name": "Invalid", "tags": []string{"bad!tag"}}
	api("POST", "/assets", createBad, 422)
	if !strings.Contains(api("GET", "/search?q=finance", nil, 200).Body.String(), a.ID) {
		t.Fatal("cross-inventory search omitted asset")
	}
	if !strings.Contains(api("GET", "/assets?tag=department:finance", nil, 200).Body.String(), a.ID) {
		t.Fatal("tag filter failed")
	}
	if strings.Contains(api("GET", "/assets?tag=department:legal", nil, 200).Body.String(), a.ID) {
		t.Fatal("tag filter included wrong records")
	}
	if !strings.Contains(api("GET", "/assets?q=finance", nil, 200).Body.String(), a.ID) {
		t.Fatal("classification search failed")
	}
	if !strings.Contains(api("GET", "/asset-tags", nil, 200).Body.String(), "department:finance") {
		t.Fatal("tag catalog missing")
	}
	api("PATCH", "/assets/tags", map[string]any{"assets": []any{map[string]any{"id": a.ID, "revision": 1}, map[string]any{"id": b.ID, "revision": 999}}, "add": []string{"critical"}}, 409)
	var detail assetRecord
	_ = json.Unmarshal(api("GET", "/assets/"+a.ID, nil, 200).Body.Bytes(), &detail)
	if detail.Revision != 1 {
		t.Fatal("bulk conflict did not roll back")
	}
	api("PATCH", "/assets/tags", map[string]any{"assets": []any{map[string]any{"id": a.ID, "revision": 1}, map[string]any{"id": b.ID, "revision": 1}}, "add": []string{"critical"}, "remove": []string{"department:finance"}}, 200)
	_ = json.Unmarshal(api("GET", "/assets/"+a.ID, nil, 200).Body.Bytes(), &detail)
	if detail.Revision != 2 || strings.Join(detail.Tags, ",") != "critical,type:laptop" {
		t.Fatalf("bulk tags not applied: %+v", detail)
	}
	checkout := map[string]any{"assignee": "Anita Rao", "department": "Finance", "location": "Chennai", "dueDate": time.Now().UTC().Format("2006-01-02"), "condition": "good", "revision": 2}
	var assignment struct{ ID string }
	_ = json.Unmarshal(api("POST", "/assets/"+a.ID+"/assignments", checkout, 201).Body.Bytes(), &assignment)
	checkout["revision"] = 3
	api("POST", "/assets/"+a.ID+"/assignments", checkout, 409)
	api("POST", "/assets/"+a.ID+"/archive", map[string]int{"revision": 3}, 409)
	if !strings.Contains(api("GET", "/assignments?state=active&q=Anita", nil, 200).Body.String(), assignment.ID) {
		t.Fatal("checkout missing from custody list")
	}
	if _, err := pool.Exec(ctx, "UPDATE asset_assignment SET due_date=(now() AT TIME ZONE 'UTC')::date-1 WHERE id=$1", assignment.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(api("GET", "/assignments?state=overdue", nil, 200).Body.String(), assignment.ID) {
		t.Fatal("overdue computation failed")
	}
	returnPath := "/assets/" + a.ID + "/assignments/" + assignment.ID + "/return"
	api("POST", returnPath, map[string]string{"condition": "damaged"}, 422)
	api("POST", returnPath, map[string]string{"condition": "good", "notes": "Charger returned"}, 200)
	api("POST", returnPath, map[string]string{"condition": "good"}, 409)
	api("POST", "/assets/"+a.ID+"/archive", map[string]int{"revision": 4}, 200)
	checkout["revision"] = 5
	api("POST", "/assets/"+a.ID+"/assignments", checkout, 409)
	if !strings.Contains(api("GET", "/assignments?state=returned", nil, 200).Body.String(), "Charger returned") {
		t.Fatal("return condition/history missing")
	}
	var enrollment struct{ Token string }
	// Two operators checking out the same revision must produce one custodian.
	checkout["revision"] = 2
	checkoutBody, _ := json.Marshal(checkout)
	statuses := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			req := httptest.NewRequest("POST", "https://cryol.test/api/v1/assets/"+b.ID+"/assignments", bytes.NewReader(checkoutBody))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			statuses <- w.Code
		}()
	}
	first, second := <-statuses, <-statuses
	if !((first == 201 && second == 409) || (first == 409 && second == 201)) {
		t.Fatalf("concurrent checkouts returned %d and %d", first, second)
	}
	var activeAssignments int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM asset_assignment WHERE asset_id=$1 AND returned_at IS NULL", b.ID).Scan(&activeAssignments); err != nil || activeAssignments != 1 {
		t.Fatal("concurrent custody was not serialized", err)
	}
	_ = json.Unmarshal(api("POST", "/agents/enrollment-tokens", nil, 201).Body.Bytes(), &enrollment)
	agentID := inventory.NewID()
	var agent struct{ Credential string }
	_ = json.Unmarshal(call("POST", "/api/agent/v1/enroll", map[string]string{"installationId": agentID}, 201, enrollment.Token).Body.Bytes(), &agent)
	keyboard := inventory.Peripheral{ID: "pnp:keyboard", Name: "USB Keyboard", Class: "keyboard", Transport: "usb", Health: "ok"}
	mouse := inventory.Peripheral{ID: "pnp:mouse", Name: "USB Mouse", Class: "mouse", Transport: "usb", Health: "ok"}
	start := time.Now().UTC().Add(-10 * time.Minute)
	report := inventory.PeripheralReport{RunID: inventory.NewID(), ScannedAt: start, Status: "complete", Devices: []inventory.Peripheral{keyboard, mouse}}
	send := func(r inventory.PeripheralReport, want int) {
		t.Helper()
		call("POST", "/api/agent/v1/peripherals", r, want, agent.Credential)
	}
	send(report, 200)
	send(report, 200)
	if strings.Contains(api("GET", "/peripheral-events?state=unacknowledged", nil, 200).Body.String(), "USB Keyboard") {
		t.Fatal("initial discovery created an alert")
	}
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(time.Minute)
	report.Devices = []inventory.Peripheral{mouse}
	send(report, 200)
	send(report, 200)
	var events struct {
		Items []struct{ ID, Kind, Name string }
	}
	_ = json.Unmarshal(api("GET", "/peripheral-events?state=unacknowledged", nil, 200).Body.Bytes(), &events)
	if len(events.Items) != 1 || events.Items[0].Kind != "disconnected" || events.Items[0].Name != "USB Keyboard" {
		t.Fatalf("incorrect disconnect alerts: %+v", events)
	}
	api("POST", "/peripheral-events/"+events.Items[0].ID+"/acknowledge", nil, 200)
	api("POST", "/peripheral-events/"+events.Items[0].ID+"/acknowledge", nil, 409)
	report.Devices = []inventory.Peripheral{keyboard}
	send(report, 409)
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(30 * time.Second)
	send(report, 200)
	if strings.Contains(api("GET", "/peripherals?state=connected", nil, 200).Body.String(), "USB Keyboard") {
		t.Fatal("older report rewound connection state")
	}
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(2 * time.Minute)
	report.Status = "unavailable"
	report.Devices = nil
	send(report, 200)
	if !strings.Contains(api("GET", "/peripherals?state=connected", nil, 200).Body.String(), "USB Mouse") {
		t.Fatal("failed collector marked devices disconnected")
	}
	report.RunID = inventory.NewID()
	report.ScannedAt = start.Add(3 * time.Minute)
	report.Status = "complete"
	report.Devices = []inventory.Peripheral{keyboard, mouse}
	send(report, 200)
	_ = json.Unmarshal(api("GET", "/peripheral-events?state=unacknowledged", nil, 200).Body.Bytes(), &events)
	if len(events.Items) != 1 || events.Items[0].Kind != "connected" {
		t.Fatal("reconnection alert missing", events)
	}
	report.RunID = inventory.NewID()
	report.Devices = []inventory.Peripheral{keyboard, keyboard}
	send(report, 422)
	api("POST", "/agents/"+agentID+"/revoke", nil, 200)
	report.Devices = nil
	send(report, 401)
	if _, err := pool.Exec(ctx, "DELETE FROM role_permission WHERE permission_code IN ('assignments.manage','peripherals.manage')"); err != nil {
		t.Fatal(err)
	}
	api("POST", returnPath, map[string]string{"condition": "good"}, 403)
	api("POST", "/peripheral-events/"+events.Items[0].ID+"/acknowledge", nil, 403)
}
