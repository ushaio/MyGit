package main

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/kit"
	"mygit/workflows"
)

// The canvas is a compact version of Wails' workflow graph: YAML jobs become
// nodes, `needs` draw the edges, and runtime jobs are matched onto them.

const (
	flowNodeWidth            = 210
	flowNodeHeight           = 54
	flowNodeHeaderHeight     = 30
	flowNodeJobHeight        = 44
	flowColumnGap            = 40
	flowRowGap               = 14
	flowCanvasPad            = 16
	flowCanvasMaxHeightUnits = 80
)

type flowGraphNode struct {
	id    string
	name  string
	jobs  []workflows.WorkflowJob
	needs []string
	rank  int
	x, y  float32
	w, h  float32
}

type flowGraphEdge struct {
	source *flowGraphNode
	target *flowGraphNode
}

type flowGraphLayout struct {
	nodes  []*flowGraphNode
	edges  []flowGraphEdge
	width  float32
	height float32
}

var flowExpression = regexp.MustCompile(`\$\{\{.*?\}\}`)

func flowDefinitionName(def workflows.WorkflowGraphNode) string {
	if strings.TrimSpace(def.Name) != "" {
		return def.Name
	}
	return def.ID
}

func flowDefinitionMatches(name string, def workflows.WorkflowGraphNode) bool {
	template := flowDefinitionName(def)
	if name == template {
		return true
	}
	parts := flowExpression.Split(template, -1)
	for index := range parts {
		parts[index] = regexp.QuoteMeta(parts[index])
	}
	pattern := "^" + strings.Join(parts, ".+?") + `(?: \(.*\))?$`
	ok, err := regexp.MatchString(pattern, name)
	return err == nil && ok
}

// buildFlowGraphLayout mirrors the Wails builder: match runtime jobs to YAML
// definitions, rank the dependency DAG into columns and stack each column.
func buildFlowGraphLayout(jobs []workflows.WorkflowJob, definitions []workflows.WorkflowGraphNode) flowGraphLayout {
	layout := flowGraphLayout{}
	nodes := make([]*flowGraphNode, 0, len(definitions)+len(jobs))
	for _, def := range definitions {
		needs := make([]string, 0, len(def.Needs))
		for _, need := range def.Needs {
			needs = append(needs, "definition:"+need)
		}
		nodes = append(nodes, &flowGraphNode{
			id: "definition:" + def.ID, name: flowDefinitionName(def), needs: needs,
			w: flowNodeWidth, h: flowNodeHeight,
		})
	}
	// Attach runtime jobs to the one definition whose name they match; ambiguous
	// or reused-workflow jobs stay separate nodes.
	for _, job := range jobs {
		attached := -1
		for index, node := range nodes {
			if !strings.HasPrefix(node.id, "definition:") {
				continue
			}
			if job.Name == node.name {
				if attached == -1 {
					attached = index
				} else {
					attached = -2
				}
			}
		}
		if attached < 0 {
			matches := 0
			for index, node := range nodes {
				if !strings.HasPrefix(node.id, "definition:") {
					continue
				}
				if flowDefinitionMatches(job.Name, definitions[index]) {
					attached = index
					matches++
				}
			}
			if matches != 1 {
				attached = -1
			}
		}
		if attached >= 0 {
			nodes[attached].jobs = append(nodes[attached].jobs, job)
			continue
		}
		nodes = append(nodes, &flowGraphNode{
			id: "job:" + itoa(job.ID), name: job.Name, jobs: []workflows.WorkflowJob{job},
			w: flowNodeWidth, h: flowNodeHeight,
		})
	}

	byID := make(map[string]*flowGraphNode, len(nodes))
	for _, node := range nodes {
		byID[node.id] = node
	}
	ranked := make(map[string]bool, len(nodes))
	for len(ranked) < len(nodes) {
		advanced := false
		for _, node := range nodes {
			if ranked[node.id] {
				continue
			}
			ready := true
			rank := 0
			for _, need := range node.needs {
				source, ok := byID[need]
				if !ok {
					continue
				}
				if !ranked[need] {
					ready = false
					break
				}
				if source.rank+1 > rank {
					rank = source.rank + 1
				}
			}
			if !ready {
				continue
			}
			node.rank = rank
			ranked[node.id] = true
			advanced = true
		}
		if !advanced {
			for _, node := range nodes {
				if !ranked[node.id] {
					node.rank = 0
					ranked[node.id] = true
				}
			}
		}
	}

	columns := map[int][]*flowGraphNode{}
	maxRank := 0
	for _, node := range nodes {
		if len(node.jobs) > 1 {
			node.h = 2 + flowNodeHeaderHeight + float32(len(node.jobs))*flowNodeJobHeight
		}
		columns[node.rank] = append(columns[node.rank], node)
		if node.rank > maxRank {
			maxRank = node.rank
		}
	}
	columnHeight := make(map[int]float32, maxRank+1)
	for rank := 0; rank <= maxRank; rank++ {
		var height float32
		for _, node := range columns[rank] {
			if height > 0 {
				height += flowRowGap
			}
			height += node.h
		}
		columnHeight[rank] = height
	}
	contentHeight := float32(flowNodeHeight)
	for _, height := range columnHeight {
		if height > contentHeight {
			contentHeight = height
		}
	}
	for rank := 0; rank <= maxRank; rank++ {
		y := flowCanvasPad + (contentHeight-columnHeight[rank])/2
		for _, node := range columns[rank] {
			node.x = flowCanvasPad + float32(rank)*(flowNodeWidth+flowColumnGap)
			node.y = y
			y += node.h + flowRowGap
		}
	}

	for _, target := range nodes {
		seen := map[string]bool{}
		for _, need := range target.needs {
			if seen[need] {
				continue
			}
			seen[need] = true
			source, ok := byID[need]
			if !ok || source.x >= target.x {
				continue
			}
			layout.edges = append(layout.edges, flowGraphEdge{source: source, target: target})
		}
	}
	layout.nodes = nodes
	layout.width = flowCanvasPad*2 + float32(maxRank+1)*(flowNodeWidth+flowColumnGap) - flowColumnGap
	layout.height = flowCanvasPad*2 + contentHeight
	return layout
}

