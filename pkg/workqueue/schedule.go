//go:build !js && !wasm

package workqueue

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// Scheduled queue workers (`gh aw work-queue step schedule`): a scheduled run of a queue
// worker submits Work for that worker instead of running the agent.

// scheduledTask is the Work one scheduled run submits for its own worker;
// graph_id binds the run, so re-running it resubmits the same Work ID.
func scheduledTask(worker, pool, runID, schedule string) object {
	return object{
		"graph_id":       "schedule:" + worker + ":" + runID,
		"node_key":       "root",
		"pool":           pool,
		"worker_profile": worker,
		"payload":        object{"plan": "Run this workflow's scheduled mission as written in its instructions.", "trigger": "schedule", "schedule": schedule, "scheduled_run_id": runID},
	}
}

// submittedByEarlierAttempt reports whether an earlier attempt of this run
// already submitted its Work: a checkpoint can drop settled Work, so the
// stable Work ID alone does not stop a rerun from running the mission again.
func submittedByEarlierAttempt(ctx context.Context, runtime *Runtime, client GitHub) (bool, error) {
	attempts, err := strconv.ParseFloat(jsParseInt(runtime.Getenv("GITHUB_RUN_ATTEMPT")), 64)
	if err != nil {
		return false, nil
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return false, err
	}
	for attempt := 1; float64(attempt) < attempts; attempt++ {
		var data struct {
			Jobs *[]struct {
				Name       any `json:"name"`
				Conclusion any `json:"conclusion"`
			} `json:"jobs"`
		}
		path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions/runs/" + url.PathEscape(contextRunID(runtime)) + "/attempts/" + strconv.Itoa(attempt) + "/jobs?per_page=100"
		if _, err := RESTJSON(ctx, client, http.MethodGet, path, nil, &data); err != nil {
			return false, err
		}
		if data.Jobs == nil {
			//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript TypeError, pinned by goldens.
			return false, errors.New("Cannot read properties of undefined (reading 'some')")
		}
		for _, job := range *data.Jobs {
			if job.Name == "work_queue_schedule" && job.Conclusion == "success" {
				return true, nil
			}
		}
	}
	return false, nil
}

// runScheduleStep is the entry point of a compiled work_queue_schedule job.
// Queue errors (pending limit, unapproved profile, missing policy) fail the step.
func runScheduleStep(ctx context.Context, runtime *Runtime) error {
	worker, pool := runtime.Getenv("GH_AW_WORKFLOW_ID"), runtime.Getenv("GH_AW_WORK_QUEUE_SCHEDULE_POOL")
	if worker == "" || pool == "" {
		return queueError("schedule_invalid", "GH_AW_WORKFLOW_ID or GH_AW_WORK_QUEUE_SCHEDULE_POOL is missing; recompile the workflow")
	}
	payload, err := runtime.Event()
	if err != nil {
		return err
	}
	schedule, present := payload["schedule"]
	runID := contextRunID(runtime)
	task := scheduledTask(worker, pool, runID, jsStringValue(schedule, present))
	if controlStagedMode(runtime.Env, nil) {
		runtime.Info("Work queue schedule: staged mode; Work for " + worker + " not submitted")
		return nil
	}
	client, err := runtime.GitHub(TokenQueue)
	if err != nil {
		return err
	}
	earlier, err := submittedByEarlierAttempt(ctx, runtime, client)
	if err != nil {
		return err
	}
	if earlier {
		runtime.Info("Work queue schedule: an earlier attempt of run " + runID + " already submitted Work for " + worker + "; not submitting again")
		return nil
	}
	backoff, err := ParseBackoffConfig(runtime.Getenv("GH_AW_WORK_QUEUE_BACKOFF"))
	if err != nil {
		return err
	}
	if backoff != nil && !producerBackoff(ctx, runtime, *backoff).Produce {
		return nil
	}
	added, err := addTasks(ctx, runtime, payload, nil, []any{task})
	if err != nil {
		return err
	}
	workID := added.WorkIDs[0]
	if err := runtime.SetOutput("work_id", workID); err != nil {
		return err
	}
	runtime.Info("Work queue schedule: submitted Work " + workID + " for " + worker + " to pool " + pool)
	return nil
}
