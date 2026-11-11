package main

import (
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

// workflowsPanel is the Workflows page's state for the selected repository: the
// hosting target, its workflow definitions and runs, the chosen run's jobs and
// each job's step logs, plus the token and manual-dispatch dialogs.
type workflowsPanel struct {
	repoPath  string
	target    workflows.WorkflowTarget
	targetErr string
	account   workflows.WorkflowAccount

	loading     bool
	listLoading bool
	workflows   []workflows.Workflow
	listErr     string

	workflowID  int64 // 0 shows every workflow's runs
	runsLoading bool
	runs        []workflows.WorkflowRun
	runsErr     string

	runID       int64
	run         workflows.WorkflowRun
	jobsLoading bool
	jobs        workflows.WorkflowJobs
	jobsErr     string

	graphs       map[int64]workflows.WorkflowGraph
	graphLoading map[int64]bool
	graphErr     map[int64]string

	jobID      int64
	logs       map[int64]workflows.WorkflowJobLogs
	logErr     map[int64]string
	logLoading map[int64]bool

	tokenOpen  bool
	tokenInput string
	tokenErr   string

	dispatchOpen     bool
	dispatchLoading  bool
	dispatchErr      string
	dispatchWorkflow workflows.Workflow
	dispatchRef      string
	dispatchInputs   []workflows.WorkflowInput
	dispatchValues   map[string]string
	dispatchBool     map[string]bool

	busy string

	// pollTimer refreshes an active run list every ten seconds, like Wails.
	pollTimer *time.Timer
}

func (s *settings) flowService() *workflows.WorkflowService {
	if s.flowSvc == nil {
		s.flowSvc = workflows.NewWorkflowService()
	}
	return s.flowSvc
}

// openWorkflows prepares the Workflows page for the worktree now shown, reading
// its repository's target and workflow list when they changed.
func (s *settings) openWorkflows() {
	path := s.overview.SelectedPath
	if path == "" {
		return
	}
	if s.flows.pollTimer != nil {
		s.flows.pollTimer.Stop()
		s.flows.pollTimer = nil
	}
	if s.flows.repoPath == path && (s.flows.loading || s.flows.targetErr != "" || s.flows.target.Platform != "") {
		return
	}
	s.flows = workflowsPanel{
		repoPath:     path,
		loading:      true,
		logs:         map[int64]workflows.WorkflowJobLogs{},
		logErr:       map[int64]string{},
		logLoading:   map[int64]bool{},
		graphs:       map[int64]workflows.WorkflowGraph{},
		graphLoading: map[int64]bool{},
		graphErr:     map[int64]string{},
	}
	go func() {
		git := s.aiGit()
		urls, err := git.RemoteURLs(path)
		var target workflows.WorkflowTarget
		problem := ""
		switch {
		case err != nil:
			problem = err.Error()
		case len(urls) == 0:
			problem = s.text("该仓库没有远程仓库，无法读取工作流")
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
				problem = s.text("该仓库没有远程仓库，无法读取工作流")
			} else if target, err = s.flowService().ResolveTarget(name, raw); err != nil {
				problem = err.Error()
			}
		}
		var account workflows.WorkflowAccount
		if problem == "" {
			account, _ = s.flowService().Account(target)
		}
		mygo.RunOnMain(func() {
			s.flows.loading = false
			s.flows.target = target
			s.flows.targetErr = problem
			s.flows.account = account
			s.invalidate()
			if problem == "" {
				s.loadWorkflows()
			}
		})
	}()
}

// reloadWorkflows resets the page, dropping the cache, and reads again.
func (s *settings) reloadWorkflows() {
	s.flows.repoPath = ""
	s.openWorkflows()
}

