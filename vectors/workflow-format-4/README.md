# Workflow stages of dialect formats 4.0.0 and 4.1.0

`spec/` holds the Spec's hand-written vectors for a workflow stage whose dialect is of format `4.0.0`
or `4.1.0` (RFC 0020, the amendment of 2026-11-15, of `specVersion` `0.6.0`), copied byte for byte
from the Spec repository's `conformance/dialect/workflow-format-4/` at its tag `v0.6.0`, commit
`5c2367280813763a8ca7731c57b3ca8b23b6f7d7` (issue #314; before, the staged copy of commit
`0d5bdea`): its `README.md`, `manifest.json`, and each case's workflow document and release, the
release with every member Runner's `Release` declares among them. The stages' dialects are the format vectors' own, read from their copies in
`vectors/dialect-format-4/` and `vectors/dialect-format-4.1/`. Nothing here was recorded from the
Runner's code: every digest is the Spec's, written by hand. Their relative links point into the Spec
repository, not this one.

The files are held to the SHA-256 their Spec commit gives them
(`internal/runner/workflow_format4_test.go`). Never convert their line endings (`.gitattributes`);
never edit them. A new Spec revision is taken by copying its files again, in one change, with the pin
above.

`TestWorkflowStagesOfFormat4AgreeWithTheSpecVectors` holds Runner to each of the four cases: the
dialect digest; the stage's form as the workflow reader reads it (`workflowReader`), each terminal
stage admitted and `stage-4.0.0-terminal-selection` refused `input-malformed`, a `selection`
belonging only to a stage another stage consumes (`spec/workflow.md` section 3); and the release
digest of RFC 0020 section 1. Each stage's `sample` is set aside before the stage is read, as
Runner's executor does not read it yet (issue #170). One answer differs, and the test holds it so
that a change is seen: where the Spec's reader of `0.6.0` admits a stage's selector of either
format, Runner's offline reader of a recording still refuses it `version-unread`
([docs/design/dialect-format-4.md](../../docs/design/dialect-format-4.md)).
The reading is by the same maintainer as the Spec's reference reader: it is not an independent
implementation, and no conformance claim is made of it.
