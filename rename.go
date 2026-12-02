package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// renameAll applies several renames at once (old -> new), so swaps and chains work.
// It changes nothing unless every rename is valid.
func renameAll(st *State, pairs map[string]string) error {
	known := map[string]bool{}
	for id, parent := range st.Agents {
		known[id], known[parent] = true, true
	}
	for id := range st.Sessions {
		known[id] = true
	}
	for _, c := range st.Claims {
		known[c.Owner] = true
	}
	delete(known, "")
	final := map[string]string{}
	for old, now := range pairs {
		if old == now {
			continue
		}
		if !known[old] {
			return fmt.Errorf("no agent named %s", old)
		}
		if now == "" || strings.ContainsAny(now, " \t\n") {
			return fmt.Errorf("%q is not a usable name (no spaces, not empty)", now)
		}
		final[old] = now
	}
	taken := map[string]string{}
	for id := range known {
		to := id
		if n, ok := final[id]; ok {
			to = n
		}
		if other, dup := taken[to]; dup {
			return fmt.Errorf("%s and %s would both be named %s", other, id, to)
		}
		taken[to] = id
	}
	re := func(s string) string {
		if n, ok := final[s]; ok {
			return n
		}
		return s
	}
	for i := range st.Claims {
		st.Claims[i].Owner = re(st.Claims[i].Owner)
	}
	for i := range st.Leases {
		st.Leases[i].Owner, st.Leases[i].Agent = re(st.Leases[i].Owner), re(st.Leases[i].Agent)
	}
	for i := range st.Requests {
		st.Requests[i].Agent = re(st.Requests[i].Agent)
	}
	agents := map[string]string{}
	for id, parent := range st.Agents {
		agents[re(id)] = re(parent)
	}
	st.Agents = agents
	if st.Sessions != nil {
		sessions := map[string]string{}
		for id, s := range st.Sessions {
			sessions[re(id)] = s
		}
		st.Sessions = sessions
	}
	return nil
}

// editNames opens every agent name in $VISUAL/$EDITOR as "old<TAB>new" lines; the second column is edited
// (vim: :%s, visual block, macros), and every changed line is renamed in one go. Lines may be deleted.
func editNames(st *State) (int, error) {
	names := map[string]bool{}
	for id := range st.Agents {
		names[id] = true
	}
	for id := range st.Sessions {
		names[id] = true
	}
	for _, c := range st.Claims {
		names[c.Owner] = true
	}
	if len(names) == 0 {
		return 0, fmt.Errorf("no agents recorded yet")
	}
	file, err := os.CreateTemp("", "claims-names-*.txt")
	if err != nil {
		return 0, err
	}
	defer os.Remove(file.Name())
	fmt.Fprintln(file, "# Edit the second column to rename; save and quit to apply, quit without saving to cancel.")
	for _, id := range sortedKeys(names) {
		fmt.Fprintf(file, "%s\t%s\n", id, id)
	}
	file.Close()
	before, _ := os.Stat(file.Name())
	editor := firstOf(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vim")
	run := exec.Command("sh", "-c", editor+` "$1"`, "sh", file.Name())
	run.Stdin, run.Stdout, run.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := run.Run(); err != nil {
		return 0, err
	}
	if after, _ := os.Stat(file.Name()); after.ModTime().Equal(before.ModTime()) {
		return 0, nil
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		return 0, err
	}
	pairs := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		cols := strings.Split(line, "\t")
		if strings.HasPrefix(line, "#") || len(cols) < 2 {
			continue
		}
		if cols[0] != strings.TrimSpace(cols[1]) {
			pairs[cols[0]] = strings.TrimSpace(cols[1])
		}
	}
	if err := renameAll(st, pairs); err != nil {
		return 0, err
	}
	return len(pairs), save(*st)
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
