package httpapi

import "strings"

// EditorFlush permits only saving an existing document while the shared
// barrier is collecting acknowledgements. Task admission/import/delete stays fenced.
func EditorFlush(method, path string) bool {
	const prefix = "/v1/visual-workshop/projects/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) == 0 || parts[0] == "" {
		return false
	}
	return len(parts) == 1 && method == "PATCH" || len(parts) == 2 && (parts[1] == "canvas" || parts[1] == "storyboard") && method == "PUT" || len(parts) == 3 && parts[1] == "asset-cards" && parts[2] != "" && method == "PUT"
}
