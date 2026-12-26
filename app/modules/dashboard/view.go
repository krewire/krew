package dashboard

import (
	_ "embed"
	"html/template"

	"github.com/krewire/ui/kiw"
	"github.com/krewire/ui/ts"
)

//go:embed dashboard.kiw
var dashboardHTML string

//go:embed dashboard.ts
var dashboardTS string

// dashboardTemplate is pre-parsed once at initialization to prevent per-request template compilation overhead.
var dashboardTemplate = func() *template.Template {
	mod, err := kiw.ParseKiw(dashboardHTML)
	if err != nil {
		panic(err)
	}
	return template.Must(template.New("dashboard").Parse(mod.Body))
}()

// dashboardJS is transpiled from dashboard.ts once at initialization via the Go-first Krewire TS transpiler.
var dashboardJS = ts.Transpile(dashboardTS)
