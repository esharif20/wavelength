package activity

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// SchedulerTrigger runs the Cloud Scheduler job that posts ingest /tick
// (deploy/scheduler.sh), so a manual sweep is the same request with the
// same identity as the scheduled one, and finishes even after the api
// scales down. client must carry Google OAuth credentials with
// cloudscheduler.jobs.run on job; job is the full resource name.
func SchedulerTrigger(client *http.Client, job string) Trigger {
	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://cloudscheduler.googleapis.com/v1/"+job+":run", strings.NewReader("{}"))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return fmt.Errorf("scheduler run %s: %d %s", job, resp.StatusCode, b)
		}
		return nil
	}
}

// HTTPTrigger posts ingest /tick directly, for the local stack where there
// is no Cloud Scheduler. The tick runs for minutes, so the request is sent
// in the background, detached from the caller's request.
func HTTPTrigger(client *http.Client, ingestURL string) Trigger {
	return func(ctx context.Context) error {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, ingestURL+"/tick", nil)
			if err != nil {
				slog.Error("check-now", "err", err)
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				slog.Error("check-now tick", "err", err)
				return
			}
			resp.Body.Close()
			slog.Info("check-now tick done", "status", resp.StatusCode)
		}()
		return nil
	}
}