func (s *settings) loadWorkflows() {
	if s.flows.targetErr != "" {
		return
	}
	target := s.flows.target
	s.flows.listLoading = true
	s.flows.listErr = ""
	s.invalidate()
	go func() {
		list, err := s.flowService().ListWorkflows(target, 1)
		mygo.RunOnMain(func() {
			s.flows.listLoading = false
			if err != nil {
				s.flows.listErr = err.Error()
			} else {
				s.flows.workflows = list.Workflows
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
	target := s.flows.target
	s.flows.runsLoading = true
	s.flows.runsErr = ""
	s.invalidate()
	go func() {
		runs, err := s.flowService().ListRuns(target, workflowID, "", 1)
		mygo.RunOnMain(func() {
			s.flows.runsLoading = false
			if err != nil {
				s.flows.runsErr = err.Error()
			} else {
				s.flows.runs = runs.Runs
				found := false
				for _, run := range runs.Runs {
					if run.ID == s.flows.runID {
						found = true
					}
				}
				if !found {
					s.flows.runID = 0
					s.flows.run = workflows.WorkflowRun{}
					s.flows.jobs = workflows.WorkflowJobs{}
				}
				s.scheduleRunPoll()
			}
			s.invalidate()
		})
	}()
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
	if !active || s.content != contentWorkflows {
		return
	}
	p.pollTimer = time.AfterFunc(10*time.Second, func() {
		mygo.RunOnMain(func() {
			if s.content != contentWorkflows {
				return
			}
			s.loadRuns(s.flows.workflowID)
		})
	})
}

// flowRunActive reports whether a run can still change.
func flowRunActive(run workflows.WorkflowRun) bool {
	switch run.Status {
	case "in_progress", "queued", "waiting", "pending":
		return true
	}
	return false
}

// selectRun expands a run to show its jobs graph, or collapses it when it is
// already open. Selecting a job opens the detail pane; the run list itself
// stays full width until then.
func (s *settings) selectRun(run workflows.WorkflowRun) {
	if s.flows.runID == run.ID {
		s.flows.runID = 0
		s.flows.run = workflows.WorkflowRun{}
		s.flows.jobs = workflows.WorkflowJobs{}
		s.flows.jobsErr = ""
		s.flows.jobID = 0
		s.invalidate()
		return
	}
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
	if s.flows.targetErr != "" || runID == 0 {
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
	go func() {
		graph, err := s.flowService().Graph(target, runID)
		mygo.RunOnMain(func() {
			s.flows.graphLoading[runID] = false
			if err != nil {
				s.flows.graphErr[runID] = err.Error()
			} else {
				s.flows.graphs[runID] = graph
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
	s.flows.jobsLoading = true
	s.flows.jobsErr = ""
	s.invalidate()
	go func() {
		jobs, err := s.flowService().Jobs(target, runID)
		mygo.RunOnMain(func() {
			if s.flows.runID != runID {
				return
			}
			s.flows.jobsLoading = false
			if err != nil {
				s.flows.jobsErr = err.Error()
			} else {
				s.flows.jobs = jobs
			}
			s.invalidate()
		})
	}()
}

func (s *settings) loadLogs(jobID int64) {
	if jobID == 0 || s.flows.logLoading[jobID] {
		return
	}
	if _, ok := s.flows.logs[jobID]; ok {
		return
	}
	if s.flows.logErr == nil {
		s.flows.logErr = map[int64]string{}
	}
	if s.flows.logLoading == nil {
		s.flows.logLoading = map[int64]bool{}
	}
	target, runID := s.flows.target, s.flows.runID
	s.flows.logLoading[jobID] = true
	s.invalidate()
	go func() {
		logs, err := s.flowService().JobLogs(target, runID, jobID)
		mygo.RunOnMain(func() {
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
	svc, target := s.flowService(), s.flows.target
	s.flows.busy = kind
	s.invalidate()
	go func() {
		var err error
		switch kind {
		case "rerun":
			err = svc.Rerun(target, runID)
		case "cancel":
			err = svc.Cancel(target, runID)
		}
		mygo.RunOnMain(func() {
			s.flows.busy = ""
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

func (s *settings) saveFlowToken() {
	token := strings.TrimSpace(s.flows.tokenInput)
	if token == "" {
		s.flows.tokenErr = s.text("请输入 GitHub 令牌")
		s.invalidate()
		return
	}
	svc, target := s.flowService(), s.flows.target
	s.flows.tokenErr = ""
	go func() {
		account, err := svc.SaveToken(target, token)
		mygo.RunOnMain(func() {
			if err != nil {
				s.flows.tokenErr = err.Error()
			} else {
				s.flows.account = account
				s.flows.tokenOpen = false
				s.flows.tokenInput = ""
				s.reloadWorkflows()
			}
			s.invalidate()
		})
	}()
}

func (s *settings) deleteFlowToken() {
	svc, target := s.flowService(), s.flows.target
	go func() {
		account, err := svc.DeleteToken(target)
		mygo.RunOnMain(func() {
			if err != nil {
				s.flows.tokenErr = err.Error()
			} else {
				s.flows.account = account
				s.reloadWorkflows()
			}
			s.invalidate()
		})
	}()
}

func (s *settings) openDispatch(w workflows.Workflow) {
	s.flows.dispatchOpen = true
	s.flows.dispatchWorkflow = w
	s.flows.dispatchErr = ""
	s.flows.dispatchInputs = nil
	s.flows.dispatchValues = map[string]string{}
	s.flows.dispatchBool = map[string]bool{}
	if s.flows.dispatchRef == "" {
		s.flows.dispatchRef = "main"
	}
	s.loadDispatchInputs()
}

func (s *settings) loadDispatchInputs() {
	w := s.flows.dispatchWorkflow
	if w.ID == 0 {
		return
	}
	svc, target, ref := s.flowService(), s.flows.target, s.flows.dispatchRef
	s.flows.dispatchLoading = true
	s.flows.dispatchErr = ""
	s.invalidate()
	go func() {
		inputs, err := svc.Inputs(target, w.Path, ref)
		mygo.RunOnMain(func() {
			s.flows.dispatchLoading = false
			if err != nil {
				s.flows.dispatchErr = err.Error()
			} else {
				s.flows.dispatchInputs = inputs
				for _, in := range inputs {
					if in.Type == "boolean" {
						s.flows.dispatchBool[in.Name] = in.Default == "true"
					} else if _, ok := s.flows.dispatchValues[in.Name]; !ok {
						s.flows.dispatchValues[in.Name] = in.Default
					}
				}
			}
			s.invalidate()
		})
	}()
}

func (s *settings) submitDispatch() {
	w := s.flows.dispatchWorkflow
	svc, target := s.flowService(), s.flows.target
	ref := s.flows.dispatchRef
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
	s.flows.dispatchLoading = true
	s.flows.dispatchErr = ""
	s.invalidate()
	go func() {
		err := svc.Dispatch(target, w.ID, ref, inputs)
		mygo.RunOnMain(func() {
			s.flows.dispatchLoading = false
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

func (s *settings) workflowsPage(c *ui.Context) {
	if s.overview.SelectedPath == "" {
		s.repositoryMessage(c, s.text("从侧边栏选择项目以查看工作流"))
		return
	}
	if s.flows.repoPath != s.overview.SelectedPath {
		s.openWorkflows()
	}
	t := c.Theme()
	ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		s.workflowSidebar(c)
		ui.Box(c).Width(1).Shrink(0).FillHeight().Background(t.Border)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() { s.workflowRunsPane(c) })
		if s.flows.jobID != 0 {
			ui.Box(c).Width(1).Shrink(0).FillHeight().Background(t.Border)
			s.workflowJobDetailPane(c)
		}
	})
	s.workflowTokenDialog(c)
	s.workflowDispatchDialog(c)
}

func (s *settings) workflowSidebar(c *ui.Context) {
	t := c.Theme()
	p := &s.flows
	ui.Column(c).Width(t.Space(56)).Shrink(0).FillHeight().MinWidth(0).Gap(t.Space(1)).
		Padding(t.Space(2), 0, t.Space(2), 0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Icon(c, lucide.Workflow()).Size(15, 15).Shrink(0).TextColor(t.Accent)
			components.Text(c, s.text("工作流")).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if len(p.workflows) > 0 {
				components.Text(c, itoa(int64(len(p.workflows)))).FontSize(11).TextColor(t.TextMuted)
			}
			if sidebar.IconButton(c, lucide.RefreshCw(), s.text("刷新")).Label(s.text("刷新")).Clicked() {
				s.reloadWorkflows()
			}
			if p.account.Configured {
				if sidebar.IconButton(c, lucide.KeyRound(), s.text("GitHub 令牌")).Label(s.text("GitHub 令牌")).Clicked() {
					p.tokenOpen = true
					p.tokenErr = ""
				}
			}
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		switch {
		case p.loading:
			ui.Column(c).Grow(1).FillWidth().Center().Children(func() { components.Spinner(c, components.SpinnerRing) })
			return
		case p.targetErr != "":
			s.workflowNotice(c, lucide.CircleDot(), s.text("无法读取工作流"), p.targetErr, "", nil)
			return
		case p.target.Platform != "github":
			s.workflowNotice(c, lucide.Globe(), s.text("该平台仅支持网页"), s.text("该平台暂不支持管理工作流，仅可打开网页。"), s.text("打开网页"), func() {
				mygo.Shell.OpenExternal(p.target.WebURL)
			})
			return
		case !p.account.Configured:
			s.workflowNotice(c, lucide.KeyRound(), s.text("需要 GitHub 令牌"), s.text("配置后可读取与运行工作流。"), s.text("配置 GitHub 令牌"), func() {
				p.tokenOpen = true
				p.tokenErr = ""
			})
			return
		}
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Padding(t.Space(1), 0, t.Space(1), 0).Children(func() {
				s.workflowRow(c, 0, s.text("全部"), s.text("所有工作流"), "", true)
				for _, w := range p.workflows {
					s.workflowRow(c, w.ID, w.Name, w.Path, w.State, false)
				}
				if p.listLoading {
					components.Text(c, s.text("正在读取工作流…")).FontSize(12).TextColor(t.TextMuted).Padding(t.Space(1), t.Space(2))
				}
				if len(p.workflows) == 0 && !p.listLoading && p.listErr == "" {
					components.Text(c, s.text("该仓库没有工作流。")).Wrap().FillWidth().FontSize(12).TextColor(t.TextMuted).Padding(t.Space(1), t.Space(2))
				}
				if p.listErr != "" {
					components.Text(c, p.listErr).Wrap().FillWidth().FontSize(12).TextColor(t.Danger).Padding(t.Space(1), t.Space(2))
				}
			})
		})
	})
}

// workflowNotice is a small inline state card for the workflow rail.
func (s *settings) workflowNotice(c *ui.Context, icon *ui.SVG, title, body, action string, run func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1.5)).AlignItems(ui.Start).
		Padding(t.Space(2), t.Space(1)).Children(func() {
		components.Icon(c, icon).Size(t.Space(6), t.Space(6)).TextColor(t.Accent)
		components.Text(c, title).FontSize(12).Bold()
		components.Text(c, body).FontSize(11).Wrap().FillWidth().TextColor(t.TextMuted)
		if action != "" && run != nil {
			if components.Button(c, action, components.ButtonSecondary).Clicked() {
				run()
			}
		}
	})
}

func (s *settings) workflowRow(c *ui.Context, id int64, name, path, state string, all bool) {
	t := c.Theme()
	selected := s.flows.workflowID == id
	row := ui.ButtonBase(c).FillWidth().Shrink(0).Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).Label(name)
	if selected {
		row.Background(t.Accent.Alpha(.12))
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Accent, 1)
		})
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	icon := lucide.GitBranch
	if all {
		icon = lucide.Layers
	}
	iconColor := t.TextMuted
	if selected {
		iconColor = t.Accent
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
			components.Icon(c, icon()).Size(14, 14).Shrink(0).TextColor(iconColor)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				components.Text(c, name).FontSize(12.5).SingleLine().Ellipsis("…")
				if path != "" {
					components.Text(c, path).FontSize(10).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
				}
			})
			if state != "" && state != "active" {
				components.Text(c, s.text("已禁用")).FontSize(10).TextColor(t.Warning)
			}
		})
	})
	if row.Clicked() {
		s.loadRuns(id)
		c.Invalidate()
	}
}

func (s *settings) workflowRunsPane(c *ui.Context) {
	t := c.Theme()
	p := &s.flows
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Padding(t.Space(2)).Children(func() {
		title := s.text("全部运行")
		subtitle := s.text("所有运行记录")
		var selectedWorkflow *workflows.Workflow
		if w := s.workflowByID(p.workflowID); w != nil {
			title = w.Name
			subtitle = w.Path
			selectedWorkflow = w
		}
		ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Padding(0, 0, t.Space(1.5), 0).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
				components.Text(c, title).Bold().FontSize(14).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				if len(p.runs) > 0 {
					components.Text(c, itoa(int64(len(p.runs)))).FontSize(11).TextColor(t.TextMuted)
				}
				if selectedWorkflow != nil {
					if components.Button(c, s.text("运行工作流"), components.ButtonPrimary).Shrink(0).Disabled(p.busy != "" || !p.account.Configured).Clicked() {
						s.openDispatch(*selectedWorkflow)
					}
				}
				if sidebar.IconButton(c, lucide.RefreshCw(), s.text("刷新")).Label(s.text("刷新")).Clicked() {
					s.loadRuns(p.workflowID)
				}
			})
			if subtitle != "" {
				components.Text(c, subtitle).FontSize(11).SingleLine().Ellipsis("…").TextColor(t.TextMuted)
			}
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border)
		if p.target.Platform != "github" || p.targetErr != "" {
			return
		}
		if p.runsLoading && len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Children(func() { components.Spinner(c, components.SpinnerRing) })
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
		if len(p.runs) == 0 {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(1.5)).Padding(t.Space(4)).Children(func() {
				components.Icon(c, lucide.Play()).Size(t.Space(7), t.Space(7)).TextColor(t.TextMuted.Alpha(.45))
				components.Text(c, s.text("还没有运行记录。")).FontSize(13).Bold()
				components.Text(c, s.text("运行一次工作流，结果会出现在这里。")).FontSize(11).Wrap().TextAlign(ui.Center).TextColor(t.TextMuted)
				if selectedWorkflow != nil {
					if components.Button(c, s.text("运行工作流"), components.ButtonPrimary).Disabled(!p.account.Configured).Clicked() {
						s.openDispatch(*selectedWorkflow)
					}
				}
			})
			return
		}
		scroll := components.ScrollView(c, components.ScrollViewOptions{}).FillWidth().Grow(1).MinHeight(0)
		scroll.Children(func() {
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Padding(t.Space(1), 0, t.Space(1), 0).Children(func() {
				for _, run := range p.runs {
					s.workflowRunRow(c, run)
				}
			})
		})
	})
}

