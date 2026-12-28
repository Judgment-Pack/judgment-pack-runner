package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestJobUpgradePinsAndReceipts(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	defer func() { s.Close() }()
	first := journalRelease(t, s, s.runtimeDigest)
	j, err := s.createJob("Fixed", first.ID)
	must(t, err)
	run, _, err := s.submit(j.ID, "before", journalInput())
	must(t, err)
	next := journalRelease(t, s, s.runtimeDigest)
	req := UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true}
	updated, err := s.upgradeJob(context.Background(), j.ID, req)
	must(t, err)
	if updated.Revision != 2 || updated.ReleaseID != next.ID {
		t.Fatal(updated)
	}
	held, err := s.run(run.ID)
	must(t, err)
	if held.ReleaseID != first.ID || held.Revision != 1 {
		t.Fatal("historical run changed", held)
	}
	newer, _, err := s.submit(j.ID, "after", journalInput())
	must(t, err)
	if newer.ReleaseID != next.ID || newer.Revision != 2 {
		t.Fatal(newer)
	}
	receipt, err := s.createJob("Fixed", first.ID)
	must(t, err)
	if receipt != j {
		t.Fatal("creation receipt changed", receipt)
	}
	if _, err = s.createJob("Duplicate", next.ID); err == nil {
		t.Fatal("upgrade release reused")
	}
	repeated, err := s.upgradeJob(context.Background(), j.ID, req)
	must(t, err)
	if repeated != updated {
		t.Fatal("upgrade receipt changed")
	}
	changed := req
	changed.ReleaseID = first.ID
	if _, err = s.upgradeJob(context.Background(), j.ID, changed); err == nil {
		t.Fatal("stale upgrade accepted")
	}
	events := serve(t, s, "GET", "/v1/jobs/"+j.ID+"/events", "", nil)
	var page EventPage
	must(t, json.Unmarshal(events.Body.Bytes(), &page))
	var previews, upgrades int
	for _, e := range page.Items {
		if e.Kind == "release.previewed" {
			previews++
		}
		if e.Kind == "job.upgraded" {
			upgrades++
		}
	}
	if previews != 2 || upgrades != 1 {
		t.Fatal("history lost or duplicated", string(events.Body.Bytes()))
	}
	s.Close()
	s = openJournal(t, cfg)
	repeated, err = s.upgradeJob(context.Background(), j.ID, req)
	must(t, err)
	if repeated != updated {
		t.Fatal("receipt lost on restart")
	}
}

func TestJobUpgradeAdmissionAndRollback(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	defer s.Close()
	first := journalRelease(t, s, s.runtimeDigest)
	j, err := s.createJob("Guarded", first.ID)
	must(t, err)
	next := journalRelease(t, s, s.runtimeDigest)
	req := UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true}
	trigger, err := s.configureTrigger(j.ID, "", 0, eventTriggerConfig())
	must(t, err)
	trigger, _, err = s.setTriggerState(trigger.ID, trigger.Revision, false, true)
	must(t, err)
	if _, err = s.upgradeJob(context.Background(), j.ID, req); err == nil {
		t.Fatal("enabled automation accepted")
	}
	trigger, _, err = s.setTriggerState(trigger.ID, trigger.Revision, true, false)
	must(t, err)
	s.cfg.RequireTestedReleases = true
	if _, err = s.upgradeJob(context.Background(), j.ID, req); err == nil {
		t.Fatal("untested upgrade accepted")
	}
	s.cfg.RequireTestedReleases = false
	_, err = sqliteDB(s).Exec(`CREATE TRIGGER reject_upgrade BEFORE INSERT ON events WHEN NEW.kind='job.upgraded' BEGIN SELECT RAISE(ABORT,'test'); END`)
	must(t, err)
	if _, err = s.upgradeJob(context.Background(), j.ID, req); err == nil {
		t.Fatal("event failure ignored")
	}
	held, err := s.job(j.ID)
	must(t, err)
	if held != j {
		t.Fatal("partial upgrade", held)
	}
	var count int
	must(t, sqliteDB(s).QueryRow("SELECT count(*) FROM job_revisions WHERE job_id=?", j.ID).Scan(&count))
	if count != 1 {
		t.Fatal("partial receipt")
	}
	_, err = sqliteDB(s).Exec("DROP TRIGGER reject_upgrade")
	must(t, err)
	_, err = s.upgradeJob(context.Background(), j.ID, req)
	must(t, err)
	if _, _, err = s.setTriggerState(trigger.ID, trigger.Revision, false, true); err == nil {
		t.Fatal("a pre-upgrade trigger review enabled the new release")
	}
}

