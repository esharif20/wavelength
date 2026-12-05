# Polish 09:00Z: two open gaps from the overnight summary
1. **Write note on an unkept pasted job does nothing** (live, e2e: the stage says "This job isn't kept yet" with Keep and Tailor, and pressing Write note made 0 cover calls in 90 s).
   - Fix: pressing Write note (or Tailor CV) on an unkept job keeps it first, in one step, with a sound and the same feedback as Keep, then opens the writer.
   - Or, if keeping must stay explicit, the button says "Keep & write note". No silent dead button.
   - Find the gate (web/src/components/jobs/*, the Write note handler and the stage).
   - Vitest that fails without the fix.
2. **Search "Everything" p50 380 ms live vs the ≤300 ms target** (Your rules 280 ms).
   - Live Server-Timing: collect 92, judge 53, server 291; network ~90.
   - Profile collect and judge in "Everything" mode (services/api/internal/search). Candidates:
     - pre-filter by role and level before judging;
     - cache per-job judge verdicts by IndexVersion;
     - avoid re-sorting 24k items.
   - Keep the eval unchanged: run the eval harness and confirm P@10 and nDCG don't drop.
   - TestSearchTimingLive before and after.

Files: web/src/components/jobs/** (the Write note/keep path only) and services/api/internal/search/**. make test-go test-web. Commit on lane/polish, run ~/.config/herdr-app/mods/orchestration/harness/lanes/ready.sh, then send "lane polish ready <sha>: ready.sh PASS" with numbers.
