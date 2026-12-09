package ui

// Scroll is a cursor over n items inside a window of h rows. Every list in the
// app (inbox, file tree, diff, timeline) shares this one behaviour.
type Scroll struct{ Cursor, Offset int }

func (s *Scroll) Move(delta, n, h int) { s.Set(s.Cursor+delta, n, h) }

func (s *Scroll) Set(i, n, h int) {
	s.Cursor = max(0, min(i, n-1))
	s.Follow(n, h)
}

// Follow keeps the cursor inside the window, with a little context margin.
func (s *Scroll) Follow(n, h int) {
	margin := min(3, h/4)
	if s.Cursor < s.Offset+margin {
		s.Offset = s.Cursor - margin
	}
	if s.Cursor >= s.Offset+h-margin {
		s.Offset = s.Cursor - h + margin + 1
	}
	s.Clamp(n, h)
}

// Wheel scrolls the window without moving the cursor (unless it falls off).
func (s *Scroll) Wheel(delta, n, h int) {
	s.Offset += delta
	s.Clamp(n, h)
}

func (s *Scroll) Clamp(n, h int) {
	s.Offset = max(0, min(s.Offset, n-h))
}

// Window returns the visible [from, to) range.
func (s Scroll) Window(n, h int) (int, int) { return s.Offset, min(n, s.Offset+h) }
