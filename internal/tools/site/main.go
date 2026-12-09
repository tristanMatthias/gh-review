// Command site builds the documentation website from docs/: every markdown
// page becomes an HTML page, with a sidebar that follows the docs tree
// (which follows the code: see internal/tools/docs).
//
//	go run ./internal/tools/site -docs docs -out _site
//
// It is a plain static site, published to GitHub Pages by
// .github/workflows/pages.yml.
package main

import (
	"bytes"
	_ "embed"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	emoji "github.com/yuin/goldmark-emoji"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

//go:embed page.html
var pageHTML string

//go:embed style.css
var styleCSS []byte

const demo = `<img class="demo" src="demo.gif" alt="gh-review in use: the inbox, a pull request's threads, a reply, the diff and the activity feed">`

const repo = "https://github.com/tristanMatthias/gh-review"

type page struct {
	File  string // relative to the docs root, slash-separated: "features/inbox.md"
	Title string // from front matter, else the first heading
	Nav   string // label in the sidebar
	Order int
	HTML  template.HTML
}

// URL is the page's path in the site.
func (p *page) URL() string {
	if p.File == "index.md" {
		return "index.html"
	}
	return strings.TrimSuffix(p.File, ".md") + ".html"
}

// Section is where the page sits in the sidebar: "" for the guides, else its
// feature group ("" for top-level features too).
func (p *page) dir() string { return path.Dir(p.File) }

type navItem struct {
	Label, Href string
	Current     bool
	Children    []navItem
}

func main() {
	docs := flag.String("docs", "docs", "the docs directory")
	out := flag.String("out", "_site", "where to write the site")
	flag.Parse()

	pages, err := load(*docs)
	if err != nil {
		fail(err)
	}
	if exists(filepath.Join(*docs, "demo.gif")) { // recorded by CI, not committed
		home := pages[slices.IndexFunc(pages, func(p *page) bool { return p.File == "index.md" })]
		home.HTML = template.HTML(strings.Replace(string(home.HTML), "</h1>", "</h1>\n"+demo, 1))
	}
	tmpl := template.Must(template.New("page").Parse(pageHTML))
	for _, p := range pages {
		var b bytes.Buffer
		err := tmpl.Execute(&b, map[string]any{
			"Page": p, "Nav": nav(pages, p), "Root": root(p.URL()), "Repo": repo,
			"Edit": repo + "/edit/main/" + source(*docs, p),
		})
		if err != nil {
			fail(err)
		}
		if err := write(filepath.Join(*out, filepath.FromSlash(p.URL())), b.Bytes()); err != nil {
			fail(err)
		}
	}
	if err := write(filepath.Join(*out, "style.css"), styleCSS); err != nil {
		fail(err)
	}
	if err := copyAssets(*docs, *out); err != nil {
		fail(err)
	}
	fmt.Printf("%d pages in %s\n", len(pages), *out)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func fail(err error) {
	fmt.Fprintln(os.Stderr, "site:", err)
	os.Exit(1)
}

func write(dst string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM, emoji.Emoji),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(html.WithUnsafe()), // the docs' own <kbd> and captions
)

// mdLink is a link to another page of the docs, rewritten to its HTML page.
var mdLink = regexp.MustCompile(`href="([^":#]+)\.md(#[^"]*)?"`)

func load(docs string) ([]*page, error) {
	var pages []*page
	err := filepath.WalkDir(docs, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".md" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(docs, p)
		meta, body := frontMatter(string(b))
		var h bytes.Buffer
		if err := md.Convert([]byte(body), &h); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		pg := &page{File: filepath.ToSlash(rel), Title: meta["title"], Nav: meta["nav"]}
		if pg.Title == "" {
			pg.Title = strings.TrimPrefix(strings.SplitN(body, "\n", 2)[0], "# ")
		}
		if pg.Nav == "" {
			pg.Nav = pg.Title
		}
		pg.Order, _ = strconv.Atoi(meta["order"])
		if _, ok := meta["order"]; !ok {
			pg.Order = 99
		}
		pg.HTML = template.HTML(mdLink.ReplaceAllString(h.String(), `href="$1.html$2"`))
		pages = append(pages, pg)
		return nil
	})
	slices.SortFunc(pages, func(a, b *page) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(a.File, b.File)
	})
	return pages, err
}

// frontMatter splits "---\nkey: value\n---\nbody".
func frontMatter(s string) (map[string]string, string) {
	meta := map[string]string{}
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return meta, s
	}
	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return meta, s
	}
	for line := range strings.Lines(head) {
		if k, v, ok := strings.Cut(line, ":"); ok {
			meta[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return meta, body
}

// nav is the sidebar seen from cur: the guides, then the features, nested
// as the docs tree (and the code) is.
func nav(pages []*page, cur *page) []navItem {
	from := cur.URL()
	item := func(p *page) navItem {
		return navItem{Label: p.Nav, Href: link(from, p.URL()), Current: p == cur}
	}
	var guides, features []navItem
	for _, p := range pages {
		switch {
		case p.dir() == ".":
			guides = append(guides, item(p))
		case p.dir() == "features":
			it := item(p)
			sub := "features/" + strings.TrimSuffix(path.Base(p.File), ".md")
			for _, c := range pages {
				if c.dir() == sub {
					it.Children = append(it.Children, item(c))
				}
			}
			features = append(features, it)
		}
	}
	return []navItem{{Label: "Guide", Children: guides}, {Label: "Features", Children: features}}
}

func link(from, to string) string {
	r, _ := filepath.Rel(path.Dir(from), to)
	return filepath.ToSlash(r)
}

func root(url string) string {
	if n := strings.Count(url, "/"); n > 0 {
		return strings.Repeat("../", n)
	}
	return "./"
}

// source is the file to edit for a page: a feature page is generated from
// its package's doc.md.
func source(docs string, p *page) string {
	if pkg, ok := strings.CutPrefix(p.File, "features/"); ok {
		return "internal/" + strings.TrimSuffix(pkg, ".md") + "/doc.md"
	}
	return path.Join(filepath.ToSlash(docs), p.File)
}

// copyAssets copies everything that isn't markdown (screenshots, the demo).
func copyAssets(docs, out string) error {
	return filepath.WalkDir(docs, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(p) {
		case ".md", ".ansi", ".tape":
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(docs, p)
		return write(filepath.Join(out, rel), b)
	})
}