func (s *settings) workflowRunRow(c *ui.Context, run workflows.WorkflowRun) {
	t := c.Theme()
	expanded := s.flows.runID == run.ID
	ui.Column(c).FillWidth().Shrink(0).Children(func() {
		row := ui.ButtonBase(c).FillWidth().Shrink(0).Padding(t.Space(1.5), t.Space(1.5)).Radius(t.Radius).Label(run.Title)
		if expanded {
			row.Background(t.Accent.Alpha(.08))
			row.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Accent, 1)
			})
		} else if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		meta := s.flowWorkflowName(run.WorkflowID)
		if run.Branch != "" {
			meta += " / " + run.Branch
		}
		meta += " / #" + itoa(int64(run.Number)) + " / " + run.Event
		row.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
				components.Icon(c, lucide.GitBranch()).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
						components.Text(c, run.Title).SingleLine().Ellipsis("…").FontSize(13).Bold().Grow(1).MinWidth(0)
						s.flowStatusBadge(c, run.Status, run.Conclusion)
					})
					components.Text(c, meta).SingleLine().Ellipsis("…").FontSize(11).TextColor(t.TextMuted)
				})
				ui.Column(c).Shrink(0).AlignItems(ui.End).Gap(1).Children(func() {
					components.Text(c, flowWhen(run.CreatedAt)).FontSize(10).TextColor(t.TextMuted)
					if d := flowDuration(run.CreatedAt, run.UpdatedAt); d != "" {
						components.Text(c, d).FontSize(10).TextColor(t.TextMuted)
					}
				})
				more := components.IconButton(c, lucide.Ellipsis(), s.text("运行操作"), components.IconButtonCompact)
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
	})
}

