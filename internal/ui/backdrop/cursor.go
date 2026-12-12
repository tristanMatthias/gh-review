package backdrop

import (
	"github.com/charmbracelet/x/ansi"
)

// cursor follows the app's cursor through what it writes, to see which rows
// it writes on or erases. Those are the rows where the scene may be gone.
//
// The app can't say which: Bubble Tea's renderer writes rows it hasn't
// changed, too. A row with a wide character in it, an emoji say, is erased
// from its first column and written afresh with every frame.
type cursor struct {
	w, h, x, y     int
	savedX, savedY int
	noWrap         bool // what's printed at the right edge stays on the row
	read           *ansi.Parser

	rows []bool // written on, since last asked
	all  bool   // or any of the screen may have been: it scrolled, or was cleared
}

func newCursor() *cursor {
	c := &cursor{}
	c.read = ansi.NewParser()
	c.read.SetHandler(ansi.Handler{Print: c.print, Execute: c.execute, HandleCsi: c.csi, HandleEsc: c.esc})
	return c
}

// size is the screen's.
func (c *cursor) size(w, h int) {
	if c.w != w || c.h != h {
		c.w, c.h, c.rows, c.all = w, h, make([]bool, h), true
		c.x, c.y = c.clampX(c.x), c.clampY(c.y)
	}
}

// written is the rows written on since it was last asked, or all of them.
func (c *cursor) written(row func(y int), all func()) {
	if c.all {
		all()
	} else {
		for y, on := range c.rows {
			if on {
				row(y)
			}
		}
	}
	c.all = false
	clear(c.rows)
}

func (c *cursor) print(r rune) {
	n := ansi.StringWidth(string(r))
	if n > 0 && c.x+n > c.w {
		if c.noWrap {
			c.x = max(c.w-n, 0)
		} else {
			c.x = 0
			c.down(1)
		}
	}
	c.mark()
	c.x += n
}

func (c *cursor) execute(b byte) {
	switch b {
	case ansi.CR:
		c.x = 0
	case ansi.LF, ansi.VT, ansi.FF, ansi.IND:
		c.down(1)
	case ansi.NEL:
		c.x = 0
		c.down(1)
	case ansi.BS:
		c.x = max(c.x-1, 0)
	case ansi.HT:
		c.x = c.clampX((c.x/8 + 1) * 8)
	case ansi.RI:
		c.up()
	}
}

func (c *cursor) esc(cmd ansi.Cmd) {
	if cmd.Intermediate() != 0 {
		if cmd.Intermediate() == '#' && cmd.Final() == '8' { // the screen filled with Es
			c.all = true
		}
		return
	}
	switch cmd.Final() {
	case '7':
		c.savedX, c.savedY = c.x, c.y
	case '8':
		c.x, c.y = c.savedX, c.savedY
	case 'D':
		c.execute(ansi.IND)
	case 'E':
		c.execute(ansi.NEL)
	case 'M':
		c.execute(ansi.RI)
	case 'c': // reset
		c.all, c.noWrap = true, false
	}
}

func (c *cursor) csi(cmd ansi.Cmd, params ansi.Params) {
	n := func(i int) int { v, _, _ := params.Param(i, 1); return max(v, 1) }
	if cmd.Intermediate() != 0 {
		return // something else, like the cursor's shape
	}
	switch cmd.Prefix() {
	case 0:
	case '?':
		switch cmd.Final() {
		case 'h', 'l':
			params.ForEach(0, func(_, mode int, _ bool) {
				if mode == 7 {
					c.noWrap = cmd.Final() == 'l'
				}
			})
		case 'J':
			c.all = true
		case 'K':
			c.mark()
		}
		return
	default:
		return
	}
	switch cmd.Final() {
	case 'A':
		c.y = c.clampY(c.y - n(0))
	case 'B', 'e':
		c.y = c.clampY(c.y + n(0))
	case 'C', 'a':
		c.x = c.clampX(c.x + n(0))
	case 'D':
		c.x = c.clampX(c.x - n(0))
	case 'E':
		c.x, c.y = 0, c.clampY(c.y+n(0))
	case 'F':
		c.x, c.y = 0, c.clampY(c.y-n(0))
	case 'G', '`':
		c.x = c.clampX(n(0) - 1)
	case 'd':
		c.y = c.clampY(n(0) - 1)
	case 'H', 'f':
		c.x, c.y = c.clampX(n(1)-1), c.clampY(n(0)-1)
	case 'I':
		c.x = c.clampX((c.x/8 + n(0)) * 8)
	case 'Z':
		c.x = c.clampX(((c.x+7)/8 - n(0)) * 8)
	case 's':
		if len(params) == 0 {
			c.savedX, c.savedY = c.x, c.y
		}
	case 'u':
		c.x, c.y = c.savedX, c.savedY
	case 'K', 'X', '@', 'P': // erased, or moved along the row
		c.mark()
	case 'b': // the last character, again
		c.mark()
		if !c.noWrap && c.x+n(0) > c.w {
			c.all = true
		}
	case 'J', 'L', 'M', 'S', 'T', 'r': // erased, or rows inserted, deleted or scrolled
		c.all = true
	}
}

func (c *cursor) down(n int) {
	if c.y+n >= c.h {
		c.all = true // the screen scrolls
	}
	c.y = c.clampY(c.y + n)
}

func (c *cursor) up() {
	if c.y == 0 {
		c.all = true // the screen scrolls
	}
	c.y = c.clampY(c.y - 1)
}

func (c *cursor) mark() {
	if c.y >= 0 && c.y < len(c.rows) {
		c.rows[c.y] = true
	}
}

func (c *cursor) clampX(x int) int { return max(min(x, c.w-1), 0) }
func (c *cursor) clampY(y int) int { return max(min(y, c.h-1), 0) }
