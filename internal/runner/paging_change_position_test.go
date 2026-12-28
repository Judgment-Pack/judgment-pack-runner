package runner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// positionedChange is the feed's dialect read two pages at a time, its
// source's next reference filled into the request's cursor, which the case's
// position carries, and a change cursor that names that position.
func positionedChange(p InputProfile) (string, *JobPaging) {
	dialect, _ := positionedWindow(p)
	empty := ""
	return dialect, &JobPaging{Sources: []CursorRule{{Source: "changes", Kind: "change", Parameter: "since", Reference: "/latest", First: "start", Position: "position", PositionFirst: &empty}}}
}

const positionedCase = `{"since":"seed","from":"2026-01-01T00:00:00Z","until":"2026-01-01T00:00:00Z","label":"feed","position":"seed"}`

// itemsOf are the records the pages of an occurrence's read hold, in order.
func itemsOf(t *testing.T, o Occurrence) []int {
	t.Helper()
	var out []int
	for _, page := range o.Input.Source.Sources["changes"].Pages {
		var p struct {
			Result struct{ Items []int }
		}
		must(t, json.Unmarshal(page, &p))
		out = append(out, p.Result.Items...)
	}
	return out
}

// cursorRow is the job's cursor of changes as the store holds it.
func (w *pagedWorld) cursorRow(t *testing.T) PagingCursor {
	t.Helper()
	held, e := w.s.store.pagingCursors(w.job.ID)
	must(t, e)
	return held["changes"]
}

// interrupt dispatches an occurrence's run at an orderly stop, before its
// attempt ran, so that the run is interrupted with the pages it read.
func (w *pagedWorld) interrupt(t *testing.T, o Occurrence) Run {
	t.Helper()
	must(t, w.s.dispatchOccurrence(o, time.Now()))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e := w.s.dispatchNext(ctx)
	must(t, e)
	o, e = w.s.occurrence(o.ID)
	must(t, e)
	r, e := w.s.run(o.RunID)
	must(t, e)
	if r.State != "interrupted" || r.Trigger == nil || len(r.Trigger.Paging) != 1 {
		t.Fatalf("the run is not interrupted with its read: %s %+v", r.State, r.Trigger)
	}
	return r
}

