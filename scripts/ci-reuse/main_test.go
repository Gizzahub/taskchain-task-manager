package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Drive the same list and job lookups as the workflow without network or sleeps.
func simulate(snapshots [][]run, waits int, jobs jobList) int64 {
	return lookup(2, 12, strings.Repeat("a", 40), func(path string, dst any) bool {
		switch v := dst.(type) {
		case *runList:
			if len(snapshots) == 0 || !strings.HasPrefix(path, "workflows/check.yml/runs?") {
				return false
			}
			v.Runs = snapshots[0]
			v.Total = len(v.Runs)
			snapshots = snapshots[1:]
		case *jobList:
			if path != "runs/10/attempts/1/jobs" {
				return false
			}
			*v = jobs
		case *artifactList:
			if path != "runs/10/artifacts?per_page=100" {
				return false
			}
			*v = artifactList{Total: 1, Artifacts: []artifact{{Name: "go-tests-" + strings.Repeat("a", 40) + "-1", Size: 256, Expired: new(bool)}}}
		default:
			return false
		}
		return true
	}, func() bool {
		waits--
		return waits >= 0
	})
}

func passingJobs() jobList {
	return jobList{Total: 1, Jobs: []job{{
		Run: 10, Attempt: 1, SHA: strings.Repeat("a", 40), Name: "check", Status: "completed", Conclusion: "success",
		Steps: []step{
			{Name: "Run dva ci full", Status: "completed", Conclusion: "success"},
			{Name: "Upload Go test results", Status: "completed", Conclusion: "success"},
		},
	}}}
}

func TestCandidate(t *testing.T) {
	sha := strings.Repeat("a", 40)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	base := run{ID: 10, Workflow: 3, Attempt: 1, SHA: sha, Branch: "dev/example", Repository: repository{2}, HeadRepository: repository{2}, Event: "push", Path: ".github/workflows/check.yml", Status: "completed", Conclusion: "success", Created: now.Add(-time.Minute), Updated: now}
	current := base
	current.ID, current.Branch, current.Created = 12, "develop", now.Add(time.Minute)
	current.Status, current.Conclusion = "in_progress", ""
	prior := func(runs ...run) int64 {
		return simulate([][]run{runs, runs}, 0, passingJobs())
	}
	if got := prior(current, base); got != 10 {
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
		if prior(current, r) != 0 {
			t.Errorf("accepted %s", name)
		}
	}
	failed := base
	failed.ID, failed.Conclusion = 11, "failure"
	if prior(failed, base, current) != 0 {
		t.Error("ignored newer failure")
	}
	if prior(base) != 0 {
		t.Error("missing current run")
	}
	current.Attempt++
	if prior(base, current) != 0 {
		t.Error("rerun must execute full")
	}
}

