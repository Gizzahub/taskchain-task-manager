---
name: task-manager-planning
description: Turn scoped findings and cards into ordered, independently verifiable delivery units. Use to plan batches, analyze dependencies and isolate blocked work without executing it.
---

# Plan delivery units

Use a [discovery report](../task-manager-discovery/SKILL.md) or equivalent
caller-supplied evidence. Return a proposed plan only. Keep the existing board
as the source of task state. Do not claim work, write files, run card commands
or infer execution, integration or deployment permission.

## Select and order work

1. Preserve the goal, exclusions, target revisions, acceptance sources, card
   references and evidence. If the target changed, request a fresh observation
   for affected rows. Collapse duplicate outcomes while retaining every reference.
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
and rollback point. C depends on D, D on C, E on D. F is an independent
ready correction to an export label.

Expected plan:

- First unit, A then B. Verify reopening the original receipt after reload
  without another write. Stop if the store contract differs from r7.
- Independent unit F. Verify the exported label. No dependency on C or D.
- Block C and D on their cycle and E on D. Resolve the dependency contract
  before scheduling any of the three. Do not silently remove an edge.

If B moves to a separate repository, split A and B, keep their order and
require the reopening check after both integrations.
