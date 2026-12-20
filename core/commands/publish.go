package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// DefaultPackageRegistry is the unified polyglot Krewire registry URL.
const DefaultPackageRegistry = "https://pkg.krewire.com"

// NativeManifest describes metadata extracted directly from a language-native
// manifest file (go.mod, package.json, Cargo.toml, composer.json, pyproject.toml)
// without introducing a duplicate krew-pkg.json manifest.
type NativeManifest struct {
	Lang    string `json:"lang"`
	File    string `json:"file"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// RegisterPublish registers flags for the publish command.
func RegisterPublish(fs *flag.FlagSet) {
	fs.String("dir", ".", "package directory containing a native manifest")
	fs.String("registry", DefaultPackageRegistry, "target Krewire registry URL")
	fs.Bool("dry-run", true, "validate manifest and print publish plan without uploading")
}

// RunPublish validates a package's native manifest and prints/stages the publish plan.
func RunPublish(fs *flag.FlagSet) errs.ExitCode {
	dir := "."
	if f := fs.Lookup("dir"); f != nil && f.Value.String() != "" {
		dir = f.Value.String()
	}
	registry := DefaultPackageRegistry
	if f := fs.Lookup("registry"); f != nil && f.Value.String() != "" {
		registry = strings.TrimRight(f.Value.String(), "/")
	}

	m, err := DetectNativeManifest(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "krew publish: %v\n", err)
		return errs.ExitCodeFailure
	}
	if err := validatePublishVersion(m.Version); err != nil {
		fmt.Fprintf(os.Stderr, "krew publish: %v\n", err)
		return errs.ExitCodeFailure
	}

	fmt.Printf("publish ready: lang=%s name=%s version=%s manifest=%s registry=%s/%s/\n",
		m.Lang, m.Name, m.Version, m.File, registry, m.Lang)
	return errs.ExitCodeSuccess
}

var (
	reGoModName   = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	reTOMLName    = regexp.MustCompile(`(?m)^name\s*=\s*"([^"]+)"`)
	reTOMLVersion = regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`)
)

// DetectNativeManifest inspects dir for a supported native language manifest.
func DetectNativeManifest(dir string) (NativeManifest, error) {
	if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		m := reGoModName.FindStringSubmatch(string(data))
		if len(m) < 2 {
			return NativeManifest{}, fmt.Errorf("go.mod missing module declaration")
		}
		return NativeManifest{Lang: "go", File: "go.mod", Name: m[1], Version: "v0.1.0"}, nil
	}
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			return NativeManifest{}, fmt.Errorf("parse package.json: %w", err)
		}
		return NativeManifest{Lang: "npm", File: "package.json", Name: pkg.Name, Version: pkg.Version}, nil
	}
	if data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml")); err == nil {
		txt := string(data)
		nm := reTOMLName.FindStringSubmatch(txt)
		ver := reTOMLVersion.FindStringSubmatch(txt)
		if len(nm) < 2 || len(ver) < 2 {
			return NativeManifest{}, fmt.Errorf("Cargo.toml missing name or version")
		}
		return NativeManifest{Lang: "rs", File: "Cargo.toml", Name: nm[1], Version: ver[1]}, nil
	}
	if data, err := os.ReadFile(filepath.Join(dir, "composer.json")); err == nil {
		var pkg struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			return NativeManifest{}, fmt.Errorf("parse composer.json: %w", err)
		}
		if pkg.Version == "" {
			pkg.Version = "0.1.0"
		}
		return NativeManifest{Lang: "php", File: "composer.json", Name: pkg.Name, Version: pkg.Version}, nil
	}
	if data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml")); err == nil {
		txt := string(data)
		nm := reTOMLName.FindStringSubmatch(txt)
		ver := reTOMLVersion.FindStringSubmatch(txt)
		if len(nm) < 2 || len(ver) < 2 {
			return NativeManifest{}, fmt.Errorf("pyproject.toml missing name or version")
		}
		return NativeManifest{Lang: "py", File: "pyproject.toml", Name: nm[1], Version: ver[1]}, nil
	}
	return NativeManifest{}, fmt.Errorf("no native manifest found in %s", dir)
}

func validatePublishVersion(v string) error {
	clean := strings.TrimSpace(v)
	if clean == "" {
		return fmt.Errorf("version is required")
	}
	norm := strings.TrimPrefix(clean, "v")
	if norm == "0.0.0" {
		return fmt.Errorf("version %q is not allowed; minimum version is v0.1.0", v)
	}
	return nil
}
