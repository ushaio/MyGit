package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"mygit/workflows"
)

type workflowTestTransport func(*http.Request) (*http.Response, error)

func (f workflowTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type workflowTestResponse struct {
	status int
	body   string
}
type workflowTestRequest struct {
	request *http.Request
	reply   chan workflowTestResponse
}

func workflowAsyncTest(t *testing.T) (*settings, func() workflowTestRequest, func()) {
	t.Helper()
	requests := make(chan workflowTestRequest, 10)
	inbox := make(chan func(), 10)
	client := &http.Client{Transport: workflowTestTransport(func(r *http.Request) (*http.Response, error) {
		pending := workflowTestRequest{request: r, reply: make(chan workflowTestResponse, 1)}
		requests <- pending
		select {
		case response := <-pending.reply:
			return &http.Response{StatusCode: response.status, Body: io.NopCloser(strings.NewReader(response.body)), Header: http.Header{}, Request: r}, nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})}
	previous := http.DefaultClient
	http.DefaultClient = client
	svc := workflows.NewWorkflowServiceWithTokenResolver(func(workflows.WorkflowTarget) (string, error) { return "test-token", nil })
	http.DefaultClient = previous
	s := &settings{flowSvc: svc, systemLanguage: "en"}
	s.repo.dispatch = func(fn func()) { inbox <- fn }
	s.flows = workflowsPanel{generation: 1, repoPath: "repo", target: workflows.WorkflowTarget{Platform: "github", Host: "github.com", Owner: "o", Repo: "r"}}
	s.overview.SelectedPath = "repo"
	next := func() workflowTestRequest {
		t.Helper()
		select {
		case r := <-requests:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("HTTP request did not start")
			return workflowTestRequest{}
		}
	}
	apply := func() {
		t.Helper()
		select {
		case fn := <-inbox:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("UI result did not arrive")
		}
	}
	return s, next, apply
}

func TestWorkflowRunRequestsCompleteOutOfOrder(t *testing.T) {
	s, next, apply := workflowAsyncTest(t)
	s.loadRuns(1)
	old := next()
	s.loadRuns(2)
	latest := next()
	latest.reply <- workflowTestResponse{200, `{"total_count":1,"workflow_runs":[{"id":22,"workflow_id":2,"status":"completed"}]}`}
	apply()
	old.reply <- workflowTestResponse{200, `{"total_count":1,"workflow_runs":[{"id":11,"workflow_id":1,"status":"completed"}]}`}
	apply()
	if s.flows.runsLoading || s.flows.workflowID != 2 || len(s.flows.runs) != 1 || s.flows.runs[0].ID != 22 {
		t.Fatalf("stale result won: %+v", s.flows)
	}
	s.loadRuns(2)
	old = next()
	s.flows = workflowsPanel{generation: 2, repoPath: "other", runsErr: "keep new state"}
	old.reply <- workflowTestResponse{500, `{"message":"old repository error"}`}
	apply()
	if s.flows.runsErr != "keep new state" {
		t.Fatal("old repository modified the new panel")
	}
}

func TestWorkflowJobReselectionRejectsOldResult(t *testing.T) {
	s, next, apply := workflowAsyncTest(t)
	s.flows.runID = 1
	s.loadJobs()
	old := next()
	s.flows.clearRun()
	s.flows.runID = 1
	s.loadJobs()
	latest := next()
	latest.reply <- workflowTestResponse{200, `{"total_count":1,"jobs":[{"id":102,"run_id":1,"name":"latest","status":"completed"}]}`}
	apply()
	old.reply <- workflowTestResponse{200, `{"total_count":1,"jobs":[{"id":101,"run_id":1,"name":"old","status":"queued"}]}`}
	apply()
	if s.flows.jobsLoading || len(s.flows.jobs.Jobs) != 1 || s.flows.jobs.Jobs[0].ID != 102 {
		t.Fatal("old job request replaced a reselected run")
	}
}

func TestWorkflowDispatchRejectsOldInputsAndDuplicateSubmit(t *testing.T) {
	s, next, apply := workflowAsyncTest(t)
	p := &s.flows
	p.dispatchOpen, p.dispatchRef = true, "main"
	p.dispatchWorkflow = workflows.Workflow{ID: 4, Path: ".github/workflows/ci.yml"}
	s.loadDispatchInputs()
	old := next()
	p.dispatchRef = "release"
	s.loadDispatchInputs()
	latest := next()
	if latest.request.URL.Query().Get("ref") != "release" {
		t.Fatal("parameters requested for wrong branch")
	}
	yaml := "on:\n  workflow_dispatch:\n    inputs:\n      channel:\n        type: string\n        default: stable\n"
	latest.reply <- workflowTestResponse{200, fmt.Sprintf(`{"encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte(yaml)))}
	apply()
	old.reply <- workflowTestResponse{404, `{"message":"not found"}`}
	apply()
	if p.dispatchLoadedRef != "release" || p.dispatchErr != "" || p.dispatchValues["channel"] != "stable" {
		t.Fatal("obsolete form result was applied")
	}
	s.submitDispatch()
	request := next()
	if request.request.Method != http.MethodPost {
		t.Fatal("did not dispatch")
	}
	s.submitDispatch()
	if !p.dispatchSubmitting {
		t.Fatal("submission is not locked")
	}
	request.reply <- workflowTestResponse{422, `{"message":"permission denied"}`}
	apply()
	if p.dispatchSubmitting || !p.dispatchOpen || p.dispatchErr == "" || p.dispatchValues["channel"] != "stable" {
		t.Fatal("failed submission did not preserve the editable form")
	}
}

func TestWorkflowLogsRetryClearsErrorAndDisplaysArchive(t *testing.T) {
	s, next, apply := workflowAsyncTest(t)
	s.flows.runID, s.flows.jobID = 1, 101
	s.flows.jobs = workflows.WorkflowJobs{Jobs: []workflows.WorkflowJob{{ID: 101, Status: "completed"}}}
	s.loadLogs(101)
	next().reply <- workflowTestResponse{500, `{"message":"temporarily unavailable"}`}
	apply()
	if s.flows.logErr[101] == "" {
		t.Fatal("log error was hidden")
	}
	s.loadLogs(101)
	if s.flows.logErr[101] != "" {
		t.Fatal("retry kept the old error")
	}
	next().reply <- workflowTestResponse{200, `{"id":101,"run_id":1,"run_attempt":1,"name":"build","steps":[{"number":1}]}`}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	step, err := writer.Create("build/1_Checkout.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(step, "checkout completed\n"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	next().reply <- workflowTestResponse{200, archive.String()}
	apply()
	logs := s.flows.logs[101]
	if s.flows.logLoading[101] || s.flows.logErr[101] != "" || len(logs.Steps) != 1 || logs.Steps[0].Content != "checkout completed\n" {
		t.Fatalf("retry did not display logs: %+v, %s", logs, s.flows.logErr[101])
	}
}
