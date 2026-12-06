# Pedagogy rules → validator

`logos validate` (and server startup, and `logos seed`) refuses a curriculum
that breaks any **error** rule. **Warnings** show on `/admin`.

| Principle | Rule id | Enforced as |
|---|---|---|
| Knowledge-graph crawl | `edges`, `acyclic`, `sequence-order` | typed edges must resolve; no cycles through `requires`/`unlocks`; a prerequisite must come earlier (grade, then `sequence`) |
| Before-and-after framing | `before-after` | every unit and math node has `[before]` and `[after]` summaries |
| Demand-driven, branching math | `demand-driven-math` | `kind = "math"` needs `[demand] problem` **and** an incoming `unlocks` edge from a non-math node sequenced earlier |
| Enduring cumulative projects | `cumulative-project` | every unit/math node has a `contributes_to` edge to a `project` node; projects describe their `[artifact]` |
| Multi-sensory, free resources | `multi-sensory` | ≥ 2 `free = true` resources across ≥ 2 modalities, at least one beyond reading |
| Kindergarten scope | `kindergarten-scope` | K nodes use only reading, writing, math (counting) and nature_study |
| Worldview progression | `worldview-progression` | history/natural_history in grades 1–6 need a `biblical` lens; in 7–12 need `biblical` + `secular` (+ `intelligent_design` + `evolutionary` for natural_history) and a `[worldview.compare]` with agreements, disagreements and questions |
| Fair presentation | `worldview-fairness` | every lens needs a substantive `summary` and `strongest_case` (its best proponents' version); loaded words ("pseudoscience", "fairy tale", …) raise a review warning |
| Classical pivot | `classical-pivot` | exactly one `liberal_arts.pivot = true` node, set in Greece/Rome, introducing all of grammar/logic/rhetoric and arithmetic/geometry/science/philosophy; `astronomy` and `music` are rejected; no liberal-arts tags before the pivot |

Tunable choices (grade boundaries, kindergarten domains, loaded-term list) live
at the top of `internal/curriculum/validate.go`.

Authoring: copy `curriculum/_template.toml`. One file per node, organised by grade
band. Sequence convention: `grade * 100 + n` (K uses 10, 20, …).
