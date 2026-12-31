# UX Restraint & Diagram Clarity

**Referenced from AGENTS.md. Read before designing, implementing, or reviewing any web UI, dashboard view, architecture/network diagram, or slide series.**

---

## Why This Practice Exists

Mechanical layout checks (`scrollWidth <= clientWidth`, zero clipping, zero console errors, low pixel RMSE) prove that a view *renders without breaking*. They do **not** prove that a human can understand it.

Without explicit restraint rules, agents routinely pass every layout-plumbing check while shipping an unreadable "wall of boxes" — jamming three or four distinct jobs onto one crowded screen and duplicating the diagram as a grid of prose cards underneath. This practice pairs with [`visual-fidelity.md`](visual-fidelity.md) and [`diagram-and-document-assets.md`](diagram-and-document-assets.md) to enforce **5-second human clarity** before code is approved.

---

## 1. One JTBD per View or Slide (< 5-Second Glance Rule)

Every UI view, dashboard panel, architecture diagram, or presentation slide must answer **one named question** for **one named persona**.

- **Anchor to REBAR traceability:** Trace every visual surface directly through `Persona → Story → JTBD → BDD Scenario → Contract`. Name the single JTBD in the contract before laying out components.
- **The 5-second test:** Show the rendered screenshot to someone who has never read the codebase for five seconds, then hide it. If they cannot state (a) what question the view answers and (b) its current primary state, the view is carrying too many jobs.
- **Split rather than cram:** When a surface serves multiple concerns (for example, live status monitoring *and* deep configuration editing *and* historical audit logs), split it into:
  - Progressive layers or mode toggles on one focused canvas, or
  - Separate routes, tabs, or a sequential slide series where each frame owns one job.

---

## 2. Phase 0 — Low-Fi Wireframes Before Polish

Before writing production CSS, theme tokens, interactive animations, or high-polish `.pptv.svg` geometry for any new dashboard view, topology map, or major UI overhaul:

1. **Produce 2 genuinely distinct low-fidelity wireframes** (ASCII layout sketches, bare structural boxes, or unstyled skeleton HTML — zero styling polish).
2. **State the single JTBD and trade-off** of each option in two lines.
3. **Get stakeholder sign-off on structure first**, then move to polished implementation.

Low-fi wireframes take minutes to iterate and expose overcrowding immediately. Tearing down a fully styled wall-of-boxes wastes hours and encourages incremental band-aids that make clutter worse.

---

## 3. Anti-Wall-of-Boxes & Progressive Disclosure

Enforce four concrete spatial limits on every primary view or diagram:

| Constraint | Standard | Failure Mode Prevented |
|---|---|---|
| **Focal canvas budget** | Primary canvas (diagram, chart, workspace, or table) owns **`>= 70%`** of the desktop viewport. | Sidebars, banners, and chrome squeezing the actual content into a postage stamp. |
| **3-cue node ceiling** | Each diagram node or overview card shows at most **3 short visual cues** (for example: icon + name, live status indicator, 1–2 word role). | Multi-line spec dumps, port tables, and prose paragraphs stuffed into boxes. |
| **Zero duplicate card grids** | Never repeat entities already shown in a map, chart, or diagram as a grid of summary cards below the fold on the same view. | Double-reading clutter that adds zero new information while bloating scroll height. |
| **Progressive disclosure** | Put detailed specs, ports, metrics, raw configs, and logs inside click-to-inspect drawers, expandable panels, or hover tooltips. | Front-loading secondary details onto the default glance layer. |

---

## 4. Real Topology Over Boxes-in-Boxes

For network, data-flow, and distributed-system diagrams:

- **Draw real links, switches, buses, and gateways** rather than nesting anonymous boxes inside boxes.
- **Encode link semantics visually** (protocol/link class, direction, and health) using consistent line weights, dash patterns, and color paired with a non-color cue (label, icon, or line style) for accessibility.
- **Preserve the stakeholder's spatial mental model** across every view, layer, and slide (for example, if edge → gateway → core flows left-to-right on the overview map, keep that exact orientation on every drill-down and deck slide).

---

## 5. Dual Visual Review Gate

Every UI, dashboard, diagram, chart, or slide review must pass **both** gates against real rendered PNG screenshots (desktop and mobile where responsive) inspected directly:

### Gate A — Layout Plumbing
- Zero text clipping, truncation, or unintentional element overlap.
- Zero horizontal overflow (`scrollWidth <= clientWidth`).
- Zero blank canvases, missing icons/fonts, or broken contrast in supported themes.
- Zero console errors or uncaught page exceptions.

### Gate B — 5-Second Human Restraint
- One clear `<5s` JTBD for a named persona.
- Focal canvas owns `>= 70%` of desktop viewport.
- `<= 3` short visual cues per diagram node or overview card.
- Zero duplicate card grids repeating diagram content.
- Secondary details tucked cleanly into click-to-inspect drawers or tooltips.
- Real topology links and consistent spatial orientation (for architecture/network views).

> **Hard Rejection Rule:** An overcrowded or multi-JTBD visual **fails review even when Gate A (Layout Plumbing) passes 100%**. Do not approve a wall-of-boxes because it has zero overflow.

---

## 6. Wiring Into UI & Diagram Contracts

For any user-facing UI, dashboard, or diagram contract (`architecture/CONTRACT-*.md`), include the optional **UI & Diagram Restraint** section from [`architecture/CONTRACT-TEMPLATE.md`](../architecture/CONTRACT-TEMPLATE.md):

```markdown
## UI & Diagram Restraint

- **Single `<5s` JTBD:** [Persona] can answer "[one concrete question]" in under 5 seconds.
- **Phase-0 Wireframe Sign-Off:** 2 distinct low-fi wireframes reviewed; Option [A/B] selected on YYYY-MM-DD.
- **Progressive-Disclosure Surface:** Primary canvas (`>=70%` viewport, `<=3` cues/node, zero duplicate card grids); details live in [click-to-inspect drawer / hover tooltip / secondary tab].
- **Dual Visual Review Gate:** Desktop + mobile rendered PNGs inspected for both Layout Plumbing (Gate A) and 5-Second Human Restraint (Gate B).
```

---

## Related Practices & Prompts

- [`visual-fidelity.md`](visual-fidelity.md) — pixel-level RMSE, rendering oracles, and interaction stability
- [`diagram-and-document-assets.md`](diagram-and-document-assets.md) — `.pptv.svg` authoring rules and Office document round-tripping
- [`publication-red-team.md`](publication-red-team.md) — 60-second skim and figure-first comprehension for external papers and READMEs
- [`agents/subagent-prompts/ux-review.md`](../agents/subagent-prompts/ux-review.md) — structured read-only UX review template (including Dimension 9: Visual Restraint)
