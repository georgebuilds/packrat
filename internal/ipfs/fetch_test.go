package ipfs

import (
	"strings"
	"testing"
)

// TestExtractCID covers the URL → CID parser. The CIDv0 (Qm…) case-preservation
// requirement is the main reason the function exists in the form it does, so
// the case-fidelity checks are the load-bearing ones here.
func TestExtractCID(t *testing.T) {
	// CIDv0: base58, mixed case is significant.
	const cidv0 = "QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG"
	// CIDv1: base32, lowercase by convention.
	const cidv1 = "bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi"

	t.Run("valid inputs return CID unchanged", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want string
		}{
			{"ipfs scheme CIDv0", "ipfs://" + cidv0, cidv0},
			{"ipfs scheme CIDv1", "ipfs://" + cidv1, cidv1},
			{"ipfs scheme with trailing path", "ipfs://" + cidv0 + "/sub/file.txt", cidv0},
			{"public gateway CIDv0", "https://ipfs.io/ipfs/" + cidv0, cidv0},
			{"public gateway CIDv1", "https://ipfs.io/ipfs/" + cidv1, cidv1},
			{"gateway with trailing path", "https://gateway.ipfs.io/ipfs/" + cidv0 + "/file", cidv0},
			{"localhost gateway", "http://127.0.0.1:8080/ipfs/" + cidv0, cidv0},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := extractCID(tc.in)
				if err != nil {
					t.Fatalf("extractCID(%q) error = %v", tc.in, err)
				}
				if got != tc.want {
					t.Errorf("extractCID(%q) = %q, want %q (case must be preserved)", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("invalid inputs return error", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
		}{
			{"empty string", ""},
			{"ipfs scheme with empty CID", "ipfs://"},
			{"ipfs scheme with traversal CID", "ipfs://.."},
			{"ipfs scheme with dot CID", "ipfs://."},
			{"ipfs scheme with hidden CID", "ipfs://.hidden"},
			{"ipfs scheme with slash CID", "ipfs:///foo/bar"},
			{"gateway URL with empty CID", "https://ipfs.io/ipfs/"},
			{"gateway URL with traversal CID", "https://ipfs.io/ipfs/../etc/passwd"},
			{"http URL without /ipfs/ segment", "https://example.com/no-cid-here"},
			{"unrelated URL", "https://github.com/foo/bar"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := extractCID(tc.in)
				if err == nil {
					t.Errorf("extractCID(%q) = %q, want error", tc.in, got)
				}
			})
		}
	})

	t.Run("SafeSegment defense-in-depth", func(t *testing.T) {
		// These inputs would slip past the simple scheme/path stripping if
		// the SafeSegment check were missing — confirm they don't.
		bad := []string{
			"ipfs://..",
			"ipfs://.foo",
			"https://ipfs.io/ipfs/..",
			"https://ipfs.io/ipfs/.hidden",
		}
		for _, in := range bad {
			t.Run(in, func(t *testing.T) {
				_, err := extractCID(in)
				if err == nil {
					t.Errorf("extractCID(%q) accepted unsafe segment", in)
				}
				// The error message should at least mention the offending
				// CID so operators have something to grep for in logs.
				if err != nil && !strings.Contains(err.Error(), "invalid CID") &&
					!strings.Contains(err.Error(), "empty CID") {
					t.Errorf("extractCID(%q) error = %v, want mention of CID problem", in, err)
				}
			})
		}
	})

	t.Run("CIDv0 case round-trip is byte-identical", func(t *testing.T) {
		// Spot-check a handful of mixed-case CIDs to guard against
		// accidental ToLower regressions.
		for _, c := range []string{
			"QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG",
			"QmTzQ1Nj5ApFmgjqEKsTJzbF7p4xqkE9wRy9V8aPmGjFqL",
			"QmAaBbCcDdEeFfGgHhIiJjKkLlMmNnOoPpQqRrSsTtUuVv",
		} {
			t.Run(c, func(t *testing.T) {
				got, err := extractCID("ipfs://" + c)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != c {
					t.Errorf("extractCID corrupted case: got %q, want %q", got, c)
				}
			})
		}
	})
}

func TestDownloadMalformedPercentEscapeCIDDoesNotPanic(t *testing.T) {
	_, _, err := Download("https://ipfs.io/ipfs/QmFoo%25ZZ", t.TempDir())
	if err == nil {
		t.Fatal("expected error for malformed percent-escape CID")
	}
	if !strings.Contains(err.Error(), "building local-daemon request") {
		t.Fatalf("expected local request construction error in %v", err)
	}
}
