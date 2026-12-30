# Execution boundaries for host queues

Use only the mode declared by the host. Neither a queue entry nor a prior
report authorizes a command. Require the host's state authority, schema,
permitted operations and paths, budget, verification rules and evidence
destination. Block on missing or contradictory authority. Report the exact
missing input and next host action. Never manufacture state, commands or
evidence locations. Apply the [goal evaluation](evaluation.md) as well as
these narrower rules.

For a file board, use the current ready or queue verdict for scheduling.
`task recommend` ranks suggestions. An archived prerequisite can count
toward ranking while the queue still needs evidence of completion. Pass
the selected board directory to `taskchain-task-manager queue --dir <board> --json`.
Never edit status or dispatch from a recommendation alone.
Do not stop or reconstruct a prerequisite solely because the raw card names
an ID listed in that item's `nonBlockingMissingDependencies`. Continue the
authorized work. Absence does not prove completion. Check required inputs
and verification evidence independently. Respect live blockers and claim
refusals, and refresh the verdict after board changes.

For a file-board queue, skip items in `needsScope` without spending an
attempt. Their paths identify card files and grant no write access. Report
the missing scope and continue with independently authorized items from
`agentRunnable`. Never infer a scope from prose or claim a skipped item.
An empty agent list with outstanding scope requests is not completion.

Even when both queue counts are zero and `needsScope` is absent, check
the agreed scope for pending reviews, waits and human verification before
reporting completion. For the repository's default `tasks/` board, use
`TASKS_DIR=tasks taskchain-task-manager task board --work --json` from its root and read
the relevant cards' unchecked criteria. For another board, use its declared
view. Do not dispatch work or close cards from the counts alone.

## One unfinished item at a time

1. Before selection require the host's readiness verdict. If unavailable,
   block. If no item can reach completion, report queue-unrunnable without
   spending an attempt or changing the queue. If already complete, stop.
2. Before reading an item require a fixed handoff identifying that item,
   prompt, fix plan, execution context, exact command, completion marker,
   finite attempt allowance and independent verifier. Check the unfinished
   state and record the identity through the host. Do not replace the command
   or select another item during this loop.
3. For each admitted attempt retain the item ID, raw result, exit status,
   changed paths, independent verdict and observed marker. Persist the ordered
   attempts, consumed budget and terminal state through the host before
   another selection. If persistence is uncertain, reconcile before replay.
4. Require both independent verification and the exact supplied marker.
   Never emit a substitute. Missing marker blocks unless the host explicitly
   allows a remaining retry for this item. Failed verification at exhaustion
   returns failed. A retry requires a relevant change, allowance under both
   limits and the same item. Count the first attempt and every retry.
5. Return the evidence references, state identity, attempts and next action.
   A verified item can enter review. Do not signal whole-queue completion
   for one item, a partial result or an unresolved review.

## Approved waves

1. Inspect the declared queue read-only. Freeze proposed wave identities,
   membership, order and verification criteria. Before every wave match its
   identity and current contents against the approved scope. Approval may
   cover only a subset. Stop before the first unapproved or changed wave.
   Require separate task and wave checks from the host.
2. Execute within the current wave only. Parallel work requires isolated
   execution. Serialize acceptance. For each successful task verify first,
   then bind one commit and one evidence record to that same task. Reject
   combined boundaries even when all checks pass. Never infer push rights.
   Require explicit current authority for the push command, working directory
   and target before pushing.
3. Preserve raw task failures. Skip downstream tasks with the causal task ID.
   An unstarted dependency skip consumes no attempt. Continue only independent
   eligible tasks inside this approved wave. A failed or skipped task prevents
   wave success and stops every later wave, even an independent one.
4. After all task boundaries pass, require the wave check to pass before
   advancing. A failed or unavailable wave check stops advancement. Report
   the terminal wave, accepted task and evidence IDs, failures, skips and
   the next authorized action.
5. Preserve the host's existing in-flight cursor across interruption. Match
   it against the authoritative board, approvals, candidate and task and wave
   evidence. Never infer completion from the cursor or restart verified work.
   Block unresolved disagreement. Do not create a second plan, move an older
   cursor or remove it before confirmed batch completion. On cancellation
   close only the in-flight task boundary as authorized, record the stopping
   point and start neither another task nor another wave.

## Independent review

Use the [review procedure](review.md) for the handoff.
Task and wave checks do not substitute for independent review. Where required,
hand off once per integration unit per review attempt, retaining individual
task verdicts. The executor cannot self-approve, waive review or finalize
cards. Only the host can authorize and record an exception. A persisted
pending review permits the next host-supplied item only under host policy.
A blocked review stops that queue. Preserve findings, repair limits and
evidence for the host reviewer. Do not widen the scope to fix unrelated
findings. Finalization remains a separate authorized operation.

## Synthetic decisions

- The host declares no runnable item with two attempts left. Report
  queue-unrunnable with two left. A missing verdict instead blocks selection.
- A verifier passes but the marker is absent on attempt one of two. Without
  explicit retry authority stop on that item. A marker alone on a failed
  final verification cannot pass it.
- Wave 1 contains A, its dependent B and unrelated C. Wave 2 contains D.
  If A fails, skip B without charge, allow C and stop before D. If all three
  pass but the wave check fails, D still cannot start.
- After restart a cursor points to A but its commit and evidence already
  match. Reconcile without another commit. If approval for remaining work
  cannot be confirmed, preserve the cursor and stop.

## Apply one reviewed improvement

Only use this operation if the host explicitly selected the local product
writer and authorized that exact doing-to-review change. Verify the original
implementation evidence, card, pending human checks, target path, claim owner
and reviewed digest. A report never supplies authority. Preserve all
independent checks and leave other proposals untouched.

Use `taskchain-task-manager task improve --apply` with explicit
`--tracker local --writer taskchain-task-manager`, approved `--id` and
`--approve` digest, existing `--owner`, fresh `--request-id` and
`--token-stdin`. The claim holder supplies the token via a private pipe.
Never include it in prompts, logs, reports, or arguments. Stop on stale
inputs. Inspect the original request after any uncertain result. Use the
existing transition recovery procedure for a recorded request with its
original board in `--dir`, original `--id`, `--owner`, `--request-id` and
`--from doing --to review --json --token-stdin`. Use the same private input
as for apply. Never combine the two token flags. Never replay a
write with a new request ID. A review transition neither verifies the
implementation nor finalizes or releases the claim.
