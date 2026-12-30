---
name: task-manager-planning
description: Turn scoped findings and cards into ordered, independently verifiable delivery units. Use to propose a successor plan for an eligible card, plan batches, analyze dependencies and isolate blocked work without executing it.
---

# Plan delivery units

Use a [discovery report](../task-manager-discovery/SKILL.md) or equivalent
caller-supplied evidence. Return a proposed plan only. Keep the existing board
as the source of task state. Do not claim work, write files, run card commands
or infer execution, integration or deployment permission.

## Optional successor plan for one todo

Use this separate path for a request to replace a source todo with a plan.
Ordinary grouping preserves the cards and needs no replacement. Never treat
a large estimate as permission to split a card. If replacement is blocked,
do not simulate it through ordinary grouping.

Before designing units, require all of the following:

- The host supplies the current todo, scope, schema and admission evidence.
  The source explicitly declares `decomposable: true`.
- The host explicitly requests decomposition of that particular todo.
- The host assigned this role as independent judge. Neither the source
  author nor its executor may act as judge. Do not self-appoint.
- The source has no incoming or outgoing dependency edges. Unknown reverse
  references or stale evidence block the proposal. Do not migrate edges.

Propose exactly one successor plan with `title`, `type`, `priority`, `scope`,
`target-date` and `extractable`. Use `## Goal` for the goal and explicit
plan-level criteria, and `## Proposed Child Units` for the bounded units.
For each unit supply `title`, `outcome`, `allowed-paths`, `verification` and
`source-criteria`. Keep each unit independently executable within the source
scope. Do not introduce dependency edges.

Account for each source completion criterion exactly once across child units
and explicit plan-level criteria. Reject omissions, double assignments,
out-of-scope work, unexecutable units and nonempty follow-ups. Report the
specific reason and next host action on refusal. On success return only the
semantic proposal for an atomic todo-to-superseded transition and successor
creation by the controller. Leave identifiers, storage paths, parent and child
links, counts, progress, supersession metadata, hashes and receipts entirely
to that controller. Do not emit placeholders. Stop before scheduling or writing.

### Coverage example

For an admitted edge-free todo requiring CSV export (R1), JSON export (R2)
and matching row counts (R3), assign R1 and R2 to separate format units.
Keep the cross-format R3 check in the plan goal. Omitting R3 or assigning it
again to a child blocks the proposal. A reverse dependency or a judge who
authored the todo blocks design even if the proposed coverage looks complete.

## Establish authority before grouping

Identify the host's item schema, dependency rule, grouping constraints and
proposal recipient. Cite the declaration or supplied rule for each decision.
An explicit rule allowing independent items is sufficient. Silence is not.
If a rule is missing, report the affected scope as blocked and ask its owner
for that rule. Do not infer edges or compatibility from titles, paths or prose.

Keep each original key in its declared namespace. Before graph construction,
isolate duplicate keys and ambiguous references, including their dependents.
Report both sources and the resolution needed. Never invent a replacement ID
or silently choose one match. Local finding labels remain distinct from cards.

## Select and order work

Apply the [execution eligibility rules](../task-manager-intake/references/classification.md).
Separate human and external dependencies from the proposed agent queue.

1. Preserve the goal, exclusions, target revisions, acceptance sources, card
   references and evidence. If the target changed, request a fresh observation
   for affected rows. Summarize overlapping outcomes without merging card identities.
2. Consider partial and missing outcomes. Keep satisfied and out-of-scope rows
   out of the queue. Separate unknowns, conflicting instructions and ambiguous
   cards into bounded investigations or decisions. Never assume a missing
   prerequisite was met. Link the evidence for completed prerequisites.
3. Draw edges from prerequisite to dependent. Use board-reported readiness
   and existing dependency information. Mark missing references, external
   blockers and unresolved decisions. Identify cycles (including self-loops)
   and propagate blocks to downstream dependents. Show the blocking chain
   and the observation or decision that releases it.
4. Topologically order the remaining graph. Among eligible peers prioritize
   required outcomes that unlock others, then use stable keys to break ties.
   Distinguish ready now from conditional on an earlier unit. If board status
   is unavailable, label readiness provisional. A proposal cannot override
   a board block, claim or host restriction.

When the board and implementation live apart, name the board revision and
the implementation target used for each finding. Check the host's repository
mapping before reporting missing code. Distinguish an existing check awaiting
a result from missing implementation. A card-only preflight cannot establish
dependency readiness. Use the board's dependency-aware view for that question.

## Group by acceptance

Check compatibility across the entire proposed unit, including constraints
between nonadjacent members. For mutually exclusive alternatives, report a
conflict, its owner and the condition for resolution. Leave both alternatives
and their dependents unscheduled. A prohibition on parallel execution alone
allows sequential grouping only when the host permits it and defines a safe
order. Otherwise keep separate units and state the scheduling restriction.
Continue with unaffected items.

Combine compatible steps that deliver one user outcome and share verification.
Keep internal prerequisites in order. Split across repositories, integration
targets, permission or recovery boundaries and mandatory host limits. For a
split flow retain an explicit end-to-end check after the last dependency.
Recheck the grouped graph for cycles and split any grouping that introduces
one. Reserve parallel suggestions for disjoint changes and resources.

