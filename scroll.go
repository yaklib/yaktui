package yaktui

import "strconv"

// scroller finds rows that moved up or down since the last frame, so that the
// terminal can be told to move them instead of getting them again.
type scroller struct {
	back, front []uint64 // hash by row
	cost        []int    // by row, about how many bytes its changes take
	votes       []int    // by distance + h
	blank       []cell
}

const (
	moveCost  = 6  // to get to the next change in a row
	scrollMin = 48 // a scroll has to save its own cost, and then some
)

func (d *scroller) resize(w, h int) {
	d.back, d.front = make([]uint64, h), make([]uint64, h)
	d.cost = make([]int, h)
	d.blank = make([]cell, w)
	fill(d.blank, blank)
	d.votes = make([]int, 2*h+1)
}

// appendScroll scrolls the terminal if that saves output. At most one block of
// rows is moved per frame.
func (s *Screen) appendScroll(dst []byte) []byte {
	d := &s.scroller
	total, lo, hi := 0, s.w, 0
	for y := range s.dirty {
		d.cost[y] = 0
		sp := &s.dirty[y]
		if sp.lo >= sp.hi {
			continue
		}
		back, front := s.row(s.back, y), s.row(s.front, y)
		for sp.lo < sp.hi && back[sp.lo] == front[sp.lo] {
			sp.lo++
		}
		for sp.lo < sp.hi && back[sp.hi-1] == front[sp.hi-1] {
			sp.hi--
		}
		if sp.lo < sp.hi {
			d.cost[y] = cost(back[sp.lo:sp.hi], front[sp.lo:sp.hi])
			total += d.cost[y]
			lo, hi = min(lo, sp.lo), max(hi, sp.hi)
		}
	}
	if total < scrollMin {
		return dst
	}

	// Rows that moved are equal in the columns that changed, too. Often that
	// is just a few of them.
	none := hash(d.blank[lo:hi])
	for y := range s.h {
		d.back[y], d.front[y] = hash(s.row(s.back, y)[lo:hi]), hash(s.row(s.front, y)[lo:hi])
	}
	clear(d.votes)
	for y, b := range d.back {
		if b == none || d.cost[y] == 0 {
			continue
		}
		for from, f := range d.front {
			if b == f {
				d.votes[from-y+s.h]++
			}
		}
	}
	n, most := 0, 0
	for i, v := range d.votes {
		if v > most {
			n, most = i-s.h, v
		}
	}
	if n == 0 {
		return dst
	}

	// Moving row y+n to y saves this much. Find the block of rows that saves
	// most.
	first, last, best := 0, 0, 0
	start, sum := 0, 0
	for y := max(0, -n); y < min(s.h, s.h-n); y++ {
		if sum <= 0 {
			start, sum = y, 0
		}
		sum += d.cost[y] - cost(s.row(s.back, y), s.row(s.front, y+n))
		if sum > best {
			first, last, best = start, y+1, sum
		}
	}
	if best < scrollMin {
		return dst
	}
	// The rows that come free are blank and have to be sent in full.
	top, bottom, free := first, last+n, last
	if n < 0 {
		top, bottom, free = first+n, last, first+n
	}
	for y := free; y < free+max(n, -n); y++ {
		best -= cost(s.row(s.back, y), d.blank) - d.cost[y]
	}
	if best < scrollMin {
		return dst
	}

	if !s.styles[s.pen].blank {
		dst = s.appendPen(dst, 0) // freed rows take the current background
	}
	full := top == 0 && bottom == s.h
	if !full {
		dst = append(dst, "\x1b["...)
		dst = strconv.AppendInt(dst, int64(top+1), 10)
		dst = append(dst, ';')
		dst = strconv.AppendInt(dst, int64(bottom), 10)
		dst = append(dst, 'r')
	}
	if n > 0 {
		dst = appendCSI(dst, n, 'S')
	} else {
		dst = appendCSI(dst, -n, 'T')
	}
	if !full {
		dst = append(dst, "\x1b[r"...) // also homes the cursor
		s.x, s.y = 0, 0
	}

	block := s.front[top*s.w : bottom*s.w]
	if k := n * s.w; n > 0 {
		copy(block, block[k:])
		fill(block[len(block)-k:], blank)
	} else {
		copy(block[-k:], block)
		fill(block[:-k], blank)
	}
	for y := top; y < bottom; y++ {
		s.dirty[y] = span{0, s.w}
	}
	return dst
}

func (s *Screen) row(cells []cell, y int) []cell { return cells[y*s.w : (y+1)*s.w] }

// cost estimates how many bytes it takes to turn b into a.
func cost(a, b []cell) (n int) {
	b = b[:len(a)]
	same := true
	for i, c := range a {
		if c == b[i] {
			same = true
			continue
		}
		if same {
			n += moveCost
			same = false
		}
		n++
	}
	return n
}

// Equal hashes only make a scroll worth a look, so collisions do no harm.
func hash(cells []cell) (h uint64) {
	for _, c := range cells {
		h = (h ^ (uint64(c.style)<<32 | uint64(c.glyph))) * 0x9E3779B97F4A7C15
		h ^= h >> 32
	}
	return h
}
