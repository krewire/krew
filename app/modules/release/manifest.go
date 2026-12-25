package release

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	kiwver "github.com/krewire/krew/app/modules/version"
	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/core/version"
	ver "pkg.krewire.com/go/core/version"
)

// Manifest describes a module's location and version file within the workspace.
// It is the single source of truth for the release topology.
type Manifest struct {
	Name        string
	Dir         string // workspace-relative directory
	VersionFile string // module-relative path to the file declaring Version
	Tier        model.Tier
}

// Modules lists the ecosystem modules in dependency order (dependencies first).
var Modules = []Manifest{
	{Name: "krewire", Dir: "go", VersionFile: "core/version/version.go", Tier: model.TierFree},
	{Name: "krew", Dir: "krew", VersionFile: "app/modules/version/version.go", Tier: model.TierEnterprise},
	{Name: "auth", Dir: "auth", VersionFile: "version/version.go", Tier: model.TierFree},
	{Name: "cloud", Dir: "cloud", VersionFile: "version/version.go", Tier: model.TierFree},
	{Name: "dash", Dir: "dash", VersionFile: "version/version.go", Tier: model.TierFree},
}

// dependents maps each module to the modules that require it.
var dependents = map[string][]string{
	"krewire": {"krew", "auth", "cloud", "dash"},
	"krew":    {},
	"auth":    {"cloud", "dash"},
	"cloud":   {},
	"dash":    {},
}

// DefaultRequirements maps each module to the static default versions of ecosystem
// modules it requires. It is used only by release planning when a dependent's
// version file is not checked out; the compatibility gates (`krew compat`,
// `krew release --qualify`) never substitute these values for a missing module.
// The krew entry is krew's own compiled-in declaration, so it cannot drift.
var DefaultRequirements = map[string]map[string]version.Version{
	"krewire": {},
	"krew":    kiwver.EcosystemRequires,
	"auth": {
		"krewire": ver.MustParseVersion("0.6.0"),
	},
	"cloud": {
		"krewire": ver.MustParseVersion("0.6.0"),
		"auth":    ver.MustParseVersion("0.3.0"),
	},
	"dash": {
		"krewire": ver.MustParseVersion("0.6.0"),
		"auth":    ver.MustParseVersion("0.3.0"),
	},
	"agent": {
		"krewire": ver.MustParseVersion("0.6.0"),
	},
}

var (
	versionDeclRe = regexp.MustCompile(`var\s+(?:Current)?Version\s*=\s*(?:[A-Za-z_][A-Za-z0-9_]*\.)?MustParseVersion\("([^"]+)"\)`)
	reqItemRe     = regexp.MustCompile(`"([a-zA-Z0-9_-]+)"\s*:\s*(?:[A-Za-z_][A-Za-z0-9_]*\.)?MustParseVersion\("([^"]+)"\)`)
)

// FindWorkspaceRoot walks up from working directory or executable location to locate the ecosystem workspace root.
func FindWorkspaceRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		// The ecosystem workspace root contains the foundational go repo
		if _, err := os.Stat(filepath.Join(dir, "go", "go.work")); err == nil {
			return dir, nil
		}
		if _, err := os.Stat(filepath.Join(dir, "go", "core", "version")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("ecosystem workspace root not found")
}

