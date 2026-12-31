---
name: rebar-ux-restraint
description: Use before designing, building, or reviewing any web UI, dashboard view, architecture/network diagram, or slide series. Enforces 1 JTBD per view (<5s glance), Phase-0 low-fi wireframes before polish, anti-wall-of-boxes (>=70% focal canvas, <=3 cues/node, zero duplicate card grids), real topology links, and the Dual Visual Review Gate.
---

# rebar-ux-restraint — 5-second human clarity & anti-clutter

Canonical practice (pointer — do not restate):
- `rebar:practice/ux-restraint` (`rebar doc rebar:practice/ux-restraint --cat`)

## Gate Checklist (before approving any visual artifact)

1. **One `<5s` JTBD per view or slide:** Anchor to one named Persona and one concrete question; split multi-concern surfaces into layers/tabs or a slide series.
2. **Phase-0 low-fi wireframes first:** Produce 2 distinct unstyled wireframes and get stakeholder selection *before* high-polish CSS/SVG work.
3. **Anti-wall-of-boxes & progressive disclosure:** Primary focal canvas `>=70%` desktop viewport, `<=3` short visual cues per node, zero duplicate card grids repeating diagram content, secondary specs in click-to-inspect drawers or tooltips.
4. **Real topology over boxes-in-boxes:** Draw actual links, switches, and gateways while preserving a consistent spatial orientation across views.
5. **Dual Visual Review Gate:** Inspect real rendered desktop + mobile PNGs directly. Both Layout Plumbing (zero overflow/clipping/console errors) AND 5-Second Human Restraint must pass — reject overcrowded visuals even at 0 overflow.
