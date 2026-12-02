# Lossless bounded pruning check (bge-small-en-v1.5)

**Verdict**
1. No: lossless bounded pruning skipped essentially nothing on real bge-small embeddings. Skip was 0.0% of partitions at every P in {4,8,16,32} and every t tested (about 0.5%, 2% and 5% median match rate).
2. Cause: partition radii are 25-49 degrees (median about 35-45), but the thresholds are only t = 0.66-0.74 (about 42-49 degrees). An event must be more than about r + 46 degrees from a centroid to prune that partition, and bge-small events are almost never that far from every sub-cluster centroid.
3. Sub-balls (m = 2, 4 per partition) help only at the smallest scale: the best case was 128 balls (P=32, m=4) at the 0.5% rate, which skipped 4.5% of balls and 1.4% of subscriptions. Everything with 64 balls or fewer skipped at most 1.2% of balls (0.5% of subscriptions), mostly 0.0-0.4%.
4. Per-subscription thresholds (t + U(-0.04, 0.04)) make it worse: the partition minimum threshold only drops, and skip stayed at 0.0%.
5. The pruned result equalled the brute-force exact match set in every configuration (check column OK throughout), so the maths and code agree. The bound is correct but loose here.
6. Lossy nearest-k routing is the only thing that saves work, and it loses matches: at 2% match and P=16, k=2 queries 12.5% of partitions but recovers only 70.8% of matches, and 94.6% of events miss at least one. Routing arithmetic takes about 6-7 us per event against about 100 us for brute force over 3000 subscriptions, but the full pruned pipeline was slower than brute force (133-206 us) because it prunes nothing and adds per-partition overhead.

Script: `/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/pruning/run.py` (fetch: `.../pruning/fetch.py`; topic list: `.../pruning/topics.py`; raw data: `.../pruning/data/arxiv.json`, `hn.json`, `subs_text.json`; full tables: `.../pruning/tables.md`). Run with `.venv/bin/python -I run.py <pruning dir>`.

## Setup
- Model BAAI/bge-small-en-v1.5, normalised, 384-d.
- Events: 1050 arXiv title+abstract texts (150 newest each from cs.LG, cs.CL, cs.DC, cs.CV, cs.CR, q-bio.*, astro-ph.*) plus 300 newest HN titles from the Algolia API. The "all events" column pools 1350 events, and "arXiv" is the 1050 alone. t was calibrated on the pooled set.
- Subscriptions: 3000 synthetic "I want to follow X, especially Y" strings from 156 topic phrases in 9 groups (ML, systems, security, bio, astro, hardware, web, finance, misc). X is drawn Zipf(1) over shuffled topics; Y is from the same group 70% of the time. The steered set is each base embedding plus 0.3 times a unit embedding of a random topic from a different group, renormalised.
- Clustering: own spherical k-means (k-means++ init, 5 restarts, 40 iterations). Radius is the exact max angle over members. Prune iff cos(max(0, a - r)) < min member threshold.
- Exactness check: scan only unpruned partitions and compare the result to brute force, for every event.

### Thresholds / match rates

| subs | target median match | t | median matches/event (of 3000) |
|---|---|---|---|
| base | 0.5% | 0.7173 | 16 |
| base | 2.0% | 0.6872 | 60 |
| base | 5.0% | 0.6593 | 150 |
| steered | 0.5% | 0.7408 | 15 |
| steered | 2.0% | 0.7154 | 60 |
| steered | 5.0% | 0.6936 | 150 |

### Bounded (lossless) pruning, flat partitions (m=1). skip = fraction of partitions skipped per event; subs-skipped = fraction of subscriptions not scanned. Exact-equality check passed for all rows marked OK.

