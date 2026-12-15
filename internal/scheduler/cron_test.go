package scheduler

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// canonicalIntervals lists every interval the scheduler claims to support.
// It is the source of truth for the round-trip test below.
var canonicalIntervals = []string{"hourly", "6h", "12h", "daily", "weekly"}

func TestIntervalToCron(t *testing.T) {
	t.Run("allowlisted intervals", func(t *testing.T) {
		cases := map[string]string{
			"hourly": "0 * * * *",
			"6h":     "0 */6 * * *",
			"12h":    "0 */12 * * *",
			"daily":  "0 0 * * *",
			"weekly": "0 0 * * 0",
		}
		for in, want := range cases {
			t.Run(in, func(t *testing.T) {
				got, err := intervalToCron(in)
				if err != nil {
					t.Fatalf("intervalToCron(%q) error = %v", in, err)
				}
				if got != want {
					t.Errorf("intervalToCron(%q) = %q, want %q", in, got, want)
				}
			})
		}
	})

	t.Run("unknown intervals return error", func(t *testing.T) {
		cases := []string{"", "yearly", "5m", "every-monday", "0 * * * *", "HOURLY"}
		for _, in := range cases {
			t.Run(in, func(t *testing.T) {
				got, err := intervalToCron(in)
				if err == nil {
					t.Errorf("intervalToCron(%q) = %q, want error", in, got)
				}
				if err != nil && !strings.Contains(err.Error(), in) && in != "" {
					t.Errorf("intervalToCron(%q) error = %v, want it to name the offending input", in, err)
				}
			})
		}
	})

	t.Run("empty input names empty in error", func(t *testing.T) {
		// The general "names the input" assertion above skips "" because
		// strings.Contains is trivially true for it; verify separately that
		// the error message is at least non-empty and informative.
		_, err := intervalToCron("")
		if err == nil {
			t.Fatalf("intervalToCron(\"\") should error")
		}
		if !strings.Contains(err.Error(), "unsupported interval") {
			t.Errorf("error = %v, want it to mention 'unsupported interval'", err)
		}
	})
}

func TestCronToInterval(t *testing.T) {
	t.Run("canonical cron expressions map back to interval names", func(t *testing.T) {
		cases := map[string]string{
			"0 * * * *":   "hourly",
			"0 */6 * * *": "6h",
			"0 */12 * * *": "12h",
			"0 0 * * *":   "daily",
			"0 0 * * 0":   "weekly",
		}
		for in, want := range cases {
			t.Run(in, func(t *testing.T) {
				if got := cronToInterval(in); got != want {
					t.Errorf("cronToInterval(%q) = %q, want %q", in, got, want)
				}
			})
		}
	})

	t.Run("unknown expressions map to custom", func(t *testing.T) {
		cases := []string{
			"",
			"* * * * *",
			"30 14 * * 1",
			"0 9-17 * * 1-5",
			"@reboot",
			"10 * * * * /usr/local/bin/packrat sync --quiet",
			"10 0 * * * /usr/local/bin/packrat sync --quiet",
			"20 0 * * 0 /usr/local/bin/packrat sync --quiet",
			"0 */6 * * 1 /usr/local/bin/packrat sync --quiet",
			"*/6 * * * * /usr/local/bin/packrat sync --quiet",
			"30 */12 * * * /usr/local/bin/packrat sync --quiet",
			"0 */12 * * 1-5 /usr/local/bin/packrat sync --quiet",
		}
		for _, in := range cases {
			t.Run(in, func(t *testing.T) {
				if got := cronToInterval(in); got != "custom" {
					t.Errorf("cronToInterval(%q) = %q, want \"custom\"", in, got)
				}
			})
		}
	})

	t.Run("matches when cron line includes the command", func(t *testing.T) {
		// Real crontab entries include the command after the schedule.
		// cronToInterval is called on whole lines, so it must still identify
		// the interval correctly in that case.
		cases := map[string]string{
			"0 * * * * /usr/local/bin/packrat sync --quiet":    "hourly",
			"0 */6 * * * /usr/local/bin/packrat sync --quiet":  "6h",
			"0 */12 * * * /usr/local/bin/packrat sync --quiet": "12h",
			"0 0 * * * /usr/local/bin/packrat sync --quiet":    "daily",
			"0 0 * * 0 /usr/local/bin/packrat sync --quiet":    "weekly",
		}
		for in, want := range cases {
			t.Run(want, func(t *testing.T) {
				if got := cronToInterval(in); got != want {
					t.Errorf("cronToInterval(%q) = %q, want %q", in, got, want)
				}
			})
		}
	})
}

func TestIntervalCronRoundTrip(t *testing.T) {
	// For every allowlisted interval, intervalToCron then cronToInterval
	// should return the same name. This is the contract Detect() relies on.
	for _, name := range canonicalIntervals {
		t.Run(name, func(t *testing.T) {
			cron, err := intervalToCron(name)
			if err != nil {
				t.Fatalf("intervalToCron(%q) error = %v", name, err)
			}
			back := cronToInterval(cron)
			if back != name {
				t.Errorf("round-trip %q -> %q -> %q (want %q)", name, cron, back, name)
			}
		})
	}
}