// workflowRunExpanded is a run's inline disclosure: the jobs dependency canvas
// and its job rows, exactly where Wails shows the graph.
func (s *settings) workflowRunExpanded(c *ui.Context, run workflows.WorkflowRun) {
	t := c.Theme()
	p := &s.flows
	ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(1)).Padding(t.Space(0.5), t.Space(1), t.Space(1.5), t.Space(1)).
		Children(func() {
			if p.graphLoading[run.ID] {
				ui.Row(c).FillWidth().Height(t.Space(56)).Center().Children(func() {
					components.Spinner(c, components.SpinnerRing)
				})
			} else {
				s.workflowGraphCanvas(c, p.graphs[run.ID], p.jobs.Jobs, p.jobID)
			}
			if msg := p.graphErr[run.ID]; msg != "" {
				components.Text(c, s.text("依赖不可用，仅显示任务。")+" "+msg).FontSize(10).Wrap().TextColor(t.TextMuted)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Padding(0, t.Space(1)).Children(func() {
				components.Text(c, s.text("任务")).FontSize(11).TextColor(t.TextMuted).Grow(1)
				components.Text(c, itoa(int64(len(p.jobs.Jobs)))).FontSize(10).TextColor(t.TextMuted)
			})
			if p.jobsLoading && len(p.jobs.Jobs) == 0 {
				components.Text(c, s.text("正在读取任务…")).FontSize(11).TextColor(t.TextMuted)
				return
			}
			if p.jobsErr != "" {
				components.Text(c, p.jobsErr).Wrap().FillWidth().FontSize(11).TextColor(t.Danger)
				return
			}
			ui.Column(c).FillWidth().Shrink(0).Gap(t.Space(0.5)).Children(func() {
				for _, job := range p.jobs.Jobs {
					s.workflowJobRow(c, job)
				}
				if len(p.jobs.Jobs) == 0 {
					components.Text(c, s.text("没有任务。")).FontSize(11).TextColor(t.TextMuted)
				}
			})
		})
}

