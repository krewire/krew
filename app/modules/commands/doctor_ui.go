package commands

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"pkg.krewire.com/go/tui/screen"
	"pkg.krewire.com/go/tui/term"
)

// runDoctorUI launches a full-screen interactive TrueColor Doctor dashboard.
func runDoctorUI(report DoctorReport) error {
	w := term.TerminalWidth(os.Stdout)
	h := 28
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

	passCnt, warnCnt, failCnt := 0, 0, 0
	for _, c := range report.Checks {
		switch c.Status {
		case StatusPass:
			passCnt++
		case StatusWarn:
			warnCnt++
		case StatusFail:
			failCnt++
		}
	}
	selected := 0
	scroll := 0

	calcLeftW := func() int {
		lw := (sc.Width * 56) / 100
		if lw < 28 {
			return 28
		}
		return lw
	}

	render := func() {
		bg := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiBg.R, uiBg.G, uiBg.B)
		hdr := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B)
		surf := screen.FG(uiText.R, uiText.G, uiText.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)
		brd := screen.FG(uiBorder.R, uiBorder.G, uiBorder.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)
		muted := screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B)
		sc.Clear(bg)

		// Header bar
		sc.FillRect(0, 0, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, 0, 22, " ◈ KREWIRE DOCTOR ", screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiTeal.R, uiTeal.G, uiTeal.B).WithBold())
		verdict, vCol := " HEALTHY ", uiGreen
		if !report.Passed {
			verdict, vCol = " ISSUES ", uiCritical
		}
		sc.DrawText(sc.Width-len(verdict)-2, 0, len(verdict), verdict, screen.FG(255, 255, 255).WithBG(vCol.R, vCol.G, vCol.B).WithBold())

		// KPI cards
		metrics := []struct {
			k, v string
			col  term.RGB
		}{
			{"CHECKS", fmt.Sprintf("%d", len(report.Checks)), uiTeal},
			{"PASS", fmt.Sprintf("%d", passCnt), uiGreen},
			{"WARN", fmt.Sprintf("%d", warnCnt), uiYellow},
			{"FAIL", fmt.Sprintf("%d", failCnt), uiCritical},
			{"OS", report.Environment["os"] + "/" + report.Environment["arch"], uiTeal},
		}
		cardW := max(10, (sc.Width-4)/len(metrics)-1)
		cx := 1
		for _, m := range metrics {
			if cx+cardW > sc.Width-1 {
				break
			}
			sc.DrawBox(cx, 1, cardW, 3, "", screen.FG(uiBorder.R, uiBorder.G, uiBorder.B).WithBG(uiBg.R, uiBg.G, uiBg.B), surf)
			sc.DrawText(cx+2, 2, cardW-3, m.k+" "+m.v, screen.FG(m.col.R, m.col.G, m.col.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
			cx += cardW + 1
		}

		// Split pane
		bodyY := 4
		bodyH := sc.Height - bodyY - 1
		leftW := calcLeftW()
		rightX := leftW + 2
		rightW := sc.Width - rightX - 1

		sc.DrawBox(1, bodyY, leftW, bodyH, fmt.Sprintf("Checks (%d)", len(report.Checks)), brd, surf)
		listH := bodyH - 2
		if selected < scroll {
			scroll = selected
		}
		if selected >= scroll+listH {
			scroll = selected - listH + 1
		}
		for i := 0; i < listH && scroll+i < len(report.Checks); i++ {
			idx := scroll + i
			c := report.Checks[idx]
			ry := bodyY + 1 + i
			rowStyle := surf
			if idx == selected {
				rowStyle = screen.FG(255, 255, 255).WithBG(uiSelect.R, uiSelect.G, uiSelect.B).WithBold()
				sc.FillRect(2, ry, leftW-2, 1, ' ', rowStyle)
			}
			pillTxt, pillCol := " PASS ", uiGreen
			switch c.Status {
			case StatusWarn:
				pillTxt, pillCol = " WARN ", uiYellow
			case StatusFail:
				pillTxt, pillCol = " FAIL ", uiCritical
			}
			sc.DrawText(3, ry, 6, pillTxt, screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(pillCol.R, pillCol.G, pillCol.B).WithBold())
			sc.DrawText(10, ry, leftW-12, c.Name, rowStyle)
		}

		if rightW >= 22 {
			sc.DrawBox(rightX, bodyY, rightW, bodyH, "Details & Readiness", brd, surf)
			total := max(1, len(report.Checks))
			pct := (passCnt * 100) / total
			scoreCol := uiGreen
			if pct < 80 {
				scoreCol = uiYellow
			}
			if failCnt > 0 {
				scoreCol = uiCritical
			}
			if bodyH >= 10 && rightW >= 26 {
				bc := term.NewBrailleCanvas(6, 3)
				bc.Arc(6, 6, 4.8, -90, -90+float64(pct)*3.6)
				gs := screen.FG(scoreCol.R, scoreCol.G, scoreCol.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold()
				for i, ln := range bc.Lines() {
					sc.DrawText(rightX+2, bodyY+1+i, 8, ln, gs)
				}
				sc.DrawText(rightX+10, bodyY+1, rightW-12, "READINESS", muted)
				sc.DrawText(rightX+10, bodyY+2, rightW-12, fmt.Sprintf("%d%% (%d/%d)", pct, passCnt, len(report.Checks)), gs)
			}
			if len(report.Checks) > 0 {
				c := report.Checks[selected]
				dy := bodyY + 5
				sc.DrawText(rightX+2, dy, rightW-4, c.Category+" · "+c.Name, screen.FG(uiTeal.R, uiTeal.G, uiTeal.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				dy += 2
				for _, part := range strings.Split(term.Wrap(c.Message, rightW-4), "\n") {
					if dy >= bodyY+bodyH-1 {
						break
					}
					sc.DrawText(rightX+2, dy, rightW-4, part, surf)
					dy++
				}
				if c.Remediation != "" && dy < bodyY+bodyH-2 {
					dy++
					sc.DrawText(rightX+2, dy, rightW-4, "Fix:", screen.FG(uiGreen.R, uiGreen.G, uiGreen.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
					dy++
					for _, part := range strings.Split(term.Wrap(c.Remediation, rightW-4), "\n") {
						if dy >= bodyY+bodyH-1 {
							break
						}
						sc.DrawText(rightX+2, dy, rightW-4, part, muted)
						dy++
					}
				}
			}
		}

		fy := sc.Height - 1
		sc.FillRect(0, fy, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, fy, sc.Width-4, "↑/↓ j/k Navigate  ·  Click/Scroll Mouse  ·  q/Esc Quit", screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B))
		sc.Flush()
	}

	render()
	for {
		ev, err := sc.ReadEvent()
		if err != nil {
			return nil
		}
		switch ev.Kind {
		case screen.EventCtrlC, screen.EventEsc:
			return nil
		case screen.EventRune:
			switch ev.Rune {
			case 'q', 'Q':
				return nil
			case 'j':
				if selected < len(report.Checks)-1 {
					selected++
				}
			case 'k':
				if selected > 0 {
					selected--
				}
			}
		case screen.EventDown, screen.EventScrollDown:
			if selected < len(report.Checks)-1 {
				selected++
			}
		case screen.EventUp, screen.EventScrollUp:
			if selected > 0 {
				selected--
			}
		case screen.EventMouseClick:
			if ev.Y >= 5 && ev.Y < sc.Height-2 && ev.X <= calcLeftW() {
				clicked := scroll + (ev.Y - 5)
				if clicked >= 0 && clicked < len(report.Checks) {
					selected = clicked
				}
			}
		}
		render()
	}
}
