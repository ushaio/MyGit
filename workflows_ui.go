package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/kit/lucide"
	"mygit/kit/sidebar"
	"mygit/workflows"
)

// workflowsPanel is the Workflows section's state for the selected repository: the
// hosting target, its workflow definitions and runs, the chosen run's jobs and
// each job's step logs, plus the token and manual-dispatch dialogs.
type workflowsPanel struct {
	generation      uint64
	runsRequest     uint64
	jobsRequest     uint64
	dispatchRequest uint64
	repoPath        string
	target          workflows.WorkflowTarget
	targetErr       string
	account         workflows.WorkflowAccount
	accountErr      string

	loading     bool
	listLoading bool
	workflows   []workflows.Workflow
	listErr     string

	workflowID  int64 // 0 shows every workflow's runs
	runsLoading bool
	runs        []workflows.WorkflowRun
	runsTotal   int
	runsErr     string

	runID       int64
	run         workflows.WorkflowRun
	jobsLoading bool
	jobs        workflows.WorkflowJobs
	jobsErr     string

	// Preferred shares for the main pane, kept separately when the content
	// changes between side-by-side and stacked layouts.
	detailWidthShare  float32
	detailHeightShare float32

	graphs       map[int64]workflows.WorkflowGraph
	graphLoading map[int64]bool
	graphErr     map[int64]string
	canvas       flowGraphViewport

	jobID      int64
	logs       map[int64]workflows.WorkflowJobLogs
	logErr     map[int64]string
	logLoading map[int64]bool

	dispatchOpen       bool
	dispatchLoading    bool
	dispatchSubmitting bool
	dispatchLoadedRef  string
	dispatchErr        string
	dispatchWorkflow   workflows.Workflow
	dispatchRef        string
	dispatchInputs     []workflows.WorkflowInput
	dispatchValues     map[string]string
	dispatchBool       map[string]bool

	busy      string
	busyRunID int64

	// pollTimer refreshes an active run list every ten seconds, like Wails.
	pollTimer *time.Timer
}

func (s *settings) flowService() *workflows.WorkflowService {
	if s.flowSvc == nil {
		s.flowSvc = workflows.NewWorkflowServiceWithTokenResolver(func(target workflows.WorkflowTarget) (string, error) {
			return resolveGitHubToken(target.Host)
		})
	}
	return s.flowSvc
}

// openWorkflows prepares the Workflows section for the worktree now shown, reading
// its repository's target and workflow list when they changed.
func (s *settings) openWorkflows() {
	path := s.overview.SelectedPath
	if path == "" {
		return
	}
	if s.flows.repoPath == path && (s.flows.loading || s.flows.targetErr != "" || s.flows.target.Platform != "") {
		s.scheduleRunPoll()
		return
	}
	if s.flows.pollTimer != nil {
		s.flows.pollTimer.Stop()
		s.flows.pollTimer = nil
	}
	s.flows = workflowsPanel{
		generation:   s.flows.generation + 1,
		repoPath:     path,
		loading:      true,
		logs:         map[int64]workflows.WorkflowJobLogs{},
		logErr:       map[int64]string{},
		logLoading:   map[int64]bool{},
		graphs:       map[int64]workflows.WorkflowGraph{},
		graphLoading: map[int64]bool{},
		graphErr:     map[int64]string{},
	}
	current := s.workflowRequest()
	git, svc := s.aiGit(), s.flowService()
	noRemote := s.text("该仓库没有远程仓库，无法读取工作流")
	onMain := s.repositoryDispatch()
	go func() {
		urls, err := git.RemoteURLs(path)
		var target workflows.WorkflowTarget
		problem := ""
		switch {
		case err != nil:
			problem = err.Error()
		case len(urls) == 0:
			problem = noRemote
		default:
			name, raw := "", ""
			if url, ok := urls["origin"]; ok {
				name, raw = "origin", url
			} else {
				names := make([]string, 0, len(urls))
				for key := range urls {
					names = append(names, key)
				}
				sort.Strings(names)
				name, raw = names[0], urls[names[0]]
			}
			if raw == "" {
				problem = noRemote
			} else if target, err = svc.ResolveTarget(name, raw); err != nil {
				problem = err.Error()
			}
		}
		var account workflows.WorkflowAccount
		var accountProblem error
		if problem == "" {
			account, err = svc.Account(target)
			if err != nil {
				accountProblem = err
			}
		}
		onMain(func() {
			if !current() {
				return
			}
			s.flows.loading = false
			s.flows.target = target
			s.flows.targetErr = problem
			s.flows.account = account
			if accountProblem != nil {
				s.flows.accountErr = s.githubProblem(accountProblem)
			}
			s.invalidate()
			if problem == "" {
				s.loadWorkflows()
			}
		})
	}()
}

func (s *settings) workflowRequest() func() bool {
	generation, path := s.flows.generation, s.flows.repoPath
	return func() bool {
		return s.flows.generation == generation && s.flows.repoPath == path
	}
}

// reloadWorkflows resets the page, dropping the cache, and reads again.
func (s *settings) reloadWorkflows() {
	s.flows.repoPath = ""
	s.openWorkflows()
}

func (s *settings) loadWorkflows() {
	if s.flows.targetErr != "" || s.flows.listLoading || s.flows.target.Platform != "github" || !s.flows.account.Configured {
		return
	}
	target := s.flows.target
	s.flows.listLoading = true
	s.flows.listErr = ""
	s.invalidate()
	current, svc := s.workflowRequest(), s.flowService()
	onMain := s.repositoryDispatch()
	go func() {
		list, err := svc.ListWorkflows(target, 1)
		onMain(func() {
			if !current() {
				return
			}
			s.flows.listLoading = false
			if err != nil {
				s.flows.listErr = err.Error()
			} else {
				s.flows.workflows = list.Workflows
				if s.workflowByID(s.flows.workflowID) == nil {
					s.flows.workflowID = 0
				}
			}
			s.invalidate()
			s.loadRuns(s.flows.workflowID)
		})
	}()
}

func (s *settings) loadRuns(workflowID int64) {
	if s.flows.targetErr != "" {
		return
	}
	s.flows.workflowID = workflowID
	s.flows.runsRequest++
	request := s.flows.runsRequest
	target := s.flows.target
	s.flows.runsLoading = true
	s.flows.runsErr = ""
	s.invalidate()
	current, svc := s.workflowRequest(), s.flowService()
	onMain := s.repositoryDispatch()
	go func() {
		runs, err := svc.ListRuns(target, workflowID, "", 1)
		onMain(func() {
			if !current() || request != s.flows.runsRequest {
				return
			}
			s.flows.runsLoading = false
			if err != nil {
				s.flows.runsErr = err.Error()
			} else {
				if s.flows.applyRuns(runs) {
					s.loadJobs()
				}
				s.scheduleRunPoll()
			}
			s.invalidate()
		})
	}()
}

