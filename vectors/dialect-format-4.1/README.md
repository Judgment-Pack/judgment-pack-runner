# Dialect format 4.1.0 vectors

`spec/` holds the Spec's hand-written vectors for dialect format `4.1.0`, a paged `operation`
source (the Spec's RFC 0033, accepted, of `specVersion` `0.6.0`), copied byte for byte from the
Spec repository's `conformance/dialect/format-4.1/` at its tag `v0.6.0`, commit
`5c2367280813763a8ca7731c57b3ca8b23b6f7d7` (issue #314; before, the staged copy of commit `0d5bdea`):
its `README.md`, `manifest.json` and the 90 vector directories, one for each row of the RFC's
Conformance table. Nothing here was recorded from the Runner's code: every expected answer is the
Spec's, written by hand. Their relative links point into the Spec repository, not this one.

The files are held to their digests (`internal/runner/dialect_format41_test.go`): the two
top-level files to the SHA-256 their Spec commit gives them, and every file of a vector to the
SHA-256 the manifest names. Never convert their line endings (`.gitattributes`); never edit them. A
new Spec revision is taken by copying its files again, in one change, with the pin above.

`internal/runner/dialect_format41_test.go` runs every vector through
`jpack-runner verify-preparation`'s reader (`VerifyPreparation`), each held to the manifest's
expected answer. One vector, `paged-research-in-paged-session`, is not read, and why is in
[the design note](../../docs/design/dialect-format-4.md), section 7. The reading is by the same
maintainer as the Spec's reference reader: it is not an independent implementation, and no
conformance claim is made of it.
