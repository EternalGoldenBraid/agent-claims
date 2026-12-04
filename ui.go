package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The ui is a file tree: the directories claims live in, each with its owner. Vim motions move through it,
// and claims are made, released and renamed on the node under the cursor.
type row struct {
	path  string
	depth int
}

type treeUI struct {
	root    string
	open    map[string]bool
	cursor  string
	top     int
	message string
	agents  bool
	graph   bool
	gx, gy  int
	fences  bool
	fenced  bool
	cols    int
	all     bool
}

func commonRoot(claims []Claim, all bool) string {
	home, _ := os.UserHomeDir()
	if !all {
		var inside []Claim
		for _, c := range claims {
			if covers(home, c.Path) {
				inside = append(inside, c)
			}
		}
		claims = inside
	}
	if len(claims) == 0 {
		return home
	}
	root := normalize(claims[0].Path)
	for _, c := range claims[1:] {
		for !covers(root, c.Path) && root != "/" {
			root = filepath.Dir(root)
		}
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		root = filepath.Dir(root)
	}
	return root
}

func subdirs(dir string, st State) []string {
	entries, _ := os.ReadDir(dir)
	var dirs []string
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		hidden := strings.HasPrefix(e.Name(), ".")
		claimed := false
		for _, c := range st.Claims {
			if covers(p, c.Path) {
				claimed = true
			}
		}
		if hidden && !claimed {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			dirs = append(dirs, p)
		}
	}
	sort.Strings(dirs)
	return dirs
}

func (u *treeUI) rows(st State) []row {
	var out []row
	var walk func(p string, depth int)
	walk = func(p string, depth int) {
		out = append(out, row{p, depth})
		if u.open[p] {
			for _, d := range subdirs(p, st) {
				if u.fenced && !inFence(st, d) {
					continue
				}
				walk(d, depth+1)
			}
		}
	}
	walk(u.root, 0)
	return out
}

// inFence is true for a folder inside a claim, or one that leads to a claim.
func inFence(st State, dir string) bool {
	for _, c := range st.Claims {
		if covers(c.Path, dir) || covers(dir, c.Path) {
			return true
		}
	}
	return false
}

// revealClaims opens every folder under dir that leads to a claim, and stops at the claimed folders themselves,
// so the contents of a claimed area (and unclaimed folders) stay closed. It returns how many claims it reached.
func (u *treeUI) revealClaims(st State, dir string) int {
	n := 0
	var walk func(p string)
	walk = func(p string) {
		u.open[p] = true
		for _, d := range subdirs(p, st) {
			switch {
			case ownerAt(st, d):
				n++
			case inFence(st, d):
				walk(d)
			}
		}
	}
	if ownerOf(st.Claims, dir) != nil {
		return 0
	}
	walk(dir)
	return n
}

// ownerAt is true when a claim sits exactly on dir.
func ownerAt(st State, dir string) bool {
	for _, c := range st.Claims {
		if normalize(c.Path) == dir {
			return true
		}
	}
	return false
}

func (u *treeUI) expandToClaims(st State) {
	for _, c := range st.Claims {
		for p := filepath.Dir(normalize(c.Path)); covers(u.root, p); p = filepath.Dir(p) {
			u.open[p] = true
			if p == "/" {
				break
			}
		}
	}
	u.open[u.root] = true
}