func (node *flowGraphNode) hasJob(id int64) bool {
	for _, job := range node.jobs {
		if job.ID == id {
			return true
		}
	}
	return false
}

// workflowGraphCanvas paints the dependency graph at its native, readable size
// inside a two-axis scroll view. It is the run's only task entry: a node with
// one runtime job opens that job's logs, and each row of a matrix node opens
// the job it names. Nodes are buttons, so the keyboard reaches them with Tab
// and the view scrolls to follow the focus.
func (s *settings) workflowGraphCanvas(c *ui.Context, graph workflows.WorkflowGraph, jobs []workflows.WorkflowJob, selectedJobID int64) {
	t := c.Theme()
	layout := buildFlowGraphLayout(jobs, graph.Nodes)
	height := min(layout.height, t.Space(flowCanvasMaxHeightUnits))
	height = max(height, t.Space(30))
	viewport := components.ScrollView(c, components.ScrollViewOptions{Axes: components.ScrollBoth}).
		FillWidth().Height(height).Shrink(0).Clip().Radius(t.Radius).
		Border(1, t.Border).Background(t.Background).Scrollbars(true)
	viewport.Label(s.text("任务依赖图"))
	viewport.Children(func() {
		canvas := ui.Box(c).Key("workflow-canvas").Width(layout.width).Height(layout.height).Shrink(0)
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			// A quiet dot grid makes the canvas read as a workspace, not a card.
			step := t.Space(4)
			for x := r.X + step; x < r.X+r.W; x += step {
				for y := r.Y + step; y < r.Y+r.H; y += step {
					p.Fill(ui.Rect{X: x, Y: y, W: 1, H: 1}, t.Border.Alpha(.45), 0.5)
				}
			}
			for _, edge := range layout.edges {
				x1 := r.X + edge.source.x + edge.source.w
				y1 := r.Y + edge.source.y + edge.source.h/2
				x2 := r.X + edge.target.x
				y2 := r.Y + edge.target.y + edge.target.h/2
				bend := (x1 + x2) / 2
				var path ui.Path
				path.MoveTo(x1, y1)
				path.CubeTo(bend, y1, bend, y2, x2, y2)
				p.StrokePath(&path, 1.2, t.TextMuted.Alpha(.4))
			}
		})
		canvas.Children(func() {
			for _, node := range layout.nodes {
				s.workflowGraphNode(c, node, selectedJobID)
			}
		})
	})
}

