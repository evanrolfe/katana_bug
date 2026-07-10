package main

import (
	"fmt"
	"log"
	"math/rand"
	"net/http"
)

// This reproduces the katana hybrid-crawler memory explosion observed against
// a MOVEit Transfer instance (human.aspx). The essential properties, both
// required, are:
//
//  1. Branching factor >= 2: the "signon" page emits two onward links, so the
//     crawl frontier grows exponentially rather than linearly.
//  2. NO tokenless node anywhere in the cycle: every link carries a fresh
//     random `r=` token generated per request. Because the token is part of
//     the URL, katana's URL-dedup never fires — every link looks brand new —
//     so the cycle never terminates and the frontier grows without bound.
//
// The real site's cycle is:
//   index -> {infotech, passchangerequest}   (shared fresh token)
//   infotech -> signon                        (fresh token)
//   passchangerequest -> signon               (fresh token)
//   signon -> {infotech, passchangerequest}   (shared fresh token)  --> loops
//
// An earlier attempt at this repro linked the "number" page back to a static,
// tokenless "/" — which katana dedups after the first visit, draining the
// frontier and capping memory at ~25MB. Removing that tokenless escape hatch
// is what turns it into an unbounded crawl.

func token() int {
	// Fresh per request; 10-digit like MOVEit's r= so dedup never matches.
	return 1000000000 + rand.Intn(9000000000)
}

// cdnAssets are large, common third-party resources pulled from CDNs on every
// page load. They are intentionally unused — their only purpose is to fatten
// each navigation (jsluice/js-crawl parse every JS body, and the hybrid engine
// buffers each response) so the per-page memory cost is closer to the real
// MOVEit site, which loaded a ~2MB vendors bundle plus jQuery/Bootstrap on
// every revisit. This makes the unbounded-frontier growth blow up faster.
const cdnAssets = `<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/bootstrap@5.3.3/dist/css/bootstrap.min.css">
<script src="https://code.jquery.com/jquery-3.7.1.min.js"></script>
<script src="https://cdn.jsdelivr.net/npm/bootstrap@5.3.3/dist/js/bootstrap.bundle.min.js"></script>
<script src="https://cdn.jsdelivr.net/npm/three@0.160.0/build/three.min.js"></script>
<script src="https://cdn.jsdelivr.net/npm/moment@2.30.1/min/moment.min.js"></script>`

func page(title string, links ...string) string {
	body := fmt.Sprintf("<!DOCTYPE html>\n<html>\n<head><title>%s</title>\n%s\n</head>\n<body>\n<h1>%s</h1>\n", title, cdnAssets, title)
	for _, l := range links {
		body += fmt.Sprintf("\t<a href=%q>%s</a>\n", l, l)
	}
	body += "</body>\n</html>"
	return body
}

// handleIndex is the entry point (hit once). It links to infotech and
// passchangerequest sharing one fresh token, exactly like human.aspx.
func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	t := token()
	fmt.Fprint(w, page("Home",
		fmt.Sprintf("/page?r=%d&arg12=infotech", t),
		fmt.Sprintf("/page?r=%d&arg12=passchangerequest", t),
	))
}

// handlePage mirrors human.aspx's arg12 routing. Each response embeds fresh
// random tokens, so no URL is ever a repeat and the signon<->{infotech,
// passchangerequest} cycle never converges.
func handlePage(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("arg12") {
	case "infotech":
		fmt.Fprint(w, page("Infotech",
			fmt.Sprintf("/page?r=%d&arg12=signon", token())))
	case "passchangerequest":
		fmt.Fprint(w, page("PassChangeRequest",
			fmt.Sprintf("/page?r=%d&arg12=signon", token())))
	case "signon":
		t := token()
		fmt.Fprint(w, page("Signon",
			fmt.Sprintf("/page?r=%d&arg12=infotech", t),
			fmt.Sprintf("/page?r=%d&arg12=passchangerequest", t),
		))
	default:
		http.NotFound(w, r)
	}
}

func main() {
	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/page", handlePage)

	addr := ":8080"
	log.Printf("listening on http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
