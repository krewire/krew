package commands

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/krewire/krew/app/modules/audit"
	"pkg.krewire.com/go/tui/screen"
	"pkg.krewire.com/go/tui/term"
)

var (
	uiBg       = term.RGB{R: 11, G: 18, B: 32}
	uiSurface  = term.RGB{R: 17, G: 26, B: 46}
	uiHeader   = term.RGB{R: 22, G: 34, B: 58}
	uiSelect   = term.RGB{R: 30, G: 58, B: 95}
	uiBorder   = term.RGB{R: 51, G: 78, B: 112}
	uiText     = term.RGB{R: 226, G: 232, B: 240}
	uiMuted    = term.RGB{R: 148, G: 163, B: 184}
	uiTeal     = term.RGB{R: 0, G: 209, B: 193}
	uiGreen    = term.RGB{R: 57, G: 211, B: 83}
	uiYellow   = term.RGB{R: 250, G: 204, B: 21}
	uiOrange   = term.RGB{R: 249, G: 115, B: 22}
	uiRed      = term.RGB{R: 239, G: 68, B: 68}
	uiCritical = term.RGB{R: 220, G: 38, B: 38}
	uiTrack    = term.RGB{R: 39, G: 52, B: 73}
)

func severityRGB(s audit.Severity) term.RGB {
	switch s {
	case audit.SeverityCritical:
		return uiCritical
	case audit.SeverityHigh:
		return uiOrange
	case audit.SeverityMedium:
		return uiYellow
	case audit.SeverityLow:
		return uiTeal
	default:
		return uiMuted
	}
}

func severityShort(s audit.Severity) string {
	switch s {
	case audit.SeverityCritical:
		return "CRIT"
	case audit.SeverityHigh:
		return "HIGH"
	case audit.SeverityMedium:
		return " MED"
	case audit.SeverityLow:
		return " LOW"
	default:
		return "INFO"
	}
}

func healthScore(rep *audit.Report) int {
	penalty := rep.Summary.BySeverity[audit.SeverityCritical]*25 +
		rep.Summary.BySeverity[audit.SeverityHigh]*12 +
		rep.Summary.BySeverity[audit.SeverityMedium]*5 +
		rep.Summary.BySeverity[audit.SeverityLow]*2
	score := 100 - penalty
	if score < 0 {
		score = 0
	}
	return score
}

