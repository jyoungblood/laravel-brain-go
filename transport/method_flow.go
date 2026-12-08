package transport

import (
	brain "github.com/jyoungblood/laravel-brain-go"
	"strings"
)

func methodFlowTarget(graph brain.Graph, owner, method string) (*brain.Node, string) {
	if owner == "" || method == "" {
		return nil, ""
	}
	// Function nodes also expose their owner's member list in the inspector.
	if current := graph.Node("fn::" + owner); current != nil && stringValue(current.Data["owner"]) != "" {
		owner = stringValue(current.Data["owner"])
	}
	for _, node := range graph.Nodes {
		if stringValue(node.Data["fqcn"]) != owner || node.Data["method"] != nil {
			continue
		}
		id := ""
		switch targets := node.Data["methodTargets"].(type) {
		case map[string]string:
			id = targets[method]
		case map[string]any:
			id = stringValue(targets[method])
		}
		target := graph.Node(id)
		if target == nil {
			return nil, ""
		}
		declaring := stringValue(target.Data["owner"])
		if declaring == "" {
			declaring = strings.TrimSuffix(stringValue(target.Data["symbol"]), "."+method)
		}
		return target, declaring
	}
	// Package functions are selected by package path plus function name. Legacy
	// snapshots may instead store that package as fqcn; retain that direct shape.
	for i := range graph.Nodes {
		node := &graph.Nodes[i]
		if node.Data["method"] != method {
			continue
		}
		fqcn := stringValue(node.Data["fqcn"])
		if node.ID == "fn::"+owner+"."+method || fqcn == owner {
			return node, owner
		}
	}
	return nil, ""
}
