package scheduler

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Status represents the current scheduling state.
type Status struct {
	Enabled  bool
	Interval string // "6h", "12h", "daily", "weekly", or "custom"
	Schedule string // human-readable description
	RawEntry string // the actual cron/task entry
}

// Detect checks if packrat sync is currently scheduled.
func Detect() (*Status, error) {
	if runtime.GOOS == "windows" {
		return detectWindows()
	}
	return detectUnix()
}

func detectUnix() (*Status, error) {
	cmd := exec.Command("crontab", "-l")
	out, err := cmd.Output()

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return &Status{Enabled: false}, nil
		}
		return nil, fmt.Errorf("failed to read crontab: %w", err)
	}

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		if isPackratSyncLine(line) {
			interval := cronToInterval(line)
			return &Status{
				Enabled:  true,
				Interval: interval,
				Schedule: cronToHuman(line),
				RawEntry: line,
			}, nil
		}
	}

	return &Status{Enabled: false}, nil
}

func detectWindows() (*Status, error) {
	cmd := exec.Command("schtasks", "/query", "/tn", "Packrat-Sync", "/fo", "LIST")
	out, err := cmd.Output()

	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return &Status{Enabled: false}, nil
		}
		return nil, fmt.Errorf("failed to query task scheduler: %w", err)
	}

	return &Status{
		Enabled:  true,
		Interval: "unknown",
		Schedule: "Configured in Task Scheduler",
		RawEntry: string(out),
	}, nil
}

// Enable schedules packrat sync at the given interval.
func Enable(interval string) error {
	if runtime.GOOS == "windows" {
		return enableWindows(interval)
	}
	return enableUnix(interval)
}

// readCrontab returns the current user's crontab contents. If no crontab is
// installed for the user it returns ("", nil). Any other failure (permissions,
// missing binary, transient error) is surfaced so callers do not blindly
// overwrite an existing crontab.
func readCrontab() (string, error) {
	cmd := exec.Command("crontab", "-l")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		return "", fmt.Errorf("failed to read crontab: %w", err)
	}
	// "no crontab for <user>" is reported on stderr with exit code 1 across
	// the common crontab implementations (vixie-cron, cronie, busybox, the
	// macOS crontab). Treat that case as an empty crontab; everything else
	// (permissions, transient errors, unexpected exit codes) is fatal so we
	// never silently wipe an existing crontab we failed to read.
	if exitErr.ExitCode() == 1 && strings.Contains(stderr.String(), "no crontab for") {
		return "", nil
	}
	if stderr.Len() > 0 {
		return "", fmt.Errorf("failed to read crontab: %s", strings.TrimSpace(stderr.String()))
	}
	return "", fmt.Errorf("failed to read crontab: %w", err)
}

func enableUnix(interval string) error {
	cronExpr, err := intervalToCron(interval)
	if err != nil {
		return err
	}

	packratPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find packrat executable: %w", err)
	}

	entry := unixCronEntry(cronExpr, packratPath)

	existing, err := readCrontab()
	if err != nil {
		return err
	}

	filtered := filterPackratLines(existing)
	filtered = append(filtered, entry)

	newCrontab := strings.Join(filtered, "\n") + "\n"
	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(newCrontab)

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to update crontab: %w", err)
	}

	return nil
}

func enableWindows(interval string) error {
	packratPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find packrat executable: %w", err)
	}

	exec.Command("schtasks", "/delete", "/tn", "Packrat-Sync", "/f").Run() //nolint:errcheck

	var scheduleType, modifier string
	switch interval {
	case "hourly":
		scheduleType = "HOURLY"
		modifier = "1"
	case "6h":
		scheduleType = "HOURLY"
		modifier = "6"
	case "12h":
		scheduleType = "HOURLY"
		modifier = "12"
	case "daily":
		scheduleType = "DAILY"
		modifier = "1"
	case "weekly":
		scheduleType = "WEEKLY"
		modifier = "1"
	default:
		return fmt.Errorf("unsupported interval for Windows: %s", interval)
	}

	cmd := exec.Command("schtasks", "/create",
		"/tn", "Packrat-Sync",
		"/tr", windowsTaskCommand(packratPath),
		"/sc", scheduleType,
		"/mo", modifier,
		"/f",
	)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to create scheduled task: %w", err)
	}

	return nil
}

