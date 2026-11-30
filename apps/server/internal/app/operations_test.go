package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testBusinessOperations(t *testing.T, handler http.Handler, call func(string, string, string, string, int) *httptest.ResponseRecorder, rootCookie *http.Cookie) {
	t.Helper()
	idFrom := func(response *httptest.ResponseRecorder) string {
		t.Helper()
		var result struct{ ID string }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ID == "" {
			t.Fatalf("missing record ID: %s", response.Body)
		}
		return result.ID
	}
	department := idFrom(call("POST", "/operations/departments", `{"name":"Engineering","code":"ENG"}`, "", 200))
	call("POST", "/operations/departments", `{"name":"Duplicate","code":"ENG"}`, "", 409)
	employee := idFrom(call("POST", "/operations/employees", `{"name":"Jane","code":"E-001","departmentId":"`+department+`"}`, "", 200))
	other := idFrom(call("POST", "/operations/employees", `{"name":"Sam","code":"E-002"}`, "", 200))
	asset := idFrom(call("POST", "/assets", `{"name":"Ownership laptop"}`, "", 201))
	assignment := idFrom(call("POST", "/operations/assignments", `{"assetId":"`+asset+`","employeeId":"`+employee+`"}`, "", 200))
	if result := call("GET", "/assets/"+asset, "", "", 200); !strings.Contains(result.Body.String(), `"employeeName":"Jane"`) {
		t.Fatal("current asset owner missing")
	}
	call("POST", "/operations/assignments", `{"assetId":"`+asset+`","employeeId":"`+other+`"}`, "", 409)
	call("POST", "/assets/"+asset+"/archive", `{"revision":2}`, "", 409)
	call("PUT", "/operations/employees/"+employee, `{"name":"Jane","code":"E-001","active":false}`, "", 409)
	call("PUT", "/operations/assignments/"+assignment, "{}", "", 200)
	call("PUT", "/operations/assignments/"+assignment, "{}", "", 409)
	idFrom(call("POST", "/operations/assignments", `{"assetId":"`+asset+`","employeeId":"`+employee+`"}`, "", 200))
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"maintenance","notes":"Keyboard repair"}`, "", 200)
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"available","notes":"Repair complete"}`, "", 409)
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"in_use","notes":"Returned to assigned employee"}`, "", 200)
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"retired","notes":"Replacement approved"}`, "", 200)
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"disposed","notes":"Certified disposal"}`, "", 200)
	call("POST", "/assets/"+asset+"/lifecycle", `{"state":"available","notes":"Invalid reversal"}`, "", 409)
	if result := call("GET", "/assets/"+asset+"/lifecycle", "", "", 200); !strings.Contains(result.Body.String(), "Keyboard repair") {
		t.Fatal("lifecycle history missing")
	}
	concurrentLicense := idFrom(call("POST", "/operations/licenses", `{"product":"Concurrent entitlement","seats":1}`, "", 200))
	responses := make(chan *httptest.ResponseRecorder, 2)
	for _, person := range []string{employee, other} {
		go func(person string) {
			req := httptest.NewRequest("POST", "https://cryol.test/api/v1/operations/allocations", strings.NewReader(`{"licenseId":"`+concurrentLicense+`","employeeId":"`+person+`"}`))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(rootCookie)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			responses <- w
		}(person)
	}
	successes := 0
	winner := ""
	for range 2 {
		result := <-responses
		if result.Code == 200 {
			successes++
			winner = idFrom(result)
		} else if result.Code != 409 {
			t.Fatalf("concurrent allocation returned %d: %s", result.Code, result.Body)
		}
	}
	// Check results before releasing the winner: release only after both requests
	// complete so the second request cannot legitimately reuse the freed seat.
	if successes != 1 {
		t.Fatalf("concurrent requests allocated %d seats from capacity one", successes)
	}
	call("PUT", "/operations/allocations/"+winner, "{}", "", 200)
	license := idFrom(call("POST", "/operations/licenses", `{"product":"Design suite","seats":1}`, "", 200))
	allocation := idFrom(call("POST", "/operations/allocations", `{"licenseId":"`+license+`","employeeId":"`+employee+`"}`, "", 200))
	call("POST", "/operations/allocations", `{"licenseId":"`+license+`","employeeId":"`+other+`"}`, "", 409)
	call("PUT", "/operations/employees/"+employee, `{"name":"Jane","code":"E-001","active":false}`, "", 409)
	if result := call("GET", "/operations/licenses", "", "", 200); !strings.Contains(result.Body.String(), `"allocated":1`) {
		t.Fatal("allocated seat count missing")
	}
	if result := call("GET", "/operations/summary", "", "", 200); !strings.Contains(result.Body.String(), `"allocatedSeats":1`) {
		t.Fatal("business summary omitted allocated seats")
	}
	call("PUT", "/operations/allocations/"+allocation, "{}", "", 200)
	call("PUT", "/operations/employees/"+employee, `{"name":"Jane","code":"E-001","active":false}`, "", 200)
	call("POST", "/operations/allocations", `{"licenseId":"`+license+`","employeeId":"`+employee+`"}`, "", 409)
	call("POST", "/operations/assignments", `{"assetId":"`+asset+`","employeeId":"`+other+`"}`, "", 409)
	var current struct{ ID string }
	if err := json.Unmarshal(call("GET", "/auth/me", "", "", 200).Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	call("PUT", "/administration/accounts/"+current.ID, `{"role":"inventory-auditor","active":true}`, "", 409)
	password := "Disposable auditor passphrase"
	auditor := idFrom(call("POST", "/administration/accounts", `{"username":"test-auditor","password":"`+password+`","role":"inventory-auditor"}`, "", 201))
	call("POST", "/administration/accounts", `{"username":"test-operator","password":"`+password+`","role":"inventory-operator"}`, "", 201)
	send := func(cookie *http.Cookie, method, path, payload string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://cryol.test/api/v1"+path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	session := send(nil, "POST", "/auth/login", `{"username":"test-auditor","password":"`+password+`"}`, 200).Result().Cookies()[0]
	send(session, "GET", "/assets", "", 200)
	send(session, "GET", "/reports/hardware", "", 200)
	send(session, "POST", "/operations/departments", `{"name":"Denied","code":"NO"}`, 403)
	send(session, "PUT", "/administration/enrollment-policy", `{"enrollmentTokenHours":8}`, 403)
	send(session, "GET", "/administration/accounts", "", 403)
	send(nil, "GET", "/operations/employees", "", 401)
	send(rootCookie, "PUT", "/administration/accounts/"+auditor, `{"role":"inventory-operator","active":true}`, 200)
	send(session, "GET", "/assets", "", 401)
	newSession := send(nil, "POST", "/auth/login", `{"username":"test-auditor","password":"`+password+`"}`, 200).Result().Cookies()[0]
	operatorAsset := idFrom(send(newSession, "POST", "/assets", `{"name":"Operator registration"}`, 201))
	send(newSession, "POST", "/assets/"+operatorAsset+"/lifecycle", `{"state":"retired","notes":"Operator retirement"}`, 200)
	send(newSession, "POST", "/assets/"+operatorAsset+"/lifecycle", `{"state":"disposed","notes":"Unauthorized disposal"}`, 403)
	send(newSession, "POST", "/operations/employees", `{"name":"Denied","code":"NO"}`, 403)
}
