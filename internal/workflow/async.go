package workflow

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// AsyncJobState describes the lifecycle of a long-running remote generation/render job
// (e.g. Kling/Jimeng/Vidu/Runway video generation, cloud rendering).
type AsyncJobState struct {
	JobID       string         `json:"jobId"`
	Status      string         `json:"status"` // "pending" | "running" | "succeeded" | "failed"
	ProgressPct int            `json:"progressPct,omitempty"`
	ResultURL   string         `json:"resultUrl,omitempty"`
	LocalPath   string         `json:"localPath,omitempty"`
	Error       string         `json:"error,omitempty"`
	Meta        map[string]any `json:"meta,omitempty"`
}

// AsyncPollOptions configures interval, timeout, and progress reporting for PollAsyncJob.
type AsyncPollOptions struct {
	Interval   time.Duration
	MaxWait    time.Duration
	OnProgress func(AsyncJobState)
}

// PollAsyncJob polls pollFn until Status is "succeeded" or "failed", ctx cancels, or MaxWait expires.
func PollAsyncJob(ctx context.Context, opts AsyncPollOptions, pollFn func(context.Context) (AsyncJobState, error)) (AsyncJobState, error) {
	if pollFn == nil {
		return AsyncJobState{}, errors.New("async poll function is nil")
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 3 * time.Second
	}
	maxWait := opts.MaxWait
	if maxWait <= 0 {
		maxWait = 10 * time.Minute
	}
	pctx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()

	var last AsyncJobState
	for {
		st, err := pollFn(pctx)
		if err != nil {
			return st, err
		}
		last = st
		if opts.OnProgress != nil {
			opts.OnProgress(st)
		}
		switch st.Status {
		case "succeeded", "done", "completed":
			st.Status = "succeeded"
			return st, nil
		case "failed", "error", "canceled":
			if st.Error != "" {
				return st, fmt.Errorf("async job %s failed: %s", st.JobID, st.Error)
			}
			return st, fmt.Errorf("async job %s ended with status %q", st.JobID, st.Status)
		}

		timer := time.NewTimer(interval)
		select {
		case <-pctx.Done():
			timer.Stop()
			return last, fmt.Errorf("async job %s polling stopped: %w", last.JobID, pctx.Err())
		case <-timer.C:
		}
	}
}