func (p *workflowsPanel) clearRun() {
	p.jobsRequest++
	p.runID, p.jobID = 0, 0
	p.run = workflows.WorkflowRun{}
	p.jobs = workflows.WorkflowJobs{}
	p.jobsLoading, p.jobsErr = false, ""
	p.canvas = flowGraphViewport{}
}

func (p *workflowsPanel) applyRuns(runs workflows.WorkflowRuns) bool {
	p.runs, p.runsTotal = runs.Runs, runs.Total
	for _, run := range runs.Runs {
		if run.ID == p.runID {
			p.run = run
			return true
		}
	}
	p.clearRun()
	return false
}

// scheduleRunPoll refreshes the runs list while any run is still active.
func (s *settings) scheduleRunPoll() {
	p := &s.flows
	if p.pollTimer != nil {
		p.pollTimer.Stop()
		p.pollTimer = nil
	}
	active := false
	for _, run := range p.runs {
		if flowRunActive(run) {
			active = true
			break
		}
	}
	if !active || !s.showingWorkflows() || p.runsLoading {
		return
	}
	current := s.workflowRequest()
	onMain := s.repositoryDispatch()
	p.pollTimer = time.AfterFunc(10*time.Second, func() {
		onMain(func() {
			if !current() {
				return
			}
			p.pollTimer = nil
			if !s.showingWorkflows() {
				return
			}
			s.loadRuns(s.flows.workflowID)
		})
	})
}

// showingWorkflows reports whether the Git page's refs pane shows the
// workflows entry, so polling it makes sense.
func (s *settings) showingWorkflows() bool {
	return s.flows.repoPath == s.overview.SelectedPath && s.content == contentGit && s.repo.view != nil && s.repo.view.Nav() == "workflows"
}

// flowRunActive reports whether a run can still change.
func flowRunActive(run workflows.WorkflowRun) bool {
	switch run.Status {
	case "in_progress", "queued", "waiting", "pending", "requested":
		return true
	}
	return false
}

// selectRun expands a run to show its jobs graph, or collapses it when it is
// already open. Selecting a job opens the detail pane; the run list itself
// stays full width until then.
func (s *settings) selectRun(run workflows.WorkflowRun) {
	if s.flows.runID == run.ID {
		s.flows.clearRun()
		s.invalidate()
		return
	}
	s.flows.clearRun()
	s.flows.runID = run.ID
	s.flows.run = run
	s.flows.jobs = workflows.WorkflowJobs{}
	s.flows.jobsErr = ""
	s.flows.jobID = 0
	s.loadJobs()
	s.loadGraph(run.ID)
}

// loadGraph reads the run's YAML job dependencies for the canvas.
func (s *settings) loadGraph(runID int64) {
	if s.flows.targetErr != "" || runID == 0 || s.flows.graphLoading[runID] {
		return
	}
	if s.flows.graphLoading == nil {
		s.flows.graphLoading = map[int64]bool{}
	}
	if s.flows.graphErr == nil {
		s.flows.graphErr = map[int64]string{}
	}
	if s.flows.graphs == nil {
		s.flows.graphs = map[int64]workflows.WorkflowGraph{}
	}
	s.flows.graphLoading[runID] = true
	delete(s.flows.graphErr, runID)
	s.invalidate()
	target := s.flows.target
	current, svc := s.workflowRequest(), s.flowService()
	onMain := s.repositoryDispatch()
	go func() {
		graph, err := svc.Graph(target, runID)
		onMain(func() {
			if !current() {
				return
			}
			s.flows.graphLoading[runID] = false
			if err != nil {
				s.flows.graphErr[runID] = err.Error()
			} else {
				s.flows.graphs[runID] = graph
				if s.flows.runID == runID {
					s.flows.canvas.layout = flowGraphLayout{}
				}
			}
			s.invalidate()
		})
	}()
}

func (s *settings) loadJobs() {
	if s.flows.runID == 0 {
		return
	}
	target, runID := s.flows.target, s.flows.runID
	s.flows.jobsRequest++
	request := s.flows.jobsRequest
	s.flows.jobsLoading = true
	s.flows.jobsErr = ""
	s.invalidate()
	current, svc := s.workflowRequest(), s.flowService()
	onMain := s.repositoryDispatch()
	go func() {
		jobs, err := svc.Jobs(target, runID)
		onMain(func() {
			if !current() || s.flows.runID != runID || request != s.flows.jobsRequest {
				return
			}
			s.flows.jobsLoading = false
			if err != nil {
				s.flows.jobsErr = err.Error()
			} else {
				s.flows.applyJobs(jobs)
				if s.flows.jobID != 0 && s.flows.logErr[s.flows.jobID] == "" {
					s.loadLogs(s.flows.jobID)
				}
			}
			s.invalidate()
		})
	}()
}

func (p *workflowsPanel) applyJobs(jobs workflows.WorkflowJobs) {
	selected := int64(0)
	for _, job := range jobs.Jobs {
		if job.ID == p.jobID {
			selected = job.ID
		}
		for _, old := range p.jobs.Jobs {
			if old.ID == job.ID && old.Status != "completed" {
				delete(p.logs, job.ID)
				delete(p.logErr, job.ID)
			}
		}
	}
	p.jobs, p.jobID = jobs, selected
	p.canvas.layout = flowGraphLayout{}
}

func (s *settings) loadLogs(jobID int64) {
	if jobID == 0 || s.flows.logLoading[jobID] {
		return
	}
	if _, ok := s.flows.logs[jobID]; ok {
		return
	}
	for _, job := range s.flows.jobs.Jobs {
		if job.ID == jobID && job.Status != "completed" {
			return
		}
	}
	if s.flows.logErr == nil {
		s.flows.logErr = map[int64]string{}
	}
	if s.flows.logLoading == nil {
		s.flows.logLoading = map[int64]bool{}
	}
	target, runID := s.flows.target, s.flows.runID
	s.flows.logLoading[jobID] = true
	delete(s.flows.logErr, jobID)
	s.invalidate()
	current, svc := s.workflowRequest(), s.flowService()
	onMain := s.repositoryDispatch()
	go func() {
		logs, err := svc.JobLogs(target, runID, jobID)
		onMain(func() {
			if !current() {
				return
			}
			delete(s.flows.logLoading, jobID)
			if err != nil {
				s.flows.logErr[jobID] = err.Error()
			} else {
				if s.flows.logs == nil {
					s.flows.logs = map[int64]workflows.WorkflowJobLogs{}
				}
				s.flows.logs[jobID] = logs
			}
			s.invalidate()
		})
	}()
}

