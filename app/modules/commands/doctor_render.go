package commands

import (
	"fmt"
)

func renderDoctorConsole(report DoctorReport) {
	ui := newCmdTUI()
	ui.out.Intro("krew doctor — Environment & Toolchain Diagnostics")

	envRows := [][]string{
		{"OS / Arch", fmt.Sprintf("%s/%s (%s CPUs)", report.Environment["os"], report.Environment["arch"], report.Environment["cpus"])},
		{"Krew CLI", report.Environment["krew_version"]},
	}
	if cr, ok := report.Environment["go_compiler"]; ok {
		envRows = append(envRows, []string{"Go runtime", cr})
	}
	ui.out.Table([]string{"Environment", "Value"}, envRows)

	for _, c := range report.Checks {
		msg := fmt.Sprintf("%s: %s", c.Name, c.Message)
		switch c.Status {
		case StatusPass:
			ui.out.Success(msg)
		case StatusWarn:
			ui.out.Warn(msg)
		case StatusFail:
			ui.err.Error(msg)
		}
		if c.Remediation != "" {
			ui.out.Info("Fix: " + c.Remediation)
		}
	}

	if report.Passed {
		ui.out.Success("Doctor Result: " + report.Summary)
	} else {
		ui.err.Error("Doctor Result: " + report.Summary)
	}
}
