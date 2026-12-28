package runner

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if real != filepath.Clean(path) {
		return errors.New("runner state must not use symlink directories")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return errors.New("runner state directory must be private (0700)")
	}
	return checkOwner(st)
}
func privateFile(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return errors.New("runner state file must be private and regular")
	}
	return checkOwner(st)
}
func saveFile(path string, b []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	return err
}
func readLimit(path string, limit int64) ([]byte, error) {
	if err := privateFile(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("artifact size limit exceeded")
	}
	return b, err
}
func (s *Service) pinRuntime(path string) (string, string, error) {
	// Runtime comes from the trusted host configuration, never an HTTP request.
	return pinExecutable(path, filepath.Join(s.cfg.Dir, "runtimes"))
}

// pinExecutable copies the executable at path into dir, named by its digest,
// and returns the copy: what runs is what was hashed.
func pinExecutable(path, dir string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 128<<20+1))
	if err != nil {
		return "", "", err
	}
	if len(b) > 128<<20 {
		return "", "", errors.New("runtime binary exceeds limit")
	}
	hash := digest(b)
	target := filepath.Join(dir, strings.TrimPrefix(hash, "sha256:"))
	if _, err = os.Lstat(target); os.IsNotExist(err) {
		err = saveFile(target, b, 0700)
	}
	if err != nil {
		return "", "", err
	}
	stored, err := readLimit(target, 128<<20)
	if err != nil {
		return "", "", err
	}
	if digest(stored) != hash {
		return "", "", errors.New("pinned runtime changed")
	}
	return target, hash, nil
}

type invocationError struct{ cause error }

func (e *invocationError) Error() string {
	return "Runtime refused or could not complete this invocation. Inspect the retained attempt diagnostics."
}
func (e *invocationError) Unwrap() error { return e.cause }

type boundedWriter struct {
	w io.Writer
	n int
}

func (b *boundedWriter) Write(p []byte) (int, error) {
	if len(p) > b.n {
		return 0, errors.New("runtime output limit exceeded")
	}
	n, e := b.w.Write(p)
	b.n -= n
	return n, e
}
func invoke(ctx context.Context, bin, dir, label string, args ...string) ([]byte, error) {
	return invokeWith(ctx, bin, dir, label, nil, args...)
}

// invokeWith is invoke, with env added to the Runtime's environment.
func invokeWith(ctx context.Context, bin, dir, label string, env []string, args ...string) ([]byte, error) {
	return invokeStarting(ctx, bin, dir, label, env, (*exec.Cmd).Start, args...)
}

type runtimeInvoker func(context.Context, string, string, string, []string, ...string) ([]byte, error)

func (s *Service) invoke(ctx context.Context, bin, dir, label string, args ...string) ([]byte, error) {
	return s.invokeWith(ctx, bin, dir, label, nil, args...)
}

func (s *Service) invokeWith(ctx context.Context, bin, dir, label string, env []string, args ...string) ([]byte, error) {
	return invokeStarting(ctx, bin, dir, label, env, s.startRuntime, args...)
}

