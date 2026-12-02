package main

import (
	"math"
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
	flowNodeMinWidth         = 128
	flowNodeHeight           = 54
	flowNodeHeaderHeight     = 30
	flowNodeJobHeight        = 44
	flowColumnGap            = 40
	flowColumnMinGap         = 20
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

type flowGraphViewport struct {
	bounds           ui.Rect
	layoutWidth      float32
	layout           flowGraphLayout
	x, y, scale, fit float32
	manual           bool
	focusedJob       int64
}

func (v *flowGraphViewport) layoutFor(jobs []workflows.WorkflowJob, defs []workflows.WorkflowGraphNode, width float32) flowGraphLayout {
	if v.manual {
		width = v.layoutWidth
	}
	if v.layout.nodes == nil || width != v.layoutWidth {
		v.layout = buildFlowGraphLayout(jobs, defs, width)
		v.layoutWidth = width
	}
	return v.layout
}

func (v *flowGraphViewport) place(bounds ui.Rect, layout flowGraphLayout) {
	v.bounds = bounds
	if bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	v.fit = min(1, bounds.W/layout.width, bounds.H/layout.height)
	if !v.manual {
		v.scale = v.fit
		v.x = (bounds.W - layout.width*v.scale) / 2
		v.y = (bounds.H - layout.height*v.scale) / 2
	}
}

func (v *flowGraphViewport) zoom(factor, x, y float32) {
	if v.scale <= 0 {
		return
	}
	scale := max(min(.25, v.fit/2), min(3, v.scale*factor))
	ratio := scale / v.scale
	v.x, v.y = x-(x-v.x)*ratio, y-(y-v.y)*ratio
	v.scale, v.manual = scale, true
}

func (v *flowGraphViewport) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputZoom:
		v.zoom(ev.Scale, ev.X, ev.Y)
	case ui.InputScroll:
		if ev.DY == 0 {
			return false
		}
		v.zoom(float32(math.Exp(-float64(ev.DY)/240)), ev.X, ev.Y)
	default:
		return false
	}
	return true
}

var flowExpression = regexp.MustCompile(`\$\{\{.*?\}\}`)

func flowDefinitionName(def workflows.WorkflowGraphNode) string {
	if strings.TrimSpace(def.Name) != "" {
		return def.Name
	}
	return def.ID
}

func flowDefinitionPattern(template string) *regexp.Regexp {
	parts := flowExpression.Split(template, -1)
	for index := range parts {
		parts[index] = regexp.QuoteMeta(parts[index])
	}
	pattern := "^" + strings.Join(parts, ".+?") + `(?: \(.*\))?$`
	re, _ := regexp.Compile(pattern)
	return re
}

