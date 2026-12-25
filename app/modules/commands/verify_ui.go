package commands

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"pkg.krewire.com/go/core/model"
	"pkg.krewire.com/go/tui/screen"
	"pkg.krewire.com/go/tui/term"
)

func verifyStatusRGB(status model.VerificationStatus) term.RGB {
	switch status {
	case model.GatePassed:
		return uiGreen
	case model.GateFailed, model.GateBlocked:
		return uiCritical
	case model.GateSkipped:
		return uiYellow
	default:
		return uiTeal
	}
}

// runVerifyUI launches a full-screen interactive TrueColor verification evidence explorer.
func runVerifyUI(record model.TaskVerificationRecord, ledgerPath string) error {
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

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	go func() {
		for range sigCh {
			sc.Resize(term.TerminalWidth(os.Stdout), h)
		}
	}()

	passed, failed, skipped, totalMS := verifyGateStats(record)
	tabs := []string{"ALL", "FAILED", "PASSED"}
	activeTab := 0
	if failed > 0 {
		activeTab = 1
	}
	selected := 0
	scroll := 0

	filterGates := func() []model.VerificationEvidence {
		if activeTab == 0 {
			return record.Gates
		}
		var out []model.VerificationEvidence
		for _, g := range record.Gates {
			if tabs[activeTab] == "FAILED" && (g.Status == model.GateFailed || g.Status == model.GateBlocked) {
				out = append(out, g)
			} else if tabs[activeTab] == "PASSED" && g.Status == model.GatePassed {
				out = append(out, g)
			}
		}
		return out
	}

	total := len(record.Gates)
	passRate := 100
	if total > 0 {
		passRate = (passed * 100) / total
	}

	render := func() {
		items := filterGates()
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
		sc.FillRect(0, 0, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, 0, 20, " ◈ KREWIRE VERIFY ", screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiTeal.R, uiTeal.G, uiTeal.B).WithBold())
		tx := 22
		for i, tab := range tabs {
			lbl := " " + tab + " "
			ts := screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B)
			if i == activeTab {
				ts = screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiGreen.R, uiGreen.G, uiGreen.B).WithBold()
			}
			if tx+len(lbl) < sc.Width-16 {
				sc.DrawText(tx, 0, len(lbl), lbl, ts)
			}
			tx += len(lbl) + 1
		}
		verdict, vCol := " VERIFIED ", uiGreen
		if !record.OverallVerified {
			verdict, vCol = " FAILED ", uiCritical
		}
		sc.DrawText(sc.Width-len(verdict)-2, 0, len(verdict), verdict, screen.FG(255, 255, 255).WithBG(vCol.R, vCol.G, vCol.B).WithBold())

		metrics := []struct {
			k, v string
			col  term.RGB
		}{
			{"GATES", fmt.Sprintf("%d", total), uiTeal},
			{"PASS", fmt.Sprintf("%d", passed), uiGreen},
			{"FAIL", fmt.Sprintf("%d", failed), uiCritical},
			{"SKIP", fmt.Sprintf("%d", skipped), uiYellow},
			{"TIME", fmt.Sprintf("%dms", totalMS), uiTeal},
		}
		cardW := max(10, (sc.Width-4)/len(metrics)-1)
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

		bodyY := 4
		bodyH := sc.Height - bodyY - 1
		if bodyH < 6 {
			bodyH = 6
		}
		leftW := (sc.Width * 50) / 100
		if leftW < 28 {
			leftW = 28
		}
		rightX := leftW + 2
		rightW := sc.Width - rightX - 1

		sc.DrawBox(1, bodyY, leftW, bodyH, fmt.Sprintf("Gates (%d) — %s", len(items), record.TaskID), brd, surf)
		listH := bodyH - 2
		if selected >= scroll+listH {
			scroll = selected - listH + 1
		}
		if len(items) == 0 {
			sc.DrawText(3, bodyY+2, leftW-4, "No gates match this filter.", muted)
		} else {
			for i := 0; i < listH && scroll+i < len(items); i++ {
				idx := scroll + i
				g := items[idx]
				ry := bodyY + 1 + i
				rowStyle := surf
				if idx == selected {
					rowStyle = screen.FG(255, 255, 255).WithBG(uiSelect.R, uiSelect.G, uiSelect.B).WithBold()
					sc.FillRect(2, ry, leftW-2, 1, ' ', rowStyle)
				}
				scol := verifyStatusRGB(g.Status)
				pillFG := uiBg
				if g.Status == model.GateFailed || g.Status == model.GateBlocked {
					pillFG = term.RGB{R: 255, G: 255, B: 255}
				}
				label := strings.ToUpper(string(g.Status))
				if len(label) > 6 {
					label = label[:6]
				}
				sc.DrawText(3, ry, 8, " "+label+" ", screen.FG(pillFG.R, pillFG.G, pillFG.B).WithBG(scol.R, scol.G, scol.B).WithBold())
				sc.DrawText(12, ry, leftW-14, fmt.Sprintf("%-9s %dms  %s", g.GateID, g.DurationMs, g.Command), rowStyle)
			}
		}

		if rightW >= 22 {
			sc.DrawBox(rightX, bodyY, rightW, bodyH, "Evidence Inspector", brd, surf)
			if bodyH >= 12 && rightW >= 26 {
				bc := term.NewBrailleCanvas(6, 3)
				bc.Arc(6, 6, 4.8, -90, -90+float64(passRate)*3.6)
				rCol := uiGreen
				if !record.OverallVerified {
					rCol = uiCritical
				}
				gStyle := screen.FG(rCol.R, rCol.G, rCol.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold()
				for i, ln := range bc.Lines() {
					sc.DrawText(rightX+2, bodyY+1+i, 8, ln, gStyle)
				}
				sc.DrawText(rightX+10, bodyY+1, rightW-12, "COMMIT "+shortHash(record.GitCommit), muted)
				sc.DrawText(rightX+10, bodyY+2, rightW-12, fmt.Sprintf("%d%% verified", passRate), gStyle)
				meta := "agent=" + record.AgentID
				if ledgerPath != "" {
					meta += " · ledger"
				}
				sc.DrawText(rightX+10, bodyY+3, rightW-12, meta, muted)
			}
			detY := bodyY + 5
			if len(items) > 0 && detY < bodyY+bodyH-1 {
				g := items[selected]
				sc.DrawText(rightX+2, detY, rightW-4, g.GateID+" — "+g.Description, screen.FG(uiTeal.R, uiTeal.G, uiTeal.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				detY++
				sc.DrawText(rightX+2, detY, rightW-4, fmt.Sprintf("cmd: %s  exit=%d  %dms", g.Command, g.ExitCode, g.DurationMs), muted)
				detY++
				sc.DrawText(rightX+2, detY, rightW-4, "hash: "+g.EvidenceHash, muted)
				detY += 2
				if g.Output != "" {
					for _, rawLn := range strings.Split(g.Output, "\n") {
						for _, part := range strings.Split(term.Wrap(rawLn, rightW-4), "\n") {
							if detY >= bodyY+bodyH-1 {
								break
							}
							sc.DrawText(rightX+2, detY, rightW-4, part, muted)
							detY++
						}
					}
				}
			}
		}

		fy := sc.Height - 1
		sc.FillRect(0, fy, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, fy, sc.Width-4, "↑/↓ j/k Navigate  ·  Tab Filter  ·  Mouse Click/Scroll  ·  q/Esc Quit", screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B))
		sc.Flush()
	}

	render()
	for {
		ev, err := sc.ReadEvent()
		if err != nil {
			return nil
		}
		items := filterGates()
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
			if ev.Y >= 5 && ev.Y < sc.Height-2 && ev.X <= (sc.Width*50)/100 {
				clicked := scroll + (ev.Y - 5)
				if clicked >= 0 && clicked < len(items) {
					selected = clicked
				}
			}
		}
		render()
	}
}