// docs/design/paging.md, section 7 (#303): a change feed longer than the
// bound is read over several runs, as a window is. A read the bound ends
// leaves the cursor unfinished at the next reference its last page named,
// its value the reference the read began from; the next run's case is filled
// with that position, so that its first request is the page left unread, and
// the read finishes, and the cursor moves to the last page's reference, in
// the run that reads its last page. Each run records its own pages' records,
// and the three runs, the feed's.
func TestAChangeFeedWiderThanTheBoundFinishesOverSeveralRuns(t *testing.T) {
	feed := newPagedFeed(t, 6, nil)
	dialect, rule := positionedChange(feed.p)
	w := newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
	var records []int
	for n, want := range []struct{ position, next, end string }{{"", "ref-2", "bound"}, {"ref-2", "ref-4", "bound"}, {"ref-4", "", "no-next"}} {
		o := w.prepare(t, "run-"+strconv.Itoa(n))
		read := onePagedRead(t, o, 2, want.end)
		calls := w.feed.taken()
		if len(calls) != 2 || calls[0].cursor != want.position || calls[0].since != "start" || calls[1].since != "start" {
			t.Fatalf("run %d's first request: %+v, want the position %q beside the change reference start", n, calls, want.position)
		}
		var asked struct{ Since, Position string }
		must(t, json.Unmarshal(o.Input.Source.Case, &asked))
		if asked.Position != want.position || asked.Since != "start" {
			t.Fatalf("run %d's case holds %+v, want the position %q and the change reference start", n, asked, want.position)
		}
		c := read.Cursor
		if c == nil || c.Held != "" || c.From != "start" || (n > 0) != (c.Continued != nil) || n > 0 && *c.Continued != (UnfinishedWindow{Position: want.position}) {
			t.Fatalf("run %d's cursor: %+v", n, read.Cursor)
		}
		if want.next != "" && (c.To != "" || c.Unfinished == nil || *c.Unfinished != (UnfinishedWindow{Position: want.next})) || want.next == "" && (c.To != "after-start" || c.Unfinished != nil) {
			t.Fatalf("run %d's advance: %+v", n, read.Cursor)
		}
		if got := itemsOf(t, o); !slices.Equal(got, []int{4 * n, 4*n + 1, 4*n + 2, 4*n + 3}) {
			t.Fatalf("run %d holds the records %v", n, got)
		}
		records = append(records, itemsOf(t, o)...)
		r := w.run(t, o)
		if r.State != "completed" {
			t.Fatalf("run %d: %s %s", n, r.State, r.Problem)
		}
		row := w.cursorRow(t)
		if row.RunID != r.ID || want.next != "" && (row.Value != "start" || row.Unfinished == nil || *row.Unfinished != (UnfinishedWindow{Position: want.next})) || want.next == "" && (row.Value != "after-start" || row.Unfinished != nil) {
			t.Fatalf("the cursor after run %d: %+v", n, row)
		}
		if n == 1 {
			// The job's cursor says its read is unfinished, and where.
			if got := serve(t, w.s, "GET", "/v1/jobs/"+w.job.ID+"/cursors", "", nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"kind":"change","value":"start","runId":"`+r.ID+`","updatedAt":"`+row.UpdatedAt+`","windowUnfinished":true,"unfinished":{"position":"ref-4"}`) {
				t.Fatalf("the job's cursors: %d %s", got.Code, got.Body)
			}
			// The records are as openapi.json says, the continued and the
			// unfinished read in them.
			doc := readOpenAPI(t)
			submitted, e := w.s.occurrence(o.ID)
			must(t, e)
			if problems := doc.check("occurrence", doc.schema("Occurrence"), decodeNumbers(t, encode(submitted))); len(problems) > 0 || len(submitted.Paging) != 1 {
				t.Fatal("the occurrence is not as openapi.json says:", problems)
			}
			if problems := doc.check("trigger", doc.schema("TriggerOrigin"), decodeNumbers(t, encode(r.Trigger))); len(problems) > 0 {
				t.Fatal("the run's origin is not as openapi.json says:", problems)
			}
			// A late run that continued an older position of the same read,
			// whose value is the same, never moves the row back.
			must(t, w.s.store.update(func(tx runTx) error {
				wrote, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "start", RunID: "run_late", UpdatedAt: now(), Unfinished: &UnfinishedWindow{Position: "ref-4"}}, "start", &UnfinishedWindow{Position: "ref-2"})
				if wrote {
					t.Error("a late run moved the cursor back")
				}
				return err
			}))
		}
	}
	// The feed was read once, whole: every record in one run and no more.
	if want := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}; !slices.Equal(records, want) {
		t.Fatalf("the three runs recorded %v, want %v", records, want)
	}
	// The next read begins from the feed's final reference, and from the
	// position's first value.
	o := w.prepare(t, "next-read")
	if c := onePagedRead(t, o, 2, "bound").Cursor; c.Read != "after-start" || c.From != "after-start" || c.Continued != nil || c.Held != "" || c.To != "" || c.Unfinished == nil || *c.Unfinished != (UnfinishedWindow{Position: "ref-2"}) {
		t.Fatalf("the next read's cursor: %+v", c)
	}
	if calls := w.feed.taken(); calls[0].since != "after-start" || calls[0].cursor != "" {
		t.Fatalf("the next read: %+v", calls)
	}
}

// A run that does not complete moves no cursor (4.2), and a position is a
// cursor: an occurrence that fails after reading pages, and a run
// interrupted with the pages it read, leave the position an earlier run
// kept, and the next occurrence continues from it.
func TestAFailedRunOfAChangeFeedLeavesItsEarlierPosition(t *testing.T) {
	failing := false
	feed := newPagedFeed(t, 6, func(c pagedCall) int {
		if failing && c.cursor == "ref-3" {
			return 500
		}
		return 200
	})
	dialect, rule := positionedChange(feed.p)
	w := newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
	first := w.run(t, w.prepare(t, "first"))
	kept := w.cursorRow(t)
	if first.State != "completed" || kept.RunID != first.ID || kept.Value != "start" || kept.Unfinished == nil || kept.Unfinished.Position != "ref-2" {
		t.Fatalf("the first run's position: %s %+v", first.State, kept)
	}
	w.feed.taken()
	unmoved := func(why string) {
		t.Helper()
		if row := w.cursorRow(t); row.RunID != first.ID || string(encode(row)) != string(encode(kept)) {
			t.Fatalf("%s moved the position: %+v, want %+v", why, row, kept)
		}
	}
	// An occurrence that reads a page and fails on the next.
	failing = true
	if o := w.prepare(t, "failed"); o.State != "failed" || len(o.Paging) != 0 {
		t.Fatalf("the occurrence: %s %s %+v", o.State, o.Reason, o.Paging)
	}
	if calls := w.feed.taken(); len(calls) != 2 || calls[0].cursor != "ref-2" || calls[1].cursor != "ref-3" || !w.feed.isSealed(calls[0].session) {
		t.Fatalf("the failed read: %+v", calls)
	}
	unmoved("an occurrence that failed after a page")
	// A run interrupted with the pages it read.
	failing = false
	o := w.prepare(t, "interrupted")
	if read := onePagedRead(t, o, 2, "bound"); read.Cursor.Unfinished == nil || read.Cursor.Unfinished.Position != "ref-4" {
		t.Fatalf("the read the run is made from: %+v", read.Cursor)
	}
	if r := w.interrupt(t, o); r.Trigger.Paging[0].Cursor.Unfinished.Position != "ref-4" {
		t.Fatalf("the interrupted run: %+v", r.Trigger.Paging)
	}
	unmoved("an interrupted run")
	// The next occurrence continues from the position kept.
	w.feed.taken()
	o = w.prepare(t, "continued")
	onePagedRead(t, o, 2, "bound")
	if calls := w.feed.taken(); calls[0].cursor != "ref-2" {
		t.Fatalf("the next occurrence did not continue from the position: %+v", calls)
	}
	r := w.run(t, o)
	if row := w.cursorRow(t); r.State != "completed" || row.RunID != r.ID || row.Value != "start" || row.Unfinished == nil || row.Unfinished.Position != "ref-4" {
		t.Fatalf("the position after the run that completed: %s %+v", r.State, row)
	}
}

// RFC 0033 section 4, step 6: a reference the loop would follow that it has
// followed is a read that would never end. The bound does not follow its
// reference, but a cursor that keeps it as a position makes the next run
// follow it, so one this read began from or has followed fails the
// occurrence, and the position is not kept: a feed that names its own
// reference again never loops over runs. A cursor that names no position
// holds where it was, as before.
func TestAFeedThatRepeatsItsReferenceAtTheBoundIsRefused(t *testing.T) {
	repeats := func(k int) string {
		if k == 0 || k == 1 {
			return "ref-1"
		}
		return "ref-" + strconv.Itoa(k+1)
	}
	for name, change := range map[string]bool{"change": true, "window": false} {
		feed := newPagedFeed(t, 6, nil)
		feed.nextOf = repeats
		dialect, rule := positionedChange(feed.p)
		caseJSON := positionedCase
		if !change {
			dialect, rule = positionedWindow(feed.p)
		}
		w := newPagedWorldOf(t, dialect, caseJSON, nil, rule, feed)
		o := w.prepare(t, "repeated")
		if o.State != "failed" || o.ErrorClass != classPreparation || !strings.Contains(o.Reason, "position the next run continues from") || len(o.Paging) != 0 {
			t.Fatalf("%s: a position the read had followed: %s %s %q %+v", name, o.State, o.ErrorClass, o.Reason, o.Paging)
		}
		if calls := w.feed.taken(); len(calls) != 2 || !w.feed.isSealed(calls[0].session) {
			t.Fatalf("%s: the read's session: %+v", name, calls)
		}
		if row := w.cursorRow(t); row.RunID != "" || row.Unfinished != nil {
			t.Fatalf("%s: a refused read kept a position: %+v", name, row)
		}
	}

	// A read that began from a position, and names it again at the bound.
	feed := newPagedFeed(t, 6, nil)
	feed.nextOf = func(k int) string {
		if k == 3 {
			return "ref-2"
		}
		return "ref-" + strconv.Itoa(k+1)
	}
	dialect, rule := positionedChange(feed.p)
	w := newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
	must(t, w.s.store.update(func(tx runTx) error {
		_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: "start", RunID: "run_earlier", UpdatedAt: now(), Unfinished: &UnfinishedWindow{Position: "ref-2"}}, "", nil)
		return err
	}))
	kept := w.cursorRow(t)
	if o := w.prepare(t, "stuck"); o.State != "failed" || !strings.Contains(o.Reason, "position the next run continues from") {
		t.Fatalf("a read that began from the position it ends at: %s %q", o.State, o.Reason)
	}
	if calls := w.feed.taken(); len(calls) != 2 || calls[0].cursor != "ref-2" || calls[1].cursor != "ref-3" {
		t.Fatalf("the stuck read: %+v", calls)
	}
	if row := w.cursorRow(t); string(encode(row)) != string(encode(kept)) {
		t.Fatalf("a refused read moved the cursor: %+v", row)
	}

	// A rule that names no position is not refused: the bound holds it.
	feed = newPagedFeed(t, 6, nil)
	feed.nextOf = repeats
	dialect, rule = positionedChange(feed.p)
	rule.Sources[0].Position, rule.Sources[0].PositionFirst = "", nil
	w = newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
	o := w.prepare(t, "held")
	if read := onePagedRead(t, o, 2, "bound"); *read.Cursor != (CursorAdvance{From: "start", Held: "bound"}) {
		t.Fatalf("a read with no position: %+v", read.Cursor)
	}
}

// Section 4.6 and 7: a 410 to the first page of a change read continued
// from a position says the position, or the value it was kept beside,
// expired. The read starts again from the cursor's first value, once, as
// every expired change reference does, and its position starts again at
// positionFirst; the read says fullReRead, and the position it leaves is the
// new read's.
func TestAnExpiredPositionOfAChangeReadStartsTheReadOver(t *testing.T) {
	for _, value := range []string{"v1", "start"} {
		feed := newPagedFeed(t, 6, func(c pagedCall) int {
			if c.cursor == "ref-3" {
				return 410
			}
			return 200
		})
		dialect, rule := positionedChange(feed.p)
		w := newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
		kept := &UnfinishedWindow{Position: "ref-3"}
		must(t, w.s.store.update(func(tx runTx) error {
			_, err := tx.advancePagingCursor(PagingCursor{JobID: w.job.ID, Source: "changes", Value: value, RunID: "run_earlier", UpdatedAt: now(), Unfinished: kept}, "", nil)
			return err
		}))
		o := w.prepare(t, "first")
		read := onePagedRead(t, o, 2, "bound")
		if c := read.Cursor; !read.FullReRead || c == nil || c.Read != value || c.From != "start" || c.Continued == nil || *c.Continued != *kept || c.Unfinished == nil || *c.Unfinished != (UnfinishedWindow{Position: "ref-2"}) || c.Held != "" {
			t.Fatalf("from %s, the read again: %+v %+v", value, read, read.Cursor)
		}
		var asked []string
		for _, c := range w.feed.taken() {
			asked = append(asked, c.since+":"+c.cursor+":"+strconv.Itoa(c.status))
		}
		if want := []string{value + ":ref-3:410", "start::200", "start:ref-1:200"}; !slices.Equal(asked, want) {
			t.Fatalf("from %s, the pages asked: %v, want %v", value, asked, want)
		}
		r := w.run(t, o)
		if row := w.cursorRow(t); r.State != "completed" || row.RunID != r.ID || row.Value != "start" || row.Unfinished == nil || *row.Unfinished != (UnfinishedWindow{Position: "ref-2"}) {
			t.Fatalf("from %s, the cursor after the run: %s %+v", value, r.State, row)
		}
	}
}

// Section 7: a change cursor names a position as a window does, a case
// parameter of type string, other than its own, that the paged source's
// request carries exactly at the member its next reference fills, with a
// positionFirst; its own parameter may not be that member's, which a
// position would replace.
func TestAChangeCursorsPositionIsHeldToItsRequest(t *testing.T) {
	feed := newPagedFeed(t, 1, nil)
	dialect, rule := positionedChange(feed.p)
	w := newPagedWorldOf(t, dialect, positionedCase, nil, rule, feed)
	release, e := w.s.release(w.job.ReleaseID)
	must(t, e)
	empty, long := "", strings.Repeat("x", maxReferenceBytes+1)
	change := func(edit func(*CursorRule)) *JobPaging {
		r := rule.Sources[0]
		edit(&r)
		return &JobPaging{Sources: []CursorRule{r}}
	}
	for code, cases := range map[string][]*JobPaging{
		"paging_parameter_unknown": {
			// A case parameter the request does not carry, and one of
			// another type.
			change(func(r *CursorRule) { r.Position = "label" }),
			change(func(r *CursorRule) { r.Position = "from" }),
		},
		"invalid_paging_rule": {
			change(func(r *CursorRule) { r.PositionFirst = nil }),
			change(func(r *CursorRule) { r.Position, r.PositionFirst = "", &empty }),
			change(func(r *CursorRule) { r.Position = "since" }),
			change(func(r *CursorRule) { r.PositionFirst = &long }),
		},
	} {
		for _, paging := range cases {
			var refusal *apiError
			if err := validateCursorRules(paging, release); !errors.As(err, &refusal) || refusal.Code != code {
				t.Errorf("%+v: %v, want %s", paging.Sources[0], err, code)
			}
		}
	}
	if err := validateCursorRules(rule, release); err != nil {
		t.Fatal("a change cursor's position the request carries at fills:", err)
	}
	// A change cursor whose own parameter is the member fills names has no
	// member left for a position.
	own := strings.Replace(dialect, `"since":{"$param":"since"},`, `"cursor":{"$param":"since"},"elsewhere":{"$param":"position"},`, 1)
	own = strings.Replace(own, `,"cursor":{"$param":"position"}}`, `}`, 1)
	var m InputMapping
	must(t, strictJSON([]byte(own), &m))
	r := release
	r.InputMapping = &m
	var refusal *apiError
	if err := validateCursorRules(rule, r); !errors.As(err, &refusal) || refusal.Code != "paging_parameter_unknown" {
		t.Fatalf("a position beside a cursor that is the member fills names: %v", err)
	}
	if err := validateCursorRules(change(func(r *CursorRule) { r.Position, r.PositionFirst = "", nil }), r); err != nil {
		t.Fatal("that cursor, with no position:", err)
	}
}
