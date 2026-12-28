# Judgment Pack Runner

An open-source, local Jobs runner for [Judgment Packs](https://github.com/Judgment-Pack/judgment-pack-spec),
published at [Judgment-Pack/judgment-pack-runner](https://github.com/Judgment-Pack/judgment-pack-runner)
under the [Apache License 2.0](LICENSE).

Runner turns a reviewed pack snapshot into a durable job: check a release, submit
facts and evidence availability, run the pinned evaluator, and retain the result
and audit history. It also stores on-demand job and run briefs. All job artifacts
remain on the local filesystem, with SQLite holding the queue and records.

**A single-owner local Jobs runner.** Runner supports durable local
schedules, stable JSON file changes, authenticated events, Google Cloud Scheduler
delivery and unattended Gateway operation mappings. AWS/Azure adapters, external
actions, graph execution, shared-user permissions and AI agent loops are not implemented. Closing a browser does not stop work;
Desk and its runner companion must stay running on the host. Runner can also run on its own, as a
long-running [service](#service-mode) whose control API holds every request to the owner bearer or
to a caller's signed identity token.

## Repository responsibilities

| Repository | Responsibility |
| --- | --- |
| [Specification](https://github.com/Judgment-Pack/judgment-pack-spec) | Pack format and JPS semantics. |
| [Runtime](https://github.com/Judgment-Pack/judgment-pack-runtime) | Pack validation, test evaluation, decisions and audit records. |
| **Runner** | Frozen releases, schedules, file observation, authenticated occurrences, durable queue, execution, input snapshots, history and saved job/run briefs. |
| [Desk](https://github.com/Judgment-Pack/judgment-pack-desk) | Jobs UI, authenticated proxy, source selection and explicit AI brief generation. |
| [Gateway](https://github.com/Judgment-Pack/judgment-pack-gateway) | Optional connected-source acquisition, such as a selected Google Drive JSON file, through Desk. |

Runner contacts installation-authorized Gateway operation endpoints and Google
Pub/Sub using explicit local ADC credentials. Manual inputs and local JSON uploads
need no Gateway. Google Drive supplies input bytes through Desk;
it is not an artifact store. Runner uses Runtime's public CLI rather than embedding
a second evaluator.

## Compatibility and versions

The initial local pilot was verified with these source revisions:

| Component | Verified revision |
| --- | --- |
| Desk | [`e36244e`](https://github.com/Judgment-Pack/judgment-pack-desk/commit/e36244eb172a69b84175ca85c85150eaaa5aec82) |
| Runtime | [`6842494`](https://github.com/Judgment-Pack/judgment-pack-runtime/commit/6842494ff0492c4f1a3bd185451d7d9c21a8e97e) |
| Gateway, for connected inputs | [`v0.3.1`](https://github.com/Judgment-Pack/judgment-pack-gateway/releases/tag/v0.3.1), as pinned by Desk |

CI tests Runner with Runtime and Gateway built from source, at the commits
[build-pinned.sh](scripts/checks/build-pinned.sh) pins (Gateway v0.23.0 since #192). The [notes](docs/releases/) of a release of this
repository say what that release was tested with.

These are a reproducible baseline, not a promise that every earlier release supports
the Jobs contract. Build matching Desk and Runtime revisions when using this pilot.
Runner's companion protocol is `jobs/1`; its HTTP contract is in [openapi.json](openapi.json).
Repository release versions, a pack's `version`, and its JPS `specVersion` are separate.
GitHub topic tags describe the repository; they do not indicate release compatibility.

## Build and run

Requires Go 1.25+ and Linux, macOS or FreeBSD (the single-dispatcher lock is currently
implemented on these hosts). SQLite is embedded via `modernc.org/sqlite`; no database
server or CGO is required.

```sh
git clone https://github.com/Judgment-Pack/judgment-pack-runner.git
cd judgment-pack-runner
go build -trimpath -o bin/jpack-runner ./cmd/jpack-runner
/path/to/jpack-desk --runner "$PWD/bin/jpack-runner" --jpack /absolute/path/to/jpack /path/to/project
```

A repository release carries the built programs for Linux and macOS, with checksums and
a provenance attestation; [docs/releasing.md](docs/releasing.md#verifying-a-download)
says how to verify one. `jpack-runner version` names the release a program was built
from. A build that is not a release reports the module version the Go toolchain
recorded (a tag or a pseudo-version, when VCS stamping is available), or
`unversioned build` where it recorded none.

The program's commands:

| Command | What it does |
| --- | --- |
| none | Desk's companion: reads one boot line on stdin and serves `jobs/1`, as the next paragraphs say |
| `serve --config <path>` | service mode: serves `jobs/1` from a private configuration file until it is stopped ([below](#service-mode)) |
| `store migrate --connection <path> [--even-with-live-claims]` | applies the postgresql store kind's migrations, as its migration login, refusing while a Runner holds an unexpired claim on the store unless the flag is given ([docs/postgresql-store.md](docs/postgresql-store.md)) |
| `version` | names the release the program was built from |
| `verify-run` | verifies a run's export offline ([below](#verified-mapping-v2-runner-and-desk)) |
| `verify-preparation` | verifies one preparation offline, an Exchange fixture's among them, with no run ([below](#verified-mapping-v2-runner-and-desk)) |
| `relocate-workspace` | rebinds a stopped Runner's workspace to its moved project folder ([below](#offline-workspace-relocation)) |

Alternatively install `jpack-runner` beside `jpack-desk`. Desk discovers that sibling
binary. The runner is a long-lived Desk companion, not a browser task. Closing every
browser tab does not stop accepted work. Stopping Desk stops the companion; restarting
Desk resumes queued work and marks previously running work interrupted. A shut down
computer does not execute jobs. This is not a hosted scheduler or a Vercel function.

The executable receives one bounded JSON boot line on stdin with `dir`, `runtime`,
`workspace`, `owner`, and a random `token`, with optional trusted `inputProfiles` for v2, an absolute `inputRoot` for file automation, `requireTestedReleases` ([below](#release-readiness)), `requireComparableFacts` ([below](#comparable-facts)), `requireSuppliedReviewedSet` ([below](#supplied-reviewed-sets)), an absolute `signingKey`
and the `signingPublicKey` it is expected to have
([below](#verified-mapping-v2-runner-and-desk)). Its paths are valid UTF-8 with no
NUL ([below](#paths-are-utf-8)). It binds an ephemeral IPv4 loopback port,
prints `{"protocol":"jobs/1","url":"http://127.0.0.1:..."}`, and stays alive until
stdin closes. The bearer is never printed, passed in argv, read from a project file,
or sent to the browser. Desk selects the workspace and stable installation owner.
Direct browser origins are refused by the control API. Desk's API uses its existing
bearer and origin guards. The pilot has one local owner, not delegated machine roles;
in [service mode](#service-mode) the callers an identity lists share that owner's authority.


A trusted host can explicitly enroll a workspace for
[external executor ownership](docs/design/executor-ownership.md). It supplies the
strict `executorOwnership` binding and explicitly requires `executor-ownership/1`
in boot after probing the same immutable Runner executable. Runner acquires the
existing independent lease before opening state or starting workers and inherits
it into every Runtime invocation. A Runtime that survives its Runner keeps the
lease until exit, including for a release preview or saved check. Configured state
must already exist; missing/corrupt enrollment refuses with no creation or reset.
Unconfigured boots retain existing Jobs behavior. Ownership grants no policy
permission. Supported admission hosts report closed capability version 3 with
`governanceAdmission: true` scoped solely to `local-admin-manual-pack/1`; hosts
without admission support retain ownership-only version 2 with
`governanceAdmission: false`. The separate experimental
[manual gate](docs/design/manual-admission-gate.md) requires retained enrollment,
matching boot and execution demands, and fresh anchored authority admission.
A probe response alone grants no permission.

## Service mode

`jpack-runner serve --config <path>` runs Runner as a long-running service, not a
host's companion. It reads no stdin and runs until it is sent an interrupt or a
termination signal. The companion, started with no argument, is unchanged. The
[design note](docs/design/service-mode.md) has every rule.

Its configuration is one file at an absolute path, held to the signing key's rules:
no symbolic link anywhere in its path, one regular file with one name, owned by
Runner's user, which neither its group nor others may read or write, at most 128 KiB,
outside the state directory. It is one JSON object holding the boot line's members
(`executorOwnership` and `executorAdmission` excepted: they bind Runner to a host that
starts it), and:

- `listen`, required: an IP address and a port, written as Runner prints it, such
  as `127.0.0.1:8470`. No name, `localhost` included, and no port 0: a service is
  found at the port its operator chose.
- `token`, the owner bearer, when there is no `identity`.
- `identity`, optional: `issuer` (with no `#`), `audience`, the `subjects` whose
  requests Runner takes (case is significant; no format character and no white
  space at either end), and `keys`, the absolute path of the issuer's JSON Web Key Set file (RSA of
  2048 bits or more, EC P-256 or Ed25519; no private member), read once at start. Others may read that
  file; no one but its owner, Runner's user or root, may write it.
- `acceptOtherHostsOverPlainHTTP`, optional, `true` or `false`.
- `limits`, optional: `triggers`, the most triggers the installation holds (default
  128, at most 1000), `pendingOccurrences`, the most occurrences pending at once
  (default 100, at most 2000), and `runQueue`, the most runs queued or running at once
  (default 100, at most 2000). Runners that share a store are configured with the same
  limits; configured otherwise, each refuses at its own number. The
  [schedules design](docs/design/schedules.md) (sections 8 and 9) has the measured cost.
- `store`, optional: `{"kind":"postgresql","connection":"<absolute path>"}` keeps the queue and
  records in PostgreSQL 16 instead of the SQLite database under `dir`. The connection file is
  held to this file's rules and refused inside the state directory. That kind serves the routes
  that make and run a job, its triggers, deliveries and occurrences, a run's retry, the input
  and selected profiles, the journal and the run chain, and refuses the rest with
  `501 store_route_unsupported`; run its `jpack-runner store migrate` before starting a new
  release. [docs/postgresql-store.md](docs/postgresql-store.md) has its roles, migration and
  limits, and the routes served.
  Without `store`, nothing changes.

```json
{"dir":"/srv/jobs/state","runtime":"/srv/jobs/bin/jpack","workspace":"ops","owner":"ops-installation","listen":"127.0.0.1:8470",
 "identity":{"issuer":"https://issuer.example","audience":"runner-control","subjects":["ops-service","build-bot"],"keys":"/srv/jobs/issuer-keys.json"}}
```

When it is ready it prints the companion's readiness line,
`{"protocol":"jobs/1","url":"http://127.0.0.1:8470"}`. A configuration Runner
refuses is refused before anything is opened, with a sentence that names the member
and never a path or a value, `listen` included.

**Other hosts.** A loopback `listen` (`127.0.0.0/8` or `::1`) is taken. Any other
address is taken only with both an `identity` and `acceptOtherHostsOverPlainHTTP:
true`; either alone is refused. **Runner terminates no TLS**: it speaks plain HTTP,
so off loopback, unless TLS terminates in front of it, a token can be read on the
network between and replayed until it expires, and every request and answer read.
Runner limits neither request rate nor connections; what is in front of it should.

**Identity.** With `identity`, every request on the control API holds
`Authorization: Bearer <token>`, a JWT from the configured issuer, naming the
configured audience and a listed subject, signed with `RS256`, `ES256` or `EdDSA` by
a key of the file (the key decides the algorithm, so `none` is refused), with an
`exp` and an optional `nbf`, each held with 30 seconds' leeway, at most 8,192 bytes.
The token replaces the owner bearer: a configuration with `identity` takes no
`token`. A refusal is `401` with `WWW-Authenticate: Bearer` and its reason, which
repeats nothing of the token. A trigger key is unchanged: a direct event delivery
holds an identity token and `X-Trigger-Token`. What is checked is the token, not
who holds it: a subject is the issuer's name for a caller, and Runner keeps no
token. Which scope identifiers a caller reaches is the next paragraph's.

**Caller scopes.** With `identity`, a caller is held to the scope identifiers its
token and its configuration both allow. The token names them in the claim
`scope_ids`, an array of 1 to 256 scope identifiers, each once (the gateway reads
the same claim); `identity.callerScopes` names, per listed subject, an array of 1 to
256 scope identifiers it may be granted, `"unscoped"` or `"installation"`. The
marker `"unscoped"`, in a claim or an entry's array, names the records created
under no scope identifier. A token whose claim names one its subject's entry does
not grant is refused, `401`, not narrowed. A token reaches the records under no
scope identifier only when its subject's entry is `"unscoped"` (or absent) or its
array names `"unscoped"`, and its claim names `"unscoped"` or is absent: a token
with no claim reaches those records alone, is refused `401` for an entry whose
array does not name `"unscoped"`, and, for an `"installation"` subject, reaches
every scope and the installation's routes, as the owner bearer does. A request about another scope's record is answered
as one about a record the store does not hold; a listing keeps only the scope the
caller reaches (an empty page for one it does not); `POST /v1/jobs` under a scope
the caller does not reach is `403 scope_not_allowed`; `POST /v1/ticks` is
`403 installation_caller_required` to every caller but the installation's, and
`GET /v1/status` leaves out `triggersOutsideSettings` for them. **Without
`callerScopes` the check holds**, every subject unscoped, which the start says
on standard error. An installation with `identity` that upgrades without the
member sees three changes:

- a token whose claims carry `scope_ids` is refused `401` on every route, since
  no entry grants its subject a scope identifier;
- every record under a scope identifier reads as absent, so an event delivery
  to a trigger under one gets the unknown-trigger answer, and a sender may
  drop it;
- `POST /v1/ticks` answers `403 installation_caller_required` for every
  subject until one has an `"installation"` entry, so an external scheduler's
  shared ticks stop.

Write the entries with the new release's binary as it is installed (an
`"installation"` entry for the scheduler's subject, and entries for the scoped
callers and senders; an earlier Runner refuses the member, so going back removes
it), or set
`"callerScopes": "unchecked"`, which keeps the behavior before caller scopes and
which the start (on standard error) and `GET /v1/status`
(`"callerScopes":"unchecked"`) say
([design record](docs/adr/0002-caller-scopes.md)).

**Who is recorded.** A caller's run has `<issuer>#<subject>` as `requestedBy`,
as in `https://issuer.example#ops-service` (an issuer holds no `#`), and its
`Idempotency-Key` is held per issuer and subject. The journal names the caller as
`{"kind":"caller","issuer":"…","subject":"…"}` in an entry of `entryVersion` `"2"`
or later. A caller held to scopes has a refused `POST /v1/jobs` journaled under the
scope its body names; refused before that scope is read, under none, and for a
caller that does not reach the records under no scope identifier as
`{"kind":"caller"}`, naming no release.
Without `identity`, every record is as a companion writes it.

**Scope identifiers.** `POST /v1/jobs` takes an optional `scope`, an opaque label
of 1 to 128 bytes of UTF-8 with no control, invisible, private-use, unassigned or
noncharacter code point (the gateway's rule for its own scope identifier), fixed
on the job for as long as it exists. The job's triggers, occurrences, runs and
journal entries carry it as `scope`; an entry that carries it has `entryVersion`
`"3"` or later. An entry's version is the highest its members call for, `"1"` to
`"6"` (`"6"` for an `occurrence.ready` entry that holds `fullReRead` or
`cursorHeld`, below), and the entry of a run's end is `"5"` in every store
([activity journal](docs/design/activity-journal.md)). Every request that names the job or one of its records names the scope in
the query parameter `scope`, and a request that names a record under another
scope, under none for a record under one, or under one for a record under none, is
answered as the same request for a record the store does not hold. Any other route
refuses a `scope` (`invalid_scope`). `GET /v1/jobs`, `GET /v1/runs` and
`GET /v1/events` with `scope` serve exactly the records that carry it, compared
byte for byte; without it they serve everything to the owner bearer. The owner
bearer, and with `"callerScopes": "unchecked"` every caller, may name any scope, or
none; with `identity` and caller scopes checked, a caller is held to the scope
identifiers its identity allows (above), and that is the boundary. A store
whose first job is created under a scope is raised to schema `"5"`, which every
earlier Runner refuses; going back needs a copy of the store from before that job.
A store without one stays at schema `"3"`, byte for byte
([design record](docs/design/scope-identifiers.md)).

**Retries.** `POST /v1/jobs` takes an optional `retry` policy, fixed on the job
and kept by every upgrade: `maxAttempts` (1 to 10), `backoffSeconds` (1 to 3600)
and `maxBackoffSeconds` (`backoffSeconds` to 3600). It governs the source
acquisition of the job's occurrences over a Gateway connection that is not
durable, and has no effect on any other job (a policy of `maxAttempts` 1 is the
default, and the job is created without one). An attempt whose call the gateway
answered `429` or `503` in its own JSON error form, with no earlier call of the
attempt answered, is made again after
`min(backoffSeconds × 2^(n−1), maxBackoffSeconds)` seconds and no sooner than the
answer's `Retry-After` (delta-seconds or an HTTP-date; a malformed one is
ignored). Nothing else is retried: no answer at all, any other status (the gateway
answers a source that failed, throttled or not, `400`), an answer of those statuses
in another form (a proxy's page may follow a call that ran), and every evaluation
failure, refusal and configuration problem. Each attempt is recorded in the
occurrence's `attempts` and journaled (`occurrence.retry-scheduled`, and
`entryVersion` `"4"` for an entry that holds `attempt`); the waiting occurrence
holds `nextAttemptAt`, which survives a restart. The last attempt ends the
occurrence `failed`, reason `attempt-limit-reached`; a wait past 3600 seconds or
the occurrence's `expiresAt` fails it, `retry-wait-too-long`. An attempt in
flight at a crash is failed as before and not retried. Without a policy a job
makes one attempt, as before. `POST /v1/runs/{run}/retry` with
`{"attempt": n}` queues an interrupted run again as the same run, keeping the
interrupted attempt in the run's `attempts`; the next attempt evaluates into
`attempts/<run>.<n+1>`. A repeated request returns the run as it is (`200`), and so
does the run's original event id or `Idempotency-Key`. A store's first policy or
retry raises it to schema `"6"`, which every earlier Runner refuses. `GET
/v1/status` lists `retries` ([design record](docs/design/retries.md)).

**Run results.** A run that completes, fails or is interrupted carries `counts`:
`sources` (the sources its preparation records, absent without one),
`decisions` (1 for a completed run, 0 for any other), `byKind` and `byOutcome`.
A run that fails or is interrupted, and an occurrence that fails or expires,
carries `errorClass` beside its `reason`, one of `source`, `preparation`,
`evaluation`, `configuration`, `limit`, `interrupted` and `internal`; a
completed run has none, whatever its disposition. A run queued again by a retry
loses both until its next end, and a run that ended before this release has
neither. The journal entry of a run's end carries its `counts` and its
`disposition` (`kind` and `outcomeId`) or its `errorClass`, an occurrence's
failure its `errorClass`, at `entryVersion` `"5"`; every other entry is written
as before. `GET /v1/runs`, `GET /v1/jobs/{job}/runs`, `GET /v1/events` and
`GET /v1/jobs/{job}/events` take `outcome` and `errorClass`, and the journal
`kind`, each up to 10 times; a value out of form is `400` `invalid_filter`. The
schema is not raised, and the verification export is unchanged. `GET /v1/status`
lists `run-results`. A consumer of finished runs follows the journal by `kind`;
Runner pushes nothing ([design record](docs/design/run-results.md)).

**Paging.** `POST /v1/jobs` (and a job's upgrade) takes an optional `paging`,
`{"sources": [rule, ...]}`, 1 to 16 rules, each naming a paged source of the
release's dialect of format `4.1.0` and its cursor: `kind` `"change"` (the
reference the last page returned, read at `reference`) or `"window"` (a time
window, whose end `end` names), the case `parameter` the cursor fills, and its
`first` value. A rule out of form is `invalid_paging_rule`; a source that is not
paged, `paging_source_unknown`; a parameter the source's request does not carry,
`paging_parameter_unknown`; a release whose sources are acquired over durable
Gateway connections is never paged, `paging_durable_unsupported`. Each page is
asked in one session and kept as its own receipt; the cursor advances only when
the run made from the occurrence completes, and a failed or interrupted run
leaves it. A read that stops at the dialect's `maxPages` moves nothing and is
held (`held: "bound"`), unless the rule also names `position` and
`positionFirst`, a string case parameter the request carries at the member its
next reference fills: the read is then left unfinished at the next reference
its last page named, for a window or a change cursor, and the next run
continues from it, so that a feed longer than `maxPages` is read over several
runs, `maxPages` pages each, and the cursor moves when a run reads its last
page. `GET /v1/jobs/{job}/cursors` answers each paged source's cursor: its
kind, its value, the run that last moved it and when, and whether a read is
unfinished. An occurrence's `paging` and a run's paged read say what was read;
pages held for a throttled attempt are kept on the record, private, and no route
serves them. An `occurrence.ready` entry that names a source in `fullReRead` or
`cursorHeld` has `entryVersion` `"6"`. The first job that keeps a cursor raises a
sqlite store to schema `"8"`, which every earlier Runner refuses; on PostgreSQL
`0007_paging_cursors.sql` makes the cursors' table and raises the schema to
`"8"`. `GET /v1/status` lists `job-paging` ([design record](docs/design/paging.md)).

**Health.** `GET /v1/health` answers without a credential, `200 {"healthy":true}` or
`503 {"healthy":false}`, and says nothing else. `GET /v1/status` keeps its
credential. A companion serves no health route.

## Upgrading a job

Preview and check the new release, pause existing triggers, and finish or cancel
pending occurrences. Submit the new release with the job's reviewed base revision
to `POST /v1/jobs/{job}/upgrade`. Historical runs retain their original release;
triggers remain paused and require a fresh review before resuming. See
[reviewed job upgrades](docs/design/job-revisions.md) for retries, immutable
identities, and the store-schema migration.

## First job

1. Open **Jobs → Create job**, or **Packs → More → Create job**.
2. Choose a saved pack and enter sample facts, with optional evidence availability.
3. Select **Check release**. Runtime validates the exact pack, creates the release's own
   reviewed-set lock ([below](#what-a-runs-reviewed-claim-means)), evaluates the sample as
   rehearsal, and runs its saved test expectations.
4. Review the fixed release, test report and advisory coverage, then create the job.
   Failed/incomplete tests block creation; releases without tests require explicit
   review as untested, or are refused where the installation requires tested releases.
   A sample preview is not a passing test suite.
5. Use **Run job** for a new operational input, or configure **Triggers**. Automatic triggers are saved paused and require separate review before enabling.

A release retains the exact pack text, pack digest, generated config and lock,
validation output, sample inputs/output, and a digest-pinned copy of the Runtime
executable. A job's only revision in this pilot is revision 1. Later edits to a pack
cannot change an existing job. Create and review a new job for changed policy.
The evaluator is selected by the Core version the pack declares as `specVersion`, exactly:
Runtime's **experimental JPS 0.2.0-draft** contract or its Core 0.3.0 contract, outputVersion 2,
on ordinary runs and on the exact selected retained-column path (Spec v0.3.0) alike, and its
Core 0.5.0 contract (Spec v0.5.0: annotations and value sets) and Core 0.6.0 contract (Spec
v0.6.0, whose Core rules are 0.5.0's) on ordinary runs only. Core 0.3.0 needs a pinned Runtime
that evaluates it, such as v0.39.0. Core 0.5.0 needs one that says so in its own
`version --format json` answer, by listing 0.5.0 among its `supportedSpecVersions` and as an
evaluator capability with no `stage` whose `supportedProfiles` lists `base`, as v0.44.0 and
later do; Core 0.6.0 needs one that says the same of 0.6.0, as v0.54.0 and later do. A Runtime
that says it of 0.5.0 alone does not read a 0.6.0 pack. Runner asks before the Runtime is given
the pack, and reads the answer exactly: a duplicated member, or a member named as one of these
but for case, is not read as a yes. An answer that does not say so, or that cannot be read,
refuses the check as 422 `runtime_core_unsupported`, naming the version, and no release is
saved; an invocation that did not exit, because the Runtime could not start, was stopped or was
still running at the deadline, gave no answer, and is answered 500 `store_error`. A Runtime
that does not read 0.5.0 or 0.6.0 therefore never reports such a pack as invalid. In a workflow
stage, a Core evaluation error is recorded as a failed attempt, with its envelope, when the
envelope names the Core version the stage's pack declares, as on an ordinary run; an envelope
that names another version is not read as an evaluation error. The selected path refuses a
0.5.0 or 0.6.0 pack by name, as 422 `invalid_pack`: the companion it installs is written against
Core 0.3.0. No pack is ever upgraded: Runner gives the Runtime the release's pack unchanged,
refuses an answer that names another Core version, and binds responses, release tests and replay
to the retained pack's version. Each run's result and audit record name the version
(`evaluatorSpecVersion`), and
`verify-run` refuses a record that names another one than the release's pack declares. A pack
that declares any other version is refused by name, the unreleased working selector
`0.4.0-draft` and `0.4.0` among them. The manual profile retains 0.2.0-draft. This package does
not expand Runtime's conformance claim or approve external action.

For manual inputs and version 1 file mappings, evidence is a caller-declared map of requirement IDs to `present`, `absent`, or
`unknown`. It is not verified source acquisition. Omitted evidence is preserved as
omitted; an empty supplied object remains a supplied object. Omitted facts and false
values remain distinct. Use the explicit file-input path below to map selected JSON into these inputs;
Runner does not fetch or interpret evidence documents itself.

## Release readiness

Desk's **Check release** sends the current saved expectations alongside the exact
pack and sample inputs. Runner uses the digest-pinned Runtime's `packs test`
command in a private directory containing only the frozen pack and matrix. It
retains the matrix text/digest, pack and Runtime digests, timestamp, optional Desk
suite metadata, full report, and failed-attempt diagnostics with the release.
Prior Tests-page results and unsaved AI proposals are never reused as a pass.

`tests` is `passed`, `failed`, `error`, or `not-run`. All saved expected cases must
run and match before `passed` is accepted. An empty/malformed supplied matrix,
incomplete response, changed identity, or abnormal process exit cannot pass.
Failed and incomplete checks remain reviewable but cannot create jobs, including
through the direct API. A caller may omit a matrix and explicitly review an
untested release; this is labeled `not-run`, never passed. Existing untested jobs
keep their original records. No coverage probe blocks admission: gaps are advisory.

An installation can refuse untested releases as well. With `"requireTestedReleases": true`
on the boot line, creating a job from a `not-run` release returns 409 `release_untested`,
a refusal of its own beside `release_not_ready`. The setting is off by default, and then
nothing changes. It refuses the creation of a job only: repeating the creation of a job
made before the setting was on returns that job, as before, and the job keeps running.
The member is `true` or `false`; `null` or a second spelling of its name refuses the boot.

Desk rereads the pack and saved cases before checking and again before creation;
changed inputs require a new review. Once admitted, the job stays bound to its
frozen release regardless of later edits. API callers supply their own matrix;
Runner does not claim that a caller-supplied suite exhausts a project's tests.
Job and run briefs include retained release test evidence when generated on demand.

## What a run's reviewed claim means

A release is a frozen pack, not a project. Runner generates the configuration its
Runtime reads, and the pinned Runtime's `packs lock` writes the reviewed-set lock over
that configuration and the pack when the release is checked. Every evaluation of the
release is given that configuration and lock and nothing else: no project's
`jpack.json` or `jpack.lock.json` reaches a run. So `reviewed: true` and `reviewedSet`
in a run's result and audit record show only that the pack the run applied is byte for
byte the pack the release froze, that it has not changed since the release was made.
They show neither that a project reviewed the pack nor that a project's lock names it.
A release check can also hold the pack to a reviewed set made outside Runner
([below](#supplied-reviewed-sets)); without one, a release is held to no reviewed set
but its own lock.

`GET /v1/runs/{run}` and `POST /v1/jobs/{job}/runs` say so beside the claim:
`"reviewedSetOrigin": "release"` when the run's result or record says `reviewed: true`,
and nothing when neither does. When the run's release was checked against a supplied
reviewed set, the origin is `"supplied"` in place of `"release"`, with that lock's digest
as `suppliedLockDigest`. The members are read off the run, and the release it names, each
time it is served, so runs completed before them are served with them too; a run whose
release cannot be read, or whose release's supplied lock is no longer the bytes its digest
names, is refused with 500 `store_error` rather than served as resting on either lock.
Run lists, briefs and verification exports do not carry them; an export carries the
release, with its lock and any supplied reviewed set. The export of such a run is refused
the same way, and `verify-run` fails an export whose supplied lock is not its digest's.

## Comparable facts

A project's `requireComparableFacts` (Runtime ADR-0046) does not reach a run either.
A release check can ask for it with `"requireComparableFacts": true` in
`POST /v1/previews`, where it is `true` or `false`; written `null`, the check is refused
as 400 `invalid_request`. Runner then generates

```json
{"configVersion":"5","packs":{"target":{"path":"pack.json"}},"audit":{"dir":"audit"},"requireComparableFacts":true}
```

in place of the configVersion 3 configuration, and its Runtime refuses every
evaluation of the release, the sample's rehearsal included, in which a fact some
comparison of the pack reads is present and of a JSON type that comparison can never
match (`JPS-FACTS-COMPARABLE-REQUIRED`). Such a sample fails the check as
`preview_failed`, and such a run fails, with the Runtime's refusal in its attempt
diagnostics. Saved tests run under a configuration of their own, which does not set
it, as the Runtime leaves its test surfaces unrefused.

configVersion 5 needs Runtime 0.25.0 or later. Runner first asks the pinned Runtime,
with `packs schema --format json`, whether it lists `"5"` among its
`supportedConfigVersions`. An answer that does not, or that cannot be read, refuses the
check as 422 `comparable_facts_unsupported` before the Runtime is given the
configuration, and no release is saved. An invocation that did not exit, because the
Runtime could not start, was stopped or was still running at the deadline, gave no answer
and says nothing of what the Runtime reads: it is answered 500 `store_error`, and no
release is saved. Under manual admission the option is refused
as 409 `manual_profile_unsupported`. Without the option a release has the configVersion
3 configuration every earlier release has, and runs on an earlier Runtime as before.

With `"requireComparableFacts": true` on the boot line, creating a job from, or
upgrading a job to, a release not checked with it, one whose configuration is not that
one byte for byte, returns 409 `release_comparable_facts_required`. As with
`requireTestedReleases`, only the creation or upgrade is refused: repeating the
creation of a job made before returns that job, and its runs keep running. The member
is `true` or `false`; `null` or a second spelling of its name refuses the boot. A Runner
before this one ignores the member and applies no gate, so a host that relies on it pins
a Runner that has it. Manual
admission refuses the option on a release check, so an installation booted with both
creates no job from a release it checks.

## Supplied reviewed sets

A release check can hold the pack to a reviewed-set lock made outside Runner, such as
the lock of the project the pack was reviewed in. `POST /v1/previews` takes, beside the
pack,

```json
{"reviewedSet":{"lock":"<the lock's exact bytes>","id":"<the decision id the pack is locked under in it>"}}
```

The lock is the file the Runtime's `packs lock` wrote, as one string of 1 byte to 1 MiB
within the request's 2 MiB. The id has the form a Runtime configuration gives a decision
id: lowercase letters and digits in words joined by single hyphens, at most 128
characters. A lock or id outside those bounds is refused as 422 `invalid_reviewed_set`
before anything is written or any Runtime is asked.

Runner writes the lock, readable by its owner alone, into the release's directory beside
the pack, and asks the pinned Runtime, with no shell and without `--config`,
`packs covers --lock reviewed-set.lock.json --id ID --pack pack.json --format json`
(Runtime ADR-0072), before the pack is validated. Runner does not read the lock itself:
the Runtime is the one reader of its format. The release is checked only when the Runtime
answers that the lock covers the pack's exact bytes under the id: exit 0, status
`valid`, an empty list of findings, the id, the pack's digest and the lock's digest
Runner gave, and an entry whose digest is the pack's. Any other answer refuses the
check, and no release is saved:

- 422 `pack_not_in_reviewed_set` when the Runtime reports that the lock does not cover
  the pack, naming its findings, such as `lock-entry-missing` or `document-drift`;
- 422 `invalid_reviewed_set` when the Runtime refuses to compare the lock, naming its
  code, which begins `JPS-LOCK-` or `JPS-RESOURCE-LOCK-`, such as `JPS-LOCK-JSON`,
  `JPS-LOCK-SHAPE`, `JPS-LOCK-VERSION` or `JPS-RESOURCE-LOCK-BYTE-LIMIT`;
- 500 `store_error` when the Runtime refuses with any other code, such as one about the
  pack file Runner wrote, or does not answer at all, because it could not start or did
  not exit within its 30 seconds: that is Runner's fault, not the lock's;
- 422 `reviewed_set_unsupported` for anything else, among it the answer of a Runtime
  before 0.41.0, which has no `packs covers`.

A refusal carries the Runtime's code or finding names and nothing else of its answer:
neither the lock's bytes nor the Runtime's messages. An answer of more than 64 KiB is
refused as `reviewed_set_unsupported`. Runner knows the Runtime has the verb from the
answer itself, whose `command` is `packs covers` only from a Runtime that has it; a
version number would take a second invocation and say nothing of a development build,
and exit 3 alone is also the verb's answer to an invocation it refuses.

The check says that this lock pins these bytes under this id. `packs covers` is given no
configuration, because a release's configuration is Runner's own and is never the one
the lock pins, so the check does not say that a project's configuration declares the
pack, or that the lock is the one a given project holds: the caller chooses the lock.

The lock is the caller's. A lock is a document anyone can write, so `"supplied"` and
`requireSuppliedReviewedSet` show only that some lock naming exactly these pack bytes was
supplied with the release check. They are no control against whoever may call
`POST /v1/previews`. A consumer that needs a particular reviewed set compares
`suppliedLockDigest`, or the lock the release keeps, with the digest of a lock it obtained
from a source it trusts.

The release keeps the lock as `suppliedReviewedSet`, with the id and the lock's digest,
and its own configuration and lock are unchanged: every evaluation of it is still given
those and nothing else. `packs covers` is not asked again at each attempt. Its answer
depends only on the lock's bytes, the id, the pack's bytes and the Runtime, and each
attempt checks by digest that the release still holds that pack, that lock and the
Runtime it pinned; an attempt of a release whose lock is no longer its digest's fails
without being evaluated. Its runs that say `reviewed: true` are served with
`reviewedSetOrigin: "supplied"` ([above](#what-a-runs-reviewed-claim-means)). Under
manual admission the option is refused as 409 `manual_profile_unsupported`, since the
executor admits no `packs covers`. A `reviewedSet` written `null` is refused as 400
`invalid_request`. Without the option a release is checked as before,
and runs on an earlier Runtime as before.

With `"requireSuppliedReviewedSet": true` on the boot line, creating a job from, or
upgrading a job to, a release not checked against a supplied reviewed set, or one whose
supplied lock is no longer its digest's, returns 409 `release_reviewed_set_required`. As
with `requireComparableFacts`, only the creation or upgrade is refused: repeating the
creation of a job made before returns that job, and its runs keep running. The member is
`true` or `false`; `null` or a second spelling of its name refuses the boot. A Runner
before this one ignores the member and applies no gate, so a host that relies on it pins
a Runner that has it, and a Runtime of 0.41.0 or later. Manual admission refuses the
option on a release check, so an installation booted with both creates no job from a
release it checks.

Runner releases packs only, not graphs, so a reviewed set is never asked to cover a
graph.

## File inputs and connected sources

Choose manual facts, a local JSON file, or a user-selected Google Drive JSON file.
A file represents **one input record**, not a batch. Every artifact remains in local
storage. Drive is read-only input acquisition through the existing Gateway and
single-use picker grants; it is not Jobs storage and no file is uploaded to Drive.
Local uploads do not require Gateway or AI. File mappings do not invoke a model.

`POST /v1/inputs/preview` accepts `{"source":{"mapping":...,"snapshot":...}}`.
The mapping has version `1`, provider `local-file` or `google-drive`, a `facts`
array of `{target,source}` JSON Pointers and an `evidence` array of
`{requirement,source}`. Missing source paths remain omitted; false, zero and null
are retained. Evidence values must be literal `present`, `absent` or `unknown`.
Availability is a caller declaration, never inferred from having a connection.

A snapshot contains `version:1` and `original:{name,mediaType,bytes,sha256}` with
canonical base64 bytes and a `sha256:` digest. Local files include an RFC3339
`selectedAt` timestamp and no `proof`. Drive files retain the existing Desk
DocumentObject acquisition response, seal registry and selection binding.
Files must be UTF-8 JSON objects, at most 200,000 bytes and 32 levels deep, without
duplicate keys or unpaired Unicode surrogates. Fractional and large integer
literals are preserved; the mapping preview returns `factsText`/`evidenceText`
for exact display. Send the source-only envelope to avoid browser number rounding.

Release previews freeze the mapping. Each later run must supply a fresh selected
snapshot using that exact provider and mapping. A different mapping requires a
new job/release. The runner retains original bytes, mapping/digest, source metadata
and proof with each run. Retries use the same snapshot and idempotency key. Manual
jobs remain compatible with their existing input contract. HTTP file submission
is also available; the runner never reads arbitrary filesystem paths or fetches
remote URLs on a caller's behalf.

Desk independently verifies Drive receipts against the **current configured pin**
on acquisition and before release checks, creation and run submission. A retained
run's receipt is rechecked when viewed. Runner validates original hashes and
receipt-to-document bindings for **version 1**, but does **not** cryptographically authenticate an
API caller's receipt. API consumers must perform that verification themselves;
there is no runner-issued authenticity badge. Even a valid receipt attests to
acquisition, not the truth of supplied evidence. Brief inputs include compact
provenance and mapped facts, excluding raw file bytes and consumed picker grants.

This is explicit file selection per run. Background acquisition, recurring
schedules, batch records, CSV mapping, and standing source grants are not included.

## Verified mapping v2 (Runner and Desk)

Runner now supports ordered case/file/gateway-operation input mappings, from a gateway
source of shape `airbyte`, `mcp` or `http` alike (a paged acquisition, which
`adapter-airbyte` makes of every read, is not read yet), with cryptographic v3
receipt verification, exact request commitments, trusted source classifications,
validated dependency chaining and per-target lineage. Releases freeze the mapping
and operator profiles; operational evaluations retain matching Runtime citations.
An offline `verify-run` command checks retained inputs against independently trusted
profiles and a release digest, and always compares the retained disposition with
the audit record, refusing a difference as `audit-disposition-mismatch`. Given the
release's own Runtime executable (`--runtime`), it also evaluates
the verified inputs again as a rehearsal, and reports `verified-disposition` only
when the disposition matches the retained one. The report also counts the run's fact
and evidence targets by the class of the source each is mapped from, those without a
value included: `record` or `generated`, derived from a signed response when the source
was acquired, or `asserted`, typed into the case or read from a local file, which
nothing but the export vouches for. A parameter that a rule reads is not signed either,
unless the source's own request carries it unambiguously (as a whole value, not in text
that names another parameter) or a calculator's signed answer echoes it, and can change
a derived target without failing verification: the report names such parameters, per
source, with those a value derived from one carries to a later source. It says when
inputs were asserted or derived by such a rule, and `--require-sourced` refuses such a
run, unless the only such parameter is `runAt`, the export's own verification time,
which is exempt so that freshness checks that use it are not refused. V1 behavior and
records remain unchanged.

Runner also reads dialect version 3, the specification's name for mapping v2 with an
unbound form of an operation and four kinds more
([the contract](docs/MAPPING-V2.md#dialect-version-3)). A version-3 document whose
sources are all bound is prepared as the version-2 document with the same sources is,
its preparation's version 3 and its digest the document's own; Runner keeps a
version-3 document only as it is written, and refuses one it would write otherwise. A
published dialect whose operations are unbound, naming the catalog platform, operation,
shape and record an installation binds rather than a profile, is bound at import: an
input names the published dialect and a binding document (`source.import`), Runner
binds each unbound source to one of this installation's profiles, of that shape and
record, refusing by name anything else, and keeps the bound dialect as the run's
mapping and both documents beside it, which no preparation holds. `operation` and
`selected-file` are prepared as version 2 prepares them. A `research` source is bound
to an AI profile and web profiles of class `generated`, which declare the capabilities
and the model it asks for, and is prepared from the research record its caller
retains: each retained response is replayed under the profile it came through, and
nothing is asked again, a model or a page, by Runner or by `verify-run`
([the contract](docs/MAPPING-V2.md#research-sources)). The kinds `http`, `sql` and
`web` are refused by name. Version 2 is read as before.
The export is version 2 unless version 3 is asked for
(`?version=3`), which adds the audit record's bytes exactly as the Runtime wrote
them: the bytes a gateway receipt's `decision.recordDigest` is taken over, which
Runner's own encoding of the record can change. `verify-run` checks that they parse
to the exported record and reports their SHA-256. That shows they are the bytes the
Runtime wrote for this run only when compared with a digest held independently, such
as a gateway receipt's. Of version 2 it says that exact-byte checks were not possible.

A run of a job with no input mapping, or with a v1 file mapping, has no lineage. Asked
for version 3, 4 or 5, its export carries the same record's bytes, chain entry and
signature sidecar as a mapping-v2 run's would, without lineage, and says so with
`"inputs":"not-mapped"`. `verify-run` checks what is present as it does for any export,
reports `"inputs":"not-mapped"` and counts no targets, and `--require-sourced` refuses
such a run. One that holds no record's bytes, or that is asked for version 2, is
refused with 422 `not_verified_mapping`. The
[rule and its table](docs/MAPPING-V2.md#exports-without-lineage) are with the rest of
the v2 contract.

Runner keeps a chain of its completed runs, by the Runtime's chain rules (ADR-0047):
each entry binds a run's id to the SHA-256 of its audit record's exact bytes, and
links to the entry before it. Version 4 of the export (`?version=4`) adds the run's
entry and its checkpoint, and `GET /v1/run-chain` serves the whole chain.
`verify-run --chain` and `--expect` check the entry along the chain and against
checkpoints a holder kept. The operator keeps the store and the chain, so without a
checkpoint held independently of the operator this establishes nothing against them,
and `verify-run` says so. Runs recorded before this release have no entry: they are
unchained. The [chain's design and limits](docs/MAPPING-V2.md#the-installations-chain-of-runs)
are with the rest of the v2 contract.

With a signing key, the Runtime each run starts signs the run's audit record
(ADR-0047 §2b). The boot line's `signingKey` names an Ed25519 seed by its absolute
real path, outside Runner's state directory, readable and writable by its owner
alone. Runner checks where the key is, and reads it once, at start, for its public
key, and refuses to start otherwise. It passes the key's path to each run's Runtime as
`JPACK_SIGNING_KEY`, and that public key as `JPACK_SIGNING_PUBLIC_KEY`. A Runtime
that signs (after 0.25.0) writes a line signing the record to a sidecar beside its
trail, and Runner keeps the sidecar exactly, with the run. The expected key is fixed
at start and passed to the Runtime: Runtime 0.30.0 and later refuse to sign with a
seed replaced at its path, and earlier ones ignore it, so Runner detects such a
signature without preventing it. The boot line's optional `signingPublicKey` names the
expected key independently of the key's file, as Desk can from its list of public keys
(Desk #345): the key read at start must have it, or Runner refuses to start, and a key
changed while Runner reads it refuses the start too. A run signed under another key, or not at all,
completes with its decision and an explicit signing failure, `signing` beside its
sidecar in the run and run lists; a signed one names the key it was signed under.
Rotating the key is a separate change (Desk #238). Version 5 of the export
(`?version=5`) adds it. `verify-run --public-key <hex>` checks it by the Runtime
guide's rule, and `--require-signed` refuses a run that no valid signature covers. A
signature shows only that whoever held the key signed these exact bytes. It
establishes nothing against the operator, who holds the key, and nothing once the
key is copied. Runtime 0.25.0 and earlier cannot sign, so their runs are unsigned, as
are runs recorded without a key. From Runtime 0.31.0 on, a mapping-v2 run's record
also binds the run's preparation, `verifiedAt` included, by its SHA-256: `verify-run`
recomputes it from the export and refuses a mismatch, and `--require-bound` refuses a
record without one. Against the operator it holds no more than the signature does. The
[details](docs/MAPPING-V2.md#record-signatures) are with the rest of the v2 contract.

The [preparation vectors](vectors/preparation/README.md) are for a second reader of the
mapping's preparation, which the specification takes up as the dialect: for each, the
mapping, the case, the source records and the profiles, the preparation Runner computes
from them in its [canonical form](docs/MAPPING-V2.md#the-canonical-form-of-a-preparation)
with its SHA-256, and the export with what `verify-run` reports of it, valid and altered.
They were generated once and are not regenerated; tests hold Runner to them byte for byte.

They were recorded under Core 0.2.0-draft. The **Core 0.3.0 recording set** is a separate
set of the same scenarios, recorded again through Runner's own tests with the triage pack
declaring Core 0.3.0 and the pinned Runtime that evaluates it, and made into vectors by the
same generator: `scripts/recording-set.sh OUT` writes it into a new directory, never into
`vectors/preparation`, and the specification publishes it beside the historical set. Its
manifest names the Runner commit, the Runtime and Spec releases, the signing identity (the
published RFC 8032 test key every record is signed under), each recording's digest, and what
a regeneration cannot reproduce: each run's instants, the keys made for each run and every
digest and signature over them. `unbound-record` is not in it: no Runtime that evaluates Core
0.3.0 records a run without the binding Runner gives it. A test regenerates a sample of the
set and verifies it (`TestCore030RecordingSetSampleRegenerates`).

`verify-preparation` reads one preparation with no run: a dialect, bound or published
with its binding document, a case, the acquisitions, the profiles and the expected
preparation, with its digest supplied apart, as an Exchange entry's fixture holds them.
It recomputes the preparation through Runner's own preparation at the preparation's own
`verifiedAt`, never the current time, and reports what the specification's dialect
companion (§11) gives a preparation verifier: a reading, binding `not-checked`, or a
refusal or finding by its code, exiting 0, 1 or 2. `--capabilities` names what it reads.
Its profiles are verification inputs, not this installation's trusted configuration, and
a reading establishes recomputation, not the truth of any record. On the vectors and the
Exchange's example fixtures its reports are byte for byte those of the specification's
own reader ([the contract](docs/MAPPING-V2.md#verifying-a-preparation-without-a-run)).

`verify-preparation` also reads the proposed dialect format `4.0.0` (the Spec's v0.5.2),
and the `sdk/dialect` Go package prepares a dialect of that format that names no source in
process ([its page](docs/sdk-dialect.md)). Both agree with the Spec's staged vectors at
v0.5.2; they are by the same maintainer as the Spec's reference reader, not an independent
implementation, and no conformance claim is made of them. Every other path refuses such a
dialect, `dialect_format_not_admitted`, until the Spec's workflow and recording schemas admit
the format (spec issue #324): [format 4.0.0](docs/MAPPING-V2.md#proposed-dialect-format-400).

Desk's **Mapped sources** workflow now supports named-source review, advanced JSON
mapping edits, explicit acquisition and fixed-release runs through the
`/v1/inputs/next` planner. Supply trusted installation profiles with Desk's
`--runner-input-profiles /absolute/file.json` flag. Trusted hosts can also add a
durable immutable profile through `POST /v1/input-profiles` without restarting
active jobs; see [profile registration](docs/design/installed-input-profiles.md)
for authority, conflicts and limits. The original v1 file picker
remains available. This integration requires the matching local working-tree
builds; the revision table above identifies the previously published v1 baseline.
HTTP SQL/model adapters, sealed-session verification and scheduling remain later work.
The [v2 contract and API flow](docs/MAPPING-V2.md) states the supported scope,
trust assumptions, numeric limits and receipt-only verification guarantees.

## Saved one-page briefs

In Desk, open a job or a finished run, select **Brief** on the right rail, and choose
**Generate brief**. Desk sends the frozen source snapshot to the configured Assistant;
Runner persists the resulting brief, source snapshot and revision history. Reopening
the brief reads that saved version without another model call. **Regenerate brief**
creates a new revision and retains the previous one.

The brief combines context, findings, uncertainty and next action with required
evidence and recorded results. Evidence availability and evaluation results come
from the retained record, separately from AI prose. A sample result remains labeled
as a sample; a brief is not an approval, new evaluation or verification of evidence.
Saved briefs are shared by views of the same local workspace and installation;
this pilot does not add multi-user sharing or access control. Test-case briefs are
stored by Desk, outside Runner's job/run records.

## Paths are UTF-8

These paths a host gives Runner are held to valid UTF-8 with no NUL: the boot line's
`dir`, `workspace`, `runtime` and `inputRoot`, the same members of a direct Go host's
`runner.Config`, and a relocation's `dir`, `workspace`, `previousInputRoot` and
`inputRoot`. So is every stored input root binding. Other paths a host gives Runner,
such as the boot line's `signingKey` and `executorOwnership.root`, are not held to
this domain; a boot line whose bytes are not valid UTF-8 is still refused whole
(`request-not-utf8`). Runner refuses a path outside
this domain and never normalizes it: `encoding/json` would decode an invalid byte, or
an unpaired surrogate escape, as U+FFFD, which names a different path. Raw-byte
roots are not supported, and there is no byte-exact relocation route; a host whose
source root is not valid UTF-8 refuses it before creating a workspace or queuing a
relocation. Each refusal ends with its code in parentheses, and none creates or
records anything:

| Code | Refused |
|---|---|
| `request-not-utf8` | a boot line or relocation request whose raw bytes are not valid UTF-8, checked before it is decoded |
| `path-unpaired-surrogate` | a boot line or relocation request whose path member, in any spelling `encoding/json` matches, has a `\u` escape of a surrogate that is not a high one followed by an escaped low one |
| `path-not-utf8` | a Go host's path, given to `runner.Open` or `runner.RelocateWorkspace`, that is not valid UTF-8 |
| `path-contains-nul` | a path that contains NUL, such as a decoded `\u0000` |
| `stored-binding-not-utf8` | a store whose input root binding is not valid UTF-8, which only a direct Go host could have stored; the refusal shows the binding with its bytes escaped, and Runner does not guess the path it stood for |
| `stored-binding-contains-nul` | a store whose input root binding contains NUL, shown and refused the same way. A boot line before v0.28.0 could store one too, from a decoded `\u0000`. The operating system refuses a path containing NUL, so such a binding never named a usable directory; since no relocation can name it, re-create the workspace |

The boot line's refusals name the member, not its value. A stored binding refused
at open is refused by the relocation command too, and Runner offers no operation
that rewrites it.

A binding that contains U+FFFD is valid and opens: Runner cannot tell a literal
U+FFFD from one that replaced a byte lost before the path reached it, and does not
try. `GET /v1/status` reports `inputRootReplacementCharacter`, true when the bound
input root contains U+FFFD, and `inputRootExists`, true when it exists as a
directory, whenever an input root is bound. When the root's status cannot be read
for a reason other than its absence, such as a permission refused on a directory
above it, or when the read does not return within two seconds, as one on a mount
that does not answer does not, `inputRootUnreadable` is `true` in place of
`inputRootExists`: Runner does not report such a root as absent, and the status is
answered meanwhile. A regular file where a parent directory should be is an absence. When the binding contains U+FFFD, Runner says so
on standard error as it opens, with whether the bound root exists or could not be
read, and a Go host reads the same from `Service.InputRootBinding`. A literal U+FFFD in a
valid path is kept, compared, relocated and replayed byte for byte.

## API

See [the HTTP contract](openapi.json). Desk exposes each `/v1/<suffix>` operation at
`/api/operations/<suffix>` with its existing authenticated bearer, except
`/v1/run-chain`, the journal of job activity's `/v1/events` and
`/v1/jobs/{job}/events`, and `/v1/runs/{run}/diagnostics`, which it does not
pass through yet. There is no secret
in the URL. Example, with environment variables populated privately by the caller:

```sh
curl --fail-with-body "$DESK_URL/api/operations/jobs/$JOB_ID/runs" \
  -H "Authorization: Bearer $DESK_BEARER" \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $SUBMISSION_ID" \
  --data-binary @input.json
```

`input.json` contains `{"facts": {...}}` and optionally `"evidence": {...}`.
A new acceptance returns 202 only after its queue row and idempotency binding commit.
A repeated key with the same input returns 200 and the original run; a different
input returns 409. Keys are scoped to job and requester (the installation owner, or a
caller's issuer and subject in [service mode](#service-mode)) and retained with history. Repeating job creation with the same reviewed preview and name
returns the existing job. Changing inputs invalidates the UI's preview approval.

Lists return at most 50 records, newest first, with `next` as the next `after` cursor
(or 0 at the end). Run lists omit raw inputs and audits; open a run for those records.
The journal of job activity pages the other way, oldest first, with `after` meaning
later than ([MAPPING-V2](docs/MAPPING-V2.md#the-journal-of-job-activity)).
Input bodies are limited to 2 MiB, packs and matrices to 1 MiB each, pending work to 100 runs, and each
Runtime invocation to 30 seconds. There is one dispatcher per private workspace store.

## Durability and recovery

SQLite uses WAL and synchronous FULL. The queued record includes the immutable
release ID and input snapshot. Immutable, here and wherever this README and the API
use the word, means Runner offers no operation that changes the thing: a release,
a recorded operation request. It is not protection against whoever can change the
store, and nothing makes a release or a run tamper-evident to that person, except
against a checkpoint of the installation's chain of runs that someone else holds: a
run's audit record, whose digest an entry names, then cannot be changed, nor its
entry moved or removed, without `verify-run --chain --expect` failing against that
checkpoint. A run whose inputs were all asserted can be rewritten consistently and
still pass `verify-run` (#24), unless the verifier holds such a checkpoint, made
before the rewrite and covering the run's entry: the audit record holds those
inputs. A record signature does not change this: the operator holds the key.
Before invoking Runtime, the dispatcher persists `running`. Each attempt of a run has a unique private directory: `attempts/<run>` for
the first, and `attempts/<run>.<n>` for attempt n of a run a caller retried. The non-rehearsal call records to that directory's Runtime audit trail.
Completed means the response and single audit record agree on pack, inputs,
disposition, reviewed set and the supported contract. Reject, unresolved and
not-applicable decisions can all have execution state **Completed**.

An evaluator refusal is **Failed**, with no published decision. Process interruption
is **Interrupted**, not an invented failure decision. If a process dies between audit
append and result commit, the next process retains the attempt files and marks the
run interrupted. It does not automatically replay or claim the partial result was
completed. A run Runner saw stop, at an orderly stop, keeps `interruptedAt` beside
`finishedAt`; one found at a restart has none, and its journal entry gives the window
its stop lies in. Inspect the retained stdout and stderr, which
`GET /v1/runs/{run}/diagnostics` serves up to 64 KiB each, and the audit before
choosing a new submission. There is no exactly-once claim, automatic recovery
reconciliation, or automatic retry of a possibly evaluated invocation: an
interrupted run is attempted again only when a caller asks
(`POST /v1/runs/{run}/retry`), and not when its record holds an audit record or
any of its attempt directories holds a non-empty `audit/evaluations.jsonl` or one
that cannot be read. External
actions are not enabled.

## State and backups

Desk uses `<Desk config directory>/jobs/<project-path digest>/`. The runner refuses
symlinked/private-state directories or unsafe database permissions. Files are private;
the database and attempt directories can contain sensitive supplied facts. State is
scoped to the configured project path and installation; project relocation and moving
Jobs storage need a later migration feature. Do not rename the store to impersonate
another workspace or owner.

Jobs are **not included in Desk's chat/workspace backup**. For a complete pilot backup,
stop Desk and the runner, then copy the entire Jobs workspace directory, including the
SQLite database, any WAL files, pinned runtimes, releases and attempts. Restore the
entire directory with its private permissions in the same installation/project scope.
Do not copy a live SQLite file by itself. The journal of job activity is in the
database too. A store this Runner opens is raised to schema 2, which every earlier
Runner refuses: going back to one needs a copy of the store from before.
Retention/deletion and hosted backup are not implemented yet; plan disk capacity
before sustained use. The installation's chain of runs is in the SQLite database
too, and is backed up and restored with it, as are the record signatures runs
keep. The signing key is not in the store: keep it, and any
backup of it, from whoever should not sign. A
restored older copy rolls the chain back with the runs: a checkpoint someone else
holds from after the copy is what shows it.

## Offline workspace relocation

A host moving a reviewed project folder can query
`jpack-runner relocate-workspace --capabilities` (contract version 1), then send
one bounded JSON request to `jpack-runner relocate-workspace` on stdin:

```json
{"version":1,"id":"0123456789abcdef0123456789abcdef","dir":"/new/desk/.desk-private/jobs","workspace":"existing-workspace","owner":"existing-owner","previousInputRoot":"/old/desk","inputRoot":"/new/desk"}
```

Stop Runner first. Move the project/state on the same filesystem through the
host's reviewed transaction; the new input root must exist as a real directory.
The command holds Runner's instance lock, checks owner/workspace and the prior
root, and refuses queued/running runs, unpaused triggers, and pending source
preparations. It updates only the current root binding and records the relocation
ID in SQLite metadata in one transaction. Replaying the same request reports
`alreadyApplied`; a mismatched request or changed binding is refused.

This is an offline host operation, with no HTTP endpoint or browser capability.
Saved releases, decisions, signatures and run-chain bytes are unchanged. The
metadata entry is maintenance history, not a signed decision record. Unknown or
duplicate JSON members and trailing values are refused before opening storage.
Its paths are in the [path domain](#paths-are-utf-8): a request that is not valid
UTF-8, a path member with an unpaired surrogate escape, a path that is not valid
UTF-8 or contains NUL, and a store whose binding is outside the domain are refused
with their codes, and nothing is recorded.
The host remains responsible for folder moves, destination safety, quiescing
other processes, journaling and restarting with the new boot configuration.

## Verification

```sh
JPACK_TEST_BIN=/absolute/path/to/jpack go test -race ./...
go vet ./...
```

Tests exercise the real executable: release preview, audit/input binding, normal and
missing-evidence decisions, duplicate submissions across restart, queue recovery,
exclusive dispatcher ownership, Runtime drift, HTTP authority, and forced exit after
a real audit append but before the runner records completion. Integration tests require
`JPACK_TEST_BIN`; without it they report skipped rather than claim a real evaluation.
Three tests, `TestTheRuntimesVerifierReadsTheChainOfRuns`,
`TestASignedRunKeepsItsSignature` and `TestVerifyRunChecksARunTheRuntimeSigned`, need
a Runtime that chains and signs its trail: Runtime 0.26.0 or later.
Under Runtime 0.25.0 and earlier they skip, and say why, from the Runtime's own
answer that it has no such command (#35). `TestASeedReplacedAfterStartSignsNothing`
needs Runtime 0.30.0 or later, which CI pins, and fails under an earlier one.
`TestAnEarlierRuntimeSigningWithAReplacedSeedIsNamed` needs
`JPACK_EARLIER_TEST_BIN`, a Runtime that signs and does not know the expected key
(0.26.0 to 0.29.x; CI builds 0.27.1), and skips without it (#54).
`TestTheRuntimesVerifierReadsTheChainOfRuns` tells the scope the Runtime names from the
release it reports, so a Runtime built from source must name its release, as CI's are:
`go build -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=<release>"`.
The fixture is a synthetic Apache-2.0 Runtime specification example, not business policy.

`scripts/dev/check.sh` runs every check CI runs, in order, and prints one summary block of passes,
failures and skips; `--only NAME` re-runs one check. The checks are listed in
[`dev.json`](dev.json), the manifest of the Judgment Pack development kit (v0.1.0), whose runner is
vendored here unchanged; the longer ones are scripts under `scripts/checks/`. The real-Runtime
steps build the pinned Runtimes and Gateway into `.ci/` first and need network access for that.
`AGENTS.md` and `CLAUDE.md` carry the same instructions for agent sessions, shared rules first and
this repository's own after them; CI checks that the two are identical (`scripts/sync-agent-docs.sh`
writes `CLAUDE.md` from `AGENTS.md`).

## License and contributions

This repository is public and licensed under [Apache-2.0](LICENSE). Report bugs or
propose changes through [GitHub issues](https://github.com/Judgment-Pack/judgment-pack-runner/issues)
and pull requests. Include a reproduction and relevant verification results. Use
`git commit -s` to add a DCO sign-off, consistent with the Judgment-Pack repositories.
Do not include real credentials, customer evidence or private operational records
in public issues, examples or test fixtures.

Report a vulnerability privately, not in a public issue: [SECURITY.md](SECURITY.md) says
how, and states the security boundary of this pilot.

CI runs formatting, vet, race tests and real-Runtime integration on Linux and
macOS. The workflow pins exact Runtime and Gateway revisions so release, audit, mapping
and offline verification tests run against a reproducible evaluator contract. A release
takes the Linux jobs of main's CI at the tagged commit as its evidence; the macOS jobs run
on main in a workflow of their own and do not hold a release
([docs/releasing.md](docs/releasing.md#what-the-release-does-not-take)).


### Job and run lists

`GET /v1/jobs?q=...` searches job names. Jobs include `packTitle`, `packVersion`
and up to five `recentRuns` (ID, execution state, creation time).
`GET /v1/runs` lists all jobs' runs; `GET /v1/jobs/{job}/runs` remains scoped to
one job. Run lists accept `q` (run ID or job name), `state`, `review=true`,
`outcome` (a completed run's `outcomeId`, exactly) and `errorClass`, the last two
repeatable for any of their values.
Search uses literal substrings with SQLite ASCII case folding. Filters apply
before the existing 50-record cursor pagination; combine them with `after`.
`scope` keeps the jobs or runs of exactly that scope identifier, compared byte for
byte; `GET /v1/jobs/{job}/runs` names its job's scope instead.

Attention includes failed or interrupted execution, unresolved decisions and
requested handoffs. Rejection alone is not an execution failure. Summaries include
`jobName`, disposition and handoff but omit input snapshots, audit bodies and
other result details. Use the individual run endpoint to inspect retained inputs.
These are additive list APIs; stored releases, jobs and runs do not change.

## Local schedules and events

Choose a trigger during job creation, or open **Job → Triggers → Add trigger**.
Creating a job with its first trigger is atomic. Saving or editing a trigger always
pauses it; **Preview trigger** reads configured inputs explicitly, and **Enable**
requires review. The UI shows the next three schedule occurrences with UTC offsets.
The installation's Runner remains the sole scheduling authority.

| Trigger | Behavior |
| --- | --- |
| Interval | Elapsed time, from 1 minute to 30 days, anchored to `startAt`. |
| Daily / weekly | Local wall-clock time in an IANA zone. Missing DST times are skipped; repeated times run once, at the first occurrence. |
| Cron | A five-field cron expression (minute, hour, day of month, month, day of week; numbers, ranges, lists and steps) in an IANA zone, by the same DST rule. Its matches must be no closer than the operator's minimum (default 1 minute) and no further apart than its maximum (default 366 days). |
| Shared interval | Ticked only when an external scheduler calls `POST /v1/ticks` for an interval the operator names (`15m`, `1h`, `1d`), at every tick or, with a cron expression, at the first tick after each match. |
| One time | One future RFC3339 timestamp. |
| File changes | A project-relative JSON file; changed content must remain stable for 1–3600 seconds. Enabling uses existing content as the baseline. A missing file may arrive later. |
| Authenticated event | A caller supplies a unique event ID, timestamp, and complete fresh input. |

Schedules have an optional exclusive end timestamp. Enabling begins with future
occurrences; paused time is not backfilled. If an active schedule is over 30 seconds
late (including restart or host sleep), **Skip missed runs** records one skipped
range, while **Run latest once** admits only its latest occurrence. Neither option
creates an unbounded catch-up burst. A shared-interval schedule has no grace: a tick
no call named is missed, and the next call applies the same rule. This is a best-effort local scheduler, not a
real-time timer. The computer must be awake and Desk running.

In service mode, one external scheduler job per shared interval can tick every scope's
shared-interval triggers through `POST /v1/ticks`, with the control API's credential and
no scope identifier; a repeated or late call, on this Runner or another of the store,
records nothing twice. A call ticks the triggers one at a time, in the order they were
made, and stops at the first one whose tick fails, a store error or a trigger whose record
cannot be read among them: it answers that error (`500` `store_error`, or `503`
`runner_unavailable`), the triggers before it ticked and the rest not, and does not say how
many it recorded. Name `at` on every call, so that the scheduler can call again with the
same `at`, within one interval of it: the triggers already ticked record nothing twice, and
the rest are ticked, on time. A retry is safe although a `500` says `retryable: false`. A
trigger whose tick keeps failing holds back the triggers made after it on every call until
it is fixed or paused. Every Runner on one store must name the same shared intervals and
bounds: at each start, Runner reports every enabled trigger bound to an interval its
configuration does not name, or whose cron expression is outside its bounds, one
`trigger.outside-settings` journal entry each and, in `GET /v1/status`, under
`triggersOutsideSettings`, the counts and trigger ids; it changes none of them. Both
`POST /v1/ticks` and `triggersOutsideSettings` span every scope: a gateway or proxy in front
that binds a caller to one scope must not forward the tick route to it, nor the status with
that member ([security](SECURITY.md#security-boundary)). The
evaluation, bounds, refusal codes and measured cost are in
[schedules](docs/design/schedules.md).

Overlap defaults to **Skip this occurrence**; **Queue this occurrence** uses a
bounded queue. Up to 100 occurrences can await admission, alongside the existing
bounded run queue of up to 100 runs queued or running; a service's `limits` member sets
each, up to 2000. The limits are the installation's, shared by every trigger. A schedule, a
file change or a cloud signal that finds it reached has no sender to answer, and is
recorded `skipped`, reason `queue-full`; an event delivery is refused instead, with
429 `queue_full` ([below](#event-delivery)). Queue expiry is explicit, from 1 minute
to 24 hours, and is checked again before evaluation. Pausing does not cancel
previously accepted work.
Execution still uses the single durable worker. No automatic evaluation retry is
introduced. A previously running invocation becomes interrupted after a crash;
its audit may already exist and it is never replayed automatically.

An occurrence keeps the trigger/revision, frozen job/release, event or scheduled
identity, received time, input digest, admission outcome, and linked run. Cursor
advancement and occurrence storage are transactional. Run admission uses the
occurrence ID as its idempotency key. After a crash between admission and linkage,
Runner reconciles the existing run rather than evaluating twice. This is durable
local deduplication, not an end-to-end exactly-once claim about external systems.

### Inputs and file authority

Automatic runs never reuse a release sample. Choose explicit constant inputs, an
input-envelope file (`{"facts":{...},"evidence":{...}}`), or fresh project files for
each local source in the fixed v1/v2 mapping. V2 case parameters can be constants
or a separate case file. Files must be regular JSON files within the installation's
`inputRoot`, up to 200 KB each and 2 MiB total. `os.Root` prevents symlink/path escape.
The watched file must participate in the input. Its retained bytes match the
observed change digest. Files are read independently; multiple files are not an
atomic filesystem snapshot. An atomic rename is recommended when publishing inputs.

Desk supplies its authorized project root at boot. Runner binds this root to its
store identity so a restart cannot silently redirect existing triggers to a different
project. Missing files, invalid JSON, and unsupported numeric values cause visible
input failures; they never fall back to samples or previous values. Local values
remain asserted inputs, not authenticated external records. Manual and v1 exact
JSON values remain exact; mapping v2 retains its stricter numeric domain.

Interactive Google Drive grants and retained operation responses cannot power
unattended schedules. Such mappings may use manual runs or authenticated event
inputs acquired by an authorized sender. Persistent picker file grants remain unsupported. Installed Gateway operation
connections support fresh scheduled acquisition, as described below. Receipt freshness is checked at event
acceptance and run admission under the existing mapping contract; retained evaluation
recomputes verification at that recorded time. Queue expiry bounds the delay.

### Event delivery

Enable an event trigger to receive a scoped random token, shown once. Runner stores
only its SHA-256 digest. **Rotate token** invalidates the previous credential
immediately. Tokens cannot list jobs, inspect records, edit triggers, or choose
another release; the one thing a token reads is the result of an occurrence it
created ([below](#reading-a-result)). Desk exposes a dedicated non-browser endpoint:

```http
POST /api/job-events/trg_<id>
Authorization: Bearer <trigger-token>
Content-Type: application/json

{"id":"source-delivery-123","occurredAt":"2026-09-26T13:00:00Z","input":{"facts":{}}}
```

Use the event's current RFC3339 timestamp: new deliveries may be at most five
minutes old or 30 seconds in the future. The same ID and canonical payload return
the original occurrence, even if paused or aged since acceptance. A different
payload with the same ID returns 409. Rotation revokes old credentials even for
retries. New deliveries to a paused trigger return 409 without acceptance.
A 202 acknowledges the occurrence, not a completed decision: inspect its state,
including `skipped` for overlap. No input is exposed in the receipt.

While the store holds its limit of pending occurrences (100 unless a service's
`limits` sets it; `accepted`, `preparing` or `waiting`, of any trigger), a new
delivery is refused with 429 `queue_full`
(`retryable: true`) and nothing is admitted. Its ID stays unused: send the same
bytes again later, and they are admitted once the queue has room, as long as
`occurredAt` is no more than five minutes old. After that the same bytes are
refused with 422 `event_expired`, as any delivery with an old timestamp is. An
ID that an earlier Runner version recorded as `skipped` with reason
`queue-full` still answers with that recorded occurrence. The
answer carries no `Retry-After` header. The refusal is journaled as
`admission.refused`, once a minute for alike refusals; no occurrence is recorded.

Direct Runner callers need the private owner bearer plus `X-Trigger-Token` (in
[service mode](#service-mode) with an identity, an identity token in place of the bearer).
Desk's scoped route refuses browser Origin headers and does not forward arbitrary
paths. It does not provide public ingress, cloud credentials, or a tunnel. Google Cloud uses an authenticated relay and an outbound pull subscription.
Future AWS/Azure adapters can reuse the same occurrence admission boundary.

#### Reading a result

The token that created an occurrence can read what became of it, and nothing else:

```http
GET /v1/triggers/trg_<id>/occurrences/occ_<id>
Authorization: Bearer <owner-bearer>
X-Trigger-Token: <trigger-token>
```

The answer is the occurrence's `id` and `state` and, once it has a run, that run's
execution `state`. Once the run is `completed` it adds `result` with the run's
`disposition` and `handoffTarget`, as run lists summarize them:

```json
{"id":"occ_<id>","state":"submitted","run":{"state":"completed","result":{"disposition":{"kind":"outcome","outcomeId":"proceed","reasons":[],"handoff":{"state":"none"}},"handoffTarget":null}}}
```

It carries no inputs, no run, job or release identifiers, no problem text, and no
other occurrence; there is no listing. The read is bound to the token that created
the occurrence, not to knowing its ID. Another token is refused, including a later
token of the same trigger, and so is a rotated one. A token that is not its
trigger's current credential gets 401 `invalid_trigger_token`. A current token asking
for an occurrence it did not create gets 404 `occurrence_not_found`, the same answer
as for an occurrence that does not exist. Occurrences accepted before this read
existed have no recorded credential and cannot be read with a token.

Direct Runner callers need the private owner bearer, or a service's identity token, plus
`X-Trigger-Token`, as for delivery. Desk does not expose this read yet.

There are at most 128 configured triggers per store, or the number a service's
`limits` member sets, up to 1000. Trigger revisions and
occurrences are retained in `runs.sqlite`; backups must include the entire stopped
Runner state directory, including releases, runtimes and attempts. Desk chat backups
still exclude Jobs. Automatic retention, archive/delete controls, managed services
and AWS/Azure adapters remain future work.


### Google Cloud Scheduler

[Setup and deployment](deploy/google-cloud/README.md) provides an authenticated
relay, a paused Terraform deployment and the local ADC configuration. Runner pulls
only occurrence signals over outbound HTTPS. Timing stays in Google Cloud;
execution, input facts, source responses, results and audit files remain local.
The relay preserves Scheduler's original job name and scheduled time across retries.

Trusted stdin boot accepts `cloudConnections` (up to 8): `id`, full `subscription`,
and absolute `credentialsFile`. The boot envelope is bounded to 128 KiB. These
are installation settings, not browser or release fields. The public
`GET /v1/background-connections` endpoint exposes IDs, subscription names and
bounded diagnostics, never credential paths or contents.

A `cloud` trigger pins `{connection, subscription, job}` and automatic inputs.
It is created paused and enabled after review. A committed occurrence precedes
acknowledgement. Expiry is measured from the scheduled instant. Cloud `missed: skip`
ignores signals over 30 seconds late; `missed: latest` delivers **each** unexpired
signal, unlike local schedule catch-up. A paused trigger records new signals as
skipped. Unknown or malformed signals are discarded with a connection diagnostic.
One dedicated subscription must belong to only one local installation.

### Persistent Gateway operation inputs

Trusted boot `gatewayConnections` (up to 32) binds an installed input `profile`
to a Gateway origin `url`: HTTPS or explicit loopback HTTP. Addresses are installation
authority; the browser receives profile IDs only. Gateway keeps provider credentials.

Use `input.kind: mapped-sources` for v2 operation mappings on schedule or cloud
triggers. `files` names local-file sources; `case` or a relative `path` supplies
fresh typed parameters. The sequential planner preflights all source profiles and
permissions, calls each operation once, verifies its receipt and exact arguments,
and derives facts/evidence through the existing mapping contract. Never reuse a
release sample or retained response as a scheduled input.

Runner acquires each operation in a Gateway session of its own, takes the answer only as
that session's first call, and asks Gateway to seal the session after. Its verifier takes
acquisitions that share one session, as Desk's preparation leaves them, or that are each
the first call of a session of their own, as these are
([MAPPING-V2.md](docs/MAPPING-V2.md#time-sessions-errors-and-retries)). In `v0.1.0` it
took the first form only, and refused every unattended run that acquired two or more
operation sources ([#5](https://github.com/Judgment-Pack/judgment-pack-runner/issues/5)).

For legacy connections (without `durable: true`), an occurrence is durably marked
`preparing` before network acquisition. A crash
in that state becomes a visible failure on restart and is **not** retried.
Acquisition has a 120-second overall budget, bounded by occurrence expiry, plus
existing source and combined input limits. Preview makes real provider calls.
Enabling a trigger authorizes future operation calls, including provider charges.
Interactive Drive grants, background picker file access and connected file-change
triggers remain unsupported.

Example additional trusted boot fields:

```json
{
  "gatewayConnections": [{"profile":"vendor-registry","url":"https://gateway.example.com"}],
  "cloudConnections": [{"id":"google-production","subscription":"projects/example-project/subscriptions/desk-schedule-desk","credentialsFile":"/absolute/path/to/adc.json"}]
}
```

These additions retain protocol `jobs/1`. See [OpenAPI](openapi.json) and the
[design note](docs/design/google-cloud-triggers.md). The Google template is prepared
and locally validated; live cloud IAM and account delivery need deployment testing.

### Durable source waiting

Durable acquisition is owned by **Runner's caller-side source worker**, not by
Gateway's signer. Build `./cmd/jpack-source-worker` and run it independently of
Desk/Runner, using a persistent private directory outside the Gateway store:

```sh
jpack-source-worker --store /absolute/private/source-worker --gateway http://127.0.0.1:8787 --port 8792
```

The worker creates `source-worker.token` with owner-only permissions. Configure
an installed Gateway connection with its original Gateway URL, the separate
worker URL and token file:

```json
{"gatewayConnections":[{"profile":"vendor-registry","url":"http://127.0.0.1:8787","durable":true,"operationsUrl":"http://127.0.0.1:8792","operationsTokenFile":"/absolute/private/source-worker/source-worker.token"}]}
```

Desk uses the same entries under `gateway` in its installation-owned
`--runner-connections` file. Matching input trust profiles are still required.
Never put token bytes in browser settings, project files or URLs. An authenticated
Gateway can be configured on the worker with `--gateway-token-file`.

The worker calls the normal Gateway `/acquire` API once, and retains the returned
proof in **caller custody**. Gateway never retains commitment salts or replayable
requests. The worker requires its private bearer credential and refuses browser
Origins. Its database is bound to one Gateway origin and one OS process owner.
The worker supports Linux/macOS/FreeBSD process locks, as Runner does.

Schedule and Google Cloud triggers checkpoint case/local-file inputs and their
immutable operations. Runner can restart while the worker continues acquiring;
it resumes the same operation IDs. Completed worker responses survive its own
restart. If the worker or Gateway stops before a response is retained, the call
needs attention and is **never replayed automatically**. Four acquisitions per
worker and bounded three-second Runner polling keep independent jobs moving.

`preparationSeconds` is the overall source wait (60–604800 seconds; default 3600).
`queueSeconds` independently bounds admission and the subsequent evaluation queue.
Gateway and adapter timeouts still apply; configure both for long calls. The
Gateway timeout defaults to 30 seconds. The updated Gateway build permits up to
seven days, while earlier builds retain their smaller configurable ceiling.
Mapping freshness and signed argument commitments are checked before evaluation.

Desk shows **Waiting for sources** in Runs and keeps preparation history in
Triggers. Cancellation fences late results locally; it does not promise to stop
a remote provider. **Check status** retains the operation ID and original deadline.
Configuration preview does not claim that live inputs have already been verified.

Keep the worker running as a separate local service. Its private SQLite store
contains requests and proof secrets and needs a separate backup; never distribute
it with the Gateway receipt corpus. Capacity is 10,000 retained operations; no
automatic pruning is provided. Do not delete records whose IDs can still be
retried. Native provider handles/callbacks, automatic refresh and browser-initiated
acquisition recovery remain outside this implementation. Runtime behavior is
unchanged. See [the recovery contract](docs/design/durable-sources.md).
