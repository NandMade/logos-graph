# Logos Graph

A free, contextual K-12 homeschool curriculum, structured as a crawl through the
human knowledge graph and served as a crawlable Go web app.

- **Before → after:** every unit shows life before a discovery and how it changed after.
- **Math on demand:** math nodes branch off the domain that needs them (building → geometry, motion → calculus).
- **Cumulative projects:** units add to multi-year artifacts (Book of Centuries, Builder's Notebook, Nature Journal).
- **Multi-sensory, free resources:** video, audio, primary sources, hands-on and outdoor work.
- **Worldview progression:** biblical perspective in grades 1–6; secular accounts, Intelligent Design and evolutionary theory presented fairly and compared in grades 7–12.
- **Classical pivot:** the Trivium and a revised Quadrivium (arithmetic, geometry, science, philosophy) begin at ancient Greece.

These rules are enforced in code by `logos validate` (see [docs/PEDAGOGY.md](docs/PEDAGOGY.md)).

## Quick start

```sh
go mod tidy                # first time: resolves dependencies and writes go.sum
make validate              # check the TOML curriculum
make dev                   # http://localhost:8080 (in-memory store, dev login)
make test                  # unit + HTTP tests in tests/
```

With SurrealDB:

```sh
make db schema seed        # start SurrealDB 2.x, apply db/schema.surql, load TOML
LOGOS_STORE=surreal SURREAL_USER=root SURREAL_PASS=root LOGOS_DEV_LOGIN=1 go run ./cmd/logos serve
make test-integration      # live round-trip tests
```

Copy `.env.example` for every setting. Auth0 setup: [docs/AUTH0.md](docs/AUTH0.md).

## Layout

```
cmd/logos/            single binary: serve | validate | seed
internal/curriculum/  model, TOML loader, graph index, pedagogy validator
internal/store/       store interfaces + in-memory implementation
internal/store/surreal/  SurrealDB 2.x (HTTP API) implementation
internal/auth/        signed-cookie sessions, CSRF, Auth0 OIDC + PKCE, dev login
internal/web/         SSR handlers (html/template), routes, security headers
internal/config/      environment configuration
web/templates/        layout, pages, partials (node detail, recursive tree)
web/static/           CSS, app.js (Alpine components), vendored Alpine 3.17.6
curriculum/           TOML nodes: k/, grades-1-6/, grades-7-12/, projects/
db/schema.surql       SurrealDB schema (document + graph + relational)
tests/                all unit and integration tests
docs/                 architecture, pedagogy rules, Auth0 setup
```

More: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
