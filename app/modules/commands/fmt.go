package commands

import (
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krewire/krew/app/modules/gomod"
	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/ui/kiw"
)

// RegisterFmt configures flags for the `krew fmt` command.
func RegisterFmt(fs *flag.FlagSet) {
	fs.Bool("write", false, "write formatted files back to disk (default: check only)")
	fs.Bool("w", false, "alias for --write")
	fs.Bool("go", true, "format Go source files with gofmt")
	fs.Bool("kiw", true, "format .kiw template files with kiw.Format")
}

// RunFmt checks or fixes formatting for Go (.go) and template (.kiw) files.
func RunFmt(fs *flag.FlagSet) errs.ExitCode {
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	root := dir
	if mod, err := gomod.Find(dir); err == nil {
		if mdir := moduleDir(dir); mdir != "" {
			root = mdir
		} else {
			_ = mod
		}
	}
	write := flagValue(fs, "write") == "true" || flagValue(fs, "w") == "true"
	checkGo := flagValue(fs, "go") != "false"
	checkKiw := flagValue(fs, "kiw") != "false"
	if fs != nil {
		for _, a := range fs.Args() {
			if a == "--write" || a == "-w" || a == "write" {
				write = true
				break
			}
		}
	}
	ui := newCmdTUI()
	var unformatted []string

	if write {
		slog.Info("formatting code", "root", root, "mode", "write", "go", checkGo, "kiw", checkKiw)
		if checkGo {
			cmd := exec.Command("gofmt", "-w", ".") // #nosec G204 — user-invoked devtool
			cmd.Dir = root
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fallback := exec.Command("go", "fmt", "./...") // #nosec G204
				fallback.Dir = root
				fallback.Stdout = os.Stdout
				fallback.Stderr = os.Stderr
				if ferr := fallback.Run(); ferr != nil {
					return fail(err)
				}
			}
		}
		if checkKiw {
			kiwFiles, err := formatKiwFiles(root, true)
			if err != nil {
				return fail(err)
			}
			for _, f := range kiwFiles {
				fmt.Fprintln(os.Stdout, f)
			}
		}
		ui.out.Success("Formatted Go and .kiw sources.")
		return errs.ExitCodeSuccess
	}

	slog.Info("checking format", "root", root, "go", checkGo, "kiw", checkKiw)
	if checkGo {
		cmd := exec.Command("gofmt", "-l", ".") // #nosec G204 — user-invoked devtool
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			if len(out) > 0 {
				fmt.Fprint(os.Stdout, string(out))
			}
			return fail(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if line != "" {
				unformatted = append(unformatted, line)
			}
		}
	}
	if checkKiw {
		kiwFiles, err := formatKiwFiles(root, false)
		if err != nil {
			return fail(err)
		}
		unformatted = append(unformatted, kiwFiles...)
	}

	if len(unformatted) > 0 {
		ui.out.Intro("krew fmt — Code Formatting Check")
		for _, f := range unformatted {
			fmt.Fprintln(os.Stdout, f)
		}
		ui.err.Error("some files need formatting — run 'krew fmt --write'")
		return errs.ExitCodeFailure
	}
	ui.out.Success("All files are properly formatted.")
	return errs.ExitCodeSuccess
}

func formatKiwFiles(root string, write bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".krewire", "vendor", "testdata", "data":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".kiw") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)

	var changed []string
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		src := string(raw)
		formatted := kiw.Format(src)
		if formatted == src {
			continue
		}
		if write {
			info, err := os.Stat(p)
			perm := fs.FileMode(0o644)
			if err == nil {
				perm = info.Mode().Perm()
			}
			if err := os.WriteFile(p, []byte(formatted), perm); err != nil {
				return nil, err
			}
		}
		rel, _ := filepath.Rel(root, p)
		changed = append(changed, filepath.ToSlash(rel))
	}
	return changed, nil
}
