# Layout around the three things Wavelength is (lane jobs, t1fq)

Owner 2026-12-04 01:45: the main thing of the whole project is
 (1) Spaceship-IDE real-time writing on Cerebras (cover note knobs, scrubber, focus),
 (2) the semantic pub/sub: jobs routed to you by meaning, steered by your dials,
 (3) the distributed system behind it, visible.
Today the 1512x982 shot (.tsf/review/responsive/after/1512x982-jobs.png) buries all three:
 - Cover note is the 4th tab of a job; the Spaceship writer is one of four equal tabs.
 - The Live dock (radar sweep, pipeline with per-hop ms) is collapsed behind SHOW at the bottom.
 - Role families live in the other mode (Research > Market).
 - A row of TRY links explains features in text.
One coherent re-layout (not patches) so the first screen IS the product:
 - The live pub/sub is visibly running on load: arrivals flow through the pipeline into your list in real time (existing radar/pipeline canvas, not new text). Not collapsed by default.
 - Steering is where the eye lands with the list: moving a dial re-routes the list live (exists; make it the obvious control).
 - The Spaceship writer is one click from any job and opens wide (the job's primary action), not a 4th tab; Tailor CV next to it.
 - Distributed emphasis without text: live counters/ms on the pipeline (events, route ms, hop ms) from real /activity data.
 - Drop the TRY row if the layout makes it unnecessary. Text must not grow.
Constraints: Cover components are lane mail's (t1g6 is mid-brief in them): you own placement/shell/Jobs layout; mount the writer, don't edit its internals; coordinate via me.
Acceptance:
 - from a cold load, each of the three is on screen or one click away (list which in the ready line);
 - nothing that answers in under ~0.5 s sits behind a button, tab or spinner;
 - responsive shots retaken at the same sizes into .tsf/review/identity/{before,after}/ (fictional data only, never the owner's account);
 - 60 FPS trace at 6x on heavy data per plan.md;
 - then I run a design-taste review.
Deploy run 47240278913 is already in progress, so landing normally is fine.