// invokeStarting keeps one common diagnostics/deadline boundary for service and
// offline invocations. A Service always supplies its ownership-aware starter.
func invokeStarting(ctx context.Context, bin, dir, label string, env []string, start func(*exec.Cmd) error, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := os.OpenFile(filepath.Join(dir, label+".stdout"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	stderr, err := os.OpenFile(filepath.Join(dir, label+".stderr"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer stderr.Close()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	// No host provider credentials, config override, or inherited stdin.
	cmd.Env = append([]string{"LANG=C", "LC_ALL=C"}, env...)
	cmd.Stdout = &boundedWriter{out, maxOutput}
	cmd.Stderr = &boundedWriter{stderr, 1 << 20}
	cmd.WaitDelay = 2 * time.Second
	runErr := start(cmd)
	if runErr == nil {
		noteStart(ctx, label)
		runErr = cmd.Wait()
	}
	if err = out.Sync(); err != nil {
		return nil, err
	}
	if err = stderr.Sync(); err != nil {
		return nil, err
	}
	b, err := readLimit(filepath.Join(dir, label+".stdout"), maxOutput)
	if err != nil {
		return nil, err
	}
	if runErr != nil {
		return b, &invocationError{cause: runErr}
	}
	return b, nil
}
func (s *Service) preview(ctx context.Context, req PreviewRequest) (Release, error) {
	// Under manual admission the executor starts only the Runtime utilities it
	// admits, among which neither the packs schema answer
	// requireComparableFacts asks for (comparable_facts.go) nor the packs
	// covers answer a reviewedSet asks for (reviewed_set.go) is.
	if s.cfg.ExecutorAdmission != nil && (inputConversion(req.Input) != nil || req.RequireComparableFacts || req.ReviewedSet != nil) {
		return Release{}, manualUnsupported()
	}
	// A reviewed set is held to its bounds before anything is written.
	if err := req.ReviewedSet.check(); err != nil {
		return Release{}, err
	}
	limits, admissionErr := runtimeConversionLimits(ctx, s.runtime, s.cfg.Dir, inputConversion(req.Input), s.startRuntime)
	if admissionErr != nil {
		return Release{}, admissionErr
	}
	if e := runtimeConversionInput(limits, req.Input, req.Pack); e != nil {
		return Release{}, e
	}
	if len(req.Pack) == 0 || len(req.Pack) > 1<<20 {
		return Release{}, bad("invalid_pack", "Choose a pack smaller than 1 MiB.")
	}
	if len(req.Matrix) > 1<<20 {
		return Release{}, bad("invalid_matrix", "Choose a test matrix smaller than 1 MiB.")
	}
	normalized, err := s.normalizeInput(req.Input)
	if err != nil {
		return Release{}, err
	}
	req.Input = normalized
	if e := runtimeConversionInput(limits, req.Input, req.Pack); e != nil {
		return Release{}, e
	}
	select {
	case s.previewGate <- struct{}{}:
		defer func() { <-s.previewGate }()
	default:
		return Release{}, &apiError{429, "preview_busy", "A release preview is already running."}
	}
	var doc struct {
		ID          string `json:"id"`
		Version     string `json:"version"`
		Title       string `json:"title"`
		SpecVersion string `json:"specVersion"`
	}
	if json.Unmarshal([]byte(req.Pack), &doc) != nil || !supportedEvaluatorSpec(doc.SpecVersion, inputConversion(req.Input)) {
		return Release{}, bad("invalid_pack", unsupportedEvaluatorSpec(doc.SpecVersion, inputConversion(req.Input)))
	}
	r := Release{SchemaVersion: "1", ID: id("release_"), Pack: req.Pack, PackDigest: digest([]byte(req.Pack)), PackID: doc.ID, PackVersion: doc.Version, Title: doc.Title, RuntimeDigest: s.runtimeDigest, CreatedAt: now(), Sample: req.Input, Tests: "not-run"}
	if req.Input.Source != nil {
		mapping := req.Input.Source.Mapping
		r.InputMapping = &mapping
		if r.Dialect, err = releaseDialectIdentity(r); err != nil {
			return Release{}, err
		}
		if mapping.dialect() {
			r.InputProfiles = profilesUsed(mapping, s.inputProfiles())
		}
	}
	r.Config = releaseConfig(req.RequireComparableFacts)
	dir := filepath.Join(s.cfg.Dir, "releases", r.ID)
	// No release record names this directory until the release is saved, so
	// nothing would ever read or remove the directory of a check that ends in
	// a refusal or an error: it is removed once the answer is decided. A
	// removal that fails does not change the answer, and is logged.
	saved := false
	defer func() {
		if saved {
			return
		}
		remove := s.removeAll
		if remove == nil {
			remove = os.RemoveAll
		}
		if e := remove(dir); e != nil {
			log.Printf("runner: the private directory of the refused release check %s was not removed: %v", r.ID, e)
		}
	}()
	if err := privateDir(dir); err != nil {
		return r, err
	}
	// Before the Runtime is given a pack it may not read: a pack that declares
	// Core 0.5.0 or 0.6.0 is checked only by a Runtime that says it evaluates
	// that version.
	if refusal, asked := laterCoreUnsupported[doc.SpecVersion]; asked {
		if err := s.runtimeEvaluatesCore(ctx, dir, doc.SpecVersion, refusal); err != nil {
			return r, err
		}
	}
	// Before the Runtime is given a configuration it may not read.
	if req.RequireComparableFacts {
		if err := s.runtimeReadsComparableFacts(ctx, dir); err != nil {
			return r, err
		}
	}
	for name, b := range map[string][]byte{"pack.json": []byte(r.Pack), "jpack.json": []byte(r.Config)} {
		if err := saveFile(filepath.Join(dir, name), b, 0600); err != nil {
			return r, err
		}
	}
	// Before anything else is asked of the pack: a release held to a supplied
	// reviewed set is checked only when that lock covers its exact bytes.
	if req.ReviewedSet != nil {
		if r.SuppliedReviewedSet, err = s.coveredBy(ctx, dir, r, *req.ReviewedSet); err != nil {
			return r, err
		}
	}
	validation, err := s.invoke(ctx, s.runtime, dir, "validate", "spec", "validate", "pack.json", "--format", "json")
	if err != nil {
		return r, bad("validation_failed", "The pack did not pass Runtime validation. Correct it in Packs before creating a job.")
	}
	r.Validation = validation
	if _, err = s.invoke(ctx, s.runtime, dir, "lock", "packs", "lock", "--config", "jpack.json", "--format", "json"); err != nil {
		return r, err
	}
	// Lock is generated by Runtime itself. Its permissions are host defaults;
	// containing directory is private and tighten the file before retention.
	if err = os.Chmod(filepath.Join(dir, "jpack.lock.json"), 0600); err != nil {
		return r, err
	}
	lock, err := readLimit(filepath.Join(dir, "jpack.lock.json"), MaxBody)
	if err != nil {
		return r, err
	}
	r.Lock = string(lock)
	if r.InputMapping != nil && r.InputMapping.dialect() {
		r.MappingWarnings, err = s.checkMappingCoverage(ctx, r, dir)
		if err != nil {
			return r, err
		}
	}
	result, _, _, _, err := s.evaluate(ctx, r, req.Input, filepath.Join(dir, "preview"), true)
	if err != nil {
		return r, bad("preview_failed", "The sample input could not be evaluated. Check its facts and evidence values.")
	}
	r.Preview = result
	if req.Matrix != "" {
		r.TestEvidence = s.checkReleaseTests(ctx, r, req.Matrix, req.TestSource, filepath.Join(dir, "tests"))
		r.Tests = r.TestEvidence.Status
	}
	if e := fourReleaseDigestible(r); e != nil {
		return Release{}, e
	}
	err = s.saveReleaseBy(requesterFrom(ctx), r)
	saved = err == nil
	return r, err
}
func (s *Service) evaluate(ctx context.Context, r Release, input Input, dir string, rehearsal bool) (json.RawMessage, json.RawMessage, []byte, *RunBinding, error) {
	if !rehearsal && s.cfg.ExecutorAdmission != nil {
		return nil, nil, nil, nil, errManualInactive
	}
	if input.Source != nil && input.Source.Mapping.dialect() {
		if input.Preparation == nil || !mappingMatchesRelease(r, input) {
			return nil, nil, nil, nil, errors.New("missing or mismatched verified preparation")
		}
		at, e := time.Parse("2006-01-02T15:04:05Z", input.Preparation.VerifiedAt)
		if e != nil {
			return nil, nil, nil, nil, e
		}
		prepared, e := normalizeV2(input, r.InputProfiles, at)
		if e != nil {
			return nil, nil, nil, nil, e
		}
		if !sameJSON(encode(prepared.Preparation), encode(input.Preparation)) {
			return nil, nil, nil, nil, errors.New("retained preparation failed recomputation")
		}
		// The facts and evidence the Runtime is given are the derivation's,
		// as verify-run holds them: a run that retained other ones, or left
		// one out, is not evaluated, and none is filled in.
		if e := retainedInputsDerived(input, prepared); e != nil {
			return nil, nil, nil, nil, e
		}
	}
	if digest([]byte(r.Pack)) != r.PackDigest {
		return nil, nil, nil, nil, errors.New("release pack digest mismatch")
	}
	// A release checked against a supplied reviewed set still holds the lock
	// it was checked against: packs covers is not asked again, and its answer
	// stands only for these bytes (reviewed_set.go).
	if keepsUnheldReviewedSet(r) {
		return nil, nil, nil, nil, errors.New("release reviewed-set lock digest mismatch")
	}
	bin := filepath.Join(s.cfg.Dir, "runtimes", strings.TrimPrefix(r.RuntimeDigest, "sha256:"))
	b, err := readLimit(bin, 128<<20)
	if err != nil || digest(b) != r.RuntimeDigest {
		return nil, nil, nil, nil, errors.New("pinned Runtime is missing or changed")
	}
	signing := signingInputs{}
	if s.expectedKey != nil {
		signing = signingInputs{path: s.cfg.SigningKey, publicKey: hex.EncodeToString(s.expectedKey)}
	}
	return evaluateWithInvoker(ctx, bin, r, input, dir, rehearsal, signing, s.invokeWith, s.startRuntime)
}

// signingInputs is what an operational evaluation's Runtime is given to sign
// with: the signing key's path, and the public key Runner read from it at
// start, as 64 lowercase hexadecimal characters. Both are empty without a
// key.
type signingInputs struct{ path, publicKey string }

// errSidecarUnread is an operational evaluation, given a signing key, whose
// answer and trail were read and checked and whose signature sidecar could not
// be read. evaluateWith returns it with the answer and the trail: the record's
// signing fails, and the decision is kept (signingOf).
var errSidecarUnread = errors.New("operational audit signatures could not be read, and the record's signing fails")

// evaluateWith invokes the pinned Runtime at bin on the release's frozen pack,
// configuration and lock, and on one input, and checks what it answers. Only
// an operational evaluation appends to the directory's audit trail, and only
// it returns the trail's bytes, as read, beside the answer, and the bytes of
// the trail's signature sidecar, if the Runtime wrote one. Only it is given
// the signing key, when there is one: as JPACK_SIGNING_KEY, which names the
// key's path for the Runtime to read, and JPACK_SIGNING_PUBLIC_KEY, the
// public key the key is expected to have, whatever configVersion the
// release's configuration declares. A Runtime that cannot sign ignores both,
// and one that signs and does not know the expected key (before 0.30.0)
// ignores the second. A sidecar that cannot be read fails the evaluation
// without a key, as it always has, and with one is errSidecarUnread.
//
// Only an operational evaluation of a mapping-v2 run, with its preparation,
// is given the preparation's binding (binding.go), and only by a Runtime that
// takes one, which the Runtime's own `version` answer says: its record must
// then carry it byte for byte, and must carry none otherwise. What was passed
// is returned, nil for any other evaluation. A Runtime that refuses the
// binding fails the evaluation with errBindingRefused.
func evaluateWith(ctx context.Context, bin string, r Release, input Input, dir string, rehearsal bool, signing signingInputs) (json.RawMessage, json.RawMessage, []byte, *RunBinding, error) {
	return evaluateWithInvoker(ctx, bin, r, input, dir, rehearsal, signing, invokeWith)
}

// The evaluator a release is run under is the Core version its pack declares,
// exactly: specVersion selects it, and nothing else does. Runner admits the
// pinned Runtime's experimental 0.2.0-draft contract and its Core 0.3.0
// contract, on ordinary and selected retained-column runs alike (#188), and
// its Core 0.5.0 (#232) and 0.6.0 (#315) contracts on ordinary runs only. A
// pack is never evaluated under another version than the one it declares: a
// 0.2.0-draft, 0.3.0 or 0.5.0 pack is not upgraded, nor a 0.5.0 pack read as
// 0.6.0, though the two Cores' rules are the same, and the Runtime's answer
// must name the declared version (evaluatorSpecMatches). A selected run
// admits 0.3.0 only under the installed selection, as it did before ordinary
// runs did, and never 0.5.0 or 0.6.0: the retained-column companion it
// installs (Spec v0.3.0) is written against Core 0.3.0. Every other version,
// the unreleased working selector 0.4.0-draft and 0.4.0 among them, is
// refused.
func supportedEvaluatorSpec(version string, selection *ConversionContract) bool {
	switch version {
	case "0.2.0-draft":
		return true
	case "0.3.0":
		return selection == nil || selection.validate("document-validation", "preview", "preparation") == nil
	case core050, core060:
		return selection == nil
	}
	return false
}

// core050 is the Core version Spec v0.5.0 released, with annotations and
// value sets. It is evaluated only by a Runtime whose own version answer says
// so (runtimeEvaluatesCore).
const core050 = "0.5.0"

// core060 is the Core version Spec v0.6.0 released. Its rules are 0.5.0's
// (the Spec's v0.6.0 release notes): the selector alone moved. It is
// evaluated only by a Runtime whose own version answer says so
// (runtimeEvaluatesCore), as 0.5.0 is; a Runtime that reads 0.5.0 does not
// thereby read 0.6.0.
const core060 = "0.6.0"

// selectedLaterCoreRefusal is the refusal of a pack that declares Core 0.5.0
// or 0.6.0 on the selected retained-column path, which evaluates 0.2.0-draft
// and 0.3.0 only. The 0.5.0 one has the bytes it had before 0.6.0 was
// admitted.
func selectedLaterCoreRefusal(declared string) string {
	return `The selected retained-column path evaluates packs that declare specVersion 0.2.0-draft or 0.3.0, the Core its companion (Spec v0.3.0) is written against; this pack declares "` + declared + `", which this runner evaluates on ordinary runs only.`
}

// errCore050Unsupported and errCore060Unsupported refuse a release check of a
// pack that declares Core 0.5.0 or 0.6.0 on a pinned Runtime that does not
// say it evaluates that version. It is what the Runtime lacks, not a defect
// of the pack. The 0.5.0 one has the bytes it had before 0.6.0 was admitted.
var (
	errCore050Unsupported = bad("runtime_core_unsupported", `This pack declares specVersion "0.5.0", and the pinned Runtime does not say that it reads and evaluates it: its version answer must list 0.5.0 among its supportedSpecVersions and as an evaluator capability that is not staged and supports the base profile. Runtime 0.44.0 and later do. Pin such a Runtime, or check a pack that declares 0.2.0-draft or 0.3.0.`)
	errCore060Unsupported = bad("runtime_core_unsupported", `This pack declares specVersion "0.6.0", and the pinned Runtime does not say that it reads and evaluates it: its version answer must list 0.6.0 among its supportedSpecVersions and as an evaluator capability that is not staged and supports the base profile. Runtime 0.54.0 and later do. Pin such a Runtime, or check a pack that declares 0.2.0-draft, 0.3.0 or 0.5.0.`)
)

// laterCoreUnsupported is, for each Core version a release check asks the
// pinned Runtime about before it is given the pack, the refusal of a Runtime
// that does not say it evaluates that version. A pack that declares any other
// version is not asked about.
var laterCoreUnsupported = map[string]error{core050: errCore050Unsupported, core060: errCore060Unsupported}

// runtimeEvaluatesCore asks the pinned Runtime, invoked in dir, whether it
// reads and evaluates Core version, 0.5.0 or 0.6.0, and answers refusal when
// it does not say so. Its own version answer reports the two separately: it
// must list version among the document versions it reads
// (supportedSpecVersions), which its spec validate checks the pack against,
// and an evaluator capability whose specVersion is exactly version, that is
// not staged (a stage member, as Runtime 0.43.0 wrote for its unreleased
// 0.4.0-draft selector) and whose supportedProfiles lists base, the profile
// Runner's packs are read under, which its evaluations and packs test run
// under. Another version listed, 0.5.0 for a 0.6.0 pack among them, is not
// read as a yes. An answer that cannot be read, or that does not list both,
// refuses; neither is taken for a yes. The answer is read exactly: one with a
// duplicated member, or with a member whose name is one of these but for
// case, refuses, since a reader that keeps another of the two, or that
// matches names without case, could read a yes in it. Members the answer
// adds beside these are not read. It is asked before the Runtime is given the
// pack, so a Runtime that does not read the version never reports the pack
// as invalid. A pack that declares 0.2.0-draft or 0.3.0 is not asked about:
// its release check is the one it had. An invocation that did not exit,
// because the Runtime could not start, was stopped or was still running at
// the deadline, gave no answer, which says nothing of what the Runtime
// evaluates: it is Runner's own fault (500 store_error), as a packs schema
// invocation that did not exit is (runtimeReadsComparableFacts). One that
// exited, with any status, is read as above.
func (s *Service) runtimeEvaluatesCore(ctx context.Context, dir, version string, refusal error) error {
	out, err := s.invoke(ctx, s.runtime, dir, "evaluator-capabilities", "version", "--format", "json")
	if err != nil && exitStatus(err) == -1 {
		return err
	}
	if err != nil {
		return refusal
	}
	tree, err := readInputJSONDepth(out, 64)
	if err != nil {
		return refusal
	}
	answer, ok := versionMembers(tree, "outputVersion", "command", "status", "supportedSpecVersions", "evaluatorCapabilities")
	if !ok || answer["outputVersion"] != "2" || answer["command"] != "version" || answer["status"] != "valid" || !listsString(answer["supportedSpecVersions"], version) {
		return refusal
	}
	capabilities, _ := answer["evaluatorCapabilities"].([]any)
	admitted := false
	for _, entry := range capabilities {
		capability, ok := versionMembers(entry, "specVersion", "stage", "supportedProfiles")
		if !ok {
			return refusal
		}
		_, staged := capability["stage"]
		admitted = admitted || capability["specVersion"] == version && !staged && listsString(capability["supportedProfiles"], "base")
	}
	if !admitted {
		return refusal
	}
	return nil
}

// versionMembers is v, a decoded JSON object, when none of its members is
// named as one of names but for case.
func versionMembers(v any, names ...string) (map[string]any, bool) {
	object, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	for member := range object {
		for _, name := range names {
			if member != name && strings.EqualFold(member, name) {
				return nil, false
			}
		}
	}
	return object, true
}

// listsString says whether v, a decoded JSON value, is an array that has the
// string want among its items.
func listsString(v any, want string) bool {
	list, _ := v.([]any)
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// unsupportedEvaluatorSpec is the refusal of a pack whose declared Core
// version Runner does not evaluate on the path the release check asks for: it
// names the version the pack declares, when that is a short string, and the
// versions Runner evaluates there. The selected retained-column path keeps the
// refusal it had for every version but 0.5.0 and 0.6.0, which it refuses by
// name.
func unsupportedEvaluatorSpec(declared string, selection *ConversionContract) string {
	supported := "This runner evaluates packs that declare specVersion 0.2.0-draft, 0.3.0, 0.5.0 or 0.6.0"
	if selection != nil {
		if declared == core050 || declared == core060 {
			return selectedLaterCoreRefusal(declared)
		}
		supported = "This runner evaluates packs that declare specVersion 0.2.0-draft or 0.3.0"
	}
	switch {
	case declared == "":
		return supported + "; this pack declares none."
	case len(declared) > 64:
		return supported + "; this pack declares another version."
	}
	return fmt.Sprintf("%s; this pack declares %q.", supported, declared)
}

// expectedEvaluatorSpec is the Core version a release's runs are evaluated
// under: the one its pack declares, or "" when Runner evaluates none such.
// Every ordinary release Runner froze before 0.3.0 was admitted declares
// 0.2.0-draft, which it still names.
func expectedEvaluatorSpec(r Release) string {
	var pack struct {
		SpecVersion string `json:"specVersion"`
	}
	if json.Unmarshal([]byte(r.Pack), &pack) != nil || !supportedEvaluatorSpec(pack.SpecVersion, inputConversion(r.Sample)) {
		return ""
	}
	return pack.SpecVersion
}

func evaluatorSpecMatches(r Release, spec string) bool {
	expected := expectedEvaluatorSpec(r)
	return expected != "" && spec == expected
}

// evaluationLabel names an evaluation's invocation and its output files.
const evaluationLabel = "evaluation"

func evaluateWithInvoker(ctx context.Context, bin string, r Release, input Input, dir string, rehearsal bool, signing signingInputs, invoke runtimeInvoker, starters ...func(*exec.Cmd) error) (json.RawMessage, json.RawMessage, []byte, *RunBinding, error) {
	limits, admissionErr := runtimeConversionLimits(ctx, bin, filepath.Dir(dir), inputConversion(input), starters...)
	if admissionErr != nil {
		return nil, nil, nil, nil, admissionErr
	}
	if e := runtimeConversionInput(limits, input, r.Pack); e != nil {
		return nil, nil, nil, nil, e
	}
	// A selected release whose evaluator is not admitted reaches no Runtime,
	// as before #188. Every release's Runtime answer is held to the Core
	// version its pack declares (evaluatorSpecMatches, below), which no answer
	// matches when Runner evaluates no such version; preview refuses such a
	// pack by name before any release of it exists.
	if inputConversion(r.Sample) != nil && expectedEvaluatorSpec(r) == "" {
		return nil, nil, nil, nil, errors.New("unsupported retained release evaluator contract")
	}
	// The directory is exclusively created per invocation and never reused.
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, nil, nil, nil, err
	}
	var err error
	for name, b := range map[string][]byte{"pack.json": []byte(r.Pack), "jpack.json": []byte(r.Config), "jpack.lock.json": []byte(r.Lock), "facts.json": input.Facts} {
		if err = saveFile(filepath.Join(dir, name), b, 0600); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	args := []string{"experimental", "evaluate", "--pack-id", "target", "--config", "jpack.json", "--facts", "facts.json", "--format", "json"}
	if len(input.Evidence) > 0 {
		if err = saveFile(filepath.Join(dir, "evidence.json"), input.Evidence, 0600); err != nil {
			return nil, nil, nil, nil, err
		}
		args = append(args, "--evidence", "evidence.json")
	}
	if input.Preparation != nil && len(input.Preparation.Cites) > 0 && !rehearsal {
		if err = saveFile(filepath.Join(dir, "cites.json"), encode(input.Preparation.Cites), 0600); err != nil {
			return nil, nil, nil, nil, err
		}
		args = append(args, "--cites", "cites.json")
	}
	var bound *RunBinding
	var binding []byte
	if input.Preparation != nil && !rehearsal {
		status, e := bindingStatusInvoking(ctx, bin, dir, invoke)
		if e != nil {
			return nil, nil, nil, nil, e
		}
		if status == RunBound {
			binding = bindingDocument(preparationDigest(input.Preparation))
			if err = saveFile(filepath.Join(dir, bindingFile), binding, 0600); err != nil {
				return nil, nil, nil, nil, err
			}
			args = append(args, "--binding", bindingFile)
		}
		bound = &RunBinding{Status: status}
	}
	if rehearsal {
		args = append(args, "--rehearsal")
	}
	var env []string
	if !rehearsal && signing.path != "" {
		env = []string{"JPACK_SIGNING_KEY=" + signing.path, "JPACK_SIGNING_PUBLIC_KEY=" + signing.publicKey}
	}
	out, err := invoke(ctx, bin, dir, evaluationLabel, env, args...)
	if err != nil && binding != nil && refusedBinding(out) {
		return nil, nil, nil, nil, errBindingRefused
	}
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var result struct {
		OutputVersion string          `json:"outputVersion"`
		Status        string          `json:"status"`
		PackID        string          `json:"packId"`
		PackVersion   string          `json:"packVersion"`
		Spec          string          `json:"evaluatorSpecVersion"`
		Rehearsal     bool            `json:"rehearsal"`
		Disposition   json.RawMessage `json:"disposition"`
	}
	if json.Unmarshal(out, &result) != nil || result.OutputVersion != "2" || result.Status != "evaluated" || result.PackID != r.PackID || result.PackVersion != r.PackVersion || !evaluatorSpecMatches(r, result.Spec) || result.Rehearsal != rehearsal || len(result.Disposition) == 0 {
		return nil, nil, nil, nil, errors.New("unsupported or mismatched Runtime response")
	}
	if rehearsal {
		return out, nil, nil, nil, nil
	}
	audit, err := readLimit(filepath.Join(dir, "audit", "evaluations.jsonl"), int64(artifactLimit(inputConversion(input), maxOutput, columnRecordLimit+1)))
	if err != nil {
		return nil, nil, nil, nil, errors.New("operational audit record could not be read")
	}
	// The record's line, exactly, is what a digest of the record and the run's
	// entry in the installation's chain of runs are taken over. A trail that is
	// not that one line, ended by a newline, still parses, but no line of it is
	// the record: the evaluation is refused, and its run is not completed
	// without them.
	if recordLine(audit) == nil {
		return nil, nil, nil, nil, errors.New("operational audit record is not one line ended by a newline, so its exact bytes cannot be kept")
	}
	var record struct {
		Version string `json:"recordVersion"`
		Kind    string `json:"kind"`
		Run     string `json:"run"`
		Pack    struct {
			Digest string `json:"digest"`
		} `json:"pack"`
		Inputs struct {
			Facts    json.RawMessage `json:"facts"`
			Evidence json.RawMessage `json:"evidence"`
			Supplied bool            `json:"evidenceSupplied"`
		} `json:"inputs"`
		Disposition json.RawMessage `json:"disposition"`
		Reviewed    bool            `json:"reviewed"`
		Cites       json.RawMessage `json:"cites"`
	}
	same := func(a, b []byte) bool {
		ac, e := canonical(a)
		if e != nil {
			return false
		}
		bc, e := canonical(b)
		return e == nil && bytes.Equal(ac, bc)
	}
	if json.Unmarshal(audit, &record) != nil || record.Version != "1" || record.Kind != "evaluation" || record.Run == "" || !record.Reviewed || record.Pack.Digest != r.PackDigest || !same(record.Inputs.Facts, input.Facts) || record.Inputs.Supplied != (len(input.Evidence) > 0) || !same(record.Disposition, result.Disposition) || (len(input.Evidence) > 0 && !same(record.Inputs.Evidence, input.Evidence)) {
		return nil, nil, nil, nil, errors.New("operational audit does not match this invocation")
	}
	if input.Preparation != nil && !auditCitesMatch(record.Cites, input.Preparation.Cites) {
		return nil, nil, nil, nil, errors.New("operational audit citations do not match verified input")
	}
	// The record carries the binding passed, byte for byte, or none when none
	// was: one dropped, changed or added fails the evaluation, as citations do.
	if recorded, e := recordBinding(recordLine(audit)); e != nil || !bytes.Equal(recorded, binding) {
		return nil, nil, nil, nil, errRecordBinding
	}
	signatures, err := readSidecar(filepath.Join(dir, "audit", "signatures.jsonl"))
	switch {
	case err != nil && signing.path != "":
		return out, audit, nil, bound, errSidecarUnread
	case err != nil:
		return nil, nil, nil, nil, errors.New("operational audit signatures could not be read")
	}
	return out, audit, signatures, bound, nil
}

// readSidecar reads an attempt's signature sidecar, held as the trail is: a
// private file of Runner's attempt directory, here of at most maxSidecar
// bytes. There is none when signing is off, or the Runtime cannot sign, and
// none is not an error. What the sidecar holds is read when the run completes,
// with a signing key, to hold the record to the expected key (signingOf), and
// when a run is verified: a sidecar that holds no valid signature leaves the
// record unsigned, as a signature the Runtime could not write does.
func readSidecar(path string) ([]byte, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	b, err := readLimit(path, maxSidecar)
	if err != nil || len(b) == 0 {
		return nil, err
	}
	return b, nil
}
