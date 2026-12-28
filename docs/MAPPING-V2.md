# Input mapping v2: verified projection and Desk integration

Status: implemented in Runner and Desk's advanced Jobs mapping workflow. This
contract supersedes the 2026-09-25 handoff for this bounded slice. The existing
version 1 file mapping and its historical records remain supported unchanged.

## Decisions and ownership

Runner verifies v3 acquisition receipts itself, projects facts/evidence, records
lineage and supplies Runtime citations. The caller obtains responses; Runner
performs no network acquisition. Gateway retains credentials and signing keys.
Runtime remains the evaluator. Desk provides the editor, explicit acquisition
orchestration and retained lineage view. No new repository or shared module is introduced.

Source classes are `asserted`, `record`, and `generated`. Case/local-file data is
asserted. For authenticated sources the installation, not a mapping/API caller,
supplies a trusted profile. A profile pins source, authority, gateway public key,
adapter name/version/digest, shape, endpoint or, for a page channel, endpoint
scope ([below](#research-sources)), class, permitted read tools and, for a
channel a research source is bound to, the research capabilities and model it
declares ([below](#research-sources)). Its
canonical digest is frozen into the mapping; the release retains the profile.
Profile admission requires the public key to be the canonical encoding of a
point on the curve whose order does not divide 8, as record signing keys do.
The receipt signature authenticates the corresponding acquisition identity; the
operator profile supplies classification. This is not a new signed Gateway
class field. The class is the profile's, for each binding to it, and not the
gateway source's (spec/dialect.md §5.1): one gateway source, its key, source and
authority, may be held under profiles of different classes, as under profiles
of one class, each with its own id, and each source takes the class of the
profile it names. A profile repeating another's id is refused.

**Upgrade note.** An installation whose configured profile contains a
malformed public key that an earlier Runner accepted now refuses to start; a
registered one is set aside when Runner opens its store ([A registered profile
this Runner refuses](#a-registered-profile-this-runner-refuses)). A release or
verification export that freezes such a profile no longer runs or verifies.

`record` identifies the acquisition channel, not the authorship or truth of every
byte stored in that system. Endpoint and adapter metadata remain Gateway/adapter
testimony. The profile does not pin hidden credentials, tenant configuration or
model weights. An installation must replace its profile when those deployment
changes invalidate its reviewed classification or read-only guarantees.

Generated outputs need explicit admission per fact/evidence target. A generated
parameter influencing a subsequent source requires that target to admit both
its direct class and `generated`. This prevents a database lookup from erasing a
model's influence. Caller identity parameters remain asserted inputs; their use
does not turn the directly retrieved record class into asserted. Dependencies
are retained separately. Pack-level class restrictions are a later spec proposal.

The Go derivation implementation is vendored, isolated and pinned at experiments
commit `96fa9587`, with its license and 21-case corpus. It reuses the existing
second implementation; it is not a third independent implementation.

## Supported input and trust configuration

The trusted boot line optionally supplies `inputProfiles: [...]`. Profiles contain
public verification configuration only. No HTTP endpoint can modify a profile;
the trusted host's `POST /v1/input-profiles` registers a new, immutable one.
`GET /v1/input-profiles` returns profiles with their canonical digests for
review; this does not authorize arbitrary acquisition. A profile's `shape` is one
the gateway defines (gateway SPEC.md §1.2a, `acquisition.shape`): `airbyte`, `mcp`,
`http` or `command`. A profile for an operation must be of an adapter's shape,
`airbyte`, `mcp` or `http`, and one of shape `mcp` needs a nonempty `tools`
allowlist. Read-only backend credentials and operator-reviewed tools enforce the
external read boundary.

`POST /v1/inputs/preview`, `/v1/previews`, and `/v1/jobs/{job}/runs` accept:

```json
{
  "source": {
    "mapping": {
      "version": 2,
      "case": {
        "parameters": {"vendorId": {"pointer": "/id", "type": "integer"}},
        "facts": [],
        "evidence": []
      },
      "sources": [{
        "name": "vendor",
        "kind": "operation",
        "profile": "vendors",
        "profileDigest": "sha256:<digest returned by input-profiles>",
        "maxAge": 300,
        "arguments": {
          "tool": "execute_sql",
          "arguments": {"sql": {"$text": "SELECT to_jsonb(v)::text AS record FROM vendors v WHERE v.id = {{vendorId}}"}}
        },
        "read": {
          "unwrap": ["/content/0/text", "/data/statements/0/rows/0/record"],
          "rule": {
            "ruleVersion": "1",
            "parameters": {"vendorId": "integer"},
            "clauses": [
              {
                "when": {"op": "all", "of": [
                  {"op": "equalsParam", "field": "/id", "param": "vendorId"},
                  {"op": "exists", "field": "/description"}
                ]},
                "claim": {
                  "facts": [{"pointer": "/vendor/description", "from": "/description"}],
                  "evidence": {"vendor-record": "present"},
                  "acquisitionStatus": "resolved"
                },
                "reason": "matching-vendor"
              },
              {
                "when": {"op": "always"},
                "claim": {"facts": [], "evidence": {"vendor-record": "unknown"}, "acquisitionStatus": "unknown"},
                "reason": "wrong-subject"
              }
            ]
          }
        }
      }],
      "unmapped": [],
      "unmappedEvidence": []
    },
    "case": {"id": 7},
    "sources": {"vendor": {"response": {"result": {}, "receipt": {}, "salts": {"args": "<64 lowercase hex characters>"}}}}
  }
}
```

The response/profile digest above are placeholders, not working credentials or
proof. The unwrap layout must match the chosen MCP server's actual response.
This illustrative query expects a unique vendor row. Review that invariant and
response cardinality; an unwrap is not a row-count assertion. A failed unwrap is
an input-preparation error, not a fabricated missing record. To derive absence,
return an explicit bounded status envelope and guard it in a rule.

Source kinds:

- `operation`: one retained v3 gateway response `{result, receipt, salts}` from a
  source of shape `airbyte`, `mcp` or `http`, whose receipt's `acquisition.shape`,
  `acquisition.endpoint` and `acquisition.adapter` must be, as JSON values, the
  shape, endpoint and adapter its profile pins: the adapter as a whole object, so
  that a signed receipt whose adapter has a member more or a member fewer is
  refused (spec/dialect.md §5.2, check 3). A profile that carries an endpoint
  scope binds no operation (`profile-mismatch`; [Research sources](#research-sources)). For `mcp` the request template names a fixed,
  operator-allowed tool. For another shape it is the request that source reads (for
  the gateway's `adapter-http`, a path, a method, a query and a body), formed by the
  mapping's author and held to the template rules below, which the receipt commits
  to. Under a profile whose `adapter.name` is `adapter-http`, a request's `query`,
  when it has one, is also an object, not a template form, each of whose members is
  a string template: a string, a `$text`, or a `$param` naming a parameter of type
  `string` or `timestamp` (spec/dialect.md §4.1); another `query` is
  `profile-mismatch`. Other `http`-shaped adapters are not held to it. Each request
  is held to its profile before the first acquisition, at every preparation and in
  `verify-run`, and when a saved release is frozen into a workflow, a stage that has
  not run included. A paged acquisition (`acquisition.pageItems`), which the gateway's
  `adapter-airbyte` makes of every read, is refused whatever the shape
  ([Deferred scope](#deferred-scope)). Each source is one acquisition. The
  preparation's form does not depend on the source's shape: the receipt is verified,
  and the result derived, the same way for each, and the preparation does not name
  the shape, which the profile the mapping pins by digest and the receipt it cites
  carry.
- `selected-file`, `provider: "local-file"`: `sources[name].snapshot` is the v1
  selected JSON snapshot. No profile, profile digest, `maxAge` or request
  arguments. Its class is asserted. It may declare source parameters, as any
  source may (spec/dialect.md §3, §4): a local file has no request, so their
  values are carried into its outcome's `parameters` and its lineage's
  `dependencies`, and a parameter with no value skips the source.
- `selected-file`, `provider: "google-drive"`: the existing selected snapshot
  retains the response and `salts.args` in `proof.response`. A pinned record
  profile for `drive`, `maxAge` and an arguments template are required. Resolve
  `fileId` and the consumed selection `grant` from typed case parameters. Runner
  verifies their exact commitment, receipt identity and original-byte binding.
  The snapshot's public key never establishes trust. Its retained registry is
  not verified in this receipt-only slice.

`read` selects exactly one of `copy: {facts: [{target,source}], evidence:
[{requirement,source}]}` and a portable `rule`. Optional `unwrap` applies up to
four RFC6901 pointers in order; each resolves to a string containing one JSON
value. Root destination writes are refused. Fact targets cannot overlap, and
each evidence requirement has one producing source. Alternative rule clauses
may produce the same destination; the union is used for mapping review.

Case parameters are typed `string`, `integer` or `timestamp`. A source-local
parameter is `{from: "earlier-source", pointer: "/derived/fact", type: ...}`.
The pointer is exactly one of that source's fact targets: a path below a target,
a pointer that is no target, and an evidence requirement are refused as a malformed
mapping, before any acquisition, on versions 2 and 3. It reads only that source's
derived facts after `acquisitionStatus: "resolved"`.
It never reads a raw rejected artifact. Missing/unknown/absent upstream outputs
skip the dependent source and record `dependency-unavailable`. Supplying a response
for that skipped source is refused. A present but mistyped export is an error.
An export needed only by another source is still a declared derived fact and is
subject to admission, lineage, and the unused-target warning.

Whole-value `{"$param":"name"}` substitution preserves the parameter type.
`{"$text":"...{{name}}..."}` permits integer parameters only, with canonical
rendering. Prefer provider bind parameters for all values. Keep SQL structure
and identifiers fixed. For DBHub `execute_sql`, the `sql` field must be a fixed
string or `$text`; a whole-value parameter cannot replace it. The template forms are reserved and cannot be literal
one-member objects. Unknown forms, undeclared parameters, shadowing, forward
references, cycles and unknown fields are refused.

By default targets admit asserted and record. Use `admits.facts` and
`admits.evidence` maps to replace a target's admitted class list, for example:
`{"facts":{"/vendor/risk":["generated"]}}`. Admission applies to all possible
outputs, including branches the preview did not reach.

### A registered profile this Runner refuses

Registered profiles are kept in one row of the store, each as registration wrote
it. When Runner opens its store, each registered profile its admission refuses
on its own, one an earlier Runner admitted, is set aside (runner #154): a scoped
page profile whose entry RFC 0018 round 16 refuses, such as
`https://host.example/api/v4/projects/group%2Fproject` ([An endpoint
scope](#research-sources)), or a public key the upgrade note above names. Every
other registered profile, an exact one beside it included, loads and works as
before. An operator who upgrades a store holding such a profile sees:

- **A line at start**, on standard error, for each:
  `runner: the registered input profile "<id>" is set aside, kept and never bound: <reason>`.
- **The listing.** `GET /v1/input-profiles` lists it after the installed
  profiles, with its digest, `"state": "set-aside"` and `"reason"`. Its
  `profile` is its stored bytes, served compacted and JSON-escaped as every
  answer is; the row keeps them exactly.
- **Under the Desk, neither.** The Desk does not show Runner's standard error,
  and lists every entry as a profile. A Desk operator learns of a set-aside
  profile only when a binding to it is refused.
- **Never bound.** A binding, a job or a run that names it is refused as
  `input_profile_set_aside` (422), naming the profile and the reason: planning
  and preparation (`POST /v1/inputs/next`, an occurrence's preparation,
  background acquisition), a preview, an import's binding document, creating a
  new job from a release that names it, upgrading a job to one, and a run's
  submission. It is never refused as a profile the installation does not
  hold, and never resolved to another. A run queued before the upgrade ends
  `failed` without starting, with `reason` `profile-set-aside` and a problem
  naming the profile.
- **Retries.** An identical retry of what was accepted before the upgrade is
  answered as it was: repeating the creation of a job made before returns that
  job, and a run's retry under the same idempotency key returns the run
  accepted then. A run whose input is an import is the exception: the import is
  bound before the retry is looked up, so its retry is refused as
  `input_profile_set_aside`.
- **A job bound to it** stays stored, with its runs and their exports, and a
  new run of it is refused. `verify-run` given the set-aside profile among its
  `--profiles` refuses it as the specification reads it, `input-malformed`, so
  such a run's export reads as `input-malformed` there. Upgrading the job to a
  release bound to another profile moves it on, under the upgrade's own rules:
  finish, cancel or reconcile its pending occurrences first, those the refusal
  left `needs-attention` included, and pause the job's triggers.
- **A Gateway connection** configured for it refuses to start, naming it.
  Remove the connection from the installation's configuration, or point it at
  another profile.
- **Kept.** It stays in the row byte for byte, also when a registration
  rewrites the row; its id stays taken, so registering that id again is
  refused as `input_profile_conflict`; and it counts toward the 16 profiles. A
  registration that would carry the row past its storage bound is refused as
  `input_profile_limit`.

What fails as a set, not as one profile, still refuses to open the store: a
row over its storage bound, unreadable, or not an array of JSON objects each
with exactly a profile's members, named as written, and every member
registration requires (an element `null` or `{}` included); more than 16
stored profiles, or more than 16 with the configured ones, a set-aside one
counted; an id stored twice; and a stored profile, set aside or not, whose id
a configured profile of another definition has. Only a profile of that form
which admission refuses is set aside. A configured profile this Runner refuses
is not set aside: Runner refuses to start, naming the profile and why
(`configured input profile "<id>" is refused: …`), and the operator edits the
configuration. The offline verifier is unchanged: `verify-run --profiles` and
`verify-preparation` read the profiles they are given as the specification
does, and one the form refuses is `input-malformed`.

## Calculated values

An installation declares a calculator on a trusted profile, as
`calculator: {name, version}`. The profile must be `record` and `mcp`. Declaring
it asserts that each allowed tool computes a deterministic function of the inputs
it echoes and the tables it reports, and calls no model; Runner cannot check that.
A calculator that calls a model is a `generated` profile and cannot be declared a
calculator. The reasons are in [the design record](design/calculated-values.md).

The value a calculated source's read applies to, after `unwrap`, is an object with
a `calculation` member of exactly `calculator` (the pinned name and version),
`status` (`computed`, `input-missing` or `cannot-compute`), `inputs` (each input
used, by name) and `asOf` (for each table read, a timestamp in the rule's form).
The source binds that member:

```json
"calculation": {
  "inputs": {"amount": "invoiceAmount", "currency": "invoiceCurrency"},
  "tables": {"ecb-rates": 86400}
}
```

Each input names a parameter of the source, a case parameter or one taken from an
earlier source, and never `runAt`. Each table names the oldest its contents may
be, in seconds, from 1 through 315,360,000. A source with a calculator profile
and no `calculation`, or the reverse, fails preview before any acquisition.

Preparation fails unless the answer names the pinned calculator and version;
every echoed input is bound and equals its parameter as canonical JSON; and every
reported table is named and has an instant. A `computed` answer must also echo
every bound input and report every named table, as of no more than its limit
before the verification instant and no more than 30 seconds after it.

For `input-missing` or `cannot-compute`, Runner does not apply the source's read.
The claim has no facts, every mapped evidence requirement `unknown`, acquisition
status `unknown`, reason `calculation-input-missing` or
`calculation-cannot-compute`, and basis `/calculation/status`. Dependent sources
record `dependency-unavailable`. Each lineage entry of a calculated source that
was acquired carries `calculation`: the calculator, the status, each echoed input
with the parameter it is bound to and that parameter's source and pointer, and
the reported `asOf`. A calculated source skipped as `dependency-unavailable`
acquired nothing, and its entries carry no `calculation`.

Neither the echo nor the instants are Runner's to establish: they are the
calculator's statements in a signed response, held to the case and to the
mapping's limits. A profile, mapping or lineage entry without these members
encodes as before.

## Dialect version 3

The specification's companion document `spec/dialect.md`, the dialect, reads a
mapping v2 document as a dialect document of version 2, and defines version 3:
version 2 with an unbound form of an operation (its §4.4) and four kinds more
(its §4.3). Runner reads version 3 (#82). A version-2 document is read, kept,
digested and prepared as before.

**What is read.** A document whose `version` is 3 has version 2's members, held
to the same rules and bounds, but `provider`, `facts` and `evidence`: those are
the version-1 mapping's, which Runner's encoding of a version-2 document carries
empty, and version 3 does not carry them. A version-3 document whose sources are
all bound prepares as the version-2 document with the same sources does: the
same derivation, citations, lineage and outcomes, in the same canonical form.
Its preparation's `version` is 3, the document's (the dialect's §9.1), and its
`mappingDigest` is the digest of the document's canonical bytes (§2). So that
it is the document's own, Runner keeps a request's version-3 document as it is
written. One that Runner would write otherwise, with an optional member written
empty, such as `"unmapped": []` or a source's `"parameters": {}`, or with
`provider`, `facts` or `evidence`, is refused rather than kept with another
digest: `Mapping v3: the dialect is written otherwise than Runner keeps it, and
would be kept with another digest than its own: write no optional member empty,
and no provider, facts or evidence, which version 3 does not carry`. Runner
reads it only at `source.mapping` (`input.source.mapping` in
`POST /v1/previews` and in an event delivery, `POST /v1/triggers/{trigger}/events`), each member named exactly so: a version-3 document under
a member that is one of those names but for case, or beside such a member, is
refused as `invalid_source_input`, since the canonical form admits one
spelling. A version-2 document is kept as Runner encodes it, as before.

**The kinds.** Each kind of version 3 is prepared or refused by name; none is
read as another kind.

| Kind | In a version-3 document |
| --- | --- |
| `operation` | Version 2's, of each adapter shape, `airbyte`, `mcp` and `http`, prepared as version 2 prepares it: bound, naming its profile, or unbound and bound at import (below). |
| `selected-file` | Version 2's, read from Runner's selected snapshot ([above](#supported-input-and-trust-configuration)): `local-file`, asserted, and `google-drive`, verified under its `drive` profile, are prepared as version 2 prepares them. |
| `http` | Refused: `Mapping v3: source NAME is of kind http, which this Runner does not prepare: a gateway source of shape http is read as an operation`. |
| `sql` | Refused: `… is of kind sql, which this Runner does not prepare: a connection's statement is read as an operation of the shape its gateway source serves`. |
| `web` | Refused: `… is of kind web, which this Runner does not prepare: the gateway's web source is read as an operation of shape http`. |
| `research` | Prepared from the research record its caller retains, each retained response replayed under the profile it came through, and never asked again: bound to an AI profile and web profiles, or published unbound and bound at import ([below](#research-sources)). |

A member of another kind beside a source's own is refused, naming it. A
version-2 document that names one of the four kinds is refused as an
unsupported kind, as before, and a version-2 source that names a member of
version 3 is refused, naming it: `Mapping v2: source NAME has the member
MEMBER, which only a source of dialect version 3 has`. Before, the request was
refused as having a member Runner did not know.

**Binding at import.** An unbound operation names, in place of `profile` and
`profileDigest`, the catalog `platform` and `operation` it is read through, the
`shape` that serves it and the `record` it is written against, as a profile's
`adapter.name` names it. Runner prepares only a bound dialect: an unbound source
given in a mapping is refused, `Mapping v3: source NAME is unbound: …`. It binds
one at import. A request's `source` names `import`, the published dialect and
the binding document, in place of `mapping`:

```json
{
  "source": {
    "import": {
      "dialect": {
        "version": 3,
        "case": {"parameters": {"vendorId": {"pointer": "/id", "type": "integer"}}, "facts": [], "evidence": []},
        "sources": [{
          "name": "vendor", "kind": "operation",
          "platform": "postgres", "operation": "vendors.read", "shape": "mcp", "record": "dbhub",
          "maxAge": 300,
          "arguments": {"tool": "execute_sql", "arguments": {"sql": {"$text": "SELECT to_jsonb(v)::text AS record FROM vendors v WHERE v.id = {{vendorId}}"}}},
          "read": "<the read of the example above>"
        }]
      },
      "binding": {
        "dialect": "sha256:<the digest of the published dialect's canonical bytes>",
        "sources": {"vendor": {"profile": "vendors", "profileDigest": "sha256:<digest returned by input-profiles>"}}
      }
    },
    "case": {"id": 7},
    "sources": {"vendor": {"response": {"result": {}, "receipt": {}, "salts": {"args": "<64 lowercase hex characters>"}}}}
  }
}
```

The digests and the `read` are placeholders, as in the first example. Runner
reads both documents as they are written, the published dialect at most
128 KiB and the binding document at most 64 KiB, and makes the bound dialect:
each unbound source with its `platform`, `operation`, `shape` and `record`
removed and the `profile` and `profileDigest` the binding gives it added, every
other member as written. It refuses, each by a sentence that names it:

- a published dialect that is not of version 3, that has no unbound source, or
  that is written otherwise than Runner keeps it, as above;
- an unbound source that does not name all four members, or names a profile
  beside them, or a `shape` that is not `airbyte`, `mcp` or `http`;
- a binding document that is not exactly `dialect` and `sources`, or whose
  `dialect` is not the digest of the published dialect's canonical bytes;
- a binding that leaves an unbound source unbound, binds a name that is not a
  source of the dialect or a source that is not unbound, or gives a source any
  member but `profile` and `profileDigest`: a binding changes nothing but the
  profile assignments;
- a profile this installation does not hold by that id, or whose digest is not
  the one the binding names; a profile whose `shape` is not the source's
  `shape`; and a profile whose `adapter.name` is not the source's `record`.

The bound dialect is then held to the form of every dialect, and becomes the
input's `mapping`; its digest is the preparation's `mappingDigest`, and a
record's binding commits it as it commits any preparation. Runner keeps the two
documents as `source.import`, as they were given, beside the run: the
operator's record of what was bound, by which the published dialect's digest,
as its publisher names it, and the binding document's are known. No preparation
holds either digest, or the names the binding removed. Every later preparation
of the input, at a dispatcher's recheck, at evaluation and in `verify-run`,
binds the documents again under the profiles it is given and refuses an input
whose `mapping` is not the bound dialect they make. A request may give that
bound dialect as `mapping` beside the import; it must be the one the import
makes. Runner makes the mapping from the import only when the request has no
`mapping` member: a `mapping` given, `{}` and `null` included, that is not the
bound dialect byte for byte in canonical form is refused as
`invalid_source_input`: `Mapping v3: the mapping is not the bound dialect its
import makes: name the import alone, or the import and the mapping it binds`.
The import is taken wherever an input is: `POST /v1/inputs/preview`,
`/v1/inputs/next`, `/v1/previews` and `/v1/jobs/{job}/runs`. A release freezes
the bound dialect, as it freezes any mapping, and a run of the release names the
import again or the bound dialect alone.

**What it establishes.** Nothing beyond what an operation that names its
profile establishes. The bound dialect is the published one with each unbound
source bound to the profile the binding document names; that the profile is the
one the publisher meant, or reads the system the publisher's fixtures were
recorded from, is the installation's statement and nothing more. One published
dialect bound under two installations' profiles has two bound dialects and two
digests.

The vectors `version-3-bound` and `unbound-bound-at-import`
([`vectors/preparation`](../vectors/preparation/README.md)) hold a bound
version-3 document's preparation, and a published dialect, its binding document,
the bound dialect Runner made of them and its preparation.

## Research sources

A source of kind `research`, of dialect version 3 (spec/dialect.md §4.3, §4.4,
§5.1, §5.2, §6.4, §9 and §11, at the specification's commit `18aef51`), declares an
AI-assisted research recipe and is prepared from what its caller retained when the
recipe was run. Runner runs nothing: it asks no model and reads no page, at
preparation, at evaluation, in a dispatcher's recheck or in `verify-run`.

**The recipe.** Besides `name`, `kind`, `parameters` and `read`, a research source
has exactly `maxAge`; `question`, a string template (a string, a `$text` whose
placeholders name integer parameters, or a `$param` naming a parameter of type
`string` or `timestamp`, never `runAt`); `constraints`, an object; `model`, the
model the recipe asks; `evidence`, the evidence to retain; `fields`, one to 64
requested fields, each exactly `{name, type, required, description}`, of the types
`integer`, `decimal`, `boolean`, `text`, `text-list` and `range`; and
`capabilities`, from `answer`, `search` and `page`, in that order, `answer`
required. The source's request is exactly the recipe, `{question, constraints,
model, evidence, fields, capabilities}`, the question instantiated; the
preparation records it as the outcome's `arguments`, and nothing sends it. The
version-3 rule of one spelling holds the recipe: members written empty that the
recipe has, `constraints: {}`, `evidence: []` and `webProfiles: {}`, are kept as
written.

**The profiles it is bound to.** A research source is bound to an AI profile,
`profile` and `profileDigest`, which serves `answer`, and to a web profile for
each web capability it asks for, `webProfiles`, `{"search": {profile,
profileDigest}, "page": {…}}`, exactly those, written even when empty; one
profile may serve more than one capability. An installation's profile declares
what its channel serves as `research: {capabilities, model}`, the form a gateway's
web-search connection reports in its status row (gateway `docs/web-search.md`),
`model` exactly when it serves `answer`:

```json
{"id": "assistant", "class": "generated", "shape": "http", "source": "web-search",
 "research": {"capabilities": ["answer", "search"], "model": "<the model it names>"}, "…": "…"}
```

The declaration is the installation's, pinned by the profile's digest, and not an
observation of the model; a profile of another form stops Runner at start. A
research source is refused, `profile-mismatch`, when a profile it is bound to is
not one this installation holds by that id and digest, is not of class
`generated`, declares no research capabilities, lacks the capability it is bound
for, or names another model than the source's; and so is a retained response
that names a profile the source is not bound to. No other model is substituted.
A release freezes every profile a research source is bound to, the AI profile
and the web profiles, as it freezes an operation's.

**One gateway source under two classes.** A web profile is of class `generated`
for a research source's binding to it, and the same gateway source, its key,
source and authority, may be held under a second profile, of class `record`,
for another binding (spec/dialect.md §5.1). The dialect's kind `web`, which
Runner refuses by name, is read as an operation of shape `http` through the
gateway's web source; such an operation may name the `record` profile. Each
binding takes its profile's class: the research source's targets are
`generated` and the operation's `record`, each lineage entry records its
binding's class, `targetsByClass` counts each target under it, and a release
freezes both profiles, which `verify-run` must be given. A retained response
that names the `record` profile is `profile-mismatch`, since the research
source is not bound to it; an operation bound to the `generated` profile has
`generated` targets, which a target must admit.

**Binding at import.** A dialect is published with its research sources
unbound, naming no profile, and an installation binds it at import
([above](#dialect-version-3)): the binding document gives each research source
exactly `profile`, `profileDigest` and `webProfiles`. The bound dialect is the
published one with those three added and every other member as written: a
research source has no catalog names to remove. The preparation commits the
bound dialect alone, by its digest, with every AI and web profile it assigns;
neither the published dialect's digest nor the binding document's. Rebinding one
assignment changes the bound dialect and its digest.

**The research record.** A research source's acquisition is the research record
its caller assembles, `R`, given as the source's `response.result`:

```json
{"response": {"result": {
  "fields": {"employee-count": {"status": "found", "value": 240, "cites": [0]}},
  "responses": [{"profile": {"id": "assistant", "digest": "sha256:…"},
                 "request": {…}, "result": {…}, "receipt": {…}, "salts": {"args": "…"}}]
}}}
```

`responses` are at most 64 retained responses, in the order the run made them,
each exactly the profile it came through, by id and digest, the request it made,
the result, the receipt a gateway signed and the salts. `fields` answers the
declared fields: each entry `found`, with `value` of the declared type and one to
64 distinct indexes into `responses`; `not-found` or `stale`, with no value and
zero to 64 indexes; or `conflicting`, with two to 64 observations, `{value,
cites}`, that do not all agree, and `cites` of its own `[]`. Every required field
has an entry. `null` is never a value; zero, `"0"`, `false`, `""` and `[]` are
values of their types, and none means `not-found`. The record's own `receipt` and
`salts` are present beside `result` when the record came back through a gateway
source, under the AI profile, over the source's request and the whole record.

**The replay.** The dialect's own checks come first: its form, its profiles and
its binding, which a binding at import and preflight hold before any record is
read, so that a binding by a wrong digest is `profile-mismatch` whatever the
record holds. Then Runner holds each research record to every maximum of the
specification's §12 (`input-over-bound`): on its bytes, every number literal and
the nesting, and on the record, its nesting, its responses, its answers and every
length and count §12 names, the retained results included; then to every form
(`input-malformed`); and then each retained response's profile to the source's
assignments (`profile-mismatch`). It then checks each retained response, in the
order the record retains it, as it checks an operation's acquisition, under that
response's own profile and over that response's own request: its result present
(`acquisition-missing` otherwise); its receipt's times whole seconds in UTC, its
signature, its source, authority, shape and endpoint, its adapter equal to the
profile's as a whole object, its commitment to the request and its digest of the
result (`acquisition-invalid`); its observation and serving times each within the
source's `maxAge` before the preparation's instant and 30 seconds after it, with
no rule between the two (`acquisition-stale`); and
its place in the preparation's sessions, as every receipt's
(`acquisition-sessions`). Then the record's own receipt, when it has one. Each
refusal names the specification's code at its end, so that it can be read beside
a verifier's finding. The read then applies to `R`: a copy or a rule, reading
`/fields`, a declared field's entry, its `status`, its `cites`, its `value` and what
is below it, and, in a condition only, an observation's value
(`/fields/<name>/values/<i>/value`); no read takes a value from under `values`, so
that a conflict is never resolved but by a rule that says how. An unwrap's string,
and the nesting and the number literals of the value it holds, are measured as it
is unwrapped (`input-over-bound`), apart from a pointer that resolves to no string
or a string that holds no JSON value (`read-failed`). A reconciliation,
`{"sources": [earlier research sources], "rule": R}`, reads `{"current": R,
"sources": {…}}`, a skipped source's record absent; its rule guards each value it
selects as `found`, names what every other status and absence does, and writes
fact targets only. Each target is of class `generated`, with generated influence,
and must admit `generated`. The lineage of each target names, as `receipts`,
every citation the source adds, each retained response's in order and then the
record's own, which is also its `receipt`; the preparation's `cites` follow the
order of sources, each research source's citations in that order.

`verify-run` replays the same record at the export's instant, under the profiles
it is given, binding the import again, and so recomputes the preparation; a
changed retained result, request or receipt, or a field changed under the
record's own receipt, is refused as `acquisition-invalid`. Without a receipt of
its own, the record's answers and the membership and order of its responses are
the caller's say: a changed answer that a read uses changes the preparation, and
one no read uses need not.

**What Runner does not do.** It does not run the recipe, ask the model or read a
page; it does not check that a model answered, which model it was, or that an
answer is right, complete or current; it does not check that a cited response
supports the value it is cited for, that the retained responses are every one the
run made, or that the caller did not choose among runs; and it acquires no
research source in the background: a job's background acquisition refuses one,
`research_not_acquired`. `POST /v1/inputs/next` names a research source still to
supply, with its request, the recipe, for the caller to run. What a preparation of
a research source establishes is the least an acquisition of class `generated`
establishes (spec/dialect.md §13): that each receipt holds its request and its
bytes under its trusted profile, and that the model and capabilities the source
declares match the profiles bound.

**An endpoint scope** (spec/dialect.md §5.1, §5.2 check 3, §11, §12 and §13:
RFC 0018 round 15, judgment-pack-spec#207 at `56bec90`, its page path held to
round 16, judgment-pack-spec#215 at `4bec33a`; runner #141, #152). A page
profile may carry `endpointScope` in place of one exact `endpoint`, so that one
reviewed profile verifies the reads of more than one URL:

```json
{"id": "pages", "class": "generated", "shape": "http", "source": "web",
 "adapter": {"name": "adapter-web", "…": "…"}, "endpoint": null,
 "endpointScope": ["https://docs.example.com/guides"],
 "research": {"capabilities": ["page"]}, "…": "…"}
```

- **The member.** One to 32 distinct entries of at most 2048 bytes each; over
  either bound is `input-over-bound`, counted before any form, on a profile of
  any shape. `endpoint` is written `null` beside it; the member is admitted only
  on shape `http` with `adapter.name` `adapter-web`; a `research` declaration,
  when present, is exactly `["page"]`, and every `generated` profile carrying the
  member has one. Each entry is a prefix in the constrained page form, or exactly
  the wildcard `https://*`, which only a `generated` profile may carry. The form
  is `https://`, a host of two or more dot-separated labels, each of 1 to 63
  ASCII letters, digits and hyphens that starts and ends with a letter or digit,
  the last starting with a letter; then nothing, `:443` or `:` followed by
  nothing; then nothing or a path that begins with `/`. It has at most 2048
  characters from U+0021 to U+007E, and no user, query, fragment, backslash, IP
  literal, other port or `%` without two hexadecimal digits after it. The path
  has no escaped slash or backslash, `%2f`, `%2F`, `%5c` or `%5C`, anywhere in
  it. Split at each literal `/`, no segment is a dot segment, one or two tokens
  each `.`, `%2e` or `%2E`, and no segment's part before its first `;`, `%3b`,
  `%3B`, `%3f`, `%3F`, `%23` or `%00`, whichever comes first, is one. So `..`,
  `.%2E`, `..;x`, `.;`, `%2e%2e;`, `..%3bx` and `.%00` are refused as segments,
  and `page;v=1`, `x;..`, `x%3b..`, `...;x` and `a%2eb` are not. Nothing is
  decoded: every other escape, `%2e` and `%2E` outside a dot segment included,
  stays literal bytes and supplies no segment boundary. Anything else, `null`
  and `[]` included, is `input-malformed`. So is a configured or registered
  scoped profile with an entry round 16 refuses, one an earlier Runner admitted
  such as an entry with an escaped slash. A registered one is set aside when
  Runner opens its store, reported and never bound, and the store opens with
  the others ([A registered profile this Runner
  refuses](#a-registered-profile-this-runner-refuses)); a configured one
  refuses to start, naming the profile and why. Every path
  that takes profiles holds the member alike: an installation's at start and at
  registration (`POST /v1/input-profiles`),
  `verify-run`'s `--profiles`, and `verify-preparation`'s, which are digested
  over their canon bytes. Runner's own limits on an installation's profiles,
  such as 32 KiB each, stay on the live paths alone. The whole scope, its
  entries and their order, enters the profile's digest. A changed scope is
  another profile, which every binding must name anew.
- **The binding.** Such a profile binds a research source's `page` assignment;
  the dialect's kind `web`, which §5.1 also admits it on, Runner refuses by name.
  Assigned for `answer` or `search`, or bound to an operation or a selected file,
  it is `profile-mismatch`, and so is a `record` profile assigned to research, as
  any is. `search` and `answer` keep their exact provider endpoints.
- **Check 3.** A receipt verified under such a profile, a retained page
  response's, names as `acquisition.endpoint` a string in the constrained page
  form that an entry admits. Its adapter and shape are compared exactly, as
  ever. A failure, an endpoint outside the form included, is
  `acquisition-invalid`; one form (`pageEndpoint`) holds an entry and an
  endpoint alike. A prefix admits an endpoint when the hosts are equal,
  ASCII `A` to `Z` compared as `a` to `z`, no port, `:443` and `:` alike denoting
  port 443; and when the prefix's path is absent or `/`, or the endpoint's path
  equals it or begins with it followed by `/`, or, the prefix ending in `/`,
  begins with it. So `/docs` admits `/docs` and `/docs/x`, never `/docsx`.
  Paths are compared byte for byte, case and percent spelling included, nothing
  decoded or normalized, and no subdomain matches. The wildcard admits every
  endpoint in the form, of any host, and asserts no public reachability: no
  name is resolved. One matcher (`endpointInScope`) serves a run, an import,
  `verify-run` and `verify-preparation`, written from the text with no URL
  library. The endpoint held is the one the receipt names: the final URL after
  followed redirects, its query removed, as the gateway's web adapter writes it.
  So a page requested inside the scope whose redirect ends outside it fails.
  Without `endpointScope`, check 3 is the exact comparison it was, and the
  profile's form and digest are unchanged.
- **Admission before acquisition is the caller's.** Runner sends no page
  request. It reads a research source's retained responses as its caller
  assembled them. The one source it acquires itself, an operation, through the
  gateway in the background or in a workflow, cannot be bound to a scoped
  profile: its plan refuses one, `profile-mismatch`, before any source is called.
  A caller that reads pages for a research source, such as Desk's shared
  executor, MUST check every requested page URL against the page assignment's
  scope before it sends the request (§5.1). The URL is in the endpoint form,
  optionally followed by `?` and a query of characters from U+0021 to U+007E
  other than `#`, each `%` followed by two hexadecimal digits, and is at most
  2048 bytes. It is matched with only its first `?` and what follows removed,
  and committed unchanged. An invalid or out-of-scope URL fails as
  `acquisition-invalid` before any acquisition for it, every discovered URL
  alike. A read reached through the gateway's grounding redirect needs that
  redirect's endpoint in the scope, or the wildcard. Replay does not hold the
  requested URL to the scope: it holds the receipt's endpoint, and check 4 the
  request's bytes. A receipt outside the scope that a caller retains anyway is
  refused at verification, `acquisition-invalid`, on every path above.
- **What it establishes** (§13): that each receipt's final endpoint lay in the
  installation's reviewed scope, as the gateway's adapter testified under its
  signature. It does not establish the page's content or relevance, that the
  host is public, anything about the requested URL's scope or intermediate
  redirects, or that the caller checked admission. The scope holds the URL as
  written, not what a server serves for it: the form refuses the spellings above,
  but double encoding such as `%252e`, an overlong or full-width dot or solidus
  (`%c0%ae`, `%ef%bc%8e`, `%ef%bc%8f`) and a server's own rewriting remain the
  operator's, as the gateway's redirect policy is. A server that folds path case
  causes a false refusal, not an escape.

**The vectors.** The research vectors
([`vectors/preparation`](../vectors/preparation/README.md)) are the first of the
kind: twenty-six runs of the specification's two examples, `gtm-company-person`
and `work-item-triage`, recorded from responses a stand-in served in the tests'
process, each evaluated, signed, witnessed and bound, and two findings made from
them. The six endpoint-scope vectors hold the scope: two runs of one research
source reading two pages under one scoped page profile, two paths of one origin
under a prefix and two origins under the wildcard, and four refusals made from
the first, of an endpoint outside the prefix, of a redirect that ends outside
it, of a changed scope and of a changed request.

## Numeric and resource profile

V1 still preserves fractional and large integer values. V2 claims, rules,
request arguments and signed Gateway envelopes use Gateway canonical JSON:
integers in ±(2^53−1), no floating literals, code-point key order, exact Unicode.
There is no implicit numeric conversion. Explicit decimal strings can represent
money or measurements. Migrating an arbitrary v1 mapping to v2 is not automatic.

Unwrapped artifacts may contain fractional numbers for rule comparisons; copying
one into a claim fails. Runner additionally limits numeric tokens to 128
characters and exponent magnitude to 308 before reference-rule arithmetic.
The vendored contract itself is unchanged.

Limits: 2 MiB aggregate input, 128 KiB mapping, 16 sources, 64 parameters per
scope, 64 clauses per rule, 64 children per compound condition, four unwraps,
200,000 bytes per selected document/unwrap string, value nesting at most 32
(with 64 levels for outer API/export envelopes), 256 fact
targets and 128 evidence targets. Duplicate keys and malformed Unicode are refused.
No acquisition or network wait holds a SQLite transaction or dispatcher slot.

## Time, sessions, errors and retries

This first slice intentionally uses **receipt-only verification**. It does not
claim a sealed/complete session, fresh session ownership, absence of omitted
attempts or proof that a caller did not choose among multiple valid responses.
The acquisitions of one input are in one of two forms, and one receipt cannot
stand in for two sources:

- **they share a session**, at any call indexes that differ. Desk's preparation
  leaves them so;
- **each is alone in a session of its own and is that session's first call**
  (call index zero). Runner leaves them so when it acquires unattended, on
  either path: it names a session for each acquisition, takes the answer only
  as that session's first call, and asks the gateway to seal the session after.

An input in neither form is refused at the first source, in the mapping's order,
that leaves both: two acquisitions that share a session beside one that does not,
or, among acquisitions of sessions apart, one that is not its session's first
call. One acquisition alone shares a session with itself, and is taken at any
call index, as it was. A receipt's `sessionId` is a string and is read as given, of any content:
the dialect does not hold it to the gateway's token form (spec/dialect.md §5.2), so two
receipts share a session when their strings are equal, and the citation carries the string
unchanged. A `sessionId` that is not a string makes the receipt malformed (`acquisition-invalid`),
before the time and session rules. The form is read from the receipts and from nothing else, so whoever
verifies an export later reads the same form. Neither form says a session is
sealed or complete, as stated above: a caller that asks twice chooses which
answer to submit, in one session or in two.

Citations are recorded by call index, and those of equal index in the mapping's
order of sources. A preparation with a research source records them in the order
of sources instead ([below](#research-sources)). Cached responses can be reused within their source's `maxAge`.
`maxAge` is required, from 1 through 86,400 seconds. A receipt's observation time
(`acquisition.observedAt`) and its Gateway serving time (`servedAt`) are each a
timestamp of whole seconds in UTC, `YYYY-MM-DDThh:mm:ssZ`, that names a time
(spec/dialect.md §1): a fraction of a second, an offset in place of `Z` or a date
that does not exist fails preparation as invalid, not stale, whatever the source's
kind. Each is then held against the preparation's instant, `verifiedAt`: no more
than the source's `maxAge` before it and no more than 30 seconds after it, for
future clock skew, the edges inside. No rule joins the two, so an observation long
after its serving reads when both are within that window; either outside it fails
preparation as stale (spec/dialect.md §5.2).

Runner supplies whole-second UTC `runAt` only to derivation rules. It is the
input verification instant before queue admission, retained as `verifiedAt`.
It is prohibited in acquisition templates, resolving the caller-before-acceptance
circularity without introducing a session-intent API. Freshness is assessed then,
not when the queued evaluator later starts. Rule `freshWithin` retains its own
strict no-future semantics. A long queued wait does not silently reacquire data.

On dispatcher restart, retained preparation is recomputed against the frozen
release profiles at its original verification time. New submissions require the
current configured profiles still to match the release. Historical verification
uses independently supplied historical trust configuration.

Malformed rules fail preview. Bad proof, mismatched request/identity, stale data,
failed unwrap, mistyped dependencies and derivation rejection fail preparation;
they do not become policy unknowns and do not queue an evaluation. Rejected API
submissions return a bounded problem and are not operational run records. A
valid rule may deliberately produce `unknown` or `absent`.

V2 idempotency fingerprints the submitted input before projection, excluding
server-computed `preparation`. Resubmit the same source envelope and key, even
when its proof has since expired. The original accepted run is returned.
Reusing a key with different inputs returns 409. Reacquiring a source is a new
submission with a new key. A retry does not consume a selection grant again.

## Release checks, runtime and offline verification

The verified sample fixes the mapping and trusted profiles. Runtime's inventory
is obtained from the exact frozen pack. Every candidate fact pointer must be
covered by a target/ancestor or acknowledged in `unmapped`; evidence requirements
must be mapped or listed in `unmappedEvidence`. Undeclared evidence is refused.
Root and partially mapped aggregate pointers generate explicit review warnings.
A sample whose derivation has fact targets and yields none of them adds, after
the others, the review warning `The sample derived no fact: the release's sample
shows nothing of how the mapping turns a record into facts.`; it is a warning
and not a refusal, and a mapping with only evidence targets does not get it.
Inventory paths over-approximate actual reads, and an omission is not a guarantee
of an unknown evaluation. Subject binding and row cardinality remain explicit
review obligations, not a search for one `equalsParam` anywhere in the rule.
Mapping readiness is separate from saved behavioral tests and advisory test coverage.

Runner ignores supplied preparation metadata and recomputes it. Supplied facts
or evidence, if present, must equal that computation. The derived facts and
evidence are both the Runtime's inputs: the evidence is the evidence-availability
document, `{}` when no target names a requirement (spec/dialect.md §8.1), and
never left out. `verify-run` holds the run's retained facts and evidence to the
recomputation. One that is present and differs, `null` included, is refused as
supplied input is: `supplied facts differ from the verified derivation` or
`supplied evidence differs from the verified derivation`. One that is left out is
refused too: `retained facts or evidence do not match verified derivation`. The
values are compared as JSON, so the order of their members does not matter. An
earlier export is not repaired into the derived inputs.

A Runner before 0.28.0 left the evidence-availability document out when it was
`{}`. An export whose run retained the derived facts and no `evidence` member,
where the derivation is `{}`, is that shape, and `verify-run` refuses it by its own
sentence: `the export is in the shape a Runner before 0.28.0 made: its run retained
no evidence-availability document where the derivation is {}, and this Runner does
not verify such an export`. Every other difference keeps the sentences above.

A run is held to the same comparison when it is dispatched, after its preparation
is recomputed and before the Runtime is invoked, so it is never evaluated with
facts or evidence other than the derivation's. A run of that earlier shape, queued
before an upgrade to 0.28.0, is not evaluated, with the evidence left out or with
`{}` filled in: it ends `failed` with `reason` `prepared-by-earlier-runner` and the
problem `This run was prepared by a Runner before 0.28.0, which left out its empty
evidence-availability document. This Runner evaluates a dialect run only with the
evidence its preparation derives, {} here, so the run was not evaluated. Submit its
input again: this Runner's preparation derives the document.` Any other retained facts or evidence
that differ end the run `failed` with the problem `retained facts or evidence do not
match verified derivation` and no reason.

Runner retains all source
responses/salts, instantiated requests, parameters, source outcomes and lineage.
Each lineage entry names class, generated influence, presence/omission, reason,
read digest, actual condition `basis`, dependency pointers and verified citation.
`candidateFrom` lists the static possible copy fields; it is deliberately not
labeled actual reads. Exact rule bytes and outcomes allow replay. Unmapped fields
remain identified by the frozen mapping. Briefs exclude raw responses and grants.

Only operational evaluation supplies `--cites`; rehearsal supplies none. Runner
checks that Runtime's retained audit contains exactly the supplied citations,
facts and evidence. No Runtime internals or semantic changes are introduced.

`GET /v1/runs/{run}/verification` exports `{version:2,releaseDigest,release,run}`.
It accepts `?version=` 2, 3, 4 or 5, asked at most once, and serves version 2
when none is asked for. Version 3 adds the audit record's original bytes
([below](#exact-bytes-of-the-audit-record)), version 4 also the run's entry in
the installation's chain of runs ([below](#the-installations-chain-of-runs)),
and version 5 also the record's signature sidecar
([below](#record-signatures)). Any other version, a version asked for more than
once, or a query that is not well formed, is answered 400 `invalid_version`:
"Ask once for verification export version 2, 3, 4 or 5, in a well-formed
query."

The version asked for is the most an export can be, not what it is. A run that
lacks what a version adds is exported at the highest version whose material it
holds, answered 200 like any other. The steps are taken in turn: version 5
needs the record's signature sidecar, or the run is served as version 4;
version 4 needs the run's entry in the chain of runs, or version 3; version 3
needs the audit record's bytes, or version 2. So, asked for 5, a run with its
entry and no sidecar answers 4, a run with no entry answers 3 or 2, and a run
without the bytes, such as one that failed or has not finished, answers 2.
Nothing but the export's own `version` says which was served: read `version`
from the body, never from the request. What each version needs is
[below](#exact-bytes-of-the-audit-record).

A run of a job with no input mapping, or with a v1 file mapping, has no
lineage: no `preparation`, so no mapping digest of mapping v2, no lineage
entries and no citations. Its export carries none of them and says so, with
`"inputs":"not-mapped"`, and is made by the same steps from version 3 on: what
a verifier checks such a run by is its record's bytes, its entry in the chain
of runs and its signature sidecar ([below](#exports-without-lineage)). A run of
such a job that holds no record's bytes, because it failed, was interrupted,
expired or has not finished, or was recorded before Runner kept them, is
answered 422 `not_verified_mapping` whatever version is asked, and so is any
such run asked for version 2 or for no version: "This run does not use mapping
v2, and an export without lineage carries the audit record's bytes: ask for
version 3, 4 or 5 of a completed run that holds them."

Retain a trusted release digest independently, alongside the installation's public
profiles. An untrusted export cannot establish its own public-key or release trust.

```sh
jpack-runner verify-run \
  --file retained-run.json \
  --profiles trusted-historical-profiles.json \
  --release-digest sha256:YOUR_INDEPENDENTLY_RETAINED_RELEASE_DIGEST
```

Verification recomputes the frozen release digest, receipt signatures, exact
arguments/result digests, historical freshness, projection, admission, lineage
and audit input/citation binding. It performs no network request or model call.
It verifies what a reader of the export reads: the export must be exactly what
the runner encodes, so a member named like one of its fields but for case is
refused, and the retained result and audit record are read by exact member names.
Without `--runtime` it reports `verified-inputs`, not policy truth or evaluator
re-execution. An export without lineage is checked as
[below](#exports-without-lineage): without input derivation, and with a report
that says so.

Every retained result disposition must match the audit record, independently of
--runtime; a difference fails with audit-disposition-mismatch. The preparation is verified independently of the disposition, which it does not read: beside the finding the report carries what was checked of the export (targetsByClass, unsignedFreshness, unsignedParameters, binding, runChain, signature), standard error says so, and a --require flag the export fails is added to the error; if the preparation fails its own verification, the report is the finding alone and the error carries both refusals. A refusal before the preparation is verified (the export's envelope, the release's digest or its supplied reviewed-set lock, the record's bytes, chain entry, signature sidecar or Core version) reports alone. The record
signature covers the exact audit bytes, not the export envelope: version,
releaseDigest, release, inputs, chain (entry and checkpoint), run.trigger,
run.schemaVersion, run.id, run.jobId, run.releaseId, run.revision, run.state,
run.input (including source and preparation.verifiedAt), run.createdAt,
run.startedAt, run.finishedAt, run.requestedBy, run.attempt, run.problem, or
run.result members other than disposition (outputVersion, tool, command, status,
experimental, reviewed, reviewedSet, conformanceClaimReference, specVersion,
evaluatorSpecVersion, packId, packVersion, trace, artifact, and any additional
members) are not signed by it. run.audit is checked against run.auditBytes;
run.auditSignatures carries the signature, not a signature over itself. A
record's binding, which Runtime 0.31.0 and later record for a mapping-v2 run, is
under that signature: the SHA-256 of run.input.preparation,
preparation.verifiedAt included, which verify-run recomputes from the export and
refuses on a mismatch; nothing else of run.input is bound by it. The operator,
who holds the key, can recompute a preparation and sign its record again with
the new binding, which only --require-witnessed, against a checkpoint held
independently, shows. Separate release-digest, input, chain and checkpoint
checks bind only what their documented scope states. The Core version a run's
record names, as run.result.evaluatorSpecVersion and as the audit record's
evaluatorSpecVersion, each where present, must be the specVersion the release's
pack declares, 0.2.0-draft, 0.3.0, 0.5.0 or 0.6.0, which selected its
evaluator; a difference fails with evaluator-spec-mismatch.

The audit-disposition mismatch exits 1. Where the preparation verified, the
report is the one a verified export has, with the status
`audit-disposition-mismatch` and `retainedDisposition` `differs-from-audit`:

```text
{"binding":{"status":"matches"},"exactBytes":"not-in-export","exportVersion":2,"retainedDisposition":"differs-from-audit","scope":"retained input derivation and audit binding; not sealed-session completeness or policy truth","status":"audit-disposition-mismatch","targetsByClass":{"asserted":3,"record":0,"generated":0}}
```

Where the preparation failed its own verification too, the report is the
finding alone, and the error carries both refusals:

```text
{"retainedDisposition":"differs-from-audit","status":"audit-disposition-mismatch"}
```

A completed run whose result and audit dispositions are both `null` is refused
as having no disposition; it is not reported as a difference.

Without replay the report says `matches-audit`, which does not establish that the
evaluator decided correctly:

```text
{"binding":{"status":"matches"},"exactBytes":"not-in-export","exportVersion":2,"retainedDisposition":"matches-audit","scope":"retained input derivation and audit binding; not sealed-session completeness or policy truth","status":"verified-inputs","targetsByClass":{"asserted":3,"record":0,"generated":0}}
verified-inputs: the run's inputs match its record. Its retained disposition matches its audit record; the evaluator was not replayed. The run's inputs are the operator's own: nothing here checks them against a source. Exact-byte checks were not possible: a version-2 export carries no original bytes of the audit record, so nothing here gives the digest a gateway receipt names it by. The record's binding is the SHA-256 of the export's preparation, but no signature checked here covers the record: the binding commits the preparation only under a record signature that verifies (--public-key).
```

Verification recomputes every input the same way, but what that establishes
depends on the input's class. `targetsByClass` counts the run's fact and evidence
targets by the `class` its lineage records for each: the class of the source the
target is mapped from. Every target is counted, including one the run has no
value for, and one whose source was skipped because a dependency was
unavailable, which has no response and no citation.

An `asserted` target was typed into the case or read from a local file, and
nothing but the export vouches for it. An export whose asserted inputs were
rewritten after the run, with its preparation, result and audit record
recomputed to match, verifies as the original did, with or without `--runtime`.
A run of a case-only mapping has only asserted targets.

A `record` or `generated` target of a source that was acquired was derived from
a signed response. Verification checks the response's signature, under the key a
trusted profile pins, and derives the target again from that response and from
the dependencies the export retains. Changing the response, or a target's
retained value alone, fails verification. Changing a parameter need not.
Parameters, including the case's, are dependencies, not targets, and are not
counted. One that the source's own request carries unambiguously is committed
to by its receipt, so changing it fails verification; the record it chose
remains the caller's assertion, as above. A request carries a parameter
unambiguously as a whole value (`$param`), or in `$text` that names no other
parameter. Text that names two or more commits none of them: `{{a}}{{b}}`
renders 1 and 23 as it renders 12 and 3. A calculator's signed answer also
commits each parameter its `calculation` binds, since the answer's echo of that
input must equal it. A parameter that a rule reads, and that neither commits,
is not signed: changing it in the export can change a derived target, for
example evidence from `present` to `unknown`, and the export still verifies.
Another source's receipt does not sign it for this one, and a value derived
from such a parameter, through a dependency, is not signed either.

`unsignedParameters` names them. For each source that was acquired and has
targets, and whose rule reads a parameter that the source's own receipt does
not commit, it gives the source, each such parameter's `name` and `kind`, and
how many targets the source maps, with a value or without. A source's receipt
commits a parameter as above: its signed request carries it unambiguously, or
its calculator's signed answer echoes it. Another source's receipt commits
nothing for this one: it signs that source's request, not this source's rule.
A rule reads the parameters its conditions name (`equalsParam`'s `param`,
`freshWithin`'s `asOf` and `maxAge`, at any depth), not those it only declares.
The kinds:

- `case`: a case parameter, as the operator supplied it.
- `local-file`: a fact of an earlier local-file source, which is asserted.
- `upstream`: a fact of an earlier acquired source whose own rule read a
  parameter of one of these kinds. Its value can change with that parameter,
  so it is not signed for this source unless this source's own request
  carries it unambiguously.
- `ambiguous-text`: one of those, which the request carries only in text that
  names another parameter.
- `runAt`: the run's time, which no request can carry. Verification takes it
  from the export's own `preparation.verifiedAt`, so a verdict that reads it,
  such as `freshWithin`, rests on the time the export says it was prepared.
- `upstream-runAt`: a fact of an earlier acquired source whose own rule read
  `runAt`, and no parameter of the operator's.

A fact of an earlier acquired source that its rule derived from signed values
alone, or copied from its response, is not listed. A skipped source, and a
calculator that did not compute, whose rule was not applied, read nothing, and
are not listed. The member is worked out from the frozen mapping and the run's
outcomes, so the stored lineage is as it was, and it is present only when a
source is listed:

```text
"unsignedParameters":[{"source":"vendor","parameters":[{"name":"runAt","kind":"runAt"}],"targets":2},{"source":"registry","parameters":[{"name":"region","kind":"case"},{"name":"vendorId","kind":"ambiguous-text"}],"targets":1}]
```

When any target is asserted, the line on standard error says so: as above when
all are, or how many, for example `1 of the run's 3 inputs is the operator's own:
nothing here checks it against a source.` For the member above it adds `1 of the
run's 3 inputs was derived by a rule that reads a parameter resting on the
operator's say, which its source's receipt does not commit: nothing here checks
that parameter against a source.` and `2 of the run's 3 inputs were derived by a
rule that reads runAt, or a value derived from it, which rests on the export's
own verification time.` When there is neither, the line is as it was.

`unsignedFreshness` names the instant freshness was judged against (#55).
Preparation judges each verified acquisition's observation and serving times,
and each table of a calculator that computed, against one instant, which it
retains as `preparation.verifiedAt`, and verification recomputes the
preparation at the instant the export supplies. Without the record's binding
([below](#record-signatures), "The preparation's binding"), no signature covers
that member: the record signature covers the audit record's bytes, which do not
otherwise carry it, a receipt signs its own source's times, and the chain entry
binds the record's digest. A preparation recomputed at another instant, its facts,
evidence and citations unchanged, verifies as the original does, signed and
witnessed. So freshness is consistent with the instant the export supplies;
nothing establishes that instant was the admission instant. The member is
present for every run with a verified acquisition that was not skipped,
whatever reads the source, a copy as much as a rule; a local file is not one.
It is absent for an export without lineage. It gives the member it names,
the instant, and each such source in the mapping's order, with its `checks`
(`acquisition`, and `calculation` for a calculator that computed) and how
many targets it maps, with a value or without. The line adds, for example,
`Acquisition and calculator freshness for 1 source were judged against
preparation.verifiedAt, which the export supplies and no signature covers:
freshness is consistent with the instant the export supplies; nothing
establishes that instant was the admission instant.` It is a report, not a
refusal. From Runtime 0.31.0 on, the record commits the preparation, its
instant included, through its binding (runtime #263, ADR-0050). For a record
whose binding matches and whose signature verifies under `--public-key`, the
line says instead that freshness was judged against `preparation.verifiedAt`,
`which is committed in the signed record: the record's binding is the SHA-256
of the export's preparation, and its signature verifies.` A preparation
recomputed at another instant is then refused, as `binding-mismatch`. A record
without a binding reads as this paragraph says.

```text
"unsignedFreshness":{"against":"preparation.verifiedAt","verifiedAt":"2026-10-11T12:00:00Z","sources":[{"source":"fx","checks":["acquisition","calculation"],"targets":3}]}
```

Add `--runtime /absolute/path/to/jpack` to replay the disposition too, for a
completed run. The executable's bytes are hashed and it is refused unless the
digest is the release's `runtimeDigest`; the copy that was hashed is the one run.
It evaluates the verified facts and evidence under the release's frozen pack,
configuration and lock as a rehearsal (`jpack experimental evaluate --rehearsal`),
in a private directory under the system's temporary directory (`TMPDIR`) that is
removed after. A rehearsal appends no audit record; an answer not labelled as a
rehearsal, or an audit record left anyway, is refused. Nothing is written to a
Runner store. The canonical disposition is compared byte for byte with the one the
run's result retains and the one its audit record retains:

```text
{"binding":{"status":"matches"},"exactBytes":"not-in-export","exportVersion":2,"retainedDisposition":"matches-re-execution","scope":"retained input derivation, audit binding, and the retained disposition against a re-execution by the release's Runtime; not sealed-session completeness or policy truth","status":"verified-disposition","targetsByClass":{"asserted":0,"record":3,"generated":0}}
verified-disposition: the run's inputs match its record, and the release's Runtime, given them again, decides what the record says. This does not say the inputs or the policy are true. Exact-byte checks were not possible: a version-2 export carries no original bytes of the audit record, so nothing here gives the digest a gateway receipt names it by. The record's binding is the SHA-256 of the export's preparation, but no signature checked here covers the record: the binding commits the preparation only under a record signature that verifies (--public-key).
```

When the replay differs, the command exits 1, reports `"status":"disposition-differs"`
with `"retainedDisposition":"differs-from-re-execution"`, and names the failure
on standard error. `verified-disposition` adds one statement to `verified-inputs`:
the release's Runtime, given the verified inputs, decides what the record says.
It is not policy truth. Nor does it say more of asserted inputs than
`verified-inputs` does: the report counts them and the line names them the same way.

Add `--require-sourced` to refuse a run with an asserted fact or evidence target,
or with a target of an acquired source whose rule reads a parameter of the kind
`case`, `local-file`, `upstream` or `ambiguous-text`. Verification is otherwise unchanged;
the refusal exits 1, reports its own status, and names on standard error how many
targets it refuses. It comes before any re-execution, so with `--runtime` the
executable is not run:

```text
{"binding":{"status":"matches"},"exactBytes":"not-in-export","exportVersion":2,"retainedDisposition":"matches-audit","scope":"retained input derivation and audit binding; not sealed-session completeness or policy truth","status":"inputs-asserted","targetsByClass":{"asserted":1,"record":2,"generated":0}}
runner: inputs-asserted: 1 of the run's 3 inputs is asserted, and --require-sourced refuses it: nothing here checks it against a source
```

A target derived from an unsigned parameter is refused as `parameters-unsigned`.
When a run has both, the status is `inputs-asserted`, and the report's members
show both:

```text
runner: parameters-unsigned: 1 of the run's 3 inputs was derived by a rule that reads a parameter resting on the operator's say, which its source's receipt does not commit, and --require-sourced refuses it: nothing here checks that parameter against a source
```

An asserted target is refused whether or not the run has a value for it: an
omitted value is the operator's say as much as a present one. Without the flag
nothing is refused that was accepted before. What it lets through:

- A `generated` target: its receipt says what the generating source answered,
  not that the answer is true.
- A `record` or `generated` target whose source was skipped: it has no value,
  rather than an asserted one, and no receipt.
- A target whose rule reads `runAt`, or `upstream-runAt`, and no other unsigned
  parameter. `runAt` is exempt so that freshness checks that use it are not
  refused. The report and the line say that such a verdict rests on the
  export's own verification time.

The export includes private case/request values and consumed grant salts;
distribute it only to intended reviewers. Public keys alone do not authenticate an export's
choice of policy or its historical verification time.

### Exact bytes of the audit record

A digest of an audit record, such as the `decision.recordDigest` by which a
gateway action receipt names the record it relied on, is the SHA-256 of the
bytes the Runtime wrote: the record's line in the attempt's audit trail,
without the newline that ends it. The Runtime writes `&`, `<` and `>` as they
are. Runner keeps the record parsed, as `run.audit`, and encodes it again with
them escaped: the same JSON value, with other bytes and another digest. With
Runtime 0.24.0 this happens, for example, when the pack's identifier holds an
`&`. A run's facts reach the Runtime as Runner encoded them, already escaped,
and are recorded so.

So a run also keeps the record's line exactly, as `run.auditBytes`, in standard
base64. Base64 rather than a JSON string: every JSON encoder passes it through
unchanged; it carries any bytes, including bytes that are not UTF-8, which no
JSON string can; and it decodes in one step to the bytes a digest is taken
over. `GET /v1/runs/{run}` shows it; run lists and briefs leave it out. A run
recorded before Runner kept the bytes has none, nor does a run that did not
complete. An attempt's trail that is not the record's one line, ended by a
newline, still parses, but no line of it is the record: Runner refuses such an
evaluation, and the run fails rather than completing without the bytes. Runner
0.4.0 recorded such a run completed, without them.

The verification export has four versions:

- **Version 2**, served when no version is asked for and for `?version=2`, is
  the export Runner has always made, byte for byte. It carries no original
  bytes: its readers decode it strictly and accept only version 2, so a new
  member would break them.
- **Version 3**, served for `?version=3`, carries `run.auditBytes` beside the
  parsed `run.audit`. A run that holds no bytes is exported as version 2 even
  then: nothing is made up in their place.
- **Version 4**, served for `?version=4`, is version 3 with the run's entry in
  the installation's chain of runs ([below](#the-installations-chain-of-runs)).
  A run with no entry is exported as version 3, or version 2, even then.
- **Version 5**, served for `?version=5`, is version 4 with the signature
  sidecar of the run's audit record, `run.auditSignatures`
  ([below](#record-signatures)). A run with no sidecar is exported as version
  4, or 3, or 2, even then.

An export of a run without lineage is version 3, 4 or 5 with one more member,
`"inputs":"not-mapped"`, and never version 2
([below](#exports-without-lineage)).

Any other `version`, `version` asked for more than once, or a query that is not
well formed, is refused with `invalid_version`. How a caller tells which version
it received, and which runs have no export, is
[above](#release-checks-runtime-and-offline-verification).

Version 3 is larger than version 2 by the bytes, in base64. It is held to the
8 MiB that version 2 is held to, beside the member carrying the bytes, which
are held to the 8 MiB of an audit trail that Runner reads. So `verify-run`
reads a version-3 export of up to about 18.7 MiB, and accepts as version 3 any
export that it accepts as version 2. Version 5's sidecar is held to 16 KiB
beside that, and the export is held to 8 MiB beside it.

`verify-run` accepts all four, and checks each as above. Of a version-3, 4 or 5
export it also checks that the bytes are one line, with neither a line
feed nor a carriage return, that they parse as strictly as the export does, and
that they are the same JSON value as `run.audit`. Otherwise it refuses the
export. Its report gives their SHA-256 as `recordDigest`, the digest a gateway
receipt would name for those bytes. Of a version-3 export:

```text
{"exactBytes":"matches-record","exportVersion":3,"recordDigest":"sha256:58ceb36b8c45956df5d6efb6d5b0fcce47e7f5c4ced7f39fa4c11c3286e12a6d","retainedDisposition":"matches-audit","scope":"retained input derivation and audit binding; not sealed-session completeness or policy truth","status":"verified-inputs","targetsByClass":{"asserted":3,"record":0,"generated":0}}
verified-inputs: the run's inputs match its record. Its retained disposition matches its audit record; the evaluator was not replayed. The run's inputs are the operator's own: nothing here checks them against a source. The export's bytes of the audit record parse to the record. Their SHA-256 is sha256:58ceb36b8c45956df5d6efb6d5b0fcce47e7f5c4ced7f39fa4c11c3286e12a6d: a digest held independently, such as a gateway receipt's, shows whether they are the bytes the Runtime wrote for this run.
```

Of a version-2 export it reports `"exactBytes":"not-in-export"` and no
`recordDigest`, and the line on standard error says that exact-byte checks were
not possible, as in the examples above. What the line says of the bytes comes
after what it says of asserted inputs and unsigned parameters, and before what
it says of the run's entry in the chain of runs and of its record signature.

What version 3 establishes is narrow. The bytes it carries are consistent with
the record it exports, and their digest is the one a gateway receipt would name
for those bytes. Bytes that were changed have another digest, and fail a
comparison with an original digest held independently of the export, such as a
gateway receipt's. `verify-run` reads no receipt: that comparison is the
reader's step. Without it, version 3 does not establish that these are the
bytes the Runtime wrote for this run, nor that the record belongs to this run:
nothing binds the run to the record beyond the checks above. Another run of the
same release with the same inputs could supply its own record and bytes. Bytes
re-encoded without changing their value, with other whitespace or an escaped
`&`, also verify, with another digest, without `run.audit` being rewritten.

### The installation's chain of runs

Each attempt has its own audit directory, never reused, so the Runtime's trail
inside it holds one record: as a chain it says nothing about the installation's
history (Runtime ADR-0047). Runner keeps a chain of its own over the runs it
retains. Each completed run is given one entry, a line of compact JSON:

```text
{"entryVersion":"1","trail":"68e77cefed3b0f20750d9b61ffceec38","sequence":3,"previous":"sha256:…","kind":"run","run":"run_…","auditDigest":"sha256:…"}
```

- `trail` is the chain's identity, 128 random bits in hex, minted with the
  first entry and carried by every entry after it.
- `sequence` is the entry's place in the chain, from 1.
- `previous` is the SHA-256 of the exact bytes of the entry before it, without
  a newline, and of nothing for the first entry.
- `run` is the run's id, and `auditDigest` the SHA-256 of its audit record's
  exact bytes, `run.auditBytes`: the digest a gateway receipt's
  `decision.recordDigest` names the record by.

These are the Runtime's rules for its own trail, and the Runtime's checkpoint,
`{"checkpointVersion":"1","recordDigest","sequence","trail"}` in its RFC 8785
canonical form, names an entry the same way: the SHA-256 of the entry's line,
its sequence and its trail. So one verifier's understanding carries over. A
Runtime whose `jpack audit verify` takes `--trail` (after 0.25.0) reads Runner's
chain as a chained trail, and holds it to the same checkpoints. A test holds
Runner to such a Runtime, and skips under one without that command, as under
Runtime 0.25.0 and earlier; CI pins 0.26.0, which has it (#35). An entry is read
by its members, as JSON reads them, and every digest is over the bytes as
stored, never over a re-encoding.

**Where the chain lives, and how it holds.**

- It is the `run_chain` table of the store's SQLite database: one row per
  entry, holding its line's exact bytes. It is backed up and restored with the
  rest of the store. A transaction covers the run and its entry, which a
  separate file could not share.
- An entry is appended in the transaction that records its run as completed,
  after the evaluation, once the record's bytes are kept. Every run recorded
  completed has its entry. A crash leaves both or neither. If the append fails,
  the completion is not recorded either. The dispatcher stops, as on any
  storage error, and after a restart the run reads interrupted, like any run
  whose completion was not recorded. A completion without the record's exact
  bytes fails the same way, though the evaluation refuses such a trail first.
- Nothing is held in memory. Each append reads the last entry inside its
  transaction, continues its trail and sequence, and links to its line, so a
  restart changes nothing.
- SQLite serializes write transactions. Runner holds the store's installation
  lock, and its database handle has one connection, so two appends never read
  the same last entry. The sequence is also the table's key, and a run's id is
  unique in it. No sequence is repeated or skipped.
- Runner does not chain after a last entry it did not write, or one that is not
  at its own sequence. The dispatcher stops instead.
- Failed, interrupted and expired runs are given no entry: Runner retains no
  audit record for them, though an attempt's directory may hold one.
- Runner writes no entry it would not read back. A run's id that would make one
  is refused like a failed append.

**Runs recorded before this release** have no entry, and are never given one:
they are unchained. Asked for version 4, such a run's export is version 3, or
version 2 without the record's bytes. Nothing is made up in the entry's place.
`verify-run` reports such an export as before. It refuses `--chain`, `--expect`
and `--require-witnessed` for it, and says the run is unchained.

**A deleted run.** Runner deletes no run and no entry, and any future pruning
of runs must keep their entries. A run removed from the store keeps its entry,
which still names it, and asking for its export answers `410 run_not_held` with
the entry's sequence. An entry removed leaves a gap, which fails the sequence
and `previous` of the line after it. Some removals leave a consistent chain,
which only a checkpoint held from before the change detects:

- an entry removed with every later entry rewritten to close the gap
  (`checkpoint-record-mismatch`, or `checkpoint-beyond-chain`);
- the last entries removed, or an older copy of the store restored
  (`checkpoint-beyond-chain`).

**The export.** Version 4 is version 3 with one more member:

```text
"chain":{"entry":"<the entry's line, in base64>","checkpoint":{"checkpointVersion":"1","recordDigest":"sha256:…","sequence":3,"trail":"…"}}
```

The checkpoint is the entry's own. It is a function of the entry's bytes, so
every export of the run carries the same one. Version 3's readers decode
strictly and accept only versions 2 and 3, so the entry needed a new version,
and versions 2 and 3 are byte for byte what they were. The entry is held to
1024 bytes, beside the 8 MiB the rest of the export is held to.

`GET /v1/run-chain` serves the whole chain as `application/jsonl`: every entry's
line, exactly as stored, each ended by a newline. It is read in pages. Rows are
only appended, so the answer is the chain as it stood at some moment during the
reading. A failure after the answer began aborts the transfer rather than
shortening the chain. Desk does not pass this route through yet.

**Verification.** For a version-4 export `verify-run` checks the following:

- The entry is one Runner writes, names this run and the SHA-256 of the
  export's `run.auditBytes`, and the checkpoint is the entry's. Otherwise it
  refuses the export.
- With `--chain <file>`, the chain as `GET /v1/run-chain` served it. Every line
  must be an entry at its own sequence, of the trail of the entry before it,
  linked to that line's exact bytes (the first to the SHA-256 of nothing). No
  run may be named twice. The line at the run's sequence must be the export's
  entry, byte for byte.
- With `--expect <file>`, which may be given more than once, the checkpoints a
  holder kept, one per line, as the Runtime's `audit verify --expect` reads
  them. Each must name an entry of its trail that has its digest. Without
  `--chain`, each must name the run's own entry: one at another sequence is
  checked only along the chain, and is refused without one. Along the chain, a
  checkpoint beyond its end fails, as a chain cut short.
- `--require-witnessed` refuses a run whose entry no held checkpoint covers.

A check that fails refuses the run with `"status":"chain-invalid"` and its named
findings, before any re-execution. `--require-witnessed` refuses with
`"status":"unwitnessed"`. The report's `runChain` member says what was checked,
and the line on standard error says what that establishes:

```text
{"exactBytes":"matches-record","exportVersion":4,"recordDigest":"sha256:…","retainedDisposition":"matches-audit","runChain":{"checkpoint":{"checkpointVersion":"1","recordDigest":"sha256:…","sequence":1,"trail":"…"},"findings":[],"findingsTotal":0,"scope":"one-supplied-entry","status":"valid","witnessed":false},"scope":"retained input derivation and audit binding; not sealed-session completeness or policy truth","status":"verified-inputs","targetsByClass":{"asserted":3,"record":0,"generated":0}}
verified-inputs: … The export's entry in the installation's chain of runs, at sequence 1, binds this run to those bytes. Only that one supplied entry was checked, which establishes nothing against the operator, who keeps the chain and could have written the entry with the export: a checkpoint held independently, supplied with --expect, would. The report gives the entry's checkpoint, for a holder to keep from now on.
```

The scope is `one-supplied-entry` with neither flag, `one-supplied-chain` with
a chain and no held checkpoint, and `checkpoint` with held checkpoints.
`witnessed` is true only when every check passed and a held checkpoint at or
after the entry's sequence covers it. With `--chain` the member also gives the
chain's line count and the checkpoint of its last line, and with `--expect` how
many checkpoints were supplied and matched, and the highest sequence they reach.

**What the chain establishes, and what it does not.**

- **Without a held checkpoint, nothing against the operator.** The operator
  keeps the store and the chain. They can write an entry with the export, or
  rewrite the chain from any point with every link recomputed, so that one
  supplied entry, or one supplied chain, is consistent. `one-supplied-entry` and
  `one-supplied-chain` show only that.
- **With a checkpoint held independently of the operator that covers the run's
  entry**, the entry is the one that existed when the checkpoint was made, and
  so is the digest of the record's bytes it names. Rewriting the record, moving
  the entry to another run, and removing or rewriting an entry the checkpoint
  covers all fail.
- **What no check here shows:**
  - that a checkpoint was held independently: `verify-run` cannot tell who
    supplied it;
  - when a checkpoint was made;
  - anything after the last held checkpoint: those entries are unwitnessed, and
    entries removed from the end since are missed unless a held checkpoint
    names them;
  - that the record's bytes are the ones the Runtime wrote, beyond what Runner
    kept;
  - that the inputs or the policy are true, or anything about the run's result
    that its record does not hold;
  - anything about a run that never reached the chain: an operator who controls
    Runner when a decision is made controls what it records.

Getting a checkpoint to a holder is the operator's step, as for the Runtime's
trail (ADR-0047 §2a, C4). Hand the export's checkpoint, or that of any line of
`GET /v1/run-chain` (its trail, sequence and SHA-256), to the counterparty, an
auditor, or a store the operator does not control. A checkpoint the operator
keeps proves nothing to anyone who does not trust the operator.

### Record signatures

With a signing key, the Runtime signs each chained record it writes (Runtime
ADR-0047 §2b): it appends a line to `signatures.jsonl`, beside its trail, that
signs the record's trail, its sequence and the SHA-256 of its exact line bytes
with Ed25519. Runner gives each run's Runtime the installation's key, keeps the
line, and `verify-run` checks it.

**The key.** The boot line's `signingKey` names an Ed25519 seed, 64
hexadecimal characters, the form `jpack audit key generate` and the gateway's
`keygen` write. Runner holds its path to the placement the Runtime's guide
states, and refuses to start otherwise:

- the path is absolute and clean, with no symbolic link anywhere in it, so it
  is the key's real path;
- no directory on the way to it is Runner's state directory, compared by device
  and inode, so it is outside every attempt's directory;
- it is one regular file with one name, owned by the user Runner runs as, and
  neither readable nor writable by its group or others.

A refusal names neither the path nor anything of the key. Runner never logs or
stores the path. It passes the path to each operational evaluation's Runtime as
`JPACK_SIGNING_KEY`, and to nothing else: no validation, lock, rehearsal or
saved test is given it. The Runtime reads the variable whatever configVersion a
project declares, so the release's configuration stays at configVersion `"3"`,
unchanged. That configuration is exactly
`{"configVersion":"3","packs":{"target":{"path":"pack.json"}},"audit":{"dir":"audit"}}`,
written by `POST /v1/previews`, the only request that creates a release, and it
declares the audit directory because Runner passes `--cites` for every
operational run whose preparation cites receipts, which a Runtime carrying its
ADR-0051 refuses (`JPS-INVOCATION-CITES`, exit 3) in a project whose
configuration declares none (#68). Naming the key in that configuration, `audit.signingKey`, would need
configVersion `"6"`, which no released Runtime reads, and would put the path in
every release and export. The Runtime checks the key again as it opens it, and
signs nothing with a key it refuses. Runtime 0.25.0 and earlier do not sign,
ignore the variable, and run as before. Signing never refuses a run: a record
left unsigned is still recorded.

**The expected key.** Runner reads the key once, at start, after the checks
above: it opens the file it checked, without following a link, holds the open
file to the same checks, and reads at most 4096 bytes, the most the Runtime
reads of a seed, through that one handle. It then reads the handle's
attributes again, and refuses to start if the file's identity, size, links,
mode, owner, modification time or change time differ from those it checked:
the file changed between the check and the end of the read. The file must be
the Runtime's seed form, 64 hexadecimal characters of a 32-byte Ed25519 seed
with nothing else but surrounding whitespace, or Runner refuses to start,
saying which and naming neither the path nor anything the file holds. The
seed's public key, as 64 lowercase hexadecimal characters, is the expected key
for as long as Runner runs; the seed is not kept.

The boot line may also name the expected key, as `signingPublicKey`, 64
lowercase hexadecimal characters held to the key check below, independently of
the key's file. Desk holds the list of public keys a Runner's runs may be
signed under, and can pass it (Desk #345). The key read at start must then
have it, or Runner refuses to start (`the signing key at its path is not the
expected key`), and the named key is the expected key for as long as Runner
runs. A seed replaced before Runner reads it then cannot become the
expectation. Without it, the expected key is whatever key Runner read at
start. A value that fails the key check refuses the start without being
repeated, and naming it without `signingKey` refuses the start too. A Runner
before this release ignores the member. Each operational evaluation's Runtime is given it, beside the
path, as `JPACK_SIGNING_PUBLIC_KEY`, and rehearsals neither. A Runtime of 0.30.0
or later refuses to sign with a seed whose public key is another (runtime
#255): a key replaced at its path after Runner's start signs nothing, and the
record is left unsigned with its decision recorded. An earlier Runtime ignores
the variable and signs with whatever seed is at the path; Runner then detects
it, below, and does not prevent it. Desk checks the seed against its list of
public keys before naming it on the boot line (Desk ADR-0010, section 5,
delivery row 11). The expected key is fixed at start and passed to the
Runtime, and a run signed under another key completes with an explicit signing
failure. Rotating the key is a separate change (Desk #238): Runner started
again with a new key at the path expects that one.

**A run's signing.** With a signing key, every run Runner records completed
carries `signing`, beside `auditSignatures`, saying whether its record is
signed under the expected key, in the transaction that records it completed.
It is held to the record's bytes the run keeps and the sidecar as kept, by the
check `verify-run --public-key` makes: `{"status":"signed","publicKey":"<the
expected key>"}` when a valid signature under that key covers the record and
no check failed, and `{"status":"failed","reason":"..."}` otherwise, with one of
these reasons:

- `The record's signature sidecar could not be read.` The sidecar is there
  and could not be read as Runner reads one (below). It is never taken for no
  sidecar.
- `The record's signature sidecar names a key that is not the expected one.`
  A line names another key, as a Runtime before 0.30.0 writes after the key is
  replaced at its path. Runner does not hold that key, and names it only by
  the line.
- `The record's signature sidecar does not verify under the expected key.`
  Every line names the expected key, and they do not show the record signed.
- `The Runtime signed nothing: the key at the signing key's path is not the expected key.`
  No line signs the record, and the key at the path, read again after the
  evaluation, is another: a Runtime of 0.30.0 or later refuses it.
- `The Runtime signed nothing, and the key at the signing key's path could not be read as a key.`
  No line signs the record, and the key at the path could not be read again by
  the checks above.
- `The record carries no signature.` No line signs the record, and the key at
  the path is the expected key: a Runtime that cannot sign, or that refused the
  key for another reason, writes none.

The key at the path is read again only to choose among the last three. A
failed signing never withholds the decision: the run completes, with its
result, its record and its entry in the chain of runs, as an unsigned one
does. `signed` says what the check found over the bytes kept, and no more: it
is not a verification by anyone holding the key independently.
`GET /v1/runs/{run}` and run lists show `signing` as the run holds it, in those
words. It is not part of a verification export: version 5 carries the sidecar
itself, which a verifier checks under a key it holds, and `verify-run
--require-signed` refuses a run signed under another key, or not at all, as it
did. A run recorded without a key, one that did not complete, and one recorded
before Runner kept `signing`, have none.

**What Runner keeps.** After an operational evaluation, Runner reads the
attempt's `audit/signatures.jsonl` as it reads the trail: a private regular
file, here of at most 16 KiB. It keeps the file's bytes exactly, newlines
included, as `run.auditSignatures`, in standard base64, in the transaction that
records the run completed. With no file, or an empty one, it keeps none, and
that is not an error. Without a signing key, a file that cannot be read that
way fails the run, as it always has; with one, it fails the run's signing and
not the run, and nothing of it is kept. What the file holds is read when the
run completes, with a key, for its signing, and when a run is verified: a line
that does not sign the record leaves it unsigned, as a signature the Runtime
could not write does. `GET /v1/runs/{run}` shows the sidecar; run lists and
briefs leave it out. It is in the SQLite database, and is backed up and
restored with it.

**Version 5** of the export carries `run.auditSignatures`. Version 4's readers
decode strictly and accept only versions 2 to 4, so the sidecar is a new
version's, and versions 2, 3 and 4 are byte for byte what they were. A run with
no sidecar is unsigned, and is exported as version 4 (or 3, or 2) whatever is
asked.

**Checking a signature.** `verify-run --public-key <hex>` checks the record's
signature under the key it is given: 64 lowercase hexadecimal characters, as
`jpack audit key public` prints them. The key is held to the guide's key check
before anything signed with it is read. It must be the canonical encoding of a
point of the curve whose order does not divide 8. Otherwise anyone could sign
under it, or a lenient reader would take it for another key, so a key of small
order, an encoding that is not canonical, and a value that is no point are
refused. The check follows the guide's "Record signatures, exactly", with the
trail known: an attempt's trail holds one record, the line `run.auditBytes`
holds. One key is in force, the one given, and no key is revoked. Each sidecar
line is read by the guide's rule, and each check it fails is a finding, with
the Runtime's names: `signature-invalid`, `signature-record-mismatch`,
`signature-no-record`, `rotation-invalid` and `sidecar-out-of-order`. A record
line that is chained but not as a trail's first line is `sequence-mismatch` or
`previous-mismatch`. A line of no shape the rule reads, a torn last line among
them, is unreadable, and is not a failure. The signature is checked by RFC
8032's equation without the cofactor and with a canonical scalar, as Go's
`crypto/ed25519` checks it once the key has passed the key check.

The report's `signature` member gives the status, the key's `keyId` and public
key, the findings, and how many sidecar lines were readable and unreadable:

```text
"signature":{"findings":[],"findingsTotal":0,"keyId":"21fe31dfa154a261626bf854046fd227","publicKey":"d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a","readableLines":1,"status":"signed","unreadableLines":0}
```

- **`signed`:** a valid signature under the key covers the record, and no check
  failed.
- **`unsigned`:** no valid signature covers it, and no check failed. The
  sidecar holds no line that signs it, or the export carries none: an export
  asked for as version 4 or below, or a run recorded unsigned. That is not a
  failure, as a signature the Runtime could not write leaves its decision
  recorded. `--require-signed` refuses it, with status `unsigned`.
- **`invalid`:** a check failed. `verify-run` refuses the run, with status
  `signature-invalid`, before a re-execution, which then does not run.
- **`not-checked`:** a version-5 export checked without `--public-key`.
  `--require-signed` needs `--public-key`.

The member is in the report of a version-5 export, and of any export checked
with `--public-key`. The line on standard error ends with what the check
established.

**What a signature establishes, and what it does not.** A valid signature shows
that whoever held the key signed these exact bytes as the attempt's record.
Bytes changed or re-encoded, and a record rewritten with its chain entry, fail
it, unless signed again with the key. A signature binds the record, not the
run: a record taken from another run with that run's sidecar verifies, and the
run's entry in the chain of runs is what binds a record to its run. So:

- **Nothing against the operator,** who holds the key. A record the operator
  rewrote and signed again verifies like the one first written. Only a
  checkpoint someone else holds shows the difference
  ([above](#the-installations-chain-of-runs)).
- **Nothing once the key is copied or stolen.** Whoever holds a copy signs what
  they like. Each attempt starts a sidecar of its own, so a key is changed by
  configuring a new one, not by a rotation line. A verifier then checks each run
  under the key that was in force for it.
- Not when the record was signed, nor that a run was ever recorded.

**The preparation's binding.** The record signature covers the record's line,
and the line carries the facts, the evidence and the citations, not the
preparation: without more, `preparation.verifiedAt` is the export's say
([above](#release-checks-runtime-and-offline-verification), `unsignedFreshness`).
From Runtime 0.31.0 on, an operational evaluation takes a caller's binding,
which the record carries as given, beside `cites`, under the chain and the
record signature (Runtime ADR-0050). On every operational evaluation of a
mapping-v2 run, Runner passes `--binding binding.json`, a file in the attempt's
private directory, beside the facts and citations it passes, that holds exactly:

```text
{"kind":"judgment-pack-runner/preparation/1","digest":"sha256:<64 lowercase hexadecimal characters>"}
```

The digest is the SHA-256 of the run's `run.input.preparation` in the canonical
form Runner digests a frozen release by, stated
[below](#the-canonical-form-of-a-preparation). A verifier recomputes it from the
export alone. The Runtime records the member compact, `kind` then `digest`: the
bytes Runner passed.

- **Only an operational evaluation of a mapping-v2 run.** A rehearsal, such as
  a release's preview or a re-execution at verification, is given none: it
  records nothing. A run without a mapping v2 has no preparation, and is given
  none.
- **Only a Runtime that takes one.** Before each such evaluation, Runner asks
  the pinned Runtime `version --format json`, and passes the binding to 0.31.0
  and later only. An earlier Runtime, and a build that names no release
  (`0.0.0-dev`, a build without its release's version), is given none, and the
  evaluation runs as before. A Runtime
  whose answer names no release Runner can read evaluates nothing, rather than
  being evaluated unbound: the run fails with `The Runtime did not say its
  release, so whether it takes the preparation's binding cannot be told: the
  run was not evaluated. Inspect the retained attempt diagnostics.`
- **The record must carry it.** The record must carry the binding passed, byte
  for byte, or none when none was passed. Anything else fails the run, as
  citations do: `operational audit binding does not match this invocation`.
- **A refused binding is Runner's defect.** A Runtime that refuses the binding
  (`JPS-INVOCATION-BINDING`) evaluates nothing. The run fails with `The Runtime
  refused the preparation's binding Runner passed, which is a defect of Runner:
  the run was not evaluated. Inspect the retained attempt diagnostics.`, with
  `reason` `binding-refused`, and the Runtime's answer as its diagnostics. It is
  never evaluated again without the binding.
- **The run says which.** A completed mapping-v2 run carries `binding`:
  `{"status":"bound"}` when its Runtime was given the binding and its record
  carries it, `{"status":"unsupported-runtime"}` when its Runtime names a
  release before 0.31.0, and `{"status":"unversioned-runtime"}` when it names
  none, so that whether it takes a binding cannot be told. It is served with the run and in run lists, as `signing` is, and is not
  part of a verification export: the record carries the binding itself. A run
  that did not complete, a run without a mapping v2, and a run recorded before
  this release have none.

**Checking a binding.** `verify-run` reads the record's `binding` from the
record's own bytes, `run.auditBytes`, or `run.audit` in a version-2 export,
which carries no bytes. It reads the member by its exact name, and compares it
as recorded, never canonicalised again. A record whose members cannot be read,
that names `binding` twice, or that names a member `binding` but for case, is
refused rather than read as one with no binding. The report's `binding` member,
which sorts first, gives one status:

- **`matches`:** the member is, byte for byte, the binding Runner passes for
  the export's preparation.
- **`mismatch`:** its `kind` is Runner's, and it is not that binding: another
  preparation's digest, or the member written otherwise, its members reordered
  among them. Refused, with status `binding-mismatch`, whatever else is asked.
- **`foreign-kind`:** its `kind` is not Runner's, or cannot be read as one.
  Refused, with status `binding-foreign-kind`, before any digest is compared.
- **`absent`:** the record carries none: recorded by a Runtime before 0.31.0,
  or before Runner passed one, or a run with no record. Reported, with
  `unsignedFreshness` and its sentence as above. `--require-bound` refuses it,
  with status `unbound`, and refuses an export without lineage too, which has no
  preparation to bind.

The member is absent from the report of an export without lineage. A refusal
comes after the chain and signature checks, and before `--require-sourced` and
a re-execution, which then does not run:

```text
runner: binding-mismatch: the record's binding is not the SHA-256 of the export's preparation: the preparation, preparation.verifiedAt included, is not the one the record binds
runner: binding-foreign-kind: the record's binding is not of Runner's scheme, judgment-pack-runner/preparation/1, so it commits nothing verify-run can check, and no digest was compared
runner: unbound: the run's audit record carries no binding of its preparation, and --require-bound refuses it: nothing in the record commits the preparation, or preparation.verifiedAt
```

**What a binding establishes, and what it does not.** A binding that matches,
in a record whose signature verifies under `--public-key`, shows that the
preparation, its instant included, is the one Runner handed the Runtime for the
record that was signed. The line then says the instant is committed in the
signed record, and ends with what that establishes. The audit's case, a
preparation recomputed one second later, is refused: its digest is not the one
the record binds. A binding that matches with no signature checked commits
nothing by itself, and the line says so: `--require-signed` asks for the
signature, and `--require-bound` for the binding. A program reading the report
knows the instant is committed when `binding.status` is `matches` and
`signature.status` is `signed`; `unsignedFreshness` keeps its name and its
content either way.

- **Nothing against the operator beyond the signature.** The operator holds the
  key, and can recompute a preparation, write a record with its binding and
  sign it again; that record verifies like the first. Only a witnessed chain
  shows it: `--require-witnessed`, against a checkpoint held independently from
  before the change, since the rewritten record changes the chain entry's
  digest.
- **Not the admission instant.** A binding carries no time. It commits the
  instant the preparation retains, and the operator holds the clock, as for
  every record signature.

**Reading the guide's rule for one record.** The rule depends on whether the
trail's lines are chained records, "the chain's own rule", which the guide
describes as being recognised by its members without stating their forms.
Runner reads a line as a chained record when it is one JSON object naming
`trail` (32 lowercase hexadecimal characters), `sequence` (an integer from 1 to
2^53−2) and `previous` (`sha256:` and 64 lowercase hexadecimal characters), each
once. Those are the forms the guide gives a sidecar line's trail and record,
and the forms Runner holds its own chain's entries to. It reads an attempt's
trail as chained from its first line, as a new trail is, so the line must be
sequence 1, linked to the SHA-256 of nothing. A legacy prefix, and a repair's
discontinuity, cannot occur in an attempt's directory, and are the Runtime's
`audit verify`'s to read.

### The canonical form of a preparation

A preparation's digest, the one a record's binding names, is the SHA-256 of the
preparation in one canonical form, the form a frozen release's digest is taken
in too. It is stated here once. The vectors in
[`vectors/preparation`](../vectors/preparation/README.md) hold it byte for byte,
with the preparation Runner computes from each vector's mapping, case, source
records and profiles, and what `verify-run` reports of each export; a reader
written from this section is held to them. The specification takes this form up
as the dialect (Judgment-Pack/judgment-pack-spec#141). Nothing here changes what
a preparation is or how Runner computes it.

- **What is digested:** the export's `run.input.preparation`, all of it:
  `version`, `verifiedAt`, `mappingDigest`, `verification`, `cites`, `lineage`
  and `outcomes`, with everything each holds. Nothing else of `run.input` is:
  not `run.input.source.import`, the documents a dialect was bound from at
  import ([above](#dialect-version-3)). `version` is the mapping's, 2, or 3
  for a document of dialect version 3.
- **Members:** each object's members sorted by name, comparing the names' UTF-8
  bytes, which orders them by code point. An array keeps its order. No member is
  named twice, and every string is well-formed Unicode: the export's reader
  refuses others.
- **Whitespace:** none between tokens.
- **Numbers:** as written, the literal's characters kept, never read as a
  floating-point value and written again. A preparation's numbers are integers
  from −(2^53−1) to 2^53−1, with no fraction or exponent, as mapping v2 admits
  ([above](#numeric-and-resource-profile)): `-0` stays `-0`, and the largest and
  the least are written without an exponent. The vector `numeric-spellings`
  holds them so.
- **Strings:** as Go's `encoding/json` writes them. `"` and `\` are written
  `\"` and `\\`; U+0008, U+0009, U+000A, U+000C and U+000D are written `\b`,
  `\t`, `\n`, `\f` and `\r`; any other code point below U+0020 is written
  `\u00` and two lowercase hexadecimal digits; `&`, `<` and `>` are written
  `\u0026`, `\u003c` and `\u003e`, and U+2028 and U+2029 `\u2028` and
  `\u2029`. Every other code point is written as its UTF-8 bytes, `/` and
  letters outside ASCII included. The vector `escaped-strings` holds `A&B <x>
  café ☃` written so.
- **`true`, `false` and `null`** as they are.
- **`verifiedAt`** is the instant the preparation was verified, in whole seconds
  of UTC, as 20 characters: `2026-10-14T14:58:26Z`. Each outcome retains the same
  instant among its parameters as `runAt`. A preparation recomputed at another
  instant is another preparation, with another digest: the vector
  `recomputed-one-second-later`.
- **The digest** is `sha256:` and the 64 lowercase hexadecimal characters of the
  SHA-256 of those bytes. The binding Runner passes for it is, exactly,
  `{"kind":"judgment-pack-runner/preparation/1","digest":"sha256:…"}`, which a
  reader compares with the record's member as recorded, as
  [above](#record-signatures) ("Checking a binding").

It is not the gateway's canonical JSON, in which a mapping's digest
(`mappingDigest`), a profile's digest and a receipt are taken: that form writes
`&`, `<` and `>` as they are.

### Exports without lineage

A run of a job with no input mapping, whose facts and evidence were typed in or
sent by an API caller, or of a job with a v1 file mapping, which read them from
a file the run retains, has no lineage. It has no `preparation`, and so none of
the members of mapping v2 that it holds: the mapping digest, the lineage
entries, the source outcomes and the citations. Its operational evaluation was
given no `--cites`. What it does have, once it completed, is what any completed
run has: its audit record's exact bytes, its entry in the chain of runs, and,
under a signing key, its record's signature sidecar.

Its export is made by the same steps as any run's, and has one more member,
`"inputs":"not-mapped"`, beside `run`, which says that it carries no lineage
and that nothing derived the run's inputs from a source:

```text
{"version":5,"releaseDigest":"sha256:…","release":{…},"run":{…,"input":{"facts":{…},"evidence":{…},"source":{…}},…,"auditBytes":"…","auditSignatures":"…"},"inputs":"not-mapped","chain":{"entry":"…","checkpoint":{…}}}
```

A version-2 export carries no record's bytes, and without lineage it would hold
nothing a verifier could check the run by beyond its release, so an export
without lineage is version 3, 4 or 5, never 2. What is served, by what the run
holds and what is asked:

| The run holds | none or `?version=2` | `?version=3` | `?version=4` | `?version=5` |
| --- | --- | --- | --- | --- |
| no record's bytes: failed, interrupted, expired, not finished, or recorded before Runner kept them | 422 | 422 | 422 | 422 |
| the record's bytes, and no entry in the chain of runs | 422 | 3 | 3 | 3 |
| the bytes and an entry, and no signature sidecar | 422 | 3 | 4 | 4 |
| the bytes, an entry and a sidecar | 422 | 3 | 4 | 5 |

Each 422 is `not_verified_mapping`, with the message
[above](#release-checks-runtime-and-offline-verification). A mapping-v2 run's
export has no `inputs` member, and every version of it is byte for byte what it
was before the member existed. Every reader of the export before this one
decodes strictly and refuses a member it does not know, so none of them reads an
export without lineage as one with it.

**Verification.** `verify-run` holds an export without lineage to everything it
holds any export to: the runner's own encoding, the size limits, the trusted
release digest, the record's bytes ([above](#exact-bytes-of-the-audit-record)),
the chain entry along `--chain` and against `--expect`, `--require-witnessed`
([above](#the-installations-chain-of-runs)), and the record's signature under
`--public-key`, and `--require-signed` ([above](#record-signatures)). Then, in
place of lineage, it checks that:

- the export is version 3 or later, and its run has no `preparation`;
- the release froze no mapping v2: an export of a mapping-v2 run stripped of
  its lineage and marked `not-mapped` is refused;
- the run names the release, whose pack has its digest, and the release froze
  the run's mapping: none for a run with none, the same v1 mapping for a run
  with one;
- the audit record is an evaluation of the release's pack whose facts and
  evidence are the ones the run retains, and names no citation.

An `inputs` member on an export with lineage, a member of another value, and an
export without lineage that lacks the member, are refused. Nothing derives the
run's inputs again: a v1 run's file and mapping are exported as the run holds
them, and `verify-run` does not read the file again. `--runtime` evaluates the
inputs the run retains, as it evaluates the verified inputs of a run with
lineage, and compares the disposition the same way.

The report says `"inputs":"not-mapped"`, after `exportVersion`, and has no
`targetsByClass`, since no lineage records a class for any target: counts of
zero would read as a run with no asserted input. Its scope names audit binding
without input derivation, and the line on standard error says that the run's
inputs are the operator's own. Of the v1 vector the tests keep, checked along
its chain, against its held checkpoint and under its key:

```text
{"exactBytes":"matches-record","exportVersion":5,"inputs":"not-mapped","recordDigest":"sha256:8d98…","retainedDisposition":"matches-audit","runChain":{…,"scope":"checkpoint","status":"valid","witnessed":true},"scope":"audit binding of the retained inputs, which no lineage derives; not input derivation, sealed-session completeness or policy truth","signature":{…,"status":"signed",…},"status":"verified-inputs"}
verified-inputs: the run's inputs match its record. Its retained disposition matches its audit record; the evaluator was not replayed. The run's job has no mapping v2, so its export carries no lineage: its inputs are the operator's own, and nothing here derives them from a source or checks them against one. The export's bytes of the audit record parse to the record. …
```

With `--runtime` the scope is "audit binding of the retained inputs, which no
lineage derives, and the retained disposition against a re-execution by the
release's Runtime; not input derivation, sealed-session completeness or policy
truth". `--require-sourced` refuses such a run, before any re-execution, with
`"status":"inputs-not-mapped"`:

```text
runner: inputs-not-mapped: the run's job has no mapping v2, so its export carries no lineage, and --require-sourced refuses it: its inputs are the operator's own, and nothing here checks them against a source
```

What it establishes is what the record's bytes, the chain entry and the
signature establish of any run, and no more: nothing about where the inputs
came from, and nothing against the operator without a checkpoint held
independently.

### Verifying a preparation without a run

`jpack-runner verify-preparation` reads one preparation offline, as the
specification's dialect companion says a *preparation verifier* reads one
(`spec/dialect.md` §11, §14), for a preparation that no run of this
installation made: an Exchange entry's fixture above all. It needs no export,
no release digest, no installation profiles and no clock; it asks no network,
model or Runtime, and writes nothing. It is the computation
`TestPreparationVectorsAreByteExact` holds every vector to and `verify-run`
recomputes an export with, given the files themselves:

```text
jpack-runner verify-preparation --dialect dialect.json [--binding binding.json] \
    --case case.json --profiles profiles.json [--sources sources.json] \
    --preparation preparation.json --preparation-digest sha256:…
```

- `--dialect` is the dialect document as given. With `--binding`, it is the
  published dialect, whose unbound sources the binding document binds, by
  Runner's own import step ([above](#dialect-version-3)), as the Exchange's tests
  call the specification's verifier on a fixture. `--unbound` names the published
  dialect so, and takes `--binding`. A dialect with an unbound source and no
  binding document, and a binding document beside a dialect with none, are
  refused.
- `--sources` is the acquisitions, a fixture's `sources.json`; without it there
  are none.
- `--preparation` is the expected preparation, and `--preparation-digest` its
  digest, supplied apart from the files, as an Exchange entry pins a fixture's
  `preparationDigest`. The digest is a precondition of the command, as a file
  it can open is, and no step of §11's reading: it is checked against the
  file's bytes before anything is read, and a preparation it does not name is
  not read. The command could not run: it exits 3, writes no report, and says
  why on standard error. A preparation over its bound is not digested; the
  reading refuses it, `input-over-bound`.
- The instant is the given preparation's `verifiedAt`, held to the timestamp
  form with an instant (§1), and nothing else: there is no fallback to the
  current time. Receipts stale today and fresh at that instant read; receipts
  fresh today and outside their window at that instant are
  `acquisition-stale`.

Then, in the order §11 gives them: §12's bounds on the documents' bytes
(`input-over-bound`); each document read strictly (`input-malformed`); §12's
counted bounds, wherever they can be measured before any form, and the nesting
of each acquisition's result (`input-over-bound`), so that a count over its
maximum is refused for the count and not for a malformed member beside it: the
sources, the parameters in a scope, the clauses, the conditions one `all` or
`any` lists, the `unwrap` pointers, the fact and evidence targets, the retained
responses and every research maximum, a research answer measured by its
field's declared type as a run measures one (a decimal and a range endpoint in
characters, a text and a list item in bytes), and a declaration whose `name` is
not a string typing nothing; the forms of the profiles, the acquisitions, each
one `{"response": …}` of §5.2's form, a selected file's included, the instant
and the dialect, each object of a version-2 dialect held to its own kind's
members (a case parameter exactly `pointer` and `type`, a source parameter
exactly `from`, `pointer` and `type`, a source §4's members and its kind's), a
member its kind does not list refused even when written empty, as `"from": ""`
on a case parameter or `"provider": ""` on an operation, a version-3 or named
dialect only as written ([above](#named-dialect-artifact-formats)), every source
of a kind the command does not read held to its form as well (an `http`, `sql`
or `web` source to the members and forms §4.3 gives its kind), and the
binding document's form (§4.4: exactly `dialect`, the
digest of the dialect given, and `sources`, naming exactly its unbound sources,
each a profile's id and digest, a research source's with its `webProfiles`),
all before any kind is refused (`input-malformed`); after every form, a kind
the command does not read, `kind-unread`: it reads `operation`, of the shapes
`airbyte`, `mcp` and `http`, and `research`, the kinds the vectors hold, and
refuses `selected-file`, and `http`, `sql` and `web`, by name; and then
Runner's own preparation, at that instant, whose findings are §11's:
`profile-mismatch` (a profile not given by its id and digest, or of another
shape or adapter than the source it is bound to), `parameter-invalid`,
`acquisition-missing`, `acquisition-unexpected`, `acquisition-invalid` (a
retained response changed under its receipt among them), `acquisition-stale`,
`acquisition-sessions`, `calculation-invalid`, `read-failed` and
`admission-refused`. Two of them come later offline than in a run's
preparation, where §11 puts them: a member of the acquisitions that names no
source is `acquisition-unexpected` only after the last source, so that one
beside a stale receipt is `acquisition-stale`, where a run's preparation
refuses it before it reads any source; and `admission-refused` comes after
every source's acquisition and read, where a run, and the plan before one,
refuse an admission before any source is called. Last, the recomputed
preparation is compared with the given one in the
[canonical form](#the-canonical-form-of-a-preparation): `preparation-differs`
when it is not, as the old preparation under a changed binding is. Its
`mappingDigest` is the digest of the dialect as given: offline, a dialect of
the integer version 2 is digested as it is written, with `provider`, `facts`
and `evidence` written or left out (§2: a verifier adds or removes nothing),
where a run keeps a version-2 document as Runner encodes it.

The profiles given are held to §5.1 alone, as the specification's reader holds
them, and each is digested as given. A profile is an object of exactly `id`,
`publicKey`, `class`, `source`, `authority`, `shape`, `adapter` and `endpoint`,
and optionally `endpointScope`, `tools`, `calculator` and `research`, each of
the form §5.1's table gives it, an endpoint scope on the profiles §5.1 admits
it on ([Research sources](#research-sources)); a declaration over §12's
research maxima, and a scope of more than 32 entries or with an entry of more
than 2048 bytes, are `input-over-bound`; anything else is `input-malformed`. Its digest, the one a
source, a binding document or a retained response must name it by, is the
digest of its canon bytes as written (§5.1: "Its digest is the digest of its
canon bytes"), an empty `tools` array included. The limits Runner sets on an
installation's own profiles ([above](#supported-input-and-trust-configuration))
are not §5.1's and do not apply offline: at most 16 profiles of at most 32 KiB
each, an id of a name's form, a source and an authority written non-empty and
of at most 256 bytes, an adapter's name and version written non-empty, an
endpoint of at most 2048 bytes, at most 64 tools of at most 256 bytes each, and
a calculator's name and version written non-empty and of at most 256 bytes. A
run, an import and `verify-run` still hold an installation's profiles to them,
and digest a profile as Runner admitted it and writes it, which leaves an empty
`tools` array out.

It writes §11's report on standard output, one line in that canonical form,
and why on standard error, and exits 0 for a reading, 1 for a refusal and 2 for
a finding; 3, with no report, when it could not run: an argument it does not
take, a file it cannot open, a preparation its digest does not name, `-h`. Its
ordinary refusals are §11's. Explicit retained-column selection additionally
names unsupported selection/profile refusals in its version-2 capability
description below. A refusal's JSON form is exactly
`{"refusal":"input-malformed","result":"refusal"}` and a finding
`{"finding":"acquisition-invalid","result":"finding"}`. A reading is exactly
`result`, `digest`, `binding`, `facts`, `evidence`, `targetsByClass`, and
`unsignedParameters` and `unsignedFreshness` when they are not empty, with the
values `verify-run` reports of an export. Of the vector `valid`:

```text
{"binding":"not-checked","digest":"sha256:2a058ca1490ee316a87ad5999a7460906699a6f8987c93369a344ae4614b7a6d","evidence":{"intake-form":"present","sponsor-endorsement":"present"},"facts":{"request":{"appropriateness":"pass","completeness":"complete","embargoedInformationToUnauthorizedRecipients":false,"type":"data-access"}},"result":"reading","targetsByClass":{"asserted":0,"generated":0,"record":3},"unsignedFreshness":{"against":"preparation.verifiedAt","sources":[{"checks":["acquisition","calculation"],"source":"fx","targets":3}],"verifiedAt":"2026-10-14T14:58:26Z"}}
```

Its `binding` is always `not-checked`: the command is given no record, so
nothing here holds a signed record's binding to the preparation, or commits the
preparation, its instant included, to anything. `verify-run` is the reader that
does, for a run's export.

`jpack-runner verify-preparation --capabilities` prints, alone, one closed
object for a caller to check before it calls: the command's version
(`"version":4`), the release it was built from (`runner`), the dialect versions
(`[2,3]`) and named formats (`"2.0.0"`, `"3.0.0"`, `"4.0.0"`, `"4.1.0"`), the source kinds and shapes
it reads, the instant it recomputes at, its report's form, results, binding,
refusal and finding codes and exit statuses, its preconditions
(`"preconditions":["preparation-digest"]`, each `couldNotRun` when it fails),
and the bounds it holds the documents to.

Interface version 4 adds the proposed dialect format `"4.1.0"`, a paged
operation source, to `formatVersions` ([its design note](design/dialect-format-4.md#7-format-410-a-paged-source));
nothing else changes.

Interface version 3 adds the proposed dialect format `"4.0.0"` to `formatVersions`
([below](#proposed-dialect-format-400)); nothing else changes.

Interface version 2 adds the explicit `--conversion-contract BASE64URL` flag and
`conversionContracts`, the exact installed retained-column Base declaration.
`--capabilities` still takes no other flag, including a conversion selector.
Discovery describes support; it neither selects an artifact nor changes the
ordinary bounds. Selected verification uses the explicit selector before files
are opened, as [the selected contract](design/retained-columns-draft.md) describes.

The nested report capability description is also version 2: its declared refusal
vocabulary additionally names `capability-unsupported` and `profile-unsupported`
for the retained-column extension. This does not add members to the actual §11
reading, refusal or finding JSON and does not change exit statuses. Ordinary
preparations retain canonical recomputation: unrelated extra preparation members
are a `preparation-differs` finding, while a missing, altered or malformed retained
conversion selector refuses instead of silently changing explicit context.

**What a reading establishes, and what it does not** (§13, §14). A reading
establishes that the preparation, byte for byte in the canonical form,
recomputes from the files given at the instant it names: that the derivations
it records were made from these bytes by these rules, and that each retained
response's receipt verifies under the profile the fixture gives for it. The
profiles are verification inputs, taken from the caller as a fixture carries
them, not an installation's trusted configuration: whoever holds a key a
fixture's profile names can sign its receipts, so a reading of a fixture does
not show that any gateway an installation trusts served its records, nor that
any record is true, current or complete, nor that a research answer is right,
nor that the instant was the one anything was admitted at. It establishes
recomputation and nothing else, and no report built on one may say more. Nor
is it a conformance claim of the class: the specification publishes no dialect
vectors with any of its versions yet (§14).

On the forty-one vectors and on the Exchange's example fixtures, given as the
Exchange's tests give them, its reports are byte for byte those of the
specification's own reader, `tools/dialect_verify.py`, at the commit
`e10421b` of judgment-pack-spec; on the six endpoint-scope vectors and on each
probe of the specification's `tests/test_dialect_scope.py`, round 15's and
round 16's, they are those of that reader at the commit `4bec33a`
(judgment-pack-spec#215). The tests hold
each vector to its manifest and each example fixture to its
`preparationDigest`. Of `endpoint-scope-changed-constraint`, whose profile
changed after the run, `verify-preparation` finds `profile-mismatch`, a
binding naming the profile by a digest the profile given does not have, where
`verify-run`, which holds a release's frozen profiles to the profiles it is
given before it replays anything, refuses the export first, with the same code:
`release profile is not independently trusted (profile-mismatch)`. Where an input has more
than one fault, it reports the first Runner's preparation meets, which is not
always the first in §11's order. A case document that is not one object is
refused, `input-malformed`, as every run's case is, where the specification's
reader reads the case as any JSON value.

## The journal of job activity

Runner keeps each record's latest state, and beside it a journal: one entry for
each change of state it makes, written in the transaction that makes the change
([design record](design/activity-journal.md)). A change and its entry commit
together or not at all. A writer that changes a record reads its stored state
inside its transaction, a trigger's with its revision, which must be the one
the request named, and writes an entry exactly when the state it writes is
another; a writer that creates a record writes from none. A request that
changes nothing, such as a repeated submission or event, writes none. Entries
are only appended, and never pruned.

```http
GET /v1/jobs/{job}/events?after=<sequence>
GET /v1/events?after=<sequence>&job=<job>
```

- The job's route serves the entries that name the job, and those that name
  its release alone: its preview, and a refused creation. The store-wide route
  serves every entry; with `job`, the entries the job's route serves and
  Runner's own (`journal.began`, `runner.started`, `runner.stopped`), which
  concern no job but explain a gap in every job's.
- A page holds at most 50 entries after the cursor, oldest first, in the order
  their changes committed. `after` means later than, as the chain of runs is
  read: the sequence of the last entry read, or 0, the default, from the start.
  `next` is the sequence of the page's last entry, or the cursor given when the
  page is empty, and never resets to 0. `more` says another page is already
  available. Run and occurrence lists page the other way: newest first, `after`
  meaning older than, and `next` 0 at the end.
- A cursor that is not a decimal integer from 0, or is given twice, is refused
  with 400 `invalid_cursor`, a `job` given twice with 400 `invalid_filter`, and
  a job the store does not hold with 404 `not_found`.
- `outcome=<outcomeId>`, `errorClass=<class>` and `kind=<kind>`, each up to 10
  times, keep the entries of a run's end with that outcome, the entries that
  carry that error class, and the entries of that kind; they combine with `job`,
  `scope` and each other by AND before the page is cut. A value out of form or
  outside its closed list is 400 `invalid_filter`
  ([design record](design/run-results.md)).

```json
{
  "journalBegan": "2026-10-06T08:00:00.000000Z",
  "items": [
    {
      "sequence": 118,
      "entryVersion": "1",
      "kind": "occurrence.needs-attention",
      "at": "2026-10-06T09:14:03.218734Z",
      "by": {"kind": "runner"},
      "concerns": {"job": "job_…", "release": "release_…",
                   "trigger": "trg_…", "occurrence": "occ_…"},
      "revision": 3,
      "from": "waiting",
      "to": "needs-attention",
      "reason": "A required source is unavailable."
    }
  ],
  "next": 118,
  "more": false
}
```

Every entry has `sequence`, `entryVersion` (`"1"`; `"2"` for an entry whose
`by` is a caller; `"3"` for an entry about a job created under a scope
identifier, whoever its `by` names; `"4"` for an entry that holds `attempt`;
`"5"` for an entry that holds `disposition`, `errorClass` or `counts`; `"6"` for an
`occurrence.ready` entry that holds `fullReRead`, the paged sources read again
from their cursor's first value, or `cursorHeld`, the paged sources whose read
the bound ended with the cursor held where it was), `kind`,
`at`, `by` and `concerns`. An
entry about a job created under a scope identifier carries it as `scope`, and
`GET /v1/events?scope=` serves only the entries that carry exactly that one
([design record](design/scope-identifiers.md)). `revision` is the trigger revision, where an entry concerns a
trigger. `from` and `to` are the record's state before and after, for
triggers (`paused` or `enabled`), occurrences and runs; `from` is null when the
change created the record. `reason` is the reason or problem text the record
serves, cut at 1,024 bytes. The other members belong to particular kinds. The
API document's `JournalEntry` names the 26 kinds and every member, and
`internal/runner/testdata/journal-entries.json` holds one entry of each kind,
with every member its kind can carry, and beside them one `run.completed` of
version `"1"`, as a store written before run results holds a run's end. `at` is Runner's clock: order is
`sequence`, never `at`.

**Who.** `by` names what Runner can know initiated a change, never a person:

- `installation`: a request with the owner bearer, which Desk holds. `owner`
  is the boot line's owner, the installation's name, as a run's `requestedBy`
  is.
- `caller`: in [service mode](design/service-mode.md) with an identity, a
  request whose identity token Runner checked: `issuer` and `subject` are the
  token's `iss` and `sub`, never the token. A subject is the issuer's name for
  a caller, not a person. The runs the caller submits have
  `<issuer>#<subject>` as `requestedBy`: an issuer holds no `#`.
- `trigger`: Runner acting for a trigger at a revision: a schedule falling due,
  a watched file changing, a cloud signal arriving.
- `trigger-credential`: an event delivery whose `X-Trigger-Token` was the
  trigger's current key, named by `keyRevision`, the trigger revision at which
  that key was issued; null for a key issued before the journal began. Never
  the token or its digest. A delivery refused after its credential was
  authenticated is that credential's, as it was then, even if the key is
  rotated before the refusal is recorded.
- `cloud-connection`: a cloud signal Runner discarded.
- `runner`: Runner itself.

**Configuration** is named by revision only. A trigger's entry carries
`revision` and `previousRevision`. The values are the trigger's snapshots,
which no entry copies. A key's issue and rotation name the revision alone: the
key is shown once, in the answer to the request.

**Refused admissions.** `admission.refused` records a request to start work
(`submit-run`, `deliver-event` or `create-job`) answered 400, 401, 409, 422 or
429 that names a job, trigger or release the store holds, with its `status` and
`code`, and every cloud signal Runner discards (`cloud-signal`), with its
`reason`. A job creation whose body is refused is journaled when the body
still names a release the store holds. A 404 names nothing held and a 5xx says
Runner or its store failed: neither is journaled, nor is a request without the
owner bearer. An identical refusal within 60 seconds of one written, as
`coalescedSeconds` says, is not written again. That bounds how often a sender
refused again and again is recorded, not how much: it still writes an entry a
minute, and the journal is never pruned. A refusal's entry is written after the
refusal, in a transaction of its own, and is best effort: if the store cannot
write it, the refusal is answered as it was and has no entry.

**A run's times.** `createdAt` is when Runner admitted the run, and
`startedAt` when the dispatcher took it to evaluation; a run that expired in
the queue has none. `finishedAt` is when Runner recorded the run's end.
`interruptedAt`, beside it, is when Runner saw the run stop, at an orderly
stop: the moment the evaluation was cancelled. A run Runner finds running when
it starts again has no `interruptedAt`, and its `finishedAt` is the time of
that start: Runner did not see it stop, and cannot know when it did. Its
`run.interrupted` entry gives the window instead, as an `interruption`:

```json
"interruption": {
  "seen": false,
  "lastKnownRunning": "2026-10-06T09:58:40.771Z",
  "restart": 56
}
```

The run was running at `lastKnownRunning`, its `startedAt`, and had stopped by
the restart, the `runner.started` entry at sequence `restart`, which has its
own time. An entry for a stop Runner saw carries `{"seen": true, "at": …}`.
A legacy preparation found `preparing` at a start fails with the same member.
`interruptedAt` is served with the run and in run lists, and is not in a
verification export, whose version-2 readers decode strictly. This settles
#42's question of an interruption's time otherwise than #42 first proposed,
which would have put the restart's time in `interruptedAt`: the restart's time
stays in `finishedAt`, and in the restart's own entry. An automatic run that
expired in the queue is `failed`, as before, and its entry is `run.expired`;
the run also carries `"reason": "queue-expired"`, so that a reader need not
parse its `problem`. A run that expired before Runner kept the code has none,
and is not given one. `reason` is served as `interruptedAt` is, and is not in
a verification export either.

**A run's diagnostics.** `GET /v1/runs/{run}/diagnostics` serves what the
Runtime wrote when it evaluated a run, kept in the run's attempt directory:
its standard error, or with `?stream=stdout` its standard output, as written,
as `text/plain`. It serves the first 65,536 bytes, cut before a character the
bound would split, and says the stream's whole size in `X-Diagnostics-Bytes`
and whether it was cut in `X-Diagnostics-Truncated`. A run still queued or
running is refused with 409 `run_not_finished`. A run whose stream is not
retained answers 404 `no_diagnostics`, with its state and what the store
records of it: that it expired in the queue, or never started. A missing file
is never taken to say that the Runtime did not run: the files may be gone.
Another `stream` is refused with 400 `invalid_stream`.

The stream is read through the attempts directory Runner holds from its start,
one name at a time, and Runner serves only the file it looked at and then
opened. The run's directory and the stream are each looked at without
following a link, opened, and checked on the opened descriptor to be the same
object, a directory or a regular file private to the operator; the bytes are
read from that descriptor, never by name again. A link at either name when
Runner looks, a file or directory others may read, and a name that resolves to
any other object when Runner opens it are refused with 500
`diagnostics_refused`, and nothing of them is served. A name that vanishes in
between answers 404. A name that comes back to the same object, for instance
through a link to the same file, is that object, and is served. Diagnostics
are the Runtime's own words, kept in the operator's store: they explain a run,
and establish nothing about it. A read changes nothing, and writes no entry.

**Stores from before the journal.** The first start of this Runner on a store
writes `journal.began`, and raises the store's schema from `"1"` to `"2"`, in
one transaction: a migration that fails leaves the store as it was, with no
journal. `held` counts the jobs, triggers, occurrences and runs the store held
then; not releases, by design, since a job names its release. Nothing is
back-filled: a record from before has no entry, even where it holds a time.
Every page answers `journalBegan`, the time of that entry. An earlier Runner
refuses a store at schema `"2"` ("runner store belongs to another owner,
workspace or schema"), so none that writes no entries changes it after the
journal began. Going back to one needs a copy of the store from before.

**What the journal does not establish.** It is the operator's own log: not
chained, not signed, and binding nothing against the operator, who keeps the
store and can rewrite, remove or renumber its rows, or restore an older copy.
It does not say who a person was, nor when anything happened beyond Runner's
clock, nor how often a sender was refused within a minute of an entry, nor
anything about a decision: a run's record, its exact bytes, its entry in the
chain of runs and its signature do what the sections above say. Desk does not
pass these routes through yet.

## Deferred scope

Preparation sessions that Runner issues to a caller, seal verification, HTTP catalog support,
SQL async statement lifecycles, model HTTP calls, multi-record/page acquisition,
and pack-level class declarations remain separate work. Paging over a source, with a
cursor kept between runs, is built as [design/paging.md](design/paging.md) says: a dialect
of format `4.1.0` names the pages' rule, and a job's `paging` member names the cursor
it keeps for each paged source. Of dialect version 3,
the kinds `http`, `sql` and `web` are refused by name
([above](#dialect-version-3)). A `research` source is prepared from responses its
caller retains ([above](#research-sources)): Runner runs no research itself, in
the foreground or the background, and asks no model. Model classification
admission is implemented and tested for authenticated MCP sources and for
research sources; this does not claim a model HTTP integration exists.


## Desk acquisition planning

`POST /v1/inputs/next` accepts source-only partial v2 input. It validates the
whole mapping, trusted profiles, fixed tool permissions and generated-value
admission before returning any request. It verifies and derives the supplied
prefix and returns either `{next:{name,kind,provider?,profile?,source?,arguments?}}`
or `{input,factsText,evidenceText?}`. A rejected or unavailable upstream claim
cannot feed raw values into a dependent request. Skipped sources supply no response.
This endpoint does not acquire, persist or evaluate, and does not reserve a
preparation session. Complete submissions are checked again at admission.

Desk provides named-source review and an advanced JSON mapping editor, with
explicit file selection and sequential acquisition using this endpoint. Trust
profiles enter through the installation's `--runner-input-profiles` file, passed
over Runner's private boot channel (maximum boot line 64 KiB). They cannot be
written through Desk's browser or project configuration. Each mapped run starts
with new case input and file selections. Acquisitions share one gateway session.

V2 Drive snapshots may have an empty legacy `proof.registry`: every receipt is
verified independently and session sealing is not asserted. V1 still requires
its existing registry container. Desk closes acquisition sessions as cleanup;
that does not add seal verification to Runner. Signed response bytes are retained
without JavaScript number conversion. Historical lineage and verification exports
are read from the stored run and never cause another source acquisition.

## Named Dialect artifact formats

Spec RFC 0021 adds exact selectors `formatVersion: "2.0.0"` and `"3.0.0"`,
an opaque `id`, and an independent three-component artifact `version` string.
Runner advertises `dialect-format-2.0.0` and `dialect-format-3.0.0`, and, for the
run path of formats 4.0.0 and 4.1.0 ([dialect-format-4.md](design/dialect-format-4.md)),
`dialect-format-4.0.0`, `dialect-format-4.1.0` and `job-paging` (a job's cursor
for each paged source, [paging.md](design/paging.md)). The supported
source kinds remain operation and selected-file. These forms omit legacy root
provider/facts/evidence and all optional empty members listed by the companion.
Integer legacy documents retain their original format and identity.

Canonical identity includes the named headers. Preparation `version` remains
integer 2 or 3 for the selected translation family. At import, the original
publication and binding stay retained beside the executable bound mapping;
`preparation.mappingDigest` names the bound mapping. A release's additive
`dialect: {id, version, digest}` names the original publication when supplied,
or the directly bound document otherwise. This distinction survives restart
and verification export.

Job admission rejects a reused Dialect id/version with different published
bytes among retained job revisions. Job upgrades retain the Dialect id and use
Runtime's exact version comparison when its published digest changes. They
never mutate an existing release or earlier run. Installation binding changes
still require an explicit job upgrade, but do not invent a new published
artifact version. Runtime arithmetic does not classify compatibility.

The three staged identity fixture sets vendored under
`internal/runner/testdata/artifact-identity` originate in Spec RFC 0021. Their
file hashes, canonical bytes and recomputed preparations are checked separately
from the unchanged published historical corpus. Tests also exercise named
preview, execution, restart, idempotent replay and offline verification.

## Proposed dialect format 4.0.0

The Spec's v0.5.2 proposes dialect format `4.0.0` (`spec/dialect.md` §2.2): a
case's own rule, after its copy; rule version `2.0.0`, with the parameter types
`decimal`, `string-list` and `address-range-list`, the conditions
`compareParam`, `inParam` and `aheadWithin`, and the derived values `duration`,
`distance` and `speed`; and a preparation with `formatVersion` in place of
`version`, the case outcome's `rule` and each rule target's `derivation`.
Runner reads it in three places:

- `jpack-runner verify-preparation`, over fixtures, with sources or without.
  Runner's own preparer reads each construct the format adds through
  `internal/dialect4` and the rest as format `3.0.0`'s. Its capabilities
  (interface version 3) name `"4.0.0"` among `formatVersions`, and since
  interface version 4 `"4.1.0"`, the format with a paged source.
- the `sdk/dialect` Go package, which prepares a dialect of the format that
  names no source, in process ([its page](sdk-dialect.md)).

- the run path (#247): a release, a job and a run are on a dialect of format
  `4.0.0` or `4.1.0` as on one of format `3.0.0`. The run's preparation is
  recorded in the form of the Spec's dialect-recording schema of version 2, and
  the release digest of a release on either format is RFC 0020's, the SHA-256
  of the canon bytes of the whole retained release
  ([design note, section 2](design/dialect-format-4.md#2-the-run-path-and-what-is-not-admitted)).

What this release does not read of the format is refused by name:

- the `extended` profile, `profile-unsupported`, until the Spec decides its
  literal bound (spec issue #324). As the Spec's reader does, the declaration
  is scanned for only in a dialect of at most 262144 bytes, twice the dialect
  bound; a larger dialect of the format is `input-over-bound` whatever profile
  it declares (a dialect of an earlier format is scanned at any size, as
  before). The `base` profile's bounds (§2.2.7) are
  held: at most 16 derived values, a literal of at most 8192 bytes, and a list
  parameter of at most 1024 elements, each of at most 1024 bytes, measured
  before its type. A `decimal` is at most 128 characters as part of its type
  (§2.2.2): one longer is `parameter-invalid`, and Core §4.1's 256-character
  row does not apply to it.
- a binding document (`--binding`) with a dialect of format `4.0.0`,
  `capability-unsupported`.
- a retained-column leaf in a copy of format `4.0.0`, `input-malformed`: that
  leaf is format `3.0.0`'s.

A dialect of format `3.0.0` or earlier prepares byte for byte as before.

Runner reads the proposed format `4.0.0` and agrees with the Spec's staged
vectors at v0.5.2 (`vectors/dialect-format-4`): both end-to-end vectors and all
167 rows. Its reading is by the same maintainer as the Spec's reference reader,
not an independent implementation, and no conformance claim is made of it.
[The design note](design/dialect-format-4.md) gives the row results, what is
bound where, and what the Spec leaves open.