| subs | match% | P | check | skip% all events | skip% arXiv-only | p10..p90 per-event skip (arXiv) | subs-skipped% (arXiv) | events with 0 skip (arXiv) | radius deg min/med/max |
|---|---|---|---|---|---|---|---|---|---|
| base | 0.5 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/45/49 |
| base | 0.5 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/44/47 |
| base | 0.5 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 31/40/44 |
| base | 0.5 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/38/45 |
| base | 2.0 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/45/49 |
| base | 2.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/44/47 |
| base | 2.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 31/40/44 |
| base | 2.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/38/45 |
| base | 5.0 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/45/49 |
| base | 5.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/44/47 |
| base | 5.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 31/40/44 |
| base | 5.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/38/45 |
| base+varyT | 2.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 43/44/47 |
| base+varyT | 2.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 31/40/44 |
| base+varyT | 2.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/38/45 |
| steered | 0.5 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/39/40 |
| steered | 0.5 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/38/39 |
| steered | 0.5 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/35/38 |
| steered | 0.5 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 25/32/38 |
| steered | 2.0 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/39/40 |
| steered | 2.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/38/39 |
| steered | 2.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/35/38 |
| steered | 2.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 25/32/38 |
| steered | 5.0 | 4 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/39/40 |
| steered | 5.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/38/39 |
| steered | 5.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/35/38 |
| steered | 5.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 25/32/38 |
| steered+varyT | 2.0 | 8 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 35/38/39 |
| steered+varyT | 2.0 | 16 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 28/35/38 |
| steered+varyT | 2.0 | 32 | OK | 0.0 | 0.0 | 0..0 | 0.0 | 100% | 25/32/38 |

### Sub-balls (each partition split into m balls; bound applied per ball). skip = fraction of balls skipped; subs-skipped = fraction of subscriptions not scanned (arXiv events).

| subs | match% | P | m | check | balls | ball skip% (arXiv) | subs-skipped% (arXiv) | flat subs-skipped% | radius deg median/max |
|---|---|---|---|---|---|---|---|---|---|
| base | 0.5 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 43/47 |
| base | 0.5 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/46 |
| base | 0.5 | 8 | 2 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/44 |
| base | 0.5 | 8 | 4 | OK | 32 | 0.0 | 0.0 | 0.0 | 39/45 |
| base | 0.5 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 38/42 |
| base | 0.5 | 16 | 4 | OK | 64 | 1.2 | 0.5 | 0.0 | 34/42 |
| base | 0.5 | 32 | 2 | OK | 64 | 0.6 | 0.4 | 0.0 | 35/45 |
| base | 0.5 | 32 | 4 | OK | 128 | 4.5 | 1.4 | 0.0 | 30/42 |
| base | 2.0 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 43/47 |
| base | 2.0 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/46 |
| base | 2.0 | 8 | 2 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/44 |
| base | 2.0 | 8 | 4 | OK | 32 | 0.0 | 0.0 | 0.0 | 39/45 |
| base | 2.0 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 38/42 |
| base | 2.0 | 16 | 4 | OK | 64 | 0.4 | 0.2 | 0.0 | 34/42 |
| base | 2.0 | 32 | 2 | OK | 64 | 0.2 | 0.1 | 0.0 | 35/45 |
| base | 2.0 | 32 | 4 | OK | 128 | 2.7 | 0.5 | 0.0 | 30/42 |
| base | 5.0 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 43/47 |
| base | 5.0 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/46 |
| base | 5.0 | 8 | 2 | OK | 16 | 0.0 | 0.0 | 0.0 | 41/44 |
| base | 5.0 | 8 | 4 | OK | 32 | 0.0 | 0.0 | 0.0 | 39/45 |
| base | 5.0 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 38/42 |
| base | 5.0 | 16 | 4 | OK | 64 | 0.1 | 0.0 | 0.0 | 34/42 |
| base | 5.0 | 32 | 2 | OK | 64 | 0.0 | 0.0 | 0.0 | 35/45 |
| base | 5.0 | 32 | 4 | OK | 128 | 1.8 | 0.2 | 0.0 | 30/42 |
| steered | 0.5 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 37/40 |
| steered | 0.5 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 36/39 |
| steered | 0.5 | 8 | 2 | OK | 16 | 0.1 | 0.0 | 0.0 | 37/38 |
| steered | 0.5 | 8 | 4 | OK | 32 | 0.1 | 0.0 | 0.0 | 34/39 |
| steered | 0.5 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 33/38 |
| steered | 0.5 | 16 | 4 | OK | 64 | 0.1 | 0.0 | 0.0 | 31/37 |
| steered | 0.5 | 32 | 2 | OK | 64 | 0.0 | 0.0 | 0.0 | 30/37 |
| steered | 0.5 | 32 | 4 | OK | 128 | 2.9 | 0.8 | 0.0 | 27/35 |
| steered | 2.0 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 37/40 |
| steered | 2.0 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 36/39 |
| steered | 2.0 | 8 | 2 | OK | 16 | 0.0 | 0.0 | 0.0 | 37/38 |
| steered | 2.0 | 8 | 4 | OK | 32 | 0.0 | 0.0 | 0.0 | 34/39 |
| steered | 2.0 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 33/38 |
| steered | 2.0 | 16 | 4 | OK | 64 | 0.0 | 0.0 | 0.0 | 31/37 |
| steered | 2.0 | 32 | 2 | OK | 64 | 0.0 | 0.0 | 0.0 | 30/37 |
| steered | 2.0 | 32 | 4 | OK | 128 | 1.8 | 0.3 | 0.0 | 27/35 |
| steered | 5.0 | 4 | 2 | OK | 8 | 0.0 | 0.0 | 0.0 | 37/40 |
| steered | 5.0 | 4 | 4 | OK | 16 | 0.0 | 0.0 | 0.0 | 36/39 |
| steered | 5.0 | 8 | 2 | OK | 16 | 0.0 | 0.0 | 0.0 | 37/38 |
| steered | 5.0 | 8 | 4 | OK | 32 | 0.0 | 0.0 | 0.0 | 34/39 |
| steered | 5.0 | 16 | 2 | OK | 32 | 0.0 | 0.0 | 0.0 | 33/38 |
| steered | 5.0 | 16 | 4 | OK | 64 | 0.0 | 0.0 | 0.0 | 31/37 |
| steered | 5.0 | 32 | 2 | OK | 64 | 0.0 | 0.0 | 0.0 | 30/37 |
| steered | 5.0 | 32 | 4 | OK | 128 | 1.1 | 0.2 | 0.0 | 27/35 |

