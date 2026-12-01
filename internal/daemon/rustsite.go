package daemon

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"flock/internal/config"
	"flock/internal/rust"
)

// rustInstall is the install of Rust and the Laravel CLI that the first Laravel for Rust site
// starts. A failed one isn't retried by itself: `flock rust install` tries again.
type rustInstall struct {
	mu      sync.Mutex
	running bool
	err     string
}

// devSiteProblem is what keeps a site's dev server from starting, found on reload. env is the
// environment the server runs with.
func (d *daemon) devSiteProblem(site config.Site, env []string) string {
	if site.Kind() != config.TypeRust {
		return nodeSiteProblem(site)
	}
	if runningAsRoot() {
		return "Flock runs as root here, and doesn't run a project's dev server with root's rights"
	}
	path := ""
	for _, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = p
		}
	}
	// The user's own Rust (rustup) does; the Laravel CLI is Flock's (see package rust).
	var missing []string
	if rust.BinDir(d.root) == "" && rust.UserTool(path, filepath.Join(d.root, "bin"), "cargo") == "" {
		missing = append(missing, rust.Toolchain)
	}
	if rust.Binary(d.root, rust.CLITool) == "" {
		missing = append(missing, rust.CLI)
	}
	if len(missing) > 0 {
		running, failed := d.installRust(missing)
		switch {
		case running:
			return fmt.Sprintf("Flock is installing Rust and the Laravel CLI: %s starts once they are there", site.Name)
		case failed != "":
			return fmt.Sprintf("Rust and the Laravel CLI couldn't be installed (%s): run `flock rust install` to try again", failed)
		}
		return fmt.Sprintf("Rust and the Laravel CLI aren't installed: run `flock rust install`, %s needs them", site.Name)
	}
	if !rust.HasCompiler() {
		return "Rust builds with the system's C compiler, which isn't installed: " + rust.CompilerHint()
	}
	return ""
}

// installRust starts installing the packages a Rust site lacks, unless an install runs or failed.
// It reports whether one runs now, and why the last one failed. A finished install reloads, so
// the sites lose their problem.
func (d *daemon) installRust(packages []string) (running bool, failed string) {
	r := &d.rust
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running || r.err != "" || d.binaries == nil {
		return r.running, r.err
	}
	r.running = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		installer := &rust.Installer{Root: d.root, Catalog: d.binaries}
		var err error
		for _, pkg := range packages {
			if _, err = installer.Install(ctx, pkg); err != nil {
				break
			}
		}
		r.mu.Lock()
		r.running = false
		if err != nil {
			r.err = err.Error()
		}
		r.mu.Unlock()
		_ = d.reload()
	}()
	return true, ""
}
