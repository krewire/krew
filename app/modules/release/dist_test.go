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
