package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Site types (see Site.Type).
const (
	TypePHP  = "php"  // served by PHP: FastCGI or FrankenPHP (see Site.Server)
	TypeNode = "node" // a Node.js app whose dev server Flock runs
	TypeRust = "rust" // a Laravel for Rust app whose dev processes (`laravel dev`) Flock runs
	TypeGo   = "go"   // a Laravel for Go app, run the same way
)

// Types are the site types, as they are named in messages.
const Types = "php, node, rust or go"

// validType reports whether t is a site type.
func validType(t string) bool { return t == TypePHP || t == TypeNode || t == TypeRust || t == TypeGo }

// DevServer reports whether the site is served by a dev server Flock runs (a Node.js, Rust or Go
// app), rather than by PHP.
func (s Site) DevServer() bool { return s.Kind() == TypeNode || s.LaravelDev() }

// LaravelDev reports whether the site is a compiled Laravel app (Laravel for Rust or for Go),
// whose dev server is `laravel dev`: its own web server, a queue worker and Vite.
func (s Site) LaravelDev() bool { return s.Kind() == TypeRust || s.Kind() == TypeGo }

// Kind is the site's type, TypePHP for sites stored before types existed.
func (s Site) Kind() string {
	if s.Type == "" {
		return TypePHP
	}
	return s.Type
}

// TypeName is how a site type is shown: "PHP", "Node.js", "Rust", "Go".
func TypeName(t string) string {
	switch t {
	case TypeNode:
		return "Node.js"
	case TypeRust:
		return "Rust"
	case TypeGo:
		return "Go"
	}
	return "PHP"
}

// SetType makes site a site of type t. The site becomes linked so the setting can be stored; the
// caller saves it with Upsert. A PHP site's settings (server, document root) are kept for
// switching back.
func (c *Config) SetType(site *Site, t string) error {
	if !validType(t) {
		return fmt.Errorf("unknown site type %q (%s)", t, Types)
	}
	if site.IsWorktree() {
		return fmt.Errorf("%s is a git worktree of %s and uses its type — change it on %s", site.Name, site.Parent, site.Parent)
	}
	site.Type, site.Parked = t, false
	return nil
}

// phpMarkers are files only a PHP project has at its top.
var phpMarkers = []string{"composer.json", "artisan", "index.php", "public/index.php", "web/index.php", "wp-config.php"}

// Cargo.toml as far as IsLaravelRust reads it: a table's header, and the key a line sets
// (`laravel-rust = ...`, `"laravel-rust" = ...`, `laravel-rust.workspace = true`).
var (
	cargoTable = regexp.MustCompile(`^\s*\[+\s*([^\]]+?)\s*\]+`)
	cargoKey   = regexp.MustCompile(`^\s*["']?([A-Za-z0-9_-]+)["']?\s*[.=]`)
)

// laravelRustCrate is the crate a Laravel for Rust app depends on.
const laravelRustCrate = "laravel-rust"

// IsLaravelRust reports whether the project in dir is a Laravel for Rust app: its Cargo.toml
// depends on laravel-rust, as a key of a dependencies table ([dependencies], a target's, or a
// workspace's) or as a table of its own ([dependencies.laravel-rust]). The name elsewhere, in
// [package.metadata] say, or as a dev or build dependency, doesn't count.
func IsLaravelRust(dir string) bool {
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

// laravelGoModule is the module a Laravel for Go app requires.
const laravelGoModule = "go.laravel.com"

// IsLaravelGo reports whether the project in dir is a Laravel for Go app: its go.mod requires
// go.laravel.com itself, in a require line or block. An indirect requirement (another module's)
// and the name in a replace or exclude don't count.
func IsLaravelGo(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	block := false
	for _, line := range strings.Split(string(data), "\n") {
		line, comment, _ := strings.Cut(line, "//")
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
			continue
		case block && fields[0] == ")":
			block = false
			continue
		case block:
		case fields[0] == "require(" || (fields[0] == "require" && len(fields) > 1 && fields[1] == "("):
			block = true
			continue
		case fields[0] == "require":
			fields = fields[1:]
		default:
			continue
		}
		if len(fields) > 0 && strings.Trim(fields[0], "\"`") == laravelGoModule && !strings.Contains(comment, "indirect") {
			return true
		}
	}
	return false
}

// DetectType tells what the project in dir is: TypeRust for a Laravel for Rust app and TypeGo for
// a Laravel for Go app (they have a package.json with a dev script too, so they're told first),
// TypeNode for a Node.js app (a package.json with a dev script, and nothing of PHP's), else
// TypePHP. A PHP app's package.json (Vite's, in Laravel) doesn't make it a Node.js app.
func DetectType(dir string) string {
	if IsLaravelRust(dir) {
		return TypeRust
	}
	if IsLaravelGo(dir) {
		return TypeGo
	}
	for _, f := range phpMarkers {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return TypePHP
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return TypePHP
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil || pkg.Scripts["dev"] == "" {
		return TypePHP
	}
	return TypeNode
}
