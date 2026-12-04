# agent-claims

Standalone Go tool (standard library only, one static binary): agents own parts of the filesystem tree, and an edit outside
an agent's own part is stopped and redirected to the owner.

- A **claim** binds any path (repository or not) to an owner `slug@machine`.
  The longest matching prefix decides.
- Each owner gets a stable colour (hash of the owner id) for tree views.
- `check(agent, path)` allows the owner, unclaimed paths and leaseholders;
  anyone else is told to contact the owner.
- Only the owner can `grant` a time-limited lease.

Design and decisions: [docs/design.md](docs/design.md).

## Use

    # resume/start claim the current folder for an agent that owns nothing yet (not home or /, not inside someone else's area)
    claims start kid                       # first launch of a new agent (fenced copilot); then: claims session kid ID
    claims spawn kid /path [/path...]      # root: register a top-level agent; agent: a child
    claims run kid -- copilot              # run fenced (Landlock) to kid's claims
    claims session NAME SESSION-ID         # show the session id next to the agent in the ui
    claims resume NAME [SESSION-ID] [--allow P]...  # with an id: record it for NAME first, then resume by name alone; copilot --resume <session>, fenced; writes ~/.copilot, caches (~/.cache, ~/.npm), ~/.agent-mesh
    claims ui                              # live file tree of the claimed area, vim keys: jk hl gg G; c claim, x release, r rename owner, e rename all, f fenced areas only, L open every claim under the cursor (H closes), v who may write where (one colour per agent, several dots = shared), t agents; T graph: the claims as a top-down tree of coloured boxes, hl jk scroll, T or Esc back; only $HOME unless --all
    claims log [N]                         # every command and state change, as JSON lines in ~/.config/agent-claims/log.jsonl
    claims rename [OLD NEW]                # human only; no arguments: all names in $EDITOR (batch edit, e in ui)
    claims install-hook                    # git pre-commit check (advisory)
    claims grant sim@gpu /path 30          # owner lease (relaunch to take effect)
    claims owner PATH                      # who to message first; `root` means file a request
    claims request mv SRC DST              # inside a fence: ask for a move or copy outside it
    claims requests                        # pending requests
    claims approve 1                       # destination's owner or root runs it (or: claims deny 1)

Inside `claims run`, `claim`, `spawn`, `release`, `list`, `check`, `grant`, `request` and `requests`
go through a per-launch broker, because the state file is outside the fence.
An agent may edit its own claims and its descendants'. A plain shell (no
`AGENT_CLAIMS_ID`) is the root and is never blocked. A request changes nothing until the destination's owner (or root, if it is unclaimed) approves it; `claims ui` lists pending requests (a/d);
it never overwrites an existing destination.

State: `~/.config/agent-claims/state.json` (`AGENT_CLAIMS_STATE` overrides).

Enforcement: `claims run` fences the process with Landlock (no sudo). Without
the launcher, identity is only declared through `AGENT_CLAIMS_ID` and the git
hook is advisory. See the design for limits.

Next: leases as relaunch, a handoff command, a web view, network fencing.

    go test ./... && CGO_ENABLED=0 go build -o claims .

## Shared fences

Several agents may own the same folder: `claims share PATH AGENT` (an owner or the human) adds AGENT to the claim on PATH. All co-owners get the same write access and may grant leases there. `claims resume` / `start` on an agent without a claim, launched inside another agent's claim, asks `Share that fence? [y/N]` (refuses non-interactively). In `claims ui`, `s` shares the folder under the cursor; `x` releases every claim on it.

## Graph view

`T` in `claims ui` draws the claims top-down. Each claimed folder is a box under its nearest claimed ancestor. A shared claim is one box whose border is banded in one colour per owner, with each owner's name in that colour.

    ┌──────────────┐
    │ ~/work       │
    │ root         │
    └──────┬───────┘
      ┌────┴─────────────┐
    ╭─┴────────╮   ╭─────┴────╮
    │ api      │   │ shared   │
    │ alice    │   │ bob + cy │
    ╰──────────╯   ╰──────────╯
