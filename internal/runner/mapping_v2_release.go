package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

func profilesUsed(m InputMapping, profiles []InputProfile) []InputProfile {
	used := map[string]bool{}
	for _, s := range m.Sources {
		for _, ref := range sourceProfileRefs(s) {
			used[ref.ID] = true
		}
	}
	out := []InputProfile{}
	for _, p := range profiles {
		if used[p.ID] {
			out = append(out, p)
		}
	}
	return out
}

// releaseRequestForms holds each operation request of a saved release's
// mapping to what the profile the release froze allows (profileRequestForm),
// so that a release saved under an earlier Runner, whose request this one
// refuses, does not become a job whose every run fails profile-mismatch. A
// source whose profile the release does not hold is left to the checks that
// read the profile itself. The refusal is the request's own message, as the
// input endpoints give it (invalid_source_input), and carries profile-mismatch.
func releaseRequestForms(r Release) error {
	if r.InputMapping == nil || !r.InputMapping.dialect() {
		return nil
	}
	for _, source := range r.InputMapping.Sources {
		if source.Kind != "operation" {
			continue
		}
		for _, profile := range r.InputProfiles {
			if profile.ID != source.Profile {
				continue
			}
			if e := profileRequestForm(source, profile, *r.InputMapping); e != nil {
				return inputProblemOf(e.Error(), e)
			}
		}
	}
	return nil
}

func (s *Service) checkReleaseProfiles(r Release) error {
	if r.InputMapping == nil || !r.InputMapping.dialect() {
		return nil
	}
	// A profile set aside since the release was made is refused by name,
	// never as one the installation does not hold.
	if e := s.refuseSetAsideMapping(r.InputMapping); e != nil {
		return e
	}
	for _, source := range r.InputMapping.Sources {
		if isResearch(source) {
			// Each profile a research source is bound to, its AI profile
			// and its web profiles, is still the one the release froze.
			for _, ref := range sourceProfileRefs(source) {
				p, e := profileFor(MappingSource{Kind: source.Kind, Profile: ref.ID, ProfileDigest: ref.Digest}, s.inputProfiles())
				if e != nil {
					return inputProblem(e.Error())
				}
				old, e := profileFor(MappingSource{Kind: source.Kind, Profile: ref.ID, ProfileDigest: ref.Digest}, r.InputProfiles)
				if e != nil || profileHash(p) != profileHash(old) {
					return inputProblem("release trust configuration changed")
				}
			}
			continue
		}
		if source.Profile != "" {
			p, e := profileFor(source, s.inputProfiles())
			if e != nil {
				return inputProblem(e.Error())
			}
			old, e := profileFor(source, r.InputProfiles)
			if e != nil || profileHash(p) != profileHash(old) {
				return inputProblem("release trust configuration changed")
			}
		}
	}
	return nil
}
func (s *Service) checkMappingCoverage(ctx context.Context, r Release, dir string) ([]string, error) {
	b, e := s.invoke(ctx, s.runtime, dir, "mapping-coverage", "packs", "list", "--config", "jpack.json", "--format", "json")
	if e != nil {
		return nil, e
	}
	var inv struct {
		Version string `json:"outputVersion"`
		Packs   []struct {
			ID       string   `json:"id"`
			PackID   string   `json:"packId"`
			Paths    []string `json:"consultedFactPaths"`
			Evidence []string `json:"evidenceRequirements"`
			Detail   string   `json:"detail"`
		} `json:"packs"`
	}
	if json.Unmarshal(b, &inv) != nil || inv.Version != "2" || len(inv.Packs) != 1 || inv.Packs[0].ID != "target" || inv.Packs[0].PackID != r.PackID || inv.Packs[0].Paths == nil || inv.Packs[0].Evidence == nil || inv.Packs[0].Detail != "" {
		return nil, errors.New("unsupported mapping coverage inventory")
	}
	warnings, e := mappingCoverage(*r.InputMapping, inv.Packs[0].Paths, inv.Packs[0].Evidence)
	if e != nil {
		return nil, e
	}
	if derivedNoFact(r.Sample.Preparation) {
		warnings = append(warnings, sampleDerivedNoFact)
	}
	return warnings, nil
}