// workflowRunMenu offers a run's actions from its row.
func (s *settings) workflowRunMenu(m *ui.Menu, run workflows.WorkflowRun) {
	if m.Item(s.text("重跑")).Chosen() {
		s.runWorkflowAction("rerun", run.ID)
	}
	if run.Status != "completed" && m.Item(s.text("取消")).Chosen() {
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
		components.Text(c, s.flowStatusText(status, conclusion)).FontSize(10).TextColor(color)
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
	ui.Column(c).Width(t.Space(96)).Shrink(0).FillHeight().Padding(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			s.flowStatusBadge(c, job.Status, job.Conclusion)
			components.Text(c, job.Name).Bold().FontSize(13).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			if sidebar.IconButton(c, lucide.X(), s.text("关闭")).Label(s.text("关闭")).Clicked() {
				p.jobID = 0
				c.Invalidate()
			}
		})
		meta := s.flowWorkflowName(p.run.WorkflowID) + " / #" + itoa(int64(p.run.Number)) + " / " + p.run.Branch
		components.Text(c, meta).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		timing := s.flowStatusText(job.Status, job.Conclusion)
		if d := flowDuration(job.StartedAt, job.CompletedAt); d != "" {
			timing += " / " + d
		}
		components.Text(c, timing).FontSize(10).TextColor(t.TextMuted)
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(t.Border).Margin(t.Space(1), 0, 0, 0)
		if len(job.Steps) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(t.Space(1)).Padding(t.Space(1), 0, 0, 0).Children(func() {
				for _, step := range job.Steps {
					ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(0.75)).
						Padding(t.Space(0.25), t.Space(1)).Radius(t.Space(2.5)).Background(t.SurfaceHover).Children(func() {
						ui.Box(c).Size(t.Space(1), t.Space(1)).Radius(t.Space(0.5)).Shrink(0).
							Background(flowStatusColor(c, step.Status, step.Conclusion))
						components.Text(c, step.Name).FontSize(10).TextColor(t.TextMuted)
					})
				}
			})
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Padding(t.Space(1), 0, t.Space(0.5), 0).Children(func() {
			components.Text(c, s.text("日志")).FontSize(11).TextColor(t.TextMuted).Grow(1)
		})
		s.workflowLogView(c)
	})
}
func (s *settings) workflowJobRow(c *ui.Context, job workflows.WorkflowJob) {
	t := c.Theme()
	selected := s.flows.jobID == job.ID
	row := ui.ButtonBase(c).FillWidth().Shrink(0).Padding(t.Space(1), t.Space(1.5)).Radius(t.Radius).Label(job.Name)
	if selected {
		row.Background(t.Accent.Alpha(.12))
		row.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Accent, 1)
		})
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
			ui.Box(c).Size(t.Space(1.5), t.Space(1.5)).Radius(t.Space(0.75)).Shrink(0).
				Background(flowStatusColor(c, job.Status, job.Conclusion))
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				components.Text(c, job.Name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12)
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
					components.Text(c, s.flowStatusText(job.Status, job.Conclusion)).FontSize(10).
						TextColor(flowStatusColor(c, job.Status, job.Conclusion))
					if d := flowDuration(job.StartedAt, job.CompletedAt); d != "" {
						components.Text(c, d).FontSize(10).TextColor(t.TextMuted)
					}
				})
			})
		})
	})
	if row.Clicked() {
		s.flows.jobID = job.ID
		s.loadLogs(job.ID)
		c.Invalidate()
	}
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
	if msg := p.logErr[p.jobID]; msg != "" {
		components.Text(c, msg).Wrap().FillWidth().FontSize(12).TextColor(t.Danger)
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

func (s *settings) workflowTokenDialog(c *ui.Context) {
	p := &s.flows
	if !p.tokenOpen {
		return
	}
	components.Dialog(c, &p.tokenOpen, components.DialogOptions{Label: s.text("GitHub 令牌")}, func(panel ui.Element) {
		panel.Width(c.Theme().Space(90)).Padding(c.Theme().Space(4)).Gap(c.Theme().Space(2)).Children(func() {
			components.Text(c, s.text("GitHub 令牌")).Bold()
			components.Text(c, s.text("令牌仅保存在系统凭据库，用于读取与管理工作流。")).FontSize(12).Wrap().TextColor(c.Theme().TextMuted)
			value := p.tokenInput
			components.TextBox(c, &value, components.TextBoxOptions{}).FillWidth().Password().Label(s.text("GitHub 令牌"))
			if value != p.tokenInput {
				p.tokenInput = value
			}
			if p.tokenErr != "" {
				components.Text(c, p.tokenErr).Wrap().FillWidth().FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(c.Theme().Space(1)).Children(func() {
				if p.account.Configured {
					if components.Button(c, s.text("移除令牌"), components.ButtonGhost).Clicked() {
						s.deleteFlowToken()
					}
				}
				if components.Button(c, s.text("保存"), components.ButtonPrimary).Clicked() {
					s.saveFlowToken()
				}
			})
		})
	})
}

func (s *settings) workflowDispatchDialog(c *ui.Context) {
	p := &s.flows
	if !p.dispatchOpen {
		return
	}
	components.Dialog(c, &p.dispatchOpen, components.DialogOptions{Label: s.text("运行工作流")}, func(panel ui.Element) {
		panel.Width(c.Theme().Space(100)).Padding(c.Theme().Space(4)).Gap(c.Theme().Space(2)).Children(func() {
			components.Text(c, p.dispatchWorkflow.Name).Bold()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(c.Theme().Space(1)).Children(func() {
				components.Text(c, s.text("分支")).Shrink(0).FontSize(12).TextColor(c.Theme().TextMuted)
				ref := p.dispatchRef
				components.TextBox(c, &ref, components.TextBoxOptions{}).Grow(1).Label(s.text("分支")).Placeholder("main")
				if ref != p.dispatchRef {
					p.dispatchRef = ref
				}
				if components.Button(c, s.text("加载参数"), components.ButtonSecondary).Shrink(0).Clicked() {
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
				ui.Column(c).FillWidth().Shrink(0).Gap(c.Theme().Space(1.5)).Children(func() {
					for _, in := range p.dispatchInputs {
						s.dispatchInput(c, in)
					}
				})
			})
			ui.Row(c).FillWidth().Justify(ui.End).Gap(c.Theme().Space(1)).Children(func() {
				if components.Button(c, s.text("取消"), components.ButtonGhost).Clicked() {
					p.dispatchOpen = false
				}
				submit := components.Button(c, s.text("运行"), components.ButtonPrimary).Disabled(p.dispatchLoading)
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

func flowStatusColor(c *ui.Context, status, conclusion string) ui.Color {
	t := c.Theme()
	switch conclusion {
	case "success":
		return t.Success
	case "failure", "timed_out", "startup_failure":
		return t.Danger
	case "cancelled", "skipped":
		return t.TextMuted
	}
	switch status {
	case "in_progress":
		return t.Accent
	case "queued", "waiting", "pending":
		return t.Warning
	case "completed":
		return t.Success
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
	}
	switch status {
	case "in_progress":
		return s.text("进行中")
	case "queued":
		return s.text("排队中")
	case "waiting", "pending":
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
