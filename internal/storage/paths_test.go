package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"basic ascii", "hello world", "hello-world"},
		{"already slug", "hello-world", "hello-world"},
		{"mixed case", "Hello World", "hello-world"},
		{"multiple spaces", "hello   world", "hello-world"},
		{"unicode", "café résumé", "caf-r-sum"},
		{"all symbols", "!@#$%^&*()", "_"},
		{"empty", "", "_"},
		{"only dashes", "---", "_"},
		{"leading/trailing symbols", "--hello--", "hello"},
		{"underscores become dashes", "hello_world", "hello-world"},
		{"digits preserved", "abc123", "abc123"},
		{"trim trailing dash after truncation", strings.Repeat("a", 79) + "!bbb", strings.Repeat("a", 79)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Slugify(tt.in)
			if got != tt.want {
				t.Errorf("Slugify(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}

	t.Run("long input truncated to 80 bytes", func(t *testing.T) {
		in := strings.Repeat("a", 200)
		got := Slugify(in)
		if len(got) > 80 {
			t.Errorf("Slugify length = %d, want <= 80", len(got))
		}
		if got != strings.Repeat("a", 80) {
			t.Errorf("unexpected truncated value: %q", got)
		}
	})

	t.Run("no trailing dash after any input", func(t *testing.T) {
		for _, in := range []string{"abc!", "abc---", "abc!!!", strings.Repeat("a", 80) + "!"} {
			got := Slugify(in)
			if strings.HasSuffix(got, "-") {
				t.Errorf("Slugify(%q) = %q has trailing dash", in, got)
			}
		}
	})
}

func TestSafeSegment(t *testing.T) {
	t.Run("rejects", func(t *testing.T) {
		bad := []struct {
			name, in string
		}{
			{"empty", ""},
			{"dot", "."},
			{"dotdot", ".."},
			{"slash", "foo/bar"},
			{"backslash", "foo\\bar"},
			{"nul", "foo\x00bar"},
			{"hidden", ".hidden"},
		}
		for _, tt := range bad {
			t.Run(tt.name, func(t *testing.T) {
				if _, err := SafeSegment(tt.in); err == nil {
					t.Errorf("SafeSegment(%q) = nil error, want error", tt.in)
				}
			})
		}
	})

	t.Run("accepts", func(t *testing.T) {
		good := []string{"foo", "foo.bar", "foo-bar_baz", "Foo123"}
		for _, in := range good {
			t.Run(in, func(t *testing.T) {
				got, err := SafeSegment(in)
				if err != nil {
					t.Errorf("SafeSegment(%q) error = %v", in, err)
				}
				if got != in {
					t.Errorf("SafeSegment(%q) = %q, want unchanged", in, got)
				}
			})
		}
	})
}

func TestMirrorPath(t *testing.T) {
	base := "/tmp/packrat"

	t.Run("happy path", func(t *testing.T) {
		got, err := MirrorPath(base, "https://github.com/laravel/framework")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join(base, "mirrors", "github.com", "laravel", "framework.git")
		if got != want {
			t.Errorf("MirrorPath = %q, want %q", got, want)
		}
	})

	t.Run("traversal in path rejected", func(t *testing.T) {
		_, err := MirrorPath(base, "https://github.com/../../etc/passwd")
		if err == nil {
			t.Errorf("expected error for traversal URL")
		}
	})

	t.Run("dot segment rejected", func(t *testing.T) {
		_, err := MirrorPath(base, "https://github.com/./foo")
		if err == nil {
			t.Errorf("expected error for dot segment")
		}
	})

	t.Run("empty host rejected", func(t *testing.T) {
		_, err := MirrorPath(base, "/no/host/here")
		if err == nil {
			t.Errorf("expected error for empty host")
		}
	})

	t.Run("empty path rejected", func(t *testing.T) {
		_, err := MirrorPath(base, "https://github.com")
		if err == nil {
			t.Errorf("expected error for empty path")
		}
	})
}

func TestSnapshotPath(t *testing.T) {
	base := "/tmp/packrat"

	t.Run("ipfs scheme", func(t *testing.T) {
		got, err := SnapshotPath(base, "ipfs://QmExampleCid123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join(base, "snapshots", "QmExampleCid123")
		if got != want {
			t.Errorf("SnapshotPath = %q, want %q", got, want)
		}
	})

	t.Run("gateway URL", func(t *testing.T) {
		got, err := SnapshotPath(base, "https://ipfs.io/ipfs/QmExampleCid456/extra")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join(base, "snapshots", "QmExampleCid456")
		if got != want {
			t.Errorf("SnapshotPath = %q, want %q", got, want)
		}
	})

	t.Run("missing CID", func(t *testing.T) {
		_, err := SnapshotPath(base, "https://example.com/no-cid-here")
		if err == nil {
			t.Errorf("expected error for missing CID")
		}
	})

	t.Run("traversal CID rejected", func(t *testing.T) {
		_, err := SnapshotPath(base, "ipfs://..")
		if err == nil {
			t.Errorf("expected error for traversal CID")
		}
	})

	t.Run("dot-prefixed CID rejected", func(t *testing.T) {
		_, err := SnapshotPath(base, "ipfs://.hidden")
		if err == nil {
			t.Errorf("expected error for dot-prefixed CID")
		}
	})
}
