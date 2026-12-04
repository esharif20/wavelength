# Resizable panes (owner, 2026-12-04)

The owner says the screens are "pretty cool but hard to read". They want to resize the boxes "like different windows, panes, where you can control the size". The same goes for the Live dock (Radar and Pipeline), which they like.

## Do
- Add splitters in the shell only: between the bench columns (list | stage | details) and between the bench and the bottom dock (Live dock on Jobs, Market on Search).
  - Views stay untouched. MarketDock lives in SearchView.tsx, which lane search owns.
- Dragging writes a CSS variable on the bench (grid-template columns and rows), never React state, so it keeps 60 FPS at 6x CPU.
  - The spider, radar and pipeline re-measure once, at drag end. Use a ResizeObserver if they already have one.
- Behaviour:
  - Sizes persist in localStorage, per view.
  - Double-click a splitter to reset it.
  - Splitters are focusable, and arrow keys move them 16 px (role="separator" with aria-valuenow).
  - Each pane has a minimum size, so nothing collapses to unreadable.
  - No splitters at mobile widths, where the layout stays stacked.
- Default heights: the Market strip on Search currently clips its chip rows. Set the default dock height so a family card shows its title, sparkline, "over your bar" line and two chip rows without dragging.
- Look: a 1 px line that brightens on hover and drag, with the col-resize or row-resize cursor. No new text.

## Constraints
- Files:
  - web/src/components/shell/**;
  - the bench and dock CSS (find where .bench, a-list, a-stage, a-details and the dock rows are defined);
  - a new hook in web/src/lib/ if needed;
  - tests in web/src/test/.
- Do not edit SearchView.tsx, InboxView.tsx or the cover files. Lanes search and jobs own them. If a view needs a class hook, report it.
- Verify:
  - `cd web && npx vitest run` on your tests, plus the shell and jobs tests;
  - Playwright shots under .tsf/review/panes/ in sample mode at 1440 px, 1920 px, 2560 px and 390 px, showing default and dragged states;
  - a 6x-CPU drag trace with no frame over 16.7 ms.
- Commit on lane/panes, and end with `lane panes ready <sha>: ready.sh PASS` or a blocked line.
