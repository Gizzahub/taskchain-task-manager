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

func candidate(runs []run, repoID, currentID int64, sha string) (run, bool) {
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
	return prior, repoID > 0 && currentID > 0 && len(sha) == 40 && current.ID == currentID &&
		current.Attempt == 1 && prior.ID > 0 && prior.ID < current.ID && prior.Workflow == current.Workflow &&
		prior.Attempt > 0 && prior.Status == "completed" && prior.Conclusion == "success" &&
		!prior.Updated.IsZero() && !current.Created.Before(prior.Updated)
}

func ranFull(r run, jobs []job) bool {
	if len(jobs) != 1 {
		return false
	}
	j := jobs[0]
	if j.Name != "check" || j.Run != r.ID || j.Attempt != r.Attempt || j.SHA != r.SHA || j.Status != "completed" || j.Conclusion != "success" {
		return false
	}
	for _, s := range j.Steps {
		if s.Name == "Run dva ci full" {
			return s.Status == "completed" && s.Conclusion == "success"
		}
	}
	return false
}

func main() {
	repoID, _ := strconv.ParseInt(os.Getenv("GITHUB_REPOSITORY_ID"), 10, 64)
	currentID, _ := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	sha := os.Getenv("GITHUB_SHA")
	if os.Getenv("GITHUB_EVENT_NAME") != "push" || os.Getenv("GITHUB_REF") != "refs/heads/develop" || os.Getenv("GITHUB_RUN_ATTEMPT") != "1" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	api := func(path string, dst any) bool {
		data, err := exec.CommandContext(ctx, "gh", "api", "repos/{owner}/{repo}/actions/"+path).Output()
		return err == nil && json.Unmarshal(data, dst) == nil
	}
	var list struct {
		Runs []run `json:"workflow_runs"`
	}
	if !api("workflows/check.yml/runs?event=push&head_sha="+sha, &list) {
		return
	}
	r, ok := candidate(list.Runs, repoID, currentID, sha)
	if !ok {
		return
	}
	var result struct{ Jobs []job }
	if api(fmt.Sprintf("runs/%d/attempts/%d/jobs", r.ID, r.Attempt), &result) && ranFull(r, result.Jobs) {
		fmt.Println(r.ID)
	}
}
