package wiki

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestChangedSnapshotUsesOneResponse(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := requests.Add(1)
		fmt.Fprintf(w, "<html>response %d</html>", min(request, 2))
	}))
	defer server.Close()
	dir, db, err := openPageStore("example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, want := range []int32{1, 2} {
		_, action, err := fetchIfChanged(server.URL, dir, db)
		if err != nil || action != "archived" {
			t.Fatalf("action=%q err=%v", action, err)
		}
		if got := requests.Load(); got != want {
			t.Fatalf("request count=%d, want %d", got, want)
		}
		if got := string(readLatestSnapshot(dir, db, server.URL)); got != fmt.Sprintf("<html>response %d</html>", want) {
			t.Fatalf("latest archive body=%q", got)
		}
	}
	meta, action, err := fetchIfChanged(server.URL, dir, db)
	if err != nil || action != "unchanged" || meta != nil || requests.Load() != 3 {
		t.Fatalf("unchanged response: metadata=%+v action=%q requests=%d err=%v", meta, action, requests.Load(), err)
	}

}