func TestIsPackratSyncLine(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"actual sync entry", "0 * * * * /usr/local/bin/packrat sync --quiet", true},
		{"quoted sync entry with spaces", "0 * * * * '/Users/alice/My Apps/packrat' sync --quiet", true},
		{"double-quoted sync entry with spaces", `0 * * * * "/Users/alice/My Apps/packrat" sync --quiet`, true},
		{"sync entry with leading whitespace", "  0 0 * * * /usr/bin/packrat sync", true},
		{"comment mentioning packrat", "# remember to run packrat sync nightly", false},
		{"comment with leading whitespace", "   # packrat sync notes", false},
		{"unrelated cron entry", "0 * * * * /usr/bin/backup --quiet", false},
		{"empty line", "", false},
		{"sync substring without packrat", "0 * * * * /usr/bin/other sync", false},
		{"packrat without sync", "0 * * * * /usr/bin/packrat status", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPackratSyncLine(tc.in); got != tc.want {
				t.Errorf("isPackratSyncLine(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestFilterPackratLines(t *testing.T) {
	t.Run("removes packrat entries, keeps everything else", func(t *testing.T) {
		in := strings.Join([]string{
			"# user crontab",
			"0 3 * * * /usr/bin/backup",
			"0 * * * * /usr/local/bin/packrat sync --quiet",
			"30 14 * * 1 /usr/bin/weekly-task",
			"0 0 * * * /usr/local/bin/packrat sync --quiet",
			"",
		}, "\n")
		got := filterPackratLines(in)
		want := []string{
			"# user crontab",
			"0 3 * * * /usr/bin/backup",
			"30 14 * * 1 /usr/bin/weekly-task",
		}
		if len(got) != len(want) {
			t.Fatalf("filterPackratLines returned %d lines, want %d: %#v", len(got), len(want), got)
		}
		for i, line := range got {
			if line != want[i] {
				t.Errorf("line %d = %q, want %q", i, line, want[i])
			}
		}
	})

	t.Run("keeps comments that merely mention packrat", func(t *testing.T) {
		in := "# packrat sync runs nightly via systemd\n0 3 * * * /usr/bin/backup\n"
		got := filterPackratLines(in)
		if len(got) != 2 {
			t.Fatalf("expected 2 lines, got %d: %#v", len(got), got)
		}
		if got[0] != "# packrat sync runs nightly via systemd" {
			t.Errorf("comment dropped: %q", got[0])
		}
	})

	t.Run("empty input yields nil slice", func(t *testing.T) {
		got := filterPackratLines("")
		if len(got) != 0 {
			t.Errorf("filterPackratLines(\"\") = %#v, want empty", got)
		}
	})

	t.Run("only packrat entries yields empty slice", func(t *testing.T) {
		in := "0 * * * * /usr/local/bin/packrat sync\n0 0 * * * /usr/local/bin/packrat sync\n"
		got := filterPackratLines(in)
		if len(got) != 0 {
			t.Errorf("filterPackratLines = %#v, want empty", got)
		}
	})
}

func TestScheduledCommandQuoting(t *testing.T) {
	t.Run("windows quotes executable only", func(t *testing.T) {
		got := windowsTaskCommand(`C:\Program Files\Packrat\packrat.exe`)
		want := `"C:\Program Files\Packrat\packrat.exe" sync --quiet`
		if got != want {
			t.Fatalf("windowsTaskCommand = %q, want %q", got, want)
		}
	})

	t.Run("unix leaves safe paths unquoted and shell-quotes spaced paths", func(t *testing.T) {
		plain := unixCronEntry("0 * * * *", "/usr/local/bin/packrat")
		if plain != "0 * * * * /usr/local/bin/packrat sync --quiet" {
			t.Fatalf("plain unixCronEntry = %q", plain)
		}

		spaced := unixCronEntry("0 */6 * * *", "/Users/alice/My Apps/packrat")
		wantSpaced := "0 */6 * * * '/Users/alice/My Apps/packrat' sync --quiet"
		if spaced != wantSpaced {
			t.Fatalf("spaced unixCronEntry = %q, want %q", spaced, wantSpaced)
		}
		if !isPackratSyncLine(spaced) {
			t.Fatalf("isPackratSyncLine(%q) = false, want true", spaced)
		}
		if got := cronToInterval(spaced); got != "6h" {
			t.Fatalf("cronToInterval(%q) = %q, want 6h", spaced, got)
		}
		if rem := filterPackratLines(spaced + "\n"); len(rem) != 0 {
			t.Fatalf("filterPackratLines did not remove quoted entry: %#v", rem)
		}

		apostrophe := unixCronEntry("0 0 * * *", "/tmp/alice's tools/packrat")
		wantApostrophe := `0 0 * * * '/tmp/alice'\''s tools/packrat' sync --quiet`
		if apostrophe != wantApostrophe {
			t.Fatalf("apostrophe unixCronEntry = %q, want %q", apostrophe, wantApostrophe)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("posix sh executes quoted path with space and apostrophe", func(t *testing.T) {
			binDir := filepath.Join(t.TempDir(), "my 'tools'")
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				t.Fatal(err)
			}
			binPath := filepath.Join(binDir, "packrat")
			if err := os.WriteFile(binPath, []byte("#!/bin/sh\nprintf '%s|%s' \"$1\" \"$2\"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			entry := unixCronEntry("0 * * * *", binPath)
			cmdStr := strings.TrimPrefix(entry, "0 * * * * ")
			out, err := exec.Command("/bin/sh", "-c", cmdStr).CombinedOutput()
			if err != nil {
				t.Fatalf("/bin/sh -c %q failed: %v (%s)", cmdStr, err, out)
			}
			if string(out) != "sync|--quiet" {
				t.Fatalf("got %q, want %q", string(out), "sync|--quiet")
			}
		})
	}
}
