package storage

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// MirrorPath converts a Git URL to a local bare repo path.
// Example: https://github.com/laravel/framework
//
//	-> {storageBase}/mirrors/github.com/laravel/framework.git
func MirrorPath(storageBase, repoURL string) (string, error) {
	u, err := url.Parse(repoURL)
	if err != nil {
		return "", err
	}

	host := u.Host
	path := filepath.Join(storageBase, "mirrors", host, u.Path+".git")
	return path, nil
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

	return filepath.Join(storageBase, "snapshots", cid), nil
}
