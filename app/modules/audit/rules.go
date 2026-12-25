package audit

var builtinRules = []Rule{
	// Security rules
	{
		ID:          "SEC-001",
		Category:    CategorySecurity,
		Severity:    SeverityCritical,
		Title:       "Hardcoded secret or API token",
		Description: "Detects private key headers, known API token prefixes, and hardcoded credential literals.",
		FixHint:     "Load secrets from environment variables or a secret manager instead of committing literals.",
	},
	{
		ID:          "SEC-002",
		Category:    CategorySecurity,
		Severity:    SeverityCritical,
		Title:       "Dynamic SQL query formatting",
		Description: "Detects SQL statements constructed with fmt.Sprintf, which risks SQL injection.",
		FixHint:     "Use parameterized queries or the query builder with bound placeholders.",
	},
	{
		ID:          "SEC-003",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "Shell command invocation",
		Description: "Detects exec.Command calls invoking a shell with -c.",
		FixHint:     "Pass the executable and arguments directly without invoking a shell interpreter.",
	},
	{
		ID:          "SEC-004",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "TLS certificate verification disabled",
		Description: "Detects InsecureSkipVerify set to true in TLS configurations.",
		FixHint:     "Enable certificate verification and configure proper CA roots for private endpoints.",
	},
	{
		ID:          "SEC-005",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "Weak cryptographic hash import",
		Description: "Detects imports of crypto/md5 or crypto/sha1.",
		FixHint:     "Use SHA-256/SHA-512 (crypto/sha256, crypto/sha512) or PBKDF2/Argon2 for passwords.",
	},
	{
		ID:          "SEC-006",
		Category:    CategorySecurity,
		Severity:    SeverityMedium,
		Title:       "Permissive file permissions",
		Description: "Detects world-writable or world-readable-writable file modes (0777, 0666).",
		FixHint:     "Restrict file permissions to 0600/0640 and directory permissions to 0700/0750.",
	},
	{
		ID:          "SEC-007",
		Category:    CategorySecurity,
		Severity:    SeverityMedium,
		Title:       "Unescaped template type conversion",
		Description: "Detects template.HTML/JS/CSS conversions that bypass contextual auto-escaping.",
		FixHint:     "Pass plain strings to templates or sanitize explicitly before converting.",
	},
	{
		ID:          "SEC-008",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "Sensitive file present in repository",
		Description: "Detects .env, .pem, or .key files inside the scanned project tree.",
		FixHint:     "Gitignore local secret files and keep only sanitized .env.example templates.",
	},
	{
		ID:          "SEC-009",
		Category:    CategorySecurity,
		Severity:    SeverityMedium,
		Title:       "External target=_blank link missing rel=\"noopener\"",
		Description: "Detects anchor tags with target=\"_blank\" that omit rel=\"noopener\" in .kiw templates.",
		FixHint:     "Add rel=\"noopener noreferrer\" to prevent reverse tabnabbing.",
	},
	{
		ID:          "SEC-010",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "Inline HTML event handler in .kiw template",
		Description: "Detects inline on*= event handler attributes (onclick, onerror, onload) that weaken CSP.",
		FixHint:     "Bind events via data-* attributes and compiled TypeScript modules instead.",
	},
	{
		ID:          "SEC-011",
		Category:    CategorySecurity,
		Severity:    SeverityHigh,
		Title:       "Unsafe javascript: URL in .kiw template",
		Description: "Detects javascript: scheme inside href or src attributes.",
		FixHint:     "Use an https:// or relative URL, or handle interactions in TypeScript.",
	},

	// Dead-code rules
	{
		ID:          "DEAD-001",
		Category:    CategoryDeadCode,
		Severity:    SeverityLow,
		Title:       "Unused unexported function",
		Description: "Unexported package-level function is declared but never referenced in the package.",
		FixHint:     "Remove the unused function or export/wire it where needed.",
	},
	{
		ID:          "DEAD-002",
		Category:    CategoryDeadCode,
		Severity:    SeverityLow,
		Title:       "Unused unexported type",
		Description: "Unexported package-level type is declared but never referenced in the package.",
		FixHint:     "Remove the unused type to reduce maintenance overhead.",
	},
	{
		ID:          "DEAD-003",
		Category:    CategoryDeadCode,
		Severity:    SeverityInfo,
		Title:       "Unused unexported const or var",
		Description: "Unexported package-level constant or variable is declared but never referenced in the package.",
		FixHint:     "Remove the unused symbol or reference it cleanly.",
	},
	{
		ID:          "DEAD-004",
		Category:    CategoryDeadCode,
		Severity:    SeverityMedium,
		Title:       "Unreachable code",
		Description: "Statements appear immediately after an unconditional return, panic, or os.Exit.",
		FixHint:     "Remove the unreachable statements or fix the surrounding control flow.",
	},

	// Code health rules
	{
		ID:          "HLT-001",
		Category:    CategoryHealth,
		Severity:    SeverityMedium,
		Title:       "Oversized function",
		Description: "Function exceeds the recommended line-count threshold (default: 150 lines).",
		FixHint:     "Split the function into smaller, cohesive helpers.",
	},
	{
		ID:          "HLT-002",
		Category:    CategoryHealth,
		Severity:    SeverityLow,
		Title:       "Package missing tests",
		Description: "Non-trivial Go package has source files but no *_test.go coverage.",
		FixHint:     "Add unit tests covering the package's core behavior and edge cases.",
	},
	{
		ID:          "HLT-003",
		Category:    CategoryHealth,
		Severity:    SeverityInfo,
		Title:       "Deferred marker comment",
		Description: "Detects TODO, FIXME, or HACK comments indicating unfinished or fragile code.",
		FixHint:     "Resolve the issue or track it in an issue tracker with an owner.",
	},
	{
		ID:          "HLT-004",
		Category:    CategoryHealth,
		Severity:    SeverityMedium,
		Title:       "Not-implemented panic stub",
		Description: "Detects panic(\"not implemented\") or panic(\"TODO\") placeholders in production code.",
		FixHint:     "Implement the behavior or return an explicit error instead of panicking.",
	},

	// Single Responsibility Principle (SRP) rules
	{
		ID:          "SRP-001",
		Category:    CategorySRP,
		Severity:    SeverityMedium,
		Title:       "Oversized source file (god file)",
		Description: "Non-test Go file exceeds the recommended line limit (default: 450 lines), signaling too many responsibilities.",
		FixHint:     "Split the file by cohesive concern or symbol cluster (see decomposition hints).",
	},
	{
		ID:          "SRP-002",
		Category:    CategorySRP,
		Severity:    SeverityMedium,
		Title:       "Overloaded struct type (god struct)",
		Description: "Struct declares too many fields (>12) or attached methods (>12), violating single responsibility.",
		FixHint:     "Group related fields and methods into focused collaborating types or services.",
	},
	{
		ID:          "SRP-003",
		Category:    CategorySRP,
		Severity:    SeverityMedium,
		Title:       "Mixed architectural concerns in one file",
		Description: "Single Go file imports packages spanning 3 or more distinct layers (HTTP, database, template/render, shell/exec, mail, crypto/auth).",
		FixHint:     "Separate transport handlers, persistence stores, rendering, and domain services into dedicated files or modules.",
	},
	{
		ID:          "SRP-004",
		Category:    CategorySRP,
		Severity:    SeverityLow,
		Title:       "High import fan-out",
		Description: "Go file imports more packages than recommended (default: 15), indicating high coupling and low cohesion.",
		FixHint:     "Extract unrelated orchestration into smaller cohesive modules with narrower dependency sets.",
	},
	{
		ID:          "SRP-005",
		Category:    CategorySRP,
		Severity:    SeverityLow,
		Title:       "High-complexity or long-parameter function",
		Description: "Function exceeds cyclomatic complexity (>15 decision points) or parameter count (>6 parameters).",
		FixHint:     "Extract cohesive helper functions or introduce an options/input struct.",
	},
}

// Rules returns a copy of all built-in audit rules.
func Rules() []Rule {
	out := make([]Rule, len(builtinRules))
	copy(out, builtinRules)
	return out
}

func ruleIndex() map[string]Rule {
	m := make(map[string]Rule, len(builtinRules))
	for _, r := range builtinRules {
		m[r.ID] = r
	}
	return m
}