### Per-subscription thresholds (t + U(-0.04,0.04)), flat

| subs | P | median matches | check | partition skip% (arXiv) | subs-skipped% (arXiv) |
|---|---|---|---|---|---|
| base+varyT | 8 | 75 | OK | 0.0 | 0.0 |
| base+varyT | 16 | 75 | OK | 0.0 | 0.0 |
| base+varyT | 32 | 75 | OK | 0.0 | 0.0 |
| steered+varyT | 8 | 84 | OK | 0.0 | 0.0 |
| steered+varyT | 16 | 84 | OK | 0.0 | 0.0 |
| steered+varyT | 32 | 84 | OK | 0.0 | 0.0 |

### Nearest-k routing (flat partitions; events with >=1 match). Fraction of partitions queried = k/P. micro-recall = matches found / all matches; macro = mean per-event recall; lossy = fraction of events missing >=1 match.

| subs | match% | P | k | queried% | micro recall | macro recall | events losing >=1 match | events with >=1 match |
|---|---|---|---|---|---|---|---|---|
| base | 0.5 | 4 | 1 | 25.0 | 0.849 | 0.813 | 69.2% | 82% |
| base | 0.5 | 4 | 2 | 50.0 | 0.954 | 0.948 | 40.7% | 82% |
| base | 0.5 | 4 | 3 | 75.0 | 0.989 | 0.991 | 13.1% | 82% |
| base | 0.5 | 8 | 1 | 12.5 | 0.794 | 0.787 | 75.9% | 82% |
| base | 0.5 | 8 | 2 | 25.0 | 0.924 | 0.928 | 53.3% | 82% |
| base | 0.5 | 8 | 3 | 37.5 | 0.960 | 0.962 | 40.5% | 82% |
| base | 0.5 | 16 | 1 | 6.2 | 0.613 | 0.617 | 88.2% | 82% |
| base | 0.5 | 16 | 2 | 12.5 | 0.797 | 0.798 | 76.6% | 82% |
| base | 0.5 | 16 | 3 | 18.8 | 0.878 | 0.873 | 67.4% | 82% |
| base | 0.5 | 32 | 1 | 3.1 | 0.446 | 0.471 | 93.6% | 82% |
| base | 0.5 | 32 | 2 | 6.2 | 0.689 | 0.690 | 83.4% | 82% |
| base | 0.5 | 32 | 3 | 9.4 | 0.791 | 0.777 | 78.9% | 82% |
| base | 2.0 | 4 | 1 | 25.0 | 0.797 | 0.770 | 91.5% | 89% |
| base | 2.0 | 4 | 2 | 50.0 | 0.929 | 0.925 | 77.0% | 89% |
| base | 2.0 | 4 | 3 | 75.0 | 0.985 | 0.986 | 38.4% | 89% |
| base | 2.0 | 8 | 1 | 12.5 | 0.714 | 0.725 | 93.9% | 89% |
| base | 2.0 | 8 | 2 | 25.0 | 0.874 | 0.884 | 85.8% | 89% |
| base | 2.0 | 8 | 3 | 37.5 | 0.933 | 0.935 | 78.2% | 89% |
| base | 2.0 | 16 | 1 | 6.2 | 0.523 | 0.556 | 96.5% | 89% |
| base | 2.0 | 16 | 2 | 12.5 | 0.708 | 0.728 | 94.6% | 89% |
| base | 2.0 | 16 | 3 | 18.8 | 0.804 | 0.816 | 91.6% | 89% |
| base | 2.0 | 32 | 1 | 3.1 | 0.332 | 0.384 | 97.5% | 89% |
| base | 2.0 | 32 | 2 | 6.2 | 0.557 | 0.599 | 95.7% | 89% |
| base | 2.0 | 32 | 3 | 9.4 | 0.676 | 0.703 | 95.0% | 89% |
| base | 5.0 | 4 | 1 | 25.0 | 0.733 | 0.722 | 96.4% | 93% |
| base | 5.0 | 4 | 2 | 50.0 | 0.897 | 0.899 | 91.1% | 93% |
| base | 5.0 | 4 | 3 | 75.0 | 0.976 | 0.977 | 68.1% | 93% |
| base | 5.0 | 8 | 1 | 12.5 | 0.609 | 0.646 | 98.0% | 93% |
| base | 5.0 | 8 | 2 | 25.0 | 0.801 | 0.824 | 96.3% | 93% |
| base | 5.0 | 8 | 3 | 37.5 | 0.890 | 0.897 | 94.4% | 93% |
| base | 5.0 | 16 | 1 | 6.2 | 0.426 | 0.473 | 98.5% | 93% |
| base | 5.0 | 16 | 2 | 12.5 | 0.598 | 0.644 | 97.8% | 93% |
| base | 5.0 | 16 | 3 | 18.8 | 0.700 | 0.738 | 97.1% | 93% |
| base | 5.0 | 32 | 1 | 3.1 | 0.241 | 0.300 | 98.4% | 93% |
| base | 5.0 | 32 | 2 | 6.2 | 0.426 | 0.495 | 97.7% | 93% |
| base | 5.0 | 32 | 3 | 9.4 | 0.544 | 0.606 | 97.4% | 93% |
| steered | 0.5 | 4 | 1 | 25.0 | 0.828 | 0.837 | 68.4% | 82% |
| steered | 0.5 | 4 | 2 | 50.0 | 0.957 | 0.965 | 42.6% | 82% |
| steered | 0.5 | 4 | 3 | 75.0 | 0.990 | 0.993 | 16.4% | 82% |
| steered | 0.5 | 8 | 1 | 12.5 | 0.736 | 0.764 | 75.2% | 82% |
| steered | 0.5 | 8 | 2 | 25.0 | 0.906 | 0.924 | 58.3% | 82% |
| steered | 0.5 | 8 | 3 | 37.5 | 0.951 | 0.961 | 47.1% | 82% |
| steered | 0.5 | 16 | 1 | 6.2 | 0.650 | 0.671 | 81.6% | 82% |
| steered | 0.5 | 16 | 2 | 12.5 | 0.795 | 0.817 | 72.6% | 82% |
| steered | 0.5 | 16 | 3 | 18.8 | 0.863 | 0.883 | 65.5% | 82% |
| steered | 0.5 | 32 | 1 | 3.1 | 0.469 | 0.512 | 91.9% | 82% |
| steered | 0.5 | 32 | 2 | 6.2 | 0.670 | 0.711 | 80.8% | 82% |
| steered | 0.5 | 32 | 3 | 9.4 | 0.759 | 0.794 | 75.8% | 82% |
| steered | 2.0 | 4 | 1 | 25.0 | 0.777 | 0.798 | 87.8% | 88% |
| steered | 2.0 | 4 | 2 | 50.0 | 0.935 | 0.947 | 71.9% | 88% |
| steered | 2.0 | 4 | 3 | 75.0 | 0.984 | 0.988 | 42.9% | 88% |
| steered | 2.0 | 8 | 1 | 12.5 | 0.655 | 0.707 | 91.5% | 88% |
| steered | 2.0 | 8 | 2 | 25.0 | 0.847 | 0.879 | 84.2% | 88% |
| steered | 2.0 | 8 | 3 | 37.5 | 0.918 | 0.933 | 77.6% | 88% |
| steered | 2.0 | 16 | 1 | 6.2 | 0.544 | 0.594 | 95.1% | 88% |
| steered | 2.0 | 16 | 2 | 12.5 | 0.692 | 0.737 | 92.5% | 88% |
| steered | 2.0 | 16 | 3 | 18.8 | 0.778 | 0.815 | 89.8% | 88% |
| steered | 2.0 | 32 | 1 | 3.1 | 0.349 | 0.418 | 97.4% | 88% |
| steered | 2.0 | 32 | 2 | 6.2 | 0.544 | 0.620 | 94.1% | 88% |
| steered | 2.0 | 32 | 3 | 9.4 | 0.644 | 0.712 | 91.9% | 88% |
| steered | 5.0 | 4 | 1 | 25.0 | 0.721 | 0.758 | 95.7% | 92% |
| steered | 5.0 | 4 | 2 | 50.0 | 0.911 | 0.930 | 87.5% | 92% |
| steered | 5.0 | 4 | 3 | 75.0 | 0.976 | 0.981 | 67.8% | 92% |
| steered | 5.0 | 8 | 1 | 12.5 | 0.565 | 0.636 | 96.5% | 92% |
| steered | 5.0 | 8 | 2 | 25.0 | 0.780 | 0.826 | 94.2% | 92% |
| steered | 5.0 | 8 | 3 | 37.5 | 0.876 | 0.901 | 91.6% | 92% |
| steered | 5.0 | 16 | 1 | 6.2 | 0.439 | 0.513 | 98.1% | 92% |
| steered | 5.0 | 16 | 2 | 12.5 | 0.587 | 0.655 | 96.9% | 92% |
| steered | 5.0 | 16 | 3 | 18.8 | 0.683 | 0.746 | 95.6% | 92% |
| steered | 5.0 | 32 | 1 | 3.1 | 0.257 | 0.331 | 98.8% | 92% |
| steered | 5.0 | 32 | 2 | 6.2 | 0.428 | 0.526 | 97.8% | 92% |
| steered | 5.0 | 32 | 3 | 9.4 | 0.529 | 0.623 | 96.8% | 92% |

