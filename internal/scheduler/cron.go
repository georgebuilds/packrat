package scheduler

import (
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
		if strings.Contains(line, "packrat") && strings.Contains(line, "sync") {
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

func enableUnix(interval string) error {
	cronExpr := intervalToCron(interval)

	packratPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find packrat executable: %w", err)
	}

	entry := fmt.Sprintf("%s %s sync --quiet", cronExpr, packratPath)

	cmd := exec.Command("crontab", "-l")
	existing, _ := cmd.Output()

	var filtered []string
	for _, line := range strings.Split(string(existing), "\n") {
		if !strings.Contains(line, "packrat") || strings.HasPrefix(strings.TrimSpace(line), "#") {
			filtered = append(filtered, line)
		}
	}
	filtered = append(filtered, entry)

	newCrontab := strings.Join(filtered, "\n") + "\n"
	cmd = exec.Command("crontab", "-")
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
		"/tr", fmt.Sprintf(`"%s sync --quiet"`, packratPath),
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
	cmd := exec.Command("crontab", "-l")
	existing, err := cmd.Output()
	if err != nil {
		return nil // no crontab = nothing to disable
	}

	var filtered []string
	for _, line := range strings.Split(string(existing), "\n") {
		if !strings.Contains(line, "packrat") || strings.HasPrefix(strings.TrimSpace(line), "#") {
			filtered = append(filtered, line)
		}
	}

	newCrontab := strings.Join(filtered, "\n") + "\n"
	cmd = exec.Command("crontab", "-")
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

func intervalToCron(interval string) string {
	switch interval {
	case "hourly":
		return "0 * * * *"
	case "6h":
		return "0 */6 * * *"
	case "12h":
		return "0 */12 * * *"
	case "daily":
		return "0 0 * * *"
	case "weekly":
		return "0 0 * * 0"
	default:
		return interval // pass through raw cron expressions
	}
}

func cronToInterval(cronLine string) string {
	switch {
	case strings.Contains(cronLine, "*/6"):
		return "6h"
	case strings.Contains(cronLine, "*/12"):
		return "12h"
	case strings.Contains(cronLine, "0 * * * *"):
		return "hourly"
	case strings.Contains(cronLine, "0 0 * * *"):
		return "daily"
	case strings.Contains(cronLine, "0 0 * * 0"):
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
