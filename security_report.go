package brain

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
)

type reportFinding struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	RuleID     string `json:"ruleId"`
	Message    string `json:"message"`
	Severity   string `json:"severity"`
	Dependency any    `json:"dependency,omitempty"`
}

// ApplySecurityReport imports an explicitly supplied report without running a scanner.
// Invalid reports are rejected before changing the graph. Findings outside known source
// files remain report-level findings, never a request to read another filesystem path.
// The label identifies a report: reapplying it replaces its previous findings.
func ApplySecurityReport(graph *Graph, report []byte, label string) (int, error) {
	if graph == nil {
		return 0, fmt.Errorf("no graph data")
	}
	if len(report) > 16<<20 {
		return 0, fmt.Errorf("security report exceeds 16 MiB")
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(report, &data); err != nil {
		return 0, fmt.Errorf("security report: %w", err)
	}
	var errs []any
	if raw := data["errors"]; raw != nil {
		if err := json.Unmarshal(raw, &errs); err != nil {
			return 0, fmt.Errorf("invalid scanner errors")
		}
		if len(errs) > 0 {
			return 0, fmt.Errorf("external scanner reported errors")
		}
	}
	findings := []reportFinding{}
	switch {
	case data["findings"] != nil:
		if err := json.Unmarshal(data["findings"], &findings); err != nil || findings == nil {
			return 0, fmt.Errorf("findings must be an array")
		}
	case data["runs"] != nil:
		var runs []struct {
			Invocations []struct {
				ExecutionSuccessful *bool `json:"executionSuccessful"`
				Execution           []struct {
					Level string `json:"level"`
				} `json:"toolExecutionNotifications"`
				Configuration []struct {
					Level string `json:"level"`
				} `json:"toolConfigurationNotifications"`
			} `json:"invocations"`
			Results *[]struct {
				RuleID  string `json:"ruleId"`
				Level   string `json:"level"`
				Message struct {
					Text string `json:"text"`
				} `json:"message"`
				Locations []struct {
					Physical struct {
						Artifact struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
						Region struct {
							StartLine int `json:"startLine"`
						} `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		}
		if err := json.Unmarshal(data["runs"], &runs); err != nil || runs == nil {
			return 0, fmt.Errorf("SARIF runs must be an array")
		}
		for _, run := range runs {
			for _, inv := range run.Invocations {
				if inv.ExecutionSuccessful != nil && !*inv.ExecutionSuccessful {
					return 0, fmt.Errorf("SARIF scanner failed")
				}
				for _, n := range append(inv.Execution, inv.Configuration...) {
					if n.Level == "error" {
						return 0, fmt.Errorf("SARIF scanner reported errors")
					}
				}
			}
			if run.Results == nil {
				return 0, fmt.Errorf("SARIF run missing results")
			}
			for _, r := range *run.Results {
				f := reportFinding{RuleID: r.RuleID, Message: r.Message.Text, Severity: "medium"}
				switch r.Level {
				case "error":
					f.Severity = "high"
				case "note", "none":
					f.Severity = "low"
				}
				if len(r.Locations) > 0 {
					f.File = r.Locations[0].Physical.Artifact.URI
					// SARIF artifact locations are URIs. Other supported report
					// formats carry literal filesystem paths, where %20 is a
					// valid part of a filename rather than an encoded space.
					if decoded, err := url.PathUnescape(f.File); err == nil {
						f.File = decoded
					}
					f.Line = r.Locations[0].Physical.Region.StartLine
				}
				findings = append(findings, f)
			}
		}
	case data["results"] != nil:
		var results []struct {
			Path    string `json:"path"`
			CheckID string `json:"check_id"`
			Start   struct {
				Line int `json:"line"`
			} `json:"start"`
			Extra struct {
				Message  string `json:"message"`
				Severity string `json:"severity"`
			} `json:"extra"`
		}
		if err := json.Unmarshal(data["results"], &results); err != nil || results == nil {
			return 0, fmt.Errorf("Semgrep results must be an array")
		}
		for _, r := range results {
			severity := "medium"
			switch r.Extra.Severity {
			case "ERROR":
				severity = "high"
			case "INFO":
				severity = "low"
			}
			findings = append(findings, reportFinding{File: r.Path, Line: r.Start.Line, RuleID: r.CheckID, Message: r.Extra.Message, Severity: severity})
		}
	default:
		return 0, fmt.Errorf("unrecognized security report; expected findings, SARIF or Semgrep JSON")
	}
	for _, f := range findings {
		if f.RuleID == "" || f.Message == "" || f.Line < 0 {
			return 0, fmt.Errorf("finding needs ruleId, message, and a nonnegative line")
		}
	}
	// Work on a copy so later validation failures cannot corrupt the last good graph.
	out := graph.Slice(allIDs(*graph))
	retained := out.Nodes[:0]
	removed := map[string]bool{}
	for _, node := range out.Nodes {
		if node.Data["externalReport"] == label {
			removed[node.ID] = true
			continue
		}
		if security, ok := node.Data["security"].(map[string]any); ok {
			kept := []map[string]any{}
			for _, issue := range objects(security["issues"]) {
				if report, ok := issue["report"].(string); !ok || report != label {
					kept = append(kept, issue)
				}
			}
			security["issues"] = kept
		}
		retained = append(retained, node)
	}
	out.Nodes = retained
	edges := out.Edges[:0]
	for _, edge := range out.Edges {
		if !removed[edge.Source] && !removed[edge.Target] {
			edges = append(edges, edge)
		}
	}
	out.Edges = edges
	for _, f := range findings {
		file := reportFile(f.File)
		target := ""
		span := int(^uint(0) >> 1)
		for _, n := range out.Nodes {
			if str(n.Data["file"]) != file || file == "" {
				continue
			}
			start, end := number(n.Data["startLine"]), number(n.Data["endLine"])
			if f.Line >= start && f.Line <= end && start > 0 && end-start < span {
				span = end - start
				target = n.ID
			}
		}
		if target == "" {
			dep, _ := json.Marshal(f.Dependency)
			target = "external-security::" + Digest(label+"\x00"+file+"\x00"+string(dep))
			if out.Node(target) == nil {
				out.Nodes = append(out.Nodes, Node{ID: target, Type: "service", Label: "Security report: " + label, Data: map[string]any{"externalReport": label, "sourceLanguage": "go", "dependency": f.Dependency}})
			}
		}
		severity := f.Severity
		switch severity {
		case "critical", "high", "medium", "low":
		default:
			severity = "medium"
		}
		encoded, _ := json.Marshal(f)
		issue := map[string]any{"id": Digest(label + "\x00" + string(encoded)), "type": f.RuleID, "ruleId": f.RuleID, "severity": severity, "message": f.Message, "file": file, "line": f.Line, "report": label, "evidence": "external report; freshness and completeness depend on its producer"}
		node := out.Node(target)
		security, _ := node.Data["security"].(map[string]any)
		security = cloneMap(security)
		issues := objects(security["issues"])
		duplicate := false
		for _, prior := range issues {
			if prior["id"] == issue["id"] {
				duplicate = true
			}
		}
		if !duplicate {
			issues = append(issues, issue)
		}
		security["issues"] = issues
		node.Data["security"] = security
		_, risk := securityIssues(Graph{Nodes: []Node{*node}})
		security["riskLevel"] = risk
	}
	out.aggregateSecurity()
	out.Normalize()
	if err := out.Validate(); err != nil {
		return 0, err
	}
	*graph = out
	return len(findings), nil
}
func reportFile(file string) string {
	file = strings.ReplaceAll(file, "\\", "/")
	if file == "" || strings.HasPrefix(file, "/") || strings.Contains(file, ":") {
		return ""
	}
	for _, part := range strings.Split(file, "/") {
		if part == ".." {
			return ""
		}
	}
	return strings.TrimPrefix(path.Clean(file), "./")
}
