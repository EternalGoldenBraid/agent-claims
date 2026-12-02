package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var forwarded = map[string]bool{"share": true, "session": true, "claim": true, "spawn": true, "release": true, "list": true, "check": true, "grant": true, "request": true, "requests": true, "approve": true, "deny": true, "owner": true}

func usage() string {
	me := whoami()
	return `claims <command>
  claim PATH [OWNER]    claim PATH as ` + me + `; a human may assign any OWNER
  share PATH AGENT      add AGENT to the claim on PATH: one fence, several agents (an owner or the human)
  release PATH          drop your claim on PATH (a human may release any)
  rename [OLD NEW]      human only; no arguments opens all names in $EDITOR (batch edit); also e in ui
  session AGENT ID      record AGENT's Copilot session id (shown in ui); one id per name, one name per id
  spawn CHILD PATH...   register CHILD under you and claim each PATH for it (inside your own area)
  start AGENT [--allow P]...   run a new copilot session for AGENT, fenced; then record it with: session
  resume AGENT [ID] [--allow P]...  run copilot --resume <session> for AGENT, fenced (see: session)
  run AGENT [--allow P]... -- CMD   run CMD fenced (Landlock) to AGENT's claims and descendants'
  log [N]               the last N (40) recorded commands and state changes
  ui [--all]            live file tree of the claims under $HOME (--all: everywhere); L shows who may write where; q quits
  list                  all claims and leases
  tree [ROOT] [DEPTH]   coloured directory tree with owners
  check PATH...         exit 1 if ` + me + ` may not edit PATH
  grant AGENT PATH MIN  owner only: lease PATH to AGENT for MIN minutes
  request mv|cp SRC DST  ask for a file operation outside the fence; root approves it
  owner PATH            who owns PATH (and their session id); none = root. Ask the owner first, request only if none
  requests              pending requests
  approve ID | deny ID  destination's owner or root: run or drop a request
  hook                  git pre-commit check of staged files
  install-hook          write .git/hooks/pre-commit in the current repository
Resume an existing Copilot session by name:
  claims resume NAME SESSION-ID     first time: records the id, then resumes
  claims resume NAME                afterwards: by name alone
Set AGENT_CLAIMS_ID to act as an agent; without it you are the human.`
}

func askYes(question string) bool {
	if !isTTY() {
		return false
	}
	fmt.Print(question)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
}

func fail(err error) {
	logEvent(map[string]any{"event": "error", "error": err.Error()})
	fmt.Fprintf(os.Stderr, "claims: %v\n", err)
	os.Exit(1)
}

