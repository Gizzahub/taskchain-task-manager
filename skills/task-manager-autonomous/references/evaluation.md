# Evaluate a delivery goal

Apply this procedure before selecting work, after each attempt and on resume.
Use the host's approved goal, existing board and execution evidence. Do not
create a second ledger or treat a plan as permission.

## Reconstruct the boundary

- Identify the goal revision, required outcomes, exclusions, repositories,
  target branches, permitted actions, owners, mandatory checks and limits.
  Verify integration and deployment permissions separately. An approval bound
  to one candidate cannot authorize another outside its scope.
- Recover consumed attempts from the host's budget and durable run history
  across the whole goal. Reconcile repeated observations by attempt identity.
  Count retries and blocked attempts, including interrupted attempts already
  admitted. A read-only status refresh is not another execution attempt.
- Apply the strictest applicable limits. Before dispatch, use the host's
  accounting mechanism to charge the attempt exactly once. Never start when
  the remaining allowance is zero. If a required limit, ownership or consumed
  amount cannot be established, stop affected work for reconciliation.
  Replanning, changing the candidate and resuming never replenish the budget.

## Reconcile a missing item on resume

Match the board and the full identifier, including its prefix. An empty work
view does not establish that a card was closed. Check the declared tracker,
then the target revision's history for a move, removal or successor. In Git,
search the full ID in the card contents as well as paths. Compare the last
card with the change that removed it. Report unresolved identity if the
evidence is ambiguous. Do not substitute another kind with the same number.

Resolve each implementation repository from the host's inventory or project
guidance. Check its target separately from the board revision. A missing
checkout in the current directory does not establish that the product is
unavailable. Before declaring a prerequisite missing, identify the instruction
that requires it and the failed lookup. Correct unsupported assumptions
without relaxing actual gates or repeating an ambiguous write.

## Evaluate evidence independently

For each required criterion record its key, expected observation, actual
observation, revision, evidence reference, verdict and smallest remaining gap.
A missing observation is unverified. A contradictory observation needs
resolution. Do not reuse results for different commands, inputs or revisions.

| Question | Required evidence |
|---|---|
| Was the work accepted? | Card criteria, applicable checks and required review on the candidate. Report the actual board zone separately. |
| Was it delivered? | Target-specific integration receipt, remote revision and required cleanup. A task branch push alone is insufficient. |
| Was the outcome achieved? | Every required observation, including connections between components and any required delivery evidence. |

Keep each check's actual result: passed, failed, not run, or unavailable.
Record an authorized exception separately with its scope. It can permit an
operation under host policy but cannot prove a missing observation. Never use
a closed card, empty queue or exhausted budget as success evidence.

## Select the next outcome

1. On cancellation admit no further work. Preserve the in-flight observation
   at the host's safe stopping boundary and report stopped.
2. If every required criterion is proven, report achieved and stop, even if
   optional improvements remain or the final attempt consumed the budget.
3. If a goal-wide limit is exhausted, report budget exhausted and unmet criteria.
   A declared [board drain](board-drain.md) first runs its reserved final verification.
4. Apply [queue stop rules](execution.md), or those of a declared board drain,
   before considering a new unit.
   If an authorized unit can advance the goal within those limits, continue.
   List blocked siblings separately. A units-only limit affects that unit alone.
5. Otherwise report decision required for outstanding user choices or blocked
   for missing evidence, dependencies, ownership or external conditions.
   For each gap give its owner and the event or evidence needed to resume.

## Synthetic acceptance case

Goal G requires a stored selection to reappear after reload. Two cards are
closed and a merge receipt exists. The storage check passed, the view check
failed and the reload check was never run. Report delivered if the target
receipt is complete, retain failed and not run separately, and keep G unmet.
If a repair is authorized and ready with budget left, continue. With no
remaining attempts, report budget exhausted. Only matching passing evidence
for the repaired revision can establish the required behavior.
