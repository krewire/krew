package release

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"pkg.krewire.com/go/core/version"
)

// DistTarget describes one cross-compiled binary target for krew distribution.
type DistTarget struct {
	GOOS      string `json:"goos"`
	GOARCH    string `json:"goarch"`
	AssetName string `json:"asset_name"`
}

// DefaultDistTargets returns the OS/arch matrix expected by install.sh.
func DefaultDistTargets() []DistTarget {
	return []DistTarget{
		{GOOS: "linux", GOARCH: "amd64", AssetName: "krew-linux-amd64"},
		{GOOS: "linux", GOARCH: "arm64", AssetName: "krew-linux-arm64"},
		{GOOS: "darwin", GOARCH: "amd64", AssetName: "krew-darwin-amd64"},
		{GOOS: "darwin", GOARCH: "arm64", AssetName: "krew-darwin-arm64"},
	}
}

// DistOptions configures a cross-platform krew distribution build.
type DistOptions struct {
	KrewDir string
	OutDir  string
	Version string
	Targets []DistTarget
}

// DistAsset records one built binary and its SHA256 digest.
type DistAsset struct {
	AssetName string `json:"asset_name"`
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
}

// DistReport summarizes a distribution package ready for GitHub Releases and install.sh.
type DistReport struct {
	Tag          string      `json:"tag"`
	Version      string      `json:"version"`
	OutDir       string      `json:"out_dir"`
	Checksums    string      `json:"checksums"`
	Assets       []DistAsset `json:"assets"`
	ReleaseNotes string      `json:"release_cmd"`
}

// BuildDist cross-compiles krew binaries for all targets, writes SHA256SUMS,
// and returns a DistReport.
func BuildDist(opts DistOptions) (*DistReport, error) {
	if opts.KrewDir == "" {
		return nil, fmt.Errorf("krew directory is required")
	}
	ver := strings.TrimPrefix(strings.TrimSpace(opts.Version), "v")
	if ver == "" {
		v, err := CurrentVersion(string(ModuleKrew))
		if err != nil {
			return nil, fmt.Errorf("resolve krew version: %w", err)
		}
		ver = v.String()
	}
	tag := "v" + ver

	outDir := opts.OutDir
	if outDir == "" {
		outDir = filepath.Join(opts.KrewDir, ".krewire", "dist")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create dist dir %s: %w", outDir, err)
	}

	targets := opts.Targets
	if len(targets) == 0 {
		targets = DefaultDistTargets()
	}

	ldflags := fmt.Sprintf(
		"-s -w -X github.com/krewire/krew/app/modules/version.rawVersion=%s -X github.com/krewire/krew/version.rawVersion=%s",
		ver, ver,
	)

	releaseCmd := fmt.Sprintf("gh release create %s %s/krew-* %s/SHA256SUMS --repo krewire/krew --title \"krew %s\" --generate-notes", tag, outDir, outDir, tag)
	// Without an explicit start tag GitHub compares against the most recently
	// published release, which reverses the changelog when releases are not
	// published in semantic-version order (v0.4.3...v0.3.0).
	if prev := previousReleaseTag(gitTags(opts.KrewDir), tag); prev != "" {
		releaseCmd += " --notes-start-tag " + prev
	}

	rep := &DistReport{
		Tag:          tag,
		Version:      ver,
		OutDir:       outDir,
		Checksums:    filepath.Join(outDir, "SHA256SUMS"),
		ReleaseNotes: releaseCmd,
	}

	var checksumLines []string
	for _, t := range targets {
		outPath := filepath.Join(outDir, t.AssetName)
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", outPath, "./cmd/krew")
		cmd.Dir = opts.KrewDir
		cmd.Env = append(os.Environ(),
			"CGO_ENABLED=0",
			"GOOS="+t.GOOS,
			"GOARCH="+t.GOARCH,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("build %s (%s/%s): %w\n%s", t.AssetName, t.GOOS, t.GOARCH, err, string(out))
		}

		sum, size, err := fileSHA256(outPath)
		if err != nil {
			return nil, err
		}
		checksumLines = append(checksumLines, fmt.Sprintf("%s  %s", sum, t.AssetName))
		rep.Assets = append(rep.Assets, DistAsset{
			AssetName: t.AssetName,
			Path:      outPath,
			SHA256:    sum,
			Size:      size,
		})
	}

	if err := os.WriteFile(rep.Checksums, []byte(strings.Join(checksumLines, "\n")+"\n"), 0o644); err != nil {
		return nil, fmt.Errorf("write SHA256SUMS: %w", err)
	}
	return rep, nil
}

// gitTags lists the tags of the git repository at dir; it returns nil when dir
// is not a git checkout or git is unavailable.
func gitTags(dir string) []string {
	out, err := exec.Command("git", "-C", dir, "tag", "--list").Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

// previousReleaseTag returns the highest stable vX.Y.Z tag in tags that is
// semantically lower than tag, skipping prereleases such as nightlies, or ""
// when there is none. It is the predecessor a changelog for tag should start
// from, whatever order the releases were published in.
func previousReleaseTag(tags []string, tag string) string {
	cur, err := version.ParseVersion(tag)
	if err != nil {
		return ""
	}
	best, bestTag := version.Version{}, ""
	for _, t := range tags {
		if !strings.HasPrefix(t, "v") {
			continue
		}
		v, err := version.ParseVersion(t)
		if err != nil || v.PreRelease != "" || !v.Less(cur) {
			continue
		}
		if bestTag == "" || best.Less(v) {
			best, bestTag = v, t
		}
	}
	return bestTag
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
