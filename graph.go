package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The graph view draws the claims as a top-down tree: one box per claimed folder (plus the root), joined to its
// nearest claimed ancestor, with the border and name in the owner's colour.
type gnode struct {
	path   string
	label  string
	owners []string
	kids   []*gnode
	depth  int
	width  int // columns the subtree needs
	cx     int // box centre column
}

type cell struct {
	r   rune
	sty string
}

const (
	graphGap    = 2
	graphRowH   = 6
	graphBoxH   = 4
	graphEdge   = "\x1b[38;5;240m"
	graphDim    = "\x1b[2m"
	graphMaxTxt = 34
)

func rgb(owner string) string {
	h := color(owner)
	r, _ := strconv.ParseUint(h[1:3], 16, 8)
	g, _ := strconv.ParseUint(h[3:5], 16, 8)
	b, _ := strconv.ParseUint(h[5:7], 16, 8)
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// claimGraph links every claimed folder under root to its nearest claimed ancestor; the root is always a node.
func claimGraph(st State, root string, all bool) *gnode {
	root = normalize(root)
	top := &gnode{path: root, label: root}
	nodes := map[string]*gnode{root: top}
	var paths []string
	for _, c := range st.Claims {
		p := normalize(c.Path)
		if !covers(root, p) || (!all && !covers(home(), p)) {
			continue
		}
		if n, ok := nodes[p]; ok {
			n.owners = append(n.owners, c.Owner)
			continue
		}
		nodes[p] = &gnode{path: p, owners: []string{c.Owner}}
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool { return len(paths[i]) < len(paths[j]) })
	for _, p := range paths {
		parent := top
		for q := filepath.Dir(p); covers(root, q); q = filepath.Dir(q) {
			if n, ok := nodes[q]; ok {
				parent = n
				break
			}
			if q == filepath.Dir(q) {
				break
			}
		}
		nodes[p].label, _ = filepath.Rel(parent.path, p)
		parent.kids = append(parent.kids, nodes[p])
	}
	var order func(n *gnode)
	order = func(n *gnode) {
		sort.Slice(n.kids, func(i, j int) bool { return n.kids[i].path < n.kids[j].path })
		for _, k := range n.kids {
			order(k)
		}
	}
	order(top)
	return top
}

func (n *gnode) texts(st State) (string, string) {
	owner := "unclaimed"
	if len(n.owners) > 0 {
		owner = strings.Repeat("x", n.ownerLen())
	}
	return clip(n.label, graphMaxTxt), owner
}

func (n *gnode) ownerLen() int {
	l := 0
	for i, o := range n.owners {
		if i > 0 {
			l += 3
		}
		l += utf8.RuneCountInString(clip(o, graphMaxTxt))
	}
	return l
}

func (n *gnode) boxWidth(st State) int {
	a, b := n.texts(st)
	w := utf8.RuneCountInString(a)
	if x := utf8.RuneCountInString(b) + 2; x > w {
		w = x
	}
	return w + 4
}

func (n *gnode) measure(st State, depth int) {
	n.depth = depth
	total := 0
	for i, k := range n.kids {
		k.measure(st, depth+1)
		if i > 0 {
			total += graphGap
		}
		total += k.width
	}
	n.width = max(n.boxWidth(st), total)
}

func (n *gnode) place(st State, left int) {
	total := 0
	for i, k := range n.kids {
		if i > 0 {
			total += graphGap
		}
		total += k.width
	}
	at := left + (n.width-total)/2
	for _, k := range n.kids {
		k.place(st, at)
		at += k.width + graphGap
	}
	if len(n.kids) == 0 {
		n.cx = left + n.width/2
	} else {
		n.cx = (n.kids[0].cx + n.kids[len(n.kids)-1].cx) / 2
	}
}

type canvas [][]cell

func (c canvas) put(x, y int, r rune, sty string) {
	if y >= 0 && y < len(c) && x >= 0 && x < len(c[y]) {
		c[y][x] = cell{r, sty}
	}
}

func (c canvas) text(x, y int, s, sty string) {
	for _, r := range s {
		c.put(x, y, r, sty)
		x++
	}
}

// segStyle colours column x of a w-wide box: a shared claim splits the box into one band per owner.
func (n *gnode) segStyle(x, w int) string {
	if len(n.owners) == 0 {
		return graphDim
	}
	return rgb(n.owners[min(len(n.owners)-1, x*len(n.owners)/w)])
}

func (n *gnode) draw(c canvas, st State) {
	a, b := n.texts(st)
	w := n.boxWidth(st)
	x0, y0 := n.cx-w/2, n.depth*graphRowH
	sty := n.segStyle(w/2, w)
	for x := 0; x < w; x++ {
		s := n.segStyle(x, w)
		top, bottom := '─', '─'
		switch x {
		case 0:
			top, bottom = '╭', '╰'
		case w - 1:
			top, bottom = '╮', '╯'
		}
		c.put(x0+x, y0, top, s)
		c.put(x0+x, y0+3, bottom, s)
	}
	for _, y := range []int{1, 2} {
		c.put(x0, y0+y, '│', n.segStyle(0, w))
		c.put(x0+w-1, y0+y, '│', n.segStyle(w-1, w))
	}
	c.text(x0+(w-utf8.RuneCountInString(a))/2, y0+1, a, "\x1b[1m"+sty)
	// each owner's name in its own colour
	at := x0 + (w-n.ownerLen())/2
	for i, o := range n.owners {
		if i > 0 {
			c.text(at, y0+2, " + ", graphDim)
			at += 3
		}
		name := clip(o, graphMaxTxt)
		c.text(at, y0+2, name, rgb(o))
		at += utf8.RuneCountInString(name)
	}
	if len(n.owners) == 0 {
		c.text(x0+(w-utf8.RuneCountInString(b))/2, y0+2, b, graphDim)
	}
	if n.depth > 0 {
		c.put(n.cx, y0, '┴', n.segStyle(n.cx-x0, w))
	}
	if len(n.kids) == 0 {
		return
	}
	c.put(n.cx, y0+3, '┬', n.segStyle(n.cx-x0, w))
	first, last := n.kids[0].cx, n.kids[len(n.kids)-1].cx
	if first == last && first == n.cx {
		c.put(n.cx, y0+4, '│', graphEdge)
	} else {
		for x := first; x <= last; x++ {
			c.put(x, y0+4, '─', graphEdge)
		}
		for _, k := range n.kids {
			r := '┬'
			switch {
			case k.cx == first:
				r = '┌'
			case k.cx == last:
				r = '┐'
			}
			if k.cx == n.cx {
				r = '┼'
				if k.cx == first {
					r = '├'
				} else if k.cx == last {
					r = '┤'
				}
			}
			c.put(k.cx, y0+4, r, graphEdge)
		}
		if n.cx != first && n.cx != last {
			mark := '┴'
			for _, k := range n.kids {
				if k.cx == n.cx {
					mark = '┼'
				}
			}
			c.put(n.cx, y0+4, mark, graphEdge)
		}
	}
	for _, k := range n.kids {
		c.put(k.cx, y0+5, '│', graphEdge)
		k.draw(c, st)
	}
}

func (n *gnode) height() int {
	h := n.depth
	for _, k := range n.kids {
		h = max(h, k.height())
	}
	return h
}

// graphView renders the claim tree and returns the view's lines, clamping the scroll offsets to what exists.
func graphView(st State, root string, all bool, cols, rows int, ox, oy *int) []string {
	top := claimGraph(st, root, all)
	top.measure(st, 0)
	top.place(st, 0)
	h := (top.height()+1)*graphRowH - (graphRowH - graphBoxH)
	c := make(canvas, h)
	for y := range c {
		c[y] = make([]cell, top.width)
	}
	top.draw(c, st)
	*ox = max(0, min(*ox, top.width-cols))
	*oy = max(0, min(*oy, h-rows))
	var out []string
	for y := *oy; y < h && y < *oy+rows; y++ {
		var b strings.Builder
		cur := ""
		for x := *ox; x < top.width && x < *ox+cols; x++ {
			cl := c[y][x]
			if cl.r == 0 {
				cl = cell{' ', ""}
			}
			if cl.sty != cur {
				b.WriteString("\x1b[0m" + cl.sty)
				cur = cl.sty
			}
			b.WriteRune(cl.r)
		}
		out = append(out, strings.TrimRight(b.String(), " ")+"\x1b[0m")
	}
	return out
}