func TestFullStepEvidence(t *testing.T) {
	var r run
	var j job
	if err := json.Unmarshal([]byte(`{"id":10,"run_attempt":2,"head_sha":"abc"}`), &r); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"run_id":10,"run_attempt":2,"head_sha":"abc","name":"check","status":"completed","conclusion":"success","steps":[{"name":"Run dva ci full","status":"completed","conclusion":"success"},{"name":"Upload Go test results","status":"completed","conclusion":"success"}]}`), &j); err != nil {
		t.Fatal(err)
	}
	if !ranFull(r, []job{j}) {
		t.Fatal("successful full step not recognized")
	}
	if ranFull(r, nil) || ranFull(r, []job{j, j}) {
		t.Fatal("unexpected job set")
	}
	for name, change := range map[string]func(*job){
		"run":            func(j *job) { j.Run++ },
		"attempt":        func(j *job) { j.Attempt-- },
		"revision":       func(j *job) { j.SHA = "def" },
		"job":            func(j *job) { j.Name = "other" },
		"failed":         func(j *job) { j.Conclusion = "failure" },
		"missing upload": func(j *job) { j.Steps = j.Steps[:1] },
		"skipped upload": func(j *job) { j.Steps[1].Conclusion = "skipped" },
		"no steps":       func(j *job) { j.Steps = nil },
		"only focused":   func(j *job) { j.Steps[0].Name = "Run dva ci dev" },
		"skipped":        func(j *job) { j.Steps[0].Conclusion = "skipped" },
		"unfinished":     func(j *job) { j.Steps[0].Status = "in_progress" },
	} {
		copy := j
		copy.Steps = append([]step(nil), j.Steps...)
		change(&copy)
		if ranFull(r, []job{copy}) {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestObserveTaskPush(t *testing.T) {
	now := time.Unix(1000, 0)
	r := run{ID: 10, Workflow: 3, Attempt: 1, SHA: strings.Repeat("a", 40), Branch: "dev/example", Repository: repository{2}, HeadRepository: repository{2}, Event: "push", Path: ".github/workflows/check.yml", Status: "queued", Created: now}
	current := r
	current.ID, current.Branch, current.Created = 12, "develop", now.Add(time.Minute)
	pair := func(x run) []run { return []run{current, x} }
	queued := pair(r)
	r.Status = "in_progress"
	running := pair(r)
	r.Status, r.Conclusion, r.Updated = "completed", "success", now.Add(2*time.Minute)
	done := pair(r)
	jobs := passingJobs()
	if got := simulate([][]run{queued, running, done, done}, 2, jobs); got != 10 {
		t.Fatalf("expected joined run 10, got %d", got)
	}
	for name, mutate := range map[string]func(*run){
		"failure":            func(x *run) { x.Conclusion = "failure" },
		"cancelled":          func(x *run) { x.Conclusion = "cancelled" },
		"retry":              func(x *run) { x.Attempt++ },
		"changed branch":     func(x *run) { x.Branch = "dev/other" },
		"changed workflow":   func(x *run) { x.Workflow++ },
		"changed sha":        func(x *run) { x.SHA = strings.Repeat("b", 40) },
		"fork":               func(x *run) { x.HeadRepository.ID++ },
		"newer producer":     func(x *run) { x.ID++ },
		"ambiguous creation": func(x *run) { x.Created = current.Created },
	} {
		x := r
		mutate(&x)
		changed := pair(x)
		for _, seq := range [][][]run{{running, changed, changed}, {running, done, changed}} {
			if simulate(seq, 1, jobs) != 0 {
				t.Errorf("accepted %s", name)
			}
		}
	}
	if simulate([][]run{running, done, done}, 0, jobs) != 0 || simulate([][]run{running}, 1, jobs) != 0 || simulate([][]run{running, done}, 1, jobs) != 0 {
		t.Fatal("accepted timeout or missing lookup")
	}
	jobs.Jobs[0].Steps[0].Conclusion = "skipped"
	if simulate([][]run{running, done, done}, 1, jobs) != 0 {
		t.Fatal("accepted chained reuse")
	}
}

func TestReportMustMatchAttempt(t *testing.T) {
	r := run{SHA: "abc", Attempt: 2}
	var files artifactList
	if err := json.Unmarshal([]byte(`{"total_count":2,"artifacts":[{"name":"go-tests-abc-1","expired":false,"size_in_bytes":90},{"name":"go-tests-abc-2","expired":false,"size_in_bytes":123}]}`), &files); err != nil || !hasReport(r, files) {
		t.Fatalf("expected current report: %+v %v", files, err)
	}
	expired := true
	for name, change := range map[string]func(*artifactList){
		"no report":      func(f *artifactList) { *f = artifactList{} },
		"wrong commit":   func(f *artifactList) { f.Artifacts[1].Name = "go-tests-def-2" },
		"prior attempt":  func(f *artifactList) { f.Artifacts[1].Name = "go-tests-abc-1" },
		"ambiguous":      func(f *artifactList) { f.Artifacts[0] = f.Artifacts[1] },
		"expired":        func(f *artifactList) { f.Artifacts[1].Expired = &expired },
		"missing expiry": func(f *artifactList) { f.Artifacts[1].Expired = nil },
		"empty":          func(f *artifactList) { f.Artifacts[1].Size = 0 },
		"partial page":   func(f *artifactList) { f.Total++ },
	} {
		copy := files
		copy.Artifacts = append([]artifact(nil), files.Artifacts...)
		change(&copy)
		if hasReport(r, copy) {
			t.Errorf("accepted %s", name)
		}
	}
}
