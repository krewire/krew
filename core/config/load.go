package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/krewire/krewire/web/ssg"
	"gopkg.in/yaml.v3"
)

// Load reads krewire.yaml from dir. A missing file yields a Config populated
// with convention-over-configuration zero-config defaults without an error.
func Load(dir string) (*Config, error) {
	p := filepath.Join(dir, ConfigFileName)
	data, err := os.ReadFile(p)
	var c Config
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config: read %s: %w", p, err)
		}
	} else {
		if err := yaml.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("config: parse %s: %w", p, err)
		}
	}
	// Fold project.name or title into top-level Name
	if c.Name == "" {
		c.Name = c.Project.Name
	}
	if c.Name == "" {
		c.Name = c.Title
	}
	// A project declares its version either at the top level or next to the
	// kind. Fold the latter into the single effective value so both pipelines
	// (ssg page data and the book asset cache-busting query) see the same
	// version instead of one silently losing it.
	if c.Version == "" {
		c.Version = c.Project.Version
	}
	// The URL base lives under `build:` in current krewire.yaml files
	// (e.g. krewire.com `build.base: "/"`, portal `build.base:
	// "/contribute/"). Fold the nested form into the single effective
	// value so tooling never silently ignores what the repo declares.
	// Precedence: krew --base flag > build.base > legacy top-level base:.
	if c.Build.Base != "" {
		c.Base = c.Build.Base
	}
	if c.Output == "" && c.Build.Output != "" {
		c.Output = c.Build.Output
	}
	applyZeroConfigDefaults(dir, &c)
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// applyZeroConfigDefaults infers project metadata, output/base paths, scoped
// styles prefix, hybrid /docs mount, and content/<locale>/docs i18n layout from
// directory conventions whenever krewire.yaml is absent or omits those fields.
func applyZeroConfigDefaults(dir string, c *Config) {
	if c.Name == "" {
		c.Name = inferProjectName(dir)
	}
	if c.Project.Name == "" {
		c.Project.Name = c.Name
	}
	if c.Title == "" {
		c.Title = inferProjectTitle(dir, c.Name)
	}
	if c.Output == "" {
		c.Output = DefaultOutput
	}
	if c.Build.Output == "" {
		c.Build.Output = c.Output
	}
	if c.Base == "" {
		c.Base = "/"
	}
	if c.Build.Base == "" {
		c.Build.Base = c.Base
	}
	if c.Styles.Prefix == "" {
		c.Styles.Prefix = "kui-"
	}

	hasPages := isDir(filepath.Join(dir, "pages"))
	hasContent := isDir(filepath.Join(dir, "content"))

	if hasPages && hasContent && c.Book.Mount == "" {
		c.Book.Mount = "/docs"
	}
	if hasPages && hasContent && c.Book.TOC == nil {
		toc := true
		c.Book.TOC = &toc
	}

	if hasContent && c.I18n == nil {
		if locales := discoverContentLocales(filepath.Join(dir, "content")); len(locales) > 0 {
			def := locales[0]
			for _, l := range locales {
				if l == "en" {
					def = "en"
					break
				}
			}
			c.I18n = &ssg.I18nConfig{
				DefaultLocale:  def,
				FallbackLocale: def,
				BasePath:       "lang",
				Locales:        locales,
			}
			if c.Input == "" {
				c.Input = filepath.ToSlash(filepath.Join("content", def, "docs"))
			}
		}
	}
	if hasContent && c.Input == "" {
		c.Input = DefaultInput
	}
	if len(c.Nav) == 0 && hasPages {
		c.Nav = discoverNavbarLinks(dir)
	}
}

func inferProjectTitle(dir, name string) string {
	for _, layout := range []string{"Landing.kiw", "Docs.kiw", "Base.kiw"} {
		if data, err := os.ReadFile(filepath.Join(dir, "layouts", layout)); err == nil {
			s := string(data)
			if idx := strings.Index(s, `BrandName="`); idx != -1 {
				rest := s[idx+len(`BrandName="`):]
				if end := strings.IndexByte(rest, '"'); end > 0 {
					return rest[:end]
				}
			}
		}
	}
	for _, suffix := range []string{".com", ".io", ".dev", ".org"} {
		if strings.HasSuffix(name, suffix) {
			clean := strings.TrimSuffix(name, suffix)
			if clean != "" {
				return strings.ToUpper(clean[:1]) + clean[1:]
			}
		}
	}
	return name
}

func discoverNavbarLinks(dir string) []Link {
	for _, layout := range []string{"Landing.kiw", "Docs.kiw", "Base.kiw"} {
		data, err := os.ReadFile(filepath.Join(dir, "layouts", layout))
		if err != nil {
			continue
		}
		s := string(data)
		navStart := strings.Index(s, "<Navbar")
		navEnd := strings.Index(s, "</Navbar>")
		if navStart == -1 || navEnd == -1 || navEnd <= navStart {
			continue
		}
		section := s[navStart:navEnd]
		if slotIdx := strings.Index(section, `slot="drawerBody"`); slotIdx != -1 {
			section = section[:slotIdx]
		}
		var links []Link
		for {
			i := strings.Index(section, "<a ")
			if i == -1 {
				break
			}
			section = section[i:]
			endTag := strings.Index(section, "</a>")
			if endTag == -1 {
				break
			}
			tag := section[:endTag]
			section = section[endTag+4:]
			hrefIdx := strings.Index(tag, `href="`)
			gtIdx := strings.IndexByte(tag, '>')
			if hrefIdx == -1 || gtIdx == -1 || gtIdx <= hrefIdx {
				continue
			}
			hrefRest := tag[hrefIdx+6:]
			hrefEnd := strings.IndexByte(hrefRest, '"')
			if hrefEnd == -1 {
				continue
			}
			href := hrefRest[:hrefEnd]
			text := strings.TrimSpace(tag[gtIdx+1:])
			if href != "" && text != "" && !strings.Contains(text, "<") {
				links = append(links, Link{Text: text, URL: href})
			}
		}
		if len(links) > 0 {
			return links
		}
	}
	return nil
}

func inferProjectName(dir string) string {
	if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "module ") {
				mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
				if mod != "" {
					return path.Base(mod)
				}
			}
		}
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return filepath.Base(abs)
	}
	return filepath.Base(dir)
}

func discoverContentLocales(contentDir string) []string {
	entries, err := os.ReadDir(contentDir)
	if err != nil {
		return nil
	}
	var locales []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if isDir(filepath.Join(contentDir, name, "docs")) {
			locales = append(locales, name)
		}
	}
	sort.Strings(locales)
	return locales
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
