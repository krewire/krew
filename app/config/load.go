package config

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"pkg.krewire.com/go/web/server/ssg"
)

// Load infers a Config populated with convention-over-configuration
// zero-config defaults from dir.
func Load(dir string) (*Config, error) {
	var c Config
	loadNavFromYAML(filepath.Join(dir, "krewire.yaml"), &c)
	applyZeroConfigDefaults(dir, &c)
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// loadNavFromYAML reads the top-level nav list (text/url pairs) from krewire.yaml
// using stdlib parsing so pure book sites can configure navbar links without extra deps.
func loadNavFromYAML(path string, c *Config) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	inNav := false
	inBook := false
	var cur *Link
	flush := func() {
		if cur != nil && cur.Text != "" && cur.URL != "" {
			c.Nav = append(c.Nav, *cur)
		}
		cur = nil
	}
	for _, raw := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") {
			continue
		}
		indented := strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
		line := strings.TrimSpace(raw)
		if !indented {
			if inNav {
				flush()
				inNav = false
			}
			inBook = false
			if line == "nav:" {
				inNav = true
				continue
			}
			if line == "book:" {
				inBook = true
				continue
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				switch strings.TrimSpace(k) {
				case "env":
					if val != "" && c.Env == "" {
						c.Env = val
					}
				case "app_url":
					if val != "" {
						c.AppURL = val
					}
				case "base_domain":
					if val != "" {
						c.BaseDomain = val
					}
				case "asset_url":
					if val != "" {
						c.AssetURL = val
					}
				}
			}
			continue
		}
		if inBook {
			if k, v, ok := strings.Cut(line, ":"); ok {
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				switch strings.TrimSpace(k) {
				case "mode":
					if val != "" {
						c.Book.Mode = val
					}
				case "mount":
					if val != "" {
						c.Book.Mount = val
					}
				}
			}
			continue
		}
		if !inNav {
			continue
		}
		if strings.HasPrefix(line, "- ") {
			flush()
			cur = &Link{}
			line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
		}
		if cur == nil {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			val := strings.Trim(strings.TrimSpace(v), `"'`)
			switch strings.TrimSpace(k) {
			case "text", "label":
				cur.Text = val
			case "url", "href":
				cur.URL = val
			}
		}
	}
	if inNav {
		flush()
	}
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
	if c.Styles.Tailwind == "" {
		c.Styles.Tailwind = "auto"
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
				cand := filepath.Join("content", def, "docs")
				if !isDir(filepath.Join(dir, cand)) {
					cand = filepath.Join("content", def)
				}
				c.Input = filepath.ToSlash(cand)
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

var knownLocaleDirs = map[string]bool{
	"en": true, "id": true, "es": true, "fr": true, "de": true,
	"ja": true, "zh": true, "ko": true, "pt": true, "ar": true,
	"ru": true, "nl": true, "it": true, "vi": true, "th": true,
	"ms": true, "hi": true, "tr": true, "pl": true, "sv": true,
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
		if isDir(filepath.Join(contentDir, name, "docs")) || knownLocaleDirs[name] {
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
