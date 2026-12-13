package plugin

import "fmt"

// Form is a schema of one group holding fields.
func Form(group string, fields ...Field) *Schema {
	return &Schema{Groups: []Group{{Name: group, Fields: fields}}}
}

// LeafNodes makes one tree leaf per row, labelled by its "name" cell, that
// opens the resource of kind with that name. Keys are keyPrefix plus the name.
func LeafNodes[R ~map[string]any](rows []R, kind, keyPrefix string, icon Icon) []TreeNode {
	nodes := make([]TreeNode, 0, len(rows))
	for _, row := range rows {
		name := fmt.Sprint(row["name"])
		ref := ResourceIdentity{Kind: kind, Name: name, UID: name}
		nodes = append(nodes, TreeNode{Key: keyPrefix + name, Label: name, Icon: icon, Ref: &ref, Leaf: true})
	}
	return nodes
}
