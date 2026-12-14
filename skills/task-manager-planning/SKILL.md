---
name: task-manager-planning
description: Turn scoped findings and cards into ordered, independently verifiable delivery units. Use to plan batches, analyze dependencies and isolate blocked work without executing it.
---

# Plan delivery units

Use a [discovery report](../task-manager-discovery/SKILL.md) or equivalent
caller-supplied evidence. Return a proposed plan only. Keep the existing board
as the source of task state. Do not claim work, write files, run card commands
or infer execution, integration or deployment permission.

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

## Return the plan

Address the proposal to the declared recipient. Give each unit a local label,
the applicable rule, grouping rationale and permitted mode (sequential or
parallel). Account for every input as scheduled once, excluded or unresolved.
For each unit give its objective, included keys and cards, exclusions, order,
dependencies, target, owner, risk, verification evidence required, recovery
boundary and stop conditions. Explain grouping and identify the first ready
unit. If none is ready, list the unresolved conditions without declaring the
goal complete. Keep technical recommendations separate from user decisions.

Before any later execution, the caller must recheck source, board, ownership,
budget and authorization. The [lifecycle skill](../task-manager-lifecycle/SKILL.md)
covers isolated execution. A plan alone grants no authority.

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