func TestJobUpgradeUsesRuntimeVersions(t *testing.T) {
	cfg := testConfig(t)
	cfg.disableDispatcher = true
	cfg.disableAutomation = true
	s, err := Open(cfg)
	must(t, err)
	defer s.Close()
	first := testRelease(t, s)
	j, err := s.createJob("Versioned", first.ID)
	must(t, err)
	for _, tc := range []struct {
		version string
		accept  bool
	}{{first.PackVersion, false}, {"0.0.0", false}, {"999999999999999999999999.0.0", true}} {
		pack := strings.Replace(first.Pack, `"version": "`+first.PackVersion+`"`, `"version": "`+tc.version+`"`, 1)
		var p map[string]json.RawMessage
		must(t, json.Unmarshal([]byte(pack), &p))
		p["version"] = encode(tc.version)
		p["title"] = encode("Changed")
		pack = string(encode(p))
		next, err := s.preview(context.Background(), PreviewRequest{Pack: pack, Input: sample()})
		must(t, err)
		_, err = s.upgradeJob(context.Background(), j.ID, UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true})
		if (err == nil) != tc.accept {
			t.Fatalf("version %s: %v", tc.version, err)
		}
	}
}

func TestJobUpgradePreservesReceiptsAcrossFurtherRevisions(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	defer func() { s.Close() }()
	first := journalRelease(t, s, s.runtimeDigest)
	j, e := s.createJob("History", first.ID)
	must(t, e)
	second := journalRelease(t, s, s.runtimeDigest)
	req := UpgradeJobRequest{ReleaseID: second.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true}
	receipt, e := s.upgradeJob(context.Background(), j.ID, req)
	must(t, e)
	third := journalRelease(t, s, s.runtimeDigest)
	_, e = s.upgradeJob(context.Background(), j.ID, UpgradeJobRequest{ReleaseID: third.ID, BaseReleaseID: second.ID, BaseRevision: 2, Reviewed: true})
	must(t, e)
	s.Close()
	s = openJournal(t, cfg)
	s.unhealthy.Store(true)
	replay, e := s.upgradeJob(context.Background(), j.ID, req)
	must(t, e)
	if replay != receipt {
		t.Fatal("earlier receipt was replaced", replay)
	}
	current, e := s.job(j.ID)
	must(t, e)
	if current.Revision != 3 || current.ReleaseID != third.ID {
		t.Fatal("replay rewound job", current)
	}
}

func TestJobUpgradeRefusesEveryPendingOccurrence(t *testing.T) {
	for _, state := range []string{"accepted", "preparing", "waiting", "needs-attention"} {
		t.Run(state, func(t *testing.T) {
			cfg := journalConfig(t)
			s := openJournal(t, cfg)
			defer s.Close()
			first := journalRelease(t, s, s.runtimeDigest)
			j, e := s.createJob("Pending", first.ID)
			must(t, e)
			next := journalRelease(t, s, s.runtimeDigest)
			_, e = sqliteDB(s).Exec("INSERT INTO occurrences(id,job_id,trigger_id,identity,payload_digest,state,record) VALUES(?,?,?,?,?,?,?)", "occ-pending", j.ID, "test", "event", "digest", state, `{}`)
			must(t, e)
			req := UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true}
			if _, e = s.upgradeJob(context.Background(), j.ID, req); e == nil {
				t.Fatal("pending occurrence accepted")
			}
			_, e = sqliteDB(s).Exec("UPDATE occurrences SET state='cancelled'")
			must(t, e)
			_, e = s.upgradeJob(context.Background(), j.ID, req)
			must(t, e)
		})
	}
}

