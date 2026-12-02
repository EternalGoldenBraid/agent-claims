package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The log sits beside the state file (a fenced agent cannot write there; its commands reach the state
// through the broker, which logs them). One JSON object per line.
func logPath() string { return filepath.Join(filepath.Dir(statePath()), "log.jsonl") }

func logEvent(fields map[string]any) {
	fields["time"] = time.Now().Format(time.RFC3339)
	fields["pid"] = os.Getpid()
	fields["as"] = whoami()
	data, err := json.Marshal(fields)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(logPath()), 0o755) != nil {
		return
	}
	f, err := os.OpenFile(logPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(data, '\n'))
}

func logRun(cmd string, args []string) {
	cwd, _ := os.Getwd()
	logEvent(map[string]any{"event": "run", "cmd": cmd, "args": args, "cwd": cwd, "ppid": os.Getppid(), "state": statePath(), "fenced": os.Getenv("AGENT_CLAIMS_SOCK") != ""})
}

// showLog prints the last n entries, one line each.
func showLog(n int) {
	data, err := os.ReadFile(logPath())
	if err != nil {
		fmt.Println("no log yet:", logPath())
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for _, l := range lines {
		var e map[string]any
		if json.Unmarshal([]byte(l), &e) != nil {
			continue
		}
		t, _ := time.Parse(time.RFC3339, fmt.Sprint(e["time"]))
		what := fmt.Sprint(e["event"])
		switch e["event"] {
		case "run":
			what = fmt.Sprintf("%s %v", e["cmd"], e["args"])
		case "saved":
			what = fmt.Sprintf("saved %v claims, %v agents, %v sessions", e["claims"], e["agents"], e["sessions"])
		case "error":
			what = fmt.Sprint("ERROR ", e["error"])
		}
		fmt.Printf("%s  %-14v %s\n", t.Format("01-02 15:04:05"), e["as"], what)
	}
}
