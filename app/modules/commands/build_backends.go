package commands

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/krewire/krew/app/modules/buildinfo"
)

// DefaultBuildBackend is the default compiler backend for `krew build --bin`.
const DefaultBuildBackend = "go"

// BuildBackend describes a supported binary compilation backend.
type BuildBackend struct {
	Name        string
	Aliases     []string
	Toolchain   string
	Description string
}

var buildBackends = []BuildBackend{
	{Name: "go", Toolchain: "go", Description: "Standard Go compiler (CGO_ENABLED=0, trimmed, stripped)"},
	{Name: "static", Toolchain: "go", Description: "Fully static Go binary with -extldflags '-static'"},
	{Name: "debug", Toolchain: "go", Description: "Unoptimized Go binary with debug symbols (-N -l)"},
	{Name: "race", Toolchain: "go", Description: "Go race-detector binary (CGO_ENABLED=1, -race)"},
	{Name: "gccgo", Toolchain: "gccgo", Description: "Go binary compiled using the gccgo backend"},
	{Name: "tinygo", Toolchain: "tinygo", Description: "Compact binary compiled using TinyGo"},
	{Name: "rust", Aliases: []string{"cargo"}, Toolchain: "cargo", Description: "Rust release binary via cargo build --release"},
	{Name: "c", Aliases: []string{"cc"}, Toolchain: "cc", Description: "C binary via $CC (defaults to cc)"},
	{Name: "zig", Toolchain: "zig", Description: "Native binary compiled using zig build-exe"},
}

// SupportedBuildBackends returns a copy of all supported binary build backends.
func SupportedBuildBackends() []BuildBackend {
	out := make([]BuildBackend, len(buildBackends))
	copy(out, buildBackends)
	return out
}

func normalizeBuildBackend(raw string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return DefaultBuildBackend, nil
	}
	for _, b := range buildBackends {
		if b.Name == key {
			return b.Name, nil
		}
		for _, a := range b.Aliases {
			if a == key {
				return b.Name, nil
			}
		}
	}
	names := make([]string, 0, len(buildBackends))
	for _, b := range buildBackends {
		names = append(names, b.Name)
	}
	return "", fmt.Errorf("unsupported build backend %q (supported: %s)", raw, strings.Join(names, ", "))
}

func buildBinaryCommand(backend, root, binPath, entry string) (*exec.Cmd, error) {
	canon, err := normalizeBuildBackend(backend)
	if err != nil {
		return nil, err
	}

	var cmd *exec.Cmd
	env := os.Environ()

	switch canon {
	case "go":
		cmd = exec.Command("go", "build", "-trimpath", "-ldflags="+buildinfo.LDFlags(true), "-o", binPath, entry)
		if os.Getenv("CGO_ENABLED") == "" {
			env = append(env, "CGO_ENABLED=0")
		}
	case "static":
		ld := strings.TrimSpace(buildinfo.LDFlags(true) + " -extldflags '-static'")
		cmd = exec.Command("go", "build", "-trimpath", "-ldflags="+ld, "-o", binPath, entry)
		env = append(env, "CGO_ENABLED=0")
	case "debug":
		cmd = exec.Command("go", "build", "-gcflags=all=-N -l", "-o", binPath, entry)
		if os.Getenv("CGO_ENABLED") == "" {
			env = append(env, "CGO_ENABLED=0")
		}
	case "race":
		cmd = exec.Command("go", "build", "-race", "-o", binPath, entry)
		env = append(env, "CGO_ENABLED=1")
	case "gccgo":
		if _, err := exec.LookPath("gccgo"); err != nil {
			return nil, fmt.Errorf("backend %q requires gccgo in PATH", canon)
		}
		cmd = exec.Command("go", "build", "-compiler=gccgo", "-o", binPath, entry)
	case "tinygo":
		if _, err := exec.LookPath("tinygo"); err != nil {
			return nil, fmt.Errorf("backend %q requires tinygo in PATH", canon)
		}
		cmd = exec.Command("tinygo", "build", "-no-debug", "-o", binPath, entry)
	case "rust":
		if _, err := exec.LookPath("cargo"); err != nil {
			return nil, fmt.Errorf("backend %q requires cargo in PATH", canon)
		}
		cmd = exec.Command("cargo", "build", "--release")
	case "c":
		cc := strings.TrimSpace(os.Getenv("CC"))
		if cc == "" {
			cc = "cc"
		}
		if _, err := exec.LookPath(cc); err != nil {
			return nil, fmt.Errorf("backend %q requires %s in PATH", canon, cc)
		}
		src := entry
		if src == "." {
			src = "main.c"
		}
		if !filepath.IsAbs(src) && !strings.HasSuffix(src, ".c") {
			src = filepath.Join(src, "main.c")
		}
		cmd = exec.Command(cc, "-O2", "-o", binPath, src)
	case "zig":
		if _, err := exec.LookPath("zig"); err != nil {
			return nil, fmt.Errorf("backend %q requires zig in PATH", canon)
		}
		src := entry
		if src == "." {
			src = "src/main.zig"
		}
		cmd = exec.Command("zig", "build-exe", "-O", "ReleaseFast", "-femit-bin="+binPath, src)
	}

	cmd.Dir = root
	cmd.Env = env
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd, nil
}