func (s *settings) runWorkflowAction(kind string, runID int64) {
	if s.flows.busy != "" || s.flows.dispatchSubmitting || runID == 0 || (kind != "rerun" && kind != "cancel") {
		return
	}
	svc, target := s.flowService(), s.flows.target
	s.flows.busy = kind
	s.flows.busyRunID = runID
	current := s.workflowRequest()
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		var err error
		switch kind {
		case "rerun":
			err = svc.Rerun(target, runID)
		case "cancel":
			err = svc.Cancel(target, runID)
		}
		onMain(func() {
			if !current() {
				return
			}
			s.flows.busy = ""
			s.flows.busyRunID = 0
			if err != nil {
				s.toast = &ui.Toast{ID: "workflow-action", Title: s.text("操作失败"), Description: err.Error(), Type: components.ToastError}
			} else {
				s.toast = &ui.Toast{ID: "workflow-action", Title: s.text("操作成功")}
			}
			s.invalidate()
			s.loadRuns(s.flows.workflowID)
			if s.flows.runID == runID {
				s.loadJobs()
			}
		})
	}()
}

func (s *settings) openDispatch(w workflows.Workflow) {
	if s.flows.dispatchSubmitting || s.flows.busy != "" {
		return
	}
	s.flows.dispatchRequest++
	s.flows.dispatchOpen = true
	s.flows.dispatchLoading = false
	s.flows.dispatchWorkflow = w
	s.flows.dispatchErr = ""
	s.flows.dispatchInputs = nil
	s.flows.dispatchValues = map[string]string{}
	s.flows.dispatchBool = map[string]bool{}
	s.flows.dispatchLoadedRef = ""
	s.flows.dispatchRef = ""
	if s.repo.view != nil && s.repo.view.Path() == s.flows.repoPath {
		s.flows.dispatchRef = s.repo.view.Tracking().Branch
	}
	if s.flows.dispatchRef != "" {
		s.loadDispatchInputs()
	}
}

func (s *settings) loadDispatchInputs() {
	w := s.flows.dispatchWorkflow
	if w.ID == 0 || s.flows.dispatchSubmitting {
		return
	}
	svc, target, ref := s.flowService(), s.flows.target, strings.TrimSpace(s.flows.dispatchRef)
	if ref == "" {
		return
	}
	s.flows.dispatchRequest++
	request, current := s.flows.dispatchRequest, s.workflowRequest()
	s.flows.dispatchLoading = true
	s.flows.dispatchLoadedRef = ""
	s.flows.dispatchInputs = nil
	s.flows.dispatchErr = ""
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		inputs, err := svc.Inputs(target, w.Path, ref)
		onMain(func() {
			if !current() || request != s.flows.dispatchRequest || !s.flows.dispatchOpen {
				return
			}
			s.flows.dispatchLoading = false
			if err != nil {
				s.flows.dispatchErr = err.Error()
			} else {
				s.flows.dispatchLoadedRef = ref
				s.flows.dispatchInputs = inputs
				s.flows.dispatchValues = map[string]string{}
				s.flows.dispatchBool = map[string]bool{}
				for _, in := range inputs {
					if in.Type == "boolean" {
						s.flows.dispatchBool[in.Name] = in.Default == "true"
					} else {
						s.flows.dispatchValues[in.Name] = in.Default
					}
				}
			}
			s.invalidate()
		})
	}()
}

func (s *settings) dispatchValues() []workflows.WorkflowInput {
	inputs := make([]workflows.WorkflowInput, len(s.flows.dispatchInputs))
	copy(inputs, s.flows.dispatchInputs)
	for i := range inputs {
		if inputs[i].Type == "boolean" {
			if s.flows.dispatchBool[inputs[i].Name] {
				inputs[i].Default = "true"
			} else {
				inputs[i].Default = "false"
			}
		} else {
			inputs[i].Default = s.flows.dispatchValues[inputs[i].Name]
		}
	}
	return inputs
}

func (s *settings) dispatchProblem() string {
	p := &s.flows
	ref := strings.TrimSpace(p.dispatchRef)
	if ref == "" {
		return s.text("请输入分支或标签。")
	}
	if p.dispatchLoadedRef != ref {
		return s.text("请先加载该分支或标签的参数。")
	}
	if err := workflows.ValidateInputs(s.dispatchValues()); err != nil {
		return err.Error()
	}
	return ""
}

func (s *settings) submitDispatch() {
	p := &s.flows
	if !p.dispatchOpen || p.dispatchLoading || p.dispatchSubmitting || p.busy != "" || s.dispatchProblem() != "" {
		return
	}
	w := p.dispatchWorkflow
	svc, target := s.flowService(), p.target
	ref, inputs := strings.TrimSpace(p.dispatchRef), s.dispatchValues()
	current, request := s.workflowRequest(), p.dispatchRequest
	s.flows.dispatchSubmitting = true
	s.flows.dispatchErr = ""
	s.invalidate()
	onMain := s.repositoryDispatch()
	go func() {
		err := svc.Dispatch(target, w.ID, ref, inputs)
		onMain(func() {
			if !current() || request != s.flows.dispatchRequest {
				return
			}
			s.flows.dispatchSubmitting = false
			if err != nil {
				s.flows.dispatchErr = err.Error()
			} else {
				s.flows.dispatchOpen = false
				s.toast = &ui.Toast{ID: "workflow-dispatch", Title: s.text("已触发工作流")}
				s.loadRuns(s.flows.workflowID)
			}
			s.invalidate()
		})
	}()
}

// --- UI ---------------------------------------------------------------