func TestJobRevisionMigrationFromSchemaTwo(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	first := journalRelease(t, s, s.runtimeDigest)
	j, e := s.createJob("Existing", first.ID)
	must(t, e)
	tr, e := s.configureTrigger(j.ID, "", 0, eventTriggerConfig())
	must(t, e)
	_, _, e = s.setTriggerState(tr.ID, tr.Revision, false, true)
	must(t, e)
	_, e = sqliteDB(s).Exec("DROP TABLE job_creations; DROP TABLE job_revisions; UPDATE metadata SET value='2' WHERE key='schema'")
	must(t, e)
	s.Close()
	s = openJournal(t, cfg)
	defer s.Close()
	receipt, e := s.createJob("Existing", first.ID)
	must(t, e)
	if receipt != j {
		t.Fatal("creation receipt changed during migration")
	}
	var count int
	must(t, sqliteDB(s).QueryRow("SELECT count(*) FROM job_revisions WHERE job_id=? AND revision=1", j.ID).Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
	restored, hash, e := s.trigger(tr.ID)
	must(t, e)
	if hash == "" || restored.keyRevision == nil {
		t.Fatal("trigger credential revision lost")
	}
	must(t, sqliteDB(s).QueryRow("SELECT count(*) FROM events WHERE kind='journal.began'").Scan(&count))
	if count != 1 {
		t.Fatal("migration restarted journal")
	}
}

func TestJobCreationRefusesUsedPackIdentityMutation(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	defer s.Close()
	r := journalRelease(t, s, s.runtimeDigest)
	_, e := s.createJob("Original", r.ID)
	must(t, e)
	r.ID = id("release_")
	r.Pack = strings.Replace(r.Pack, "Journal", "Changed", 1)
	r.PackDigest = digest([]byte(r.Pack))
	must(t, s.saveRelease(r))
	if _, e = s.createJob("Changed", r.ID); e == nil {
		t.Fatal("published identity changed")
	}
}

func TestUpgradeReceiptReadOnlyRecovery(t *testing.T) {
	cfg := journalConfig(t)
	s := openJournal(t, cfg)
	defer func() { s.Close() }()
	first := journalRelease(t, s, s.runtimeDigest)
	j, err := s.createJob("Recovery", first.ID)
	must(t, err)
	next := journalRelease(t, s, s.runtimeDigest)
	req := UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true}
	path := "/v1/jobs/" + j.ID + "/upgrade-receipt?baseRevision=1&baseReleaseId=" + first.ID + "&releaseId=" + next.ID
	if r := serve(t, s, "GET", path, "", nil); r.Code != 404 {
		t.Fatal(r.Code, r.Body.String())
	}
	held, err := s.job(j.ID)
	must(t, err)
	if held != j {
		t.Fatal("receipt read changed job")
	}
	updated, err := s.upgradeJob(context.Background(), j.ID, req)
	must(t, err)
	newer := journalRelease(t, s, s.runtimeDigest)
	_, err = s.upgradeJob(context.Background(), j.ID, UpgradeJobRequest{ReleaseID: newer.ID, BaseReleaseID: next.ID, BaseRevision: 2, Reviewed: true})
	must(t, err)
	s.Close()
	s = openJournal(t, cfg)
	s.unhealthy.Store(true)
	r := serve(t, s, "GET", path, "", nil)
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	var receipt Job
	must(t, json.Unmarshal(r.Body.Bytes(), &receipt))
	if receipt != updated {
		t.Fatal("historical receipt changed")
	}
	if r := serve(t, s, "GET", path+"&releaseId=other", "", nil); r.Code != 422 {
		t.Fatal("duplicate query accepted", r.Code)
	}
	if r := serve(t, s, "GET", strings.Replace(path, next.ID, first.ID, 1), "", nil); r.Code != 409 {
		t.Fatal("different intent accepted", r.Code)
	}
}

