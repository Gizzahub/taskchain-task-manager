# Audit a local board

Use only the repository, board, revision, schema and rules declared by the
host. Ask for missing inputs before classifying discrepancies. For a remote
tracker, return its declared route to the caller. Keep the audit read-only.

1. Record the source revision and board selector. Inspect an existing stable
   snapshot. If the board changes, qualify the results. Never stop writers,
   recover a lock or initialize runtime state as part of a report.
2. For a no-write audit, inspect the declared files directly or use
   `workspace-context` with the supplied manifest and explicit card IDs.
   Report gaps in coverage and consistency. Do not use a coordinated query,
   `list --dir` or `task maintenance plan` here. Even a preview may create a
   directory or take, release or recover a lock.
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
can authorize and apply a maintenance plan in a separate operation.
Never use a repair to advance a card or to clear a live claim.
