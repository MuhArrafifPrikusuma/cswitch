package cli

import (
	"maps"
	"testing"
)

func TestShortestUniquePaths(t *testing.T) {
	paths := []string{
		"/a/shared.conf",
		"/deep/a/shared.conf",
		"/b/unique.conf",
	}
	want := map[string]string{
		rootMarker + "/a/shared.conf": "/a/shared.conf",
		"deep/a/shared.conf":          "/deep/a/shared.conf",
		"unique.conf":                 "/b/unique.conf",
	}

	got, err := shortestUniquePaths(paths)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Fatalf("shortestUniquePaths() = %v, want %v", got, want)
	}
	for short, absolute := range got {
		if !safeRelativePath(short) {
			t.Errorf("unsafe generated path %q", short)
		}
		if absolute == "" {
			t.Errorf("missing absolute path for %q", short)
		}
	}
}

func TestPathPartsRejectsReservedMarker(t *testing.T) {
	if _, err := pathParts("/" + rootMarker + "/file"); err == nil {
		t.Fatal("expected reserved marker to be rejected in tracked paths")
	}
}
