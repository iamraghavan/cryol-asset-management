package app

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeTags(t *testing.T) {
	got, err := normalizeTags([]string{" Finance ", "site:Chennai", "finance", "High Priority"})
	want := []string{"finance", "high-priority", "site:chennai"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v (%v), want %v", got, err, want)
	}
	for _, tags := range [][]string{{""}, {"bad?tag"}, {strings.Repeat("a", 49)}, make([]string, 33)} {
		if _, err := normalizeTags(tags); err == nil {
			t.Fatalf("invalid tags accepted: %v", tags)
		}
	}
	empty, err := normalizeTags([]string{})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal("explicit empty array must clear tags")
	}
	omitted, err := normalizeTags(nil)
	if err != nil || omitted != nil {
		t.Fatal("omitted tags must preserve an existing classification")
	}
}