// workflowSection shows the repository's workflows beside the refs pane: a
// picker choosing the workflow whose runs list, and the chosen run's job
// detail. It replaces the Git sections while the refs pane's Workflows entry
// is chosen.
func (s *settings) workflowSection(c *ui.Context) {
	if s.overview.SelectedPath == "" {
		s.repositoryMessage(c, s.text("从侧边栏选择项目以查看工作流"))
		return
	}
	if s.flows.repoPath != s.overview.SelectedPath {
		s.openWorkflows()
	}
	p := &s.flows
	t := c.Theme()
	switch {
	case p.loading:
		ui.Column(c).Grow(1).FillWidth().Center().Children(func() { components.Spinner(c, components.SpinnerRing) })
		return
	case p.targetErr != "":
		s.workflowStateNotice(c, lucide.CircleDot(), s.text("无法读取工作流"), p.targetErr, s.text("重试"), s.reloadWorkflows)
		return
	case p.target.Platform != "github":
		s.workflowStateNotice(c, lucide.Globe(), s.text("该平台仅支持网页"), s.text("该平台暂不支持管理工作流，仅可打开网页。"), s.text("打开网页"), func() {
			mygo.Shell.OpenExternal(p.target.WebURL)
		})
		return
	case !p.account.Configured:
		body := s.text("在设置里配置后可读取与运行工作流。")
		if p.accountErr != "" {
			body = p.accountErr
		}
		s.workflowStateNotice(c, lucide.KeyRound(), s.text("需要 GitHub 令牌"), body, s.text("GitHub 设置"), func() {
			s.openSettingsCategory("github")
		})
		return
	}
	if p.pollTimer == nil && !p.runsLoading && p.runsErr == "" {
		s.scheduleRunPoll()
	}
	content := ui.Box(c).Key("workflow-content").Fill().MinWidth(0).MinHeight(0).Clip()
	width := content.LayoutBounds().W
	// Use the actual content width, excluding the repository sidebars. One
	// follow-up frame adapts the split after a resize, including its first frame.
	content.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W != width {
			c.Invalidate()
		}
	})
	content.Children(func() {
		if p.jobID == 0 {
			s.workflowRunsPane(c)
			return
		}
		if p.detailWidthShare == 0 {
			p.detailWidthShare = 64
		}
		if p.detailHeightShare == 0 {
			p.detailHeightShare = 55
		}
		share := &p.detailWidthShare
		opts := components.SplitOptions{FirstMin: t.Space(100), SecondMin: t.Space(72), Default: 64}
		if width > 0 && width < t.Space(225) {
			share = &p.detailHeightShare
			opts = components.SplitOptions{Orientation: components.Vertical, FirstMin: t.Space(45), SecondMin: t.Space(45), Default: 55}
		}
		split := components.SplitPercent(c, share,
			func() { s.workflowRunsPane(c) },
			func() { s.workflowJobDetailPane(c) }, opts)
		split.Label(s.text("调整任务详情大小"))
		split.Fill().MinWidth(0).MinHeight(0)
	})
}

// workflowStateNotice is a centered empty state for the workflow section.
func (s *settings) workflowStateNotice(c *ui.Context, icon *ui.SVG, title, body, action string, run func()) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(t.Space(6)).Children(func() {
		ui.Column(c).Width(t.Space(80)).Gap(t.Space(1.5)).AlignItems(ui.Start).Children(func() {
			components.Icon(c, icon).Size(t.Space(7), t.Space(7)).TextColor(t.Accent)
			components.Text(c, title).FontSize(14).Bold()
			components.Text(c, body).FontSize(12).Wrap().FillWidth().TextColor(t.TextMuted)
			if action != "" && run != nil {
				if components.Button(c, action, components.ButtonSecondary).Clicked() {
					run()
				}
			}
		})
	})
}

// workflowPicker chooses which workflow's runs the pane lists; "all" is 0.
func (s *settings) workflowPicker(c *ui.Context) {
	p := &s.flows
	ids := make([]int64, 0, len(p.workflows)+1)
	ids = append(ids, 0)
	for _, w := range p.workflows {
		ids = append(ids, w.ID)
	}
	label := func(id int64) string {
		if w := s.workflowByID(id); w != nil {
			return w.Name
		}
		return s.text("全部工作流")
	}
	t := c.Theme()
	selected := p.workflowID
	sel := components.Select(c, &selected)
	sel.Trigger.Label(s.text("工作流")).Grow(1).Basis(0).MinWidth(0).MaxWidth(t.Space(58)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Icon(c, lucide.Workflow()).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
			components.Text(c, label(p.workflowID)).SingleLine().Ellipsis("…").MinWidth(0)
		})
	})
	sel.Popup(func(panel ui.Element) {
		for _, id := range ids {
			sel.Item(id).Label(label(id)).Children(func() {
				ui.Column(c).FillWidth().MinWidth(0).Gap(1).Children(func() {
					components.Text(c, label(id)).SingleLine().Ellipsis("…")
					if w := s.workflowByID(id); w != nil && w.Path != "" {
						components.Text(c, w.Path).FontSize(10).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					}
				})
			})
		}
	})
	if sel.Trigger.Changed() {
		p.clearRun()
		p.runs, p.runsTotal = nil, 0
		s.loadRuns(selected)
	}
}

