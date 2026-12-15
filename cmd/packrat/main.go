package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/git"
	"github.com/georgebuilds/packrat/internal/hf"
	"github.com/georgebuilds/packrat/internal/ipfs"
	"github.com/georgebuilds/packrat/internal/osm"
	"github.com/georgebuilds/packrat/internal/rss"
	"github.com/georgebuilds/packrat/internal/ui"
	"github.com/georgebuilds/packrat/internal/wiki"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "add":
			runAdd(os.Args[2:])
			return
		case "sync":
			runSync(os.Args[2:])
			return
		case "version", "--version", "-v":
			fmt.Printf("packrat %s (commit: %s, built: %s)\n", version, commit, date)
			return
		case "help", "--help", "-h":
			printUsage()
			return
		}
	}

	if err := ui.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// runAdd handles: packrat add <url> [--lfs] [--branches=a,b] [--disabled]
func runAdd(args []string) {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	lfs := fs.Bool("lfs", false, "fetch Git LFS objects")
	branches := fs.String("branches", "", "comma-separated branch names (empty = all)")
	disabled := fs.Bool("disabled", false, "add repo in disabled state")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: packrat add <url> [--lfs] [--branches=main,develop] [--disabled]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(1)
	}

	url := fs.Arg(0)
	if url == "" {
		fs.Usage()
		os.Exit(1)
	}

	var branchList []string
	if *branches != "" {
		for _, b := range strings.Split(*branches, ",") {
			if b = strings.TrimSpace(b); b != "" {
				branchList = append(branchList, b)
			}
		}
	}

	repo := config.Repo{
		URL:      url,
		Branches: branchList,
		LFS:      *lfs,
		Enabled:  !*disabled,
	}

	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "error")

	if err := config.AddRepo(manifestPath, repo); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Added %s\n", url)
	if len(branchList) > 0 {
		fmt.Printf("Branches: %s\n", strings.Join(branchList, ", "))
	}
	if *lfs {
		fmt.Println("LFS: enabled")
	}
	if *disabled {
		fmt.Println("State: disabled")
	}
}

// runSync runs a full sync across all source types, optionally silently.
func runSync(args []string) {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	quiet := fs.Bool("quiet", false, "suppress all output (for scheduled/cron runs)")
	if err := fs.Parse(args); err != nil {
		os.Exit(1)
	}

	if *quiet {
		devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err == nil {
			os.Stdout = devNull
			os.Stderr = devNull
		}
	}

	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "error")

	exitCode := 0

	gitSum, err := git.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "git sync error: %v\n", err)
		exitCode = 1
	} else if gitSum != nil && gitSum.HasErrors() {
		for _, result := range gitSum.Failed() {
			fmt.Fprintf(os.Stderr, "git sync error: %v\n", result.Error)
		}
		exitCode = 1
	}

	if results, err := ipfs.Sync(manifestPath); err != nil {
		fmt.Fprintf(os.Stderr, "ipfs sync error: %v\n", err)
		exitCode = 1
	} else {
		for _, result := range results {
			if result.Error != nil {
				fmt.Fprintf(os.Stderr, "ipfs sync error: %v\n", result.Error)
				exitCode = 1
			}
		}
	}

	if results, err := wiki.Sync(manifestPath); err != nil {
		fmt.Fprintf(os.Stderr, "wiki sync error: %v\n", err)
		exitCode = 1
	} else {
		for _, result := range results {
			if result.Error != nil {
				fmt.Fprintf(os.Stderr, "wiki sync error: %v\n", result.Error)
				exitCode = 1
			}
		}
	}

	if results, err := rss.Sync(manifestPath); err != nil {
		fmt.Fprintf(os.Stderr, "rss sync error: %v\n", err)
		exitCode = 1
	} else {
		for _, result := range results {
			if result.Error != nil {
				fmt.Fprintf(os.Stderr, "rss sync error: %v\n", result.Error)
				exitCode = 1
			}
		}
	}

	osmResults, err := osm.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "osm sync error: %v\n", err)
		exitCode = 1
	} else {
		for _, result := range osmResults {
			if result.Error != nil {
				exitCode = 1
				break
			}
		}
	}
	if !*quiet && len(osmResults) > 0 {
		printOSMResults(osmResults)
	}

	hfResults, err := hf.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hf sync error: %v\n", err)
		exitCode = 1
	} else {
		for _, r := range hfResults {
			if r.Error != nil {
				exitCode = 1
				break
			}
		}
	}
	if !*quiet && len(hfResults) > 0 {
		printHFResults(hfResults)
	}

	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

