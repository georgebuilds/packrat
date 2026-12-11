package ipfs

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type downloadTransport func(*http.Request) (*http.Response, error)

func (f downloadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type delayedDownload struct {
	started chan struct{}
	resume  chan struct{}
	io.Reader
}

func (r *delayedDownload) Read(p []byte) (int, error) {
	if r.started != nil {
		close(r.started)
		r.started = nil
		<-r.resume
	}
	return r.Reader.Read(p)
}

func TestConcurrentDownloadPublishesOneCompleteSnapshot(t *testing.T) {
	original := httpClient
	t.Cleanup(func() { httpClient = original })
	started, resume := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	httpClient = &http.Client{Transport: downloadTransport(func(*http.Request) (*http.Response, error) {
		var body io.Reader = strings.NewReader("complete snapshot")
		if calls.Add(1) == 1 {
			body = &delayedDownload{started: started, resume: resume, Reader: strings.NewReader("different response")}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
	})}
	base := t.TempDir()
	const url = "ipfs://QmYwAPJzv5CZsnAzt8auVZRnLq9EDHQazDTHpD6uP2XP4i"
	done := make(chan error, 1)
	go func() { _, _, err := Download(url, base); done <- err }()
	<-started
	dir, size, err := Download(url, base)
	close(resume)
	firstErr := <-done
	if err != nil || firstErr != nil {
		t.Fatalf("download errors: %v, %v", err, firstErr)
	}
	body, err := os.ReadFile(filepath.Join(dir, "content"))
	if err != nil || string(body) != "complete snapshot" || size != int64(len(body)) || readMetaSize(filepath.Join(dir, "metadata.json")) != size {
		t.Fatalf("content=%q size=%d err=%v", body, size, err)
	}
}
