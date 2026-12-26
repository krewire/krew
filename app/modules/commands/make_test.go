package commands

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/ui/kiw"
)

func setupTestRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// Create minimal go.mod so findRoot() discovers it
	modPath := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(modPath, []byte("module site\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatalf("failed to create go.mod: %v", err)
	}
	return dir
}

func TestMake_Usage(t *testing.T) {
	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)

	// No arguments
	code := RunMake(fs)
	if code != errs.ExitCodeUsage {
		t.Errorf("RunMake() with no args = %v, want ExitCodeUsage", code)
	}

	// Unknown kind
	fsUnknown := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fsUnknown)
	_ = fsUnknown.Parse([]string{"unknown_kind", "sample"})
	code = RunMake(fsUnknown)
	if code != errs.ExitCodeUsage {
		t.Errorf("RunMake() with unknown kind = %v, want ExitCodeUsage", code)
	}
}

func TestMake_Component(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"component", "card-item"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake component failed with code %v", code)
	}

	target := filepath.Join(root, "components", "CardItem.kiw")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected components/CardItem.kiw to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, `{{class "kui-card" .Variant "default" .Class}} kui-card-item`) || !strings.Contains(content, "{body}") {
		t.Errorf("expected component class kui-card-item and a {body} slot, got: %s", content)
	}
	if diags := kiw.Lint("CardItem.kiw", content); len(diags) > 0 {
		t.Errorf("generated component does not lint clean: %v", diags)
	}

	// Duplicate component should fail
	fsDup := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fsDup)
	_ = fsDup.Parse([]string{"component", "CardItem"})
	if code := RunMake(fsDup); code != errs.ExitCodeFailure {
		t.Errorf("duplicate component generation should fail, got code %v", code)
	}

	// Colon syntax: make:component Button
	fsColon := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fsColon)
	_ = fsColon.Parse([]string{"make:component", "button"})
	if code := RunMake(fsColon); code != errs.ExitCodeSuccess {
		t.Errorf("make:component button failed, got code %v", code)
	}
	if _, err := os.Stat(filepath.Join(root, "components", "Button.kiw")); err != nil {
		t.Errorf("expected components/Button.kiw to exist: %v", err)
	}
}

func TestMake_Page(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"page", "pricing"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake page failed with code %v", code)
	}

	target := filepath.Join(root, "pages", "pricing.kiw")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected pages/pricing.kiw to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, `title: "Pricing"`) || !strings.Contains(content, `kui-page-pricing`) {
		t.Errorf("unexpected page content: %s", content)
	}
}

func TestMake_Handler(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"handler", "create-user"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake handler failed with code %v", code)
	}

	target := filepath.Join(root, "app", "modules", "create_users", "handler.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/create_users/handler.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, `func CreateUserHandler`) {
		t.Errorf("expected CreateUserHandler in content: %s", content)
	}
}

func TestMake_Migration(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"--kind", "migration", "--name", "create_teams"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake migration failed with code %v", code)
	}

	entries, err := os.ReadDir(filepath.Join(root, "database", "migrations"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected database/migrations/ directory with created file: %v", err)
	}

	var foundGo string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "_create_teams.go") {
			foundGo = e.Name()
			break
		}
	}
	if foundGo == "" {
		t.Fatalf("expected migration filename suffix _create_teams.go in %v", entries)
	}

	b, _ := os.ReadFile(filepath.Join(root, "database", "migrations", foundGo))
	content := string(b)
	if !strings.Contains(content, "s.Create(\"teams\"") || !strings.Contains(content, "s.DropIfExists(\"teams\")") {
		t.Errorf("expected Laravel-style schema builder syntax in: %s", content)
	}
}

func TestMake_MigrationSQL(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"--kind", "migration", "--name", "create_items.sql"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake migration failed with code %v", code)
	}

	entries, err := os.ReadDir(filepath.Join(root, "database", "migrations"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected database/migrations/ directory with created file: %v", err)
	}

	var foundSQL string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "_create_items.sql") {
			foundSQL = e.Name()
			break
		}
	}
	if foundSQL == "" {
		t.Fatalf("expected migration filename suffix _create_items.sql in %v", entries)
	}

	b, _ := os.ReadFile(filepath.Join(root, "database", "migrations", foundSQL))
	content := string(b)
	if !strings.Contains(content, "-- +up") || !strings.Contains(content, "-- +down") {
		t.Errorf("expected SQL migration markers in: %s", content)
	}
}