func (s *settings) workflowRunsPane(c *ui.Context) {
	t := c.Theme()
	p := &s.flows
	pane := ui.Column(c).Key("workflow-runs-pane").Grow(1).Basis(0).MinWidth(0).FillHeight().Padding(t.Space(2))
	width := pane.LayoutBounds().W
	compact := width > 0 && width < t.Space(150)
	pane.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W != width {
			c.Invalidate()
		}
	})
	pane.Children(func() {
		var selectedWorkflow *workflows.Workflow
		if w := s.workflowByID(p.workflowID); w != nil {
			selectedWorkflow = w
		}
		ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.75)).Padding(0, 0, t.Space(1.5), 0).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
				s.workflowPicker(c)
				if !compact {
					s.workflowRunSummary(c)
				}
				ui.Box(c).Grow(1).Shrink(1)
				if sidebar.IconButton(c, lucide.KeyRound(), s.text("GitHub 令牌")).Label(s.text("GitHub 令牌")).Clicked() {
					s.openSettingsCategory("github")
				}
				if sidebar.IconButton(c, lucide.RefreshCw(), s.text("刷新")).Label(s.text("刷新")).Disabled(p.listLoading || p.runsLoading).Clicked() {
					s.loadWorkflows()
				}
				if selectedWorkflow != nil {
					if components.Button(c, s.text("运行工作流"), components.ButtonPrimary).Shrink(0).Disabled(p.busy != "" || p.dispatchSubmitting || selectedWorkflow.State != "active" || !p.account.Configured).Clicked() {
						s.openDispatch(*selectedWorkflow)
					}
				}
			})
			if compact {
				ui.Row(c).FillWidth().Children(func() { s.workflowRunSummary(c) })
			}
			if selectedWorkflow != nil && selectedWorkflow.Path != "" {
				path := components.Text(c, selectedWorkflow.Path).FontSize(11).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
				components.Tooltip(c, path, selectedWorkflow.Path)
			}
		})
		if p.listErr != "" && len(p.runs) > 0 {
			components.Text(c, p.listErr).Wrap().FillWidth().FontSize(12).TextColor(t.Danger).Padding(0, 0, t.Space(1), 0)
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		if p.target.Platform != "github" || p.targetErr != "" {
			return
		}
		if (p.runsLoading || p.listLoading) && len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1)).Children(func() {
				components.Spinner(c, components.SpinnerRing)
				components.Text(c, s.text("正在读取运行记录…")).FontSize(11).TextColor(t.TextMuted)
			})
			return
		}
		if p.runsErr != "" {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(4)).Children(func() {
				components.Text(c, p.runsErr).Wrap().FillWidth().FontSize(12).TextColor(t.Danger)
				if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
					s.loadRuns(p.workflowID)
				}
			})
			return
		}
		if p.listErr != "" && len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(4)).Children(func() {
				components.Text(c, s.text("无法读取工作流")).FontSize(13).Bold()
				components.Text(c, p.listErr).Wrap().FillWidth().FontSize(12).TextAlign(ui.Center).TextColor(t.Danger)
				if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
					s.reloadWorkflows()
				}
			})
			return
		}
		if len(p.workflows) == 0 && len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(4)).Children(func() {
				components.Icon(c, lucide.Workflow()).Size(t.Space(7), t.Space(7)).TextColor(t.TextMuted.Alpha(.45))
				components.Text(c, s.text("该仓库没有工作流。")).FontSize(13).Bold()
				components.Text(c, s.text("在仓库中添加工作流文件后，这里会显示运行记录。")).FontSize(11).Wrap().TextAlign(ui.Center).TextColor(t.TextMuted)
			})
			return
		}
		if len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(4)).Children(func() {
				components.Icon(c, lucide.Play()).Size(t.Space(7), t.Space(7)).TextColor(t.TextMuted.Alpha(.45))
				components.Text(c, s.text("还没有运行记录。")).FontSize(13).Bold()
				components.Text(c, s.text("运行一次工作流，结果会出现在这里。")).FontSize(11).Wrap().TextAlign(ui.Center).TextColor(t.TextMuted)
				if selectedWorkflow != nil {
					if components.Button(c, s.text("运行工作流"), components.ButtonPrimary).Disabled(p.busy != "" || p.dispatchSubmitting || selectedWorkflow.State != "active" || !p.account.Configured).Clicked() {
						s.openDispatch(*selectedWorkflow)
					}
				}
			})
			return
		}
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1)).Padding(t.Space(1), 0, t.Space(1), 0).Children(func() {
				for _, run := range p.runs {
					s.workflowRunRow(c, run)
				}
			})
		})
	})
}

func (s *settings) workflowRunSummary(c *ui.Context) {
	p, t := &s.flows, c.Theme()
	ui.Row(c).MinWidth(0).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
		components.Text(c, s.flowRunCountLabel(len(p.runs), p.runsTotal)).FontSize(11).TextColor(t.TextMuted).MinWidth(0).SingleLine().Ellipsis("…")
		if p.runsLoading || p.listLoading {
			spinner := components.Spinner(c, components.SpinnerRing).Size(12, 12).Shrink(0)
			components.Tooltip(c, spinner, s.text("正在刷新…"))
		}
	})
}