### Partition size (base subs, 2% target, one run) -- sizes

- P=4: sizes [1050, 957, 550, 443]
- P=8: sizes [541, 468, 437, 425, 329, 320, 258, 222]
- P=16: sizes [486, 279, 271, 240, 221, 196, 193, 164, 155, 142, 133, 128, 127, 97, 91, 77]
- P=32: sizes [274, 246, 194, 163, 160, 146, 135, 127, 127, 102, 102, 101, 98, 95, 85, 82, 73, 69, 65, 61, 58, 58, 54, 49, 48, 39, 38, 38, 35, 30, 28, 20]

### Time per event (microseconds, numpy, single thread, base subs, N=3000, d=384)

| target | P | brute force (3000 dot + compare) | routing only (P centroid dots + arccos + bound) | routing + scan of unpruned partitions |
|---|---|---|---|---|
| 0.5% | 8 | 98.9 | 6.0 | 132.8 |
| 0.5% | 16 | 99.0 | 6.4 | 155.4 |
| 0.5% | 32 | 110.4 | 7.3 | 205.6 |
| 2.0% | 8 | 98.7 | 5.9 | 134.1 |
| 2.0% | 16 | 100.3 | 6.4 | 153.3 |
| 2.0% | 32 | 100.9 | 6.9 | 200.6 |
| 5.0% | 8 | 100.3 | 5.9 | 134.7 |
| 5.0% | 16 | 101.0 | 6.4 | 154.4 |
| 5.0% | 32 | 107.4 | 7.1 | 206.1 |
## Caveats
- Subscriptions are synthetic, template-based and about 156 topics. Real users with narrow, specific subscriptions would form tighter clusters, with smaller r. The radii here (35-45 degrees) are large partly because "X, especially Y" mixes two topics. I did not test tighter subscriptions.
- Only P up to 32 and N=3000 were tested. Larger P (more, smaller clusters) gives smaller radii and some skipping (4.5% of balls at 128 balls, 0.5% match rate), so the trend rises slowly with finer partitioning. That trend is small and I did not extrapolate it.
- Thresholds are global or global with jitter. I did not test thresholds high enough to give a match rate far below 0.5%. A higher t shrinks the cone and would increase pruning, but is outside the 0.5-5% range asked for.
- Subscription text and event style differ (short templates vs. abstracts), so absolute cosines (t of 0.66-0.74) reflect that mismatch. The qualitative gap between radius and threshold angle may differ for matched-style data.
- Timings are single-thread numpy on this Mac and exclude Python-loop-free batched alternatives. The "routing + scan" column uses a Python loop over unpruned partitions, so its overhead is inflated relative to a compiled implementation.
- k-means is single-seed per configuration, so there is no variance estimate.