func TestMake_Model(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"model", "account"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake model failed with code %v", code)
	}

	target := filepath.Join(root, "app", "modules", "accounts", "model.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/accounts/model.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "type Account struct") || (!strings.Contains(content, "orm.BaseModel") && !strings.Contains(content, `json:"created_at"`)) {
		t.Errorf("expected Account struct with BaseModel or timestamps, got: %s", content)
	}

	entityPath := filepath.Join(root, "app", "modules", "accounts", "entity.go")
	eb, err := os.ReadFile(entityPath)
	if err != nil {
		t.Fatalf("expected app/modules/accounts/entity.go to exist: %v", err)
	}
	if !strings.Contains(string(eb), "type AccountEntity struct") {
		t.Errorf("expected AccountEntity struct in entity.go, got: %s", string(eb))
	}

	dtoPath := filepath.Join(root, "app", "modules", "accounts", "dto.go")
	db, err := os.ReadFile(dtoPath)
	if err != nil {
		t.Fatalf("expected app/modules/accounts/dto.go to exist: %v", err)
	}
	if !strings.Contains(string(db), "type AccountDTO struct") {
		t.Errorf("expected AccountDTO struct in dto.go, got: %s", string(db))
	}
}

func TestMake_DTO(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"dto", "invoice"})

	if code := RunMake(fs); code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake dto failed with code %v", code)
	}
	target := filepath.Join(root, "app", "modules", "invoices", "dto.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/invoices/dto.go to exist: %v", err)
	}
	if !strings.Contains(string(b), "type InvoiceDTO struct") || !strings.Contains(string(b), "type CreateInvoiceRequest struct") {
		t.Errorf("expected InvoiceDTO and CreateInvoiceRequest in dto.go, got: %s", string(b))
	}

	fsData := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fsData)
	_ = fsData.Parse([]string{"data", "payment"})
	if code := RunMake(fsData); code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake data failed with code %v", code)
	}
	if _, err := os.Stat(filepath.Join(root, "app", "modules", "payments", "dto.go")); err != nil {
		t.Fatalf("expected app/modules/payments/dto.go to exist: %v", err)
	}
}

func TestMake_Entity(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"entity", "invoice"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake entity failed with code %v", code)
	}

	target := filepath.Join(root, "app", "modules", "invoices", "entity.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/invoices/entity.go to exist: %v", err)
	}
	if !strings.Contains(string(b), "type InvoiceEntity struct") || strings.Contains(string(b), "json:") {
		t.Errorf("expected pure InvoiceEntity struct without json tags, got: %s", string(b))
	}
}

func TestMake_Seeder(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"seeder", "User"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake seeder failed with code %v", code)
	}

	target := filepath.Join(root, "database", "seeds", "user_seeder.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected database/seeds/user_seeder.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "seeder.Register") || !strings.Contains(content, "UserSeeder") {
		t.Errorf("expected UserSeeder content, got: %s", content)
	}
}

func TestMake_Factory(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"factory", "User"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake factory failed with code %v", code)
	}

	target := filepath.Join(root, "database", "factories", "user_factory.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected database/factories/user_factory.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "UserFactory") || !strings.Contains(content, "seeder.NewFactory") {
		t.Errorf("expected UserFactory content, got: %s", content)
	}
}

func TestMake_Repository(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"repository", "User"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake repository failed with code %v", code)
	}

	target := filepath.Join(root, "app", "modules", "users", "repository.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/users/repository.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "NewRepository") || !strings.Contains(content, "repository.New") {
		t.Errorf("expected domain repository content, got: %s", content)
	}
}

func TestMake_Middleware(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"middleware", "auth"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake middleware failed with code %v", code)
	}

	target := filepath.Join(root, "app", "middleware", "auth.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/middleware/auth.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "func Auth(next http.Handler) http.Handler") {
		t.Errorf("expected Auth middleware function, got: %s", content)
	}
}

func TestMake_Service(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"service", "billing"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake service failed with code %v", code)
	}

	target := filepath.Join(root, "app", "modules", "billings", "service.go")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected app/modules/billings/service.go to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "type BillingService interface") || !strings.Contains(content, "NewBillingService()") {
		t.Errorf("expected BillingService interface and constructor, got: %s", content)
	}
}

func TestMake_Chapter(t *testing.T) {
	root := setupTestRoot(t)
	oldWd, _ := os.Getwd()
	defer os.Chdir(oldWd)
	_ = os.Chdir(root)

	fs := flag.NewFlagSet("make", flag.ContinueOnError)
	RegisterMake(fs)
	_ = fs.Parse([]string{"chapter", "intro"})

	code := RunMake(fs)
	if code != errs.ExitCodeSuccess {
		t.Fatalf("RunMake chapter failed with code %v", code)
	}

	target := filepath.Join(root, "content", "01-intro.md")
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("expected content/01-intro.md to exist: %v", err)
	}
	content := string(b)
	if !strings.Contains(content, "title: \"Intro\"") || !strings.Contains(content, "# Intro") {
		t.Errorf("expected frontmatter and heading in chapter, got: %s", content)
	}
}
