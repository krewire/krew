package cli

import (
	"flag"
	"fmt"

	aicli "pkg.krewire.com/go/ai/agent/cli"
	"pkg.krewire.com/go/core/errors"
)

func registerDaemonFlags(fs *flag.FlagSet) {
	fs.Int("port", aicli.DefaultServePort, "Port to listen on")
	fs.String("host", aicli.DefaultServeHost, "Host address to listen on")
	fs.String("persona", aicli.DefaultPersonaName, "Default agent persona")
	fs.String("workspace", aicli.DefaultWorkspaceDir, "Workspace directory")
	fs.String("token", "", "Shared secret Bearer token for authentication")
	fs.Bool("no-auth", false, "Disable authentication for local loopback development")
}

func runDaemonCmd(fs *flag.FlagSet) errs.ExitCode {
	aicli.RunServe(flagArgs(fs))
	return errs.ExitCodeSuccess
}

func registerSessionsFlags(fs *flag.FlagSet) {
	fs.String("dir", "", "Custom sessions directory override")
}

func runSessionsCmd(fs *flag.FlagSet) errs.ExitCode {
	aicli.RunSessions(flagArgs(fs))
	return errs.ExitCodeSuccess
}

func registerExportFlags(fs *flag.FlagSet) {
	fs.String("format", aicli.DefaultExportFormat, "Export format (default: markdown)")
	fs.String("dir", "", "Custom sessions directory override")
}

func runExportCmd(fs *flag.FlagSet) errs.ExitCode {
	aicli.RunExport(flagArgs(fs))
	return errs.ExitCodeSuccess
}

func flagArgs(fs *flag.FlagSet) []string {
	var args []string
	fs.Visit(func(f *flag.Flag) {
		args = append(args, fmt.Sprintf("--%s=%s", f.Name, f.Value.String()))
	})
	args = append(args, fs.Args()...)
	return args
}
