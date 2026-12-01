package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/workflows"
)

func canvasTestSettings() *settings {
	s := &settings{systemLanguage: "en"}
	s.overview.SelectedPath = "/canvas-fixture"
	run := workflows.WorkflowRun{ID: 1, WorkflowID: 2, Number: 3, Title: "Canvas fixture", Status: "completed", Conclusion: "success"}
	s.flows = workflowsPanel{
		repoPath: "/canvas-fixture", target: workflows.WorkflowTarget{Platform: "github"},
		account: workflows.WorkflowAccount{Configured: true},
		runs:    []workflows.WorkflowRun{run}, run: run, runID: 1,
		jobs: workflows.WorkflowJobs{Jobs: []workflows.WorkflowJob{
			{ID: 101, Name: "prepare", Status: "completed", Conclusion: "success"},
			{ID: 102, Name: "test (linux)", Status: "completed", Conclusion: "success"},
			{ID: 103, Name: "test (windows)", Status: "completed", Conclusion: "failure"},
		}},
		graphs: map[int64]workflows.WorkflowGraph{1: {Nodes: []workflows.WorkflowGraphNode{
			{ID: "prepare", Name: "prepare"},
			{ID: "test", Name: "test", Needs: []string{"prepare"}},
		}}},
		logs: map[int64]workflows.WorkflowJobLogs{},
	}
	for _, job := range s.flows.jobs.Jobs {
		s.flows.logs[job.ID] = workflows.WorkflowJobLogs{Steps: []workflows.WorkflowStepLog{{Number: 1, Content: "Cached fixture output"}}}
	}
	return s
}

func TestWorkflowCanvasIsOnlyTaskEntry(t *testing.T) {
	s := canvasTestSettings()
	page := ui.NewTester(s.workflowSection, 760, 720)
	for _, job := range s.flows.jobs.Jobs {
		count := 0
		for _, text := range page.Texts() {
			if text == job.Name {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("job %q rendered %d times; want one canvas entry", job.Name, count)
		}
	}
	for _, job := range s.flows.jobs.Jobs {
		label := job.Name + " · " + s.flowStatusText(job.Status, job.Conclusion)
		if err := page.Click(label); err != nil {
			t.Fatal(err)
		}
		if s.flows.jobID != job.ID {
			t.Fatalf("selected %d, want %d", s.flows.jobID, job.ID)
		}
		if err := page.Click(s.text("关闭")); err != nil {
			t.Fatal(err)
		}
		if s.flows.jobID != 0 {
			t.Fatal("closing logs did not restore the canvas")
		}
	}
}

func TestWorkflowCanvasKeyboardAndScroll(t *testing.T) {
	s := canvasTestSettings()
	s.flows.jobs.Jobs = s.flows.jobs.Jobs[:1]
	for i := 0; i < 14; i++ {
		job := workflows.WorkflowJob{ID: int64(200 + i), Name: fmt.Sprintf("test (platform-%02d)", i), Status: "completed", Conclusion: "success"}
		s.flows.jobs.Jobs = append(s.flows.jobs.Jobs, job)
		s.flows.logs[job.ID] = workflows.WorkflowJobLogs{}
	}
	page := ui.NewTester(func(c *ui.Context) {
		s.workflowGraphCanvas(c, s.flows.graphs[1], s.flows.jobs.Jobs, s.flows.jobID)
	}, 320, 380)
	for _, job := range s.flows.jobs.Jobs {
		page.Key(0, ui.KeyTab)
		label := job.Name + " · " + s.flowStatusText(job.Status, job.Conclusion)
		if !page.Focused(label) {
			t.Fatalf("Tab did not reach %q", label)
		}
		r, found := page.Find(label)
		if !found || r.X < -1 || r.Y < -1 || r.X+r.W > 321 || r.Y+r.H > 321 {
			t.Fatalf("focused node not scrolled into viewport: %q %+v", label, r)
		}
		page.Key(0, ui.KeyEnter)
		if s.flows.jobID != job.ID {
			t.Fatalf("Enter selected %d, want %d", s.flows.jobID, job.ID)
		}
	}
}

func TestWorkflowLogPaneAdaptsToContentWidth(t *testing.T) {
	s := canvasTestSettings()
	s.flows.jobID = 101
	page := ui.NewTester(s.workflowSection, 760, 720)
	check := func(stacked bool) {
		t.Helper()
		r, ok := page.Find(s.text("调整任务详情大小"))
		if !ok {
			t.Fatal("missing accessible split divider")
		}
		if stacked && (r.H > 2 || r.W < 700) {
			t.Fatalf("narrow pane not stacked: %+v", r)
		}
		if !stacked && (r.W > 2 || r.H < 700) {
			t.Fatalf("wide pane not side by side: %+v", r)
		}
	}
	check(true)
	page.SetSize(1280, 720)
	check(false)
	page.SetSize(760, 720)
	check(true)
}

func TestWorkflowCanvasFailureStillAllowsJobSelection(t *testing.T) {
	s := canvasTestSettings()
	s.flows.graphs = nil
	s.flows.graphErr = map[int64]string{1: "YAML unavailable"}
	page := ui.NewTester(s.workflowSection, 760, 720)
	if !page.HasText("YAML unavailable") {
		t.Fatal("graph failure hidden")
	}
	if err := page.Click("prepare · " + s.flowStatusText("completed", "success")); err != nil {
		t.Fatal(err)
	}
	if s.flows.jobID != 101 {
		t.Fatal("fallback canvas cannot open logs")
	}
}

func TestWorkflowCanvasLoadingErrorAndEmptyStates(t *testing.T) {
	for _, state := range []string{"loading", "error", "empty"} {
		t.Run(state, func(t *testing.T) {
			s := canvasTestSettings()
			s.flows.graphs = nil
			s.flows.jobs.Jobs = nil
			want := s.text("该运行没有任务。")
			switch state {
			case "loading":
				s.flows.jobsLoading = true
				want = s.text("正在读取任务依赖…")
			case "error":
				s.flows.jobsErr = "fixture job error"
				want = "fixture job error"
			}
			page := ui.NewTester(s.workflowSection, 760, 720)
			if !page.HasText(want) {
				t.Fatalf("missing %s state: want %q", state, want)
			}
			if state != "empty" && page.HasText(s.text("该运行没有任务。")) {
				t.Fatal("loading/error mislabeled as empty")
			}
		})
	}
}
