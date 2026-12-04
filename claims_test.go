package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

var claims = []Claim{
	{"/work/proj", "own@laptop"},
	{"/work/proj/vendor", "other@laptop"},
}

func TestLongestPrefixWins(t *testing.T) {
	if ownerOf(claims, "/work/proj/src/a.js").Owner != "own@laptop" {
		t.Fatal("src")
	}
	if ownerOf(claims, "/work/proj/vendor/x").Owner != "other@laptop" {
		t.Fatal("vendor")
	}
	if covers("/work/proj", "/work/proj-docs/x") {
		t.Fatal("sibling matched")
	}
}

func TestNonOwnerBlockedUnclaimedFree(t *testing.T) {
	st := State{Claims: claims}
	now := time.Now()
	if check(st, "sim@gpu", "/work/proj/x", now).Allowed {
		t.Fatal("non-owner allowed")
	}
	if !check(st, "sim@gpu", "/tmp/x", now).Allowed {
		t.Fatal("unclaimed blocked")
	}
	if !check(st, "own@laptop", "/work/proj/x", now).Allowed {
		t.Fatal("owner blocked")
	}
}

func TestOnlyOwnerLeasesAndItExpires(t *testing.T) {
	st := State{Claims: claims}
	if grant(&st, "sim@gpu", "sim@gpu", "/work/proj", 5, time.Now()) == nil {
		t.Fatal("non-owner granted")
	}
	t0 := time.Now()
	if err := grant(&st, "own@laptop", "sim@gpu", "/work/proj", 5, t0); err != nil {
		t.Fatal(err)
	}
	if !check(st, "sim@gpu", "/work/proj/x", t0.Add(time.Minute)).Allowed {
		t.Fatal("lease not live")
	}
	if check(st, "sim@gpu", "/work/proj/x", t0.Add(10*time.Minute)).Allowed {
		t.Fatal("lease did not expire")
	}
}

func TestAncestorsEditDescendantsCousinsDoNot(t *testing.T) {
	agents := map[string]string{"a": "", "b": "a", "c": "a", "d": "b"}
	st := State{Claims: []Claim{{"/w/d", "d"}}, Agents: agents}
	now := time.Now()
	for agent, want := range map[string]bool{"a": true, "b": true, "c": false, "d": true} {
		if got := check(st, agent, "/w/d/x", now).Allowed; got != want {
			t.Fatalf("%s: got %v want %v", agent, got, want)
		}
	}
	if isAncestor(agents, "d", "a") {
		t.Fatal("child is not an ancestor")
	}
}

