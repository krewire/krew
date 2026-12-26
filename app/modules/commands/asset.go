package commands

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	errs "pkg.krewire.com/go/core/errors"
)

// RegisterAsset registers flags for the `krew asset` command.
func RegisterAsset(fs *flag.FlagSet) {
	fs.String("output", defaultAssetOutput, "target output directory")
	fs.String("o", "", "alias for --output")
	fs.String("source", "", "comma-separated source directories (default: auto-detect resources, public, assets)")
	fs.String("s", "", "alias for --source")
	fs.String("type", "", "filter by category: css, js, svg, image, video, audio, 3d, font, document, data, wasm, other")
	fs.String("category", "", "alias for --type")
	fs.Bool("hash", false, "append 8-char SHA-256 content hash to output filenames")
	fs.Bool("group", false, "group output files into category subdirectories")
	fs.Bool("clean", false, "remove existing output directory before building")
	fs.Bool("dry-run", false, "preview operations without writing or deleting files")
	fs.Bool("json", false, "emit structured JSON output")
	fs.Bool("no-manifest", false, "skip writing manifest.json")
}

const assetUsage = `usage:
  krew asset [build] [flags]   copy, categorize, fingerprint, and manifest assets (default: .krewire/dist/assets/)
  krew asset list [flags]      list discovered assets with category, MIME type, size, and SHA-256
  krew asset info <path>       show metadata for a single asset
  krew asset verify [flags]    verify built assets against manifest.json
  krew asset clean [flags]     remove generated assets from the output directory`

// RunAsset dispatches `krew asset` subcommands for managing static, media, document, and 3D assets.
func RunAsset(fs *flag.FlagSet) errs.ExitCode {
	args := fs.Args()
	sub := "build"
	rest := args

	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "build", "list", "ls", "info", "verify", "clean", "help":
			sub = args[0]
			rest = args[1:]
		default:
			fmt.Fprintf(os.Stderr, "krew asset: unknown subcommand %q\n%s\n", args[0], assetUsage)
			return errs.ExitCodeUsage
		}
	}

	if sub == "help" || flagBool(fs, "help") {
		fmt.Println(assetUsage)
		return errs.ExitCodeSuccess
	}

	subFs := flag.NewFlagSet("asset "+sub, flag.ContinueOnError)
	RegisterAsset(subFs)
	if err := subFs.Parse(rest); err != nil {
		fmt.Fprintln(os.Stderr, "krew asset: "+err.Error())
		return errs.ExitCodeUsage
	}

	root, err := findRoot()
	if err != nil {
		root, err = os.Getwd()
		if err != nil {
			return fail(err)
		}
	}

	outFlag := firstNonEmpty(flagValue(subFs, "o"), flagValue(subFs, "output"), flagValue(fs, "o"), flagValue(fs, "output"), defaultAssetOutput)
	outDir := joinRoot(root, outFlag, defaultAssetOutput)
	outRel, _ := filepath.Rel(root, outDir)
	if outRel == "" || strings.HasPrefix(outRel, "..") {
		outRel = outFlag
	}
	if !isWithinRoot(root, outDir) && !flagProvided(subFs, "output") && !flagProvided(subFs, "o") && !flagProvided(fs, "output") && !flagProvided(fs, "o") {
		return fail(fmt.Errorf("asset output path %q escapes project root", outFlag))
	}

	srcFlag := firstNonEmpty(flagValue(subFs, "s"), flagValue(subFs, "source"), flagValue(fs, "s"), flagValue(fs, "source"))
	catRaw := firstNonEmpty(flagValue(subFs, "type"), flagValue(subFs, "category"), flagValue(fs, "type"), flagValue(fs, "category"))
	category, err := normalizeAssetCategory(catRaw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "krew asset: "+err.Error())
		return errs.ExitCodeUsage
	}

	hashNames := flagBool(subFs, "hash") || flagBool(fs, "hash")
	groupCats := flagBool(subFs, "group") || flagBool(fs, "group")
	cleanBefore := flagBool(subFs, "clean") || flagBool(fs, "clean")
	dryRun := flagBool(subFs, "dry-run") || flagBool(fs, "dry-run")
	jsonOut := flagBool(subFs, "json") || flagBool(fs, "json")
	noManifest := flagBool(subFs, "no-manifest") || flagBool(fs, "no-manifest")

	switch sub {
	case "build":
		return runAssetBuild(root, srcFlag, outDir, outRel, category, hashNames, groupCats, cleanBefore, dryRun, jsonOut, noManifest)
	case "list", "ls":
		return runAssetList(root, srcFlag, outDir, category, jsonOut)
	case "info":
		if subFs.NArg() == 0 {
			fmt.Fprintln(os.Stderr, "usage: krew asset info <path>")
			return errs.ExitCodeUsage
		}
		return runAssetInfo(root, srcFlag, outDir, subFs.Arg(0), jsonOut)
	case "verify":
		return runAssetVerify(outDir, jsonOut)
	case "clean":
		return runAssetClean(root, outDir, outRel, dryRun, jsonOut)
	default:
		fmt.Fprintf(os.Stderr, "krew asset: unknown subcommand %q\n%s\n", sub, assetUsage)
		return errs.ExitCodeUsage
	}
}

