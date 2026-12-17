package dvaqueue

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDVAQueueObservations(t *testing.T) {
	const request = "20260101T123456Z-0123abcd"
	q := Query{Request: request, Profile: "commit", Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40), CommonDir: "/repo/.git"}
	show := map[string]any{
		"version": 2, "exit_code": 0, "request_id": request, "profile": "commit",
		"head": q.Head, "base": q.Base, "common_dir": q.CommonDir,
		"rel_path": ".", "root": "/repo", "top": "/repo",
		"binding": strings.Repeat("c", 64), "state": "pass", "attempts": 1,
		"receipt": "/state/ci/0123456789abcdef0123456789abcdef.json",
	}
	result := map[string]any{"version": 1, "request_id": request, "binding": show["binding"], "outcome": "succeeded", "attempt": 1, "attempt_id": "0123456789abcdef0123456789abcdef"}
	for _, tt := range []struct {
		name string
		edit func(map[string]any, map[string]any)
		want Result
		bad  bool
	}{
		{"verified success", func(s, r map[string]any) {}, Result{1, "satisfied"}, false},
		{"verified failure", func(s, r map[string]any) { s["state"], r["outcome"] = "fail", "failed" }, Result{1, "failed"}, false},
		{"pending first attempt", func(s, r map[string]any) { s["state"], s["attempts"] = "pending", 0 }, Result{1, "pending"}, false},
		{"running retry", func(s, r map[string]any) { s["state"], s["attempts"] = "running", 2 }, Result{3, "pending"}, false},
		{"other repository", func(s, r map[string]any) { s["common_dir"] = "/other/.git" }, Result{}, true},
		{"other revision", func(s, r map[string]any) { s["base"] = strings.Repeat("d", 40) }, Result{}, true},
		{"missing attempt", func(s, r map[string]any) { delete(s, "attempts") }, Result{}, true},
		{"old receipt", func(s, r map[string]any) { r["attempt"] = 2 }, Result{}, true},
		{"other binding", func(s, r map[string]any) { r["binding"] = strings.Repeat("d", 64) }, Result{}, true},
		{"other receipt", func(s, r map[string]any) { s["receipt"] = "/state/ci/other.json" }, Result{}, true},
		{"wrong outcome", func(s, r map[string]any) { r["outcome"] = "failed" }, Result{}, true},
		{"joined request", func(s, r map[string]any) { s["state"] = "unknown" }, Result{}, true},
		{"subproject", func(s, r map[string]any) { s["subproject"] = "child" }, Result{}, true},
		{"root differs", func(s, r map[string]any) { s["root"] = "/repo/child" }, Result{}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, r := map[string]any{}, map[string]any{}
			for k, v := range show {
				s[k] = v
			}
			for k, v := range result {
				r[k] = v
			}
			tt.edit(s, r)
			calls := 0
			lookup := func(_ context.Context, args ...string) ([]byte, error) {
				calls++
				if calls == 1 {
					if !reflect.DeepEqual(args, []string{"ci", "queue", "show", request, "--with-binding", "--json"}) {
						t.Fatalf("show argv %v", args)
					}
					return json.Marshal(s)
				}
				if !reflect.DeepEqual(args, []string{"ci", "queue", "result", request, "--json"}) {
					t.Fatalf("result argv %v", args)
				}
				return json.Marshal(r)
			}
			got, err := observe(context.Background(), q, lookup)
			if (err != nil) != tt.bad || got != tt.want {
				t.Fatalf("got %+v err=%v", got, err)
			}
			if (got.Status == "pending" || tt.bad && calls == 1) && calls != 1 {
				t.Fatalf("unexpected result call")
			}
		})
	}
}

func TestDVAQueueRejectsInvalidInputAndResponses(t *testing.T) {
	if ValidRequest("-x") || !ValidRequest("20260101T123456Z-0123abcd") {
		t.Fatal("request validation")
	}
	var dst map[string]any
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":1,"A":2}`, `{} {}`, `[]`, `{"a":`} {
		if decodeObject([]byte(raw), &dst) == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	var out boundedBuffer
	if _, err := out.Write(make([]byte, outputLimit+1)); err == nil {
		t.Fatal("accepted oversized output")
	}
	called := false
	_, err := observe(context.Background(), Query{Request: "--help"}, func(context.Context, ...string) ([]byte, error) { called = true; return nil, errors.New("unexpected") })
	if err == nil || called {
		t.Fatal("invalid request was executed")
	}
}

func TestDVAQueueSupersededNeverAdoptsReplacementResult(t *testing.T) {
	const old = "20260101T123456Z-0123abcd"
	const next = "20260101T123457Z-0123abcd"
	q := Query{Request: old, Profile: "commit", Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40), CommonDir: "/repo/.git"}
	for _, valid := range []bool{true, false} {
		calls := 0
		lookup := func(_ context.Context, args ...string) ([]byte, error) {
			calls++
			v := map[string]any{"version": 2, "exit_code": 0, "request_id": old, "profile": "commit", "head": q.Head, "base": q.Base, "common_dir": q.CommonDir, "rel_path": ".", "root": "/repo", "top": "/repo", "binding": strings.Repeat("c", 64), "state": "cancelled", "reason": "superseded", "superseded_by": next, "attempts": 0}
			if calls == 2 {
				v["request_id"], v["state"], v["head"] = next, "pass", strings.Repeat("d", 40)
				if !valid {
					v["common_dir"] = "/other/.git"
				}
			}
			return json.Marshal(v)
		}
		got, err := observe(context.Background(), q, lookup)
		var replacement *SupersededError
		if got != (Result{}) || !errors.As(err, &replacement) || replacement.Request != next || calls != 2 {
			t.Fatalf("got=%+v error=%v calls=%d", got, err, calls)
		}
		want := "unknown"
		if valid {
			want = "pass"
		}
		if replacement.State != want {
			t.Fatalf("state=%q want=%q", replacement.State, want)
		}
	}
}