Use time as a budget only. Respect the supplied attempt limit and identify
what remains beyond it. Never reset spent budget when replanning. Choose
the smallest sufficient checks for the risk while preserving required gates.
For each new criterion, [select the evidence](../task-manager-intake/references/classification.md)
and identify who can obtain it. Carry existing approval requirements forward.

## Return the plan

Address the proposal to the declared recipient. Give each unit a local label,
the applicable rule, grouping rationale and permitted mode (sequential or
parallel). Account for every input as scheduled once, excluded or unresolved.
For each unit give its objective, included keys and cards, exclusions, order,
dependencies, target, owner, risk, verification evidence required, recovery
boundary and stop conditions. Explain grouping and identify the first ready
unit. If none is ready, list the unresolved conditions without declaring the
goal complete. Keep technical recommendations separate from user decisions.

For a TaskChain board, return the grouping as a
[batch proposal](https://github.com/Gizzahub/taskchain-task-manager/blob/develop/docs/batch-check.md)
in the response. The planner does not create a file. A caller authorized to
write a temporary file and run the installed checker can save the proposal
outside the board and run `taskchain-task-manager task batch-check FILE --json`
from the board root. If permission, the command or a result for this proposal
is missing, report the structure as unchecked. Never infer a pass.

Use the caller's result to fix reported violations or move affected cards to
`unresolved`. A revised proposal needs a fresh check. Exit 0 proves structure
only. Pass each `reviewUnits` item to a reviewer who did not write the proposal.

Before any later execution, the caller must recheck source, board, ownership,
budget and authorization. The [lifecycle skill](../task-manager-lifecycle/SKILL.md)
covers isolated execution. A plan alone grants no authority.

## Residual work from partial cards

Use this path when a card meets only some of its completion criteria. It does
not relax the conditions of the successor path above. Return a proposal only.
The authorized board writer creates cards and changes the source card.

1. If the card waits only for a decision or an external result and its scope is
   unchanged, propose resuming it. Create nothing new.
2. Classify every criterion of the source as met, unmet or unverified. Keep the
   evidence for met criteria on the source. Treat unverified as remaining work.
3. For each remaining criterion search the existing cards first. If an open card
   already covers it, link to that card. Otherwise assign it to one new card.
   Each criterion appears exactly once, and each new card names its source card
   and criterion.
4. Combine remaining criteria from several sources only under the rules in
   [Group by acceptance](#group-by-acceptance). Keep them apart when dependencies,
   repository, integration target, permission or recovery boundary differ.
5. Name the dependents that need a remaining criterion, and propose moving their
   dependency to the card that now holds it.
6. Return `residual` and `newCards` in the response. Use `satisfied` for met
   criteria, `linked` for existing cards and `assigned` for new cards.
   The same caller permissions and unchecked-result rules above apply to
   temporary files and `task batch-check`. Require independent review of each
   `reviewUnits` item. Leave uncertain links and groupings unresolved.
   The authorized caller must recheck the final proposal immediately before
   registration. The planner neither runs the check nor registers cards.

The source keeps its met criteria, their evidence and the destination of each
moved criterion. Never mark a moved criterion as met. New cards belong to a
later run and add nothing to the scope or budget of the current one.

### Residual examples

Card P has criteria P1 (save the receipt, met), P2 (show a save error) and
P3 (reopen after reload). Card Q has Q1 (list exports, met) and Q2 (show an
export error). All changes share one repository and boundary unless stated.

- **Combine.** One error banner satisfies P2 and Q2. Assign both to new card
  `error-banner` with its shared acceptance and a quote from P and from Q. Assign
  P3 to `reopen`. P1 and Q1 stay satisfied with their evidence. All five
  criteria are placed once.
- **Split.** Q belongs to another repository. Assign P2 and Q2 to two new cards.
  Assign P3 to `reopen` exactly once. One shared card for P2 and Q2 fails
  the check with `boundary-mixed`.
- **Link.** Open card R already requires reopening after reload. Link P3 to R
  and create no card for it.
- **Wrong link.** P3 is linked to open card S, which only renames the reload
  button. The check passes because S exists and is open. The reviewer reads S,
  rejects the link, and P3 goes to a new card.

## Synthetic example

A declared board at r7 has ready A (connect the receipt store) and B (restore
the view after reload) depending on A. Both share a repository, permissions
and rollback point. The board owner requests a proposal, declares unique
card IDs and prerequisite-first edges, and permits sequential grouping within
a shared acceptance and recovery boundary. C depends on D, D on C, E on D. F is an independent
ready correction to an export label.

Expected plan:

- Unit 1, A then B in sequence. Verify reopening the original receipt after reload
  without another write. Stop if the store contract differs from r7.
- Unit 2, F alone. Verify the exported label. No dependency on C or D.
- Block C and D on their cycle and E on D. Resolve the dependency contract
  before scheduling any of the three. Do not silently remove an edge.

If B moves to a separate repository, split A and B, keep their order and
require the reopening check after both integrations.

### Independent variations

Apply each change separately. In every case leave board contents untouched.

- The owner declares A and B mutually exclusive. Report that conflict to the
  owner, leave both ungrouped until the owner resolves it, and keep F ready.
- Replace C's edge to D with a reference to missing X. D still needs C and E
  needs D. Isolate X → C → D → E and retain the A/B unit and F.
- Supply similar titles for A and B without dependency rules for their scope.
  Request the missing rule. Do not assume either ordering or independence.
- Two different records claim A in the same namespace. Identify both records,
  withhold B because its reference is ambiguous, and keep F independent.
