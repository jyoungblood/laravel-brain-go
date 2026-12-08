package scanner

// addNativeRegion preserves distinct invocation scopes without stamping the
// same membership twice. Batch members intentionally have no position.
func (a *analyzer) addNativeRegion(id string, region map[string]any) {
	node := a.nodes[id]
	if node == nil {
		return
	}
	members, _ := node.Data["regions"].([]any)
	for _, raw := range members {
		if existing, ok := raw.(map[string]any); ok && existing["id"] == region["id"] {
			if (existing["kind"] == "transaction" || existing["kind"] == "rollback") && (region["kind"] == "transaction" || region["kind"] == "rollback") {
				if region["kind"] == "rollback" {
					existing["kind"] = "rollback"
				}
				return
			}
			if existing["kind"] == region["kind"] && existing["position"] == region["position"] {
				return
			}
		}
	}
	node.Data["regions"] = append(members, region)
}