func runAssetBuild(root, srcFlag, outDir, outRel, category string, hashNames, groupCats, cleanBefore, dryRun, jsonOut, noManifest bool) errs.ExitCode {
	sources := resolveAssetSources(root, srcFlag)
	entries, err := scanAssets(root, sources, outDir, category)
	if err != nil {
		return fail(err)
	}

	if cleanBefore && !dryRun {
		if !isWithinRoot(root, outDir) || outDir == root {
			return fail(fmt.Errorf("refusing to clean directory outside project root: %s", outDir))
		}
		if err := os.RemoveAll(outDir); err != nil {
			return fail(err)
		}
	}

	for i := range entries {
		entries[i].Output = computeAssetOutputPath(entries[i], hashNames, groupCats)
		if !dryRun {
			srcPath := filepath.Join(root, filepath.FromSlash(entries[i].Source))
			dstPath := filepath.Join(outDir, filepath.FromSlash(entries[i].Output))
			if !isWithinRoot(outDir, dstPath) {
				return fail(fmt.Errorf("asset destination %q escapes output directory", entries[i].Output))
			}
			if err := copyAssetFile(srcPath, dstPath); err != nil {
				return fail(err)
			}
		}
	}

	manifest := buildAssetManifest(outRel, entries, hashNames, groupCats)
	if !dryRun && !noManifest {
		if err := writeAssetManifest(outDir, manifest); err != nil {
			return fail(err)
		}
	}

	if jsonOut {
		return emitAssetJSON(manifest)
	}

	if len(entries) == 0 {
		fmt.Printf("krew asset: no matching assets found (output: %s)\n", filepath.ToSlash(outRel))
		return errs.ExitCodeSuccess
	}

	verb := "copied"
	if dryRun {
		verb = "would copy"
	}
	fmt.Printf("krew asset: %s %d assets (%s) -> %s/\n", verb, manifest.TotalFiles, formatAssetBytes(manifest.TotalBytes), filepath.ToSlash(outRel))
	if !dryRun && !noManifest {
		fmt.Printf("manifest: %s/%s\n", filepath.ToSlash(outRel), assetManifestFile)
	}
	return errs.ExitCodeSuccess
}

func runAssetList(root, srcFlag, outDir, category string, jsonOut bool) errs.ExitCode {
	sources := resolveAssetSources(root, srcFlag)
	entries, err := scanAssets(root, sources, outDir, category)
	if err != nil {
		return fail(err)
	}
	if jsonOut {
		return emitAssetJSON(entries)
	}
	if len(entries) == 0 {
		fmt.Println("krew asset: no assets found")
		return errs.ExitCodeSuccess
	}
	var total int64
	for _, e := range entries {
		total += e.Size
		fmt.Printf("%-9s %10s  %-28s  %s\n", e.Category, formatAssetBytes(e.Size), e.MIME, e.Path)
	}
	fmt.Printf("total: %d assets (%s)\n", len(entries), formatAssetBytes(total))
	return errs.ExitCodeSuccess
}

