package runner

// Runner's path domain (#202). The paths it holds (the boot line's and a Go
// host's dir, workspace, runtime and inputRoot, and a relocation's dir,
// workspace, previousInputRoot and inputRoot) and every stored input root
// binding are valid UTF-8 with no NUL. Other host paths, such as signingKey
// and executorOwnership.root, are not held to it. A request outside it is
// refused, never normalized: encoding/json would decode an invalid byte, or an
// unpaired surrogate escape, as U+FFFD, which names another path. Raw-byte
// paths are not supported, and Runner never guesses the path a stored binding
// outside the domain stood for.
import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// The refusal codes of the path domain. Each refusal's message ends with its
// code in parentheses.
const (
	codeRequestNotUTF8           = "request-not-utf8"
	codePathUnpairedSurrogate    = "path-unpaired-surrogate"
	codePathNotUTF8              = "path-not-utf8"
	codePathContainsNUL          = "path-contains-nul"
	codeStoredBindingNotUTF8     = "stored-binding-not-utf8"
	codeStoredBindingContainsNUL = "stored-binding-contains-nul"
)

// bootPathMembers are the boot line's members in the path domain;
// relocationPathMembers are a relocation request's.
var (
	bootPathMembers       = []string{"dir", "workspace", "runtime", "inputRoot"}
	relocationPathMembers = []string{"dir", "workspace", "previousInputRoot", "inputRoot"}
)

// CheckBootLinePaths refuses a boot line, raw as it arrived, outside the path
// domain (checkRequestPaths), before it is decoded and before any state is
// opened.
func CheckBootLinePaths(line []byte) error {
	return checkRequestPaths("the boot line", line, bootPathMembers)
}

// checkRequestPaths refuses a request, raw as it arrived, whose bytes are not
// valid UTF-8, or one of whose path members is a JSON string with an unpaired
// surrogate escape. It runs before the request is decoded and names what it
// refuses as what: "the boot line" or "the relocation request". A member is
// one of members by name, compared as encoding/json compares a member with a
// field (an escaped or case-variant spelling is the member too), and every
// occurrence of it is checked, so a duplicate cannot hide one. The escapes
// are read as written (validInputEscapes), not as decoded: the decoder
// replaces an unpaired surrogate with U+FFFD. A request that is not one JSON
// object passes here, for the caller's decoding to refuse it.
func checkRequestPaths(what string, raw []byte, members []string) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("%s is not valid UTF-8; nothing was opened or recorded (%s)", what, codeRequestNotUTF8)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return nil
		}
		name, _ := t.(string)
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return nil
		}
		for _, m := range members {
			if strings.EqualFold(name, m) && !validInputEscapes(value) {
				return fmt.Errorf("%s member %q has an unpaired surrogate escape, which is no path; nothing was opened or recorded (%s)", what, m, codePathUnpairedSurrogate)
			}
		}
	}
	return nil
}

// checkPath refuses a host path outside the path domain, by the name of its
// member, without echoing it.
func checkPath(member, path string) error {
	if !utf8.ValidString(path) {
		return fmt.Errorf("%s is not valid UTF-8; Runner takes no raw-byte path (%s)", member, codePathNotUTF8)
	}
	if strings.IndexByte(path, 0) >= 0 {
		return fmt.Errorf("%s contains NUL (%s)", member, codePathContainsNUL)
	}
	return nil
}

// checkPaths refuses the first of name, path pairs outside the path domain.
func checkPaths(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if err := checkPath(pairs[i], pairs[i+1]); err != nil {
			return err
		}
	}
	return nil
}

// checkStoredBinding refuses a store's input root binding outside the path
// domain, which only a direct Go host could have stored: by name, with its
// bytes escaped for diagnosis. Runner does not guess the path it stood for.
func checkStoredBinding(binding string) error {
	code := ""
	switch {
	case !utf8.ValidString(binding):
		code = codeStoredBindingNotUTF8
	case strings.IndexByte(binding, 0) >= 0:
		code = codeStoredBindingContainsNUL
	default:
		return nil
	}
	return fmt.Errorf("the store's inputRoot binding %q is outside Runner's path domain (valid UTF-8, no NUL); Runner does not guess the path it stood for and opens or relocates nothing (%s)", binding, code)
}

