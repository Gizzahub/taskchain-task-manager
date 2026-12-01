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
