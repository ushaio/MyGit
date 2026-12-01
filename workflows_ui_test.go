package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/workflows"
)

// TestAISettingsRenders opens the Settings dialog on the AI category, so the
// AI fields (endpoint, key, model, prompt) build without a real window.
func TestAISettingsRenders(t *testing.T) {
	s := &settings{systemLanguage: "zh-CN", open: true}
	s.view = components.SettingsState{Category: "ai"}
	if page := ui.NewTester(s.render, 1000, 760); page == nil {
		t.Fatal("no page")
	}
}

// TestWorkflowsSectionRenders drives the Workflows section through a headless
// frame with a configured account, one workflow, one run and its jobs, so a
// layout or state bug fails here instead of in the window.
func TestWorkflowsSectionRenders(t *testing.T) {
	s := &settings{systemLanguage: "en"}
	s.overview.SelectedPath = "/repo"
	s.flows = workflowsPanel{
		repoPath: "/repo",
		target:   workflows.WorkflowTarget{Platform: "github", Host: "github.com", Owner: "o", Repo: "r", WebURL: "https://github.com/o/r"},
		account:  workflows.WorkflowAccount{Platform: "github", Host: "github.com", Configured: true, Account: "me"},
		workflows: []workflows.Workflow{
			{ID: 1, Name: "CI", Path: ".github/workflows/ci.yml", State: "active", HTMLURL: "https://github.com/o/r/actions/workflows/ci.yml"},
		},
		workflowID: 1,
		runs: []workflows.WorkflowRun{
			{ID: 10, WorkflowID: 1, Number: 3, Title: "feat: something", Status: "completed", Conclusion: "success", Branch: "main", Event: "push", HeadSHA: "abcdef123456", CreatedAt: "2026-11-11T01:00:00Z", HTMLURL: "https://github.com/o/r/actions/runs/10"},
		},
		logs:       map[int64]workflows.WorkflowJobLogs{},
		logErr:     map[int64]string{},
		logLoading: map[int64]bool{},
	}
	page := ui.NewTester(s.workflowSection, 1280, 820)
	if page == nil {
		t.Fatal("no page")
	}

	// Select the run and show its jobs and one job's steps.
	run := s.flows.runs[0]
	s.flows.runID = run.ID
	s.flows.run = run
	s.flows.jobID = 100
	s.flows.jobs = workflows.WorkflowJobs{Jobs: []workflows.WorkflowJob{
		{ID: 100, RunID: 10, Name: "build", Status: "completed", Conclusion: "success", StartedAt: "2026-11-11T01:00:00Z", CompletedAt: "2026-11-11T01:02:00Z", Steps: []workflows.WorkflowStep{
			{Number: 1, Name: "checkout", Status: "completed", Conclusion: "success"},
		}},
	}}
	s.flows.logs[100] = workflows.WorkflowJobLogs{Steps: []workflows.WorkflowStepLog{
		{Number: 1, Content: "line one\nline two\n"},
	}}
	_ = ui.NewTester(s.workflowSection, 1280, 820)
}