func (s *settings) workflowRunRow(c *ui.Context, run workflows.WorkflowRun) {
	p := &s.flows
	t := c.Theme()
	expanded := s.flows.runID == run.ID
	title := strings.TrimSpace(run.Title)
	if title == "" {
		title = "#" + itoa(int64(run.Number))
	}
	metaParts := make([]string, 0, 4)
	// When every workflow's runs are listed, name the workflow on the second
	// line. Once the picker narrows the list it would only repeat the header.
	if s.flows.workflowID == 0 {
		if name := s.flowWorkflowName(run.WorkflowID); name != "" {
			metaParts = append(metaParts, name)
		}
	}
	if run.Branch != "" {
		metaParts = append(metaParts, run.Branch)
	}
	metaParts = append(metaParts, "#"+itoa(int64(run.Number)))
	if run.Event != "" {
		metaParts = append(metaParts, run.Event)
	}
	meta := strings.Join(metaParts, " · ")
	when := flowWhen(run.CreatedAt)
	duration := flowDuration(run.CreatedAt, run.UpdatedAt)
	timing := when
	if duration != "" {
		if timing != "" {
			timing += " · "
		}
		timing += duration
	}
	statusText := s.flowStatusText(run.Status, run.Conclusion)
	label := title
	if meta != "" {
		label += " · " + meta
	}
	if statusText != "" {
		label += " · " + statusText
	}
	if timing != "" {
		label += " · " + timing
	}
	ui.Column(c).Key("workflow-run-" + itoa(run.ID)).FillWidth().Shrink(0).Children(func() {
		row := ui.ButtonBase(c).FillWidth().Shrink(0).Padding(t.Space(1.25), t.Space(1.5)).Radius(t.Radius).Label(label)
		if expanded {
			row.Background(t.Accent.Alpha(.08))
			row.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Accent, 1)
			})
		} else if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.25)).Children(func() {
				chevron := lucide.ChevronRight()
				color := t.TextMuted
				if expanded {
					chevron = lucide.ChevronDown()
					color = t.Accent
				}
				components.Icon(c, chevron).Size(14, 14).Shrink(0).TextColor(color)
				ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
					titleText := components.Text(c, title).SingleLine().Ellipsis("…").FontSize(13).Bold().Grow(1).MinWidth(0)
					components.Tooltip(c, titleText, label)
					if meta != "" {
						components.Text(c, meta).SingleLine().Ellipsis("…").FontSize(11).TextColor(t.TextMuted)
					}
				})
				// A fixed trailing column keeps the status pill and the time
				// on the same edge for every row, even when names differ in
				// length. The width is small enough for the runs list to stay
				// usable in a narrow split pane.
				ui.Column(c).Width(t.Space(34)).Shrink(0).AlignItems(ui.End).Gap(t.Space(0.5)).Children(func() {
					s.flowStatusBadge(c, run.Status, run.Conclusion)
					if timing != "" {
						timeText := components.Text(c, timing).FontSize(10).TextColor(t.TextMuted).
							SingleLine().Ellipsis("…").TextAlign(ui.End)
						components.Tooltip(c, timeText, timing)
					}
				})
				more := components.IconButton(c, lucide.Ellipsis(), s.text("运行操作"), components.IconButtonCompact)
				more.Disabled(p.busy != "" || p.dispatchSubmitting)
				more.Menu(func(m *ui.Menu) { s.workflowRunMenu(m, run) })
			})
		})
		row.ContextMenu(func(m *ui.Menu) { s.workflowRunMenu(m, run) })
		if row.Clicked() {
			s.selectRun(run)
			c.Invalidate()
		}
		if expanded {
			s.workflowRunExpanded(c, run)
		}
		if p.busyRunID == run.ID {
			ui.Row(c).FillWidth().Padding(t.Space(1), t.Space(6)).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
				components.Spinner(c, components.SpinnerRing).Size(12, 12)
				label := s.text("正在请求重跑…")
				if p.busy == "cancel" {
					label = s.text("正在取消运行…")
				}
				components.Text(c, label).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

// workflowRunExpanded is a run's inline disclosure: the jobs dependency canvas
// alone. The canvas is the run's only task entry, so every job is opened from
// a node there rather than from a second, duplicate list.
func (s *settings) workflowRunExpanded(c *ui.Context, run workflows.WorkflowRun) {
	t := c.Theme()
	p := &s.flows
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1.25)).
		Padding(t.Space(1), t.Space(1.5), t.Space(2), t.Space(6)).Children(func() {
		graph := p.graphs[run.ID]
		graphErr := p.graphErr[run.ID]
		hasNodes := len(graph.Nodes) > 0 || len(p.jobs.Jobs) > 0
		if hasNodes {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
				components.Text(c, s.text("任务依赖")).FontSize(12).Bold()
				if len(p.jobs.Jobs) > 0 {
					components.Text(c, s.text("任务")+" "+itoa(int64(len(p.jobs.Jobs)))).FontSize(11).TextColor(t.TextMuted)
				}
				hint := s.text("滚轮缩放，拖动空白处平移，点击任务查看日志")
				help := components.Text(c, hint).FontSize(11).TextColor(t.TextMuted).
					Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TextAlign(ui.End)
				components.Tooltip(c, help, hint)
				v := &p.canvas
				if components.IconButton(c, lucide.Minus(), s.text("缩小"), components.IconButtonCompact).Clicked() {
					v.zoom(1/1.25, v.bounds.W/2, v.bounds.H/2)
				}
				if components.IconButton(c, lucide.Plus(), s.text("放大"), components.IconButtonCompact).Clicked() {
					v.zoom(1.25, v.bounds.W/2, v.bounds.H/2)
				}
				if components.IconButton(c, lucide.Scan(), s.text("适应画布"), components.IconButtonCompact).Clicked() {
					v.manual = false
				}
			})
			// Runtime jobs still form clickable nodes when the YAML cannot be
			// read. The canvas remains the only task list, even on failure.
			s.workflowGraphCanvas(c, graph, p.jobs.Jobs, p.jobID)
		} else if p.graphLoading[run.ID] || p.jobsLoading {
			s.workflowGraphLoading(c)
		} else if p.jobsErr == "" && graphErr == "" {
			s.workflowGraphNotice(c, lucide.CircleDot(), s.text("该运行没有任务。"), "")
		}
		if p.jobsErr != "" {
			s.workflowGraphNotice(c, lucide.CircleAlert(), s.text("无法读取任务"), p.jobsErr)
			if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
				s.loadJobs()
			}
		}
		if graphErr != "" {
			s.workflowGraphNotice(c, lucide.CircleAlert(), s.text("依赖图不可用"), graphErr)
		}
	})
}

// workflowGraphLoading is the graph's inline reading state.
func (s *settings) workflowGraphLoading(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(t.Space(22)).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).
		Gap(t.Space(1)).Border(1, t.Border).Radius(t.Radius).Background(t.Surface).Children(func() {
		components.Spinner(c, components.SpinnerRing)
		components.Text(c, s.text("正在读取任务依赖…")).FontSize(11).TextColor(t.TextMuted)
	})
}

// workflowGraphNotice is the graph's empty or error state. detail is one
// ellipsized line with a tooltip, so a long error never pushes the job list.
func (s *settings) workflowGraphNotice(c *ui.Context, icon *ui.SVG, title, detail string) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.75)).Padding(t.Space(1.5)).
		Border(1, t.Border).Radius(t.Radius).Background(t.Surface).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Icon(c, icon).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
			components.Text(c, title).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
		})
		if detail != "" {
			line := components.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			components.Tooltip(c, line, detail)
		}
	})
}

// workflowRunMenu offers a run's actions from its row.
func (s *settings) workflowRunMenu(m *ui.Menu, run workflows.WorkflowRun) {
	busy := s.flows.busy != "" || s.flows.dispatchSubmitting
	if m.Item(s.text("重跑")).Disabled(busy || run.Status != "completed").Chosen() {
		s.runWorkflowAction("rerun", run.ID)
	}
	if flowRunActive(run) && m.Item(s.text("取消运行")).Disabled(busy).Chosen() {
		s.runWorkflowAction("cancel", run.ID)
	}
	if m.Item(s.text("打开网页")).Chosen() {
		mygo.Shell.OpenExternal(run.HTMLURL)
	}
}

// flowStatusBadge is a tinted pill carrying a run/job state.
func (s *settings) flowStatusBadge(c *ui.Context, status, conclusion string) ui.Element {
	t := c.Theme()
	color := flowStatusColor(c, status, conclusion)
	badge := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.75)).
		Padding(t.Space(0.25), t.Space(1.25)).Radius(t.Space(3)).Background(color.Alpha(.12))
	badge.Children(func() {
		ui.Box(c).Size(t.Space(1), t.Space(1)).Radius(t.Space(0.5)).Shrink(0).Background(color)
		components.Text(c, s.flowStatusText(status, conclusion)).FontSize(11).TextColor(color)
	})
	return badge
}

// flowWorkflowName names the workflow a run belongs to.
func (s *settings) flowWorkflowName(id int64) string {
	if w := s.workflowByID(id); w != nil {
		return w.Name
	}
	return ""
}

