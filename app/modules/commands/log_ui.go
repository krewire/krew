package commands

import (
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"pkg.krewire.com/go/tui/screen"
	"pkg.krewire.com/go/tui/term"
)

func logLevelRGB(lvl string) term.RGB {
	switch normalizeLogLevel(lvl) {
	case "FATAL":
		return uiCritical
	case "ERROR":
		return uiOrange
	case "WARN":
		return uiYellow
	case "DEBUG":
		return uiMuted
	default:
		return uiTeal
	}
}

// runLogUI launches a full-screen interactive TrueColor log viewer.
func runLogUI(source string, entries []LogEntry) error {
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

	tabs := []string{"ALL", "ERROR", "WARN", "INFO", "DEBUG"}
	activeTab := 0
	selected := 0
	scroll := 0

	filterEntries := func() []LogEntry {
		if activeTab == 0 {
			return entries
		}
		want := tabs[activeTab]
		var out []LogEntry
		for _, e := range entries {
			lvl := normalizeLogLevel(e.Level)
			if lvl == want || (want == "ERROR" && lvl == "FATAL") {
				out = append(out, e)
			}
		}
		return out
	}

	render := func() {
		items := filterEntries()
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
		sc.DrawText(2, 0, 18, " ◈ KREWIRE LOGS ", screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiTeal.R, uiTeal.G, uiTeal.B).WithBold())
		tx := 20
		for i, tab := range tabs {
			lbl := " " + tab + " "
			ts := screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B)
			if i == activeTab {
				ts = screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(uiGreen.R, uiGreen.G, uiGreen.B).WithBold()
			}
			if tx+len(lbl) < sc.Width-2 {
				sc.DrawText(tx, 0, len(lbl), lbl, ts)
			}
			tx += len(lbl) + 1
		}

		bodyY := 1
		bodyH := sc.Height - 2
		if bodyH < 6 {
			bodyH = 6
		}
		leftW := (sc.Width * 62) / 100
		if leftW < 32 {
			leftW = 32
		}
		rightX := leftW + 2
		rightW := sc.Width - rightX - 1

		sc.DrawBox(1, bodyY, leftW, bodyH, fmt.Sprintf("%s (%d)", source, len(items)), brd, surf)
		listH := bodyH - 2
		if selected >= scroll+listH {
			scroll = selected - listH + 1
		}
		if len(items) == 0 {
			sc.DrawText(3, bodyY+2, leftW-4, "No matching log entries.", muted)
		} else {
			for i := 0; i < listH && scroll+i < len(items); i++ {
				idx := scroll + i
				e := items[idx]
				ry := bodyY + 1 + i
				rowStyle := surf
				if idx == selected {
					rowStyle = screen.FG(255, 255, 255).WithBG(uiSelect.R, uiSelect.G, uiSelect.B).WithBold()
					sc.FillRect(2, ry, leftW-2, 1, ' ', rowStyle)
				}
				lcol := logLevelRGB(e.Level)
				lbl := fmt.Sprintf("%-5s", normalizeLogLevel(e.Level))
				sc.DrawText(3, ry, 7, " "+lbl+" ", screen.FG(uiBg.R, uiBg.G, uiBg.B).WithBG(lcol.R, lcol.G, lcol.B).WithBold())
				sc.DrawText(11, ry, leftW-13, e.Message, rowStyle)
			}
		}

		if rightW >= 22 {
			sc.DrawBox(rightX, bodyY, rightW, bodyH, "Entry Detail", brd, surf)
			if len(items) > 0 {
				e := items[selected]
				y := bodyY + 1
				sc.DrawText(rightX+2, y, rightW-4, normalizeLogLevel(e.Level)+" · "+e.Source, screen.FG(uiTeal.R, uiTeal.G, uiTeal.B).WithBG(uiSurface.R, uiSurface.G, uiSurface.B).WithBold())
				y++
				if e.Timestamp != "" {
					sc.DrawText(rightX+2, y, rightW-4, e.Timestamp, muted)
					y++
				}
				if e.LogID != "" {
					sc.DrawText(rightX+2, y, rightW-4, "log_id="+e.LogID, muted)
					y++
				}
				y++
				for _, part := range strings.Split(term.Wrap(e.Message, rightW-4), "\n") {
					if y >= bodyY+bodyH-1 {
						break
					}
					sc.DrawText(rightX+2, y, rightW-4, part, surf)
					y++
				}
				if len(e.Fields) > 0 && y < bodyY+bodyH-2 {
					y++
					keys := make([]string, 0, len(e.Fields))
					for k := range e.Fields {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						if y >= bodyY+bodyH-1 {
							break
						}
						sc.DrawText(rightX+2, y, rightW-4, k+"="+e.Fields[k], muted)
						y++
					}
				}
			}
		}

		fy := sc.Height - 1
		sc.FillRect(0, fy, sc.Width, 1, ' ', hdr)
		sc.DrawText(2, fy, sc.Width-4, "↑/↓ j/k Navigate  ·  Tab Level  ·  Mouse Click/Scroll  ·  q/Esc Quit", screen.FG(uiMuted.R, uiMuted.G, uiMuted.B).WithBG(uiHeader.R, uiHeader.G, uiHeader.B))
		sc.Flush()
	}

	render()
	for {
		ev, err := sc.ReadEvent()
		if err != nil {
			return nil
		}
		items := filterEntries()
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
			if ev.Y >= 2 && ev.Y < sc.Height-2 && ev.X <= (sc.Width*62)/100 {
				clicked := scroll + (ev.Y - 2)
				if clicked >= 0 && clicked < len(items) {
					selected = clicked
				}
			}
		}
		render()
	}
}
