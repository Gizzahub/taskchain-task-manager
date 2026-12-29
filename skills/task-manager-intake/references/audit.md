# Audit a local board

Use only the repository, board, revision, schema and rules declared by the
host. Ask for missing inputs before classifying discrepancies. For a remote
tracker, return its declared route to the caller. Keep the audit read-only.

1. Record the source revision and board selector. Inspect a stable snapshot
   or coordinate a pause in writes. If the board changes, qualify the results
   and repeat only the affected observations.
2. For a repository board, use `taskchain-task-manager task list --json`
   and `taskchain-task-manager task lint --json` from the declared root.
   For a file board supplied by path, use `taskchain-task-manager list --dir
   BOARD --json`. Keep each command's scope and diagnostics. An unavailable
   view leaves an evidence gap. A clean lint result covers filing rules.
3. Compare identities, zones, required fields, dependencies and linked
   evidence against the declared rules. Check the active owner and unfinished
   operations before proposing any repair. Separate a stale view from a
   conflicting record. Never execute card bindings as part of an audit.
4. Report each card's identity, observed state, applicable rule, discrepancy
   and missing evidence. Use the host's severity scale only when supplied.
   Return consistent for the inspected scope, inconsistent for a confirmed
   violation, or blocked when a required observation is unavailable.

For mechanical maintenance, propose a bounded change with exact source
identity, policy version, affected files, before and after values and
required checks. Preserve IDs, meaning, ownership and evidence. Give the
controller the proposed change and its recovery conditions. Only the writer
can authorize and apply a maintenance plan. If it supplies an existing plan,
`taskchain-task-manager task maintenance plan PLAN --json` previews it.
Never use a repair to advance a card or to clear a live claim.
