# File-role writer support

This is the candidate coverage matrix for completed local Git boards with a
v1 role, no modules, no remote claim lease and no shared, storage or bundle
protocol. The four profile combinations have the following preconditions.

- Section 9 keeps its owners in the board. Section 10 requires an already
  provisioned owner set under the worktree's absolute Git directory at
  `taskchain-task-manager/boards/<namespace-key>`. The key is the existing
  SHA-256 of the slash-relative board path. A partial set, two owner roots
  or an old board lock blocks writes. Card staging uses the external root
  and hard links require the same filesystem. Never move or remove the
  directory by hand. Removing the whole directory loses the routing signal.
- Section 11 acquires the common runtime mutation lock before namespace
  and board locks. The lease checks the worktree, activation and lock
  identity again before publication. Fresh writes require a drained
  runtime. Release and recorded recovery retain their own identity checks.
- A parked zone cannot stand in for manual receipts. Fresh writes with
  a manual zone remain unavailable. No command migrates existing boards
  or publishes an external adoption in this candidate.

An explicit refusal in the bound support record always wins.

| Route | Candidate operation |
| --- | --- |
| store.reserve-ids | Local monotonic reservations, including imported IDs |
| store.create | Top-level local card creation |
| store.claim | Local claim and resume |
| store.release | Release by the same owner and token |
| store.transition | Journaled workflow move, including guarded review |
| store.recover | Exact replay of a recorded move |
| Other Store, task, runtime and policy groups | No new permission from this matrix |

On Linux the Store hashes the running executable through the kernel's
/proc/self/exe handle. An inaccessible image, a different hash or an
unverified platform makes these writes unavailable. A version or pathname
does not establish identity. The board carries the accepted source commit,
tree, image digest, tested profiles, route results and review binding.
Claim requires a release route and a fresh transition requires recovery.

The candidate tests exercise a real CLI against synthetic local boards.
Their fixture support records are test inputs. Before rollout the owner
must independently check the exact executable, native report, all route
and alias results, independent review and cutover acknowledgement.
Public activation and revision remain closed. This change installs no
binary and grants no operational approval.