func TestSpawnStaysInsideParentArea(t *testing.T) {
	st := State{Claims: []Claim{{"/w/p", "p"}}, Agents: map[string]string{"p": ""}}
	if spawn(&st, "p", "k", "/w/elsewhere") == nil {
		t.Fatal("spawn outside area allowed")
	}
	if err := spawn(&st, "p", "k", "/w/p/k"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(fenceFor(st, "p"), ","); got != "/w/p,/w/p/k" {
		t.Fatalf("parent fence %s", got)
	}
	if got := strings.Join(fenceFor(st, "k"), ","); got != "/w/p/k" {
		t.Fatalf("child fence %s", got)
	}
}

func TestCollapsedViewNestsOnlyClaimRoots(t *testing.T) {
	out := roots(State{Claims: claims}, false, time.Now())
	lines := strings.Split(out, "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], "└─ ■ /work/proj/vendor") {
		t.Fatalf("got %q", out)
	}
}

func TestRequestAndApprove(t *testing.T) {
	dir := t.TempDir()
	src := dir + "/a.txt"
	os.WriteFile(src, []byte("x"), 0o644)
	st := State{}
	if addRequest(&st, "ag", "rm", src, dir+"/b", time.Now()) == nil {
		t.Fatal("unknown op accepted")
	}
	if err := addRequest(&st, "ag", "mv", src, dir+"/b.txt", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("request must not run anything")
	}
	if err := settleRequest(&st, "", true, 1, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "/b.txt"); err != nil || len(st.Requests) != 0 {
		t.Fatal("approve did not move the file")
	}
}

func TestAgentApprovesOnlyInOwnTerritory(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/a.txt", []byte("x"), 0o644)
	st := State{Agents: map[string]string{"req": "", "own": ""},
		Claims: []Claim{{dir, "req"}, {dir + "/out", "own"}}}
	os.Mkdir(dir+"/out", 0o755)
	addRequest(&st, "req", "mv", dir+"/a.txt", dir+"/out/a.txt", time.Now())
	if settleRequest(&st, "other", false, 1, true) == nil {
		t.Fatal("a stranger approved")
	}
	if err := settleRequest(&st, "own", false, 1, true); err != nil {
		t.Fatal(err)
	}
}

func TestAgentTreeNestsChildren(t *testing.T) {
	st := State{Agents: map[string]string{"p": "", "c": "p"}, Claims: []Claim{{"/w/c", "c"}}}
	got := agentTree(st, false)
	want := "■ p  \n└─ ■ c  /w/c"
	if strings.TrimRight(strings.Split(got, "\n")[0], " ") != "■ p" || !strings.Contains(got, "└─ ■ c  /w/c") {
		t.Fatalf("got %q want like %q", got, want)
	}
}

func TestSpawnMultiplePathsIsAllOrNothing(t *testing.T) {
	st := State{Claims: []Claim{{"/w/p", "p"}}, Agents: map[string]string{"p": ""}}
	if spawn(&st, "p", "k", "/w/p/a", "/w/elsewhere") == nil || len(st.Claims) != 1 {
		t.Fatal("partial spawn")
	}
	if err := spawn(&st, "p", "k", "/w/p/a", "/w/p/b"); err != nil || len(st.Claims) != 3 {
		t.Fatalf("got %v, %d claims", err, len(st.Claims))
	}
}

func TestSessionsStayOneToOne(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st := State{}
	if err := setSession(&st, "a", "s1"); err != nil {
		t.Fatal(err)
	}
	if err := setSession(&st, "b", "s1"); err == nil {
		t.Fatal("one session id recorded for two names")
	}
	if err := setSession(&st, "a", "s2"); err != nil || st.Sessions["a"] != "s2" {
		t.Fatalf("a name keeps one id, replaced on re-record: %v %v", err, st.Sessions)
	}
	if err := setSession(&st, "b", "s1"); err != nil {
		t.Fatalf("a replaced id is free again: %v", err)
	}
}

func TestRenameAll(t *testing.T) {
	st := State{
		Claims:   []Claim{{Path: "/a", Owner: "x"}, {Path: "/b", Owner: "y"}},
		Leases:   []Lease{{Owner: "x", Agent: "y", Path: "/a"}},
		Agents:   map[string]string{"x": "", "y": "x"},
		Sessions: map[string]string{"x": "s1"},
		Requests: []Request{{ID: 1, Agent: "y"}},
	}
	// a swap needs the simultaneous form
	if err := renameAll(&st, map[string]string{"x": "y", "y": "x"}); err != nil {
		t.Fatal(err)
	}
	if st.Claims[0].Owner != "y" || st.Claims[1].Owner != "x" || st.Agents["x"] != "y" || st.Agents["y"] != "" ||
		st.Sessions["y"] != "s1" || st.Leases[0].Owner != "y" || st.Leases[0].Agent != "x" || st.Requests[0].Agent != "x" {
		t.Fatalf("not applied everywhere: %+v", st)
	}
	before := st.Claims[0].Owner
	for _, bad := range []map[string]string{{"x": "z", "y": "z"}, {"x": "has space"}, {"nobody": "q"}, {"x": ""}} {
		if renameAll(&st, bad) == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if st.Claims[0].Owner != before {
		t.Fatal("a refused rename changed state")
	}
}

func TestEnsureClaimOnResume(t *testing.T) {
	t.Setenv("AGENT_CLAIMS_STATE", t.TempDir()+"/s.json")
	st := State{Claims: []Claim{{"/w/other", "o"}}}
	if ok, _, err := ensureClaim(&st, "k", "/w/proj"); !ok || err != nil || ownerOf(st.Claims, "/w/proj").Owner != "k" {
		t.Fatalf("not claimed: %v %v", ok, err)
	}
	if ok, _, _ := ensureClaim(&st, "k", "/w/elsewhere"); ok {
		t.Fatal("an agent with a claim must not get another")
	}
	ok, conflict, err := ensureClaim(&st, "n", "/w/other/sub")
	if ok || err != nil || conflict == nil || conflict.Owner != "o" {
		t.Fatalf("a folder inside someone's claim must be reported: %v %v %v", ok, conflict, err)
	}
	if _, _, err := ensureClaim(&st, "n", "/"); err == nil {
		t.Fatal("claimed the root")
	}
}

func TestSharedClaimIsOneFence(t *testing.T) {
	st := State{Claims: []Claim{{"/w/h", "a"}}, Agents: map[string]string{"a": ""}}
	if err := shareClaim(&st, "/w/h", "b"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, who := range []string{"a", "b"} {
		if !check(st, who, "/w/h/docs/x.md", now).Allowed {
			t.Fatalf("%s may not write in the shared fence", who)
		}
		if got := fenceFor(st, who); len(got) != 1 || got[0] != "/w/h" {
			t.Fatalf("%s fence %v", who, got)
		}
	}
	if check(st, "c", "/w/h/x", now).Allowed {
		t.Fatal("a stranger got in")
	}
	if shareClaim(&st, "/w/none", "b") == nil {
		t.Fatal("shared a folder nobody claimed")
	}
}

func TestGraphViewNestsClaimsUnderTheirNearestClaimedAncestor(t *testing.T) {
	st := State{Claims: []Claim{
		{"/w/a", "alpha"}, {"/w/a/sub", "beta"}, {"/w/b", "alpha"}, {"/w/b", "beta"},
	}}
	root := claimGraph(st, "/w", true)
	if len(root.kids) != 2 || root.kids[0].label != "a" || len(root.kids[0].kids) != 1 || root.kids[0].kids[0].label != "sub" {
		t.Fatalf("tree: %+v", root)
	}
	if len(root.kids[1].owners) != 2 {
		t.Fatalf("shared claim should be one node with both owners: %+v", root.kids[1])
	}
	var ox, oy int
	view := strings.Join(graphView(st, "/w", true, 200, 40, &ox, &oy), "\n")
	for _, want := range []string{"alpha", "beta", "sub", "╭", "┬", "┐"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
}
