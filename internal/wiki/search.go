package wiki

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// SearchResult holds one Wikipedia search hit.
type SearchResult struct {
	Title   string
	PageID  int
	Snippet string
}

// Search queries the Wikipedia API and returns up to limit results.
func Search(query string, limit int) ([]SearchResult, error) {
	params := url.Values{
		"action":   {"query"},
		"list":     {"search"},
		"srsearch": {query},
		"srlimit":  {fmt.Sprintf("%d", limit)},
		"format":   {"json"},
	}

	resp, err := http.Get("https://en.wikipedia.org/w/api.php?" + params.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var data struct {
		Query struct {
			Search []struct {
				Title   string `json:"title"`
				PageID  int    `json:"pageid"`
				Snippet string `json:"snippet"`
			} `json:"search"`
		} `json:"query"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	var results []SearchResult
	for _, item := range data.Query.Search {
		results = append(results, SearchResult{
			Title:   item.Title,
			PageID:  item.PageID,
			Snippet: stripHTML(item.Snippet),
		})
	}

	return results, nil
}

// FetchArticle returns the plain-text extract for the given article title.
func FetchArticle(title string) (string, error) {
	params := url.Values{
		"action":      {"query"},
		"prop":        {"extracts"},
		"titles":      {title},
		"explaintext": {"1"},
		"format":      {"json"},
	}

	resp, err := http.Get("https://en.wikipedia.org/w/api.php?" + params.Encode())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var data struct {
		Query struct {
			Pages map[string]struct {
				Extract string `json:"extract"`
			} `json:"pages"`
		} `json:"query"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}

	for _, page := range data.Query.Pages {
		return page.Extract, nil
	}

	return "", fmt.Errorf("article not found")
}

// ArticleURL returns the canonical Wikipedia URL for the given title.
func ArticleURL(title string) string {
	return "https://en.wikipedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(title, " ", "_"))
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTML(s string) string {
	return htmlTagRe.ReplaceAllString(s, "")
}
