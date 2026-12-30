# Audit a local board

Use only the repository, board, revision, schema and rules declared by the
host. Ask for missing inputs before classifying discrepancies. For a remote
tracker, return its declared route to the caller. Keep the audit read-only.

Start with `taskchain-task-manager task discover --tracker unknown --json`
when investigating adoption. Top-level names only suggest where to look.
Resolve the declared tracker and writer separately for each repository. For
external tools such as Jira, TaskChain or Beads use their owner’s workflow.
With no board, report in conversation. Never initialize a board for an audit.

1. Record the source revision and board selector. Inspect an existing stable
   snapshot. If the board changes, qualify the results. Never stop writers,
   recover a lock or initialize runtime state as part of a report.
2. For a confirmed local board use `taskchain-task-manager task diagnose --tracker local --json`.
   Check coverage before interpreting findings. A successful run reports
   observations, not authorization or proof of completion. On older clients inspect the declared files directly or use
   `workspace-context` with the supplied manifest and explicit card IDs.
   Compare the paths counted by the diagnostic with the owner's card scope.
   If a report or handoff falls outside that scope, record the coverage
   mismatch separately. Do not classify it as a malformed card or change it.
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

## Interpret the remaining work

For each candidate apply [next-action classification](classification.md).
Check the actual remaining action against the owner, not keywords. Distinguish
building an alarm from observing it, and a password form from a password change.
Keep drill, observation, decision and human follow-up with their declared owners.
A missing destination is a gap. Never create directories to fill it.

Compare the implementation evidence and the host's required checks by stage.
If only human verification remains after development, propose review with the
open criteria intact. For pending CI retain the job reference, candidate and
resume condition. Do not schedule another run just to change a card state.
A repeated binding may be intentional. Compare inputs and stages before
calling it redundant. Classify unchecked residuals separately and retain
links to the original work. Return the evidence, uncertainty and suggested
next action without moving any card.

## Propose improvements

Use `taskchain-task-manager task improve-guided --interactive` for a new
selection, or `taskchain-task-manager task improve --json` with the declared
tracker and writer. The optional task-improve and task-improve-guided flows
read TASKCHAIN_TRACKER and TASKCHAIN_WRITER in the target repository. Keep
the settings scoped to that invocation. A directory name cannot choose them.

For a new adoption, present the board location, writer and handling of human
actions, checks, monitors and drills. With explicit adoption authority use
the product's separate init operation for the chosen empty destination, then
discover again. Do not set policy from a suggestion or overwrite a board.
For an existing board show each item's path, findings and recommendation.
Keep owner decisions outside the proposed execution batch. Check each
review candidate against the implementation evidence and original open
criteria. Report the proposed target and digest for each selected item.
Stop here. A guided choice or a successful batch check is not write permission.
