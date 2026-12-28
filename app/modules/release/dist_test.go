package release

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildDist_SingleTargetAndChecksums(t *testing.T) {
	krewDir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	target := DistTarget{
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		AssetName: "krew-" + runtime.GOOS + "-" + runtime.GOARCH,
	}

	rep, err := BuildDist(DistOptions{
		KrewDir: krewDir,
		OutDir:  outDir,
		Version: "0.4.3",
		Targets: []DistTarget{target},
	})
	if err != nil {
		t.Fatalf("BuildDist failed: %v", err)
	}
	if rep.Tag != "v0.4.3" || len(rep.Assets) != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	binData, err := os.ReadFile(rep.Assets[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(binData)
	wantSum := hex.EncodeToString(h[:])
	if rep.Assets[0].SHA256 != wantSum {
		t.Fatalf("SHA256 mismatch: got %s, want %s", rep.Assets[0].SHA256, wantSum)
	}

	sums, err := os.ReadFile(rep.Checksums)
	if err != nil {
		t.Fatal(err)
	}
	wantLine := wantSum + "  " + target.AssetName
	if !strings.Contains(string(sums), wantLine) {
		t.Fatalf("SHA256SUMS %q missing %q", string(sums), wantLine)
	}
}

func TestPreviousReleaseTag(t *testing.T) {
	tags := []string{
		"v0.2.0", "v0.2.1", "v0.2.2", "v0.3.0", "v0.4.3",
		"v0.3.0-nightly.20261216", "v0.3.1-nightly.20261230", "core/v9.0.0", "latest",
	}
	cases := map[string]string{
		"v0.3.1": "v0.3.0", // predecessor, not the later-published but higher v0.4.3
		"v0.3.0": "v0.2.2",
		"v0.4.4": "v0.4.3",
		"v0.5.0": "v0.4.3",
		"v0.2.0": "",
		"bogus":  "",
	}
	for tag, want := range cases {
		if got := previousReleaseTag(tags, tag); got != want {
			t.Errorf("previousReleaseTag(%q) = %q, want %q", tag, got, want)
		}
	}
}