// resolveModuleVersionPath finds the path to the version file for the named module.
func resolveModuleVersionPath(root, module string) (string, error) {
	m := manifest(module)
	if m.Name == "" {
		return "", fmt.Errorf("unknown module %q", module)
	}
	candidates := []string{
		filepath.Join(root, m.Dir, m.VersionFile),
		filepath.Join(root, m.Dir, "version", "version.go"),
		filepath.Join(root, m.Name, m.VersionFile),
		filepath.Join(root, m.Name, "version", "version.go"),
		filepath.Join(root, m.VersionFile),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("version file not found for module %q in workspace %s", module, root)
}

// ReadModuleVersion parses and returns the Version declared in module's version.go.
func ReadModuleVersion(root, module string) (version.Version, error) {
	path, err := resolveModuleVersionPath(root, module)
	if err != nil {
		return version.Version{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return version.Version{}, err
	}
	matches := versionDeclRe.FindStringSubmatch(string(data))
	if len(matches) < 2 {
		return version.Version{}, fmt.Errorf("could not find Version declaration in %s", path)
	}
	return version.ParseVersion(matches[1])
}

// ReadModuleRequirements parses EcosystemRequires from module's version.go.
func ReadModuleRequirements(root, module string) (map[string]version.Version, error) {
	path, err := resolveModuleVersionPath(root, module)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content := string(data)
	reqs := make(map[string]version.Version)
	matches := reqItemRe.FindAllStringSubmatch(content, -1)
	for _, m := range matches {
		if len(m) >= 3 {
			v, err := version.ParseVersion(m[2])
			if err == nil {
				reqs[m[1]] = v
			}
		}
	}
	return reqs, nil
}

// ReadEcosystemActualVersions returns the versions declared by the version files
// of the modules that are checked out in the workspace at root.
//
// A module that is not checked out (for example a private repository that CI
// does not clone) is left out of the result. Its version is not known, and
// inventing one would make the compatibility gates report pairs that do not
// exist in the workspace.
func ReadEcosystemActualVersions(root string) (map[string]version.Version, error) {
	actual := make(map[string]version.Version)
	for _, m := range Modules {
		if v, err := ReadModuleVersion(root, m.Name); err == nil {
			actual[m.Name] = v
		}
	}
	return actual, nil
}

// ReadEcosystemRequirements returns the EcosystemRequires declared by the version
// files of the modules that are checked out in the workspace at root. As with
// ReadEcosystemActualVersions, modules that are not checked out are left out.
func ReadEcosystemRequirements(root string) (map[string]map[string]version.Version, error) {
	allReqs := make(map[string]map[string]version.Version)
	for _, m := range Modules {
		if _, err := resolveModuleVersionPath(root, m.Name); err != nil {
			continue
		}
		reqs, err := ReadModuleRequirements(root, m.Name)
		if err != nil {
			return nil, err
		}
		allReqs[m.Name] = reqs
	}
	return allReqs, nil
}

// ManifestFor returns the manifest for name.
func ManifestFor(name string) Manifest { return manifest(name) }

func manifest(name string) Manifest {
	for _, m := range Modules {
		if m.Name == name {
			return m
		}
	}
	return Manifest{}
}

// CurrentTier returns the declared Tier of module name.
func CurrentTier(name string) (model.Tier, error) {
	switch ModuleName(name) {
	case ModuleKrewire:
		return model.TierFree, nil
	case ModuleKrew:
		return model.TierEnterprise, nil
	case ModuleCloud, ModuleAuth, ModuleDash, ModuleAgent:
		return model.TierFree, nil
	default:
		return "", fmt.Errorf("unknown module %q", name)
	}
}

// CheckTierCompliance validates licensing and tier gates for workspace modules.
func CheckTierCompliance(root string) error {
	for _, m := range Modules {
		if !m.Tier.IsValid() {
			return fmt.Errorf("module %q has invalid tier %q: want free, pro, team, or enterprise", m.Name, m.Tier)
		}
		curTier, err := CurrentTier(m.Name)
		if err == nil && curTier != m.Tier {
			return fmt.Errorf("module %q manifest tier %q does not match compiled tier %q", m.Name, m.Tier, curTier)
		}
		if root != "" {
			licPath := filepath.Join(root, m.Dir, "LICENSE")
			if _, err := os.Stat(licPath); os.IsNotExist(err) {
				altPath := filepath.Join(root, m.Name, "LICENSE")
				if _, aerr := os.Stat(altPath); aerr == nil {
					licPath = altPath
				}
			}
			if data, err := os.ReadFile(licPath); err == nil {
				content := string(data)
				if m.Tier == model.TierFree {
					if !strings.Contains(content, "MIT License") && !strings.Contains(content, "Permission is hereby granted") {
						return fmt.Errorf("module %q license at %s must be open source", m.Name, licPath)
					}
				} else {
					if !strings.Contains(content, "Proprietary License") && !strings.Contains(content, "All rights reserved") {
						return fmt.Errorf("module %q license at %s must be proprietary", m.Name, licPath)
					}
				}
			}
		}
	}
	return nil
}

// CurrentVersion returns the currently compiled or declared Version of module name.
func CurrentVersion(name string) (version.Version, error) {
	m := manifest(name)
	if m.Name == "" {
		return version.Version{}, fmt.Errorf("unknown module %q", name)
	}
	if root, err := FindWorkspaceRoot(); err == nil {
		if v, err := ReadModuleVersion(root, name); err == nil {
			return v, nil
		}
	}
	switch ModuleName(name) {
	case ModuleKrewire:
		// The core version compiled into this binary (pkg.krewire.com/go/core/version).
		return version.CurrentVersion, nil
	case ModuleKrew:
		return kiwver.Version, nil
	case ModuleCloud, ModuleAuth, ModuleDash:
		return ver.MustParseVersion("0.2.0"), nil
	default:
		return version.Version{}, fmt.Errorf("unknown module %q", name)
	}
}

// RequiredVersion returns the minimum version that dependent currently requires of name.
func RequiredVersion(dependent, name string) (version.Version, bool) {
	if root, err := FindWorkspaceRoot(); err == nil {
		if reqs, err := ReadModuleRequirements(root, dependent); err == nil {
			if reqVer, ok := reqs[name]; ok {
				return reqVer, true
			}
		}
	}
	if reqs, ok := DefaultRequirements[dependent]; ok {
		if reqVer, ok := reqs[name]; ok {
			return reqVer, true
		}
	}
	return version.Version{}, false
}