// Disable removes the packrat sync schedule.
func Disable() error {
	if runtime.GOOS == "windows" {
		return disableWindows()
	}
	return disableUnix()
}

func disableUnix() error {
	existing, err := readCrontab()
	if err != nil {
		return err
	}
	if existing == "" {
		return nil // no crontab = nothing to disable
	}

	filtered := filterPackratLines(existing)
	newCrontab := strings.Join(filtered, "\n")
	if newCrontab != "" {
		newCrontab += "\n"
	}

	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(newCrontab)
	return cmd.Run()
}

func disableWindows() error {
	cmd := exec.Command("schtasks", "/delete", "/tn", "Packrat-Sync", "/f")
	err := cmd.Run()
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
		return nil // task didn't exist
	}
	return err
}

// isPackratSyncLine reports whether a crontab line is a packrat sync schedule
// entry (as opposed to e.g. an unrelated comment merely mentioning packrat).
func isPackratSyncLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	return strings.Contains(trimmed, "packrat sync") ||
		strings.Contains(trimmed, "packrat' sync") ||
		strings.Contains(trimmed, `packrat" sync`)
}

func isSafeUnquotedShellChar(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_' || r == '.' || r == '/' || r == '-' || r == '+' || r == ':'
}

func shellQuotePath(path string) string {
	if path == "" {
		return "''"
	}
	needsQuote := false
	for _, r := range path {
		if !isSafeUnquotedShellChar(r) {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func unixCronEntry(cronExpr, packratPath string) string {
	return fmt.Sprintf("%s %s sync --quiet", cronExpr, shellQuotePath(packratPath))
}

func windowsTaskCommand(packratPath string) string {
	return fmt.Sprintf(`"%s" sync --quiet`, packratPath)
}

// filterPackratLines removes any existing packrat-sync entries from a crontab
// blob and drops the trailing blank line that strings.Split would otherwise
// introduce on a "\n"-terminated input.
func filterPackratLines(crontab string) []string {
	var out []string
	for _, line := range strings.Split(crontab, "\n") {
		if line == "" {
			continue
		}
		if isPackratSyncLine(line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

func intervalToCron(interval string) (string, error) {
	switch interval {
	case "hourly":
		return "0 * * * *", nil
	case "6h":
		return "0 */6 * * *", nil
	case "12h":
		return "0 */12 * * *", nil
	case "daily":
		return "0 0 * * *", nil
	case "weekly":
		return "0 0 * * 0", nil
	default:
		return "", fmt.Errorf("unsupported interval %q (expected one of: hourly, 6h, 12h, daily, weekly)", interval)
	}
}

func cronToInterval(cronLine string) string {
	fields := strings.Fields(cronLine)
	if len(fields) < 5 {
		return "custom"
	}
	switch strings.Join(fields[:5], " ") {
	case "0 * * * *":
		return "hourly"
	case "0 */6 * * *":
		return "6h"
	case "0 */12 * * *":
		return "12h"
	case "0 0 * * *":
		return "daily"
	case "0 0 * * 0":
		return "weekly"
	default:
		return "custom"
	}
}

func cronToHuman(cronLine string) string {
	switch cronToInterval(cronLine) {
	case "hourly":
		return "Every hour"
	case "6h":
		return "Every 6 hours"
	case "12h":
		return "Every 12 hours"
	case "daily":
		return "Daily at midnight"
	case "weekly":
		return "Weekly on Sunday at midnight"
	default:
		return "Custom schedule"
	}
}
