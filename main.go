// nested_navigation is a minimal HTTP server that reproduces the katana
// headless-crawler bug where pages linked exclusively from CSS-hidden
// dropdown menus are discovered by FindNavigations() but never actually
// crawled.
//
// Architecture:
//   - /top/page-{a,b,c}   — always-visible nav links  → katana WILL crawl
//   - /hidden/{alpha..epsilon} — inside CSS display:none dropdown  → katana WON'T crawl
//
// Each page fires GET /api/tracker?page=<path> via JavaScript when it loads.
// In Burp (or any HTTP proxy), filter for /api/tracker to see exactly which
// pages were actually visited by the crawler.
package main

import (
	"html/template"
	"log"
	"net/http"
)

// Page holds the data injected into the HTML template for every route.
type Page struct {
	Title  string
	Path   string
	Hidden bool // true  = only reachable via a hidden dropdown nav item
	IsHome bool
}

// routes is the canonical list of all pages the server knows about.
// The key is the URL path; the value is the page metadata.
var routes = map[string]Page{
	// ── Visible pages ────────────────────────────────────────────────────────
	// These are reachable via always-visible top-level links.
	// Katana (stock or patched) WILL crawl all of these.
	"/":           {Title: "Home", Hidden: false, IsHome: true},
	"/top/page-a": {Title: "Page A", Hidden: false},
	"/top/page-b": {Title: "Page B", Hidden: false},
	"/top/page-c": {Title: "Page C", Hidden: false},

	// ── Hidden pages ─────────────────────────────────────────────────────────
	// These <a> tags are present in the DOM on the homepage but live inside a
	// container styled "display:none" (a CSS hover-dropdown).
	//
	// Stock katana behaviour:
	//   1. FindNavigations() discovers the <a> tags and generates XPath IDs.
	//   2. Each link is queued as an ActionTypeLeftClick action.
	//   3. When processing: ElementX(xpath) finds the element, but
	//      element.Visible() returns false (hidden parent → zero bounding rect).
	//   4. ErrElementNotVisible is returned → action skipped.
	//   5. The page is NEVER navigated to.
	//
	// Patched katana behaviour:
	//   Links are queued as ActionTypeLoadURL so the browser navigates directly
	//   to the URL, bypassing the visibility check entirely.
	"/hidden/alpha":   {Title: "Alpha", Hidden: true},
	"/hidden/beta":    {Title: "Beta", Hidden: true},
	"/hidden/gamma":   {Title: "Gamma", Hidden: true},
	"/hidden/delta":   {Title: "Delta", Hidden: true},
	"/hidden/epsilon": {Title: "Epsilon", Hidden: true},
}

var tmpl = template.Must(template.New("page").Parse(pageHTML))

