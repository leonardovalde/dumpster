package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/leonardovalde/dumpster/internal/config"
	"github.com/leonardovalde/dumpster/internal/engine/demo"
	_ "github.com/leonardovalde/dumpster/internal/engine/mysql"
	_ "github.com/leonardovalde/dumpster/internal/engine/postgres"
	"github.com/leonardovalde/dumpster/internal/ui"
)

var version = "0.1.0-dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "init":
			return runInit(args[1:])
		case "version":
			fmt.Printf("dumpster %s\n", version)
			return 0
		case "help":
			printUsage(os.Stdout)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "Error: unknown command %q\n\nRun 'dumpster help' for usage.\n", args[0])
			return 1
		}
	}

	return runTUI(args)
}

func runTUI(args []string) int {
	fs := flag.NewFlagSet("dumpster", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	defaultCfg := config.DefaultConfigPath()
	cfgPath := fs.String("config", defaultCfg, "path to config file")
	ctxName := fs.String("ctx", "", "initial context name")
	demoMode := fs.Bool("demo", false, "run interactive demo with sample data (no database required)")
	showVersion := fs.Bool("version", false, "print version and exit")
	showVersionShort := fs.Bool("v", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout)
			return 0
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n\nRun 'dumpster help' for usage.\n", err)
		return 1
	}

	if *showVersion || *showVersionShort {
		fmt.Printf("dumpster %s\n", version)
		return 0
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "Error: unexpected argument %q\n\nRun 'dumpster help' for usage.\n", fs.Arg(0))
		return 1
	}

	var cfg *config.Config
	if *demoMode {
		cfg = demo.SampleConfig()
	} else {
		loaded, err := config.Load(*cfgPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				printMissingConfig(os.Stderr, *cfgPath, defaultCfg)
				return 1
			}
			fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
			return 1
		}
		cfg = loaded
	}

	if *ctxName != "" {
		if err := verifyContext(cfg, *ctxName); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
	}

	err := ui.Run(ui.Options{
		Config:         cfg,
		InitialContext: *ctxName,
		Demo:           *demoMode,
		Version:        version,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	return 0
}

func runInit(args []string) int {
	fs := flag.NewFlagSet("dumpster init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	defaultCfg := config.DefaultConfigPath()
	cfgPath := fs.String("config", defaultCfg, "path to config file")
	force := fs.Bool("force", false, "overwrite existing config file")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printInitUsage(os.Stdout)
			return 0
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n\nRun 'dumpster init --help' for usage.\n", err)
		return 1
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "Error: unexpected argument %q\n\nRun 'dumpster init --help' for usage.\n", fs.Arg(0))
		return 1
	}

	expanded := config.ExpandPath(*cfgPath)
	if _, err := os.Stat(expanded); err == nil {
		if !*force {
			fmt.Fprintf(os.Stderr, "Error: config file already exists at %s\nUse --force to overwrite it.\n", expanded)
			return 1
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "Error checking config path: %v\n", err)
		return 1
	}

	if err := config.Save(expanded, config.SampleConfig()); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing config: %v\n", err)
		return 1
	}

	fmt.Printf("Created starter config at %s\n\n", expanded)
	fmt.Println("Next steps:")
	fmt.Println("  1. Edit the config with your database hosts and users.")
	fmt.Println("  2. Export your password environment variables, for example:")
	fmt.Println("       export PROD_MYSQL_PASS='your-mysql-password'")
	fmt.Println("       export PGPASSWORD='your-postgres-password'")
	if *cfgPath != defaultCfg {
		fmt.Printf("  3. Launch dumpster:\n       dumpster --config %s\n", *cfgPath)
	} else {
		fmt.Println("  3. Launch dumpster:")
		fmt.Println("       dumpster")
	}

	return 0
}

func verifyContext(cfg *config.Config, name string) error {
	if _, err := cfg.FindContext(name); err == nil {
		return nil
	}
	if len(cfg.Contexts) == 0 {
		return fmt.Errorf("context %q not found (no contexts configured)", name)
	}
	names := make([]string, len(cfg.Contexts))
	for i, c := range cfg.Contexts {
		names[i] = c.Name
	}
	return fmt.Errorf("context %q not found (available contexts: %s)", name, strings.Join(names, ", "))
}

func printMissingConfig(w io.Writer, cfgPath, defaultCfg string) {
	expanded := config.ExpandPath(cfgPath)
	fmt.Fprintf(w, "No configuration file found at %s\n", expanded)
	if cfgPath == defaultCfg {
		fmt.Fprintf(w, "Expected default config location: ~/.config/dumpster/config.yaml\n")
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Get started:")
	if cfgPath != defaultCfg {
		fmt.Fprintf(w, "  Generate a starter config:   dumpster init --config %s\n", cfgPath)
	} else {
		fmt.Fprintln(w, "  Generate a starter config:   dumpster init")
	}
	fmt.Fprintln(w, "  Try the interactive demo:    dumpster --demo")
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `dumpster - interactive TUI for MySQL & PostgreSQL dumps

Usage:
  dumpster [flags]
  dumpster <command> [flags]

Commands:
  init       Write a starter config file (default: ~/.config/dumpster/config.yaml)
  version    Print version information
  help       Show this help message

Flags:
  --config <path>   Path to configuration file (default: %s)
  --ctx <name>      Start directly in the named database context
  --demo            Launch with built-in demo data (no database required)
  -v, --version     Print version and exit
  -h, --help        Show this help message

Examples:
  dumpster --demo                 Try the TUI immediately without a database
  dumpster init                   Create ~/.config/dumpster/config.yaml
  dumpster --ctx prod-mysql       Open the TUI on a specific context
`, config.DefaultConfigPath())
}

func printInitUsage(w io.Writer) {
	fmt.Fprintf(w, `Usage:
  dumpster init [flags]

Write a starter dumpster configuration file.

Flags:
  --config <path>   Destination path (default: %s)
  --force           Overwrite existing config file
  -h, --help        Show this help message
`, config.DefaultConfigPath())
}
