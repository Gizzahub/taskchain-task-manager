# Board drain

Process a fixed set of cards to the end without asking between cards, then
verify the combined result once and report every decision together. Use this
mode only when the host explicitly declares it for this run. The default rules
for a [single item or approved waves](execution.md) are unchanged. The
[goal evaluation](evaluation.md) also applies.

## Require the declaration

Take each value from the host. Never infer one from a card or an old report.

| Value | Content |
|---|---|
| Scope | Boards and the card list frozen at the start |
| Card check | Minimum check that accepts one card as processed |
| Integration unit | Cards integrated and reverted together |
| Required checks | Checks and independent review the target demands |
| Final verification | Command to run on the last candidate |
| Limits | Attempts per card and the total budget |
| Permissions | Which of board change, commit, push and integration are allowed |

Do not start without scope, card check, required checks, final verification
and limits. "None" is a valid value for required checks or final verification
only when the host states it. Without an integration unit or a permission,
skip only the actions that need it. Report every missing value.

Set aside one final verification from the total budget before the first card.

## Process the cards

1. Group and order the frozen list with the
   [planning skill](../../task-manager-planning/SKILL.md). Run only a grouping
   that passes `taskchain-task-manager task batch-check` and whose `reviewUnits`
   were confirmed by someone other than its author. Check again right before
   execution and on resume, and move cards closed since then to `excluded`. If
   the command is unavailable, report the missing capability and do not start.
2. When a card fails or needs a user decision, record the reason and exclude
   that card and its dependents. Continue with every other card, across group
   boundaries. A dependent that never started consumes no attempt.
3. Do not ask whether to continue between cards. Make technical decisions and
   record the grounds. Collect product scope and permission questions as
   decision items.
4. Record newly found problems with the
   [intake skill](../../task-manager-intake/SKILL.md). Do not add them to this run.
5. Stop processing when no card is eligible, the budget outside the reserved
   share is spent, or the user stops the run.

Stop the whole run and report at once, instead of excluding one card, when:

- the approved scope, run ownership or board state disagrees with the record.
  If only one card's content changed, exclude that card and its dependents;
- data loss, secret exposure or damage to shared history is possible; or
- a baseline shared by several cards is broken, so later results are unreliable.

## Verify

A card check lets the run move to the next card. It does not approve integration.

Name the owners of implementation, verification and integration when delegating.
Pass the required checks and [independent review](review.md) for each unit
before integrating it. If the candidate or target changes, confirm
[review coverage](review.md#when-the-candidate-or-target-moves) again.
Reduce the number of runs by declaring wider units.
Never skip a required check or move it after integration, even when the final
verification repeats the same command.

When no card is left to process, fix the candidate commit and run the final
verification once. Reuse a pass only for the same command, commit and
environment. Run it from the reserved share even when the rest of the budget
is spent. After a user stop or a whole-run stop, do not run it. Report anything
not run as not run, never as passed.

If the final verification fails:

1. Keep the failed result and find the card that caused it.
2. Repair that card if its own limit and the total budget allow. Otherwise
   leave it incomplete, and revert its change within the granted permissions
   or raise a decision item.
3. On the new candidate rerun the failed check and everything the repair can
   affect. If that range is unclear, rerun the whole final verification. If
   the budget cannot cover the rerun, report the new candidate as unverified.
4. If no cause is found, blame no card. Report the whole candidate as unverified.

A repair or a revert needs the same required checks and review before integration.

## Report once

Only whole-run stops are reported while the run is active. At the end give:

- **Completed**: card, integration commit and check evidence. State what changed
  in this run. A status lookup or repeated note does not deliver a pending card.
- **Incomplete**: card, criteria met, criteria left and the reason (failed,
  waiting on a prerequisite, budget spent or not run).
- **Decisions**: question, options, recommendation with grounds, affected
  cards and the condition to resume. Merge questions that one answer settles
  and list every affected card.
- **Found**: cards registered and candidates not registered.
- **Final verification**: passed, failed, not run or unverified, with the exact
  candidate. State it apart from the integration results.

Then give the goal result from the
[evaluation procedure](evaluation.md#select-the-next-outcome). A finished drain
does not mean that the goal was achieved. For cards with only some criteria met,
propose [residual work](../../task-manager-planning/SKILL.md#residual-work-from-partial-cards)
for the next run. Do not start it in this run.

## Resume

Restore the frozen list, spent attempts and budget, collected decisions,
candidates and integrated commits from the existing run evidence, including any
final verification result. Do not run an integrated card again, except to repair
it after a failed final verification. Before replaying an uncertain write,
compare it with the actual state. Exclude a card that something other than this
run changed after the freeze, along with its dependents, and raise it as a
decision item.

## Synthetic cases

Execution group 1 holds A, its dependent B and independent C. Group 2 holds
independent D and E. Each card is its own integration unit. The host declares
all values, two attempts per card and nine in total. One of the nine is reserved
for the final verification.

- **One failure.** A fails twice. Exclude B without charge and process C, D and
  E. Run the final verification once on the candidate holding C, D and E. In the
  approved-wave mode the same failure would stop before D.
- **Shared decision.** A and E both wait for the same permission. Finish C and D,
  then ask one question that lists A and E as affected and B as waiting on A.
- **Final verification fails.** D caused the failure. With one attempt left
  for D and enough overall budget for repair and verification, repair D, pass
  its required checks and rerun the failed check with the affected range.
  Report the first failure and the later pass. If either limit prevents this,
  leave D incomplete, revert within the granted permissions or raise a decision,
  and report the failed candidate and conditions for resume.
- **Budget spent.** A, B, C and D each pass on their second attempt, which spends
  the eight unreserved attempts before E starts. Report E as budget spent, then
  still run the final verification from the reserved share.
- **User stop.** The user stops the run after C. Do not start D, E or the final
  verification. Report all three as not run.
- **Resume.** The run was interrupted after A, B and C were integrated. Skip them,
  restore the spent attempts and collected decisions, and continue at D.
- **Missing value.** Required checks were not declared. Start no card and report
  the missing value.
