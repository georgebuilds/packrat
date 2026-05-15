package storage

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// Slugify produces a stable slug suitable for use as a single filesystem
// path segment. The result is lowercase, contains only [a-z0-9-], has no
// leading/trailing or repeated dashes, is at most 80 bytes, and is never
// empty (an all-symbol or empty input yields "_").
func Slugify(s string) string {
	s = strings.ToLower(s)

	var b strings.Builder
	b.Grow(len(s))
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else {
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}

	out := strings.Trim(b.String(), "-")
	if len(out) > 80 {
		out = out[:80]
		out = strings.TrimRight(out, "-")
	}
	if out == "" {
		return "_"
	}
	return out
}

// SafeSegment validates that s is safe to use as a single filesystem path
// segment. It returns the input unchanged on success. This is intended as
// defense-in-depth at filesystem-write boundaries.
func SafeSegment(s string) (string, error) {
	if s == "" {
		return "", errors.New("path segment is empty")
	}
	if s == "." || s == ".." {
		return "", fmt.Errorf("path segment %q is a relative reference", s)
	}
	if strings.HasPrefix(s, ".") {
		return "", fmt.Errorf("path segment %q starts with '.'", s)
	}
	if strings.ContainsAny(s, `/\`) {
		return "", fmt.Errorf("path segment %q contains a separator", s)
	}
	if strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("path segment contains a NUL byte")
	}
	return s, nil
}

// MirrorPath converts a Git URL to a local bare repo path.
// Example: https://github.com/laravel/framework
//
//	-> {storageBase}/mirrors/github.com/laravel/framework.git
func MirrorPath(storageBase, repoURL string) (string, error) {
	u, err := url.Parse(repoURL)
	if err != nil {
		return "", err
	}

	host, err := SafeSegment(u.Host)
	if err != nil {
		return "", fmt.Errorf("invalid host in %q: %w", repoURL, err)
	}

	parts := []string{storageBase, "mirrors", host}
	rawSegs := strings.Split(u.Path, "/")
	if len(rawSegs) == 0 {
		return "", fmt.Errorf("repo URL %q has no path", repoURL)
	}
	var segs []string
	for _, seg := range rawSegs {
		if seg == "" {
			continue
		}
		if _, err := SafeSegment(seg); err != nil {
			return "", fmt.Errorf("invalid path segment in %q: %w", repoURL, err)
		}
		segs = append(segs, seg)
	}
	if len(segs) == 0 {
		return "", fmt.Errorf("repo URL %q has empty path", repoURL)
	}
	segs[len(segs)-1] = segs[len(segs)-1] + ".git"
	parts = append(parts, segs...)

	return filepath.Join(parts...), nil
}

// SnapshotPath converts an IPFS CID to a local snapshot directory.
// Accepts ipfs://CID or https://ipfs.io/ipfs/CID gateway URLs.
//
//	-> {storageBase}/snapshots/CID/
func SnapshotPath(storageBase, ipfsURL string) (string, error) {
	u, err := url.Parse(ipfsURL)
	if err != nil {
		return "", err
	}

	var cid string
	if u.Scheme == "ipfs" {
		cid = u.Host
	} else if strings.Contains(u.Path, "/ipfs/") {
		parts := strings.Split(u.Path, "/ipfs/")
		if len(parts) > 1 {
			cid = strings.Split(parts[1], "/")[0]
		}
	}

	if cid == "" {
		return "", fmt.Errorf("could not extract CID from: %s", ipfsURL)
	}

	if _, err := SafeSegment(cid); err != nil {
		return "", fmt.Errorf("invalid CID in %q: %w", ipfsURL, err)
	}

	return filepath.Join(storageBase, "snapshots", cid), nil
}
