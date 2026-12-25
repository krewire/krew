package audit

import (
	"os"
	"regexp"
	"strings"
)

var (
	kiwRawBlockRe = regexp.MustCompile(`(?is)<(style|script)[^>]*>.*?</(?:style|script)>`)
	kiwTagRe      = regexp.MustCompile(`(?is)<([a-z][a-z0-9-]*)\b((?:"[^"]*"|'[^']*'|\{[^}]*\}|[^'">])*)>`)
	kiwAttrRe     = regexp.MustCompile(`(?i)\b([a-z][a-z0-9:-]*)\s*(?:=\s*(?:"([^"]*)"|'([^']*)'|\{[^}]*\}|([^\s>]+)))?`)
)

func scanKiwSecurity(path, rel string, emit func(id, file string, line int, symbol, msg string)) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	src := string(raw)
	markup := kiwRawBlockRe.ReplaceAllStringFunc(src, func(m string) string {
		return strings.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, m)
	})

	lineAt := func(off int) int {
		return strings.Count(src[:off], "\n") + 1
	}

	for _, loc := range kiwTagRe.FindAllStringSubmatchIndex(markup, -1) {
		if strings.HasPrefix(markup[loc[0]:loc[0]+2], "</") {
			continue
		}
		tag := strings.ToLower(markup[loc[2]:loc[3]])
		attrsStr := markup[loc[4]:loc[5]]
		attrsOff := loc[4]
		attrs := make(map[string]string)

		for _, am := range kiwAttrRe.FindAllStringSubmatchIndex(attrsStr, -1) {
			name := strings.ToLower(attrsStr[am[2]:am[3]])
			val := ""
			switch {
			case am[4] >= 0:
				val = attrsStr[am[4]:am[5]]
			case am[6] >= 0:
				val = attrsStr[am[6]:am[7]]
			case am[8] >= 0:
				val = attrsStr[am[8]:am[9]]
			}
			attrs[name] = val

			if len(name) > 2 && strings.HasPrefix(name, "on") && !strings.Contains(name, ":") {
				emit("SEC-010", rel, lineAt(attrsOff+am[0]), name, "inline event handler "+name+" on <"+tag+">")
			}
			if (name == "href" || name == "src") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "javascript:") {
				emit("SEC-011", rel, lineAt(attrsOff+am[0]), name, "unsafe javascript: URL in "+name+" on <"+tag+">")
			}
		}

		if tag == "a" && strings.EqualFold(attrs["target"], "_blank") {
			if !strings.Contains(strings.ToLower(attrs["rel"]), "noopener") {
				emit("SEC-009", rel, lineAt(loc[0]), "target=_blank", `<a target="_blank"> missing rel="noopener"`)
			}
		}
	}
}
