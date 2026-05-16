package wiki

import (
	"net/url"
	"reflect"
	"testing"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

func TestExtractWikiLinks(t *testing.T) {
	tests := []struct {
		name string
		html string
		base string
		want []string
	}{
		{
			name: "happy path filters namespaces and externals",
			html: `<html><body>
				<a href="/wiki/Go_(programming_language)">Go</a>
				<a href="/wiki/Concurrency">Concurrency</a>
				<a href="/wiki/Talk:Go_(programming_language)">Talk</a>
				<a href="/wiki/Category:Programming_languages">Cat</a>
				<a href="/wiki/File:Logo.png">File</a>
				<a href="/wiki/Help:Editing">Help</a>
				<a href="/wiki/Wikipedia:About">About</a>
				<a href="/wiki/Special:Search">Search</a>
				<a href="/wiki/User:Foo">User</a>
				<a href="https://other.example.com/wiki/Foo">External</a>
				<a href="#section">Anchor</a>
				<a href="/wiki/Concurrency">Dup</a>
			</body></html>`,
			base: "https://en.wikipedia.org/wiki/Parent_Page",
			want: []string{
				"https://en.wikipedia.org/wiki/Go_(programming_language)",
				"https://en.wikipedia.org/wiki/Concurrency",
			},
		},
		{
			name: "self-link with fragment is filtered",
			html: `<html><body>
				<a href="/wiki/Parent_Page">Self</a>
				<a href="/wiki/Parent_Page#section">Self anchor</a>
				<a href="/wiki/Other">Other</a>
			</body></html>`,
			base: "https://en.wikipedia.org/wiki/Parent_Page",
			want: []string{
				"https://en.wikipedia.org/wiki/Other",
			},
		},
		{
			name: "absolute href on the same host is kept",
			html: `<html><body>
				<a href="https://en.wikipedia.org/wiki/Absolute_Link">Abs</a>
				<a href="/wiki/Relative_Link">Rel</a>
			</body></html>`,
			base: "https://en.wikipedia.org/wiki/Parent",
			want: []string{
				"https://en.wikipedia.org/wiki/Absolute_Link",
				"https://en.wikipedia.org/wiki/Relative_Link",
			},
		},
		{
			name: "fragment is stripped from emitted URLs",
			html: `<html><body>
				<a href="/wiki/Topic#History">Topic</a>
				<a href="/wiki/Topic#Modern">Topic again</a>
			</body></html>`,
			base: "https://en.wikipedia.org/wiki/Parent",
			want: []string{
				"https://en.wikipedia.org/wiki/Topic",
			},
		},
		{
			name: "no anchors yields empty",
			html: `<html><body><p>nothing here</p></body></html>`,
			base: "https://en.wikipedia.org/wiki/Parent",
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractWikiLinks([]byte(tc.html), mustURL(t, tc.base))
			if err != nil {
				t.Fatalf("ExtractWikiLinks: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExtractWikiLinksNilBase(t *testing.T) {
	got, err := ExtractWikiLinks([]byte(`<a href="/wiki/Foo">F</a>`), nil)
	if err != nil {
		t.Fatalf("ExtractWikiLinks(nil base): %v", err)
	}
	if got != nil {
		t.Errorf("nil base: got %v, want nil", got)
	}
}
