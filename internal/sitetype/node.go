package sitetype

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// nodeType is a Node.js app: its dev server is the project's dev script.
type nodeType struct{}

func (nodeType) Key() string  { return Node }
func (nodeType) Name() string { return "Node.js" }

// Detect reports whether the project has a package.json with a dev script.
func (nodeType) Detect(dir string) bool { return DevScript(dir) != "" }

// DevScript is the dev script of the project's package.json, "" when it has none.
func DevScript(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return ""
	}
	return pkg.Scripts["dev"]
}
