package cli

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"flock/internal/rust"
)

func newRustCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "rust", Short: "Manage Rust and the Laravel CLI, for Laravel for Rust apps"}

	install := &cobra.Command{
		Use:   "install",
		Short: "Install the newest Rust (rustc, cargo, clippy, rustfmt) and Laravel CLI, or update them",
		Long: "Flock installs the Laravel CLI by itself and keeps it current, and installs Rust when a Laravel for " +
			"Rust app first needs it: when `laravel new` makes one, or when one is first served. Rust that is " +
			"installed already (rustup) is used as it is.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := load()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			return installRust(ctx, s, cmd.OutOrStdout())
		},
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "Show the Rust and Laravel CLI the shims run",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := load()
			if err != nil {
				return err
			}
			shims := filepath.Join(s.root, "bin")
			// Someone's own Rust (rustup) is used as it is; the Laravel CLI is always Flock's.
			own := rust.UserTool(os.Getenv("PATH"), shims, "cargo")
			switch v := rust.Installed(s.root, rust.Toolchain); {
			case own != "":
				cmd.Printf("Rust: your own, %s\n", own)
			case v != "":
				cmd.Printf("Rust %s\n", v)
			default:
				cmd.Println("Rust: not installed (Flock installs it when a Rust app first needs it)")
			}
			if v := rust.Installed(s.root, rust.CLI); v != "" {
				cmd.Printf("Laravel CLI %s\n", v)
			} else {
				cmd.Println("Laravel CLI: not installed (Flock installs it when it starts, and when laravel is first run)")
			}
			// Flock's laravel only runs when its shims come first on PATH.
			if first, err := exec.LookPath(rust.CLITool); err == nil && !strings.EqualFold(evalDir(filepath.Dir(first)), evalDir(shims)) {
				cmd.Printf("another laravel comes before Flock's on PATH: %s — put %s first to use Flock's\n", first, shims)
			}
			if !rust.HasCompiler() {
				cmd.Printf("no C compiler, which Rust builds with: %s\n", rust.CompilerHint())
			}
			return nil
		},
	}

	cmd.AddCommand(install, list)
	return cmd
}

// evalDir is dir with its symlinks resolved, or dir itself when it can't be.
func evalDir(dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return filepath.Clean(dir)
}
