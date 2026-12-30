// Command ci-reuse prints a prior full run ID only when GitHub confirms the
// exact candidate already passed this workflow on a task branch.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type repository struct{ ID int64 }
type run struct {
	ID                              int64
	Workflow                        int64  `json:"workflow_id"`
	Attempt                         int    `json:"run_attempt"`
	SHA                             string `json:"head_sha"`
	Branch                          string `json:"head_branch"`
	Repository                      repository
	HeadRepository                  repository `json:"head_repository"`
	Event, Path, Status, Conclusion string
	Created                         time.Time `json:"created_at"`
	Updated                         time.Time `json:"updated_at"`
}
type step struct{ Name, Status, Conclusion string }
type job struct {
	Run                      int64  `json:"run_id"`
	Attempt                  int    `json:"run_attempt"`
	SHA                      string `json:"head_sha"`
	Name, Status, Conclusion string
	Steps                    []step
}

func selectPair(runs []run, repoID, currentID int64, sha string) (run, run, bool) {
	var current, prior run
	for _, r := range runs {
		if r.ID <= 0 || r.Workflow <= 0 || r.Repository.ID != repoID || r.HeadRepository.ID != repoID || r.SHA != sha || r.Event != "push" || r.Path != ".github/workflows/check.yml" {
			continue
		}
		if r.ID == currentID && r.Branch == "develop" {
			current = r
		} else if strings.HasPrefix(r.Branch, "dev/") && r.ID > prior.ID {
			prior = r
		}
	}
	// Never fall back to an older green run after a more recent failed attempt.
	return current, prior, repoID > 0 && currentID > 0 && len(sha) == 40 && current.ID == currentID &&
		current.Attempt == 1 && prior.ID > 0 && prior.ID < current.ID && prior.Workflow == current.Workflow &&
		prior.Attempt > 0 && !prior.Created.IsZero() && prior.Created.Before(current.Created)
}

func active(r run) bool {
	return r.Attempt == 1 && r.Conclusion == "" && (r.Status == "queued" || r.Status == "in_progress")
}

func successful(r run) bool {
	return r.Status == "completed" && r.Conclusion == "success" && !r.Updated.Before(r.Created)
}

type runList struct {
	Total int   `json:"total_count"`
	Runs  []run `json:"workflow_runs"`
}

type jobList struct {
	Total int `json:"total_count"`
	Jobs  []job
}

type artifact struct {
	Name    string
	Size    int64 `json:"size_in_bytes"`
	Expired *bool
}

type artifactList struct {
	Total     int `json:"total_count"`
	Artifacts []artifact
}

func hasReport(r run, list artifactList) bool {
	if list.Total != len(list.Artifacts) {
		return false
	}
	want := fmt.Sprintf("go-tests-%s-%d", r.SHA, r.Attempt)
	found := false
	for _, a := range list.Artifacts {
		if a.Name == want {
			if found || a.Size <= 0 || a.Expired == nil || *a.Expired {
				return false
			}
			found = true
		}
	}
	return found
}

// Observe a single producer. A new run or attempt can never inherit the
// evidence (or the waiting window) of the one we started watching.
func lookup(repoID, currentID int64, sha string, api func(string, any) bool, wait func() bool) int64 {
	read := func() (run, run, bool) {
		var list runList
		if !api("workflows/check.yml/runs?event=push&per_page=100&head_sha="+sha, &list) || list.Total != len(list.Runs) {
			return run{}, run{}, false
		}
		return selectPair(list.Runs, repoID, currentID, sha)
	}
	current, prior, ok := read()
	if !ok || !(active(prior) || successful(prior) && !prior.Updated.After(current.Created)) {
		return 0
	}
	refresh := func() (run, bool) {
		c, r, ok := read()
		return r, ok && c.Created.Equal(current.Created) && r.ID == prior.ID && r.Attempt == prior.Attempt &&
			r.Workflow == prior.Workflow && r.Branch == prior.Branch && r.Created.Equal(prior.Created)
	}
	for active(prior) {
		if !wait() {
			return 0
		}
		next, valid := refresh()
		if !valid {
			return 0
		}
		prior = next
	}
	var result jobList
	if !successful(prior) || !api(fmt.Sprintf("runs/%d/attempts/%d/jobs", prior.ID, prior.Attempt), &result) ||
		result.Total != 1 || !ranFull(prior, result.Jobs) {
		return 0
	}
	var files artifactList
	if !api(fmt.Sprintf("runs/%d/artifacts?per_page=100", prior.ID), &files) || !hasReport(prior, files) {
		return 0
	}
	// A retry can start between reading the run and reading its old jobs.
	if latest, valid := refresh(); !valid || !successful(latest) || !latest.Updated.Equal(prior.Updated) {
		return 0
	}
	return prior.ID
}

func ranFull(r run, jobs []job) bool {
	if len(jobs) != 1 {
		return false
	}
	j := jobs[0]
	if j.Name != "check" || j.Run != r.ID || j.Attempt != r.Attempt || j.SHA != r.SHA || j.Status != "completed" || j.Conclusion != "success" {
		return false
	}
	var full, uploaded bool
	for _, s := range j.Steps {
		if s.Name != "Run dva ci full" && s.Name != "Upload Go test results" {
			continue
		}
		if s.Status != "completed" || s.Conclusion != "success" {
			return false
		}
		if s.Name == "Run dva ci full" {
			full = true
		} else {
			uploaded = true
		}
	}
	return full && uploaded
}

func main() {
	repoID, _ := strconv.ParseInt(os.Getenv("GITHUB_REPOSITORY_ID"), 10, 64)
	currentID, _ := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	sha := os.Getenv("GITHUB_SHA")
	if os.Getenv("GITHUB_EVENT_NAME") != "push" || os.Getenv("GITHUB_REF") != "refs/heads/develop" || os.Getenv("GITHUB_RUN_ATTEMPT") != "1" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	api := func(path string, dst any) bool {
		request, stop := context.WithTimeout(ctx, 20*time.Second)
		defer stop()
		data, err := exec.CommandContext(request, "gh", "api", "repos/{owner}/{repo}/actions/"+path).Output()
		return err == nil && json.Unmarshal(data, dst) == nil && request.Err() == nil
	}
	wait := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(30 * time.Second):
			return true
		}
	}
	if id := lookup(repoID, currentID, sha, api, wait); id != 0 {
		fmt.Println(id)
	}
}
