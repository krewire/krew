package commands

import (
	"flag"
	"testing"

	"github.com/krewire/krew/app/modules/resolver"
	errs "pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/core/plugin"
	"pkg.krewire.com/go/core/version"
)

type stubInstallerPlugin struct {
	name    string
	aliases []string
}

func (p stubInstallerPlugin) Name() string               { return p.name }
func (p stubInstallerPlugin) Aliases() []string          { return p.aliases }
func (p stubInstallerPlugin) Detect(string) bool         { return false }
func (p stubInstallerPlugin) Build(string, string) error { return nil }
func (p stubInstallerPlugin) Version() version.Version   { return version.Version{Major: 1} }
func (p stubInstallerPlugin) Add(string, string) error   { return nil }
func (p stubInstallerPlugin) Remove(string) error        { return nil }

func TestRunAdd_EmptyArgsReturnsUsage(t *testing.T) {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	RegisterAdd(fs)
	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("fs.Parse: %v", err)
	}
	if code := RunAdd(fs); code != errs.ExitCodeUsage {
		t.Errorf("RunAdd(empty) = %v, want ExitCodeUsage", code)
	}
}

func TestRunRemove_EmptyArgsReturnsUsage(t *testing.T) {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	RegisterRemove(fs)
	if err := fs.Parse([]string{}); err != nil {
		t.Fatalf("fs.Parse: %v", err)
	}
	if code := RunRemove(fs); code != errs.ExitCodeUsage {
		t.Errorf("RunRemove(empty) = %v, want ExitCodeUsage", code)
	}
}

func TestRunAdd_UnsafePackageReturnsUsage(t *testing.T) {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	RegisterAdd(fs)
	if err := fs.Parse([]string{"file://../malicious"}); err != nil {
		t.Fatalf("fs.Parse: %v", err)
	}
	if code := RunAdd(fs); code != errs.ExitCodeUsage {
		t.Errorf("RunAdd(unsafe) = %v, want ExitCodeUsage", code)
	}
}

func TestResolverChainOrder(t *testing.T) {
	prev := append([]plugin.Plugin(nil), plugin.Registry...)
	plugin.Register(stubInstallerPlugin{name: "sample", aliases: []string{"smp"}})
	t.Cleanup(func() { plugin.Registry = prev })

	chain := resolver.DefaultChain()

	res, err := chain.Resolve(resolver.Spec{Name: "smp", Raw: "smp"})
	if err != nil {
		t.Fatalf("resolve smp: %v", err)
	}
	if res.Kind != "plugin" {
		t.Errorf("smp kind = %q, want plugin", res.Kind)
	}

	resGo, err := chain.Resolve(resolver.Spec{Name: "github.com/foo/bar", Raw: "github.com/foo/bar"})
	if err != nil {
		t.Fatalf("resolve go module: %v", err)
	}
	if resGo.Kind != "gomod" {
		t.Errorf("go module kind = %q, want gomod", resGo.Kind)
	}

	resNpm, err := chain.Resolve(resolver.Spec{Name: "lodash", Raw: "lodash"})
	if err != nil {
		t.Fatalf("resolve npm: %v", err)
	}
	if resNpm.Kind != "npm" {
		t.Errorf("npm package kind = %q, want npm", resNpm.Kind)
	}

	resUI, err := chain.Resolve(resolver.Spec{Name: "@krewire/ui", Raw: "@krewire/ui"})
	if err != nil {
		t.Fatalf("resolve @krewire/ui: %v", err)
	}
	if resUI.Kind != "gomod" || resUI.Installer.Describe() != "go:github.com/krewire/ui" {
		t.Errorf("@krewire/ui = (%q, %q)", resUI.Kind, resUI.Installer.Describe())
	}
}
