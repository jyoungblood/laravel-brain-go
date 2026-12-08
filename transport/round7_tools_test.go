package transport

import (
	"context"
	"testing"

	brain "github.com/jyoungblood/laravel-brain-go"
)

func TestToolGraphFilterAcceptsNativeStringSlices(t *testing.T) {
	e := testEngine(t)
	for _, filter := range []any{[]string{"action"}, []any{"action"}} {
		result, err := e.Tool(context.Background(), "brain_get_graph", map[string]any{"nodeTypes": filter})
		if err != nil {
			t.Fatal(err)
		}
		graph := result.(brain.Graph)
		if len(graph.Nodes) != 1 || graph.Nodes[0].Type != "action" {
			t.Errorf("filter %T returned unexpected nodes: %v", filter, graph.Nodes)
		}
	}
}

func TestToolGraphFilterRejectsInvalidContainers(t *testing.T) {
	e := testEngine(t)
	for _, filter := range []any{[]int{1}, []any{"action", 42}, "action"} {
		if _, err := e.Tool(context.Background(), "brain_get_graph", map[string]any{"nodeTypes": filter}); err == nil {
			t.Errorf("invalid filter %T silently accepted", filter)
		}
	}
}
