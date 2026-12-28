package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Runner's recordings of dialect formats 4.0.0 and 4.1.0
// (vectors/recording-format-4): each is the run export a workflow stage's
// attempt retains, of a stage run by Runner's workflow driver and the real
// Runtime, as a recording reader of the Spec's dialect-recording schema of
// version 2 reads it. They were made once, by TestRecordFormat4Recordings,
// and are not made again: the producer refuses a directory that exists.
const format4RecordingsDir = "../../vectors/recording-format-4"

// format4RecordingsOut names the directory TestRecordFormat4Recordings
// writes; the test is skipped without it.
const format4RecordingsOut = "JPACK_FORMAT4_RECORDINGS_OUT"

type format4Recording struct {
	Name          string            `json:"name"`
	FormatVersion string            `json:"formatVersion"`
	Pages         int               `json:"pages,omitempty"`
	End           string            `json:"end,omitempty"`
	ReleaseDigest string            `json:"releaseDigest"`
	Files         map[string]string `json:"files"`
}

type format4RecordingManifest struct {
	Producer   string             `json:"producer"`
	Runtime    string             `json:"runtime"`
	Schema     string             `json:"schema"`
	Recordings []format4Recording `json:"recordings"`
}

// format4RecordingPaging is the paged source's end and pages as the
// recorded preparation gives them, or "" and 0 for a preparation with no
// paged source.
func format4RecordingPaging(t *testing.T, export []byte) (string, int) {
	t.Helper()
	run := decoded(t, export).(map[string]any)["run"].(map[string]any)
	preparation := run["input"].(map[string]any)["preparation"].(map[string]any)
	for _, o := range preparation["outcomes"].([]any) {
		if paging, ok := o.(map[string]any)["paging"].(map[string]any); ok {
			pages, err := paging["pages"].(json.Number).Int64()
			must(t, err)
			return paging["end"].(string), int(pages)
		}
	}
	return "", 0
}

// TestRecordFormat4Recordings makes the recordings, into the directory
// format4RecordingsOut names, which must not exist: a stage of format
// 4.0.0, its case's rule over the case and no source, and two of format
// 4.1.0, each a paged source read in its loop in one session, one ending at
// a page that names no next reference and one at the declared bound
// (maxPages). It needs the pinned Runtime (JPACK_TEST_BIN). CI does not run
// it; TestFormat4RecordingsVerify holds what it wrote.
func TestRecordFormat4Recordings(t *testing.T) {
	out := os.Getenv(format4RecordingsOut)
	if out == "" {
		t.Skip("set " + format4RecordingsOut + " to a directory that does not exist, and JPACK_TEST_BIN, to make the recordings")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("refusing to write into a directory that exists:", out)
	}
	bound := func(p InputProfile) string {
		return strings.Replace(pagedFeedDialect(p), `"maxPages":8`, `"maxPages":2`, 1)
	}
	window := `{"since":"seed","from":"2026-01-01T00:00:00Z","until":"2026-01-01T00:00:00Z","label":"feed"}`
	cases := []struct {
		name, format, end string
		pages             int
		dialect           func(InputProfile) string
		paged             bool
	}{
		{name: "format-4.0.0-case-rule", format: format4},
		{name: "format-4.1.0-paged-no-next", format: format41, end: "no-next", pages: 3, dialect: pagedFeedDialect, paged: true},
		{name: "format-4.1.0-paged-bound", format: format41, end: "bound", pages: 2, dialect: bound, paged: true},
	}
	manifest := format4RecordingManifest{
		Producer: "TestRecordFormat4Recordings (internal/runner/recording_format4_test.go)",
		Runtime:  "the tested Runtime of scripts/checks/build-pinned.sh",
		Schema:   "https://judgmentpack.org/schema/dialect-recording/2/export.schema.json",
	}
	written := map[string][]byte{}
	for _, c := range cases {
		var done workflowInventory
		profiles := []InputProfile{}
		if c.paged {
			feed := newPagedFeed(t, 3, nil)
			profiles = []InputProfile{feed.p}
			done = runWorkflowFour(t, []byte(c.dialect(feed.p)), window, "/changes", feed)
		} else {
			done = runWorkflowFour(t, []byte(triageFour), triageFourCase, "/request", nil)
		}
		attempts := done.Execution.Instances[0].Attempts
		if len(attempts) != 1 || attempts[0].RunDigest == nil {
			t.Fatal(c.name, "has no one retained attempt")
		}
		export := done.Artifacts["run/"+*attempts[0].RunDigest]
		if end, pages := format4RecordingPaging(t, export); end != c.end || pages != c.pages {
			t.Fatalf("%s: the read ended %q after %d pages, want %q after %d", c.name, end, pages, c.end, c.pages)
		}
		rawProfiles := encode(profiles)
		written[c.name+"/export.json"], written[c.name+"/profiles.json"] = export, rawProfiles
		manifest.Recordings = append(manifest.Recordings, format4Recording{
			Name: c.name, FormatVersion: c.format, Pages: c.pages, End: c.end,
			ReleaseDigest: done.Execution.Frozen[0].ReleaseDigest,
			Files:         map[string]string{"export.json": digest(export), "profiles.json": digest(rawProfiles)},
		})
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	must(t, err)
	written["manifest.json"] = append(raw, '\n')
	for name, b := range written {
		path := filepath.Join(out, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, b, 0o644))
	}
}

