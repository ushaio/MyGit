package main

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygit/workflows"
)

// The canvas is a compact version of Wails' workflow graph: YAML jobs become
// nodes, `needs` draw the edges, and runtime jobs are matched onto them.

const (
	flowNodeWidth = 210
	flowColumnGap = 56
	flowRowGap    = 16
	flowCanvasPad = 20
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
			w: flowNodeWidth, h: 46,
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
			w: flowNodeWidth, h: 46,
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
			node.h = 28 + float32(len(node.jobs))*18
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
	contentHeight := float32(46)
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

// workflowGraphCanvas paints the dependency graph and fits it into the row.
func (s *settings) workflowGraphCanvas(c *ui.Context, graph workflows.WorkflowGraph, jobs []workflows.WorkflowJob, selectedJobID int64) {
	t := c.Theme()
	layout := buildFlowGraphLayout(jobs, graph.Nodes)
	ui.Box(c).FillWidth().Height(t.Space(56)).Shrink(0).Clip().Radius(t.Radius).
		Border(1, t.Border).Background(t.Background).Draw(func(p *ui.Painter, r ui.Rect) {
		// A quiet dot grid makes the canvas read as a workspace, not a card.
		step := t.Space(1.5)
		for x := r.X + step; x < r.X+r.W; x += step {
			for y := r.Y + step; y < r.Y+r.H; y += step {
				p.Fill(ui.Rect{X: x, Y: y, W: 1, H: 1}, t.Border.Alpha(.45), 0.5)
			}
		}
		if len(layout.nodes) == 0 {
			p.Text(r.X+12, r.Y+22, s.text("正在读取依赖…"), 10, t.TextMuted)
			return
		}
		scale := float32(1)
		if layout.width > 0 {
			scale = min(scale, (r.W-8)/layout.width)
		}
		if layout.height > 0 {
			scale = min(scale, (r.H-8)/layout.height)
		}
		ox := r.X + (r.W-layout.width*scale)/2
		oy := r.Y + (r.H-layout.height*scale)/2
		px := func(x float32) float32 { return ox + x*scale }
		py := func(y float32) float32 { return oy + y*scale }
		for _, edge := range layout.edges {
			x1 := px(edge.source.x + edge.source.w)
			y1 := py(edge.source.y + edge.source.h/2)
			x2 := px(edge.target.x)
			y2 := py(edge.target.y + edge.target.h/2)
			bend := (x1 + x2) / 2
			var path ui.Path
			path.MoveTo(x1, y1)
			path.CubeTo(bend, y1, bend, y2, x2, y2)
			p.StrokePath(&path, 1.2, t.TextMuted.Alpha(.4))
		}
		for _, node := range layout.nodes {
			rect := ui.Rect{X: px(node.x), Y: py(node.y), W: node.w * scale, H: node.h * scale}
			selected := node.hasJob(selectedJobID)
			background := t.Surface
			if selected {
				background = t.Accent.Alpha(.12)
			}
			p.Fill(rect, background, t.Radius)
			if selected {
				p.Fill(ui.Rect{X: rect.X, Y: rect.Y, W: 2, H: rect.H}, t.Accent, t.Radius)
			}
			maxChars := int((rect.W - 14) / 5.2)
			if maxChars < 4 {
				maxChars = 4
			}
			if len(node.jobs) == 1 && node.jobs[0].Name == node.name {
				job := node.jobs[0]
				color := flowStatusColor(c, job.Status, job.Conclusion)
				p.Fill(ui.Rect{X: rect.X + 7, Y: rect.Y + 14, W: 5, H: 5}, color, 2.5)
				p.Text(rect.X+16, rect.Y+20, truncateFlowText(job.Name, maxChars-2), 10, color)
				continue
			}
			p.Text(rect.X+7, rect.Y+15, truncateFlowText(node.name, maxChars), 10, t.Text)
			if len(node.jobs) == 0 {
				p.Text(rect.X+7, rect.Y+30, s.text("尚未匹配任务"), 9, t.TextMuted)
				continue
			}
			for index, job := range node.jobs {
				y := rect.Y + 30 + float32(index)*16*scale
				color := flowStatusColor(c, job.Status, job.Conclusion)
				p.Fill(ui.Rect{X: rect.X + 7, Y: y - 6, W: 5, H: 5}, color, 2.5)
				p.Text(rect.X+16, y, truncateFlowText(job.Name, maxChars-2), 9, color)
			}
		}
	})
}

func truncateFlowText(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}