// A receipt whose revision the store fails to read answers the store's
// failure (500 store_error), not a revision of another upgrade (409
// job_changed): a read that failed read no digest to compare.
func TestAReceiptWhoseReadFailsAnswersTheStoresFailure(t *testing.T) {
	s := openJournal(t, journalConfig(t))
	defer s.Close()
	first := journalRelease(t, s, s.runtimeDigest)
	j, err := s.createJob("Receipt", first.ID)
	must(t, err)
	next := journalRelease(t, s, s.runtimeDigest)
	_, err = s.upgradeJob(context.Background(), j.ID, UpgradeJobRequest{ReleaseID: next.ID, BaseReleaseID: first.ID, BaseRevision: 1, Reviewed: true})
	must(t, err)
	path := "/v1/jobs/" + j.ID + "/upgrade-receipt?baseRevision=1&baseReleaseId=" + first.ID + "&releaseId=" + next.ID
	if r := serve(t, s, "GET", path, "", nil); r.Code != 200 {
		t.Fatal("the receipt before the failure:", r.Code, r.Body.String())
	}
	st := s.store.(*sqliteStore)
	held := st.sqliteReads
	st.sqliteReads = sqliteReads{failingReads{held.q, "job_revisions"}}
	defer func() { st.sqliteReads = held }()
	if r := serve(t, s, "GET", path, "", nil); r.Code != 500 || !strings.Contains(r.Body.String(), `"store_error"`) {
		t.Fatal("a receipt whose read failed:", r.Code, r.Body.String())
	}
}

// A saved release whose adapter-http query this Runner refuses does not become
// a job, and a job is not upgraded to it: every run of it would fail
// profile-mismatch. The refusal is the one the input endpoints give, with the
// request's own message (#208). A release whose query is held still makes a
// job, and the job is upgraded to a release whose query is held.
func TestJobFromAReleaseWhoseQueryIsRefusedIsNotMade(t *testing.T) {
	input, profile, _, _ := v2Fixture(t)
	profile.Shape, profile.Tools = "http", nil
	profile.Adapter.Name = "adapter-http"
	input.Source.Mapping.Sources[0].ProfileDigest = profileHash(profile)
	saved := func(s *Service, arguments string) Release {
		mapping := input.Source.Mapping
		mapping.Sources = append([]MappingSource{}, mapping.Sources...)
		mapping.Sources[0].Arguments = json.RawMessage(arguments)
		r := heldRelease(t, s, releaseConfigDefault, s.runtimeDigest)
		r.ID = id("release_")
		r.InputMapping, r.InputProfiles = &mapping, []InputProfile{profile}
		must(t, s.saveRelease(r))
		return r
	}
	refusal := `{"error":{"code":"invalid_source_input","message":"source vendor: adapter-http query member \"id\" must be a string template","retryable":false}}` + "\n"
	s := openJournal(t, journalConfig(t))
	defer s.Close()
	good := saved(s, `{"query":{"id":"seven"}}`)
	bad := saved(s, `{"query":{"id":7}}`)
	// The refusal bytes, on the endpoint a job is made through.
	res := serve(t, s, "POST", "/v1/jobs", `{"name":"Refused","releaseId":"`+bad.ID+`","reviewed":true}`, nil)
	if res.Code != 422 || res.Body.String() != refusal {
		t.Fatalf("job creation answered %d %s", res.Code, res.Body.String())
	}
	_, err := s.createJob("Refused", bad.ID)
	var c verificationCoded
	if err == nil || !errors.As(err, &c) || c.verificationCode() != codeMismatch {
		t.Fatal("not refused as profile-mismatch:", err)
	}
	var jobs int
	must(t, sqliteDB(s).QueryRow("SELECT count(*) FROM jobs").Scan(&jobs))
	if jobs != 0 {
		t.Fatal("a refused creation made a job:", jobs)
	}
	j, err := s.createJob("Held", good.ID)
	must(t, err)
	// An upgrade to the refused release leaves the job as it was.
	held2 := saved(s, `{"query":{"id":"eight"}}`)
	if _, err = s.upgradeJob(context.Background(), j.ID, UpgradeJobRequest{ReleaseID: held2.ID, BaseReleaseID: good.ID, BaseRevision: 1, Reviewed: true}); err != nil {
		t.Fatal("upgrade to a release whose query is held refused:", err)
	}
	j, _ = s.job(j.ID)
	req0 := UpgradeJobRequest{ReleaseID: bad.ID, BaseReleaseID: held2.ID, BaseRevision: j.Revision, Reviewed: true}
	if _, err = s.upgradeJob(context.Background(), j.ID, req0); err == nil || err.Error() != "source vendor: adapter-http query member \"id\" must be a string template" || !errors.As(err, &c) || c.verificationCode() != codeMismatch {
		t.Fatal("upgrade not refused as profile-mismatch:", err)
	}
	if held, e := s.job(j.ID); e != nil || held != j {
		t.Fatal("a refused upgrade changed the job", held, e)
	}
}
