package runner

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// pagedCall is one acquisition the paged feed was asked: its session, the
// request's change reference, window and next reference, and the status it
// was answered.
type pagedCall struct {
	session, since, from, until, cursor string
	status                              int
}

// pagedFeed is a stub gateway whose source pages (RFC 0033): page k holds
// the items 2k and 2k+1 and names ref-(k+1) next, and the last of its pages
// names none and a change reference after-<since>. It answers each call of
// a session as the session's next call index, its receipt chained to the
// call before, and a call answer gives another status with the gateway's
// own refusal: a 410 with source_reference_expired, a 429 with a wait.
type pagedFeed struct {
	t      *testing.T
	p      InputProfile
	key    ed25519.PrivateKey
	pages  int
	answer func(c pagedCall) int
	// nextOf, when set, names the next reference page k gives instead of
	// ref-(k+1), "" for the end of the feed there.
	nextOf func(k int) string
	url    string
	mu     sync.Mutex
	calls  []pagedCall
	chain  map[string][]string
	sealed map[string]bool
}

func newPagedFeed(t *testing.T, pages int, answer func(c pagedCall) int) *pagedFeed {
	t.Helper()
	p, key := testProfile(t)
	f := &pagedFeed{t: t, p: p, key: key, pages: pages, answer: answer, chain: map[string][]string{}, sealed: map[string]bool{}}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	f.url = server.URL
	return f
}

func (f *pagedFeed) serve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Session   string          `json:"session"`
		Arguments json.RawMessage `json:"arguments"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/seal" {
		f.sealed[req.Session] = true
		w.Write([]byte(`{}`))
		return
	}
	var args struct {
		Arguments struct {
			Since, From, Until, Cursor string
		} `json:"arguments"`
	}
	json.Unmarshal(req.Arguments, &args)
	c := pagedCall{session: req.Session, since: args.Arguments.Since, from: args.Arguments.From, until: args.Arguments.Until, cursor: args.Arguments.Cursor, status: 200}
	if f.answer != nil {
		c.status = f.answer(c)
	}
	f.calls = append(f.calls, c)
	if c.status != 200 {
		code := "gateway_busy"
		if c.status == 410 {
			code = referenceExpired
		} else {
			w.Header().Set("Retry-After", "1")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(c.status)
		fmt.Fprintf(w, `{"code":%q,"error":"not served"}`, code)
		return
	}
	k := 0
	if c.cursor != "" {
		k, _ = strconv.Atoi(strings.TrimPrefix(c.cursor, "ref-"))
	}
	page := map[string]any{"items": []int{2 * k, 2*k + 1}}
	next := ""
	if k+1 < f.pages {
		next = "ref-" + strconv.Itoa(k+1)
	}
	if f.nextOf != nil {
		next = f.nextOf(k)
	}
	if next != "" {
		page["next"] = next
	} else {
		page["latest"] = "after-" + c.since
	}
	chain := f.chain[req.Session]
	index := len(chain)
	var previous any
	if index > 0 {
		previous = chain[index-1]
	}
	salt := bytes.Repeat([]byte{byte(index + 1)}, 32)
	result := encode(page)
	at := time.Now().UTC().Format(time.RFC3339)
	receipt := map[string]any{"receiptVersion": "3", "kind": "acquisition", "sessionId": req.Session, "callIndex": index, "prevSignature": previous, "source": f.p.Source, "resultDigest": digest(canonTest(f.t, result)), "servedAt": at, "authority": f.p.Authority, "keyId": keyID(f.p.PublicKey), "argumentsCommitment": digest(append(append(salt, []byte("args:")...), canonTest(f.t, req.Arguments)...)), "caller": nil, "acquisition": map[string]any{"shape": f.p.Shape, "adapter": f.p.Adapter, "endpoint": f.p.Endpoint, "statement": nil, "snapshot": "query-123", "peerIdentity": nil, "schema": nil, "upstreamToken": nil, "observedAt": at}}
	signReceipt(f.t, receipt, f.key)
	f.chain[req.Session] = append(chain, receipt["signature"].(string))
	json.NewEncoder(w).Encode(map[string]any{"receipt": receipt, "result": json.RawMessage(result), "salts": map[string]string{"args": hex.EncodeToString(salt)}})
}

// taken are the calls the feed was asked since the last, and forgets them.
func (f *pagedFeed) taken() []pagedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

func (f *pagedFeed) isSealed(session string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sealed[session]
}

// pagedFeedDialect is a dialect of format 4.1.0 whose one source, changes,
// is the feed's, paged by its next reference into the request's cursor: its
// case names a change reference, since, and a window, from and until, each
// passed to the source, and a label the source is not passed.
func pagedFeedDialect(p InputProfile) string {
	return `{"formatVersion":"4.1.0","id":"urn:judgmentpack:dialect:paged-feed","version":"0.1.0",
 "case":{"parameters":{"since":{"pointer":"/since","type":"string"},"from":{"pointer":"/from","type":"timestamp"},"until":{"pointer":"/until","type":"timestamp"},"label":{"pointer":"/label","type":"string"}},"facts":[],"evidence":[]},
 "sources":[{"name":"changes","kind":"operation","profile":"` + p.ID + `","profileDigest":"` + profileHash(p) + `","maxAge":300,
  "arguments":{"tool":"lookup","arguments":{"since":{"$param":"since"},"from":{"$param":"from"},"until":{"$param":"until"}}},
  "paging":{"next":"/next","noNext":"absent","fills":"/arguments/cursor","items":"/items","maxPages":8},
  "read":{"copy":{"facts":[{"target":"/changes/end","source":"/end"},{"target":"/changes/items","source":"/items"},{"target":"/changes/pages","source":"/pages"}],"evidence":[]}}}]}`
}

// unversionedRuntime is completingRuntime for a run of a preparation, its
// evidence and citations in its record, naming no release, as a build
// without its release's version does: the run is evaluated without a
// binding (bindingStatusOf).
func unversionedRuntime(t *testing.T, dir string) string {
	return fakeRuntime(t, dir, `if [ "$1" = version ]; then printf '%s\n' '{"tool":{"version":"0.0.0"}}'; exit 0; fi
