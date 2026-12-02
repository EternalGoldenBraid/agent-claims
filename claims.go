package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// A claim binds a path prefix to an owner id ("slug@machine"). The longest
// matching prefix decides, so a claim can sit on any node of the filesystem
// tree, inside or outside a repository. The path need not exist yet.
type Claim struct {
	Path  string `json:"path"`
	Owner string `json:"owner"`
}

type Lease struct {
	Owner string `json:"owner"`
	Agent string `json:"agent"`
	Path  string `json:"path"`
	Until string `json:"until"`
}

// Agents maps an agent id to its parent id. The human is the root and has no
// entry; a root agent is stored with an empty parent.
type State struct {
	Claims []Claim           `json:"claims"`
	Leases []Lease           `json:"leases"`
	Agents map[string]string `json:"agents"`
	// Sessions maps an agent id to its Copilot session id, for display and resume.
	Sessions map[string]string `json:"sessions,omitempty"`
	// Requests are file operations an agent asked for outside its fence; only a human runs them.
	Requests []Request `json:"requests,omitempty"`
}

// label is the agent id with the short session id, when known.
func (st State) label(owner string) string {
	if s := st.Sessions[owner]; len(s) >= 8 {
		return owner + " (" + s[:8] + ")"
	}
	return owner
}

func normalize(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return abs
}

func covers(prefix, path string) bool {
	a, b := normalize(prefix), normalize(path)
	return b == a || strings.HasPrefix(b, strings.TrimRight(a, "/")+"/")
}

func ownerOf(claims []Claim, path string) *Claim {
	var best *Claim
	for i := range claims {
		c := &claims[i]
		if covers(c.Path, path) && (best == nil || len(normalize(c.Path)) > len(normalize(best.Path))) {
			best = c
		}
	}
	return best
}

func color(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	// hue from the name, fixed saturation and lightness: every agent gets a distinct, readable colour
	h := float64(int(sum[0])<<8|int(sum[1])) / 65536
	f := func(n float64) float64 {
		k := math.Mod(n+h*12, 12)
		return 0.65 - 0.35*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return fmt.Sprintf("#%02x%02x%02x", int(f(0)*255), int(f(8)*255), int(f(4)*255))
}

func isAncestor(agents map[string]string, ancestor, id string) bool {
	p, ok := agents[id]
	for n := 0; ok && p != "" && n < 64; n++ {
		if p == ancestor {
			return true
		}
		p, ok = agents[p]
	}
	return false
}

type Decision struct {
	Allowed bool
	Owner   string
	Reason  string
}

func leaseLive(l Lease, now time.Time) bool {
	if l.Until == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, l.Until)
	return err == nil && t.After(now)
}

// An agent may edit a path it owns, or one owned by a descendant. Siblings and
// cousins may not; a lease is the only way in for them.
func check(st State, agent, path string, now time.Time) Decision {
	owners := ownersOf(st.Claims, path)
	if len(owners) == 0 {
		return Decision{true, "", "unclaimed"}
	}
	for _, o := range owners {
		if o == agent {
			return Decision{true, o, "owner"}
		}
	}
	for _, o := range owners {
		if isAncestor(st.Agents, agent, o) {
			return Decision{true, o, "ancestor"}
		}
	}
	for _, o := range owners {
		for _, l := range st.Leases {
			if l.Owner == o && l.Agent == agent && covers(l.Path, path) && leaseLive(l, now) {
				return Decision{true, o, "lease"}
			}
		}
	}
	return Decision{false, owners[0], fmt.Sprintf("%s belongs to %s; ask them to make the change or grant a lease", path, strings.Join(owners, " + "))}
}

// ownersOf lists everyone sharing the covering claim of a path: claims on the same longest-matching folder.
func ownersOf(claims []Claim, path string) []string {
	best := ownerOf(claims, path)
	if best == nil {
		return nil
	}
	var out []string
	for _, c := range claims {
		if normalize(c.Path) == normalize(best.Path) {
			out = append(out, c.Owner)
		}
	}
	return out
}

// Only the owner of the covering claim may grant a lease.
func grant(st *State, owner, agent, path string, minutes int, now time.Time) error {
	if !slices.Contains(ownersOf(st.Claims, path), owner) {
		return fmt.Errorf("%s does not own %s", owner, path)
	}
	until := now.Add(time.Duration(minutes) * time.Minute).UTC().Format(time.RFC3339)
	st.Leases = append(st.Leases, Lease{owner, agent, normalize(path), until})
	return nil
}

// Directories an agent may write: its own claims and its descendants' claims.
func fenceFor(st State, agent string) []string {
	var out []string
	for _, c := range st.Claims {
		if c.Owner == agent || isAncestor(st.Agents, agent, c.Owner) {
			out = append(out, c.Path)
		}
	}
	sort.Strings(out)
	return out
}

// A parent registers a child and claims paths for it. Each path must lie inside
// the parent's own fence, so authority only narrows down the tree.
func spawn(st *State, parent, child string, paths ...string) error {
	if _, ok := st.Agents[child]; ok {
		return fmt.Errorf("%s already exists", child)
	}
	for _, path := range paths {
		inside := false
		for _, f := range fenceFor(*st, parent) {
			if covers(f, path) {
				inside = true
			}
		}
		if !inside {
			return fmt.Errorf("%s is outside %s's own area", path, parent)
		}
	}
	if st.Agents == nil {
		st.Agents = map[string]string{}
	}
	st.Agents[child] = parent
	for _, path := range paths {
		st.Claims = append(st.Claims, Claim{normalize(path), child})
	}
	return nil
}

// shareClaim adds agent as a co-owner of the claim on path: same folder, same fence.
func shareClaim(st *State, path, agent string) error {
	path = normalize(path)
	found := false
	for _, c := range st.Claims {
		if normalize(c.Path) == path {
			found = true
			if c.Owner == agent {
				return nil
			}
		}
	}
	if !found {
		return fmt.Errorf("no claim on %s to share (share the folder a claim was made on)", path)
	}
	st.Claims = append(st.Claims, Claim{path, agent})
	if st.Agents == nil {
		st.Agents = map[string]string{}
	}
	if _, ok := st.Agents[agent]; !ok {
		st.Agents[agent] = ""
	}
	return nil
}

// ensureClaim gives a resumed or started agent the folder it is launched from when it owns nothing yet, so
// its fence is never empty. A folder inside someone else's claim is returned as a conflict (the caller may
// share it); home or root is refused as too broad.
func ensureClaim(st *State, agent, dir string) (claimed bool, conflict *Claim, err error) {
	for _, c := range st.Claims {
		if c.Owner == agent {
			return false, nil, nil
		}
	}
	for id, parent := range st.Agents {
		if parent == agent && id != agent {
			return false, nil, nil // a parent's fence is its children's claims
		}
	}
	dir = normalize(dir)
	if home, _ := os.UserHomeDir(); dir == home || dir == "/" {
		return false, nil, fmt.Errorf("%s owns no claim and %s is too broad to claim for it; cd into its project or run: claims claim PATH %s", agent, dir, agent)
	}
	if c := ownerOf(st.Claims, dir); c != nil {
		return false, c, nil
	}
	st.Claims = append(st.Claims, Claim{dir, agent})
	if st.Agents == nil {
		st.Agents = map[string]string{}
	}
	if _, ok := st.Agents[agent]; !ok {
		st.Agents[agent] = ""
	}
	return true, nil, save(*st)
}
