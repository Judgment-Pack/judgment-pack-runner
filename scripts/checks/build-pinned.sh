#!/usr/bin/env bash
# CI steps: check out and build the pinned Runtimes, the ownership-era Runner and the durable
# Gateway contract into .ci/ (ignored by git); the binaries land in .ci/bin. A checkout already at
# its pin is reused. Run from the repository root.
set -e
root=$(git rev-parse --show-toplevel)
bin=$root/.ci/bin
mkdir -p "$bin"

# fetch_pin REPOSITORY COMMIT DIR: DIR holds REPOSITORY at COMMIT.
fetch_pin() {
  [ "$(git -C "$3" rev-parse HEAD 2>/dev/null)" = "$2" ] && return 0
  rm -rf "$3"; mkdir -p "$3"
  git -C "$3" init -q
  git -C "$3" fetch -q --depth 1 "https://github.com/Judgment-Pack/$1.git" "$2"
  git -C "$3" checkout -q FETCH_HEAD
}

# Real-Runtime tests must run in CI, not silently skip behind an unset
# JPACK_TEST_BIN. Pin the independently versioned evaluator contract.
# A commit is pinned and not a tag, since a commit cannot come to name
# other code. The name after it is the release the commit was taken
# from when the pin was set: whoever moves one moves the other.
# v0.26.0 is the first Runtime release that chains and signs its trail,
# so TestTheRuntimesVerifierReadsTheChainOfRuns,
# TestASignedRunKeepsItsSignature and
# TestVerifyRunChecksARunTheRuntimeSigned run here and do not skip (#35).
# v0.30.0 is the first that refuses to sign with a seed whose public
# key is not JPACK_SIGNING_PUBLIC_KEY, which
# TestASeedReplacedAfterStartSignsNothing needs (#54). v0.31.0 is the
# first that takes a caller's binding (`--binding`, runtime ADR-0050),
# which the binding tests need (#55). A pin moved to a Runtime without
# `jpack audit` or `--binding` would skip them again, and the step after
# the tests fails if any of them does not pass.
# The tested Runtime: published v0.54.0 (the signed tag's commit), moved
# from v0.46.0 (d780245), which was moved from 09206e7 (main at runtime
# #291, contained in v0.38.0) (#315).
fetch_pin judgment-pack-runtime 94625cd284dd29d84f21566462f224c76783a3df "$root/.ci/runtime"
# The build names the pin's release, as the release build does, so a
# test can tell what the Runtime under test answers by its release
# (TestTheRuntimesVerifierReadsTheChainOfRuns). Whoever moves the pin
# moves the version with it.
(cd "$root/.ci/runtime" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.54.0" -o "$bin/jpack" ./cmd/jpack)

# Dedicated retained-column companion: published v0.39.0 (the signed tag's
# commit). Its exact Spec v0.3.0/Base report (selector retained-column/1@27cb29bf)
# and both selected Core lifecycles are required separately from the historical
# ordinary and earlier Runtime contracts above/below.
fetch_pin judgment-pack-runtime 12793d2dd24d18549567ac422711a2b3c1489f04 "$root/.ci/runtime-retained"
(cd "$root/.ci/runtime-retained" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.39.0" -o "$bin/jpack-retained" ./cmd/jpack)

# The first Runtime with `packs covers` (runtime ADR-0072): published v0.41.0
# (the signed tag's commit). A release check held to a supplied reviewed set
# asks it whether the lock covers the pack (#210), and every other reviewedSet
# test answers with a script, so
# TestSuppliedReviewedSetAgreesWithTheRuntimesPacksCovers holds Runner's
# reading of the verb's answers to the Runtime's own: a lock that covers the
# pack, one with no entry for it and one that is not JSON. The tested Runtime
# above has no such verb. A pin moved to a Runtime without it would skip the
# test, and the step after the tests fails if it does not pass.
fetch_pin judgment-pack-runtime 6a210acea89c4c71dadf5cf3d024f6f09434d5e7 "$root/.ci/runtime-covers"
(cd "$root/.ci/runtime-covers" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.41.0" -o "$bin/jpack-covers" ./cmd/jpack)

# The first Runtime that reads and evaluates Core 0.5.0 (Spec v0.5.0:
# annotations and value sets; runtime ADR-0077): published v0.44.0 (the
# signed tag's commit). Its version answer lists 0.5.0 among its
# supportedSpecVersions and as an evaluator capability with no stage, which
# Runner asks for before it gives a Runtime a 0.5.0 pack (#232), so
# TestOrdinaryCore050RealRuntimeSideBySide runs 0.2.0-draft, 0.3.0 and 0.5.0
# side by side through it. The earlier Runtime and the retained-column
# companion stay where they are: neither says it evaluates Core 0.5.0, and
# TestCore050RefusedByARealRuntimeThatDoesNotSayItEvaluatesIt needs them not to.
# A pin moved to a Runtime that does not say it evaluates 0.5.0 fails the
# test, and the step after the tests fails if it does not pass. It does not
# say it evaluates Core 0.6.0, and
# TestCore060RefusedByARealRuntimeThatDoesNotSayItEvaluatesIt needs it not to.
fetch_pin judgment-pack-runtime 8955c9f3eb1faaf52378c292329f2b476d528d94 "$root/.ci/runtime-core050"
(cd "$root/.ci/runtime-core050" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.44.0" -o "$bin/jpack-core050" ./cmd/jpack)

# The first Runtime that reads and evaluates Core 0.6.0 (Spec v0.6.0, whose
# Core rules are 0.5.0's; runtime ADR-0104): published v0.54.0 (the signed
# tag's commit). Its version answer lists 0.6.0 among its
# supportedSpecVersions and as an evaluator capability with no stage, which
# Runner asks for before it gives a Runtime a 0.6.0 pack (#315), so
# TestOrdinaryCore060RealRuntimeSideBySide runs 0.2.0-draft, 0.3.0, 0.5.0 and
# 0.6.0 side by side through it. It is the tested Runtime's commit today and
# is pinned apart, as the Core 0.5.0 companion is, so a later move of the
# tested Runtime leaves the test on the release it names. The Core 0.5.0
# companion, the earlier Runtime and the retained-column companion stay where
# they are: none says it evaluates Core 0.6.0, and
# TestCore060RefusedByARealRuntimeThatDoesNotSayItEvaluatesIt needs them not
# to. A pin moved to a Runtime that does not say it evaluates 0.6.0 fails the
# test, and the step after the tests fails if it does not pass.
fetch_pin judgment-pack-runtime 94625cd284dd29d84f21566462f224c76783a3df "$root/.ci/runtime-core060"
(cd "$root/.ci/runtime-core060" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.54.0" -o "$bin/jpack-core060" ./cmd/jpack)

# Test-only old companion: its current-store refusal is part of the
# explicit manual-store preparation contract, not a release dependency.
fetch_pin judgment-pack-runner 1cc6b29885b344716a970cd21fefeaca0a4edaeb "$root/.ci/runner-old"
(cd "$root/.ci/runner-old" && go build -buildvcs=false -trimpath -o "$bin/jpack-runner-old" ./cmd/jpack-runner)

# A Runtime that signs and does not know the expected key, as every
# release from v0.26.0 to v0.29.x: Runner must name the key a replaced
# seed signed under (TestAnEarlierRuntimeSigningWithAReplacedSeedIsNamed,
# #54). It takes no binding either, as every release before v0.31.0:
# Runner must give it none, and verify-run report its record unbound
# (TestARuntimeWithoutTheBindingIsGivenNone,
# TestVerifyRunReportsARecordTheRuntimeDidNotBind, #55). Pinned by
# commit as the tested Runtime is. The commit is v0.27.1.
fetch_pin judgment-pack-runtime 7a2fcfe20cedba5f164246fc544c4920971d2c56 "$root/.ci/runtime-earlier"
(cd "$root/.ci/runtime-earlier" && go build -trimpath -ldflags "-X github.com/Judgment-Pack/judgment-pack-runtime/internal/result.CLIVersion=0.27.1" -o "$bin/jpack-earlier" ./cmd/jpack)

# The durable Gateway contract. The commit is v0.28.0 (the signed tag's
# commit), moved from v0.23.0, which was moved from v0.9.1 (#192). Its receipts may carry an
# acquisition's descriptorProvenance (gateway SPEC.md section 9), which
# the Runner's verifier accepts as a signed member it does not check
# against artifacts it does not hold.
fetch_pin judgment-pack-gateway c5b12d2b84b68c2da43bdf1e72de4fae82640b40 "$root/.ci/gateway"
(cd "$root/.ci/gateway/go" && go build -trimpath -o "$bin/gateway" .)
(cd "$root/.ci/gateway/adapters" && go build -trimpath -o "$bin/adapter-mcp" ./cmd/adapter-mcp)
