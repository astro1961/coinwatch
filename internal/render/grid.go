package render

import (
	"strconv"
	"strings"
)

type cell struct {
	ch    rune
	fg    RGB
	bg    RGB
	hasBg bool
	bold  bool
}

// Grid is a fixed-size 2D terminal character canvas that renders exact btop-style boxes without overflow.
type Grid struct {
	W, H      int
	cells     []cell
	defaultFg RGB
}

// NewGrid allocates a WxH character grid.
func NewGrid(w, h int, defaultFg RGB) *Grid {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	cells := make([]cell, w*h)
	for i := range cells {
		cells[i] = cell{ch: ' ', fg: defaultFg}
	}
	return &Grid{W: w, H: h, cells: cells, defaultFg: defaultFg}
}

// Put writes a UTF-8 string starting at (x, y) clipped to grid bounds.
func (g *Grid) Put(x, y int, s string, fg RGB, bold bool) {
	if y < 0 || y >= g.H {
		return
	}
	col := x
	for _, r := range s {
		if col >= g.W {
			break
		}
		if col >= 0 {
			c := &g.cells[y*g.W+col]
			c.ch = r
			c.fg = fg
			c.hasBg = false
			c.bold = bold
		}
		col++
	}
}

// PutBg writes a string with an explicit background RGB color.
func (g *Grid) PutBg(x, y int, s string, fg, bg RGB, bold bool) {
	if y < 0 || y >= g.H {
		return
	}
	col := x
	for _, r := range s {
		if col >= g.W {
			break
		}
		if col >= 0 {
			c := &g.cells[y*g.W+col]
			c.ch = r
			c.fg = fg
			c.bg = bg
			c.hasBg = true
			c.bold = bold
		}
		col++
	}
}

// PutRune sets a single cell rune and foreground color.
func (g *Grid) PutRune(x, y int, r rune, fg RGB, bold bool) {
	if x < 0 || x >= g.W || y < 0 || y >= g.H {
		return
	}
	c := &g.cells[y*g.W+x]
	c.ch = r
	c.fg = fg
	c.hasBg = false
	c.bold = bold
}

// PutRuneBg sets a single cell rune with explicit foreground and background color.
func (g *Grid) PutRuneBg(x, y int, r rune, fg, bg RGB, bold bool) {
	if x < 0 || x >= g.W || y < 0 || y >= g.H {
		return
	}
	c := &g.cells[y*g.W+x]
	c.ch = r
	c.fg = fg
	c.bg = bg
	c.hasBg = true
	c.bold = bold
}

// SetBg tints an existing cell's background without altering its character or foreground.
func (g *Grid) SetBg(x, y int, bg RGB) {
	if x < 0 || x >= g.W || y < 0 || y >= g.H {
		return
	}
	c := &g.cells[y*g.W+x]
	c.bg = bg
	c.hasBg = true
}

// FillRect fills a rectangle with spaces and an explicit background color.
func (g *Grid) FillRect(x, y, w, h int, fg, bg RGB) {
	for ry := y; ry < y+h; ry++ {
		if ry < 0 || ry >= g.H {
			continue
		}
		for rx := x; rx < x+w; rx++ {
			if rx < 0 || rx >= g.W {
				continue
			}
			c := &g.cells[ry*g.W+rx]
			c.ch = ' '
			c.fg = fg
			c.bg = bg
			c.hasBg = true
			c.bold = false
		}
	}
}

// PutTrunc writes a string truncated cleanly to maxW runes.
func (g *Grid) PutTrunc(x, y, maxW int, s string, fg RGB, bold bool) {
	if maxW <= 0 {
		return
	}
	runes := []rune(s)
	if len(runes) > maxW {
		if maxW >= 2 {
			runes = append(runes[:maxW-1], '…')
		} else {
			runes = runes[:maxW]
		}
	}
	g.Put(x, y, string(runes), fg, bold)
}

// PutTruncBg writes a truncated string with explicit background color.
func (g *Grid) PutTruncBg(x, y, maxW int, s string, fg, bg RGB, bold bool) {
	if maxW <= 0 {
		return
	}
	runes := []rune(s)
	if len(runes) > maxW {
		if maxW >= 2 {
			runes = append(runes[:maxW-1], '…')
		} else {
			runes = runes[:maxW]
		}
	}
	g.PutBg(x, y, string(runes), fg, bg, bold)
}

