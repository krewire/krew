module github.com/krewire/krew

go 1.27.3

require (
	pkg.krewire.com/go/app v0.1.0
	pkg.krewire.com/go/async v0.1.0
	pkg.krewire.com/go/config v0.1.0
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/infra v0.1.0
	pkg.krewire.com/go/mcp v0.1.0
	pkg.krewire.com/go/runtime v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/testing v0.1.0
	github.com/krewire/ui/tui v0.1.0
	github.com/krewire/ui/css v0.1.0
	github.com/krewire/ui/kiw v0.1.0
	github.com/krewire/ui/ts v0.1.0
	github.com/krewire/ui/web v0.1.0
	pkg.krewire.com/go/web v0.1.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/chai2010/webp v1.4.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-sql-driver/mysql v1.11.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.14.0 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/rogpeppe/go-internal v1.16.0 // indirect
	github.com/tdewolff/minify/v2 v2.24.19 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
	golang.org/x/image v0.49.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0 // indirect
	pkg.krewire.com/go/cache v0.1.0 // indirect
	pkg.krewire.com/go/messaging v0.1.0 // indirect
	pkg.krewire.com/go/observability v0.1.0 // indirect
)

replace (
	pkg.krewire.com/go/ai => ../go/ai
	pkg.krewire.com/go/app => ../go/app
	pkg.krewire.com/go/async => ../go/async
	pkg.krewire.com/go/cache => ../go/cache
	pkg.krewire.com/go/config => ../go/config
	pkg.krewire.com/go/core => ../go/core
	pkg.krewire.com/go/data => ../go/data
	pkg.krewire.com/go/infra => ../go/infra
	pkg.krewire.com/go/mcp => ../go/mcp
	pkg.krewire.com/go/messaging => ../go/messaging
	pkg.krewire.com/go/observability => ../go/observability
	pkg.krewire.com/go/runtime => ../go/runtime
	pkg.krewire.com/go/security => ../go/security
	pkg.krewire.com/go/testing => ../go/testing
	github.com/krewire/ui/tui => ../ui/tui
	github.com/krewire/ui/css => ../ui/css
	github.com/krewire/ui/kiw => ../ui/kiw
	github.com/krewire/ui/ts => ../ui/ts
	github.com/krewire/ui/web => ../ui/web
	pkg.krewire.com/go/util => ../go/util
	pkg.krewire.com/go/web => ../go/web
)
