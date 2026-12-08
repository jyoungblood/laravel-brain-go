package transport

import (
	"context"
	"path/filepath"
	"sort"
	"strings"

	brain "github.com/jyoungblood/laravel-brain-go"
)

// Churn reads a bounded window of non-merge commits. Paths are project-relative,
// matching scanner source metadata even when the project is nested in a repository.
func Churn(ctx context.Context, project, since string, limit int) map[string]map[string]any {
	text, _, err := git(ctx, project, limit, "log", "--no-merges", "--relative", "--since="+since, "--format=%x00%as%x00%an", "--name-only", "-z", "--", "*.go")
	if err != nil {
		return map[string]map[string]any{}
	}
	return parseChurn(text)
}

func parseChurn(text string) map[string]map[string]any {
	result := map[string]map[string]any{}
	// Git terminates every field/path with NUL. Empty fields introduce a commit;
	// paths cannot be empty or contain NUL, so source names cannot mimic headers.
	// Discard the last unterminated field when bounded output cuts a record short.
	fields := strings.Split(text, "\x00")
	fields = fields[:len(fields)-1]
	date, author := "", ""
	firstPath := false
	for i := 0; i < len(fields); i++ {
		path := fields[i]
		if path == "" {
			if i+2 >= len(fields) {
				break
			}
			date, author = fields[i+1], fields[i+2]
			i += 2
			firstPath = true
			continue
		}
		if firstPath {
			// --name-only separates the first path from the pretty header with
			// one newline. Any additional newline belongs to the filename.
			path = strings.TrimPrefix(path, "\n")
			firstPath = false
		}
		if date == "" || !filepath.IsLocal(path) {
			continue
		}
		row := result[path]
		if row == nil {
			row = map[string]any{"commitCount": 0, "lastChangedAt": date, "lastAuthor": author}
			result[path] = row
		}
		row["commitCount"] = row["commitCount"].(int) + 1
	}
	return result
}

// RankRisk stamps all source nodes and ranks by commits times maximum method complexity.
func RankRisk(graph *brain.Graph, churn map[string]map[string]any, limit int) []map[string]any {
	files := map[string]map[string]any{}
	for i := range graph.Nodes {
		n := &graph.Nodes[i]
		file := stringValue(n.Data["file"])
		// Churn is derived from the current history window, including when a
		// previously changed file no longer appears in that window.
		delete(n.Data, "churn")
		row := churn[file]
		if row == nil {
			continue
		}
		if n.Data == nil {
			n.Data = map[string]any{}
		}
		n.Data["churn"] = row
		metrics, _ := n.Data["metrics"].(map[string]any)
		complexity, _ := integer(metrics["cyclomaticComplexity"])
		commits, _ := integer(row["commitCount"])
		if complexity <= 0 || commits <= 0 {
			continue
		}
		previous := files[file]
		previousCC := 0
		if previous != nil {
			previousCC, _ = integer(previous["maxComplexity"])
		}
		if complexity > previousCC {
			files[file] = map[string]any{"file": file, "commitCount": commits, "lastChangedAt": row["lastChangedAt"], "maxComplexity": complexity, "riskScore": commits * complexity}
		}
	}
	result := []map[string]any{}
	for _, row := range files {
		result = append(result, row)
	}
	sort.Slice(result, func(i, j int) bool {
		a, _ := integer(result[i]["riskScore"])
		b, _ := integer(result[j]["riskScore"])
		if a == b {
			return stringValue(result[i]["file"]) < stringValue(result[j]["file"])
		}
		return a > b
	})
	if limit >= 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}
func annotateChurn(ctx context.Context, project string, scan *brain.Scan) {
	churn := Churn(ctx, project, "90 days ago", 20000000)
	scan.Manifest["riskiestFiles"] = RankRisk(&scan.Graph, churn, 50)
	for id, graph := range scan.Tabs {
		RankRisk(&graph, churn, 0)
		scan.Tabs[id] = graph
	}
}
