#!/usr/bin/env python3
"""Rebuild field_centroids.json from a day's pack (jobs/vectors/DAY.pack.json.gz).

  python3 build_centroids.py PACK.json.gz

Each field's centroid is the normalised mean of the vectors of the jobs the title rules (jobclass.Field) already decided.
The title rules are the seed labels; the centroids then place the jobs those rules left undecided. MARGIN is the
cosine gap between the best and the second-best field that must hold before a field is assigned: at 0.04 the centroids
agree with the title rules on 98% of the jobs they cover and cover 28% of the undecided ones (pack of 2026-12-04).
"""
import base64, gzip, json, sys
import numpy as np

MARGIN = 0.04
FIELDS = ["software", "data", "ml", "security", "infra", "other_engineering", "non_tech"]

jobs = [j for j in json.load(gzip.open(sys.argv[1]))["jobs"] if j.get("v")]
V = np.array([np.frombuffer(base64.b64decode(j["v"]), dtype="<f4") for j in jobs])
V /= np.linalg.norm(V, axis=1, keepdims=True)
F = np.array([j["attrs"].get("field", "") for j in jobs])
cent = {}
for f in FIELDS:
    c = V[F == f].mean(0)
    cent[f] = [round(float(x), 5) for x in c / np.linalg.norm(c)]
json.dump({"dim": V.shape[1], "margin": MARGIN, "centroids": cent}, open("field_centroids.json", "w"), separators=(",", ":"))
