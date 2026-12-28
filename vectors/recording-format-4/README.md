# Recordings of dialect formats 4.0.0 and 4.1.0

Three recordings Runner made of a workflow stage whose dialect is of format `4.0.0` or `4.1.0`
(Spec `v0.6.0`: RFC 0020 and RFC 0033), for issue #314. Each is the run export a stage's attempt
retains (`run/<digest>` in a workflow recording), which the Spec's dialect-recording schema of
version 2 describes (`schema/dialect-recording/2/export.schema.json`, its preparation
`preparation.schema.json`), beside the trusted input profiles that verify its receipts.

| Recording | Format | Source |
|---|---|---|
| `format-4.0.0-case-rule` | `4.0.0` | none: the case's rule over the case |
| `format-4.1.0-paged-no-next` | `4.1.0` | a paged source, three pages in one session, the last naming no next reference (`end` `no-next`) |
| `format-4.1.0-paged-bound` | `4.1.0` | a paged source, two pages in one session, the declared bound (`maxPages` 2), the last naming a next reference (`end` `bound`) |

## How they were made

`TestRecordFormat4Recordings` (`internal/runner/recording_format4_test.go`) ran each stage through
Runner's workflow driver and the real Runtime, the tested Runtime of
`scripts/checks/build-pinned.sh` (v0.54.0, `94625cd`), on the test pack
`internal/runner/testdata/triage.pack.json`, which declares Core `0.2.0-draft`: the export schema of
version 2 names `0.2.0-draft` and `0.3.0` alone. The paged source is a stub gateway inside the test,
its receipts signed by a key made for the run; every value is synthetic. The recordings were made
once, at the tree of the commit that adds this directory, and are not made again: the producer
refuses a directory that exists, and CI does not run it.

`manifest.json` gives each file's SHA-256 and each recording's release digest, RFC 0020 section 1's,
with which its stage was frozen. Read every file as bytes; `.gitattributes` marks `vectors/**` as
not text.

## What holds them

`TestFormat4RecordingsVerify` (`internal/runner`), with no network and no Runtime, holds each file
to the manifest's digest; each export's preparation to its format and to Runner's reading of the
preparation schema of version 2 (the Spec's `v0.6.0` copy, `vectors/dialect-recording-2`); its Core
to a version that schema names; the export to its release digest and trusted profiles
(`VerifyInputs`), the record's binding of the preparation matching; and the paged read's end and
pages to the manifest. When they were made, each export and its preparation were also checked
against the Spec's two schemas by a general-purpose JSON Schema validator (draft 2020-12); CI does
not run that check.

Runner's offline workflow reader still refuses a recording that holds a stage of either format
`version-unread` ([docs/design/dialect-format-4.md](../../docs/design/dialect-format-4.md)); reading
recordings of `0.6.0` with the Spec's recording readers is the Spec's open follow-up.
