package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEnrollmentContextPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	write := func(organization string) {
		data, _ := json.Marshal(identity{Server: "https://cryol.test", Organization: organization})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("second")
	if err := verifyEnrollmentContext(path, "https://cryol.test/", "second", false); err != nil {
		t.Fatal(err)
	}
	if err := verifyEnrollmentContext(path, "https://cryol.test", "default", false); err == nil {
		t.Fatal("repair accepted a different organization")
	}
	if err := verifyEnrollmentContext(path, "https://other.test", "second", false); err == nil {
		t.Fatal("repair accepted a different server")
	}
	write("")
	if err := verifyEnrollmentContext(path, "https://cryol.test", "default", false); err != nil {
		t.Fatal("legacy default enrollment rejected", err)
	}
}
