package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// The installation supplies acquisition and evaluation through its existing
// boundaries. In particular a research callback must use Desk's shared AI
// execution/approval machinery; this driver chooses no model or permissions.
// Callbacks receive owned copies and may not retry an uncertain request.
type workflowAcquisition struct {
	Execution, Instance string
	Attempt             int
	Input               Input
	Next                PlannedSource
}
type workflowEvaluation struct {
	Result, Audit, Signatures, ErrorEnvelope []byte
}
type workflowDriver struct {
	Store    *workflowStore
	Profiles []InputProfile
	Now      func() time.Time
	Acquire  func(context.Context, workflowAcquisition) (SourceValue, error)
	Evaluate func(context.Context, Release, Input, string) (workflowEvaluation, error)
}

// Only a definite, host-observed refusal is acquisition-failed. Timeouts,
// transport errors, absent replies and unknown effects remain interrupted.
var errWorkflowAcquisitionUnavailable = errors.New("workflow source unavailable")

func (d workflowDriver) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC().Truncate(time.Second)
	}
	return time.Now().UTC().Truncate(time.Second)
}
func workflowOwnedInput(input Input) Input {
	var out Input
	_ = json.Unmarshal(encode(input), &out)
	return out
}

// run admits exactly one attempt, never an automatic retry. Every received
// answer is checkpointed before planning the next source or evaluating. On a
// failed write the driver stops immediately; its persisted attempt remains
// interrupted and pending until the installation's exclusive recovery pass.
func (d workflowDriver) run(ctx context.Context, execution, instanceID string, retry *workflowRetry) (workflowInventory, error) {
	w, revision, err := d.Store.load(execution)
	if err != nil {
		return w, err
	}
	w, err = beginWorkflowAttempt(w, instanceID, retry)
	if err != nil {
		return w, err
	}
	if err = d.Store.save(w, revision); err != nil {
		return w, err
	}
	revision++
	if w.Pending[instanceID] == 0 {
		return w, nil
	} // inherited bound: no acquisition
	index := w.instanceIndex(instanceID)
	frozen := w.Execution.Frozen[w.stageIndex(w.Execution.Instances[index].Stage)]
	var release Release
	if err = strictJSON(w.Artifacts["release/"+frozen.ReleaseDigest], &release); err != nil {
		return w, err
	}
	input, err := workflowAttemptInput(w, instanceID)
	if err != nil {
		return w, err
	}
	stamp := d.now().Format("2006-01-02T15:04:05Z")
	run := Run{SchemaVersion: "1", ID: id("workflow-run_"), ReleaseID: release.ID, Revision: 1, State: "interrupted", Input: input, CreatedAt: stamp, StartedAt: stamp, RequestedBy: "workflow", Attempt: w.Pending[instanceID]}
	save := func(next workflowInventory, transitionErr error) error {
		if transitionErr != nil {
			return transitionErr
		}
		if err := d.Store.save(next, revision); err != nil {
			return err
		}
		revision++
		w = next
		return nil
	}
	checkpoint := func() error {
		bundle, err := verificationExportOf(release, run, 3)
		if err != nil {
			return err
		}
		return save(checkpointWorkflowAttempt(w, instanceID, encode(bundle), d.Profiles))
	}
	finish := func(state, failure string, coreError []byte) (workflowInventory, error) {
		run.State = state
		run.FinishedAt = d.now().Format("2006-01-02T15:04:05Z")
		bundle, err := verificationExportOf(release, run, 3)
		if err != nil {
			return w, err
		}
		result := workflowAttemptResult{Run: encode(bundle), State: state, Failure: failure, EvaluationError: coreError, Signatures: run.AuditSignatures}
		err = save(finishWorkflowAttempt(w, instanceID, result, d.Profiles))
		return w, err
	}
	if err = checkpoint(); err != nil {
		return w, err
	}
	for step := 0; step <= len(input.Source.Mapping.Sources); step++ {
		if ctx.Err() != nil {
			return finish("cancelled", "", nil)
		}
		plan, planErr := nextInput(run.Input, d.Profiles, d.now())
		if planErr != nil {
			run.State = "failed"
			run.FinishedAt = d.now().Format("2006-01-02T15:04:05Z")
			failure := workflowPreparationFailure(run, d.Profiles)
			if failure == "" {
				return w, planErr
			}
			return finish("failed", failure, nil)
		}
		if plan.Input != nil {
			run.Input = *plan.Input
			if err = checkpoint(); err != nil {
				return w, err
			}
			if ctx.Err() != nil {
				return finish("cancelled", "", nil)
			}
			if d.Evaluate == nil {
				return finish("interrupted", "", nil)
			}
			// Release/sample input, arguments and facts given to the host are copies.
			var ownedRelease Release
			_ = json.Unmarshal(encode(release), &ownedRelease)
			evaluated, evalErr := d.Evaluate(ctx, ownedRelease, workflowOwnedInput(run.Input), run.ID)
			evaluated = workflowEvaluation{bytes.Clone(evaluated.Result), bytes.Clone(evaluated.Audit), bytes.Clone(evaluated.Signatures), bytes.Clone(evaluated.ErrorEnvelope)}
			if errors.Is(evalErr, errSidecarUnread) && len(evaluated.Result) > 0 && len(evaluated.Audit) > 0 {
				evalErr = nil
			}
			if evalErr != nil {
				if ctx.Err() != nil {
					return finish("cancelled", "", nil)
				}
				if workflowEvaluationError(evaluated.ErrorEnvelope, []byte(release.Pack)) {
					return finish("failed", "evaluation-error", evaluated.ErrorEnvelope)
				}
				return finish("interrupted", "", nil)
			}
			if len(evaluated.ErrorEnvelope) > 0 {
				return w, errWorkflowTransition
			}
			run.Result = evaluated.Result
			run.retainAudit(evaluated.Audit, evaluated.Signatures)
			return finish("completed", "", nil)
		}
		if plan.Next == nil || d.Acquire == nil {
			return finish("failed", "acquisition-failed", nil)
		}
		if _, exists := run.Input.Source.Sources[plan.Next.Name]; exists {
			return w, errWorkflowTransition
		}
		// The checkpoint already committed above contains every earlier answer.
		request := workflowAcquisition{execution, instanceID, run.Attempt, workflowOwnedInput(run.Input), *plan.Next}
		request.Next.Arguments = append(json.RawMessage(nil), plan.Next.Arguments...)
		value, acquireErr := d.Acquire(ctx, request)
		// A paged source's answer is its pages, each page's envelope in call
		// order (format 4.1.0), never beside a response or a snapshot.
		pages := make([]json.RawMessage, 0, len(value.Pages))
		pagesValid := true
		for _, page := range value.Pages {
			pages = append(pages, bytes.Clone(page))
			pagesValid = pagesValid && json.Valid(page)
		}
		if len(pages) == 0 {
			pages = nil
		}
		value = SourceValue{Response: bytes.Clone(value.Response), Snapshot: bytes.Clone(value.Snapshot), Pages: pages}
		// A callback may return a response alongside an error. Preserve any complete
		// JSON response before deciding whether the operation was interrupted.
		if len(value.Response) > 0 || len(value.Snapshot) > 0 || len(value.Pages) > 0 {
			if len(value.Response) > 0 && !json.Valid(value.Response) || len(value.Snapshot) > 0 && !json.Valid(value.Snapshot) || !pagesValid {
				return w, fmt.Errorf("source returned an unretainable response: %w", errWorkflowTransition)
			}
			run.Input.Source.Sources[plan.Next.Name] = value
			if err = checkpoint(); err != nil {
				return w, err
			}
		}
		if acquireErr != nil {
			if ctx.Err() != nil {
				return finish("cancelled", "", nil)
			}
			if errors.Is(acquireErr, errWorkflowAcquisitionUnavailable) {
				return finish("failed", "acquisition-failed", nil)
			}
			return finish("interrupted", "", nil)
		}
		if len(value.Response) == 0 && len(value.Snapshot) == 0 && len(value.Pages) == 0 {
			return finish("interrupted", "", nil)
		}
	}
	return w, errWorkflowTransition
}