func runAssetInfo(root, srcFlag, outDir, query string, jsonOut bool) errs.ExitCode {
	cleanQuery := filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(query), "./"))
	sources := resolveAssetSources(root, srcFlag)
	entries, err := scanAssets(root, sources, outDir, "")
	if err != nil {
		return fail(err)
	}
	var match *AssetEntry
	for i := range entries {
		if entries[i].Path == cleanQuery || entries[i].Source == cleanQuery || filepath.Base(entries[i].Path) == cleanQuery {
			match = &entries[i]
			break
		}
	}
	if match == nil {
		fmt.Fprintf(os.Stderr, "krew asset: asset %q not found\n", query)
		return errs.ExitCodeFailure
	}
	if m, merr := readAssetManifest(outDir); merr == nil {
		for _, built := range m.Assets {
			if built.Path == match.Path {
				match.Output = built.Output
				break
			}
		}
	}
	if jsonOut {
		return emitAssetJSON(match)
	}
	fmt.Printf("path:     %s\n", match.Path)
	fmt.Printf("source:   %s\n", match.Source)
	if match.Output != "" {
		fmt.Printf("output:   %s\n", match.Output)
	}
	fmt.Printf("category: %s\n", match.Category)
	fmt.Printf("mime:     %s\n", match.MIME)
	fmt.Printf("size:     %s (%d bytes)\n", formatAssetBytes(match.Size), match.Size)
	fmt.Printf("sha256:   %s\n", match.SHA256)
	return errs.ExitCodeSuccess
}

func runAssetVerify(outDir string, jsonOut bool) errs.ExitCode {
	manifest, err := readAssetManifest(outDir)
	if err != nil {
		return fail(fmt.Errorf("cannot read %s: %w (run 'krew asset' first)", filepath.Join(outDir, assetManifestFile), err))
	}
	issues := verifyAssetOutput(outDir, manifest)
	if jsonOut {
		payload := struct {
			Valid  bool               `json:"valid"`
			Total  int                `json:"total"`
			Issues []AssetVerifyIssue `json:"issues,omitempty"`
		}{
			Valid:  len(issues) == 0,
			Total:  len(manifest.Assets),
			Issues: issues,
		}
		code := emitAssetJSON(payload)
		if code != errs.ExitCodeSuccess {
			return code
		}
		if len(issues) > 0 {
			return errs.ExitCodeFailure
		}
		return errs.ExitCodeSuccess
	}
	if len(issues) > 0 {
		for _, iss := range issues {
			fmt.Fprintf(os.Stderr, "FAIL %s [%s]: %s\n", iss.Output, iss.Issue, iss.Details)
		}
		return errs.ExitCodeFailure
	}
	fmt.Printf("krew asset verify: ok (%d assets verified)\n", len(manifest.Assets))
	return errs.ExitCodeSuccess
}

func runAssetClean(root, outDir, outRel string, dryRun, jsonOut bool) errs.ExitCode {
	if !isWithinRoot(root, outDir) || outDir == root {
		return fail(fmt.Errorf("refusing to clean directory outside project root: %s", outDir))
	}
	if !dryRun {
		if err := os.RemoveAll(outDir); err != nil {
			return fail(err)
		}
	}
	if jsonOut {
		return emitAssetJSON(map[string]any{
			"cleaned": !dryRun,
			"dry_run": dryRun,
			"output":  filepath.ToSlash(outRel),
		})
	}
	if dryRun {
		fmt.Printf("krew asset clean: would remove %s/\n", filepath.ToSlash(outRel))
	} else {
		fmt.Printf("krew asset clean: removed %s/\n", filepath.ToSlash(outRel))
	}
	return errs.ExitCodeSuccess
}

func emitAssetJSON(v any) errs.ExitCode {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fail(err)
	}
	return errs.ExitCodeSuccess
}