func (s *settings) workflowJobDetailPane(c *ui.Context) {
	t := c.Theme()
	p := &s.flows
	var job *workflows.WorkflowJob
	for index := range p.jobs.Jobs {
		if p.jobs.Jobs[index].ID == p.jobID {
			job = &p.jobs.Jobs[index]
		}
	}
	if job == nil {
		return
	}
	// The split pane owns the width; the detail fills it and clips its own
	// content, so a narrow window shrinks it without pushing the runs list.
	ui.Column(c).Grow(1).FillWidth().MinWidth(0).FillHeight().Padding(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			s.flowStatusBadge(c, job.Status, job.Conclusion)
			name := components.Text(c, job.Name).Bold().FontSize(13).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			components.Tooltip(c, name, job.Name)
			if sidebar.IconButton(c, lucide.X(), s.text("关闭")).Label(s.text("关闭")).Clicked() {
				p.jobID = 0
				c.Invalidate()
			}
		})
		metaParts := make([]string, 0, 3)
		if workflowName := s.flowWorkflowName(p.run.WorkflowID); workflowName != "" {
			metaParts = append(metaParts, workflowName)
		}
		metaParts = append(metaParts, "#"+itoa(int64(p.run.Number)))
		if p.run.Branch != "" {
			metaParts = append(metaParts, p.run.Branch)
		}
		meta := strings.Join(metaParts, " / ")
		components.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		timing := s.flowStatusText(job.Status, job.Conclusion)
		if d := flowDuration(job.StartedAt, job.CompletedAt); d != "" {
			timing += " / " + d
		}
		components.Text(c, timing).FontSize(11).TextColor(t.TextMuted)
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border).Margin(t.Space(1), 0, 0, 0)
		if len(job.Steps) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(t.Space(1)).Padding(t.Space(1), 0, 0, 0).Children(func() {
				for _, step := range job.Steps {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.75)).
						Padding(t.Space(0.25), t.Space(1)).Radius(t.Space(2.5)).Background(t.SurfaceHover).Children(func() {
						ui.Box(c).Size(t.Space(1), t.Space(1)).Radius(t.Space(0.5)).Shrink(0).
							Background(flowStatusColor(c, step.Status, step.Conclusion))
						components.Text(c, step.Name).FontSize(11).TextColor(t.TextMuted)
					})
				}
			})
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Padding(t.Space(1), 0, t.Space(0.5), 0).Children(func() {
			components.Text(c, s.text("日志")).FontSize(11).TextColor(t.TextMuted).Grow(1)
			if sidebar.IconButton(c, lucide.RefreshCw(), s.text("刷新日志")).Label(s.text("刷新日志")).Disabled(p.logLoading[p.jobID] || job.Status != "completed").Clicked() {
				delete(p.logs, p.jobID)
				s.loadLogs(p.jobID)
			}
		})
		ui.Box(c).FillWidth().Grow(1).MinHeight(0).Border(1, t.Border).Radius(t.Radius).
			Background(t.Background).Clip().Children(func() { s.workflowLogView(c) })
	})
}
func (s *settings) workflowLogView(c *ui.Context) {
	t := c.Theme()
	p := &s.flows
	if p.jobID == 0 {
		ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Children(func() {
			components.Icon(c, lucide.SquareTerminal()).Size(t.Space(7), t.Space(7)).TextColor(t.TextMuted.Alpha(.45))
			components.Text(c, s.text("选择任务以查看日志")).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	if p.logLoading[p.jobID] {
		ui.Column(c).Grow(1).FillWidth().Center().Children(func() { components.Spinner(c, components.SpinnerRing) })
		return
	}
	for _, job := range p.jobs.Jobs {
		if job.ID == p.jobID && job.Status != "completed" {
			ui.Column(c).Fill().Padding(t.Space(3)).Gap(t.Space(2)).Children(func() {
				components.Text(c, s.text("任务完成后将读取日志，可在 GitHub 查看实时输出。")).Wrap().FillWidth().FontSize(12).TextColor(t.TextMuted)
				if components.Button(c, s.text("打开网页"), components.ButtonSecondary).Disabled(p.run.HTMLURL == "").Clicked() {
					mygo.Shell.OpenExternal(p.run.HTMLURL)
				}
			})
			return
		}
	}
	if msg := p.logErr[p.jobID]; msg != "" {
		ui.Column(c).Fill().Padding(t.Space(3)).Gap(t.Space(2)).Children(func() {
			components.Text(c, msg).Wrap().FillWidth().FontSize(12).TextColor(t.Danger)
			if components.Button(c, s.text("重试"), components.ButtonSecondary).Clicked() {
				s.loadLogs(p.jobID)
			}
		})
		return
	}
	logs, ok := p.logs[p.jobID]
	if !ok {
		return
	}
	var job *workflows.WorkflowJob
	for index := range p.jobs.Jobs {
		if p.jobs.Jobs[index].ID == p.jobID {
			job = &p.jobs.Jobs[index]
		}
	}
	stepMeta := func(number int) (string, string, string) {
		if job != nil {
			for _, step := range job.Steps {
				if step.Number == number {
					return step.Name, step.Status, step.Conclusion
				}
			}
		}
		return "", "", ""
	}
	var b strings.Builder
	for _, step := range logs.Steps {
		name, status, conclusion := stepMeta(step.Number)
		label := s.text("步骤") + " " + itoa(int64(step.Number))
		if name != "" {
			label = name
		}
		b.WriteString("── " + label)
		if status != "" {
			b.WriteString(" · " + s.flowStatusText(status, conclusion))
		}
		b.WriteString(" ──\n")
		b.WriteString(step.Content)
		if !strings.HasSuffix(step.Content, "\n") {
			b.WriteString("\n")
		}
	}
	text := b.String()
	if strings.TrimSpace(text) == "" {
		text = s.text("该任务没有可显示的日志。")
	}
	components.TextBox(c, &text, components.TextBoxOptions{Multiline: true, ReadOnly: true}).
		Fill().MinHeight(0).FontSize(11)
}

func (s *settings) workflowDispatchDialog(c *ui.Context) {
	p := &s.flows
	if !p.dispatchOpen {
		return
	}
	components.Dialog(c, &p.dispatchOpen, components.DialogOptions{Label: s.text("运行工作流"), DisableEscapeClose: p.dispatchSubmitting, DisableBackdropClose: p.dispatchSubmitting}, func(panel ui.Element) {
		panel.Width(c.Theme().Space(100)).Padding(c.Theme().Space(4)).Gap(c.Theme().Space(2)).Children(func() {
			components.Text(c, p.dispatchWorkflow.Name).Bold()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(c.Theme().Space(1)).Disabled(p.dispatchSubmitting).Children(func() {
				components.Text(c, s.text("分支或标签")).Shrink(0).FontSize(12).TextColor(c.Theme().TextMuted)
				ref := p.dispatchRef
				components.TextBox(c, &ref, components.TextBoxOptions{}).Grow(1).MinWidth(0).Label(s.text("分支或标签"))
				if ref != p.dispatchRef {
					p.dispatchRef = ref
					p.dispatchRequest++
					p.dispatchLoadedRef, p.dispatchErr = "", ""
					p.dispatchLoading = false
					p.dispatchInputs = nil
				}
				if components.Button(c, s.text("加载参数"), components.ButtonSecondary).Shrink(0).Disabled(p.dispatchLoading || strings.TrimSpace(ref) == "").Clicked() {
					s.loadDispatchInputs()
				}
			})
			if p.dispatchLoading {
				ui.Row(c).AlignItems(ui.Center).Gap(c.Theme().Space(1)).Children(func() {
					components.Spinner(c, components.SpinnerRing)
					components.Text(c, s.text("正在读取参数…")).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			}
			if p.dispatchErr != "" {
				components.Text(c, p.dispatchErr).Wrap().FillWidth().FontSize(12).TextColor(c.Theme().Danger)
			}
			scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0).MaxHeight(c.Theme().Space(60))
			scroll.Children(func() {
				ui.Column(c).FillWidth().Shrink(0).Gap(c.Theme().Space(1.5)).Disabled(p.dispatchSubmitting).Children(func() {
					for _, in := range p.dispatchInputs {
						s.dispatchInput(c, in)
					}
				})
			})
			problem := s.dispatchProblem()
			if problem != "" && p.dispatchErr == "" && !p.dispatchLoading {
				components.Text(c, problem).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().Wrap()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(c.Theme().Space(1)).Children(func() {
				if components.Button(c, s.text("取消"), components.ButtonGhost).Disabled(p.dispatchSubmitting).Clicked() {
					p.dispatchOpen = false
				}
				label := s.text("运行")
				if p.dispatchSubmitting {
					label = s.text("正在提交…")
				}
				submit := components.Button(c, label, components.ButtonPrimary).Disabled(p.dispatchLoading || p.dispatchSubmitting || problem != "" || p.busy != "")
				if submit.Clicked() {
					s.submitDispatch()
				}
			})
		})
	})
}

func (s *settings) dispatchInput(c *ui.Context, in workflows.WorkflowInput) {
	p := &s.flows
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Children(func() {
		label := in.Name
		if in.Required {
			label += " *"
		}
		components.Text(c, label).FontSize(12).Bold()
		if in.Description != "" {
			components.Text(c, in.Description).FontSize(11).Wrap().TextColor(t.TextMuted)
		}
		switch in.Type {
		case "boolean":
			on := p.dispatchBool[in.Name]
			if components.Switch(c, &on, "").Changed() {
				p.dispatchBool[in.Name] = on
			}
		case "choice":
			value := p.dispatchValues[in.Name]
			if settingsSelect(c, &value, in.Name, in.Options, func(v string) string { return v }).Changed() {
				p.dispatchValues[in.Name] = value
			}
		default:
			value := p.dispatchValues[in.Name]
			components.TextBox(c, &value, components.TextBoxOptions{}).FillWidth().Label(in.Name)
			if value != p.dispatchValues[in.Name] {
				p.dispatchValues[in.Name] = value
			}
		}
	})
}

// workflowByID is the workflow definition with id, or nil for 0 (all).
func (s *settings) workflowByID(id int64) *workflows.Workflow {
	if id == 0 {
		return nil
	}
	for i := range s.flows.workflows {
		if s.flows.workflows[i].ID == id {
			return &s.flows.workflows[i]
		}
	}
	return nil
}

// --- small helpers ----------------------------------------------------

// flowRunCountLabel describes the run page without implying that the visible
// rows are the whole history. The list reads the first page only.
func (s *settings) flowRunCountLabel(shown, total int) string {
	if total < shown {
		total = shown
	}
	if total > shown {
		return fmt.Sprintf(s.text("最近 %d 条 · 共 %d 条运行"), shown, total)
	}
	return fmt.Sprintf(s.text("共 %d 条运行"), total)
}

func flowStatusColor(c *ui.Context, status, conclusion string) ui.Color {
	t := c.Theme()
	switch conclusion {
	case "success":
		return t.Success
	case "failure", "timed_out", "startup_failure":
		return t.Danger
	case "cancelled", "skipped":
		return t.TextMuted
	case "action_required", "stale":
		return t.Warning
	}
	switch status {
	case "in_progress":
		return t.Accent
	case "queued", "waiting", "pending", "requested":
		return t.Warning
	}
	return t.TextMuted
}

func (s *settings) flowStatusText(status, conclusion string) string {
	switch conclusion {
	case "success":
		return s.text("成功")
	case "failure":
		return s.text("失败")
	case "timed_out":
		return s.text("超时")
	case "cancelled":
		return s.text("已取消")
	case "skipped":
		return s.text("已跳过")
	case "startup_failure":
		return s.text("启动失败")
	case "neutral":
		return s.text("中立")
	case "action_required":
		return s.text("需要处理")
	case "stale":
		return s.text("已过期")
	}
	switch status {
	case "in_progress":
		return s.text("进行中")
	case "queued":
		return s.text("排队中")
	case "waiting", "pending", "requested":
		return s.text("等待中")
	case "completed":
		return s.text("已完成")
	}
	if status == "" {
		return s.text("未知")
	}
	return status
}

func flowWhen(value string) string {
	if value == "" {
		return ""
	}
	if ts, err := time.Parse(time.RFC3339, value); err == nil {
		return ts.Local().Format("2006-01-02 15:04")
	}
	return value
}

func flowDuration(start, end string) string {
	if start == "" || end == "" {
		return ""
	}
	a, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return ""
	}
	b, err := time.Parse(time.RFC3339, end)
	if err != nil {
		return ""
	}
	d := b.Sub(a)
	if d < 0 {
		return ""
	}
	if d < time.Minute {
		return itoa(int64(d/time.Second)) + "s"
	}
	return itoa(int64(d/time.Minute)) + "m" + itoa(int64((d%time.Minute)/time.Second)) + "s"
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