func main() {
	mux := http.NewServeMux()

	// Single handler for all page routes. The "/" pattern in Go's ServeMux
	// is a catch-all, so we do an exact-match check inside.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		page, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		page.Path = r.URL.Path
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := tmpl.Execute(w, page); err != nil {
			log.Printf("template: %v", err)
		}
	})

	// Tracker beacon ──────────────────────────────────────────────────────────
	// Every page fires a JS image request here on load:
	//   GET /api/tracker?page=/some/path
	//
	// In Burp: filter HTTP history for "/api/tracker" to see which pages were
	// actually visited. Missing entries = those pages were never crawled.
	mux.HandleFunc("/api/tracker", func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Query().Get("page"); p != "" {
			log.Printf("[VISITED] %s", p)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	addr := ":8888"
	log.Printf("nested_navigation server listening on http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// pageHTML is the HTML template shared by every page.
// The critical element is the .nav-dropdown section: the <a> tags inside it
// ARE present in the DOM (katana finds them) but their parent container has
// "display:none" (katana can't click them).
const pageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{.Title}} — Nested Navigation Demo</title>
  <style>
    * { box-sizing: border-box; margin: 0; padding: 0; }
    body { font-family: Arial, sans-serif; background: #f9f9f9; }

    /* ── Navigation ───────────────────────────────────────────────────── */
    nav {
      background: #2c3e50;
      padding: 0 1rem;
      display: flex;
      align-items: stretch;
    }

    .nav-link {
      color: #ecf0f1;
      text-decoration: none;
      padding: 1rem 0.8rem;
      display: flex;
      align-items: center;
      white-space: nowrap;
    }
    .nav-link:hover { background: #34495e; }

    /* ── CSS hover-dropdown ───────────────────────────────────────────── */
    /*                                                                     */
    /*  THE KEY ELEMENT for the bug demo:                                  */
    /*                                                                     */
    /*  .dropdown-menu has "display: none" by default.  The <a> tags      */
    /*  inside it ARE present in the DOM — katana's FindNavigations()      */
    /*  queries document.querySelectorAll("a") and discovers them.         */
    /*                                                                     */
    /*  Stock katana queues them as ActionTypeLeftClick.  When the         */
    /*  action runs:                                                        */
    /*    • ElementX(xpath)      → finds the element (it's in the DOM)    */
    /*    • element.Visible()    → false (zero bounding rect)             */
    /*    • ErrElementNotVisible → action skipped, page never visited     */
    /*                                                                     */
    .dropdown { position: relative; }
    .dropdown > .nav-link { cursor: default; }

    .dropdown-menu {
      display: none;              /* ← HIDDEN: the root cause of the bug  */
      position: absolute;
      top: 100%;
      left: 0;
      background: #34495e;
      list-style: none;
      min-width: 160px;
      z-index: 100;
    }
    .dropdown:hover .dropdown-menu {
      display: block;             /* ← only visible on mouse hover         */
    }
    .dropdown-menu li a {
      color: #ecf0f1;
      text-decoration: none;
      padding: 0.6rem 1rem;
      display: block;
    }
    .dropdown-menu li a:hover { background: #2c3e50; }

    /* ── Hamburger button (simulates Tailwind lg:hidden) ─────────────── */
    /*  Always in the DOM, but hidden by CSS.  Stock katana tries to       */
    /*  click it, gets ErrElementNotVisible / MaxSleepCountError, skips.  */
    #hamburger {
      display: none;              /* ← hidden on "desktop" viewports       */
      background: none;
      border: none;
      color: #ecf0f1;
      font-size: 1.4rem;
      padding: 1rem;
      cursor: pointer;
    }

    /* ── Modal buttons (hidden until modal opens) ────────────────────── */
    /*  Same pattern: always in DOM, always display:none until triggered.  */
    #modal-close, #modal-confirm {
      display: none;
      padding: 0.5rem 1rem;
      cursor: pointer;
    }

    /* ── Page content ─────────────────────────────────────────────────── */
    main { max-width: 860px; margin: 2rem auto; padding: 0 1.5rem; }
    h1   { color: #2c3e50; margin-bottom: 1rem; }

    .badge {
      display: inline-block;
      padding: 0.35rem 0.75rem;
      border-radius: 4px;
      font-size: 0.9rem;
      margin-bottom: 1.2rem;
    }
    .badge-visible { background: #d4edda; color: #155724; border: 1px solid #c3e6cb; }
    .badge-hidden  { background: #f8d7da; color: #721c24; border: 1px solid #f5c6cb; }

    .note { background: #fff3cd; border: 1px solid #ffc107; border-radius:4px;
            padding: 0.8rem 1rem; margin-bottom: 1rem; font-size: 0.9rem; }

    table  { border-collapse: collapse; width: 100%; margin-top: 0.8rem; font-size:0.9rem; }
    th, td { border: 1px solid #ddd; padding: 0.45rem 0.7rem; text-align: left; }
    th     { background: #f0f0f0; }
    tr:nth-child(even) { background: #fafafa; }

    code { background: #f4f4f4; padding: 0.1em 0.3em; border-radius: 3px;
           font-size: 0.9em; }
  </style>
</head>
<body>

<nav>
  <!-- ✅ Always-visible top-level links ─────────────────────────────── -->
  <!-- katana discovers and crawls all of these without any trouble.    -->
  <a class="nav-link" href="/">🏠 Home</a>
  <a class="nav-link" href="/top/page-a">Page A</a>
  <a class="nav-link" href="/top/page-b">Page B</a>
  <a class="nav-link" href="/top/page-c">Page C</a>

  <!-- ❌ CSS hover-dropdown #1 ──────────────────────────────────────── -->
  <!-- .dropdown-menu is display:none. Links ARE in DOM but invisible.  -->
  <!-- Stock katana: found by FindNavigations, but click is skipped.    -->
  <div class="dropdown">
    <span class="nav-link">Secret Pages ▼</span>
    <ul class="dropdown-menu" id="dropdown-secret">
      <li><a href="/hidden/alpha">Alpha</a></li>
      <li><a href="/hidden/beta">Beta</a></li>
      <li><a href="/hidden/gamma">Gamma</a></li>
    </ul>
  </div>

  <!-- ❌ CSS hover-dropdown #2 ──────────────────────────────────────── -->
  <div class="dropdown">
    <span class="nav-link">More ▼</span>
    <ul class="dropdown-menu" id="dropdown-more">
      <li><a href="/hidden/delta">Delta</a></li>
      <li><a href="/hidden/epsilon">Epsilon</a></li>
    </ul>
  </div>

  <!-- ❌ Hamburger button (display:none — simulates Tailwind lg:hidden) -->
  <!-- katana finds this in the DOM, tries to click, fails invisible.   -->
  <button id="hamburger">☰</button>

  <!-- ❌ Hidden modal buttons (only shown when modal opens) ────────── -->
  <button id="modal-close">✕ Close</button>
  <button id="modal-confirm">✓ OK</button>
</nav>

<main>
  <h1>{{.Title}}</h1>

  {{if .Hidden}}
  <div class="badge badge-hidden">
    ❌ Hidden page — only reachable via a CSS dropdown link
  </div>
  <div class="note">
    <strong>If you see this page in your proxy:</strong> katana (or the patched
    version) successfully navigated to <code>{{.Path}}</code>.<br>
    <strong>If you do NOT see it:</strong> stock katana skipped it because the
    nav link is inside a <code>display:none</code> container.
  </div>
  {{else}}
  <div class="badge badge-visible">
    ✅ Visible page — reachable via a top-level nav link
  </div>
  {{end}}

  <p>This page: <code>{{.Path}}</code></p>

  {{if .IsHome}}
  <h2 style="margin-top:1.5rem;">The bug at a glance</h2>
  <p style="margin:.6rem 0 1rem">
    All nine hidden pages below have their <code>&lt;a&gt;</code> tags present
    in the DOM.  <code>FindNavigations()</code> discovers them and queues each
    as an <code>ActionTypeLeftClick</code>.  When katana processes the action it
    calls <code>element.Visible()</code>, which returns <strong>false</strong>
    (the parent container has <code>display:none</code> and the element has a
    zero bounding rect), so the click is skipped and the page is never visited.
  </p>
  <table>
    <tr>
      <th>URL</th>
      <th>Nav visibility</th>
      <th>Stock katana</th>
      <th>Patched (LoadURL fix)</th>
    </tr>
    <tr><td><code>/</code></td><td>Always visible</td><td>✅ crawled</td><td>✅ crawled</td></tr>
    <tr><td><code>/top/page-a</code></td><td>Always visible</td><td>✅ crawled</td><td>✅ crawled</td></tr>
    <tr><td><code>/top/page-b</code></td><td>Always visible</td><td>✅ crawled</td><td>✅ crawled</td></tr>
    <tr><td><code>/top/page-c</code></td><td>Always visible</td><td>✅ crawled</td><td>✅ crawled</td></tr>
    <tr><td><code>/hidden/alpha</code></td><td>CSS dropdown</td><td>❌ skipped</td><td>✅ crawled</td></tr>
    <tr><td><code>/hidden/beta</code></td><td>CSS dropdown</td><td>❌ skipped</td><td>✅ crawled</td></tr>
    <tr><td><code>/hidden/gamma</code></td><td>CSS dropdown</td><td>❌ skipped</td><td>✅ crawled</td></tr>
    <tr><td><code>/hidden/delta</code></td><td>CSS dropdown</td><td>❌ skipped</td><td>✅ crawled</td></tr>
    <tr><td><code>/hidden/epsilon</code></td><td>CSS dropdown</td><td>❌ skipped</td><td>✅ crawled</td></tr>
  </table>
  {{end}}
</main>

<script>
// Tracker beacon ─────────────────────────────────────────────────────────
// Fires a GET /api/tracker?page=<path> request the moment this page loads.
// In Burp (or any HTTP proxy), filter HTTP history for "/api/tracker" to
// see exactly which pages the crawler actually visited.
//
// Missing entries = those pages were never crawled.
(function () {
  var img = new Image();
  img.src = '/api/tracker?page=' + encodeURIComponent(window.location.pathname);
})();
</script>
</body>
</html>`