// inputRootStatDeadline bounds the status read of the bound input root that
// GET /v1/status and the boot line make. A root on a mount that does not
// answer would otherwise hold the status reply, and the health probe with it,
// until the read returned.
const inputRootStatDeadline = 2 * time.Second

// errInputRootStatDeadline is the answer of a status read that did not return
// within its deadline. It is neither an absence nor a directory: the
// binding reports it as unreadable, so that whether the root exists is not
// known, as for any other read that fails for a reason but its absence.
var errInputRootStatDeadline = errors.New("the status of the bound input root did not return in time")

// rootStatProbe runs the status read of the input root at most once at a time.
// The read of a hung mount cannot be cancelled, so it is left running and
// every reply that arrives meanwhile waits on that same read for its own
// deadline: a root that never answers costs one goroutine, not one for each
// status request, and the goroutine ends when the mount answers or fails.
//
// Its zero value reads with os.Stat under inputRootStatDeadline; a test sets
// read and deadline before the first status.
type rootStatProbe struct {
	mu       sync.Mutex
	call     *rootStatCall
	read     func(string) (fs.FileInfo, error)
	deadline time.Duration
}

type rootStatCall struct {
	done chan struct{}
	info fs.FileInfo
	err  error
}

func (p *rootStatProbe) reader() func(string) (fs.FileInfo, error) {
	if p.read == nil {
		return os.Stat
	}
	return p.read
}

func (p *rootStatProbe) limit() time.Duration {
	if p.deadline == 0 {
		return inputRootStatDeadline
	}
	return p.deadline
}

// stat is the status read of root, or errInputRootStatDeadline when that read
// has not returned within the deadline.
func (p *rootStatProbe) stat(root string) (fs.FileInfo, error) {
	read, deadline := p.reader(), p.limit()
	p.mu.Lock()
	call := p.call
	if call == nil {
		call = &rootStatCall{done: make(chan struct{})}
		p.call = call
		go func(call *rootStatCall, read func(string) (fs.FileInfo, error), root string) {
			call.info, call.err = read(root)
			close(call.done)
			p.mu.Lock()
			if p.call == call {
				p.call = nil
			}
			p.mu.Unlock()
		}(call, read, root)
	}
	p.mu.Unlock()
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	select {
	case <-call.done:
		return call.info, call.err
	case <-timer.C:
		return nil, errInputRootStatDeadline
	}
}

// InputRootBinding is what Runner reports of the store's input root binding:
// whether it holds U+FFFD, which may be a literal character or may have
// replaced a byte lost before the path reached Runner (Runner cannot tell
// which and does not try), and whether the bound root exists as a directory.
// Unreadable is a bound root whose status could not be read for any reason
// but its absence, such as a permission refused on a directory above it, or a
// read that did not return within the deadline (a mount that does not
// answer): Exists is then false and says nothing, since Runner cannot tell. A
// regular file where a parent directory should be (ENOTDIR) is an absence.
type InputRootBinding struct {
	Root                 string
	ReplacementCharacter bool
	Exists               bool
	Unreadable           bool
}

// InputRootBinding is the store's input root binding as it is now. Open holds
// the stored binding equal to the configured one, so it is the configured
// root. Without an input root it is the zero value.
func (s *Service) InputRootBinding() InputRootBinding {
	b := InputRootBinding{Root: s.cfg.InputRoot}
	if b.Root == "" {
		return b
	}
	b.ReplacementCharacter = strings.ContainsRune(b.Root, utf8.RuneError)
	info, err := s.rootStat.stat(b.Root)
	b.Exists = err == nil && info.IsDir()
	b.Unreadable = err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
	return b
}

// String is the open diagnostic for a binding that holds U+FFFD, and empty for
// any other.
func (b InputRootBinding) String() string {
	if !b.ReplacementCharacter {
		return ""
	}
	exists := "the bound root exists"
	switch {
	case b.Unreadable:
		exists = "the bound root could not be read, so whether it exists is not known"
	case !b.Exists:
		exists = "the bound root does not exist"
	}
	return fmt.Sprintf("the inputRoot binding %q contains U+FFFD, which may stand for a byte lost before the path reached Runner; %s", b.Root, exists)
}