// sampleDerivedNoFact is the review warning of a release whose sample, as its
// mapping was run on it, derived no fact (#212). It is a warning and not a
// refusal: a skipped source or a source claimed unknown is a legitimate part
// of a release, and the sample is one record, not every record.
const sampleDerivedNoFact = "The sample derived no fact: the release's sample shows nothing of how the mapping turns a record into facts."

// derivedNoFact says whether a preparation has fact targets and derived none
// of them. Every source's every fact target, and the case's, is in the
// lineage whether or not it came out (prepareV2Mode's merge), so a mapping
// with only evidence targets has no fact entry and is not one. A dialect
// release's sample always carries its preparation (normalizeV2); one without
// is refused by the preview that follows (evaluate), not warned here.
func derivedNoFact(p *Preparation) bool {
	if p == nil {
		return false
	}
	targets := false
	for _, l := range p.Lineage {
		if l.Kind != "fact" {
			continue
		}
		if l.Present {
			return false
		}
		targets = true
	}
	return targets
}
func mappingCoverage(m InputMapping, paths, requirements []string) ([]string, error) {
	targets := []string{}
	mappedEvidence := map[string]bool{}
	if m.Case != nil {
		for _, f := range m.Case.Facts {
			targets = append(targets, f.Target)
		}
		for _, e := range m.Case.Evidence {
			mappedEvidence[e.Requirement] = true
		}
	}
	// In format 4.0.0 and 4.1.0 the case's rule writes targets too, and a
	// source's rule may be of version 2.0.0 (dialect_format4.go).
	four := fourFamily(m.FormatVersion)
	reads := []SourceRead{}
	if four && m.Case != nil && m.caseRule != nil {
		reads = append(reads, SourceRead{Rule: m.caseRule})
	}
	for _, s := range m.Sources {
		reads = append(reads, s.Read)
	}
	for _, read := range reads {
		facts, ev, e := readTargetsOf(read, four)
		if e != nil {
			return nil, e
		}
		for _, f := range facts {
			targets = append(targets, f.Target)
		}
		for _, x := range ev {
			mappedEvidence[x.Requirement] = true
		}
	}
	warnings := []string{"Fact coverage is a static over-approximation, not proof of runtime reads or of an unknown result."}
	for _, p := range paths {
		if _, e := pointerTokens(p, true); e != nil {
			return nil, inputProblem("inventory contains an invalid fact pointer")
		}
		covered := false
		partial := false
		for _, t := range targets {
			covered = covered || pointerCovers(t, p)
			partial = partial || pointerCovers(p, t)
		}
		for _, u := range m.Unmapped {
			covered = covered || pointerCovers(u, p)
		}
		if p == "" || !covered && partial {
			warnings = append(warnings, fmt.Sprintf("Aggregate fact pointer %q includes the projected object; review partial coverage.", p))
			continue
		}
		if !covered {
			return nil, inputProblem(fmt.Sprintf("Map or explicitly acknowledge fact pointer %q before release.", p))
		}
	}
	for _, t := range targets {
		found := false
		for _, p := range paths {
			found = found || pointerCovers(t, p) || pointerCovers(p, t)
		}
		if !found {
			warnings = append(warnings, "Mapped fact is not listed in the pack inventory: "+t)
		}
	}
	required := map[string]bool{}
	for _, r := range requirements {
		required[r] = true
	}
	for r := range mappedEvidence {
		if !required[r] {
			return nil, inputProblem("Mapped evidence is not declared by the pack: " + r)
		}
	}
	for _, r := range m.UnmappedEvidence {
		if !required[r] {
			return nil, inputProblem("Evidence omission is not declared by the pack: " + r)
		}
		delete(required, r)
	}
	for r := range required {
		if !mappedEvidence[r] {
			return nil, inputProblem("Map or explicitly acknowledge evidence requirement: " + r)
		}
	}
	for _, s := range m.Sources {
		if s.Kind == "operation" {
			warnings = append(warnings, "Review every successful branch for subject binding and expected row count: "+s.Name)
		}
	}
	return warnings, nil
}
