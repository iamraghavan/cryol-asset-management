package app

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testDashboardFeatures(t *testing.T, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	// Legacy clients that omit tags during PATCH must not erase classifications.
	if result := call("GET", "/assets?tag=finance", "", "", 200); !strings.Contains(result.Body.String(), "TEST-01") {
		t.Fatal("normalized tags did not survive legacy asset updates")
	}
	if result := call("GET", "/assets?q=site:chennai", "", "", 200); !strings.Contains(result.Body.String(), "TEST-01") {
		t.Fatal("classification search did not find the asset")
	}
	call("GET", "/assets?tag=bad!tag", "", "", 400)
	call("POST", "/assets", `{"name":"Invalid classification","tags":["bad!tag"]}`, "", 422)
	created := call("POST", "/assets", `{"name":"Classified laptop","tags":["Engineering","site:Chennai","engineering"]}`, "", 201)
	var item assetRecord
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil || len(item.Tags) != 2 {
		t.Fatalf("asset classification was not normalized: %+v (%v)", item, err)
	}
	if result := call("GET", "/dashboard/summary", "", "", 200); !strings.Contains(result.Body.String(), `"tag":"site:chennai","assetCount":2`) {
		t.Fatalf("classification counts missing: %s", result.Body)
	}
	cleared := call("PATCH", "/assets/"+item.ID, `{"name":"Classified laptop","revision":1,"tags":[]}`, "", 200)
	if err := json.Unmarshal(cleared.Body.Bytes(), &item); err != nil || len(item.Tags) != 0 {
		t.Fatal("explicit clearing of tags failed")
	}
	var original struct{ ExpiresAt time.Time }
	now := time.Now()
	if err := json.Unmarshal(call("POST", "/agents/enrollment-tokens", "", "", 201).Body.Bytes(), &original); err != nil {
		t.Fatal(err)
	}
	if lifetime := original.ExpiresAt.Sub(now); lifetime < 5*time.Hour-time.Minute || lifetime > 5*time.Hour+time.Minute {
		t.Fatalf("default token lifetime is %s, expected five hours", lifetime)
	}
	call("PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":0}`, "", 422)
	call("PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":169}`, "", 422)
	call("PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":8}`, "", 200)
	var changed struct{ ExpiresAt time.Time }
	if err := json.Unmarshal(call("POST", "/agents/enrollment-tokens", "", "", 201).Body.Bytes(), &changed); err != nil {
		t.Fatal(err)
	}
	if lifetime := changed.ExpiresAt.Sub(now); lifetime < 8*time.Hour-time.Minute || lifetime > 8*time.Hour+time.Minute {
		t.Fatalf("updated token lifetime is %s, expected eight hours", lifetime)
	}
	// Updating policy never changes already-issued token expiry.
	if changed.ExpiresAt.Sub(original.ExpiresAt) < 3*time.Hour-time.Minute {
		t.Fatal("token policy was not applied at issuance")
	}
	call("PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":5}`, "", 200)
}
