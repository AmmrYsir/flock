package sitetype

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// rustType is a Laravel for Rust app.
type rustType struct{}

func (rustType) Key() string  { return Rust }
func (rustType) Name() string { return "Rust" }

// Cargo.toml as far as Detect reads it: a table's header, and the key a line sets
// (`laravel-rust = ...`, `"laravel-rust" = ...`, `laravel-rust.workspace = true`).
var (
	cargoTable = regexp.MustCompile(`^\s*\[+\s*([^\]]+?)\s*\]+`)
	cargoKey   = regexp.MustCompile(`^\s*["']?([A-Za-z0-9_-]+)["']?\s*[.=]`)
)

// laravelRustCrate is the crate a Laravel for Rust app depends on.
const laravelRustCrate = "laravel-rust"

// Detect reports whether the project in dir is a Laravel for Rust app: its Cargo.toml depends on
// laravel-rust, as a key of a dependencies table ([dependencies], a target's, or a workspace's) or
// as a table of its own ([dependencies.laravel-rust]). The name elsewhere, in [package.metadata]
// say, or as a dev or build dependency, doesn't count.
func (rustType) Detect(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return false
	}
	dependencies := false
	for _, line := range strings.Split(string(data), "\n") {
		if m := cargoTable.FindStringSubmatch(line); m != nil {
			table := strings.NewReplacer(`"`, "", "'", "", " ", "").Replace(m[1])
			if table == "dependencies."+laravelRustCrate || strings.HasSuffix(table, ".dependencies."+laravelRustCrate) {
				return true
			}
			dependencies = table == "dependencies" || strings.HasSuffix(table, ".dependencies")
			continue
		}
		if m := cargoKey.FindStringSubmatch(line); dependencies && m != nil && m[1] == laravelRustCrate {
			return true
		}
	}
	return false
}
