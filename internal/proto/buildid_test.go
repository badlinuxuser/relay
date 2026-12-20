package proto

import "testing"

func TestExecutableBuildID(t *testing.T) {
	first, err := ExecutableBuildID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := ExecutableBuildID()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 || first != second {
		t.Fatalf("build id must be a stable SHA-256 hex string, got %q and %q", first, second)
	}
}
