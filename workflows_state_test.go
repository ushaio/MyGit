package main

import (
	"github.com/egoist/mygo/ui"
	"mygit/workflows"
	"testing"
)

func TestWorkflowRequestRejectsReplacedRepository(t *testing.T) {
	s := &settings{flows: workflowsPanel{repoPath: "a", generation: 1}}
	first := s.workflowRequest()
	if !first() {
		t.Fatal("current request was rejected")
	}
	s.flows = workflowsPanel{repoPath: "b", generation: 2}
	if first() {
		t.Fatal("old repository may overwrite new state")
	}
	s.flows = workflowsPanel{repoPath: "a", generation: 3}
	if first() {
		t.Fatal("returning to a repository revived an obsolete request")
	}
}

func TestWorkflowRefreshUpdatesExpandedRunAndJobs(t *testing.T) {
	s := canvasTestSettings()
	p := &s.flows
	p.jobID = 102
	p.jobs.Jobs[1].Status = "in_progress"
	p.logErr = map[int64]string{102: "logs not published"}
	run := p.run
	run.Conclusion = "failure"
	if !p.applyRuns(workflows.WorkflowRuns{Runs: []workflows.WorkflowRun{run}, Total: 1}) {
		t.Fatal("expanded run must refresh its jobs")
	}
	if p.run.Conclusion != "failure" || p.jobID != 102 {
		t.Fatal("refresh lost selection or left stale status")
	}
	jobs := p.jobs
	jobs.Jobs = append([]workflows.WorkflowJob(nil), jobs.Jobs...)
	jobs.Jobs[1].Status = "completed"
	p.applyJobs(jobs)
	if _, ok := p.logs[102]; ok {
		t.Fatal("running job's partial logs remained cached")
	}
	if p.logErr[102] != "" {
		t.Fatal("transient log failure survived job completion")
	}
	p.applyJobs(workflows.WorkflowJobs{Jobs: []workflows.WorkflowJob{{ID: 999, Name: "rerun"}}})
	if p.jobID != 0 {
		t.Fatal("rerun left a blank pane for a deleted job")
	}
	p.jobsLoading = true
	request := p.jobsRequest
	p.applyRuns(workflows.WorkflowRuns{})
	if p.runID != 0 || p.jobsLoading || p.jobsRequest == request {
		t.Fatal("filtered run left an active detail request")
	}
}

func TestWorkflowDispatchRequiresMatchingInputs(t *testing.T) {
	s := &settings{systemLanguage: "en", flows: workflowsPanel{dispatchOpen: true, dispatchRef: "release"}}
	if s.dispatchProblem() == "" {
		t.Fatal("unread form can submit")
	}
	s.flows.dispatchLoadedRef = "main"
	if s.dispatchProblem() == "" {
		t.Fatal("parameters from another branch can submit")
	}
	s.flows.dispatchLoadedRef = "release"
	if s.dispatchProblem() != "" {
		t.Fatal("zero-input workflow cannot submit")
	}
	s.flows.dispatchInputs = []workflows.WorkflowInput{{Name: "message", Required: true}}
	s.flows.dispatchValues = map[string]string{}
	if s.dispatchProblem() == "" {
		t.Fatal("missing required input can submit")
	}
	s.flows.dispatchValues["message"] = "release"
	if s.dispatchProblem() != "" {
		t.Fatal("valid form cannot submit")
	}
	s.flows.dispatchLoadedRef = ""
	page := ui.NewTester(s.workflowDispatchDialog, 720, 600)
	if err := page.Click(s.text("运行")); err != nil {
		t.Fatal(err)
	}
	if s.flows.dispatchSubmitting {
		t.Fatal("disabled run button submitted")
	}
}

func TestWorkflowStatusesDoNotClaimSuccess(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	ui.NewTester(func(c *ui.Context) {
		for _, conclusion := range []string{"neutral", "action_required", "stale", ""} {
			if flowStatusColor(c, "completed", conclusion) == c.Theme().Success {
				t.Errorf("%q rendered as success", conclusion)
			}
		}
		if flowStatusColor(c, "completed", "action_required") != c.Theme().Warning {
			t.Error("action required needs warning state")
		}
	}, 480, 320)
	if !flowRunActive(workflows.WorkflowRun{Status: "requested"}) {
		t.Fatal("requested runs must refresh")
	}
	if s.flowStatusText("completed", "neutral") != "Neutral" {
		t.Fatal("neutral conclusion lost")
	}
}
