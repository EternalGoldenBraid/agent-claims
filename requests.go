package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

type Request struct {
	ID    int    `json:"id"`
	Agent string `json:"agent"`
	Op    string `json:"op"` // "mv" or "cp"
	Src   string `json:"src"`
	Dst   string `json:"dst"`
	At    string `json:"at"`
}

// addRequest records what an agent wants done outside its fence. Nothing runs until root approves.
func addRequest(st *State, agent, op, src, dst string, now time.Time) error {
	if op != "mv" && op != "cp" {
		return fmt.Errorf("unknown operation %q (mv or cp)", op)
	}
	src, dst = normalize(src), normalize(dst)
	if _, err := os.Lstat(src); err != nil {
		return fmt.Errorf("source: %v", err)
	}
	id := 1
	for _, r := range st.Requests {
		if r.ID >= id {
			id = r.ID + 1
		}
	}
	st.Requests = append(st.Requests, Request{id, agent, op, src, dst, now.UTC().Format(time.RFC3339)})
	return nil
}

// settleRequest runs or drops one request. It never overwrites an existing destination.
func settleRequest(st *State, id int, approve bool) error {
	for i, r := range st.Requests {
		if r.ID != id {
			continue
		}
		if approve {
			if _, err := os.Lstat(r.Dst); err == nil {
				return fmt.Errorf("%s already exists", r.Dst)
			}
			args := []string{"-n", "--", r.Src, r.Dst}
			if r.Op == "cp" {
				args = append([]string{"-a"}, args...)
			}
			if out, err := exec.Command(r.Op, args...).CombinedOutput(); err != nil {
				return fmt.Errorf("%s: %v: %s", r.Op, err, out)
			}
			fmt.Printf("%s %s -> %s\n", r.Op, r.Src, r.Dst)
		}
		st.Requests = append(st.Requests[:i], st.Requests[i+1:]...)
		return nil
	}
	return errors.New("no such request")
}
