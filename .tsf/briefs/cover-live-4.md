# Cover live check after 51205f5 (Lead, 2026-12-07 00:25Z)

`web/qa/cover-improve-live.mjs` (NEXT=3) was run on the e2e account (fictional) against live 51205f5.
- Log: `.tsf/review/cover-improve/live-1207.log`.
- Shots: `.tsf/review/cover-improve/live/`.
- It FAILED: W1 count, W1 pins, double-click boxes, W4 ad axis in the menu and first.

Part of the failure is the script. It predates CF-2 C and CF-3: a saved letter now opens with the knob at the body start and the body hidden, and nothing plays. Part of it is real.

## Fix
1. **The toolbar overlaps the requirement map (real, visible in `1-requirement-pins.png` at 1440).** The CF-3 H toolbar row (Rewrite / Lock / Swap evidence / Versions) is drawn over the map's first rows ("Swap evidence" sits on "Confident in Python"). The toolbar row must sit in the letter column, or the map must start below it. Add a Playwright check that no toolbar rect intersects a map rect, at 1280, 1440 and 1512.
2. **The fan lacks the job axis on live (`3-menu-from-the-ad.png`).**
   - It showed tone, warmth, confidence, specificity and pace, but no "emphasis · from the ad".
   - The page did have 2 backed job axes, and the third lookahead returned `emphasis/job` first.
   - In the CF-3 refused-mode QA the job axis was present. Find why live dropped it, for example the fan opening before `/cover/axes` returns, or the fallback built without axes.
   - Job axes must always lead the fan once known, and a fan opened earlier must refresh. Write a failing test first.
3. **Bring the live script up to date with the user-driven flow.**
   - Drag the knob forward to write the saved letter on, then rest.
   - Use the knob drag instead of the removed keys. The End and ArrowLeft keys did nothing; check whether upstream has keyboard scrub. If it does, keep ours working; if not, drop it from the script.
   - Then run the W1 count and pins, the double-click boxes, W2, W4 and W3 as before.
   - The count "Covers N of M" was missing on the live page. Find out whether that is because the body was hidden (expected) or a real bug.
4. **Re-run live, once.** Command: `cd web && WL_E2E_PASSWORD="$(gcloud secrets versions access latest --secret wl-e2e-password --project demo1-ff0f7)" NEXT=3 node qa/cover-improve-live.mjs`. Live runs cost about 1–3p each; do at most 3. Commit the log and shots.

## Rules
- The e2e account only.
- Never print the password.
- Fictional fixtures.
- Verify: `make test-web`, `qa/cover-feel.mjs` (normal and REFUSE=1) and the live script PASS.
