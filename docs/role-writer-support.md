# File-role writer support

This is the candidate coverage matrix for completed local Git boards with a
v1 role, no modules, no remote claim lease and no shared, storage or bundle
protocol. Fresh writes require section 9 without section 11 and a policy
without a manual zone. A parked zone cannot stand in for manual receipts.
Section 10 requires engine state outside the board. The current owner files
are inside it. Section 11 requires a verified outer runtime lease. Neither
profile can authorize fresh writes here, even with an allow record.
Exact recorded requests and release retain their separate identity checks.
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
