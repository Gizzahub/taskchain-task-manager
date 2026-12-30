# Classify the next action

Ask what concrete action remains, who can perform it, and what result would
end it. Use the owner's declared process. Classify before searching for a
matching record in that process. A missing destination is a routing gap to
report, not permission to open an implementation card.

| Classification | Next action | Destination |
|---|---|---|
| `work` | Deliver a bounded change, investigation or repair | Task with a checkable outcome |
| `monitor` | Observe a window or repeat a measurement | Monitor with owner, interval, evidence and end condition |
| `drill` | Repeat an operational exercise | Drill with runbook, prerequisites, schedule and actual results |
| `human` | Person must act, e.g. change their password | Human action or supported manual lane. Never collect the password |
| `verification` | Person must inspect a result | Verification checklist or review criterion on the existing work |
| `decision` | Choose a policy or accept a tradeoff | Decision by the responsible person |
| `wait` | Await an existing request or prerequisite | Wait on the original work with owner, reference and resume condition |

Do not classify by keywords. Implementing a monitor or fixing a password
screen is bounded work. For mixed requests, keep the actionable part and
link independent follow-up to its owner. A record does not schedule an
observation or authorize an exercise. A finding may lead to a separate repair.

For an observation, record the signal, baseline, owner, observation window,
threshold and end condition. For a drill, keep the scenario, safety limits,
runbook, operator and actual exercise result together. For a manual check,
name the observable result and the person who can confirm it. Link a verified
defect to its own repair. Keep the recurring procedure and each observation
with their declared owner. A pending CI job stays with the current candidate
and job ID. A request for a password change stays with the person.

For mixed work, keep the implementation on its card. Route the observation
window to the monitor owner or the scheduled exercise to the drill owner.
Keep manual acceptance on the implementation and link the separate record
when one exists. Do not create a second implementation task for the wait.
A human assignment (including a legacy `exec-tier: human`) excludes
automatic selection even if the card also names an agent.

For a board exposing the Task Manager queue, select implementations only
from `agentRunnable`. The full `runnable` list includes human work.
Honor narrower host rules, claims, holds and required waits. A missing or
invalid eligibility result cannot grant execution. Never derive permission
from a title or unchecked human verification criterion. Preserve human
dependencies in plans. Recheck eligibility before dispatch.

## Choose evidence for new completion criteria

Name the observable result and the smallest evidence that establishes it.
Combine the following when a criterion makes several claims.

- For a file, code or CLI property, use a repeatable check supported by the
  host. A file's presence establishes only that it exists.
- For design, wording or a procedure, identify the rule and examples an
  independent reviewer should compare with the change. Use an independent
  agent where the host permits it. Record the reviewed revision and verdict.
- For runtime behavior, require a scenario result or CI job log covering
  that behavior on the relevant revision. For example, after interruption
  with two of three attempts spent, show that resume submits no integrated
  work again and retains one attempt. A walkthrough covers the instructions
  only. Keep failed, unrun and missing evidence distinct.
- Reserve new human checks for a decision, permission or observation that
  requires a person. Name who must do what and what would settle it.

Preserve existing human criteria and mandatory gates. Use only verification
forms supported by the board. If it cannot express a check, describe the
needed evidence and report the gap. Never invent a verification tag, mark
the criterion met or default it to human review because tooling is missing.
