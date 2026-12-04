#!/usr/bin/env python3
"""Rebuild places.tsv, regions.tsv and countries.tsv from GeoNames (CC BY 4.0, https://www.geonames.org).

  curl -O https://download.geonames.org/export/dump/cities15000.zip && unzip cities15000.zip
  curl -O https://download.geonames.org/export/dump/admin1CodesASCII.txt
  curl -O https://download.geonames.org/export/dump/countryInfo.txt
  python3 build_gazetteer.py DIR   # DIR holds the three downloads

places.tsv:    (small towns named like English words are left out, see below) ascii name, ISO2, population, admin1 code, ASCII alternate names (| separated; cities over 100k only)
regions.tsv:   ISO2, admin1 code, ASCII name        (US states, Canadian provinces, German Länder ...)
countries.tsv: ISO2, ASCII name, ISO3
UK weighting: cities15000 is global, so UK towns under 15k are missing; aliases.tsv (hand-kept, tiny) holds the
abbreviations no gazetteer carries (NYC, SF).
"""
import re, sys, os

d = sys.argv[1]
fold = lambda s: s.strip()
# Three capitals are airport codes (SAO, BLR, XRE): not names anyone writes in a job ad.
ascii_ok = lambda s: bool(re.fullmatch(r"[A-Za-z .'\-]+", s)) and 2 <= len(s) <= 30 and not (len(s) == 3 and s.isupper())

# A small town named like an English word (Time, Mobile, Orange, Hamilton is not one) would read "Full-time" or
# "Remote Mobile" as a place. Towns under 300k whose name is a lower-case dictionary word are left out.
common = set()
for w in open("/usr/share/dict/words", encoding="utf-8", errors="ignore"):
    w = w.strip()
    if w.islower() and len(w) > 2:
        common.add(w)

with open(os.path.join(d, "cities15000.txt"), encoding="utf-8") as f, open("places.tsv", "w", encoding="utf-8") as out:
    rows = []
    for line in f:
        c = line.rstrip("\n").split("\t")
        name, asc, alts, cc, adm, pop = c[1], c[2], c[3], c[8], c[10], int(c[14] or 0)
        n = asc or name
        if n.lower() in common and n.islower() is False and pop < 300000 and " " not in n:
            continue
        al = []
        if pop >= 100000:
            al = [a for a in alts.split(",") if ascii_ok(a) and a.lower() != n.lower()][:8]
        rows.append((n, cc, pop, adm, "|".join(al)))
    rows.sort(key=lambda r: -r[2])
    for r in rows:
        out.write("\t".join(map(str, r)) + "\n")

with open(os.path.join(d, "admin1CodesASCII.txt"), encoding="utf-8") as f, open("regions.tsv", "w", encoding="utf-8") as out:
    for line in f:
        k, name, asc, _ = line.rstrip("\n").split("\t")
        cc, code = k.split(".", 1)
        out.write(f"{cc}\t{code}\t{asc or name}\n")

with open(os.path.join(d, "countryInfo.txt"), encoding="utf-8") as f, open("countries.tsv", "w", encoding="utf-8") as out:
    for line in f:
        if line.startswith("#"):
            continue
        c = line.rstrip("\n").split("\t")
        out.write(f"{c[0]}\t{c[4]}\t{c[1]}\n")
