package crawler

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

func ParseHTML(r interface{ Read([]byte) (int, error) }) (*html.Node, error) {
	return html.Parse(r)
}

func ExtractLinks(doc *html.Node, baseURL *url.URL) []string {
	links := make([]string, 0)
	seen := make(map[string]bool)

	var walk func(*html.Node)

	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "a" {
			for _, attr := range node.Attr {
				if attr.Key != "href" {
					continue
				}

				href := strings.TrimSpace(attr.Val)
				if href == "" {
					continue
				}

				parsed, err := url.Parse(href)
				if err != nil {
					continue
				}

				resolved := baseURL.ResolveReference(parsed)
				resolved.Fragment = ""

				if resolved.Scheme != "http" && resolved.Scheme != "https" {
					continue
				}

				finalURL := resolved.String()

				if !seen[finalURL] {
					seen[finalURL] = true
					links = append(links, finalURL)
				}
			}
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}

	walk(doc)
	return links
}
