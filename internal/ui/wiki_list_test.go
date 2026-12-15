package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/config"
)

func TestWikiListReceivesTerminalDimensions(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "packrat.toml")
	mf := &config.Manifest{
		Settings: config.Settings{StorageBase: t.TempDir()},
		WikiPages: []config.WikiPage{
			{URL: "https://en.wikipedia.org/wiki/Go", Name: "Go", Enabled: true},
		},
	}
	if err := config.WriteManifest(manifestPath, mf); err != nil {
		t.Fatal(err)
	}

	const termW, termH = 120, 40
	wantW := wikiViewportW(termW)
	wantH := wikiViewportH(termH)

	t.Run("via menu activation", func(t *testing.T) {
		m := model{
			state:        stateMenu,
			manifestPath: manifestPath,
			manifest:     mf,
			width:        termW,
			height:       termH,
		}
		next, _ := m.activateMenu(menuItemWiki)
		got := next.(model)

		if got.wikiList.width != termW || got.wikiList.height != termH {
			t.Fatalf("wikiList dimensions = %dx%d, want %dx%d", got.wikiList.width, got.wikiList.height, termW, termH)
		}
		if got.wikiList.searchInput.Width != wantW {
			t.Fatalf("searchInput.Width = %d, want %d", got.wikiList.searchInput.Width, wantW)
		}

		updated, _ := got.wikiList.Update(articleFetchedMsg{
			title: "Go",
			text:  strings.Repeat("word ", 60),
		})
		if updated.articleViewport.Width != wantW || updated.articleViewport.Height != wantH {
			t.Fatalf("articleViewport = %dx%d, want %dx%d", updated.articleViewport.Width, updated.articleViewport.Height, wantW, wantH)
		}
	})

	t.Run("via global search result", func(t *testing.T) {
		m := model{
			state:        stateSearch,
			manifestPath: manifestPath,
			manifest:     mf,
			width:        termW,
			height:       termH,
		}
		next, _ := m.routeSearchResult(SearchResult{Kind: searchKindWiki, Index: 0})
		got := next.(model)

		if got.wikiList.width != termW || got.wikiList.height != termH {
			t.Fatalf("wikiList dimensions = %dx%d, want %dx%d", got.wikiList.width, got.wikiList.height, termW, termH)
		}

		updated, _ := got.wikiList.Update(articleFetchedMsg{
			title: "Go",
			text:  strings.Repeat("word ", 60),
		})
		if updated.articleViewport.Width != wantW || updated.articleViewport.Height != wantH {
			t.Fatalf("articleViewport = %dx%d, want %dx%d", updated.articleViewport.Width, updated.articleViewport.Height, wantW, wantH)
		}
	})
}

func TestWikiListBackReloadsManifest(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "packrat.toml")
	initial := &config.Manifest{
		Settings: config.Settings{StorageBase: t.TempDir()},
	}
	if err := config.WriteManifest(manifestPath, initial); err != nil {
		t.Fatal(err)
	}

	m := model{
		state:        stateMenu,
		manifestPath: manifestPath,
		manifest:     initial,
		width:        120,
		height:       40,
	}
	next, _ := m.activateMenu(menuItemWiki)
	m = next.(model)

	if err := config.AddWikiPage(manifestPath, config.WikiPage{
		URL:     "https://en.wikipedia.org/wiki/Go",
		Name:    "Go",
		Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	next, _ = m.updateWikiList(tea.KeyMsg{Type: tea.KeyEsc})
	got := next.(model)

	if got.state != stateMenu {
		t.Fatalf("state = %v, want stateMenu", got.state)
	}
	if got.countArticles() != 1 {
		t.Fatalf("countArticles() = %d, want 1", got.countArticles())
	}
	search := NewSearchModel(got.manifest)
	if len(search.results) != 1 || search.results[0].Name != "Go" {
		t.Fatalf("search results after returning from wikiList = %+v, want Go", search.results)
	}
}
