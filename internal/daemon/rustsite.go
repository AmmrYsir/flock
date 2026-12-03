package daemon

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"flock/internal/rust"
	"flock/internal/sitetype"
	"flock/internal/supervisor"
	"flock/internal/web"
)

// toolInstall is the install of a toolchain (Rust, Go) and the Laravel CLI that the first Laravel
// for Rust or for Go site starts. A failed one isn't retried by itself: `flock rust install` or
// `flock go install` tries again.
type toolInstall struct {
	mu      sync.Mutex
	running bool
	started time.Time
	err     string
}

// laravelCLI is the daemon keeping the Laravel CLI installed and current: it comes with Flock, as
// Composer does, so `laravel new` works before there is a site, and follows the manifest's newest.
type laravelCLI struct {
	mu      sync.Mutex
	running bool
	// failures counts the installs that failed in a row, and retry is the timer of the next try:
	// a download that fails (no network at start) is tried again, at longer and longer intervals.
	failures int
	retry    *time.Timer
}

// laravelRetry is how long after its n-th failure in a row the install is tried again: a minute,
// doubling up to an hour.
func laravelRetry(n int) time.Duration {
	return min(time.Minute<<min(n-1, 6), time.Hour)
}

// ensureLaravelCLI installs the newest Laravel CLI the channel has, unless it is installed. It
// doesn't block on the download. It runs at start, after every manifest fetch that changed
// something, and again a while after an install that failed. The Rust toolchain isn't installed here: it is big, and comes when it is first needed.
func (d *daemon) ensureLaravelCLI() {
	if d.binaries == nil {
		return
	}
	latest, ok := rust.Latest(d.binaries.Manifest(), rust.CLI)
	if !ok || latest.Version == rust.Installed(d.root, rust.CLI) {
		return
	}
	l := &d.laravel
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		return
	}
	if l.retry != nil {
		l.retry.Stop()
		l.retry = nil
	}
	l.running = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		_, err := (&rust.Installer{Root: d.root, Catalog: d.binaries}).Install(ctx, rust.CLI)
		l.mu.Lock()
		l.running = false
		if err != nil {
			l.failures++
			l.retry = time.AfterFunc(laravelRetry(l.failures), d.ensureLaravelCLI)
		} else {
			l.failures = 0
		}
		l.mu.Unlock()
		if err == nil {
			// A Rust site waiting for it loses its problem.
			_ = d.reload()
		}
	}()
}

// toolInstalls are the installs the dev server types' sites started, by the type's key.
type toolInstalls struct {
	mu     sync.Mutex
	byType map[string]*toolInstall
}

// of is the install of a type.
func (t *toolInstalls) of(key string) *toolInstall {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byType == nil {
		t.byType = map[string]*toolInstall{}
	}
	if t.byType[key] == nil {
		t.byType[key] = &toolInstall{}
	}
	return t.byType[key]
}

// toolsInstalling reports whether the install for a site type runs, and for how many seconds.
func (d *daemon) toolsInstalling(kind string) (seconds int, running bool) {
	r := d.installs.of(kind)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running {
		return 0, false
	}
	return int(time.Since(r.started).Seconds()), true
}

// devSiteProblem is what keeps a site's dev server from starting, found on reload. env is the
// environment the server runs with. What the type requires and isn't there is installed.
func (d *daemon) devSiteProblem(dev sitetype.DevServer, run sitetype.Run, env []string) string {
	if runningAsRoot() {
		return "Flock runs as root here, and doesn't run a project's dev server with root's rights"
	}
	path := ""
	for _, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = p
		}
	}
	var names, missing []string
	for _, r := range dev.Requires() {
		names = append(names, r.Name)
		if !r.Has(d.root, path) {
			missing = append(missing, r.Package)
		}
	}
	if len(missing) > 0 {
		all := strings.Join(names, " and ")
		running, failed := d.installTools(d.installs.of(dev.Key()), missing)
		switch {
		case running:
			return fmt.Sprintf("Flock is installing %s: %s starts once they are there", all, run.Name)
		case failed != "":
			return fmt.Sprintf("%s couldn't be installed (%s): run `flock %s install` to try again", all, failed, dev.Key())
		}
		return fmt.Sprintf("%s aren't installed: run `flock %s install`, %s needs them", all, dev.Key(), run.Name)
	}
	return dev.Problem(run)
}

// installTools starts installing the packages a Rust or Go site lacks, unless that install (r)
// runs or failed. It reports whether one runs now, and why the last one failed. A finished install
// reloads, so the sites lose their problem.
func (d *daemon) installTools(r *toolInstall, packages []string) (running bool, failed string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running || r.err != "" || d.binaries == nil {
		return r.running, r.err
	}
	r.running, r.started = true, time.Now()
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

// rustBuildSeen is what a Rust site's build was doing when its log was last read.
type rustBuildSeen struct {
	at time.Time
	sitetype.Progress
}

// rustWaking fills in what a starting site whose app is compiled waits for: its build, read from
// the dev server's log. The web server asks with every request, so a reading is kept for a second.
func (d *daemon) rustWaking(site string, spec supervisor.Spec, builder sitetype.Builder, waking *web.Waking) {
	r := &d.node
	r.mu.Lock()
	seen, started := r.builds[site], r.started[site]
	r.mu.Unlock()
	if time.Since(seen.at) > time.Second {
		seen = rustBuildSeen{at: time.Now(), Progress: builder.BuildProgress(logTail(spec.LogFile, 256<<10), spec.Dir)}
		r.mu.Lock()
		r.builds[site] = seen
		r.mu.Unlock()
	}
	waking.Phase, waking.Detail, waking.Count, waking.Total, waking.Output = seen.Phase, seen.Detail, seen.Count, seen.Total, seen.Output
	if !started.IsZero() {
		waking.Elapsed = int(time.Since(started).Seconds())
	}
}

// logTail is the end of a log file, at most n bytes of it.
func logTail(path string, n int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > n {
		_, _ = f.Seek(-n, io.SeekEnd)
	}
	data, _ := io.ReadAll(f)
	return data
}