mkdir -p audit
printf '{"recordVersion":"1","kind":"evaluation","run":"fake","reviewed":true,"pack":{"digest":"%s"},"inputs":{"facts":%s,"evidence":%s,"evidenceSupplied":true},"cites":%s,"disposition":`+journalDisposition+`}\n' '`+digest([]byte(journalPack))+`' "$(cat facts.json)" "$(cat evidence.json)" "$(cat cites.json)" > audit/evaluations.jsonl
printf '%s\n' '{"outputVersion":"2","status":"evaluated","packId":"journal","packVersion":"1.0.0","evaluatorSpecVersion":"0.2.0-draft","rehearsal":false,"disposition":`+journalDisposition+`}'`)
}

// changeCursor keeps the change reference the last page names, from start.
var changeCursor = &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "change", Parameter: "since", Reference: "/latest", First: "start"}}}

// pagedWorld is a job on a release of the feed's dialect, keeping the cursor
// paging names, with a schedule trigger whose occurrences acquire from the
// feed; its runs are evaluated by a Runtime that completes them.
type pagedWorld struct {
	s     *Service
	feed  *pagedFeed
	job   Job
	tr    Trigger
	clock *time.Time
	input *AutomaticInput
}

func newPagedWorld(t *testing.T, policy *RetryPolicy, paging *JobPaging, feed *pagedFeed) *pagedWorld {
	t.Helper()
	return newPagedWorldOf(t, pagedFeedDialect(feed.p), `{"since":"seed","from":"2026-01-01T00:00:00Z","until":"2026-01-01T00:00:00Z","label":"feed"}`, policy, paging, feed)
}

// newPagedWorldOf is newPagedWorld on the dialect given, whose occurrences
// are prepared from the case given, its job under the scope identifier
// scope names, if any.
func newPagedWorldOf(t *testing.T, dialect, caseJSON string, policy *RetryPolicy, paging *JobPaging, feed *pagedFeed, scope ...string) *pagedWorld {
	t.Helper()
	w := pagedRunner(t, journalConfig(t), feed)
	w.release(t, dialect, "Paging", strings.Join(scope, ""), policy, paging)
	c := constantTrigger(time.Now())
	c.Input = &AutomaticInput{Kind: "mapped-sources", Case: json.RawMessage(caseJSON)}
	tr, e := w.s.configureTrigger(w.job.ID, "", 0, c)
	must(t, e)
	w.tr, w.input = tr, c.Input
	return w
}

// pagedRunner is a Runner opened over cfg's store, holding the feed's
// profile and connection and a Runtime that completes a preparation's runs,
// its clock stopped: a pagedWorld with no job yet. Its input root is cfg's,
// or one of its own: another Runner of the store holds the same one, and
// shares a world's job and trigger.
func pagedRunner(t *testing.T, cfg Config, feed *pagedFeed) *pagedWorld {
	t.Helper()
	cfg.disableAutomation = true
	if cfg.InputRoot == "" {
		cfg.InputRoot = t.TempDir()
	}
	s, e := Open(cfg)
	must(t, e)
	t.Cleanup(func() { s.Close() })
	clock := time.Now().UTC().Truncate(time.Second)
	s.clock = func() time.Time { return clock }
	unversionedRuntime(t, s.cfg.Dir)
	cfg.InputProfiles = []InputProfile{feed.p}
	cfg.GatewayConnections = []GatewayConnection{{Profile: feed.p.ID, URL: feed.url}}
	s.cfg = cfg
	return &pagedWorld{s: s, feed: feed, clock: &clock}
}

// release makes the world's job, named name under scope, keeping paging's
// cursors, on a release of dialect made for it.
func (w *pagedWorld) release(t *testing.T, dialect, name, scope string, policy *RetryPolicy, paging *JobPaging) {
	t.Helper()
	r := Release{SchemaVersion: "1", ID: id("release_"), Pack: journalPack, PackDigest: digest([]byte(journalPack)), PackID: "journal", PackVersion: "1.0.0", Title: "Journal", RuntimeDigest: unversionedRuntime(t, w.s.cfg.Dir), CreatedAt: now(), Sample: journalInput(), Tests: "not-run"}
	var m InputMapping
	must(t, strictJSON([]byte(dialect), &m))
	r.InputMapping, r.InputProfiles = &m, []InputProfile{w.feed.p}
	var e error
	r.Dialect, e = releaseDialectIdentity(r)
	must(t, e)
	must(t, w.s.saveRelease(r))
	w.job, e = w.s.createJobPaged(requester{}, name, r.ID, scope, nil, policy, paging)
	must(t, e)
}

// prepare admits an occurrence under key and lets the preparation workers
// take one turn.
func (w *pagedWorld) prepare(t *testing.T, key string) Occurrence {
	t.Helper()
	o := newOccurrence(w.tr, w.job, time.Now())
	o.PendingInput = w.input
	must(t, w.s.store.update(func(tx runTx) error { _, err := w.s.admitOccurrence(tx, w.tr, o, key, ""); return err }))
	return w.step(t, o.ID)
}

func (w *pagedWorld) step(t *testing.T, id string) Occurrence {
	t.Helper()
	must(t, w.s.prepareOccurrence(t.Context()))
	o, e := w.s.occurrence(id)
	must(t, e)
	return o
}

// run dispatches an accepted occurrence and evaluates its run.
func (w *pagedWorld) run(t *testing.T, o Occurrence) Run {
	t.Helper()
	must(t, w.s.dispatchOccurrence(o, time.Now()))
	_, e := w.s.dispatchNext(t.Context())
	must(t, e)
	o, e = w.s.occurrence(o.ID)
	must(t, e)
	r, e := w.s.run(o.RunID)
	must(t, e)
	return r
}

// cursor is the job's cursor of changes, and the run that wrote it.
func (w *pagedWorld) cursor(t *testing.T) (string, string) {
	t.Helper()
	held, e := w.s.store.pagingCursors(w.job.ID)
	must(t, e)
	return held["changes"].Value, held["changes"].RunID
}

// onePagedRead is an occurrence's one paged read, checked to be the session's
// calls 0 to pages-1.
func onePagedRead(t *testing.T, o Occurrence, pages int, end string) PagedRead {
	t.Helper()
	if o.State != "accepted" || o.Input == nil || len(o.Paging) != 1 {
		t.Fatalf("the occurrence is not accepted with its paged read: %s %s %+v", o.State, o.Reason, o.Paging)
	}
	read := o.Paging[0]
	if read.Source != "changes" || read.Pages != pages || read.End != end || len(read.Receipts) != pages {
		t.Fatalf("the paged read: %+v", read)
	}
	for i, c := range read.Receipts {
		if c.SessionID != read.Receipts[0].SessionID || c.CallIndex != i || c.Signature == "" {
			t.Fatalf("receipt %d is not call %d of the read's session: %+v", i, i, c)
		}
	}
	if got := len(o.Input.Source.Sources["changes"].Pages); got != pages {
		t.Fatalf("the input holds %d pages, want %d", got, pages)
	}
	return read
}

// RFC 0033 and docs/design/paging.md, sections 4.2 and 4.3: an occurrence
// fills the job's cursor into the case and reads every page in one session,
// request i formed from page i-1 by fills, each page its own receipt, and
// seals it; the cursor is written by the run that completes, which names the
// pages and their receipts, and the next occurrence reads from it.
func TestAPagedSourceIsReadInOneSessionAndItsCursorMovesWithItsRun(t *testing.T) {
	w := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 3, nil))
	o := w.prepare(t, "first")
	read := onePagedRead(t, o, 3, "no-next")
	if read.FullReRead || read.Cursor == nil || *read.Cursor != (CursorAdvance{From: "start", To: "after-start"}) {
		t.Fatalf("the read's cursor: %+v", read.Cursor)
	}
	calls := w.feed.taken()
	if len(calls) != 3 {
		t.Fatalf("%d calls, want 3", len(calls))
	}
	for i, c := range calls {
		want := ""
		if i > 0 {
			want = "ref-" + strconv.Itoa(i)
		}
		if c.session != calls[0].session || c.since != "start" || c.cursor != want {
			t.Fatalf("call %d: %+v, want the cursor %q in the first call's session", i, c, want)
		}
	}
	if !w.feed.isSealed(calls[0].session) {
		t.Fatal("the read's session was left unsealed")
	}
	if value, _ := w.cursor(t); value != "" {
		t.Fatal("the cursor moved before a run completed:", value)
	}
	r := w.run(t, o)
	if r.State != "completed" || r.Trigger == nil || len(r.Trigger.Paging) != 1 || r.Trigger.Paging[0].Pages != 3 || len(r.Trigger.Paging[0].Receipts) != 3 {
		t.Fatalf("the run: %s %s %+v", r.State, r.Problem, r.Trigger)
	}
	if value, by := w.cursor(t); value != "after-start" || by != r.ID {
		t.Fatalf("the cursor is %q by %s, want after-start by %s", value, by, r.ID)
	}
	// The run of format 4.1.0, its paged source's pages and outcome, is as
	// openapi.json says.
	runAsOpenAPISays(t, w.s.Handler("test"), r.ID)
	next := onePagedRead(t, w.prepare(t, "second"), 3, "no-next")
	if *next.Cursor != (CursorAdvance{Read: "after-start", From: "after-start", To: "after-after-start"}) {
		t.Fatalf("the next read's cursor: %+v", next.Cursor)
	}
	if calls = w.feed.taken(); len(calls) != 3 || calls[0].since != "after-start" {
		t.Fatalf("the next read was not asked from the cursor: %+v", calls)
	}
}

// Section 4.4: a page the gateway throttles was not served. Under the job's
// retry policy, the pages before it are held in their session, left open,
// and the next attempt asks the throttled page in it and no page before it;
// without a policy the occurrence fails and the session is sealed.
func TestAThrottledPageIsAskedAgainInItsSessionAndNoPageBeforeIt(t *testing.T) {
	throttle := func() func(pagedCall) int {
		once := false
		return func(c pagedCall) int {
			if c.cursor == "ref-1" && !once {
				once = true
				return 429
			}
			return 200
		}
	}
	w := newPagedWorld(t, &RetryPolicy{MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1}, changeCursor, newPagedFeed(t, 3, throttle()))
	o := w.prepare(t, "first")
	if o.State != "accepted" || o.Input != nil || o.HeldPages == nil || len(o.HeldPages.Pages) != 1 || len(o.Attempts) != 1 || o.Attempts[0].Outcome != "transient" {
		t.Fatalf("the throttled attempt: %s %s %+v %+v", o.State, o.Reason, o.HeldPages, o.Attempts)
	}
	session := o.HeldPages.Session
	if w.feed.isSealed(session) {
		t.Fatal("the session of the held pages was sealed")
	}
	*w.clock = w.clock.Add(2 * time.Second)
	o = w.step(t, o.ID)
	read := onePagedRead(t, o, 3, "no-next")
	if read.Receipts[0].SessionID != session || o.HeldPages != nil {
		t.Fatalf("the pages were not read in the held session: %+v %+v", read, o.HeldPages)
	}
	var asked []string
	for _, c := range w.feed.taken() {
		if c.session != session {
			t.Fatalf("a call outside the held session: %+v", c)
		}
		asked = append(asked, c.cursor+":"+strconv.Itoa(c.status))
	}
	if want := []string{":200", "ref-1:429", "ref-1:200", "ref-2:200"}; !slices.Equal(asked, want) {
		t.Fatalf("the pages asked: %v, want %v", asked, want)
	}
	if !w.feed.isSealed(session) {
		t.Fatal("the session was left unsealed after its last page")
	}

	once := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 3, throttle()))
	if o := once.prepare(t, "first"); o.State != "failed" || o.HeldPages != nil {
		t.Fatalf("a throttle without a policy: %s %+v", o.State, o.HeldPages)
	}
	if calls := once.feed.taken(); len(calls) != 2 || !once.feed.isSealed(calls[0].session) {
		t.Fatalf("a throttle without a policy left its session open: %+v", calls)
	}
}

// Section 4.5: each page is written to the occurrence's record as it
// arrives, before the next is asked. An attempt a throttle ends after page k
// leaves pages 1 to k in the record, and the next attempt asks page k+1
// first; a restart that finds the read in progress fails the occurrence,
// keeps the pages written in its record and asks nothing again.
func TestEachPageIsWrittenToTheOccurrenceAsItArrives(t *testing.T) {
	var w *pagedWorld
	var id string
	inRecord := func() int {
		o, e := w.s.store.occurrence(id)
		if e != nil || o.HeldPages == nil {
			return 0
		}
		return len(o.HeldPages.Pages)
	}
	var asked []string
	throttled := false
	w = newPagedWorld(t, &RetryPolicy{MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1}, changeCursor, newPagedFeed(t, 4, func(c pagedCall) int {
		status := 200
		if c.cursor == "ref-2" && !throttled {
			throttled, status = true, 503
		}
		asked = append(asked, fmt.Sprintf("%s:%d:%d", c.cursor, status, inRecord()))
		return status
	}))
	o := newOccurrence(w.tr, w.job, time.Now())
	o.PendingInput, id = w.input, o.ID
	must(t, w.s.store.update(func(tx runTx) error { _, err := w.s.admitOccurrence(tx, w.tr, o, "first", ""); return err }))
	o = w.step(t, id)
	if o.State != "accepted" || o.HeldPages == nil || len(o.HeldPages.Pages) != 2 || o.Attempts[0].Outcome != "transient" {
		t.Fatalf("the attempt the throttle ended: %s %s %+v", o.State, o.Reason, o.HeldPages)
	}
	*w.clock = w.clock.Add(2 * time.Second)
	read := onePagedRead(t, w.step(t, id), 4, "no-next")
	// Each call is cursor:status:pages in the record when it was asked.
	if want := []string{":200:0", "ref-1:200:1", "ref-2:503:2", "ref-2:200:2", "ref-3:200:3"}; !slices.Equal(asked, want) {
		t.Fatalf("the pages asked: %v, want %v", asked, want)
	}
	if read.Receipts[3].CallIndex != 3 || read.Receipts[3].SessionID != read.Receipts[0].SessionID {
		t.Fatalf("the read's receipts: %+v", read.Receipts)
	}

	// A stop while page 3 is asked leaves the store as it was then: the
	// record holds the two pages written, and the restart fails the
	// occurrence, keeps them and asks nothing again.
	var r *pagedWorld
	var state, record string
	r = newPagedWorld(t, &RetryPolicy{MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1}, changeCursor, newPagedFeed(t, 4, func(c pagedCall) int {
		if c.cursor == "ref-2" {
			must(t, sqliteDB(r.s).QueryRow("SELECT state,record FROM occurrences").Scan(&state, &record))
		}
		return 200
	}))
	o = r.prepare(t, "first")
	r.feed.taken()
	_, e := sqliteDB(r.s).Exec("UPDATE occurrences SET state=?,record=? WHERE id=?", state, record, o.ID)
	must(t, e)
	must(t, r.s.restart())
	o, e = r.s.occurrence(o.ID)
	must(t, e)
	if state != "preparing" || o.State != "failed" || o.ErrorClass != classInterrupted || o.HeldPages == nil || len(o.HeldPages.Pages) != 2 || o.Input != nil {
		t.Fatalf("the occurrence a restart found reading (%s): %s %s %+v", state, o.State, o.Reason, o.HeldPages)
	}
	r.step(t, o.ID)
	if calls := r.feed.taken(); len(calls) != 0 {
		t.Fatalf("a page asked again after the restart: %+v", calls)
	}
	if value, _ := r.cursor(t); value != "" {
		t.Fatal("an interrupted read moved the cursor:", value)
	}
}

// positionedWindow is the feed's dialect read two pages at a time, its
// request carrying a case parameter, position, at the member its next
// reference fills, and a window cursor that keeps a position there.
func positionedWindow(p InputProfile) (string, *JobPaging) {
	dialect := strings.Replace(strings.Replace(pagedFeedDialect(p), `"maxPages":8`, `"maxPages":2`, 1),
		`"until":{"$param":"until"}}`, `"until":{"$param":"until"},"cursor":{"$param":"position"}}`, 1)
	dialect = strings.Replace(dialect, `"label":{"pointer":"/label","type":"string"}`, `"label":{"pointer":"/label","type":"string"},"position":{"pointer":"/position","type":"string"}`, 1)
	empty := ""
	return dialect, &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "window", Parameter: "from", End: "until", First: "2026-01-01T00:00:00Z", Position: "position", PositionFirst: &empty}}}
}

// Section 7: a window wider than maxPages is read over several runs. A read
// the bound ends leaves the window unfinished at the next reference its
// last page named, its end kept; the next run's case is filled with that
// position, so its first request is the page left unread, and the window
// finishes, and its cursor moves to its end, in the run that reads its last
// page.
func TestAWindowWiderThanTheBoundFinishesOverSeveralRuns(t *testing.T) {
	feed := newPagedFeed(t, 6, nil)
	dialect, rule := positionedWindow(feed.p)
	w := newPagedWorldOf(t, dialect, `{"since":"seed","from":"2026-01-01T00:00:00Z","until":"2026-01-01T00:00:00Z","label":"feed","position":"seed"}`, nil, rule, feed)
	end := w.clock.UTC().Format(windowForm)
	for n, want := range []struct{ position, next, end string }{{"", "ref-2", "bound"}, {"ref-2", "ref-4", "bound"}, {"ref-4", "", "no-next"}} {
		o := w.prepare(t, "run-"+strconv.Itoa(n))
		read := onePagedRead(t, o, 2, want.end)
		calls := w.feed.taken()
		if len(calls) != 2 || calls[0].cursor != want.position || calls[0].from != "2026-01-01T00:00:00Z" || calls[0].until != end {
			t.Fatalf("run %d's first request: %+v, want the position %q in the window to %s", n, calls, want.position, end)
		}
		var asked struct{ Position string }
		must(t, json.Unmarshal(o.Input.Source.Case, &asked))
		if asked.Position != want.position {
			t.Fatalf("run %d's case holds the position %q, want %q", n, asked.Position, want.position)
		}
		if c := read.Cursor; c == nil || c.Held != "" || (want.next == "") != (c.Unfinished == nil) || want.next != "" && *c.Unfinished != (UnfinishedWindow{End: end, Position: want.next}) || (n > 0) != (c.Continued != nil) {
			t.Fatalf("run %d's cursor: %+v", n, read.Cursor)
		}
		r := w.run(t, o)
		if r.State != "completed" {
			t.Fatalf("run %d: %s %s", n, r.State, r.Problem)
		}
		held, e := w.s.store.pagingCursors(w.job.ID)
		must(t, e)
		row := held["changes"]
		if row.RunID != r.ID || want.next != "" && (row.Value != "2026-01-01T00:00:00Z" || row.Unfinished == nil || row.Unfinished.Position != want.next) || want.next == "" && (row.Value != end || row.Unfinished != nil) {
			t.Fatalf("the cursor after run %d: %+v", n, row)
		}
		if n == 1 {
			// The job's cursor says its window is unfinished, and where.
			if got := serve(t, w.s, "GET", "/v1/jobs/"+w.job.ID+"/cursors", "", nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"runId":"`+r.ID+`","updatedAt":"`+row.UpdatedAt+`","windowUnfinished":true,"unfinished":{"end":"`+end+`","position":"ref-4"}`) {
				t.Fatalf("the job's cursors: %d %s", got.Code, got.Body)
			}
			// The records are as openapi.json says, the continued and the
			// unfinished window in them.
			doc := readOpenAPI(t)
			submitted, e := w.s.occurrence(o.ID)
			must(t, e)
			if problems := doc.check("occurrence", doc.schema("Occurrence"), decodeNumbers(t, encode(submitted))); len(problems) > 0 || len(submitted.Paging) != 1 {
				t.Fatal("the occurrence is not as openapi.json says:", problems)
			}
			if problems := doc.check("trigger", doc.schema("TriggerOrigin"), decodeNumbers(t, encode(r.Trigger))); len(problems) > 0 {
				t.Fatal("the run's origin is not as openapi.json says:", problems)
			}
			// A late run that continued an older position, whose value is
			// the same start, never moves the row back.
			must(t, w.s.store.update(func(tx runTx) error {
				wrote, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "2026-01-01T00:00:00Z", RunID: "run_late", UpdatedAt: now(), Unfinished: &UnfinishedWindow{End: end, Position: "ref-4"}}, "2026-01-01T00:00:00Z", &UnfinishedWindow{End: end, Position: "ref-2"})
				if wrote {
					t.Error("a late run moved the cursor back")
				}
				return err
			}))
		}
		*w.clock = w.clock.Add(time.Minute)
	}
	// The next window starts at the last one's end, from positionFirst.
	o := w.prepare(t, "next-window")
	onePagedRead(t, o, 2, "bound")
	if calls := w.feed.taken(); calls[0].from != end || calls[0].cursor != "" || calls[0].until != w.clock.UTC().Format(windowForm) {
		t.Fatalf("the next window: %+v", calls)
	}

}