func (u *treeUI) render(st State, height int) string {
	rows := u.rows(st)
	at := 0
	for i, r := range rows {
		if r.path == u.cursor {
			at = i
		}
	}
	var key []string
	if u.fences {
		key = legend(st, u.all)
	}
	room := height - 7 - len(key)
	if len(key) > 0 {
		room--
	}
	if room < 3 {
		room = 3
	}
	if at < u.top {
		u.top = at
	}
	if at >= u.top+room {
		u.top = at - room + 1
	}
	var b strings.Builder
	view := "all folders"
	if u.fenced {
		view = "fenced areas only"
	}
	b.WriteString(fmt.Sprintf("\x1b[2J\x1b[H\x1b[1mClaims\x1b[0m  %s  \x1b[2m(%s, %d/%d)\x1b[0m\n", u.root, view, at+1, len(rows)))
	if u.graph {
		width := u.cols
		if width <= 0 {
			width = 100
		}
		b.WriteString("\n" + strings.Join(graphView(st, u.root, u.all, width-1, room+2, &u.gx, &u.gy), "\n") + "\n")
	} else if u.agents {
		b.WriteString("\nAgents\n" + agentTree(st, true) + "\n")
	} else {
		now := time.Now()
		for i := u.top; i < len(rows) && i < u.top+room; i++ {
			r := rows[i]
			mark := "▸"
			if u.open[r.path] {
				mark = "▾"
			}
			name := filepath.Base(r.path)
			if r.depth == 0 {
				name = r.path
			}
			var direct *Claim
			var shared []string
			for j := range st.Claims {
				if normalize(st.Claims[j].Path) == r.path {
					direct = &st.Claims[j]
					shared = append(shared, st.label(st.Claims[j].Owner))
				}
			}
			owner := ownerOf(st.Claims, r.path)
			tag := ""
			switch {
			case u.fences:
				for _, w := range writers(st, r.path, now) {
					tag += dot(w, true) + " "
				}
				if tag == "" {
					tag = "\x1b[2m·\x1b[0m"
				}
				if direct != nil {
					tag += " " + strings.Join(shared, " + ")
				}
			case direct != nil:
				leases := 0
				for _, l := range st.Leases {
					if covers(direct.Path, l.Path) && leaseLive(l, now) {
						leases++
					}
				}
				tag = " " + strings.Join(shared, " + ")
				if leases > 0 {
					tag += fmt.Sprintf("  (%d lease%s)", leases, map[bool]string{true: "s"}[leases > 1])
				}
				tag = dots(ownersOf(st.Claims, r.path)) + tag
			case owner != nil:
				tag = "\x1b[2m" + dots(ownersOf(st.Claims, r.path)) + "\x1b[0m"
			default:
				tag = "\x1b[2m·\x1b[0m"
			}
			line := fmt.Sprintf("%s%s %s %s", strings.Repeat("  ", r.depth), mark, name, tag)
			if r.path == u.cursor {
				line = "\x1b[7m" + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m\x1b[7m") + "\x1b[0m"
			}
			bar := "\x1b[2m│\x1b[0m"
			if len(rows) > room {
				lo := u.top * room / len(rows)
				hi := (u.top + room) * room / len(rows)
				if i-u.top >= lo && i-u.top <= hi {
					bar = "█"
				}
			} else {
				bar = ""
			}
			if bar != "" && u.cols > 0 {
				line += fmt.Sprintf("\x1b[%dG%s", u.cols, bar)
			}
			b.WriteString(line + "\n")
		}
	}
	if len(key) > 0 {
		b.WriteString("\nWho may write where (several dots = shared)\n" + strings.Join(key, "\n") + "\n")
	}
	for _, r := range st.Requests {
		b.WriteString(fmt.Sprintf("\n  request %d  %s: %s %s -> %s  (a approves, d denies the oldest)", r.ID, r.Agent, r.Op, r.Src, r.Dst))
	}
	b.WriteString("\n\n" + u.message + "\n")
	if u.graph {
		b.WriteString("\x1b[2mhl jk scroll  g top-left  T or Esc back to the tree  q quit\x1b[0m")
		return b.String()
	}
	b.WriteString("\x1b[2mjk hl gg G move   c claim  s share  x release  r rename  e rename all\nf fenced/all  L open claims  H close  v who writes  t agents  T graph  q quit\x1b[0m")
	return b.String()
}

func termSize() (int, int) {
	cmd := exec.Command("stty", "size")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	if err == nil {
		if f := strings.Fields(string(out)); len(f) == 2 {
			h, _ := strconv.Atoi(f[0])
			w, _ := strconv.Atoi(f[1])
			if h > 0 && w > 0 {
				return h, w
			}
		}
	}
	return 24, 80
}

func uiTree(all bool) {
	setRaw := func(on bool) {
		args := []string{"icanon", "echo"}
		if on {
			args = []string{"-icanon", "-echo"}
		}
		cmd := exec.Command("stty", args...)
		cmd.Stdin = os.Stdin
		cmd.Run()
	}
	setRaw(true)
	defer setRaw(false)
	fmt.Print("\x1b[?25l")
	defer fmt.Print("\x1b[?25h")

	keys := make(chan byte)
	// The reader polls instead of blocking, so it can be held off while an editor owns the terminal.
	var gate sync.Mutex
	go func() {
		b := make([]byte, 1)
		for {
			gate.Lock()
			var set syscall.FdSet
			set.Bits[0] = 1
			wait := syscall.Timeval{Usec: 100_000}
			ready, _ := syscall.Select(1, &set, nil, nil, &wait)
			got := false
			if ready > 0 {
				n, err := os.Stdin.Read(b)
				if err != nil && n == 0 {
					gate.Unlock()
					return
				}
				got = n > 0
			}
			gate.Unlock()
			if got {
				keys <- b[0]
			}
		}
	}()

	st, _ := load()
	u := &treeUI{root: commonRoot(st.Claims, all), open: map[string]bool{}, all: all}
	u.cursor = u.root
	u.expandToClaims(st)
	draw := func() {
		st, _ = load()
		h, w := termSize()
		u.cols = w
		fmt.Print(u.render(st, h))
	}
	// readLine is a one-line prompt shown in the message row.
	readLine := func(prompt string) (string, bool) {
		var text []byte
		for {
			u.message = prompt + string(text) + "▏"
			draw()
			k := <-keys
			switch {
			case k == '\r' || k == '\n':
				u.message = ""
				return strings.TrimSpace(string(text)), true
			case k == 27 || k == 3:
				u.message = ""
				return "", false
			case k == 127 || k == 8:
				if len(text) > 0 {
					text = text[:len(text)-1]
				}
			case k >= 32:
				text = append(text, k)
			}
		}
	}
	saveState := func(st State) {
		if err := save(st); err != nil {
			u.message = err.Error()
		}
	}
	// arrow keys arrive as ESC [ A..D; a lone ESC is ignored
	arrow := func() byte {
		select {
		case k := <-keys:
			if k == '[' {
				select {
				case k = <-keys:
					return map[byte]byte{'A': 'k', 'B': 'j', 'C': 'l', 'D': 'h'}[k]
				case <-time.After(50 * time.Millisecond):
				}
			}
		case <-time.After(50 * time.Millisecond):
		}
		return 0
	}

	draw()
	var last time.Time
	var pending byte
	tick := time.NewTicker(500 * time.Millisecond)
	for {
		select {
		case k := <-keys:
			if k == 27 {
				k = arrow()
			}
			rows := u.rows(st)
			at := 0
			for i, r := range rows {
				if r.path == u.cursor {
					at = i
				}
			}
			move := func(to int) {
				if to < 0 {
					to = 0
				}
				if to >= len(rows) {
					to = len(rows) - 1
				}
				u.cursor = rows[to].path
			}
			u.message = ""
			if pending == 'g' {
				pending = 0
				if k == 'g' {
					move(0)
				}
				draw()
				continue
			}
			if u.graph {
				switch k {
				case 'q', 3:
					return
				case 'T', 27:
					u.graph = false
				case 'h':
					u.gx -= 8
				case 'l':
					u.gx += 8
				case 'j':
					u.gy += 3
				case 'k':
					u.gy -= 3
				case 'g':
					u.gx, u.gy = 0, 0
				}
				draw()
				continue
			}
			switch k {
			case 'q', 3:
				return
			case 'T':
				u.graph, u.gx, u.gy = true, 0, 0
			case 'j':
				move(at + 1)
			case 'k':
				move(at - 1)
			case 4:
				move(at + 10)
			case 21:
				move(at - 10)
			case 'G':
				move(len(rows) - 1)
			case 'g':
				pending = 'g'
			case 'l', '\r':
				u.open[u.cursor] = true
			case 'h':
				if u.open[u.cursor] && u.cursor != u.root {
					u.open[u.cursor] = false
				} else if u.cursor != u.root {
					u.cursor = filepath.Dir(u.cursor)
				} else if u.root != "/" && (u.all || covers(home(), filepath.Dir(u.root))) {
					u.root = filepath.Dir(u.root)
					u.open[u.root] = true
					u.cursor = u.root
				}
			case 't':
				u.agents = !u.agents
			case 'f':
				u.fenced = !u.fenced
				u.message = map[bool]string{true: "showing only fenced areas", false: "showing all folders"}[u.fenced]
			case 'L':
				n := u.revealClaims(st, u.cursor)
				u.message = fmt.Sprintf("opened down to %d claim(s) under here", n)
			case 'H':
				for p := range u.open {
					if p != u.cursor && covers(u.cursor, p) {
						delete(u.open, p)
					}
				}
			case 'v':
				u.fences = !u.fences
			case 'c':
				owner, ok := readLine("claim " + u.cursor + " for: ")
				if ok && owner != "" {
					if strings.ContainsAny(owner, " \t") {
						u.message = "no spaces in a name"
						break
					}
					st, _ := load()
					done := false
					for i := range st.Claims {
						if normalize(st.Claims[i].Path) == u.cursor {
							st.Claims[i].Owner, done = owner, true
						}
					}
					if !done {
						st.Claims = append(st.Claims, Claim{u.cursor, owner})
					}
					saveState(st)
					u.message = owner + " claims " + u.cursor
				}
			case 's':
				st, _ := load()
				if !ownerAt(st, u.cursor) {
					u.message = "no claim on this exact folder to share"
					break
				}
				who, ok := readLine("share " + u.cursor + " with: ")
				if ok && who != "" {
					if err := shareClaim(&st, u.cursor, who); err != nil {
						u.message = err.Error()
					} else {
						saveState(st)
						u.message = "shared with " + who
					}
				}
			case 'x':
				st, _ := load()
				var kept []Claim
				for _, c := range st.Claims {
					if normalize(c.Path) != u.cursor {
						kept = append(kept, c)
					}
				}
				if len(kept) != len(st.Claims) {
					st.Claims = kept
					saveState(st)
					u.message = "released " + u.cursor
				}
			case 'r':
				st, _ := load()
				c := ownerOf(st.Claims, u.cursor)
				if c == nil {
					u.message = "no owner here to rename"
					break
				}
				old := c.Owner
				now, ok := readLine("rename " + old + " to: ")
				if ok && now != "" {
					if err := renameAll(&st, map[string]string{old: now}); err != nil {
						u.message = err.Error()
					} else {
						saveState(st)
						u.message = old + " is now " + now
					}
				}
			case 'e':
				gate.Lock()
				setRaw(false)
				fmt.Print("\x1b[?25h")
				st, err := load()
				if err == nil {
					_, err = editNames(&st)
				}
				if err != nil {
					fmt.Fprintf(os.Stderr, "\nclaims: %v (press Enter)\n", err)
					bufio.NewReader(os.Stdin).ReadString('\n')
				}
				setRaw(true)
				fmt.Print("\x1b[?25l")
				gate.Unlock()
			case 'a', 'd':
				if st, err := load(); err == nil && len(st.Requests) > 0 {
					if err := settleRequest(&st, "", true, st.Requests[0].ID, k == 'a'); err == nil {
						saveState(st)
					}
				}
			}
			draw()
		case <-tick.C:
			if fi, err := os.Stat(statePath()); err == nil && fi.ModTime() != last {
				last = fi.ModTime()
				draw()
			}
		}
	}
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// writers are the agents whose fence reaches a path: the owner of the covering claim, each ancestor of that owner, and live lease holders.
func writers(st State, path string, now time.Time) []string {
	owners := ownersOf(st.Claims, path)
	var out []string
	add := func(id string) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, o := range owners {
		add(o)
		for p, n := st.Agents[o], 0; p != "" && n < 64; p, n = st.Agents[p], n+1 {
			add(p)
		}
		for _, l := range st.Leases {
			if l.Owner == o && covers(l.Path, path) && leaseLive(l, now) {
				add(l.Agent)
			}
		}
	}
	return out
}

// legend lists every agent with its colour, the claims it owns and the areas it may reach through descendants.
func legend(st State, all bool) []string {
	count := map[string]int{}
	for _, c := range st.Claims {
		if all || covers(home(), c.Path) {
			count[c.Owner]++
		}
	}
	names := map[string]bool{}
	for id := range st.Agents {
		names[id] = true
	}
	for id := range count {
		names[id] = true
	}
	for id := range st.Sessions {
		names[id] = true
	}
	var lines []string
	for _, id := range sortedKeys(names) {
		parent := ""
		if p := st.Agents[id]; p != "" {
			parent = "  under " + p
		}
		lines = append(lines, fmt.Sprintf("%s %s  %d claim(s)%s", dot(id, true), st.label(id), count[id], parent))
	}
	return lines
}

// dots draws one coloured block per owner: a shared fence shows the union of its owners' colours.
func dots(owners []string) string {
	var s []string
	for _, o := range owners {
		s = append(s, dot(o, true))
	}
	return strings.Join(s, "")
}
