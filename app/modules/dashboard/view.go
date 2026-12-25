package dashboard

import (
	_ "embed"
	"html/template"

	"pkg.krewire.com/go/ui/ts"
)

//go:embed dashboard.kiw
var dashboardHTML string

//go:embed dashboard.ts
var dashboardTS string

// dashboardTemplate is pre-parsed once at initialization to prevent per-request template compilation overhead.
var dashboardTemplate = template.Must(template.New("dashboard").Parse(dashboardHTML))

// dashboardJS is transpiled from dashboard.ts once at initialization via the Go-first Krewire TS transpiler.
var dashboardJS = ts.Transpile(dashboardTS)