// Section 7: a 410 to the first page of a window continued from a kept
// position says the position expired: the same window is read again from
// its first page, to its kept end, once, and the read says fullReRead.
func TestAnExpiredPositionReadsItsWindowAgain(t *testing.T) {
	feed := newPagedFeed(t, 6, func(c pagedCall) int {
		if c.cursor == "ref-3" {
			return 410
		}
		return 200
	})
	dialect, rule := positionedWindow(feed.p)
	w := newPagedWorldOf(t, dialect, `{"since":"seed","from":"2026-01-01T00:00:00Z","until":"2026-01-01T00:00:00Z","label":"feed","position":"seed"}`, nil, rule, feed)
	kept := &UnfinishedWindow{End: "2026-01-02T00:00:00Z", Position: "ref-3"}
	must(t, w.s.store.update(func(tx runTx) error {
		_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "2026-01-01T00:00:00Z", RunID: "run_earlier", UpdatedAt: now(), Unfinished: kept}, "", nil)
		return err
	}))
	read := onePagedRead(t, w.prepare(t, "first"), 2, "bound")
	if c := read.Cursor; !read.FullReRead || c == nil || c.Continued == nil || *c.Continued != *kept || c.Unfinished == nil || *c.Unfinished != (UnfinishedWindow{End: kept.End, Position: "ref-2"}) {
		t.Fatalf("the window read again: %+v %+v", read, read.Cursor)
	}
	var asked []string
	for _, c := range w.feed.taken() {
		asked = append(asked, c.cursor+":"+c.until+":"+strconv.Itoa(c.status))
	}
	if want := []string{"ref-3:2026-01-02T00:00:00Z:410", ":2026-01-02T00:00:00Z:200", "ref-1:2026-01-02T00:00:00Z:200"}; !slices.Equal(asked, want) {
		t.Fatalf("the pages asked: %v, want %v", asked, want)
	}
}

