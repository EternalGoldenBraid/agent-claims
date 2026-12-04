# agent-claims: design

**Agents own parts of the filesystem. An agent writes only inside its own plot, or a descendant's. Anything else is refused and routed to the owner.**

## The picture

Agents form a tree, and each owns a plot of the filesystem. The root here is not the OS root user. It is the host user's own unfenced shell, and it is never blocked.

<svg viewBox="0 0 760 250" width="100%" role="img" aria-label="Agent tree: the root (unfenced) is the top, agent A is its child and owns /a, agent B is A's child and owns /a/b, agent C is a sibling and owns /c" style="display:block;margin:1.5em auto;max-width:760px;font:14px sans-serif">
  <g stroke="currentColor" stroke-width="1.5" fill="none" opacity=".6">
    <path d="M380 62 V84 H190 V104"/><path d="M380 62 V84 H570 V104"/><path d="M190 154 V176"/>
  </g>
  <rect x="280" y="14" width="200" height="48" rx="10" fill="#9aa0a6" fill-opacity=".25" stroke="#9aa0a6"/>
  <text x="380" y="35" text-anchor="middle" fill="currentColor" font-weight="bold">root</text>
  <text x="380" y="53" text-anchor="middle" fill="currentColor" opacity=".8">unfenced, never blocked</text>
  <rect x="100" y="104" width="180" height="50" rx="10" fill="#4dabf7" fill-opacity=".25" stroke="#4dabf7"/>
  <text x="190" y="125" text-anchor="middle" fill="currentColor" font-weight="bold">agent A</text>
  <text x="190" y="144" text-anchor="middle" fill="currentColor">owns /a</text>
  <rect x="100" y="176" width="180" height="50" rx="10" fill="#51cf66" fill-opacity=".25" stroke="#51cf66"/>
  <text x="190" y="197" text-anchor="middle" fill="currentColor" font-weight="bold">agent B (A's child)</text>
  <text x="190" y="216" text-anchor="middle" fill="currentColor">owns /a/b</text>
  <rect x="480" y="104" width="180" height="50" rx="10" fill="#ffa94d" fill-opacity=".25" stroke="#ffa94d"/>
  <text x="570" y="125" text-anchor="middle" fill="currentColor" font-weight="bold">agent C</text>
  <text x="570" y="144" text-anchor="middle" fill="currentColor">owns /c</text>
  <text x="570" y="190" text-anchor="middle" fill="currentColor" opacity=".8">C is A's sibling:</text>
  <text x="570" y="208" text-anchor="middle" fill="currentColor" opacity=".8">neither may touch the other</text>
</svg>

## Who may write where

<svg viewBox="0 0 760 230" width="100%" role="img" aria-label="Write permissions: A may write /a and /a/b, B only /a/b, C only /c, the root everywhere" style="display:block;margin:1.5em auto;max-width:760px;font:15px sans-serif">
  <g fill="currentColor">
    <text x="250" y="30" text-anchor="middle" font-weight="bold">/a</text>
    <text x="400" y="30" text-anchor="middle" font-weight="bold">/a/b</text>
    <text x="550" y="30" text-anchor="middle" font-weight="bold">/c</text>
    <text x="40" y="70" font-weight="bold">agent A</text>
    <text x="40" y="115" font-weight="bold">agent B</text>
    <text x="40" y="160" font-weight="bold">agent C</text>
    <text x="40" y="205" font-weight="bold">root</text>
  </g>
  <g text-anchor="middle" font-size="20" font-weight="bold">
    <g fill="#51cf66"><text x="250" y="72">✓</text><text x="400" y="72">✓</text><text x="400" y="117">✓</text><text x="550" y="162">✓</text><text x="250" y="207">✓</text><text x="400" y="207">✓</text><text x="550" y="207">✓</text></g>
    <g fill="#ff6b6b"><text x="550" y="72">✗</text><text x="250" y="117">✗</text><text x="550" y="117">✗</text><text x="250" y="162">✗</text><text x="400" y="162">✗</text></g>
  </g>
  <g stroke="currentColor" opacity=".2"><path d="M30 42 H620"/><path d="M30 87 H620"/><path d="M30 132 H620"/><path d="M30 177 H620"/></g>
  <text x="640" y="72" fill="currentColor" font-size="12" opacity=".8">A may edit B:</text>
  <text x="640" y="88" fill="currentColor" font-size="12" opacity=".8">a convention,</text>
  <text x="640" y="104" fill="currentColor" font-size="12" opacity=".8">not enforced</text>
</svg>

## How a launch is fenced

Left: what happens at launch. Right: what the resulting fence allows A to write.

<svg viewBox="0 0 760 310" width="100%" role="img" aria-label="Launch: claims run A asks the broker, which reads the claim state and starts A inside a fence. The fence allows writing /a and /a/b, and reading everything else including /c" style="display:block;margin:1.5em auto;max-width:760px;font:14px sans-serif">
  <defs><marker id="ar" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0 L10 5 L0 10 z" fill="currentColor"/></marker></defs>
  <g stroke="currentColor" stroke-width="1.5" fill="none" marker-end="url(#ar)" opacity=".7">
    <path d="M150 62 V92"/><path d="M150 152 V196"/>
  </g>
  <path d="M232 122 H262" stroke="currentColor" stroke-width="1.5" fill="none" opacity=".7"/>
  <text x="14" y="18" fill="currentColor" font-weight="bold">At launch</text>
  <rect x="20" y="26" width="260" height="36" rx="10" fill="#9aa0a6" fill-opacity=".25" stroke="#9aa0a6"/>
  <text x="150" y="49" text-anchor="middle" fill="currentColor">1. unfenced shell: <tspan font-family="monospace">claims run A</tspan></text>
  <rect x="40" y="92" width="190" height="60" rx="10" fill="#4dabf7" fill-opacity=".25" stroke="#4dabf7"/>
  <text x="135" y="116" text-anchor="middle" fill="currentColor" font-weight="bold">2. broker (unfenced)</text>
  <text x="135" y="136" text-anchor="middle" fill="currentColor">works out A's fence</text>
  <rect x="262" y="100" width="100" height="44" rx="10" fill="#9aa0a6" fill-opacity=".25" stroke="#9aa0a6"/>
  <text x="312" y="119" text-anchor="middle" fill="currentColor">claim state</text>
  <text x="312" y="136" text-anchor="middle" fill="currentColor" font-size="12" opacity=".8">no fence</text>
  <rect x="20" y="196" width="260" height="96" rx="12" fill="none" stroke="#ff6b6b" stroke-width="2" stroke-dasharray="6 4"/>
  <text x="30" y="214" fill="#ff6b6b" font-size="12" font-weight="bold">3. inside the fence</text>
  <rect x="50" y="226" width="200" height="46" rx="10" fill="#51cf66" fill-opacity=".25" stroke="#51cf66"/>
  <text x="150" y="254" text-anchor="middle" fill="currentColor" font-weight="bold">agent A</text>

  <text x="440" y="18" fill="currentColor" font-weight="bold">Directory tree, as A sees it</text>
  <g stroke="currentColor" stroke-width="1.5" fill="none" opacity=".5">
    <path d="M460 52 V248"/><path d="M460 90 H480"/><path d="M460 200 H480"/><path d="M460 248 H480"/><path d="M520 108 V136 H540"/>
  </g>
  <text x="446" y="46" fill="currentColor" font-family="monospace">/</text><text x="480" y="46" fill="currentColor" font-size="12" opacity=".8">read only, everywhere not listed</text>
  <rect x="480" y="72" width="260" height="36" rx="8" fill="#51cf66" fill-opacity=".25" stroke="#51cf66"/>
  <text x="494" y="95" fill="currentColor" font-family="monospace">/a</text><text x="530" y="95" fill="currentColor">writable: A's own plot</text>
  <rect x="540" y="118" width="200" height="36" rx="8" fill="#51cf66" fill-opacity=".25" stroke="#51cf66"/>
  <text x="552" y="141" fill="currentColor" font-family="monospace">/a/b</text><text x="598" y="141" fill="currentColor">writable: B's plot</text>
  <rect x="480" y="182" width="260" height="36" rx="8" fill="#ffa94d" fill-opacity=".15" stroke="#ffa94d" stroke-dasharray="4 3"/>
  <text x="494" y="205" fill="currentColor" font-family="monospace">/c</text><text x="530" y="205" fill="currentColor">read only: C's plot</text>
  <rect x="480" y="230" width="260" height="36" rx="8" fill="#9aa0a6" fill-opacity=".15" stroke="#9aa0a6" stroke-dasharray="4 3"/>
  <text x="494" y="253" fill="currentColor">claim state: only via the broker</text>
</svg>

The agent asks the broker to claim, spawn or release. The broker knows which
agent it serves from the launch, not from the request, and is the only writer
of the claim state.

## Use it

Build (Go, no cgo), then put `claims` on the `PATH`:

```text
go test ./... && CGO_ENABLED=0 go build -o claims .
```

A running agent keeps the old binary until it is relaunched.

```text
claims spawn AGENT PATH...      register an agent and the plots it owns
claims run AGENT -- CMD          start CMD fenced as AGENT
claims session AGENT SESSION-ID  show the session id in the ui
claims start AGENT               a new copilot session, fenced (then: session)
claims resume AGENT [ID]         copilot --resume <its session>, fenced; ID records it first
claims ui                        live view of who owns what
```

An agent that was already running is **not** fenced and is not alerted: it
must be relaunched with `claims run` or `claims resume`.

## Decisions

1. **Standalone, filesystem-wide.** A claim binds any path to an owner. It is
   not tied to repositories, and not to any one project. The longest matching
   prefix decides. A claim may name a path that does not exist yet.
2. **One owner per path, for now.** Shared claims can come later.
3. **Agents form a tree.** `agents` maps each agent to its parent. The root has no entry.
4. **Permission rule.** An agent may edit a path if the path's owner is the
   agent itself or one of its descendants. Siblings and cousins may not,
   whatever their age. A lease is the only way in for a non-ancestor.
   A parent can therefore edit its child's files. That is a convention to
   respect, not something enforced.
5. **The root is never blocked.** The root is the host user's plain shell, with
   no `AGENT_CLAIMS_ID` and no fence; it is not the OS root user. An agent
   started through `claims run` or `resume` is fenced by the kernel and cannot
   shed the fence, even by unsetting the variable. An agent started outside the
   launcher is unfenced and acts as the host user. Recovery of a dead session
   must always be possible. Servers that act for the root start from its shell.
6. **Enforcement is Landlock, not users.** Needs no sudo and no privileged
   helper. A fence allows reading everywhere and writing only under the
   agent's claims and its descendants' claims. It cannot be lifted, and
   children inherit it, so a child's fence is a subset of its parent's.
7. **Fences are fixed at launch.** Landlock only allows paths; it cannot carve
   out an exception, and it cannot grow. Consequences:
   - A claim made later does not lock out agents already running in a parent.
     Start agents in small areas.
   - After an agent creates and claims a new directory, hand off: end the
     session with a handoff note and start a new agent fenced to that directory.
   - A lease means relaunching the leased agent with a wider fence.
8. **The claim state lives outside every fence.** A fenced agent reaches it
   only through a broker.
9. **A parent can write in its children's subtrees; convention guards it.**
   The kernel separates siblings, not ancestors from descendants, because a
   fence cannot subtract a subtree. Before writing in a path that may belong
   to a descendant, an ancestor runs `claims owner PATH`, and messages the
   owner when it is someone else. A mount-namespace layer (read-only binds
   for descendants' subtrees) could enforce this; it is left out for its
   complexity.

## Parts

One Go program with the standard library only: no Node, no Python, no npm.

- `claims.go`: claims, owner colour, ancestor rule, leases, `spawn`.
- `landlock.go`: applies the fence, then execs the command. The calling thread
  is locked first, because Landlock restricts a thread and `execve` carries
  that thread's restriction into the new program.
- `main.go`: the commands. `run AGENT -- CMD` computes the fence, starts one
  broker per launch on a private Unix socket, and re-executes itself as an
  internal `__fence` step that fences and execs `CMD`. The broker acts for
  exactly the launched agent; the agent id is fixed at launch and never read
  from the request, so an agent cannot speak for another. Inside the fence,
  `claim`, `spawn`, `release`, `list`, `check` and `grant` are forwarded to the
  broker.
- `tree.go`, `ui`: live terminal view of claim roots, nested; leases counted.
- Git pre-commit hook: advisory backstop for unfenced agents.

## Limits

- A fence covers files, not network or mesh messages (network fencing exists
  from Landlock ABI 4 and is not used yet).
- `/tmp` and `/dev` are writable in every fence.
- An agent started without `claims run` is not fenced.
- A child's fence is computed at launch from the claims then. Claims made
  afterwards apply to the next launch.
- Landlock ABI 7 is available on this machine (kernel 6.18).
- The mesh is one shared file (`~/.agent-mesh/agent-mesh.db`), so a fenced agent
  must be allowed to write it to register and hear messages. Anyone who can
  write it can also set any `sender_session_id`: senders are not verified. This
  is accepted while all agents are trusted. Fix: a broker that owns the file and
  stamps the sender, with per-machine signing keys across machines. It is a mesh
  change, not an agent-claims one.
- Servers an agent starts inherit its fence. A server that acts for the root
  (an ADR site that sends mesh notes) is started from an unfenced shell.

## Next

1. Leases as relaunch with a wider fence, written to the state file by the
   root or the owner.
2. Handoff command: `claims handoff AGENT NOTE` ends the old session and starts
   the new one with the note.
3. Web view of the claim tree, from the same state file.
4. Network fencing.
5. Shared-claim edit log (work package): when a file changes inside a claim with
   several owners, record path, time and the likely writer in `log.jsonl` and
   show it to every co-owner (`claims log` filter, a marker on the shared box in
   the graph view). Landlock does not report writes, so a watcher (inotify or an
   mtime scan run by `claims ui` or a small daemon) does the detecting, and the
   writer is a best guess from which owner had a live session there. Mesh pings
   are optional and off by default.
