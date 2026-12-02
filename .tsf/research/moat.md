# Moat analysis (Hamilton Helmer's 7 Powers, as popularised by YC). Lead synthesis, 2026-12-02

Inputs: prior-art.md, cost-data-infra.md. Honest frame: this is a portfolio project that someone could vibe-code in days. Code is not a moat. What compounds is data, evidence and taste.

| Power | Applies? | How it would apply in this project |
|---|---|---|
| Scale economies | No | Brute-force matching on one laptop CPU handles 100k subscriptions in about 4 ms per item (prior-art #7). Cost does not fall with scale at this size. |
| Network effects | Weak to medium | **Shared Concept library.** Users publish Concepts (named contrastive example sets, e.g. "practical, not theoretical"), and others reuse and fork them, as with Bluesky feed generators. More Concepts make every new subscription better. This is a data network effect, so it is the one worth designing for. |
| Counter-positioning | Medium | Incumbents (Feedly, X and LinkedIn feeds) optimise engagement with opaque ranking. Showing *why* an item matched, letting users set the threshold, and delivering to any RSS reader all undermine engagement lock-in, so they are hard for those incumbents to copy. Semantik (closest competitor) hides its threshold and explains nothing (prior-art #2). |
| Switching costs | Low to medium | Each subscription accumulates feedback history and steering. Per-subscription RSS/Atom URLs get embedded in users' readers, which is mild lock-in but also user-friendly. |
| Branding | Low | Only after the project is visible. A clear name and a signature demo video help. |
| Cornered resource | Medium (personal) | **Labelled relevance data:** your own thumbs-up/down plus a hand-labelled evaluation set for your niche, and the measured benchmark corpus. Nobody else has your evaluation set or your measured results. |
| Process power | Medium (personal) | An evaluation harness (exact-match ground truth, precision, recall and nDCG, routing recall-vs-fan-out curves, failure experiments) that every change runs through. A vibe-coded clone ships features. This ships *measured* features. |

## What this means for the design (recommendations)
1. Make **Concept** a first-class, shareable object: contrastive examples in, vectors out. It is the unit of the network effect and the hinge of "one concept, two vectors" (embedding plus activation).
2. Treat **explanation and calibrated thresholds** as core, not polish. That is where you are counter-positioned against Semantik and engagement feeds.
3. Build the **evaluation harness on day 1–2**, not at the end. It is the process power and also the CV evidence.
4. Don't claim novelty for `mean(pos) - mean(neg)`. Semantik's CONTRAST already does it. Claim the *combination*: weighted multi-concept steering, explanation, measured distributed routing, and activation-steered briefings.
5. Defer anything moat-shaped that needs users (concept marketplace, social features) past Sunday. The MVP only needs Concepts to be *exportable and importable* as files.
