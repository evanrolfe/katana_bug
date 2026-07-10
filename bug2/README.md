# infinite_loop — katana crawler-trap memory explosion demo

A minimal Go HTTP server that reproduces a katana hybrid-crawler memory bug. When
crawled, the frontier grows without bound and memory climbs into the multi-GB
range until the process is OOM-killed.

## What's going on

Every page links onward with a **fresh random `r=` token generated per
request**, and the pages form a cycle with a branching factor of 2:

```
index (/)
   ├─→ /page?r=A&arg12=infotech          ┐ (token A, fresh each load)
   └─→ /page?r=A&arg12=passchangerequest ┘
              │                    │
              ▼                    ▼
   ?r=B&arg12=signon      ?r=C&arg12=signon   (fresh B, C)
              │                    │
              └─────────┬──────────┘
                        ▼
              signon emits 2 fresh links:
   ?r=D&arg12=infotech + ?r=D&arg12=passchangerequest  (fresh D) ──► loops
```

Two properties, **both required**, make it blow up:

1. **Branching factor ≥ 2** — `index` and `signon` each emit two onward links,
   so the frontier grows exponentially, not linearly.
2. **No tokenless node in the cycle** — because the `r=` token is part of the
   URL and changes on every request, katana's URL-dedup never fires. Every link
   looks brand new, so the loop never terminates.

If any node in the loop used a static, tokenless URL, katana would dedup it
after the first visit and the frontier would drain. This is why a naive "page
with a random number in the URL" (that links back to a static `/`) does **not**
reproduce the bug — the tokenless back-edge is the escape hatch that saves it.

The `<head>` of every page also references several large CDN assets
(jQuery/Bootstrap/three.js/moment). They are unused — they exist only to fatten
each navigation so memory climbs faster, mirroring the real MOVEit site's ~2MB
vendors bundle reloaded on every revisit.

## Steps to reproduce

Start the target server:
```bash
go run ./bug2
```

Then crawl it with the hybrid engine and watch memory (Activity Monitor, or
`ps -o rss`):

```bash
katana -u http://localhost:8080/ \
  -hh -no-sandbox -no-incognito \
  -depth 5 -strategy breadth-first \
  -concurrency 1 -parallelism 1 -delay 1 -timeout 30 \
  -known-files all -form-extraction -xhr-extraction -js-crawl -jsluice
```

Memory grows without bound as the frontier expands. Contrast with a normal
target, which plateaus once its finite set of URLs is exhausted.

> Note: with a low `-depth` and stock katana, breadth-first will eventually be
> bounded by the depth cap. In the recon agent's production path the cap is
> effectively defeated because the fork re-enqueues JS/onclick-discovered
> navigations and `MaxDomainPages` is unset, which is why the real run climbed
> to ~18GB before the OOM kill.