// runAuditUI launches a full-screen interactive TrueColor Audit dashboard.
func runAuditUI(rep *audit.Report) error {
	w := term.TerminalWidth(os.Stdout)
	h := 30
	if rows := os.Getenv("LINES"); rows != "" {
		_, _ = fmt.Sscanf(rows, "%d", &h)
	}
	if h < 18 {
		h = 24
	}
	sc := screen.New(os.Stdin, os.Stdout, w, h)
	if err := sc.Open(); err != nil {
		return err
	}
	defer sc.Close()

	// Handle terminal resize cleanly.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	go func() {
		for range sigCh {
			sc.Resize(term.TerminalWidth(os.Stdout), h)
		}
	}()

	tabs := []string{"ALL", "SECURITY", "DEAD-CODE", "HEALTH", "SRP"}
	activeTab := 0
	selected := 0
	scroll := 0

	filterFindings := func() []audit.Finding {
		if activeTab == 0 {
			return rep.Findings
		}
		cat := audit.Category(strings.ToLower(tabs[activeTab]))
		var out []audit.Finding
		for _, f := range rep.Findings {
			if f.Category == cat {
				out = append(out, f)
			}
		}
		return out
	}

	render := func() {
		items := filterFindings()
		if selected >= len(items) {
			selected = max(0, len(items)-1)
		}
		if selected < scroll {
			scroll = selected
		}

		bg := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiBg.R, uiBg.G, uiBg.B)
		hdr := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B)
		surf := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)
		brd := screen.FG(uiBorder.R, uiBorder.G, uiBorder.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)
		muted := screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)

		sc.Clear(bg)

		// Top bar (row 0)
		sc.FillRect(0, 0, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, 0, 22, " ◈ KREWIRE AUDIT ", screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiTeal.R, uiTeal.G, uiTeal.B).WithBold())
		tx := 21
		for i, tab := range tabs {
			lbl := " " + tab + " "
			ts := screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B)
			if i == activeTab {
				ts = screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiGreen.R, uiGreen.G, uiGreen.B).WithBold()
			}
			if tx+len(lbl) < sc.Width-14 {
				sc.DrawText(tx, 0, len(lbl), lbl, ts)
			}
			tx += len(lbl) + 1
		}
		verdict := " PASSED "
		vCol := uiGreen
		if !rep.Summary.Passed {
			verdict = " FAILED "
			vCol = uiCritical
		}
		sc.DrawText(sc.Width-len(verdict)-2, 0, len(verdict), verdict, screen.FG(255, 255, 255).WithBG(vCol.R, vCol.G, vCol.B).WithBold())

		// KPI strip (rows 2..4)
		metrics := []struct {
			k, v string
			col  term.RGB
		}{
			{"FILES", fmt.Sprintf("%d", rep.Summary.FilesScanned), uiTeal},
			{"PKGS", fmt.Sprintf("%d", rep.Summary.PackagesScanned), uiTeal},
			{"CRIT", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityCritical]), uiCritical},
			{"HIGH", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityHigh]), uiOrange},
			{"MED", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityMedium]), uiYellow},
			{"LOW", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityLow]), uiTeal},
			{"INFO", fmt.Sprintf("%d", rep.Summary.BySeverity[audit.SeverityInfo]), uiMuted},
		}
		cardW := max(8, (sc.Width-4)/len(metrics)-1)
		cx := 1
		for _, m := range metrics {
			if cx+cardW > sc.Width-1 {
				break
			}
			sc.DrawBox(cx, 1, cardW, 3, "", screen.FG(uiBorder.R, uiBorder.G, uiBorder.B).WithBG(uiBg.R, uiBg.G, uiBg.B), surf)
			sc.DrawText(cx+2, 2, cardW-3, m.k+" ", muted)
			sc.DrawText(cx+2+len(m.k)+1, 2, cardW-len(m.k)-4, m.v, screen.FG(m.col.R, m.col.G, m.col.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
			cx += cardW + 1
		}

		// Split pane body (rows 4..sc.Height-2)
		bodyY := 4
		bodyH := sc.Height - bodyY - 1
		if bodyH < 6 {
			bodyH = 6
		}
		leftW := (sc.Width * 56) / 100
		if leftW < 30 {
			leftW = 30
		}
		rightX := leftW + 2
		rightW := sc.Width - rightX - 1

		// Left Pane: Findings list
		sc.DrawBox(1, bodyY, leftW, bodyH, fmt.Sprintf("Findings (%d)", len(items)), brd, surf)
		listH := bodyH - 2
		if selected >= scroll+listH {
			scroll = selected - listH + 1
		}
		if len(items) == 0 {
			sc.DrawText(3, bodyY+2, leftW-4, "No findings in this category.", screen.FG(uiGreen.R, uiGreen.G, uiGreen.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
		} else {
			for i := 0; i < listH && scroll+i < len(items); i++ {
				idx := scroll + i
				f := items[idx]
				ry := bodyY + 1 + i
				rowStyle := surf
				if idx == selected {
					rowStyle = screen.FG(255, 255, 255).WithBG(uiSelect.R, uiSelect.G, uiSelect.B).WithBold()
					sc.FillRect(2, ry, leftW-2, 1, ' ', rowStyle)
				}
				scol := severityRGB(f.Severity)
				pillFG := uiBg
				if f.Severity == audit.SeverityCritical {
					pillFG = term.RGB{R: 255, G: 255, B: 255}
				}
				sc.DrawText(3, ry, 6, " "+severityShort(f.Severity)+" ", screen.FG(pillFG.R, pillFG.G, pillFG.B).WithBG(scol.R, scol.G, scol.B).WithBold())
				sc.DrawText(10, ry, 8, f.RuleID, rowStyle)
				loc := f.File
				if f.Line > 0 {
					loc = fmt.Sprintf("%s:%d", f.File, f.Line)
				}
				sc.DrawText(19, ry, leftW-21, loc, rowStyle)
			}
		}

		// Right Pane: Inspector + Braille Health Ring + Distribution
		if rightW >= 22 {
			score := healthScore(rep)
			sc.DrawBox(rightX, bodyY, rightW, bodyH, "Inspector & Health", brd, surf)

			// Braille circular gauge for Health Score
			scoreCol := uiGreen
			if score < 80 {
				scoreCol = uiYellow
			}
			if score < 50 {
				scoreCol = uiCritical
			}
			if bodyH >= 12 && rightW >= 26 {
				bc := term.NewBrailleCanvas(6, 3)
				endDeg := float64(score) * 3.6
				bc.Arc(6, 6, 4.8, -90, -90+endDeg)
				gStyle := screen.FG(scoreCol.R, scoreCol.G, scoreCol.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold()
				for i, ln := range bc.Lines() {
					sc.DrawText(rightX+2, bodyY+1+i, 8, ln, gStyle)
				}
				sc.DrawText(rightX+10, bodyY+1, rightW-12, "HEALTH SCORE", muted)
				sc.DrawText(rightX+10, bodyY+2, rightW-12, fmt.Sprintf("%d / 100", score), screen.FG(scoreCol.R, scoreCol.G, scoreCol.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				sc.DrawText(rightX+10, bodyY+3, rightW-12, fmt.Sprintf("%dms scan", rep.DurationMS), muted)
			}

			// Severity distribution bars
			barY := bodyY + 5
			barW := max(8, rightW-14)
			for _, row := range []struct {
				lbl string
				val int
				col term.RGB
			}{
				{"CRIT", rep.Summary.BySeverity[audit.SeverityCritical], uiCritical},
				{"HIGH", rep.Summary.BySeverity[audit.SeverityHigh], uiOrange},
				{"MED ", rep.Summary.BySeverity[audit.SeverityMedium], uiYellow},
				{"LOW ", rep.Summary.BySeverity[audit.SeverityLow], uiTeal},
			} {
				if barY >= bodyY+bodyH-5 {
					break
				}
				sc.DrawText(rightX+2, barY, 5, row.lbl, screen.FG(row.col.R, row.col.G, row.col.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				sc.DrawProgressBar(rightX+7, barY, barW, row.val, max(1, rep.Summary.Total), row.col, uiTrack, surf)
				sc.DrawText(rightX+8+barW, barY, 4, fmt.Sprintf("%d", row.val), muted)
				barY++
			}

			// Selected finding detail
			detY := barY + 1
			if len(items) > 0 && detY < bodyY+bodyH-1 {
				f := items[selected]
				sc.DrawText(rightX+2, detY, rightW-4, f.RuleID+" · "+string(f.Category), screen.FG(uiTeal.R, uiTeal.G, uiTeal.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				detY++
				loc := f.File
				if f.Line > 0 {
					loc = fmt.Sprintf("%s:%d", f.File, f.Line)
				}
				sc.DrawText(rightX+2, detY, rightW-4, loc, screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				detY++
				for _, part := range strings.Split(term.Wrap(f.Message, rightW-4), "\n") {
					if detY >= bodyY+bodyH-1 {
						break
					}
					sc.DrawText(rightX+2, detY, rightW-4, part, surf)
					detY++
				}
				if f.FixHint != "" && detY < bodyY+bodyH-2 {
					detY++
					sc.DrawText(rightX+2, detY, rightW-4, "Fix:", screen.FG(uiGreen.R, uiGreen.G, uiGreen.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
					detY++
					for _, part := range strings.Split(term.Wrap(f.FixHint, rightW-4), "\n") {
						if detY >= bodyY+bodyH-1 {
							break
						}
						sc.DrawText(rightX+2, detY, rightW-4, part, muted)
						detY++
					}
				}
			}
		}

		// Footer bar
		fy := sc.Height - 1
		sc.FillRect(0, fy, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, fy, sc.Width-4, "↑/↓ j/k Navigate  ·  Tab Filter  ·  Mouse Click/Scroll  ·  q/Esc Quit", screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B))
		if rep.LatestPath != "" && sc.Width > 95 {
			sc.DrawText(sc.Width-len(rep.LatestPath)-2, fy, len(rep.LatestPath), rep.LatestPath, screen.FG(uiTeal.R, uiTeal.G, uiTeal.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B))
		}
		sc.Flush()
	}

	render()
	for {
		ev, err := sc.ReadEvent()
		if err != nil {
			return nil
		}
		items := filterFindings()
		switch ev.Kind {
		case screen.EventCtrlC, screen.EventEsc:
			return nil
		case screen.EventRune:
			switch ev.Rune {
			case 'q', 'Q':
				return nil
			case 'j':
				if selected < len(items)-1 {
					selected++
				}
			case 'k':
				if selected > 0 {
					selected--
				}
			}
		case screen.EventDown, screen.EventScrollDown:
			if selected < len(items)-1 {
				selected++
			}
		case screen.EventUp, screen.EventScrollUp:
			if selected > 0 {
				selected--
			}
		case screen.EventTab:
			activeTab = (activeTab + 1) % len(tabs)
			selected = 0
			scroll = 0
		case screen.EventMouseClick:
			// Click inside left findings list selects that row.
			if ev.Y >= 5 && ev.Y < sc.Height-2 && ev.X <= (sc.Width*56)/100 {
				clicked := scroll + (ev.Y - 5)
				if clicked >= 0 && clicked < len(items) {
					selected = clicked
				}
			}
		}
		render()
	}
}