func isTTY() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println(usage())
		return
	}
	cmd, args := os.Args[1], os.Args[2:]
	if cmd != "__fence" && cmd != "ui" && cmd != "log" {
		logRun(cmd, args)
	}

	if cmd == "__fence" { // internal: apply the fence, then exec
		sep := indexOf(args, "--")
		var rw []string
		for i := 0; i < sep; i += 2 {
			rw = append(rw, args[i+1])
		}
		fail(fenceAndExec(rw, args[sep+1:]))
	}

	// Inside a fence the state file is unwritable: ask the broker.
	if sock := os.Getenv("AGENT_CLAIMS_SOCK"); sock != "" && forwarded[cmd] {
		os.Exit(askBroker(sock, cmd, args))
	}

	st, err := load()
	if err != nil {
		fail(err)
	}
	me := whoami()
	human := isHuman()

	switch cmd {
	case "claim":
		need(args, 1)
		path := normalize(args[0])
		owner := me
		if human && len(args) > 1 {
			owner = args[1]
		}
		for i := range st.Claims {
			if st.Claims[i].Path == path {
				if st.Claims[i].Owner != owner && !human {
					fail(fmt.Errorf("%s is already claimed by %s", path, st.Claims[i].Owner))
				}
				st.Claims[i].Owner = owner
				fail2(save(st))
				fmt.Printf("%s claims %s\n", owner, path)
				return
			}
		}
		if above := ownerOf(st.Claims, path); above != nil && above.Owner != owner && !human {
			fail(fmt.Errorf("%s lies inside %s's %s", path, above.Owner, above.Path))
		}
		st.Claims = append(st.Claims, Claim{path, owner})
		fail2(save(st))
		fmt.Printf("%s claims %s\n", owner, path)

	case "release":
		need(args, 1)
		path := normalize(args[0])
		var kept []Claim
		for _, c := range st.Claims {
			if !(normalize(c.Path) == path && (c.Owner == me || human)) {
				kept = append(kept, c)
			}
		}
		if len(kept) == len(st.Claims) {
			fail(fmt.Errorf("%s holds no claim on %s", me, path))
		}
		st.Claims = kept
		fail2(save(st))

	case "share":
		need(args, 2)
		path := normalize(args[0])
		if !human && !slices.Contains(ownersOf(st.Claims, path), me) {
			fail(fmt.Errorf("only an owner of %s (or the human) may share it", path))
		}
		fail2(shareClaim(&st, path, args[1]))
		fail2(save(st))
		fmt.Printf("%s shares %s with %s\n", strings.Join(ownersOf(st.Claims, path), " + "), path, args[1])

	case "spawn":
		need(args, 2)
		if human {
			if _, ok := st.Agents[args[0]]; ok {
				fail(fmt.Errorf("%s already exists", args[0]))
			}
			st.Agents[args[0]] = ""
			for _, p := range args[1:] {
				st.Claims = append(st.Claims, Claim{normalize(p), args[0]})
			}
		} else {
			fail2(spawn(&st, me, args[0], args[1:]...))
		}
		fail2(save(st))
		var owned []string
		for _, p := range args[1:] {
			owned = append(owned, normalize(p))
		}
		fmt.Printf("%s spawned, owns %s\n", args[0], strings.Join(owned, ", "))

	case "session":
		need(args, 2)
		if !human && args[0] != me {
			fail(fmt.Errorf("%s may only set its own session id", me))
		}
		fail2(setSession(&st, args[0], args[1]))

	case "rename":
		if !human {
			fail(fmt.Errorf("only the human renames agents; a running agent keeps the name it was started with"))
		}
		if len(args) == 0 {
			n, err := editNames(&st)
			fail2(err)
			fmt.Printf("%d renamed\n", n)
			break
		}
		need(args, 2)
		fail2(renameAll(&st, map[string]string{args[0]: args[1]}))
		fail2(save(st))
		fmt.Printf("%s is now %s; a session already running keeps AGENT_CLAIMS_ID=%s until it is resumed\n", args[0], args[1], args[0])

	case "log":
		n := 40
		if len(args) > 0 {
			n, _ = strconv.Atoi(args[0])
		}
		showLog(n)

	case "list":
		for _, c := range st.Claims {
			fmt.Printf("%s\t%s\n", st.label(c.Owner), c.Path)
		}
		for _, l := range st.Leases {
			fmt.Printf("lease\t%s\t%s\tuntil %s\n", l.Agent, l.Path, l.Until)
		}

	case "tree":
		root, depth := ".", 2
		if len(args) > 0 {
			root = args[0]
		}
		if len(args) > 1 {
			depth, _ = strconv.Atoi(args[1])
		}
		fmt.Println(tree(st.Claims, root, depth, isTTY()))

	case "check":
		bad := false
		for _, p := range args {
			if human {
				continue
			}
			if d := check(st, me, p, time.Now()); !d.Allowed {
				fmt.Fprintf(os.Stderr, "claims: %s\n", d.Reason)
				bad = true
			}
		}
		if bad {
			os.Exit(1)
		}

	case "grant":
		need(args, 3)
		minutes, _ := strconv.Atoi(args[2])
		fail2(grant(&st, me, args[0], args[1], minutes, time.Now()))
		fail2(save(st))

	case "request":
		need(args, 3)
		fail2(addRequest(&st, me, args[0], args[1], args[2], time.Now()))
		fail2(save(st))
		fmt.Printf("request %d pending: %s %s -> %s; %s runs: claims approve %d\n", st.Requests[len(st.Requests)-1].ID, args[0], normalize(args[1]), normalize(args[2]), requestOwner(st, st.Requests[len(st.Requests)-1]), st.Requests[len(st.Requests)-1].ID)

	case "owner":
		need(args, 1)
		c := ownerOf(st.Claims, args[0])
		if c == nil {
			fmt.Println("root")
			return
		}
		fmt.Printf("%s\t%s\t%s %s\n", c.Owner, st.Sessions[c.Owner], dot(c.Owner, isTTY() && os.Getenv("NO_COLOR") == ""), color(c.Owner))

	case "requests":
		for _, r := range st.Requests {
			fmt.Printf("%d\t%s\t%s %s -> %s\tfor %s\n", r.ID, r.Agent, r.Op, r.Src, r.Dst, requestOwner(st, r))
		}

	case "approve", "deny":
		need(args, 1)
		id, _ := strconv.Atoi(args[0])
		fail2(settleRequest(&st, me, human, id, cmd == "approve"))
		fail2(save(st))

	case "hook":
		top := gitOut("rev-parse", "--show-toplevel")
		bad := false
		for _, f := range strings.Split(gitOut("diff", "--cached", "--name-only", "-z"), "\x00") {
			if f == "" || human {
				continue
			}
			if d := check(st, me, filepath.Join(strings.TrimSpace(top), f), time.Now()); !d.Allowed {
				fmt.Fprintf(os.Stderr, "claims: %s\n", d.Reason)
				bad = true
			}
		}
		if bad {
			os.Exit(1)
		}

	case "install-hook":
		dir := strings.TrimSpace(gitOut("rev-parse", "--git-path", "hooks"))
		self, _ := os.Executable()
		file := filepath.Join(dir, "pre-commit")
		fail2(os.WriteFile(file, []byte("#!/bin/sh\nexec "+self+" hook\n"), 0o755))
		fmt.Println("installed", file)

	case "run":
		runFenced(st, args)

	case "resume", "start":
		need(args, 1)
		copilot := []string{"copilot"}
		if cmd == "resume" && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			// claims resume NAME SESSION-ID: record the id once, then resume by name
			if !human && args[0] != me {
				fail(fmt.Errorf("%s may only set its own session id", me))
			}
			fail2(setSession(&st, args[0], args[1]))
			args = append([]string{args[0]}, args[2:]...)
		}
		if cmd == "resume" {
			id := st.Sessions[args[0]]
			if id == "" {
				fail(fmt.Errorf("no session id for %s; run `claims session %s ID`", args[0], args[0]))
			}
			copilot = append(copilot, "--resume", id)
		}
		if human {
			cwd, _ := os.Getwd()
			claimed, conflict, err := ensureClaim(&st, args[0], cwd)
			fail2(err)
			if conflict != nil {
				if !askYes(fmt.Sprintf("%s owns no claim, and %s lies inside %s's %s.\nShare that fence with %s (same folder, same write access)? [y/N] ", args[0], normalize(cwd), st.label(conflict.Owner), conflict.Path, args[0])) {
					fail(fmt.Errorf("%s has no fence here; run: claims share %s %s", args[0], conflict.Path, args[0]))
				}
				fail2(shareClaim(&st, conflict.Path, args[0]))
				fail2(save(st))
				fmt.Printf("%s now shares %s\n", args[0], conflict.Path)
			}
			if claimed {
				fmt.Printf("%s had no claim: claimed %s for it\n", args[0], normalize(cwd))
			}
		}
		home, _ := os.UserHomeDir()
		// What Copilot itself needs to write. ~/.config is left out on purpose: the claim state lives there.
		defaults := []string{filepath.Join(home, ".copilot"), filepath.Join(home, ".cache"), filepath.Join(home, ".npm"), // shared package cache: MCP servers started with npx need it
			filepath.Join(home, ".local", "state"), filepath.Join(home, ".local", "share", "agent-doc-review"),
			filepath.Join(home, ".agent-mesh")} // the mesh database: an agent that cannot write it cannot register or hear messages
		if g := os.Getenv("GH_CONFIG_DIR"); g != "" {
			defaults = append(defaults, g)
		}
		sep := indexOf(args, "--")
		extra := args[1:]
		var rest []string
		if sep >= 0 {
			extra, rest = args[1:sep], args[sep+1:]
		}
		run := []string{args[0]}
		for _, d := range defaults {
			run = append(run, "--allow", d)
		}
		run = append(run, extra...)
		run = append(run, "--")
		run = append(run, copilot...)
		runFenced(st, append(run, rest...))

	case "ui":
		ui(args)

	default:
		fmt.Println(usage())
	}
}