// GET /v1/jobs/{job}/cursors serves each paged source's cursor, the run
// that last moved it and when, and whether a window is unfinished, under
// the job's scope exactly as the job's read is: a request of another scope,
// or of none, is answered the job's not-found, byte for byte.
func TestAJobsCursorsAreReadUnderItsScope(t *testing.T) {
	feed := newPagedFeed(t, 1, nil)
	w := newPagedWorldOf(t, pagedFeedDialect(feed.p), `{}`, nil, changeCursor, feed, "scope-a")
	scoped := w.job
	// A job no run has moved names its sources and no value.
	if got := serve(t, w.s, "GET", withScope("/v1/jobs/"+scoped.ID+"/cursors", "scope-a"), "", nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"cursors":[{"source":"changes","kind":"change","windowUnfinished":false}]`) {
		t.Fatalf("an unmoved job's cursors: %d %s", got.Code, got.Body)
	}
	must(t, w.s.store.update(func(tx runTx) error {
		_, err := tx.advancePagingCursor(PagingCursor{JobID: scoped.ID, Source: "changes", Value: "after-start", RunID: "run_moved", UpdatedAt: "2026-11-16T00:00:00Z", Scope: "scope-a"}, "", nil)
		return err
	}))
	got := serve(t, w.s, "GET", withScope("/v1/jobs/"+scoped.ID+"/cursors", "scope-a"), "", nil)
	var read JobCursors
	must(t, json.Unmarshal(got.Body.Bytes(), &read))
	if got.Code != 200 || read.JobID != scoped.ID || len(read.Cursors) != 1 || read.Cursors[0] != (JobCursor{Source: "changes", Kind: "change", Value: "after-start", RunID: "run_moved", UpdatedAt: "2026-11-16T00:00:00Z"}) {
		t.Fatalf("the job's cursors: %d %s", got.Code, got.Body)
	}
	doc := readOpenAPI(t)
	if problems := doc.check("cursors", doc.schema("JobCursors"), decodeNumbers(t, got.Body.Bytes())); len(problems) > 0 {
		t.Fatal("the cursors are not as openapi.json says:", problems)
	}
	for _, scope := range []string{"", "scope-b"} {
		job := serve(t, w.s, "GET", withScope("/v1/jobs/"+scoped.ID, scope), "", nil)
		cursors := serve(t, w.s, "GET", withScope("/v1/jobs/"+scoped.ID+"/cursors", scope), "", nil)
		if job.Code != 404 || cursors.Code != job.Code || cursors.Body.String() != job.Body.String() {
			t.Fatalf("under %q: the cursors %d %s, the job %d %s", scope, cursors.Code, cursors.Body, job.Code, job.Body)
		}
	}
}

// Section 4.6: a source that answers 410 source_reference_expired to a read
// from a cursor's value is read again in full from the cursor's first value,
// and the occurrence's acceptance says so, in an entry of version 6; the
// run that completes moves the cursor from the value it read. A 410 to a
// read from the first value fails the occurrence and leaves the cursor.
func TestAnExpiredReferenceIsReadAgainFromTheCursorsFirstValue(t *testing.T) {
	stale := func(w *pagedWorld) {
		must(t, w.s.store.update(func(tx runTx) error {
			_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "stale", RunID: "run_earlier", UpdatedAt: now()}, "", nil)
			return err
		}))
	}
	w := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 2, func(c pagedCall) int {
		if c.since == "stale" {
			return 410
		}
		return 200
	}))
	stale(w)
	o := w.prepare(t, "first")
	read := onePagedRead(t, o, 2, "no-next")
	if !read.FullReRead || *read.Cursor != (CursorAdvance{Read: "stale", From: "start", To: "after-start"}) {
		t.Fatalf("the re-read: %+v %+v", read, read.Cursor)
	}
	if calls := w.feed.taken(); len(calls) != 3 || calls[0].since != "stale" || calls[0].status != 410 || calls[1].since != "start" || calls[1].session == calls[0].session {
		t.Fatalf("the calls: %+v", calls)
	}
	var held struct {
		Since string `json:"since"`
	}
	must(t, json.Unmarshal(o.Input.Source.Case, &held))
	if held.Since != "start" {
		t.Fatal("the retained case does not say the read started from the first value:", held.Since)
	}
	found := false
	for _, e := range occurrenceEntries(t, w.s, o.ID) {
		if len(e.FullReRead) > 0 {
			found = true
			if e.EntryVersion != pagingEntryVersion || !slices.Equal(e.FullReRead, []string{"changes"}) || e.Kind != "occurrence.ready" {
				t.Fatalf("the re-read's entry: %+v", e)
			}
		} else if e.EntryVersion == pagingEntryVersion {
			t.Fatalf("an entry of version %s without a re-read: %+v", pagingEntryVersion, e)
		}
	}
	if !found {
		t.Fatal("no entry says the source was read again")
	}
	if r := w.run(t, o); r.State != "completed" {
		t.Fatal("the run:", r.State, r.Problem)
	}
	if value, _ := w.cursor(t); value != "after-start" {
		t.Fatal("the cursor:", value)
	}

	expired := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 2, func(pagedCall) int { return 410 }))
	stale(expired)
	if o := expired.prepare(t, "first"); o.State != "failed" || len(o.Paging) != 0 {
		t.Fatalf("an expired first value: %s %+v", o.State, o.Paging)
	}
	if calls := expired.feed.taken(); len(calls) != 2 || calls[1].since != "start" {
		t.Fatalf("the first value was not asked once: %+v", calls)
	}
	if value, _ := expired.cursor(t); value != "stale" {
		t.Fatal("a failed re-read moved the cursor:", value)
	}
}

// Section 7: a 410 to a later page's request expired the source's own next
// reference, not the cursor: the read starts again from the same cursor
// value, once, in a new session, and is no full re-read. A second fails the
// occurrence and leaves the cursor.
func TestAnExpiredNextReferenceIsReadAgainFromTheCursor(t *testing.T) {
	stale := func(w *pagedWorld) {
		must(t, w.s.store.update(func(tx runTx) error {
			_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "stale", RunID: "run_earlier", UpdatedAt: now()}, "", nil)
			return err
		}))
	}
	once := false
	w := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 3, func(c pagedCall) int {
		if c.cursor == "ref-1" && !once {
			once = true
			return 410
		}
		return 200
	}))
	stale(w)
	o := w.prepare(t, "first")
	read := onePagedRead(t, o, 3, "no-next")
	if read.FullReRead || *read.Cursor != (CursorAdvance{Read: "stale", From: "stale", To: "after-stale"}) {
		t.Fatalf("the read again: %+v %+v", read, read.Cursor)
	}
	calls := w.feed.taken()
	var asked []string
	for _, c := range calls {
		if c.since != "stale" {
			t.Fatalf("a call not from the cursor: %+v", c)
		}
		asked = append(asked, c.cursor+":"+strconv.Itoa(c.status))
	}
	if want := []string{":200", "ref-1:410", ":200", "ref-1:200", "ref-2:200"}; !slices.Equal(asked, want) || calls[2].session == calls[0].session || !w.feed.isSealed(calls[0].session) {
		t.Fatalf("the pages asked: %v, want %v in a new session after the first, sealed", asked, want)
	}

	always := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 3, func(c pagedCall) int {
		if c.cursor == "ref-1" {
			return 410
		}
		return 200
	}))
	stale(always)
	if o := always.prepare(t, "first"); o.State != "failed" {
		t.Fatalf("a second expired next reference: %s %+v", o.State, o.Paging)
	}
	if calls := always.feed.taken(); len(calls) != 4 {
		t.Fatalf("the read was started again more than once: %+v", calls)
	}
	if value, _ := always.cursor(t); value != "stale" {
		t.Fatal("a failed read moved the cursor:", value)
	}
}

// Section 4.4: held pages never outlive their occurrence's wait. A throttled
// first page holds nothing, its session sealed; an occurrence that expires
// while it holds pages drops them and seals their session.
func TestHeldPagesAreSealedWhenTheirOccurrenceEnds(t *testing.T) {
	policy := &RetryPolicy{MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1}
	first := newPagedWorld(t, policy, changeCursor, newPagedFeed(t, 3, func(c pagedCall) int {
		if c.cursor == "" {
			return 429
		}
		return 200
	}))
	o := first.prepare(t, "first")
	if o.State != "accepted" || o.HeldPages != nil || len(o.Attempts) != 1 || o.Attempts[0].Outcome != "transient" {
		t.Fatalf("a throttled first page: %s %+v %+v", o.State, o.HeldPages, o.Attempts)
	}
	if calls := first.feed.taken(); len(calls) != 1 || !first.feed.isSealed(calls[0].session) {
		t.Fatalf("a throttled first page's session: %+v", calls)
	}

	once := false
	w := newPagedWorld(t, policy, changeCursor, newPagedFeed(t, 3, func(c pagedCall) int {
		if c.cursor == "ref-1" && !once {
			once = true
			return 429
		}
		return 200
	}))
	o = w.prepare(t, "first")
	if o.HeldPages == nil {
		t.Fatalf("no pages held: %s %+v", o.State, o.Attempts)
	}
	session := o.HeldPages.Session
	*w.clock = w.clock.Add(72 * time.Hour)
	if o = w.step(t, o.ID); o.State != "expired" || o.HeldPages != nil {
		t.Fatalf("an occurrence that expired holding pages: %s %+v", o.State, o.HeldPages)
	}
	if !w.feed.isSealed(session) {
		t.Fatal("the held pages' session was left open")
	}
}

// Section 4.2, a window: the occurrence asks from the cursor to the instant
// it is prepared, and the run that completes moves the cursor to that
// instant. A read the bound ended, which left pages unread, moves no cursor.
func TestAWindowCursorReadsToTheInstantItIsPrepared(t *testing.T) {
	window := &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "window", Parameter: "from", End: "until", First: "2026-11-01T00:00:00Z"}}}
	w := newPagedWorld(t, nil, window, newPagedFeed(t, 2, nil))
	end := w.clock.UTC().Format("2006-01-02T15:04:05Z")
	o := w.prepare(t, "first")
	read := onePagedRead(t, o, 2, "no-next")
	if *read.Cursor != (CursorAdvance{From: "2026-11-01T00:00:00Z", To: end}) {
		t.Fatalf("the window: %+v", read.Cursor)
	}
	for _, c := range w.feed.taken() {
		if c.from != "2026-11-01T00:00:00Z" || c.until != end {
			t.Fatalf("a call outside the window: %+v", c)
		}
	}
	if r := w.run(t, o); r.State != "completed" {
		t.Fatal("the run:", r.State, r.Problem)
	}
	if value, _ := w.cursor(t); value != end {
		t.Fatalf("the cursor is %q, want %s", value, end)
	}

	bounded := newPagedWorld(t, nil, window, newPagedFeed(t, 10, nil))
	o = bounded.prepare(t, "first")
	if read := onePagedRead(t, o, 8, "bound"); read.Cursor == nil || read.Cursor.To != "" {
		t.Fatalf("a bound read names a next value: %+v", read.Cursor)
	}
	if r := bounded.run(t, o); r.State != "completed" {
		t.Fatal("the run:", r.State, r.Problem)
	}
	if value, _ := bounded.cursor(t); value != "" {
		t.Fatal("a bound read moved the cursor:", value)
	}
}

// Section 7, a window: a window is never asked inverted and never moves its
// cursor back. A first value in the future, or a clock behind the cursor (a
// Runner whose clock is behind the one that moved it), fails the occurrence
// before any page is asked and leaves the cursor; a cursor at the instant
// itself asks an empty window, whose run completes and moves nothing.
func TestAWindowIsNeverAskedInvertedOrMovedBack(t *testing.T) {
	window := func(first string) *JobPaging {
		return &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "window", Parameter: "from", End: "until", First: first}}}
	}
	future := newPagedWorld(t, nil, window("2099-01-01T00:00:00Z"), newPagedFeed(t, 2, nil))
	if o := future.prepare(t, "first"); o.State != "failed" || !strings.Contains(o.Reason, "2099-01-01T00:00:00Z") || len(o.Paging) != 0 {
		t.Fatalf("a first value in the future: %s %q %+v", o.State, o.Reason, o.Paging)
	}
	if calls := future.feed.taken(); len(calls) != 0 {
		t.Fatalf("an inverted window was asked: %+v", calls)
	}
	if value, _ := future.cursor(t); value != "" {
		t.Fatal("an inverted window moved the cursor:", value)
	}

	behind := newPagedWorld(t, nil, window("2026-01-01T00:00:00Z"), newPagedFeed(t, 2, nil))
	ahead := behind.clock.Add(time.Hour).UTC().Format("2006-01-02T15:04:05Z")
	held := func(w *pagedWorld, value string) {
		must(t, w.s.store.update(func(tx runTx) error {
			_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: value, RunID: "run_elsewhere", UpdatedAt: now()}, "", nil)
			return err
		}))
	}
	held(behind, ahead)
	if o := behind.prepare(t, "first"); o.State != "failed" || len(o.Paging) != 0 {
		t.Fatalf("a clock behind the cursor: %s %q %+v", o.State, o.Reason, o.Paging)
	}
	if calls := behind.feed.taken(); len(calls) != 0 {
		t.Fatalf("an inverted window was asked: %+v", calls)
	}
	if value, by := behind.cursor(t); value != ahead || by != "run_elsewhere" {
		t.Fatalf("the cursor is %q by %s, want %s left", value, by, ahead)
	}

	empty := newPagedWorld(t, nil, window("2026-01-01T00:00:00Z"), newPagedFeed(t, 1, nil))
	at := empty.clock.UTC().Format("2006-01-02T15:04:05Z")
	held(empty, at)
	o := empty.prepare(t, "first")
	if read := onePagedRead(t, o, 1, "no-next"); *read.Cursor != (CursorAdvance{Read: at, From: at}) {
		t.Fatalf("an empty window names a next value: %+v", read.Cursor)
	}
	if r := empty.run(t, o); r.State != "completed" {
		t.Fatal("the run:", r.State, r.Problem)
	}
	if value, by := empty.cursor(t); value != at || by != "run_elsewhere" {
		t.Fatalf("an empty window's run wrote the cursor: %q by %s", value, by)
	}
}

// Section 4.4, a window: an attempt that resumes held pages asks them with
// the window the first attempt asked, whatever the clock says then, so the
// throttled page is asked in the held session and no page before it.
func TestAThrottledWindowResumesTheSameWindow(t *testing.T) {
	once := false
	window := &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "window", Parameter: "from", End: "until", First: "2026-11-01T00:00:00Z"}}}
	w := newPagedWorld(t, &RetryPolicy{MaxAttempts: 3, BackoffSeconds: 1, MaxBackoffSeconds: 1}, window, newPagedFeed(t, 3, func(c pagedCall) int {
		if c.cursor == "ref-1" && !once {
			once = true
			return 429
		}
		return 200
	}))
	end := w.clock.UTC().Format("2006-01-02T15:04:05Z")
	o := w.prepare(t, "first")
	if o.State != "accepted" || o.HeldPages == nil || len(o.HeldPages.Pages) != 1 {
		t.Fatalf("the throttled attempt: %s %s %+v", o.State, o.Reason, o.HeldPages)
	}
	session := o.HeldPages.Session
	*w.clock = w.clock.Add(2 * time.Second)
	o = w.step(t, o.ID)
	read := onePagedRead(t, o, 3, "no-next")
	if read.Receipts[0].SessionID != session || *read.Cursor != (CursorAdvance{From: "2026-11-01T00:00:00Z", To: end}) {
		t.Fatalf("the resumed window: %+v %+v", read.Receipts, read.Cursor)
	}
	var asked []string
	for _, c := range w.feed.taken() {
		if c.session != session || c.until != end {
			t.Fatalf("a call outside the held session or window: %+v, want until %s", c, end)
		}
		asked = append(asked, c.cursor+":"+strconv.Itoa(c.status))
	}
	if want := []string{":200", "ref-1:429", "ref-1:200", "ref-2:200"}; !slices.Equal(asked, want) {
		t.Fatalf("the pages asked: %v, want %v", asked, want)
	}
}

// Section 7: a cursor never stops moving without a signal. A change read
// whose last page names no reference where the job's cursor reads it fails
// the occurrence, seals its session and leaves the cursor; a read the bound
// ended says in its paged read, the run's and the occurrence.ready entry
// (version 6) that the cursor is held there.
func TestACursorThatCannotMoveSaysSo(t *testing.T) {
	misnamed := &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "change", Parameter: "since", Reference: "/latset", First: "start"}}}
	w := newPagedWorld(t, nil, misnamed, newPagedFeed(t, 2, nil))
	if o := w.prepare(t, "first"); o.State != "failed" || o.ErrorClass != classPreparation || !strings.Contains(o.Reason, "/latset") || len(o.Paging) != 0 {
		t.Fatalf("a last page without the cursor's reference: %s %s %q %+v", o.State, o.ErrorClass, o.Reason, o.Paging)
	}
	if calls := w.feed.taken(); len(calls) != 2 || !w.feed.isSealed(calls[0].session) {
		t.Fatalf("the read's session: %+v", calls)
	}
	if value, _ := w.cursor(t); value != "" {
		t.Fatal("a read without a reference moved the cursor:", value)
	}

	bounded := newPagedWorld(t, nil, changeCursor, newPagedFeed(t, 10, nil))
	o := bounded.prepare(t, "first")
	if read := onePagedRead(t, o, 8, "bound"); *read.Cursor != (CursorAdvance{From: "start", Held: "bound"}) {
		t.Fatalf("a bound read's cursor: %+v", read.Cursor)
	}
	found := false
	for _, e := range occurrenceEntries(t, bounded.s, o.ID) {
		if len(e.CursorHeld) > 0 {
			found = true
			if e.EntryVersion != pagingEntryVersion || !slices.Equal(e.CursorHeld, []string{"changes"}) || e.Kind != "occurrence.ready" {
				t.Fatalf("the held cursor's entry: %+v", e)
			}
		}
	}
	if !found {
		t.Fatal("no entry says the cursor is held at the bound")
	}
	r := bounded.run(t, o)
	if r.State != "completed" || r.Trigger == nil || len(r.Trigger.Paging) != 1 || r.Trigger.Paging[0].Cursor == nil || r.Trigger.Paging[0].Cursor.Held != "bound" {
		t.Fatalf("the run does not say its cursor is held: %s %+v", r.State, r.Trigger)
	}
	if value, _ := bounded.cursor(t); value != "" {
		t.Fatal("a bound read moved the cursor:", value)
	}
	// The records are as openapi.json says: the submitted occurrence with
	// its paged read, and the run's origin with its own.
	doc := readOpenAPI(t)
	submitted, e := bounded.s.occurrence(o.ID)
	must(t, e)
	if problems := doc.check("occurrence", doc.schema("Occurrence"), decodeNumbers(t, encode(submitted))); len(problems) > 0 || len(submitted.Paging) != 1 {
		t.Fatal("the occurrence is not as openapi.json says:", problems)
	}
	if problems := doc.check("trigger", doc.schema("TriggerOrigin"), decodeNumbers(t, encode(r.Trigger))); len(problems) > 0 {
		t.Fatal("the run's origin is not as openapi.json says:", problems)
	}
}

// Section 4.1: a job's paging names paged sources of its release's dialect,
// each once, with a case parameter of the type its kind fills, in its form;
// each refusal is coded, and POST /v1/jobs reads the member in its own case
// and never null.
func TestAJobsPagingIsHeldToItsReleasesDialect(t *testing.T) {
	feed := newPagedFeed(t, 1, nil)
	w := newPagedWorld(t, nil, changeCursor, feed)
	rule := func(change func(*CursorRule)) *JobPaging {
		r := CursorRule{Source: "changes", Kind: "change", Parameter: "since", Reference: "/latest", First: "start"}
		change(&r)
		return &JobPaging{Sources: []CursorRule{r}}
	}
	window := func(r *CursorRule) {
		r.Kind, r.Reference, r.Parameter, r.End, r.First = "window", "", "from", "until", "2026-11-01T00:00:00Z"
	}
	empty := ""
	for code, cases := range map[string][]*JobPaging{
		"paging_source_unknown": {rule(func(r *CursorRule) { r.Source = "other" })},
		"paging_parameter_unknown": {
			rule(func(r *CursorRule) { r.Parameter = "missing" }),
			rule(func(r *CursorRule) { r.Parameter = "from" }),
			rule(func(r *CursorRule) {
				r.Kind, r.Reference, r.Parameter, r.End, r.First = "window", "", "since", "until", "2026-11-01T00:00:00Z"
			}),
			// A case parameter the paged source's request does not carry.
			rule(func(r *CursorRule) { r.Parameter = "label" }),
			// A window's position the request carries, but not at the
			// member its next reference fills, and one it does not carry.
			rule(func(r *CursorRule) { window(r); r.Position, r.PositionFirst = "since", &empty }),
			rule(func(r *CursorRule) { window(r); r.Position, r.PositionFirst = "label", &empty }),
		},
		"invalid_paging_rule": {
			{},
			{Sources: []CursorRule{changeCursor.Sources[0], changeCursor.Sources[0]}},
			rule(func(r *CursorRule) { r.Kind = "offset" }),
			rule(func(r *CursorRule) { r.First = "" }),
			rule(func(r *CursorRule) { r.Reference = "" }),
			rule(func(r *CursorRule) { r.End = "until" }),
			rule(func(r *CursorRule) {
				r.Kind, r.Reference, r.Parameter, r.End, r.First = "window", "", "from", "until", "yesterday"
			}),
			rule(func(r *CursorRule) {
				r.Kind, r.Reference, r.Parameter, r.End, r.First = "window", "", "from", "from", "2026-11-01T00:00:00Z"
			}),
			// A change cursor names no position; a window's position and
			// positionFirst come together, and the position is neither of
			// the window's own parameters.
			rule(func(r *CursorRule) { r.Position, r.PositionFirst = "since", &empty }),
			rule(func(r *CursorRule) { window(r); r.Position = "since" }),
			rule(func(r *CursorRule) { window(r); r.PositionFirst = &empty }),
			rule(func(r *CursorRule) { window(r); r.Position, r.PositionFirst = "until", &empty }),
		},
	} {
		for _, paging := range cases {
			_, err := w.s.createJobPaged(requester{}, "Refused", w.job.ReleaseID, "", nil, nil, paging)
			var refusal *apiError
			if !errors.As(err, &refusal) || refusal.Code != code {
				t.Errorf("%+v: %v, want %s", paging, err, code)
			}
		}
	}
	for _, body := range []string{`{"paging":null}`, `{"Paging":{"sources":[]}}`,
		// Inside paging, every member is held to its own case too.
		`{"paging":{"Sources":[{"source":"changes","kind":"change","parameter":"since","reference":"/latest","first":"start"}]}}`,
		`{"paging":{"sources":[{"source":"changes","SOURCE":"other","kind":"change","parameter":"since","reference":"/latest","first":"start"}]}}`,
		`{"paging":{"sources":[{"source":"changes","Kind":"change","parameter":"since","reference":"/latest","first":"start"}]}}`,
		`{"paging":{"sources":[{"source":"changes","kind":"change","parameter":"since","reference":"/latest","first":"start","end":null}]}}`,
	} {
		var req struct {
			Paging *JobPaging `json:"paging"`
		}
		json.Unmarshal([]byte(body), &req)
		if _, err := jobPaging([]byte(body), req.Paging); err != errPagingRule {
			t.Errorf("%s: %v", body, err)
		}
	}
	// An exact request is admitted as written.
	exact := `{"paging":{"sources":[{"source":"changes","kind":"change","parameter":"since","reference":"/latest","first":"start"}]}}`
	var req struct {
		Paging *JobPaging `json:"paging"`
	}
	must(t, json.Unmarshal([]byte(exact), &req))
	if got, err := jobPaging([]byte(exact), req.Paging); err != nil || got == nil || !slices.Equal(got.Sources, changeCursor.Sources) {
		t.Fatalf("an exact paging member: %+v %v", got, err)
	}
	// A release whose sources are acquired over durable connections never
	// pages: a job's paging on it is refused.
	held := w.s.cfg.GatewayConnections
	w.s.cfg.GatewayConnections = []GatewayConnection{{Profile: feed.p.ID, URL: feed.url, Durable: true}}
	_, err := w.s.createJobPaged(requester{}, "Refused", w.job.ReleaseID, "", nil, nil, changeCursor)
	w.s.cfg.GatewayConnections = held
	if refusal, ok := err.(*apiError); !ok || refusal.Code != "paging_durable_unsupported" {
		t.Fatal("a paging job on a durable mapping:", err)
	}
	// A release of an earlier format names no paged source.
	plain := journalRelease(t, w.s, completingRuntime(t, w.s.cfg.Dir))
	if _, err := w.s.createJobPaged(requester{}, "Refused", plain.ID, "", nil, nil, changeCursor); err == nil || err.(*apiError).Code != "paging_source_unknown" {
		t.Fatal("a release of no paged source:", err)
	}
	if held, err := w.s.job(w.job.ID); err != nil || held.Paging == nil || !slices.Equal(held.Paging.Sources, changeCursor.Sources) {
		t.Fatalf("the job's paging was not kept: %+v %v", held.Paging, err)
	}
}
