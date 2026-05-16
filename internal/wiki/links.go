package wiki

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// ExtractWikiLinks parses Wikipedia article HTML and returns absolute URLs
// for in-scope article links. Uses base to resolve relative hrefs.
//
// Filters out:
//   - non-article namespaces (any href containing "/wiki/X:Y" — Talk:,
//     Category:, File:, Help:, Wikipedia:, Special:, User:, Portal:,
//     Template:, etc.)
//   - external links (different host than base)
//   - anchor-only links (#section)
//   - the parent page itself
//
// Returns deduplicated, in-order URLs (first-seen wins).
func ExtractWikiLinks(htmlBody []byte, base *url.URL) ([]string, error) {
	if base == nil {
		return nil, nil
	}

	// Normalize the parent's reference form (path + fragment-stripped) so we
	// can recognise self-links irrespective of the textual href.
	parentRef := canonicalArticleKey(base)

	seen := make(map[string]struct{})
	var out []string

	z := html.NewTokenizer(bytes.NewReader(htmlBody))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if len(name) != 1 || name[0] != 'a' || !hasAttr {
			continue
		}
		href := ""
		for {
			key, val, more := z.TagAttr()
			if string(key) == "href" {
				href = string(val)
			}
			if !more {
				break
			}
		}
		if href == "" {
			continue
		}
		// Anchor-only links contribute nothing new.
		if strings.HasPrefix(href, "#") {
			continue
		}
		ref, err := url.Parse(href)
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref)

		// External hosts are out of scope.
		if abs.Host != base.Host {
			continue
		}
		// Only /wiki/ paths are Wikipedia article-space candidates.
		if !strings.HasPrefix(abs.Path, "/wiki/") {
			continue
		}
		title := strings.TrimPrefix(abs.Path, "/wiki/")
		if title == "" {
			continue
		}
		// Drop non-article namespaces. Any colon (in the URL path, before
		// percent-decoding) indicates "Namespace:Title".
		if strings.Contains(title, ":") {
			continue
		}
		// Self-link: strip the fragment for comparison.
		key := canonicalArticleKey(abs)
		if key == parentRef {
			continue
		}
		// Normalise: strip the fragment from the emitted URL.
		emit := *abs
		emit.Fragment = ""
		emitStr := emit.String()
		if _, dup := seen[emitStr]; dup {
			continue
		}
		seen[emitStr] = struct{}{}
		out = append(out, emitStr)
	}
	return out, nil
}

// canonicalArticleKey returns a comparable representation of a Wikipedia
// article URL ignoring the fragment. Two URLs that differ only in #section
// produce the same key.
func canonicalArticleKey(u *url.URL) string {
	c := *u
	c.Fragment = ""
	return c.String()
}
