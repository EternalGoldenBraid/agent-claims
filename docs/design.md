# agent-claims: design

Agents own parts of the filesystem tree. An agent may change only what it owns
or what its descendants own. Everyone else is stopped and sent to the owner.

## Decisions

1. **Standalone, filesystem-wide.** A claim binds any path to an owner. It is
   not tied to repositories, and not to any one project. The longest matching
   prefix decides. A claim may name a path that does not exist yet.
2. **One owner per path, for now.** Shared claims can come later.
3. **Agents form a tree.** `agents` maps each agent to its parent. The human is
   the root and has no entry.
4. **Permission rule.** An agent may edit a path if the path's owner is the
   agent itself or one of its descendants. Siblings and cousins may not,
   whatever their age. A lease is the only way in for a non-ancestor.
   A parent can therefore edit its child's files. That is a convention to
   respect, not something enforced.
5. **The human is never blocked.** A plain shell with no `AGENT_CLAIMS_ID` is the
   human. Recovery of a dead session must always be possible.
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

## Next

1. Leases as relaunch with a wider fence, written to the state file by the
   human or the owner.
2. Handoff command: `claims handoff AGENT NOTE` ends the old session and starts
   the new one with the note.
3. Web view of the claim tree, from the same state file.
4. Network fencing.
