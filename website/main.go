// Command website builds the project's site into public/: the showcase in
// page.html, with README.md and docs/*.md as its documentation, and the
// benchmarks in benchmarks.html. Run it here, after changing any of them:
//
//	go run .
//
// What it shows of the app is read from the app: the icons of a flow's blocks
// (internal/ui/icon) and the example flows (docs/flows).
package main

import (
	"bytes"
	"fmt"
	"html"
	"html/template"
	"image/png"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	renderhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

const repo = "https://github.com/chomosuke9/wazzapclients"

// doc is a Markdown file shown as a page of the documentation.
type doc struct {
	ID    string // of its element; its headings' are ID-<GitHub's anchor>
	Title string
	src   string   // from the repository's root
	only  []string // the "## " sections to show, in this order; nil is all
	drop  []string // sections left out: what's only for the app's developers

	HTML     template.HTML
	Sections []section
}

type section struct{ ID, Title string }

var docs = []*doc{
	{ID: "docs-start", Title: "Getting started", src: "README.md", only: []string{"Installation", "Building from source",
		"Smartwatch access and headless mode", "Troubleshooting", "Known limitations", "Architecture", "Contributing", "License", "Disclaimer"}},
	{ID: "docs-extras", Title: "Optional features", src: "docs/extra-features.md"},
	{ID: "docs-commands", Title: "Your own commands", src: "docs/commands.md"},
	{ID: "docs-bots", Title: "Bot builder", src: "docs/bots.md"},
	{ID: "docs-drawing", Title: "Drawing a flow", src: "docs/drawing-flows.md"},
	{ID: "docs-flows", Title: "Flows as files", src: "docs/flows.md"},
	{ID: "docs-check", Title: "Check a flow", src: "website/check.html"},
	{ID: "docs-interactive", Title: "Interactive messages", src: "docs/interactive-builder.md", drop: []string{"Layers", "Screenshots"}},
	{ID: "docs-remote", Title: "Remote access", src: "docs/remote.md"},
}

func main() {
	log.SetFlags(0)
	ids := map[string]bool{}
	for _, d := range docs {
		if err := d.render(ids); err != nil {
			log.Fatalf("%s: %v", d.src, err)
		}
	}
	icons, err := flowIcons()
	if err != nil {
		log.Fatal(err)
	}
	bench, err := readMeasured()
	if err != nil {
		log.Fatal(err)
	}
	release, err := readReleases("releases")
	if err != nil {
		log.Fatal(err)
	}
	files, err := template.ParseFiles("page.html", "benchmarks.html")
	if err != nil {
		log.Fatal(err)
	}
	pages := []struct{ from, to string }{{"page.html", "index.html"}, {"benchmarks.html", "benchmarks.html"}}
	made := map[string][]byte{}
	for _, p := range pages {
		var out bytes.Buffer
		if err := files.ExecuteTemplate(&out, p.from, map[string]any{"Docs": docs, "FlowIcons": icons, "Bench": bench, "Release": release}); err != nil {
			log.Fatal(err)
		}
		made[p.to] = out.Bytes()
	}
	if err := checkLinks(made); err != nil {
		log.Fatal(err)
	}
	if err := os.RemoveAll("public"); err != nil {
		log.Fatal(err)
	}
	if err := os.CopyFS("public/img", os.DirFS("img")); err != nil {
		log.Fatal(err)
	}
	for _, name := range []string{"style.css", "calc.js", "slash.js", "interactive.js", "chat.js", "builder.js", "flow.js", "flowview.js", "site.js", "motion.js"} {
		b, err := os.ReadFile(name)
		if err == nil {
			err = os.WriteFile(filepath.Join("public", name), b, 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
	}
	for name, b := range made {
		if err := os.WriteFile(filepath.Join("public", name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("wrote public/")
}

var (
	idAttr   = regexp.MustCompile(` id="([^"]+)"`)
	pageLink = regexp.MustCompile(` href="([\w-]+\.html)?(?:#([^"]+))?"`)
)

// checkLinks finds links between the pages, or inside one, that lead
// nowhere: a mistake here or in the docs.
func checkLinks(pages map[string][]byte) error {
	ids := map[string]bool{} // page#id
	for name, b := range pages {
		for _, m := range idAttr.FindAllSubmatch(b, -1) {
			ids[name+"#"+string(m[1])] = true
		}
	}
	for name, b := range pages {
		for _, m := range pageLink.FindAllSubmatch(b, -1) {
			to, id := string(m[1]), string(m[2])
			if to == "" {
				to = name
			}
			if pages[to] == nil || id != "" && !ids[to+"#"+id] {
				return fmt.Errorf("%s: nothing at the link %s#%s", name, to, id)
			}
		}
	}
	return nil
}

var (
	heading = regexp.MustCompile(`(?m)^## (.+)$`)
	fence   = regexp.MustCompile("(?ms)^```.*?^```")
	table   = regexp.MustCompile(`(?s)<table>\n<thead>.*?</thead>`)
	tables  = regexp.MustCompile(`(?s)<table[ >].*?</table>`)
	warning = regexp.MustCompile(`<blockquote>\n<p>\[!WARNING\]\s*`)
)

// sections splits a file into what's before its first "## " heading and the
// sections after it, by title.
func sections(src string) (intro string, titles []string, bodies map[string]string) {
	bodies = map[string]string{}
	// A "## " inside a code block is no heading: blank those, keeping offsets.
	plain := fence.ReplaceAllStringFunc(src, func(s string) string { return strings.Repeat(" ", len(s)) })
	at := heading.FindAllStringSubmatchIndex(plain, -1)
	if len(at) == 0 {
		return src, nil, bodies
	}
	for i, m := range at {
		end := len(src)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		title := strings.TrimSpace(src[m[2]:m[3]])
		titles = append(titles, title)
		bodies[title] = src[m[0]:end]
	}
	return src[:at[0][0]], titles, bodies
}

func (d *doc) render(ids map[string]bool) error {
	b, err := os.ReadFile(filepath.Join("..", d.src))
	if err != nil {
		return err
	}
	if strings.HasSuffix(d.src, ".html") {
		d.HTML = template.HTML(b)
		return nil
	}
	intro, titles, bodies := sections(string(b))
	if d.only != nil {
		intro, titles = "# "+d.Title+"\n\n", d.only
	}
	src := intro
	for _, t := range titles {
		body, ok := bodies[t]
		if !ok {
			return fmt.Errorf("no section %q", t)
		}
		if !slices.Contains(d.drop, t) {
			src += body
		}
	}
	src = strings.ReplaceAll(src, "this README", "this site")

	md := goldmark.New(goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(renderhtml.WithUnsafe()))
	in := []byte(src)
	tree := md.Parser().Parse(text.NewReader(in), parser.WithContext(parser.NewContext(parser.WithIDs(&anchors{doc: d.ID, used: ids}))))
	err = ast.Walk(tree, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			if n.Level == 2 {
				id, _ := n.AttributeString("id")
				d.Sections = append(d.Sections, section{string(id.([]byte)), plainText(n, in)})
			}
		case *ast.Link:
			n.Destination = []byte(d.link(string(n.Destination)))
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := md.Renderer().Render(&out, in, tree); err != nil {
		return err
	}
	s := out.String()
	s = strings.ReplaceAll(s, `<h1 id="`+d.ID+`-`, `<h1 data-was="`)
	s = strings.ReplaceAll(s, `src="screenshots/`, `src="img/docs/`)
	s = regexp.MustCompile(`src="img/docs/(\w+)\.png"`).ReplaceAllStringFunc(s, func(t string) string {
		name := t[len(`src="img/docs/`) : len(t)-len(`.png"`)]
		w, h := size("../docs/screenshots/" + name + ".png")
		return fmt.Sprintf(`src="img/docs/%s.webp" loading="lazy" width="%d" height="%d"`, name, w, h)
	})
	s = warning.ReplaceAllString(s, `<blockquote class="warn"><p>`)
	// Tables of two columns fold on a phone, wider ones scroll.
	s = table.ReplaceAllStringFunc(s, func(t string) string {
		class := "wide"
		if strings.Count(t, "<th") <= 3 { // <thead> and two
			class = "two"
		}
		return `<table class="` + class + `">` + strings.TrimPrefix(t, "<table>")
	})
	s = tables.ReplaceAllString(s, `<div class="scroll">$0</div>`)
	if s, err = withFlows(s); err != nil {
		return err
	}
	// An article whose tags don't balance takes the ones after it along.
	for _, tag := range []string{"div", "table"} {
		if strings.Count(s, "<"+tag) != strings.Count(s, "</"+tag+">") {
			return fmt.Errorf("its <%s>s don't balance", tag)
		}
	}
	if d.ID == "docs-flows" {
		// The page as it's written, to give to an AI.
		if strings.Contains(src, "</script") || strings.Contains(src, "<!--") {
			return fmt.Errorf("it can't go in a <script>")
		}
		s = strings.Replace(s, "</h1>\n", `</h1>`+"\n"+`<p class="give" hidden><button class="btn line" type="button">Copy this page for an AI</button></p>`+"\n", 1) +
			`<script type="text/plain" id="flows-md">` + src + `</script>`
	}
	d.HTML = template.HTML(s)
	return nil
}

// size is a PNG's, so that its place on the page is kept while it loads.
func size(file string) (w, h int) {
	f, err := os.Open(file)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	c, err := png.DecodeConfig(f)
	if err != nil {
		log.Fatal(err)
	}
	return c.Width, c.Height
}

var flowLink = regexp.MustCompile(`href="` + regexp.QuoteMeta(repo) + `/blob/main/docs/flows/([\w-]+\.flow\.json)"`)

// withFlows puts the flows a table links to under it, as their files:
// flowview.js draws them over those.
func withFlows(s string) (string, error) {
	var err error
	s = regexp.MustCompile(`(?s)<div class="scroll">.*?</table></div>`).ReplaceAllStringFunc(s, func(t string) string {
		for _, m := range flowLink.FindAllStringSubmatch(t, -1) {
			b, e := os.ReadFile(filepath.Join("../docs/flows", m[1]))
			if e != nil {
				err = e
			}
			t += "\n<details><summary>" + m[1] + `</summary><pre><code class="language-json">` + html.EscapeString(string(b)) + "</code></pre></details>"
		}
		return t
	})
	return s, err
}

// flowIcons are the icons of a flow's blocks, those the app's editor has.
func flowIcons() (template.HTML, error) {
	src, err := os.ReadFile("../internal/ui/icon/symbols.go")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, k := range [][2]string{{"message", "ChatBubble"}, {"joins", "PersonAdd"}, {"leaves", "Logout"}, {"reacted", "Favorite"}, {"clock", "Schedule"},
		{"send", "SendFill"}, {"buttons", "FormatListBulleted"}, {"interactive", "Sell"}, {"file", "Description"}, {"react", "Mood"}, {"poll", "Sort"},
		{"snippet", "Extension"}, {"forward", "Forward"}, {"ask", "Help"}, {"choose", "Tune"}, {"wait", "PauseFill"}, {"hours", "Schedule"},
		{"repeat", "Repeat"}, {"random", "Casino"}, {"set", "EditNote"}, {"web", "Public"}, {"code", "Terminal"}, {"read", "DoneAll"},
		{"delete", "Delete"}, {"group", "ManageAccounts"}} {
		m := regexp.MustCompile(`(?m)^\s*` + k[1] + `\s*=\s*mustParse\("([^"]+)"\)`).FindSubmatch(src)
		if m == nil {
			return "", fmt.Errorf("the app has no icon %s", k[1])
		}
		fmt.Fprintf(&b, `<symbol id="i-f-%s" viewBox="0 -960 960 960"><path d="%s"/></symbol>`, k[0], m[1])
	}
	return template.HTML(b.String()), nil
}

// link is where a link in d's file leads on the site: the docs shown here
// by their anchors, and the repository's other files on GitHub.
func (d *doc) link(dest string) string {
	if strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") {
		return dest
	}
	file, frag, _ := strings.Cut(dest, "#")
	target := d.src
	if file != "" {
		target = path.Join(path.Dir(d.src), file)
	}
	for _, o := range docs {
		if o.src != target {
			continue
		}
		if frag == "" {
			return "#" + o.ID
		}
		return "#" + o.ID + "-" + frag
	}
	u := repo + "/blob/main/" + target
	if frag != "" {
		u += "#" + frag
	}
	return u
}

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(src))
		}
		return ast.WalkContinue, nil
	})
	return html.UnescapeString(b.String())
}

// anchors gives headings the anchors GitHub does, after their doc's ID.
type anchors struct {
	doc  string
	used map[string]bool
}

func (a *anchors) Generate(value []byte, _ ast.NodeKind) []byte {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(string(value))) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-', r == '_', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	base := a.doc + "-" + b.String()
	id := base
	for i := 1; a.used[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	a.used[id] = true
	return []byte(id)
}

func (a *anchors) Put(value []byte) { a.used[string(value)] = true }
