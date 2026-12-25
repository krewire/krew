package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
)

func TestParseByteSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"512B", 512},
		{"1KB", 1024},
		{"2MB", 2 * 1024 * 1024},
		{"1.5MiB", int64(1.5 * 1024 * 1024)},
		{"1024", 1024},
	}
	for _, tc := range cases {
		got, err := parseByteSize(tc.in)
		if err != nil {
			t.Fatalf("parseByteSize(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("parseByteSize(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	if _, err := parseByteSize("bad"); err == nil {
		t.Fatal("expected error for invalid byte size")
	}
}

func TestParsePprofInuseTotal(t *testing.T) {
	sample := `File: pkg.test
Type: inuse_space
Showing nodes accounting for 524339B, 100% of 524339B total
      flat  flat%   sum%        cum   cum%`
	got, ok := parsePprofInuseTotal(sample)
	if !ok || got != 524339 {
		t.Fatalf("parsePprofInuseTotal = (%d, %v), want (524339, true)", got, ok)
	}
	if z, ok := parsePprofInuseTotal("Showing nodes accounting for 0, 0% of 0 total"); !ok || z != 0 {
		t.Fatalf("parsePprofInuseTotal(0) = (%d, %v), want (0, true)", z, ok)
	}
}

func TestRunTestMemleak_DetectsLeakAndPassesClean(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/memleakcheck\n\ngo 1.27.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cleanTest := `package memleakcheck

import "testing"

func TestClean(t *testing.T) {
	buf := make([]byte, 64)
	_ = buf
}
`
	if err := os.WriteFile(filepath.Join(tmp, "clean_test.go"), []byte(cleanTest), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	opts := MemleakOptions{
		Enabled:        true,
		Runs:           3,
		ThresholdBytes: defaultMemleakThresholdBytes,
	}
	code := runTestMemleak(tmp, []string{"./..."}, opts, os.Environ(), &stdout, &stderr)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("clean package got exit %v, stderr=%s", code, stderr.String())
	}

	// Now introduce an intentional 2MB-per-run global retention leak.
	leakTest := `package memleakcheck

import "testing"

var retained [][]byte

func TestLeak(t *testing.T) {
	buf := make([]byte, 2*1024*1024)
	for i := range buf {
		buf[i] = 1
	}
	retained = append(retained, buf)
}
`
	if err := os.WriteFile(filepath.Join(tmp, "leak_test.go"), []byte(leakTest), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	code = runTestMemleak(tmp, []string{"./..."}, opts, os.Environ(), &stdout, &stderr)
	if code != errs.ExitCodeFailure {
		t.Fatalf("leaking package got exit %v, want ExitCodeFailure; stdout=%s", code, stdout.String())
	}
	if !strings.Contains(stderr.String(), "LEAK") {
		t.Fatalf("expected LEAK diagnostic in stderr, got: %s", stderr.String())
	}
}

func TestRunGoWorkMemleak_RootWorkspace(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "modA"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.work"), []byte("go 1.27.1\n\nuse ./modA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "modA", "go.mod"), []byte("module example.com/moda\n\ngo 1.27.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "modA", "a_test.go"), []byte("package moda\nimport \"testing\"\nfunc TestOK(t *testing.T) {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	opts := MemleakOptions{Enabled: true, Runs: 3, ThresholdBytes: 4 * defaultMemleakThresholdBytes}
	if code := runGoWorkMemleak(tmp, opts, os.Environ(), &stdout, &stderr); code != errs.ExitCodeSuccess {
		t.Fatalf("runGoWorkMemleak got exit %v, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "example.com/moda") {
		t.Fatalf("expected example.com/moda in output, got: %s", stdout.String())
	}
}