func fail2(err error) {
	if err != nil {
		fail(err)
	}
}

func need(args []string, n int) {
	if len(args) < n {
		fail(errors.New("missing arguments; run `claims` for usage"))
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func gitOut(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		fail(fmt.Errorf("git %s: %v", args[0], err))
	}
	return string(out)
}

type request struct {
	Cmd  string   `json:"cmd"`
	Args []string `json:"args"`
}

type reply struct {
	Code int    `json:"code"`
	Out  string `json:"out"`
	Err  string `json:"err"`
}

func askBroker(sock, cmd string, args []string) int {
	c, err := net.Dial("unix", sock)
	if err != nil {
		fmt.Fprintf(os.Stderr, "claims: broker: %v\n", err)
		return 1
	}
	defer c.Close()
	json.NewEncoder(c).Encode(request{cmd, args})
	c.(*net.UnixConn).CloseWrite()
	var r reply
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		fmt.Fprintln(os.Stderr, "claims: broker: no reply")
		return 1
	}
	fmt.Fprint(os.Stdout, r.Out)
	fmt.Fprint(os.Stderr, r.Err)
	return r.Code
}

// runFenced starts one broker for one agent and runs the command in a fence.
// The broker's agent id is fixed here and is never read from a request.
func runFenced(st State, args []string) {
	sep := indexOf(args, "--")
	if sep < 1 || sep == len(args)-1 {
		fail(errors.New("usage: claims run AGENT [--allow PATH]... -- CMD [ARGS...]"))
	}
	agent := args[0]
	var allow []string
	for i := 1; i+1 < sep; i++ {
		if args[i] == "--allow" {
			allow = append(allow, args[i+1])
		}
	}
	dir := filepath.Join(envOr("XDG_RUNTIME_DIR", os.TempDir()), "agent-claims")
	fail2(os.MkdirAll(dir, 0o700))
	socket := filepath.Join(dir, fmt.Sprintf("%s-%d.sock", agent, os.Getpid()))
	ln, err := net.Listen("unix", socket)
	fail2(err)
	defer os.Remove(socket)

	self, _ := os.Executable()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c, self, agent)
		}
	}()

	// The fence is computed now: claims made later apply to the next launch.
	rw := append(fenceFor(st, agent), allow...)
	rw = append(rw, "/dev", "/tmp", dir)
	child := []string{"__fence"}
	for _, p := range rw {
		child = append(child, "--rw", p)
	}
	child = append(child, "--")
	child = append(child, args[sep+1:]...)

	cmd := exec.Command(self, child...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "AGENT_CLAIMS_ID="+agent, "AGENT_CLAIMS_SOCK="+socket)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	fail2(cmd.Start())
	go func() {
		for s := range sig {
			cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	ln.Close()
	os.Remove(socket)
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		os.Exit(ee.ExitCode())
	}
	fail2(err)
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func serve(c net.Conn, self, agent string) {
	defer c.Close()
	var req request
	if err := json.NewDecoder(c).Decode(&req); err != nil {
		return
	}
	enc := json.NewEncoder(c)
	if !forwarded[req.Cmd] {
		enc.Encode(reply{1, "", fmt.Sprintf("claims: %s is not available inside a fence\n", req.Cmd)})
		return
	}
	cmd := exec.Command(self, append([]string{req.Cmd}, req.Args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "AGENT_CLAIMS_ID=") && !strings.HasPrefix(e, "AGENT_CLAIMS_SOCK=") {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "AGENT_CLAIMS_ID="+agent)
	code := 0
	if err := cmd.Run(); err != nil {
		code = 1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
	}
	enc.Encode(reply{code, out.String(), errb.String()})
}

func ui(args []string) {
	draw := func() {
		st, _ := load()
		pend := ""
		for _, r := range st.Requests {
			pend += fmt.Sprintf("\n  %d  %s: %s %s -> %s  (for %s)", r.ID, r.Agent, r.Op, r.Src, r.Dst, requestOwner(st, r))
		}
		if pend != "" {
			pend = "\n\nPending requests (a approves, d denies the oldest):" + pend
		}
		fmt.Print("\x1b[2J\x1b[H" + "Agents\n" + agentTree(st, isTTY()) + "\n\nClaims\n" + roots(st, isTTY(), time.Now()) + pend + "\n\ne renames agents in $EDITOR, q quits\n")
	}
	if !isTTY() {
		draw()
		return
	}
	uiTree(indexOf(args, "--all") >= 0)
}

// setSession keeps names and session ids one-to-one: a name holds one id, and an id belongs to one name.
func setSession(st *State, name, id string) error {
	for other, have := range st.Sessions {
		if have == id && other != name {
			return fmt.Errorf("session %s is already recorded for %s; one session id, one name", id, other)
		}
	}
	if st.Sessions == nil {
		st.Sessions = map[string]string{}
	}
	st.Sessions[name] = id
	return save(*st)
}