// workflowGraphNode draws one canvas node. A node holding a single runtime job
// is itself the button; a matrix node keeps a static header and makes each job
// row a button, so every expanded job is reachable with the pointer and Tab.
func (s *settings) workflowGraphNode(c *ui.Context, node *flowGraphNode, selectedJobID int64) {
	t := c.Theme()
	selected := node.hasJob(selectedJobID)
	background := t.Surface
	if selected {
		background = t.Accent.Alpha(.12)
	}
	edge := t.Border
	if selected {
		edge = t.Accent
	}
	switch len(node.jobs) {
	case 0:
		ui.Column(c).Key("flow-node:"+node.id).Absolute().Left(node.x).Top(node.y).
			Width(node.w).Height(node.h).Padding(t.Space(1.5), t.Space(2)).
			Gap(t.Space(0.5)).Background(background).Border(1, edge).Radius(t.Radius).
			Children(func() {
				components.Text(c, node.name).FontSize(11).Bold().SingleLine().Ellipsis("…")
				components.Text(c, s.text("尚未匹配任务")).FontSize(10).TextColor(t.TextMuted)
			})
	case 1:
		job := node.jobs[0]
		color := flowStatusColor(c, job.Status, job.Conclusion)
		status := s.flowStatusText(job.Status, job.Conclusion)
		subtitle := status
		if job.Name != node.name {
			subtitle = status + " · " + job.Name
		}
		b := ui.ButtonBase(c).Key("flow-node:"+node.id).Absolute().Left(node.x).Top(node.y).
			Width(node.w).Height(node.h).Padding(t.Space(1.5), t.Space(2)).Gap(t.Space(0.75)).Radius(t.Radius).
			Background(background).Border(1, edge).FocusRingOffset(-2).
			Label(job.Name + " · " + status)
		components.Tooltip(c, b, job.Name+" · "+status)
		if b.Hovered() && !selected {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
					ui.Box(c).Size(t.Space(1.25), t.Space(1.25)).Radius(t.Space(0.75)).Shrink(0).Background(color)
					components.Text(c, node.name).FontSize(12).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				})
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
					components.Text(c, subtitle).FontSize(11).TextColor(color).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					if duration := flowDuration(job.StartedAt, job.CompletedAt); duration != "" {
						components.Text(c, duration).FontSize(11).TextColor(t.TextMuted).Shrink(0)
					}
				})
			})
		})
		if b.Clicked() {
			s.openFlowJob(job.ID)
		}
	default:
		ui.Column(c).Key("flow-node:"+node.id).Absolute().Left(node.x).Top(node.y).
			Width(node.w).Height(node.h).Background(background).Border(1, edge).Radius(t.Radius).
			Children(func() {
				ui.Row(c).FillWidth().Height(t.Space(7.5)).Shrink(0).AlignItems(ui.Center).
					Padding(0, t.Space(2)).Gap(t.Space(1)).Children(func() {
					components.Text(c, node.name).FontSize(11).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					components.Text(c, itoa(int64(len(node.jobs)))).FontSize(10).TextColor(t.TextMuted).Shrink(0)
				})
				for _, job := range node.jobs {
					s.workflowGraphJobRow(c, job, selectedJobID)
				}
			})
	}
}

// workflowGraphJobRow is one runtime job inside a matrix node.
func (s *settings) workflowGraphJobRow(c *ui.Context, job workflows.WorkflowJob, selectedJobID int64) {
	t := c.Theme()
	color := flowStatusColor(c, job.Status, job.Conclusion)
	status := s.flowStatusText(job.Status, job.Conclusion)
	row := ui.ButtonBase(c).Key("flow-job:"+itoa(job.ID)).FillWidth().Height(flowNodeJobHeight).
		Shrink(0).Padding(t.Space(1), t.Space(2)).Gap(t.Space(0.5)).FocusRingOffset(-2).Label(job.Name + " · " + status)
	components.Tooltip(c, row, job.Name+" · "+status)
	if job.ID == selectedJobID {
		row.Background(t.Accent.Alpha(.18))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			ui.Box(c).Size(t.Space(1), t.Space(1)).Radius(t.Space(0.5)).Shrink(0).Background(color)
			components.Text(c, job.Name).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0).
				SingleLine().Ellipsis("…")
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			components.Text(c, status).FontSize(11).TextColor(color).Grow(1).MinWidth(0).SingleLine()
			if duration := flowDuration(job.StartedAt, job.CompletedAt); duration != "" {
				components.Text(c, duration).FontSize(11).TextColor(t.TextMuted).Shrink(0)
			}
		})
	})
	if row.Clicked() {
		s.openFlowJob(job.ID)
	}
}

// openFlowJob shows a job's logs in the detail pane. It is reached from the
// canvas only, so the canvas stays the run's single task entry.
func (s *settings) openFlowJob(jobID int64) {
	if jobID == 0 || s.flows.jobID == jobID {
		return
	}
	s.flows.jobID = jobID
	s.loadLogs(jobID)
	s.invalidate()
}
