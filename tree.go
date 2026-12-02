package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func dot(owner string, useColor bool) string {
	if !useColor {
		return "■"
	}
	h := color(owner)
	r, _ := strconv.ParseUint(h[1:3], 16, 8)
	g, _ := strconv.ParseUint(h[3:5], 16, 8)
	b, _ := strconv.ParseUint(h[5:7], 16, 8)
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm■\x1b[0m", r, g, b)
}

// Directories only, to depth; each node shows its effective owner and colour.
func tree(claims []Claim, root string, depth int, useColor bool) string {
	var lines []string
	label := func(p string) string {
		if c := ownerOf(claims, p); c != nil {
			return fmt.Sprintf("%s %s  %s", dot(c.Owner, useColor), filepath.Base(p), c.Owner)
		}
		return "· " + filepath.Base(p)
	}
	var walk func(dir string, level int, prefix string)
	walk = func(dir string, level int, prefix string) {
		entries, _ := os.ReadDir(dir)
		var dirs []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				dirs = append(dirs, p)
			}
		}
		sort.Strings(dirs)
		for i, p := range dirs {
			last := i == len(dirs)-1
			branch, next := "├─ ", "│  "
			if last {
				branch, next = "└─ ", "   "
			}
			lines = append(lines, prefix+branch+label(p))
			if level < depth {
				walk(p, level+1, prefix+next)
			}
		}
	}
	r := normalize(root)
	if c := ownerOf(claims, r); c != nil {
		lines = append(lines, fmt.Sprintf("%s %s  %s", dot(c.Owner, useColor), r, c.Owner))
	} else {
		lines = append(lines, "· "+r)
	}
	walk(r, 1, "")
	return strings.Join(lines, "\n")
}

// Collapsed view: only claim roots, nested by containment, with live leases.
func roots(st State, useColor bool, now time.Time) string {
	// claims on the same folder are one shared fence: one line, owners joined with " + "
	var sorted []Claim
	for _, c := range st.Claims {
		merged := false
		for i := range sorted {
			if normalize(sorted[i].Path) == normalize(c.Path) {
				sorted[i].Owner += " + " + c.Owner
				merged = true
			}
		}
		if !merged {
			sorted = append(sorted, c)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return len(normalize(sorted[i].Path)) < len(normalize(sorted[j].Path))
	})
	parent := func(i int) int {
		for j := i - 1; j >= 0; j-- {
			if covers(sorted[j].Path, sorted[i].Path) {
				return j
			}
		}
		return -1
	}
	kids := map[int][]int{}
	var top []int
	for i := range sorted {
		if p := parent(i); p >= 0 {
			kids[p] = append(kids[p], i)
		} else {
			top = append(top, i)
		}
	}
	var lines []string
	var line func(i int, prefix string, last, isTop bool)
	line = func(i int, prefix string, last, isTop bool) {
		c := sorted[i]
		n := 0
		for _, l := range st.Leases {
			if covers(c.Path, l.Path) && leaseLive(l, now) {
				n++
			}
		}
		lease := ""
		if n > 0 {
			s := ""
			if n > 1 {
				s = "s"
			}
			lease = fmt.Sprintf("  (%d lease%s)", n, s)
		}
		head, next := "", ""
		if !isTop {
			branch, cont := "├─ ", "│  "
			if last {
				branch, cont = "└─ ", "   "
			}
			head, next = prefix+branch, prefix+cont
		}
		lines = append(lines, fmt.Sprintf("%s%s %s  %s%s", head, dot(strings.Split(c.Owner, " + ")[0], useColor), c.Path, st.label(c.Owner), lease))
		for k, child := range kids[i] {
			line(child, next, k == len(kids[i])-1, false)
		}
	}
	for _, i := range top {
		line(i, "", true, true)
	}
	if len(lines) == 0 {
		return "no claims"
	}
	return strings.Join(lines, "\n")
}

// Agents nested by parent, each with the claim roots it owns. Claim owners not
// registered as agents appear at the top.
func agentTree(st State, useColor bool) string {
	kids := map[string][]string{}
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			kids[st.Agents[id]] = append(kids[st.Agents[id]], id)
		}
	}
	for id := range st.Agents {
		add(id)
	}
	for _, c := range st.Claims {
		add(c.Owner)
	}
	for id := range st.Sessions {
		add(id)
	}
	for _, l := range kids {
		sort.Strings(l)
	}
	var lines []string
	var walk func(id, prefix string, last, top bool, depth int)
	walk = func(id, prefix string, last, top bool, depth int) {
		var paths []string
		for _, c := range st.Claims {
			if c.Owner == id {
				paths = append(paths, c.Path)
			}
		}
		head, next := "", ""
		if !top {
			branch, cont := "├─ ", "│  "
			if last {
				branch, cont = "└─ ", "   "
			}
			head, next = prefix+branch, prefix+cont
		}
		shown := strings.Join(paths, ", ")
		if len(paths) == 0 && len(kids[id]) == 0 {
			shown = "no claims: can write nothing but Copilot's own paths"
		}
		lines = append(lines, strings.TrimRight(fmt.Sprintf("%s%s %s  %s", head, dot(id, useColor), st.label(id), shown), " "))
		if depth > 20 {
			return
		}
		for i, k := range kids[id] {
			walk(k, next, i == len(kids[id])-1, false, depth+1)
		}
	}
	for i, id := range kids[""] {
		walk(id, "", i == len(kids[""])-1, true, 0)
	}
	if len(lines) == 0 {
		return "no agents"
	}
	return strings.Join(lines, "\n")
}
