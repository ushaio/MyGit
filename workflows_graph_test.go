package main

import (
	"testing"

	"mygit/workflows"
)

func TestBuildFlowGraphLayout(t *testing.T) {
	layout := buildFlowGraphLayout([]workflows.WorkflowJob{
		{ID: 1, Name: "build", Status: "completed", Conclusion: "success"},
		{ID: 2, Name: "test (ubuntu-latest)", Status: "in_progress"},
	}, []workflows.WorkflowGraphNode{
		{ID: "build", Name: "build"},
		{ID: "test", Name: "test", Needs: []string{"build"}},
		{ID: "deploy", Name: "deploy", Needs: []string{"test"}},
	}, 640)
	if len(layout.nodes) != 3 {
		t.Fatalf("nodes = %d", len(layout.nodes))
	}
	byID := map[string]*flowGraphNode{}
	for _, node := range layout.nodes {
		byID[node.id] = node
	}
	if byID["definition:build"].rank != 0 || byID["definition:test"].rank != 1 || byID["definition:deploy"].rank != 2 {
		t.Fatalf("ranks: build=%d test=%d deploy=%d", byID["definition:build"].rank, byID["definition:test"].rank, byID["definition:deploy"].rank)
	}
	if len(byID["definition:build"].jobs) != 1 || len(byID["definition:test"].jobs) != 1 {
		t.Fatalf("matrix job not matched: %+v", byID["definition:test"].jobs)
	}
	if len(layout.edges) != 2 {
		t.Fatalf("edges = %d", len(layout.edges))
	}
	if layout.width <= 0 || layout.height <= 0 {
		t.Fatalf("size = %v x %v", layout.width, layout.height)
	}
	if layout.width != 640 || byID["definition:build"].w <= flowNodeMinWidth || byID["definition:build"].w >= flowNodeWidth {
		t.Fatalf("columns did not adapt to 640 DIPs: width %v, node %v", layout.width, byID["definition:build"].w)
	}
}
