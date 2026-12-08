package app

import (
	"context"
	"encoding/json"
	"errors"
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

func TestIdentityAndOrganization(t *testing.T) {
	url := os.Getenv("CRYOL_IDENTITY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("CRYOL_IDENTITY_TEST_DATABASE_URL requires a separate disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	password := "test account temporary passphrase"
	if err := auth.Bootstrap(ctx, pool, "test-admin", []byte(password)); err != nil {
		t.Fatal(err)
	}
	if err := auth.Bootstrap(ctx, pool, "other-admin", []byte(password)); err != auth.ErrInitialized {
		t.Fatalf("duplicate bootstrap returned %v", err)
	}

	handler := Handler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, "test", "", func(r chi.Router) {
		MountIdentity(r, pool)
		MountAssets(r, pool)
		MountAgents(r, pool)
		MountOperations(r, pool)
	})
	var cookie *http.Cookie
	call := func(method, path, payload, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "https://cryol.test/api/v1"+path, strings.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d, %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	call("GET", "/organization/profile", "", "", 401)
	call("POST", "/auth/login", `{"username":"test-admin","password":"wrong"}`, "", 401)
	login := func() *http.Cookie {
		return call("POST", "/auth/login", `{"username":"test-admin","password":"`+password+`"}`, "https://cryol.test", 200).Result().Cookies()[0]
	}
	cookie = login()
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie flags: %+v", cookie)
	}
	call("GET", "/auth/me", "", "", 200)
	call("POST", "/assets", `{"name":"Test laptop"}`, "", 409)
	profile := `{"name":"Cryol Test","timezone":"UTC","currency":"USD","financialYearMonth":4,"assetPrefix":"IT"}`
	call("PUT", "/organization/profile", profile, "https://other.test", 403)
	call("PUT", "/organization/profile", profile, "", 200)
	if result := call("GET", "/organization/profile", "", "", 200); !strings.Contains(result.Body.String(), "Cryol Test") {
		t.Fatal("saved profile is missing")
	}
	var asset assetRecord
	created := call("POST", "/assets", `{"name":"Test laptop","serial":"TEST-01","manufacturer":"Example","purchaseDate":"2025-05-08","tags":["Finance","site:Chennai"]}`, "", 201)
	if err := json.Unmarshal(created.Body.Bytes(), &asset); err != nil || asset.Number != "IT-000001" || asset.ID == "" {
		t.Fatalf("asset not created: %s", created.Body)
	}
	path := "/assets/" + asset.ID
	call("GET", path, "", "", 200)
	call("PATCH", path, `{"name":"Updated laptop","serial":"TEST-01","manufacturer":"Example","purchaseDate":"2025-05-08","revision":1}`, "", 200)
	call("PATCH", path, `{"name":"Stale write","revision":1}`, "", 409)
	if result := call("GET", "/assets?page=1&q=TEST-01&manufacturer=Example&from=2025-05-01", "", "", 200); !strings.Contains(result.Body.String(), "Updated laptop") {
		t.Fatalf("saved asset missing: %s", result.Body)
	}
	call("POST", path+"/archive", `{"revision":2}`, "", 200)
	if result := call("GET", "/assets?state=active", "", "", 200); strings.Contains(result.Body.String(), "Updated laptop") {
		t.Fatalf("archived asset appears in active view: %s", result.Body)
	}
	if result := call("GET", "/dashboard/summary", "", "", 200); !strings.Contains(result.Body.String(), `"archivedAssets":1`) {
		t.Fatalf("dashboard count missing: %s", result.Body)
	}
	call("POST", path+"/restore", `{"revision":3}`, "", 200)
	if result := call("GET", path, "", "", 200); !strings.Contains(result.Body.String(), "asset.restored") {
		t.Fatalf("asset history missing: %s", result.Body)
	}
	testDashboardFeatures(t, call)
	testBusinessOperations(t, handler, call, cookie)
	if _, err := pool.Exec(ctx, "DELETE FROM role_permission WHERE permission_code='assets.update'"); err != nil {
		t.Fatal(err)
	}
	call("PATCH", path, `{"name":"Unauthorized","revision":4}`, "", 403)
	testAgentInventory(t, handler, call, asset.ID)

	old := cookie
	cookie = login()
	current := cookie
	cookie = old
	call("GET", "/auth/me", "", "", 401)
	cookie = current
	if _, err := pool.Exec(ctx, "DELETE FROM role_permission WHERE permission_code='settings.manage'"); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/organization/profile", profile, "", 403)
	call("PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":6}`, "", 403)
	if _, err := pool.Exec(ctx, "UPDATE user_session SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	call("GET", "/auth/me", "", "", 401)
	cookie = login()
	call("POST", "/auth/logout", "", "", 200)
	call("GET", "/auth/me", "", "", 401)
	var events int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE event='organization.profile.updated'").Scan(&events); err != nil || events != 1 {
		t.Fatalf("expected one audited update, got %d (%v)", events, err)
	}
	var beforeRecoveryUsers int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_user").Scan(&beforeRecoveryUsers); err != nil {
		t.Fatal(err)
	}
	// Recovery must work after bootstrap without discarding application data.
	newPassword := "new recovery test passphrase"
	if err := auth.RecoverAdministrator(ctx, pool, "test-admin", []byte("short")); err == nil {
		t.Fatal("short recovery password was accepted")
	}
	oldToken, err := auth.Login(ctx, pool, "test-admin", password, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE app_user SET active=false WHERE username='test-admin'"); err != nil {
		t.Fatal(err)
	}
	if err := auth.RecoverAdministrator(ctx, pool, " TEST-ADMIN ", []byte(newPassword)); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Current(ctx, pool, oldToken); !errors.Is(err, auth.ErrCredentials) {
		t.Fatalf("previous session survived recovery: %v", err)
	}
	if _, err := auth.Login(ctx, pool, "test-admin", password, ""); !errors.Is(err, auth.ErrCredentials) {
		t.Fatalf("previous password survived recovery: %v", err)
	}
	newLogin := call("POST", "/auth/login", `{"username":"test-admin","password":"`+newPassword+`"}`, "https://cryol.test", 200)
	cookie = newLogin.Result().Cookies()[0]
	call("GET", "/assets/"+asset.ID, "", "", 200)
	if result := call("GET", "/organization/profile", "", "", 200); !strings.Contains(result.Body.String(), "Cryol Test") {
		t.Fatal("organization data changed during recovery")
	}
	// If the operator forgot the old username, creating the requested admin
	// preserves the existing account and avoids renaming audit history.
	if err := auth.RecoverAdministrator(ctx, pool, "admin", []byte(newPassword)); err != nil {
		t.Fatal(err)
	}
	adminToken, err := auth.Login(ctx, pool, "admin", newPassword, "")
	if err != nil {
		t.Fatal(err)
	}
	adminUser, err := auth.Current(ctx, pool, adminToken)
	if err != nil || !adminUser.Can("settings.read") {
		t.Fatalf("recovered account is not an administrator: %+v (%v)", adminUser, err)
	}
	var userCount, recoveryEvents int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app_user").Scan(&userCount); err != nil || userCount != beforeRecoveryUsers+1 {
		t.Fatalf("existing accounts were not preserved: %d (%v)", userCount, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE event='administrator.recovered'").Scan(&recoveryEvents); err != nil || recoveryEvents != 2 {
		t.Fatalf("recovery audit events missing: %d (%v)", recoveryEvents, err)
	}

}

func testAgentInventory(t *testing.T, handler http.Handler, console func(string, string, string, string, int) *httptest.ResponseRecorder, assetID string) {
	t.Helper()
	var enrollment struct{ ID, Token string }
	if err := json.Unmarshal(console("POST", "/agents/enrollment-tokens", "", "", 201).Body.Bytes(), &enrollment); err != nil {
		t.Fatal(err)
	}
	send := func(secure bool, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		scheme := "http"
		if secure {
			scheme = "https"
		}
		req := httptest.NewRequest("POST", scheme+"://cryol.test/api/agent/v1/"+path, strings.NewReader(string(payload)))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", path, w.Code, want, w.Body)
		}
		return w
	}
	id := inventory.NewID()
	input := map[string]string{"installationId": id}
	send(false, "enroll", enrollment.Token, input, 403)
	var agent struct{ Credential string }
	if err := json.Unmarshal(send(true, "enroll", enrollment.Token, input, 201).Body.Bytes(), &agent); err != nil {
		t.Fatal(err)
	}
	send(true, "enroll", enrollment.Token, map[string]string{"installationId": inventory.NewID()}, 401)
	send(true, "heartbeat", agent.Credential, nil, 200)
	snapshot := inventory.Snapshot{Version: 1, RunID: inventory.NewID(), ScannedAt: time.Now().UTC().Add(-time.Minute), AgentVersion: "test",
		Hostname: "endpoint-one", OSFamily: "linux", OSName: "Test Linux", Serial: "SERIAL-123", Architecture: "amd64", LogicalCPUs: 4, SoftwareStatus: "complete",
		Software: []inventory.Software{{ID: "cryol-test", Name: "Cryol test package", Source: "dpkg"}}}
	send(true, "inventory", agent.Credential, snapshot, 200)
	send(true, "inventory", agent.Credential, snapshot, 200)
	firstRun := snapshot.RunID
	snapshot.Hostname = "different"
	send(true, "inventory", agent.Credential, snapshot, 409)
	snapshot.RunID, snapshot.ScannedAt, snapshot.SoftwareStatus, snapshot.Software = inventory.NewID(), time.Now().UTC(), "unavailable", nil
	send(true, "inventory", agent.Credential, snapshot, 200)
	var history struct {
		Items []struct {
			RunID, SoftwareStatus string
			ScannedAt, ReceivedAt time.Time
		}
		HasNext bool
	}
	path := "/agents/" + id + "/inventory-history"
	if err := json.Unmarshal(console("GET", path, "", "", 200).Body.Bytes(), &history); err != nil || len(history.Items) != 2 || history.HasNext {
		t.Fatalf("unexpected inventory history: %+v (%v)", history, err)
	}
	if latest := history.Items[0]; latest.RunID != snapshot.RunID || latest.SoftwareStatus != "unavailable" || latest.ReceivedAt.IsZero() || latest.ScannedAt.IsZero() || history.Items[1].RunID != firstRun {
		t.Fatalf("unexpected history order or scan metadata: %+v", history)
	}
	console("GET", path+"?page=0", "", "", 400)
	console("GET", "/agents/"+inventory.NewID()+"/inventory-history", "", "", 404)
	hardware := console("GET", "/agents/"+id+"/inventory?part=hardware", "", "", 200).Body.String()
	if strings.Contains(hardware, "cryol-test") || !strings.Contains(hardware, "different") {
		t.Fatalf("unexpected hardware report: %s", hardware)
	}
	software := console("GET", "/agents/"+id+"/inventory?part=software", "", "", 200).Body.String()
	if !strings.Contains(software, "Cryol test package") {
		t.Fatalf("last complete software missing: %s", software)
	}
	snapshot.RunID = inventory.NewID()
	snapshot.ScannedAt = time.Now().UTC()
	snapshot.MemoryBytes = 16 << 30
	snapshot.Volumes = []inventory.Volume{{Mount: "/", CapacityBytes: 1000, FreeBytes: 800}}
	snapshot.SoftwareStatus = "complete"
	snapshot.Software = []inventory.Software{{ID: "cryol-test", Name: "Cryol test package", Version: "2.0", Source: "dpkg"}, {ID: "other", Name: "Another package", Version: "1.0", Source: "dpkg"}}
	snapshot.Network = []inventory.Adapter{{Name: "Ethernet", MAC: "00:11:22:33:44:55", Up: true, Addresses: []string{"192.0.2.1/24", "198.51.100.1/24"}}}
	send(true, "inventory", agent.Credential, snapshot, 200)
	if result := console("GET", "/reports/changes", "", "", 200); !strings.Contains(result.Body.String(), `"hardwareChanged":true`) || !strings.Contains(result.Body.String(), `"softwareChanged":true`) {
		t.Fatalf("inventory changes were not detected: %s", result.Body)
	}
	snapshot.RunID = inventory.NewID()
	snapshot.ScannedAt = time.Now().UTC()
	snapshot.Volumes[0].FreeBytes = 700
	snapshot.Software[0], snapshot.Software[1] = snapshot.Software[1], snapshot.Software[0]
	snapshot.Network[0].Addresses[0], snapshot.Network[0].Addresses[1] = snapshot.Network[0].Addresses[1], snapshot.Network[0].Addresses[0]
	send(true, "inventory", agent.Credential, snapshot, 200)
	var changes struct{ Items []json.RawMessage }
	if err := json.Unmarshal(console("GET", "/reports/changes", "", "", 200).Body.Bytes(), &changes); err != nil || len(changes.Items) != 1 {
		t.Fatalf("free-space fluctuation produced a component change: %s (%v)", changes.Items, err)
	}
	if result := console("GET", "/reports/software?q=Cryol", "", "", 200); !strings.Contains(result.Body.String(), "2.0") {
		t.Fatal("software report did not include the latest complete scan")
	}
	if result := console("GET", "/reports/hardware", "", "", 200); !strings.Contains(result.Body.String(), "17179869184") {
		t.Fatal("hardware report is missing physical memory")
	}
	console("PUT", "/agents/"+id+"/asset", `{"assetId":"`+assetID+`"}`, "", 200)
	var summary struct{ Total, Online, Offline, Revoked int }
	if err := json.Unmarshal(console("GET", "/agents/summary", "", "", 200).Body.Bytes(), &summary); err != nil || summary.Total != 1 || summary.Online != 1 {
		t.Fatalf("incorrect endpoint totals: %+v (%v)", summary, err)
	}
	if result := console("GET", "/agents?tag=finance&status=online", "", "", 200); !strings.Contains(result.Body.String(), id) {
		t.Fatal("linked endpoint classification filter failed")
	}
	if result := console("GET", "/dashboard/summary", "", "", 200); !strings.Contains(result.Body.String(), `"endpointCount":1`) {
		t.Fatalf("tag endpoint count missing: %s", result.Body)
	}
	console("GET", "/agents?status=invalid", "", "", 400)
	var list struct {
		Items []struct {
			ID, DeviceID, Hostname, OSName, Serial, Status, AssetID string
			LastSeen                                                time.Time
		}
	}
	if err := json.Unmarshal(console("GET", "/agents?page=1", "", "", 200).Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("unexpected agent list: %+v (%v)", list, err)
	}
	item := list.Items[0]
	if item.ID != id || item.DeviceID == "" || item.Hostname != "different" || item.OSName != "Test Linux" || item.Serial != "SERIAL-123" || item.Status != "online" || item.AssetID != assetID || item.LastSeen.IsZero() {
		t.Fatalf("unexpected agent table row: %+v", item)
	}
	console("PUT", "/agents/"+id+"/asset", `{"assetId":null}`, "", 200)
	if result := console("GET", "/agents?tag=finance", "", "", 200); strings.Contains(result.Body.String(), id) {
		t.Fatal("unlinked endpoint retained an asset classification")
	}
	console("PUT", "/agents/"+id+"/asset", `{"assetId":"`+assetID+`"}`, "", 200)
	console("POST", "/agents/"+id+"/revoke", "", "", 200)
	if result := console("GET", "/agents?tag=finance", "", "", 200); strings.Contains(result.Body.String(), id) {
		t.Fatal("tag classification included a revoked agent")
	}
	if result := console("GET", "/agents?tag=finance&status=revoked", "", "", 200); !strings.Contains(result.Body.String(), id) {
		t.Fatal("explicit revoked classification filter did not find the agent")
	}
	var revokedSummary struct{ Total, Online, Offline, Revoked int }
	if err := json.Unmarshal(console("GET", "/agents/summary", "", "", 200).Body.Bytes(), &revokedSummary); err != nil || revokedSummary.Revoked != 1 || revokedSummary.Online != 0 {
		t.Fatalf("revoked endpoint counted online: %+v (%v)", revokedSummary, err)
	}
	send(true, "heartbeat", agent.Credential, nil, 401)
	send(true, "inventory", agent.Credential, snapshot, 401)
}
