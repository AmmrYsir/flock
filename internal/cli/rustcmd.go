package cli

import (
	"os"
	"os/signal"
	"path/filepath"

	"github.com/spf13/cobra"

	"flock/internal/rust"
)

func newRustCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "rust", Short: "Manage Rust and the Laravel CLI, for Laravel for Rust apps"}

	install := &cobra.Command{
		Use:   "install",
		Short: "Install the newest Rust (rustc, cargo, clippy, rustfmt) and Laravel CLI, or update them",
		Long: "Flock installs both by itself when a Laravel for Rust app is first served. Rust that is installed " +
			"already (rustup) is used as it is: Flock then installs only the Laravel CLI.",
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
			for _, row := range []struct{ label, pkg, tool string }{{"Rust", rust.Toolchain, "cargo"}, {"Laravel CLI", rust.CLI, rust.CLITool}} {
				own := rust.Other(os.Getenv("PATH"), shims, row.tool)
				if row.pkg == rust.Toolchain {
					own = rust.UserTool(os.Getenv("PATH"), shims, row.tool)
				}
				v := rust.Installed(s.root, row.pkg)
				switch {
				case own != "" && (row.pkg == rust.Toolchain || v == ""):
					cmd.Printf("%s: your own, %s\n", row.label, own)
				case v != "":
					cmd.Printf("%s %s\n", row.label, v)
				default:
					cmd.Printf("%s: not installed\n", row.label)
				}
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
