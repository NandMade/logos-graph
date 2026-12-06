-- =====================================================================
-- Logos Graph — SurrealDB 2.x schema
--
-- Multi-model by design:
--   * DOCUMENT  `node`         full curriculum unit as authored in TOML
--   * GRAPH     `requires`, `unlocks`, `contributes_to`, `see_also`
--                              typed relation tables between nodes
--   * RELATIONAL `user`, `student`, `progress`
--                              strict, indexed records for accounts and tracking
--
-- Apply with:  surreal import --conn http://localhost:8000 \
--                --user root --pass root --ns logos --db curriculum db/schema.surql
-- (or `make schema`). Every statement uses OVERWRITE so re-applying is safe.
--
-- Horizontal scaling: run SurrealDB stateless compute nodes over a TiKV
-- cluster (`surreal start tikv://pd0:2379`). Nothing in this schema is
-- single-node specific.
-- =====================================================================

-- ---------------------------------------------------------------------
-- Curriculum documents
-- TOML (validated by `logos validate`) is the source of truth; `logos seed`
-- replaces these records. The table is SCHEMALESS so the nested authoring
-- structure (worldview lenses, resources, framing) round-trips unchanged,
-- while the fields the app queries on are typed and indexed.
-- ---------------------------------------------------------------------
DEFINE TABLE OVERWRITE node SCHEMALESS
    PERMISSIONS FOR select FULL FOR create, update, delete NONE;

DEFINE FIELD OVERWRITE slug       ON node TYPE string;
DEFINE FIELD OVERWRITE title      ON node TYPE string;
DEFINE FIELD OVERWRITE kind       ON node TYPE string ASSERT $value IN ["unit", "math", "project"];
DEFINE FIELD OVERWRITE grades     ON node TYPE array<string>;
DEFINE FIELD OVERWRITE sequence   ON node TYPE int;
DEFINE FIELD OVERWRITE domains    ON node TYPE array<string>;
DEFINE FIELD OVERWRITE summary    ON node TYPE string;
DEFINE FIELD OVERWRITE updated_at ON node TYPE datetime VALUE time::now();

DEFINE INDEX OVERWRITE node_slug     ON node FIELDS slug UNIQUE;
DEFINE INDEX OVERWRITE node_sequence ON node FIELDS sequence;
DEFINE INDEX OVERWRITE node_domains  ON node FIELDS domains;

-- ---------------------------------------------------------------------
-- Curriculum graph edges (node -> node)
-- Query examples:
--   -- everything a unit makes necessary, transitively (3 hops):
--   SELECT ->unlocks->node.{slug, title} AS unlocked FROM node:⟨kepler-newton-and-motion⟩;
--   SELECT <-contributes_to<-node.slug AS contributors FROM node:⟨builders-notebook⟩;
-- ---------------------------------------------------------------------
DEFINE TABLE OVERWRITE requires       TYPE RELATION IN node OUT node SCHEMAFULL;
DEFINE FIELD OVERWRITE why ON requires TYPE option<string>;
DEFINE INDEX OVERWRITE requires_pair ON requires FIELDS in, out UNIQUE;

DEFINE TABLE OVERWRITE unlocks        TYPE RELATION IN node OUT node SCHEMAFULL;
DEFINE FIELD OVERWRITE why ON unlocks TYPE option<string>;
DEFINE INDEX OVERWRITE unlocks_pair ON unlocks FIELDS in, out UNIQUE;

DEFINE TABLE OVERWRITE contributes_to TYPE RELATION IN node OUT node SCHEMAFULL;
DEFINE FIELD OVERWRITE why ON contributes_to TYPE option<string>;
DEFINE INDEX OVERWRITE contributes_pair ON contributes_to FIELDS in, out UNIQUE;

DEFINE TABLE OVERWRITE see_also       TYPE RELATION IN node OUT node SCHEMAFULL;
DEFINE FIELD OVERWRITE why ON see_also TYPE option<string>;
DEFINE INDEX OVERWRITE see_also_pair ON see_also FIELDS in, out UNIQUE;

-- ---------------------------------------------------------------------
-- Accounts (Auth0 is the identity provider; we store only what we need)
-- user:⟨auth0-sub⟩, e.g. user:⟨auth0|65f0c...⟩
-- ---------------------------------------------------------------------
DEFINE TABLE OVERWRITE user SCHEMAFULL;
DEFINE FIELD OVERWRITE sub        ON user TYPE string;
DEFINE FIELD OVERWRITE email      ON user TYPE option<string>;
DEFINE FIELD OVERWRITE name       ON user TYPE option<string>;
DEFINE FIELD OVERWRITE roles      ON user TYPE array<string> DEFAULT [];
DEFINE FIELD OVERWRITE created_at ON user TYPE datetime DEFAULT time::now() READONLY;
DEFINE FIELD OVERWRITE last_login ON user TYPE datetime VALUE time::now();
DEFINE INDEX OVERWRITE user_sub ON user FIELDS sub UNIQUE;

-- Students belong to one or more guardians (parents / co-teachers).
DEFINE TABLE OVERWRITE student SCHEMAFULL;
DEFINE FIELD OVERWRITE guardians  ON student TYPE array<record<user>>;
DEFINE FIELD OVERWRITE name       ON student TYPE string ASSERT string::len($value) > 0;
DEFINE FIELD OVERWRITE grade      ON student TYPE string
    ASSERT $value IN ["K", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"];
DEFINE FIELD OVERWRITE created_at ON student TYPE datetime DEFAULT time::now() READONLY;
DEFINE INDEX OVERWRITE student_guardians ON student FIELDS guardians;

-- Progress is a plain record (not a graph edge) on purpose: re-seeding the
-- curriculum deletes and recreates `node` records, and SurrealDB removes graph
-- edges attached to deleted records. A record link survives a reseed.
-- id: progress:[<student id>, <node slug>]
DEFINE TABLE OVERWRITE progress SCHEMAFULL;
DEFINE FIELD OVERWRITE student      ON progress TYPE record<student>;
DEFINE FIELD OVERWRITE node         ON progress TYPE record<node>;
DEFINE FIELD OVERWRITE node_slug    ON progress TYPE string;
DEFINE FIELD OVERWRITE status       ON progress TYPE string
    ASSERT $value IN ["planned", "in_progress", "completed"];
DEFINE FIELD OVERWRITE note         ON progress TYPE option<string>;
DEFINE FIELD OVERWRITE evidence_url ON progress TYPE option<string>;
DEFINE FIELD OVERWRITE updated_at   ON progress TYPE datetime VALUE time::now();
DEFINE INDEX OVERWRITE progress_pair ON progress FIELDS student, node_slug UNIQUE;
