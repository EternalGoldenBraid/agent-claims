package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func statePath() string {
	if p := os.Getenv("AGENT_CLAIMS_STATE"); p != "" {
		return p
	}
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "agent-claims", "state.json")
}

func whoami() string {
	if id := os.Getenv("AGENT_CLAIMS_ID"); id != "" {
		return id
	}
	host, _ := os.Hostname()
	user := os.Getenv("USER")
	if user == "" {
		user = "unknown"
	}
	return user + "@" + host
}

// No declared agent id means a human at a plain shell: never blocked.
func isHuman() bool { return os.Getenv("AGENT_CLAIMS_ID") == "" }

func load() (State, error) {
	st := State{Agents: map[string]string{}}
	data, err := os.ReadFile(statePath())
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, err
	}
	if st.Agents == nil {
		st.Agents = map[string]string{}
	}
	return st, nil
}

func save(st State) error {
	logEvent(map[string]any{"event": "saved", "claims": len(st.Claims), "agents": len(st.Agents), "sessions": len(st.Sessions)})
	p := statePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(st, "", "  ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
