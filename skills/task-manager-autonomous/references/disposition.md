# Recovery and finalization

Select the requested operation and its exact scope. Use a single card unless
the host explicitly requests the separate board-wide operation below. Recheck its identity,
current state, owner, revision, authorized action and evidence before any
transition. Use only the declared host mechanism. A report-only request
never writes. If state changed or the operation result is uncertain,
reconcile with the host before proposing another attempt.

## Check a blocked card

Preserve the original observation, failure details, owner, worktree,
checkpoint and review evidence. A blocker alone proves neither failure nor
completion. Identify the smallest reversible recovery, its prerequisites,
responsible party and observable success condition. Check only the supplied
prerequisites against current evidence. Do not run the repair in this step.

For an external review blocker retain UTC review attempts, blocked-at,
last-executed-at, observed value, objective retry condition and earliest
retry-at. Name the person or external service responsible. An elapsed
deadline does not satisfy the condition. Never invent missing timestamps.

Return one result with evidence, the exact reason and the next host action:

- **waiting** when an identified prerequisite remains pending or the earliest
  permitted retry has not arrived. Specify the event to observe.
- **escalated** when authority, evidence ownership or a dependency is
  unavailable, required history is missing, or the recorded route is unclear.
  Follow the host escalation policy without assuming permission to contact
  anyone.
- **recovery-ready** only after all applicable prerequisites and time bounds
  are satisfied. Propose the recorded destination: todo for bounded repair,
  or review for completing evidence on an external review hold. Never infer
  review from a previous review attempt. The host controls the transition
  and a later authorized action performs any implementation.

## Assess a done card

Require a separate finalization request from the authorized host. An executor
cannot finalize its own work. Require the exact done card, authorized
disposition, current passing verification for the delivered candidate,
independent review verdict and matching delivery evidence. A documented,
authorized review waiver is a waiver, never a passing review. Missing,
partial, stale or self-reported verification cannot establish eligibility.

Only a delivery receipt matching the task, repository, candidate and target
can establish integration. Experiment and review receipts are diagnostic:
they cannot by themselves complete, finalize or block a product card.
Never finish a non-delivery run as delivery. Report intentionally retained
resources and reasons separately. Leave preservation and disposal to the
[lifecycle procedure](../../task-manager-lifecycle/SKILL.md).

Compare every open item with the original acceptance criteria. An unmet
requirement blocks closure. Route genuinely separate work only through the
host's follow-up policy, without broadening scope. Ask the existing host gate
to decide eligibility. Never substitute another archive or deletion path.

- **blocked**: preserve the card on refusal, insufficient authority or missing
  required evidence. Name the failed condition and the next host action.
- **follow-up-required**: identify separate work still requiring host routing.
  State the observed closure status independently. Do not replay closure to
  retry a follow-up.
- **finalized**: report only after the authorized host recording is confirmed
  and required follow-up routing is accounted for. Cite the resulting record,
  evidence, disposition and next action. A dry run cannot confirm a write.

## Board-wide finalization

Use only for a separate, explicit request covering the board's live done
cards. Preserve the host's declared finalization provider. Keep single-card
assessments, queue execution and board drains separate from this operation.
For a Task Manager writer, preview with
`taskchain-task-manager task done-finalize-all --dry-run --json`. The
command without `--dry-run` removes eligible groups. A preview never
authorizes removal.

1. Match the local source revision and live inventory to the host request.
   Check each candidate against the done-card criteria above. Preserve skip
   reasons and affected references. Treat an empty candidate list as a
   result for this snapshot only.
2. Return the eligible and skipped groups for review. Require separate
   authorization for the exact bulk write. Recheck the source and full set
   before the writer acts. Stop on drift, uncertain evidence or a changed
   provider. Never substitute repeated single-card commands.
3. Compare the writer's applied and skipped groups with the board and delivery
   evidence. On error or interruption, reconcile each group before any retry.
   Report confirmed removals, preserved cards, failed checks and unresolved
   outcomes separately. Absence alone does not prove finalization.

## Synthetic decisions

- The retry window opened yesterday but the upstream approval is absent.
  Wait. When verified approval arrives, propose review only if the recorded
  action is evidence completion. A repair returns to todo instead.
- A done card has a passing review and an experiment receipt. Keep it intact
  and request delivery evidence. An abandoned experiment remains separate.
- A required export is missing. Block closure even if a new issue could
  describe it. An optional additional format may follow the separate route.
- If the finalization response was lost, check the existing record first.
  Do not archive again or claim success based on a missing card.
