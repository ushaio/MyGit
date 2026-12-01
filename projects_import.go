package main

import "context"

type projectImportChoice struct {
	node     *projectNode
	selected bool
	imported bool
}

type projectImportDialog struct {
	open     bool
	scanning bool
	root     string
	tree     *projectNode
	choices  []projectImportChoice
	err      string
	cancel   context.CancelFunc
}

func scanProjectImport(ctx context.Context, root string) (*projectNode, []projectImportChoice, error) {
	tree, err := scanProjectDirectories(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	var choices []projectImportChoice
	walkProjects(tree, func(node *projectNode) {
		node.Open = true
		if node.Repository {
			choices = append(choices, projectImportChoice{node: node, selected: true})
		}
	})
	return tree, choices, nil
}

func (s *settings) startProjectImport(root string, onMain func(func())) {
	if s.projectImport != nil {
		s.closeProjectImport()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &projectImportDialog{open: true, scanning: true, root: folderPath(root), cancel: cancel}
	s.projectImport = d
	s.invalidate()
	go func() {
		defer cancel()
		tree, choices, err := scanProjectImport(ctx, d.root)
		onMain(func() {
			if s.projectImport != d || !d.open {
				return
			}
			d.scanning = false
			if err != nil {
				d.err = s.text("扫描未完成：") + err.Error()
			} else {
				for i := range choices {
					for _, root := range s.roots() {
						if samePath(root, choices[i].node.Path) || sameDirectory(root, choices[i].node.Path) {
							choices[i].imported, choices[i].selected = true, false
							break
						}
					}
				}
				d.tree, d.choices = tree, choices
			}
			s.invalidate()
		})
	}()
}

func (s *settings) closeProjectImport() {
	if s.projectImport == nil {
		return
	}
	s.projectImport.cancel()
	s.projectImport = nil
	s.invalidate()
}

func (d *projectImportDialog) selectedCount() int {
	count := 0
	for _, choice := range d.choices {
		if choice.selected && !choice.imported {
			count++
		}
	}
	return count
}

func (d *projectImportDialog) selectAll(selected bool) {
	for i := range d.choices {
		d.choices[i].selected = selected && !d.choices[i].imported
	}
}

func (s *settings) confirmProjectImport() {
	d := s.projectImport
	if d == nil || !d.open || d.scanning || d.err != "" || d.selectedCount() == 0 {
		return
	}
	tree := &projectNode{}
	for _, choice := range d.choices {
		if choice.selected && !choice.imported {
			tree.Children = append(tree.Children, choice.node)
		}
	}
	if s.addProjects(tree) {
		s.closeProjectImport()
	}
}