// TestFormat4RecordingsVerify holds the recordings to their manifest and
// to Runner's own reading, with no network and no Runtime: each file is the
// manifest's bytes; each export's preparation is of its format and valid
// against the recording schema of version 2 (the Spec's v0.6.0 copy,
// vectors/dialect-recording-2), its Core a version that schema names; the
// export verifies against its release digest and trusted profiles, its
// record bound to its preparation; and a paged source's read ends as the
// manifest says, at a page that names no next reference or at the bound.
func TestFormat4RecordingsVerify(t *testing.T) {
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(format4RecordingsDir, filepath.FromSlash(name)))
		must(t, err)
		return b
	}
	var manifest format4RecordingManifest
	must(t, strictJSON(read("manifest.json"), &manifest))
	schema := readSchema2(t)
	want := []string{"README.md", "manifest.json"}
	ends := map[string]bool{}
	for _, r := range manifest.Recordings {
		want = append(want, r.Name)
		t.Run(r.Name, func(t *testing.T) {
			if len(r.Files) != 2 {
				t.Fatal("a recording is its export and its trusted profiles:", r.Files)
			}
			for name, pin := range r.Files {
				if got := digest(read(r.Name + "/" + name)); got != pin {
					t.Fatalf("%s differs from the manifest: %s", name, got)
				}
			}
			entries, err := os.ReadDir(filepath.Join(format4RecordingsDir, r.Name))
			must(t, err)
			if len(entries) != len(r.Files) {
				t.Fatal("the recording's directory holds other files")
			}
			export := read(r.Name + "/export.json")
			var bundle VerificationBundle
			must(t, strictJSON(export, &bundle))
			var profiles []InputProfile
			must(t, strictJSON(read(r.Name+"/profiles.json"), &profiles))
			p := bundle.Run.Input.Preparation
			if p == nil || p.formatVersion != r.FormatVersion {
				t.Fatal("the export's preparation is not of the manifest's format")
			}
			members, err := exactMembers(export)
			must(t, err)
			run, err := exactMembers(members["run"])
			must(t, err)
			input, err := exactMembers(run["input"])
			must(t, err)
			if !schema.Valid(input["preparation"]) {
				t.Fatal("the recorded preparation is not valid against the recording schema of version 2")
			}
			if v, _ := decoded(t, run["result"]).(map[string]any)["evaluatorSpecVersion"].(string); v != "0.2.0-draft" && v != "0.3.0" {
				t.Fatal("the run's Core is not one the recording schema of version 2 names:", v)
			}
			verified, err := VerifyInputs(export, profiles, r.ReleaseDigest)
			if err != nil {
				t.Fatal("the export does not verify:", err)
			}
			if verified.Binding == nil || verified.Binding.Status != "matches" {
				t.Fatalf("the record's binding of the preparation: %+v", verified.Binding)
			}
			if end, pages := format4RecordingPaging(t, export); end != r.End || pages != r.Pages {
				t.Fatalf("the read ended %q after %d pages, the manifest says %q after %d", end, pages, r.End, r.Pages)
			}
			ends[r.FormatVersion+" "+r.End] = true
		})
	}
	entries, err := os.ReadDir(format4RecordingsDir)
	must(t, err)
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("the directory holds %v, the manifest %v", got, want)
	}
	if !ends["4.0.0 "] || !ends["4.1.0 no-next"] || !ends["4.1.0 bound"] {
		t.Fatal("the recordings are not one of format 4.0.0 and two paged reads of 4.1.0, one to no next reference and one to the bound:", ends)
	}
}