// Box draws a rounded btop-style frame with an optional left and right title.
func (g *Grid) Box(x, y, w, h int, title, rightTitle string, borderCol, titleCol, rightCol RGB) {
	if w < 2 || h < 2 {
		return
	}
	g.PutRune(x, y, '╭', borderCol, false)
	g.PutRune(x+w-1, y, '╮', borderCol, false)
	g.PutRune(x, y+h-1, '╰', borderCol, false)
	g.PutRune(x+w-1, y+h-1, '╯', borderCol, false)

	for col := x + 1; col < x+w-1; col++ {
		g.PutRune(col, y, '─', borderCol, false)
		g.PutRune(col, y+h-1, '─', borderCol, false)
	}
	for row := y + 1; row < y+h-1; row++ {
		g.PutRune(x, row, '│', borderCol, false)
		g.PutRune(x+w-1, row, '│', borderCol, false)
	}

	if title != "" && w > 6 {
		lbl := " " + title + " "
		g.PutTrunc(x+2, y, w-4, lbl, titleCol, true)
	}
	if rightTitle != "" && w > 12 {
		lbl := " " + rightTitle + " "
		rlen := len([]rune(lbl))
		rx := x + w - 2 - rlen
		minX := x + 4 + len([]rune(title))
		if rx >= minX {
			g.Put(rx, y, lbl, rightCol, false)
		}
	}
}

// BoxFilled draws a rounded floating card with solid background fill (for popups/inspectors/modals).
func (g *Grid) BoxFilled(x, y, w, h int, title, rightTitle string, borderCol, titleCol, rightCol, bg RGB) {
	if w < 2 || h < 2 {
		return
	}
	g.FillRect(x, y, w, h, titleCol, bg)
	g.PutRuneBg(x, y, '╭', borderCol, bg, false)
	g.PutRuneBg(x+w-1, y, '╮', borderCol, bg, false)
	g.PutRuneBg(x, y+h-1, '╰', borderCol, bg, false)
	g.PutRuneBg(x+w-1, y+h-1, '╯', borderCol, bg, false)

	for col := x + 1; col < x+w-1; col++ {
		g.PutRuneBg(col, y, '─', borderCol, bg, false)
		g.PutRuneBg(col, y+h-1, '─', borderCol, bg, false)
	}
	for row := y + 1; row < y+h-1; row++ {
		g.PutRuneBg(x, row, '│', borderCol, bg, false)
		g.PutRuneBg(x+w-1, row, '│', borderCol, bg, false)
	}
	if title != "" && w > 6 {
		lbl := " " + title + " "
		g.PutTruncBg(x+2, y, w-4, lbl, titleCol, bg, true)
	}
	if rightTitle != "" && w > 12 {
		lbl := " " + rightTitle + " "
		rlen := len([]rune(lbl))
		rx := x + w - 2 - rlen
		minX := x + 4 + len([]rune(title))
		if rx >= minX {
			g.PutBg(rx, y, lbl, rightCol, bg, false)
		}
	}
}

// Render converts the grid to an ANSI-colored string (or plain text if mono is true).
func (g *Grid) Render(mono bool) string {
	var sb strings.Builder
	sb.Grow(g.W * g.H * 12)
	for row := 0; row < g.H; row++ {
		if row > 0 {
			sb.WriteByte('\n')
		}
		if mono {
			for col := 0; col < g.W; col++ {
				sb.WriteRune(g.cells[row*g.W+col].ch)
			}
			continue
		}
		var prevFg, prevBg RGB
		var prevHasBg, prevBold, styled bool
		for col := 0; col < g.W; col++ {
			c := g.cells[row*g.W+col]
			if !styled || c.fg != prevFg || c.bg != prevBg || c.hasBg != prevHasBg || c.bold != prevBold {
				sb.WriteString("\x1b[0")
				if c.bold {
					sb.WriteString(";1")
				}
				sb.WriteString(";38;2;")
				sb.WriteString(strconv.Itoa(int(c.fg.R)))
				sb.WriteByte(';')
				sb.WriteString(strconv.Itoa(int(c.fg.G)))
				sb.WriteByte(';')
				sb.WriteString(strconv.Itoa(int(c.fg.B)))
				if c.hasBg {
					sb.WriteString(";48;2;")
					sb.WriteString(strconv.Itoa(int(c.bg.R)))
					sb.WriteByte(';')
					sb.WriteString(strconv.Itoa(int(c.bg.G)))
					sb.WriteByte(';')
					sb.WriteString(strconv.Itoa(int(c.bg.B)))
				}
				sb.WriteByte('m')
				prevFg, prevBg, prevHasBg, prevBold, styled = c.fg, c.bg, c.hasBg, c.bold, true
			}
			sb.WriteRune(c.ch)
		}
		if styled {
			sb.WriteString("\x1b[0m")
		}
	}
	return sb.String()
}
