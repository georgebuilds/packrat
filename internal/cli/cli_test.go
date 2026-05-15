package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{1, "1 B"},
		{1023, "1023 B"},
		{1024, "1.00 KB"},
		{1536, "1.50 KB"},
		{1024 * 1024, "1.00 MB"},
		{1024 * 1024 * 1024, "1.00 GB"},
		{1024 * 1024 * 1024 * 1024, "1.00 TB"},
		{-1024, "-1.00 KB"},
		{-512, "-512 B"},
	}
	for _, tt := range tests {
		if got := FormatBytes(tt.in); got != tt.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLabel(t *testing.T) {
	if got := Label("Wikipedia", "https://example.com"); got != "Wikipedia (https://example.com)" {
		t.Errorf("Label with name = %q", got)
	}
	if got := Label("", "https://example.com"); got != "https://example.com" {
		t.Errorf("Label without name = %q", got)
	}
}

func TestCounter(t *testing.T) {
	var c Counter
	if c.Get("missing") != 0 {
		t.Fatalf("zero counter Get != 0")
	}
	c.Inc("a")
	c.Inc("a")
	c.Inc("b")
	if c.Get("a") != 2 || c.Get("b") != 1 {
		t.Fatalf("counts wrong: a=%d b=%d", c.Get("a"), c.Get("b"))
	}
}

func TestPrintHeader(t *testing.T) {
	var buf bytes.Buffer
	PrintHeader(&buf, "packrat-foo — bar")
	out := buf.String()
	if !strings.HasPrefix(out, "packrat-foo — bar\n") {
		t.Errorf("missing title: %q", out)
	}
	if !strings.Contains(out, strings.Repeat("─", 40)) {
		t.Errorf("missing divider: %q", out)
	}
}