// printOSMResults surfaces a per-region summary using the same cli.Counter
// + cli.PrintHeader pattern the per-source CLIs use. Quiet mode skips this
// path entirely (the caller checks --quiet before invoking).
func printOSMResults(rs []osm.DownloadResult) {
	cli.PrintHeader(os.Stdout, "Maps")
	var counter cli.Counter
	var totalBytes int64
	for _, r := range rs {
		switch {
		case r.Error != nil:
			counter.Inc("failed")
			fmt.Fprintf(os.Stdout, "  ✗ %s: %v\n", r.Region.Name, r.Error)
		case r.Action == "downloaded":
			counter.Inc("downloaded")
			totalBytes += r.BytesWritten
			fmt.Fprintf(os.Stdout, "  ✓ %s: %s\n", r.Region.Name, cli.FormatBytes(r.BytesWritten))
		case r.Action == "up-to-date":
			counter.Inc("up-to-date")
			fmt.Fprintf(os.Stdout, "  - %s: up-to-date\n", r.Region.Name)
		default:
			counter.Inc("skipped")
			fmt.Fprintf(os.Stdout, "  - %s: skipped\n", r.Region.Name)
		}
	}
	fmt.Fprintf(os.Stdout, "%d downloaded (%s), %d up-to-date, %d skipped, %d failed\n",
		counter.Get("downloaded"), cli.FormatBytes(totalBytes),
		counter.Get("up-to-date"), counter.Get("skipped"), counter.Get("failed"))
}

// printHFResults surfaces a per-model summary in the same shape as the other
// sources: cli.PrintHeader banner, per-row icon + display name + action, and
// a closing counters line.
func printHFResults(rs []hf.SyncResult) {
	cli.PrintHeader(os.Stdout, "HF Models")
	var counter cli.Counter
	for _, r := range rs {
		switch {
		case r.Error != nil:
			counter.Inc("failed")
			fmt.Fprintf(os.Stdout, "  ✗ %s: %v\n", r.Model.DisplayName(), r.Error)
		case r.Action == "cloned":
			counter.Inc("cloned")
			fmt.Fprintf(os.Stdout, "  ✓ %s: cloned (%s)\n", r.Model.DisplayName(), r.Duration.Round(1e6))
		case r.Action == "fetched":
			counter.Inc("fetched")
			fmt.Fprintf(os.Stdout, "  ✓ %s: fetched (%s)\n", r.Model.DisplayName(), r.Duration.Round(1e6))
		default:
			counter.Inc("skipped")
			fmt.Fprintf(os.Stdout, "  - %s: skipped\n", r.Model.DisplayName())
		}
	}
	fmt.Fprintf(os.Stdout, "%d cloned, %d fetched, %d skipped, %d failed\n",
		counter.Get("cloned"), counter.Get("fetched"),
		counter.Get("skipped"), counter.Get("failed"))
}

func printUsage() {
	fmt.Print(`packrat — Git & IPFS Archival

Usage:
  packrat               launch interactive TUI
  packrat add <url>     add a repository (headless)
  packrat sync          run full sync (all sources)
  packrat version       print version and exit

Add flags:
  --lfs                 fetch Git LFS objects
  --branches=a,b        track specific branches (default: all)
  --disabled            add in disabled state

Sync flags:
  --quiet               suppress all output (for cron/scheduled use)

`)
}
