# Criterion evidence

`task criterion-plan` lists unchecked machine criteria from a full Git commit.
A caller can pass `--digest` to select a single criterion. The plan gives the
canonical card ID, Git tree, and criterion digest. A separately trusted runner
may use that selection to produce a result. Planning and verification leave the
working tree and board unchanged.

## Signed result

The runner signs a [DSSE envelope](https://github.com/dsse-lf/dsse/blob/master/envelope.md)
with payload type `application/vnd.taskchain.criterion-result.v1+json` and one
Ed25519 signature. The payload keys are:

| Key | Value |
| --- | --- |
| `version` | Integer `1` |
| `repository` | Stable ID in the verifier's trusted repository namespace |
| `commit`, `tree` | Full Git commit and tree OIDs from the plan |
| `cardId`, `criterionDigest` | Canonical card ID and selected SHA-256 digest |
| `runner`, `runId` | Trusted runner ID and a nonempty run identifier |
| `platform` | Actual result platform in `GOOS/GOARCH` form |
| `status` | `pass`, `fail`, `not-run`, or `skipped` |

Trusted signing code must derive the result from the run. Candidate-controlled
code must have no access to the signing key or the signing operation. Report an
unexecuted criterion as `not-run`, a platform or framework skip as `skipped`,
and an executed failure as `fail`. Supply the public key using trusted
configuration outside the candidate source and receipt. The optional DSSE
`keyid` does not select a trusted key. Unrecognized DSSE envelope fields are
ignored. The versioned result payload rejects unrecognized fields.

## Verification

From the target repository, provide the expected repository, runner, and required
platform from trusted configuration. Provide the requested commit, card, and
criterion digest independently of the receipt.

```sh
taskchain-task-manager task criterion-verify \
  --receipt result.dsse.json --key trusted-runner.pub.pem \
  --repository example/project --runner example-ci --platform linux/arm64 \
  --commit "$commit" --card TASK-007 --digest "$digest"
```

The key must be an Ed25519 PKIX public key in PEM form. The command checks the
signature, matches the expected target, and resolves the unchecked criterion
again from the committed card. A matching result prints one JSON object including
`status`, `accepted`, and `receiptSha256`. Only an accepted pass exits zero.
A matching failure, skipped result, or unexecuted result still prints its exact
status and exits nonzero. Invalid signatures and mismatched evidence are rejected
with a diagnostic on stderr. Any later board transition remains the caller's
responsibility.

## Execution record

`task criterion-bind` accepts one execution record that a runner already
produced for one unchecked machine criterion. It does not run a command, does
not require a signing key, and does not change the card. Supply the expected
repository, runner, platform, commit, card, and digest independently of the
file. Signing remains the path for a signed result exchange.

The record is version 1 JSON. It repeats the plan's repository, commit, tree,
card ID, criterion digest, runner, and platform, and adds `runId`, `finished`
(RFC3339), `worktree` (`clean` or `dirty`), `executed`, `exitCode` (a number or
null), and `disposition` (`not-run`, `skipped`, or empty). A caller-supplied
status is not a field.

The product derives the status. An unexecuted record with a null exit and
disposition `not-run` or `skipped` keeps that status. An executed record with
an empty disposition is `pass` only when the exit code is 0, and `fail`
otherwise. Any other combination is rejected. A record is also rejected when
its commit, tree, card, or digest does not identify the named unchecked
criterion, when `finished` is not strictly after that commit, or when the
worktree was dirty. Those checks reuse the snapshot commit identity and the
gate evidence time and worktree rule. They do not accept a gate receipt and
do not re-execute checked bindings.

Only an accepted pass exits zero. A matching failure, skip, or unexecuted
result prints its status and exits nonzero. A later board transition remains
the caller's responsibility.

```sh
taskchain-task-manager task criterion-bind \
  --record execution.json \
  --repository example/project --runner example-ci --platform linux/arm64 \
  --commit "$commit" --card TASK-007 --digest "$digest"
```

## Publishing a pytest result

Use an approved workflow that selects the criterion from the pinned checkout
before invocation. The protected supervisor selects the authorized invocation,
records its actual platform and process result, and associates the pytest
`--junitxml` output with that invocation. It writes an observation with
`version`, `repository`, `commit`, `tree`, `cardId`, `criterionDigest`,
`runner`, and `runId` as defined above, plus `platform`, `exitCode`, and
`junitSha256`. Use a null exit code if there is no pytest result, and record the
SHA-256 of the report bytes when present. Omit the digest when there is no
report. Transfer the observation and report in the same authenticated run.
Candidate code must not control command selection, the supervisor's report
channel, the signing request, or the signing key. A digest binds bytes to an
observation and does not authenticate who produced those bytes.

In the isolated signing step, from a trusted repository checkout containing
the selected commit, use:

```sh
taskchain-task-manager task criterion-attest-pytest \
  --observation observation.json --junit report.xml --signing-key runner.pkcs8.pem
```

The private key is an Ed25519 PKCS #8 PEM supplied by the signing environment.
Omit `--junit` when the supervisor did not receive a report. The emitter
re-resolves the selected criterion and checks the JUnit digest. Pytest exit
zero requires a nonempty, consistent report and yields a pass only when no
case was skipped. Test failure and the pytest warning limit yield failure.
Interruption, no collection, and invocations without a usable pytest result
yield `not-run`. Malformed or contradictory result evidence is refused.
Store the signed JSON output with the originating run. The verifier still
requires independent expected repository, runner, platform and criterion values.

## Capturing a pytest observation

The protected workflow supplies a version-1 request with the repository,
commit, tree, card ID, criterion digest, runner, run ID and required platform
fields described above. It also supplies `timeoutSeconds` (1–3600) and the
approved command as an `argv` array. The executable is an absolute path
provided by the worker. Include `"--junitxml", "{junit}"` exactly once.
For example, with an approved `uv` installation:

```json
["/opt/tools/uv", "run", "--locked", "pytest", "--junitxml", "{junit}", "tests/test_example.py"]
```

The workflow must bind that invocation to the selected criterion before it
creates the request. It must restrict the repository revisions and artifact
sources eligible for signing. Run the command in a disposable, credential-free
worker. The tracked snapshot gives reproducible files but does not sandbox
Python code. Use a worker boundary that protects the supervisor and artifact
channel from the workload. Install tools and dependencies through the trusted
worker configuration. The subprocess receives PATH, scratch HOME and TMPDIR,
and a Git discovery ceiling to keep incidental Git commands out of the
supervisor's checkout.

```sh
taskchain-task-manager task criterion-run-pytest \
  --approved-request approved-request.json > observation-bundle.json
```

The supervisor checks the exact committed criterion and actual worker platform,
then invokes the approved argv in a tracked snapshot and captures a bounded
report. It never derives argv from the card. The command is supported on Unix
workers with process groups. A deadline or cancellation ends the process group
and produces an observation without a pytest exit code. Process output goes to
stderr. A successful command writes a bundle to stdout, including for a valid
failed, skipped, or unexecuted result. Contradictory or unusable input is an
error and does not produce a bundle.

Transport the bundle as an authenticated artifact from the approved run.
In the separate signing environment, use
`criterion-attest-pytest --bundle observation-bundle.json --signing-key runner.pkcs8.pem`.
The signer rechecks the selected criterion, report digest and verdict.
