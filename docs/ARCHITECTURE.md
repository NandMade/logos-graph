# Architecture

## Request flow

```
TOML (curriculum/) ──validate──▶ logos seed ──▶ SurrealDB  (document + graph)
        │                                          │
        └──── LOGOS_CURRICULUM_SOURCE=toml|db ─────┘
                           │
                  web.Loader → validated, immutable Snapshot (atomic swap)
                           │
   GET /curriculum, /nodes/{slug}  ── html/template ──▶ full HTML (crawlable)
                           │
           Alpine.js enhances: view toggle, drill-down panel (?fragment=1)
```

* The whole curriculum graph is small (hundreds to a few thousand nodes), so the
  server holds a validated, immutable snapshot in memory and serves every public
  page from it with no per-request database work. `/admin` → Reload swaps in a
  new snapshot only if it validates.
* Progress and accounts are read/written per request in SurrealDB.

## SSR and progressive enhancement

| Feature | Without JS | With Alpine |
|---|---|---|
| Sequential / graph view | `?view=sequence|graph` links; server sets `hidden` on the other view, but **both are in the HTML** | instant toggle, URL kept in sync with `history.replaceState` |
| Recursive graph | nested `<details open>` lists | Expand/Collapse all |
| Drill-down | every row/node is an `<a href="/nodes/{slug}">` to a full SSR page | click fetches `/nodes/{slug}?fragment=1` (the same `node-detail` template) into a side panel, `pushState`s the real URL, Back closes it |

Fragments send `X-Robots-Tag: noindex`; the full page carries `<link rel="canonical">`.
`/sitemap.xml` lists every node.

Alpine's standard build needs `'unsafe-eval'` in the CSP. To drop it, switch to
`@alpinejs/csp` and keep expressions to component methods (already mostly true in
`web/static/js/app.js`).

## Data model (SurrealDB 2.x)

* **Document:** `node` (SCHEMALESS with typed, indexed top-level fields) stores the
  authored unit unchanged: framing, worldview lenses, resources.
* **Graph:** `requires`, `unlocks`, `contributes_to`, `see_also` are
  `TYPE RELATION IN node OUT node` tables, so traversals like
  `SELECT ->unlocks->node.slug FROM node:⟨kepler-newton-and-motion⟩` work in the DB.
* **Relational:** `user`, `student`, `progress` are SCHEMAFULL with unique indexes.
  `progress` uses record links rather than graph edges so reseeding the
  curriculum (which deletes `node` records and their edges) never deletes progress.

The Go client uses SurrealDB's HTTP API (`/sql` with URL-bound `$variables`,
`/key/node/{id}` for documents), so user input is never spliced into SurrealQL and
any HTTP load balancer can front a cluster.

**Horizontal scaling:** run several stateless `surreal start tikv://pd:2379`
nodes over a TiKV cluster; run several `logos serve` replicas behind a load
balancer (sessions are stateless signed cookies, so no sticky sessions).

## Auth

Public pages never require login. Auth0 (OIDC authorization code + PKCE, nonce,
state in a short-lived signed cookie) issues a 7-day HMAC-signed, HttpOnly,
SameSite=Lax session cookie holding `sub`, name, email and roles. POST forms
carry a session-bound CSRF token. Roles come from a namespaced custom claim.
`/progress` needs a session; `/admin` needs the `admin` role.
