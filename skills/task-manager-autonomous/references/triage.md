# Triage a queue or a specific handoff

Read only the selected local board. Use the host's taxonomy, priority and
routing policy. For a classification request return the card ID, observed
state, next action, responsible actor, confidence, missing evidence and
proposed route. Record unknowns explicitly. Triage does not assign, move,
claim, dispatch or resolve work.

Use `taskchain-task-manager queue --dir BOARD --json` for a file board.
Read [classification](../../task-manager-intake/references/classification.md)
before choosing a route. A failed or unavailable queue leaves eligibility
unknown. A ready list, title or priority alone cannot authorize an attempt.

- Keep eligible implementations within the authorized scope. Check live claims,
  dependencies, allowed paths and the active [execution mode](execution.md).
- Report each `needsScope` entry to the owner. Keep its dependents waiting
  and continue independent eligible work within the declared mode.
- Inspect issue identity separately. An active P0 issue may appear in
  `agentRunnable`. Check its state and authorized next action before treating
  it as implementation. Preserve its original identity.
- For blocked or done work use [disposition](disposition.md). For review use
  [independent review](review.md). Keep manual follow-up outside the agent queue.

## Human or external action

Identify the responsible operator, action, expected outcome, allowed channel
and return evidence. Give the operator the minimum instructions and a safe
way to report the result. For a password change request only the outcome.
Keep secrets out of the handoff and evidence. On a reply, match the actor,
item, revision and outcome against the host's receipt and verification rules.
Report waiting for an absent receipt, rejected for an invalid one, or resolved
after valid evidence and required verification. Leave the item with the owner
when the board lacks a supported recording path.

## Decision

State the question, options, criteria, observed facts, assumptions and
consequences. Give the accountable person a recommendation and the evidence
that would change it. Record only an authorized choice with rationale and
effects in the declared decision record. If a choice or material evidence is
missing, report the owner and next action. Propose consequences separately.
A decision never starts implementation or changes a parent plan by itself.

## Issue

Use the declared priority filter. For an unqualified queue triage inspect
P0 issues first. Include other priorities only within the requested scope.
Confirm the current issue, existing linked work and evidence of the problem.
For an open issue requiring a new task, preview the single selection with
`taskchain-task-manager task issue-promote ISSUE-ID --dry-run --json`.
Promotion needs distinct write authority. Keep the issue in its own kind.

For an authorized fix, identify the cause, apply only the scoped remedy and
verify the original failure and required regressions. Report unresolved or
blocked when evidence is missing. For an authorized resolution, use the
declared writer's issue-resolution procedure. The local `task resolve`
command accepts an issue file and `fixed`, `duplicate`, `wontfix` or
`invalid`. Use `--by` with a verified TASK for a fix or another ISSUE for
a duplicate. Require a recorded decision for a policy rejection. Confirm
the recorded outcome and retain the original issue and references.
