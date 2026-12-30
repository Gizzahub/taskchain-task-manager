package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCandidate(t *testing.T) {
	sha := strings.Repeat("a", 40)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	base := run{ID: 10, Workflow: 3, Attempt: 1, SHA: sha, Branch: "dev/example", Repository: repository{2}, HeadRepository: repository{2}, Event: "push", Path: ".github/workflows/check.yml", Status: "completed", Conclusion: "success", Updated: now}
	current := base
	current.ID, current.Branch, current.Created = 12, "develop", now.Add(time.Minute)
	current.Status, current.Conclusion = "in_progress", ""
	if got, ok := candidate([]run{current, base}, 2, 12, sha); !ok || got.ID != 10 {
		t.Fatalf("missing prior run: %+v", got)
	}
	for name, change := range map[string]func(*run){
		"fork":               func(r *run) { r.HeadRepository.ID = 4 },
		"repository":         func(r *run) { r.Repository.ID = 4 },
		"workflow":           func(r *run) { r.Workflow++ },
		"path":               func(r *run) { r.Path = "other.yml" },
		"different revision": func(r *run) { r.SHA = strings.Repeat("b", 40) },
		"pull request":       func(r *run) { r.Event = "pull_request" },
		"previous reuse":     func(r *run) { r.Branch = "develop" },
		"cancelled":          func(r *run) { r.Conclusion = "cancelled" },
		"pending":            func(r *run) { r.Status = "in_progress" },
		"late":               func(r *run) { r.Updated = current.Created.Add(time.Second) },
		"missing attempt":    func(r *run) { r.Attempt = 0 },
	} {
		r := base
		change(&r)
		if _, ok := candidate([]run{current, r}, 2, 12, sha); ok {
			t.Errorf("accepted %s", name)
		}
	}
	failed := base
	failed.ID, failed.Conclusion = 11, "failure"
	if _, ok := candidate([]run{failed, base, current}, 2, 12, sha); ok {
		t.Error("ignored newer failure")
	}
	if _, ok := candidate([]run{base}, 2, 12, sha); ok {
		t.Error("missing current run")
	}
	current.Attempt++
	if _, ok := candidate([]run{base, current}, 2, 12, sha); ok {
		t.Error("rerun must execute full")
	}
}

func TestFullStepEvidence(t *testing.T) {
	var r run
	var j job
	if err := json.Unmarshal([]byte(`{"id":10,"run_attempt":2,"head_sha":"abc"}`), &r); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"run_id":10,"run_attempt":2,"head_sha":"abc","name":"check","status":"completed","conclusion":"success","steps":[{"name":"Run dva ci full","status":"completed","conclusion":"success"}]}`), &j); err != nil {
		t.Fatal(err)
	}
	if !ranFull(r, []job{j}) {
		t.Fatal("successful full step not recognized")
	}
	if ranFull(r, nil) || ranFull(r, []job{j, j}) {
		t.Fatal("unexpected job set")
	}
	for name, change := range map[string]func(*job){
		"run":          func(j *job) { j.Run++ },
		"attempt":      func(j *job) { j.Attempt-- },
		"revision":     func(j *job) { j.SHA = "def" },
		"job":          func(j *job) { j.Name = "other" },
		"failed":       func(j *job) { j.Conclusion = "failure" },
		"no steps":     func(j *job) { j.Steps = nil },
		"only focused": func(j *job) { j.Steps[0].Name = "Run dva ci dev" },
		"skipped":      func(j *job) { j.Steps[0].Conclusion = "skipped" },
		"unfinished":   func(j *job) { j.Steps[0].Status = "in_progress" },
	} {
		copy := j
		copy.Steps = append([]step(nil), j.Steps...)
		change(&copy)
		if ranFull(r, []job{copy}) {
			t.Errorf("accepted %s", name)
		}
	}
}
