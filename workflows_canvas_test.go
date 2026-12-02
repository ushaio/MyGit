package main

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"mygit/workflows"
)

func TestWorkflowCanvasFitsRunPane(t *testing.T) {
	s := canvasTestSettings()
	graph := s.flows.graphs[1]
	last := "test"
	for i := range 4 {
		name := fmt.Sprintf("stage-%d", i)
		graph.Nodes = append(graph.Nodes, workflows.WorkflowGraphNode{ID: name, Needs: []string{last}})
		s.flows.jobs.Jobs = append(s.flows.jobs.Jobs, workflows.WorkflowJob{
			ID: int64(200 + i), Name: name, Status: "completed", Conclusion: "success",
		})
		last = name
	}
	s.flows.graphs[1] = graph
	page := ui.NewTester(s.workflowSection, 1240, 700)
	check := func() float32 {
		t.Helper()
		view, _ := page.Find(s.text("任务依赖图"))
		start, _ := page.Find("prepare · " + s.flowStatusText("completed", "success"))
		end, ok := page.Find(last + " · " + s.flowStatusText("completed", "success"))
		if !ok || start.W <= 0 || end.W <= 0 || start.X < view.X || end.X+end.W > view.X+view.W {
			t.Fatalf("graph exceeds viewport %+v: first %+v, last %+v", view, start, end)
		}
		return start.W
	}
	wide := check()
	page.SetSize(740, 700)
	if narrow := check(); narrow >= wide {
		t.Fatalf("narrow node width %v, wide %v", narrow, wide)
	}
	page.SetSize(1240, 700)
	if err := page.Click("prepare · " + s.flowStatusText("completed", "success")); err != nil {
		t.Fatal(err)
	}
	if split := check(); split >= wide || s.flows.jobID != 101 {
		t.Fatalf("log split node width %v, wide %v, job %d", split, wide, s.flows.jobID)
	}
}

func TestWorkflowCanvasZoomPanAndHitTest(t *testing.T) {
	s := canvasTestSettings()
	page := ui.NewTester(s.workflowSection, 760, 720)
	label := "test (windows) · " + s.flowStatusText("completed", "failure")
	originalNode := s.flows.canvas.layout.nodes[0]
	rect := func(label string) ui.Rect {
		t.Helper()
		r, ok := page.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	start := rect(label)
	x, y := start.X+start.W/2, start.Y+start.H/2
	page.Wheel(x, y, 0, -48)
	zoomed := rect(label)
	if zoomed.W <= start.W || math.Abs(float64(zoomed.X+zoomed.W/2-x)) > 1 ||
		math.Abs(float64(zoomed.Y+zoomed.H/2-y)) > 1 {
		t.Fatalf("zoom at cursor moved its anchor or failed: %+v -> %+v", start, zoomed)
	}
	view := rect(s.text("任务依赖图"))
	x, y = view.X+5, view.Y+5
	page.Press(x, y)
	page.Move(x-35, y-19)
	page.Release(x-35, y-19)
	moved := rect(label)
	if s.flows.canvas.layout.nodes[0] != originalNode {
		t.Fatal("zoom and pan rebuilt the job dependency layout")
	}
	if math.Abs(float64(moved.X-zoomed.X+35)) > 1 || math.Abs(float64(moved.Y-zoomed.Y+19)) > 1 || s.flows.jobID != 0 {
		t.Fatalf("background drag: %+v -> %+v, job %d", zoomed, moved, s.flows.jobID)
	}
	page.ClickAt(moved.X+moved.W/2, moved.Y+moved.H/2)
	if s.flows.jobID != 103 {
		t.Fatalf("transformed matrix row selected job %d", s.flows.jobID)
	}
	if err := page.Click(s.text("关闭")); err != nil {
		t.Fatal(err)
	}
	for _, action := range []struct {
		label string
		width float32
	}{{"适应画布", start.W}, {"缩小", start.W / 1.25}, {"放大", start.W}} {
		if err := page.Click(s.text(action.label)); err != nil {
			t.Fatal(err)
		}
		r := rect(label)
		if math.Abs(float64(r.W-action.width)) > 1 {
			t.Fatalf("%s: got width %v, want %v", action.label, r.W, action.width)
		}
	}
}

func TestWorkflowCanvasChangesRunAndRefreshesJobs(t *testing.T) {
	s, next, apply := workflowAsyncTest(t)
	first := canvasTestSettings().flows
	s.flows.account = first.account
	s.flows.runs, s.flows.runID, s.flows.run = first.runs, first.runID, first.run
	s.flows.jobs, s.flows.graphs = first.jobs, first.graphs
	run := workflows.WorkflowRun{ID: 2, Title: "Second run", Status: "completed", Conclusion: "success"}
	s.flows.runs = append(s.flows.runs, run)
	page := ui.NewTester(s.workflowSection, 760, 720)
	if err := page.Click(s.text("放大")); err != nil {
		t.Fatal(err)
	}
	s.selectRun(run)
	for range 2 {
		request := next()
		response := workflowTestResponse{404, "{}"}
		if strings.HasSuffix(request.request.URL.Path, "/jobs") {
			response = workflowTestResponse{200, `{"jobs":[{"id":300,"name":"Second job","status":"completed","conclusion":"success"}]}`}
		}
		request.reply <- response
		apply()
	}
	page.Frame()
	if s.flows.canvas.manual || page.HasText("prepare") || !page.HasText("Second job") {
		t.Fatal("the second run did not start fitted with its own jobs")
	}
	updated := workflows.WorkflowJobs{Jobs: []workflows.WorkflowJob{{ID: 300, Name: "Updated name"}}}
	s.flows.applyJobs(updated)
	page.Frame()
	if !page.HasText("Updated name") || page.HasText("Second job") {
		t.Fatal("job refresh retained the previous layout")
	}
}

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

func TestWorkflowCanvasKeyboardRevealsJobsAfterZoom(t *testing.T) {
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
	page.Wheel(40, 160, 0, -180)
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
