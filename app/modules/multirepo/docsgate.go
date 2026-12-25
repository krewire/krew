package multirepo

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DocsIssue describes a missing doc or broken relative Markdown link.
type DocsIssue struct {
	Repo    string `json:"repo"`
	File    string `json:"file"`
	Kind    string `json:"kind"` // "missing_doc", "broken_link"
	Target  string `json:"target,omitempty"`
	Message string `json:"message"`
}

// DocsReport summarizes the Docs-as-Code integrity check across a workspace or repo.
type DocsReport struct {
	FilesChecked int         `json:"files_checked"`
	Issues       []DocsIssue `json:"issues,omitempty"`
	Clean        bool        `json:"clean"`
}

var (
	inlineCodeRegex = regexp.MustCompile("`[^`]*`")
	mdLinkRegex     = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
)

// CheckDocsIntegrity verifies Markdown link integrity across all repositories in topo.
// README.md is checked (and required) for each repository; AGENTS.md is checked
// wherever present, and required across multi-repo workspaces that adopt AGENTS.md.
func CheckDocsIntegrity(topo *Topology) *DocsReport {
	report := &DocsReport{}
	if topo == nil {
		report.Clean = true
		return report
	}

	requireAgents := false
	for _, r := range topo.Repos {
		if r.HasAGENTS {
			requireAgents = true
			break
		}
	}

	if looksLikeMultiRepoRoot(topo.EcosystemRoot) {
		for _, docName := range []string{"README.md", "AGENTS.md"} {
			if content, err := os.ReadFile(filepath.Join(topo.EcosystemRoot, docName)); err == nil {
				report.FilesChecked++
				checkMarkdownLinks(topo.EcosystemRoot, "(root)", docName, string(content), report)
			}
		}
	}

	for _, r := range topo.Repos {
		checkRepoDocs(r.Path, r.Name, requireAgents, report)
	}

	report.Clean = len(report.Issues) == 0
	return report
}

// CheckSingleDirDocs validates README.md (and AGENTS.md if present) inside a single directory.
func CheckSingleDirDocs(dir, name string) *DocsReport {
	report := &DocsReport{}
	_, err := os.Stat(filepath.Join(dir, "AGENTS.md"))
	requireAgents := err == nil
	checkRepoDocs(dir, name, requireAgents, report)
	report.Clean = len(report.Issues) == 0
	return report
}

func checkRepoDocs(dir, repoName string, requireAgents bool, report *DocsReport) {
	docNames := []string{"README.md"}
	if requireAgents {
		docNames = append(docNames, "AGENTS.md")
	} else if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
		docNames = append(docNames, "AGENTS.md")
	}

	for _, docName := range docNames {
		docPath := filepath.Join(dir, docName)
		content, err := os.ReadFile(docPath)
		if err != nil {
			report.Issues = append(report.Issues, DocsIssue{
				Repo:    repoName,
				File:    docName,
				Kind:    "missing_doc",
				Message: fmt.Sprintf("missing %s in %s", docName, repoName),
			})
			continue
		}
		report.FilesChecked++
		checkMarkdownLinks(dir, repoName, docName, string(content), report)
	}
}

func checkMarkdownLinks(baseDir, repoName, docName, content string, report *DocsReport) {
	inFence := false
	for _, rawLine := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}

		// Strip inline code spans so literal examples like `[text](path.md)` are ignored.
		cleaned := inlineCodeRegex.ReplaceAllString(rawLine, "")
		matches := mdLinkRegex.FindAllStringSubmatch(cleaned, -1)
		for _, m := range matches {
			if len(m) < 2 {
				continue
			}
			rawTarget := strings.TrimSpace(m[1])
			if idx := strings.IndexAny(rawTarget, " \t"); idx != -1 {
				rawTarget = rawTarget[:idx]
			}
			link := strings.Split(rawTarget, "#")[0]
			if link == "" || strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "mailto:") {
				continue
			}

			resolved := filepath.Clean(filepath.Join(baseDir, link))
			if _, err := os.Stat(resolved); err != nil {
				report.Issues = append(report.Issues, DocsIssue{
					Repo:    repoName,
					File:    docName,
					Kind:    "broken_link",
					Target:  link,
					Message: fmt.Sprintf("broken relative link %q in %s/%s", link, repoName, docName),
				})
			}
		}
	}
}
