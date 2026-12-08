package brain

import "testing"

func TestContextExportCannotMutatePublishedSnapshot(t *testing.T) {
	for _, selection := range []string{"", "fn::handler"} {
		t.Run(selection, func(t *testing.T) {
			g := testGraph()
			g.Meta["packages"] = []map[string]any{{"name": "dependency", "ecosystem": "go"}}
			scan := BuildScan(g, nil, []map[string]any{{"code": "original", "message": "original"}})
			exported, err := Context(scan, selection, "", 1000)
			if err != nil {
				t.Fatal(err)
			}
			nodes := exported["nodes"].([]Node)
			nodes[0].Data["mutated"] = true
			objects(exported["packages"])[0]["name"] = "mutated"
			exported["diagnostics"].([]map[string]any)[0]["message"] = "mutated"
			exported["capabilities"].(map[string]any)["mode"] = "mutated"
			for _, node := range scan.Graph.Nodes {
				if node.Data["mutated"] == true {
					t.Error("exported nodes alias published graph")
				}
			}
			if objects(scan.Graph.Meta["packages"])[0]["name"] != "dependency" {
				t.Error("exported packages alias published graph")
			}
			if scan.Diagnostics[0]["message"] != "original" {
				t.Error("exported diagnostics alias published scan")
			}
			if scan.Capabilities["mode"] != "source-only" {
				t.Error("exported capabilities alias published scan")
			}
		})
	}
}