// buildFlowGraphLayout mirrors the Wails builder: match runtime jobs to YAML
// definitions, rank the dependency DAG into columns and stack each column.
func buildFlowGraphLayout(jobs []workflows.WorkflowJob, definitions []workflows.WorkflowGraphNode, availableWidth float32) flowGraphLayout {
	layout := flowGraphLayout{}
	nodes := make([]*flowGraphNode, 0, len(definitions)+len(jobs))
	patterns := make([]*regexp.Regexp, len(definitions))
	for index, def := range definitions {
		name := flowDefinitionName(def)
		patterns[index] = flowDefinitionPattern(name)
		needs := make([]string, 0, len(def.Needs))
		for _, need := range def.Needs {
			needs = append(needs, "definition:"+need)
		}
		nodes = append(nodes, &flowGraphNode{
			id: "definition:" + def.ID, name: name, needs: needs,
			h: flowNodeHeight,
		})
	}
	// Attach runtime jobs to the one definition whose name they match; ambiguous
	// or reused-workflow jobs stay separate nodes.
	for _, job := range jobs {
		attached := -1
		for index := range definitions {
			if job.Name == nodes[index].name {
				if attached == -1 {
					attached = index
				} else {
					attached = -2
				}
			}
		}
		if attached < 0 {
			matches := 0
			for index, pattern := range patterns {
				if pattern != nil && pattern.MatchString(job.Name) {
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
			h: flowNodeHeight,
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
	columnCount := float32(maxRank + 1)
	contentWidth := availableWidth - 2*flowCanvasPad
	gap := max(flowColumnMinGap, min(flowColumnGap, (contentWidth-columnCount*flowNodeWidth)/float32(max(1, maxRank))))
	nodeWidth := max(flowNodeMinWidth, min(flowNodeWidth, (contentWidth-float32(maxRank)*gap)/columnCount))
	for rank := 0; rank <= maxRank; rank++ {
		y := flowCanvasPad + (contentHeight-columnHeight[rank])/2
		for _, node := range columns[rank] {
			node.w = nodeWidth
			node.x = flowCanvasPad + float32(rank)*(nodeWidth+gap)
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
	layout.width = flowCanvasPad*2 + columnCount*nodeWidth + float32(maxRank)*gap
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

func (s *settings) workflowGraphCanvas(c *ui.Context, graph workflows.WorkflowGraph, jobs []workflows.WorkflowJob, selectedJobID int64) {
	t := c.Theme()
	v := &s.flows.canvas
	viewport := ui.Box(c).Key("workflow-graph-viewport").FillWidth().Shrink(0).Clip().
		Radius(t.Radius).Border(1, t.Border).Background(t.Background).Label(s.text("任务依赖图")).
		Cursor(ui.CursorGrab).HandleInput(v.input)
	bounds := viewport.LayoutBounds()
	layout := v.layoutFor(jobs, graph.Nodes, bounds.W)
	height := min(layout.height+2, t.Space(flowCanvasMaxHeightUnits))
	viewport.Height(max(height, t.Space(30)))
	v.place(bounds, layout)
	if !viewport.FocusWithin() {
		v.focusedJob = 0
	}
	if dx, dy, held := viewport.Dragged(); held {
		viewport.Cursor(ui.CursorGrabbing)
		if dx != 0 || dy != 0 {
			v.x += dx
			v.y += dy
			v.manual = true
		}
	}
	viewport.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W != bounds.W || r.H != bounds.H {
			c.Invalidate()
		}
		step := t.Space(4)
		for x := r.X + step; x < r.X+r.W; x += step {
			for y := r.Y + step; y < r.Y+r.H; y += step {
				p.Fill(ui.Rect{X: x, Y: y, W: 1, H: 1}, t.Border.Alpha(.45), .5)
			}
		}
	})
	viewport.Children(func() {
		if v.scale <= 0 {
			return
		}
		canvas := ui.Box(c).Key("workflow-canvas").Absolute().Left(v.x-1).Top(v.y-1).
			Width(layout.width).Height(layout.height).TransformOrigin(0, 0).Scale(v.scale, v.scale)
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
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
				name := components.Text(c, node.name).FontSize(11).Bold().FillWidth().SingleLine().Ellipsis("…")
				components.Tooltip(c, name, node.name)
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
		s.revealFlowJobFocus(c, b, job.ID)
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
					name := components.Text(c, node.name).FontSize(11).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					components.Tooltip(c, name, node.name)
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
	s.revealFlowJobFocus(c, row, job.ID)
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

func (s *settings) revealFlowJobFocus(c *ui.Context, button ui.Element, id int64) {
	v := &s.flows.canvas
	if !button.FocusVisible() || v.focusedJob == id {
		return
	}
	v.focusedJob = id
	if !v.manual {
		return
	}
	r := button.Bounds()
	align := func(start, length, origin, viewport float32) float32 {
		if length > viewport {
			return origin - start + (viewport-length)/2
		}
		return max(0, origin-start) + min(0, origin+viewport-start-length)
	}
	dx := align(r.X, r.W, v.bounds.X, v.bounds.W)
	dy := align(r.Y, r.H, v.bounds.Y, v.bounds.H)
	if dx != 0 || dy != 0 {
		v.x += dx
		v.y += dy
		c.Invalidate()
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
