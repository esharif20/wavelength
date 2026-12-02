"""Builds the frozen snapshot: snapshot/events.jsonl, vectors.f32, vectors.ids.json.

  cd lab && uv run python snapshot.py --days 30            # full rebuild (network)
  cd lab && uv run python snapshot.py --days 3 --out ../snapshot   # 3-day slice

Sources: arXiv cs.LG/cs.CL/cs.DC (API, one request per 3 s), Hacker News stories
(Algolia), GitHub releases of lab/repos.txt (GITHUB_TOKEN optional).
Row i of vectors.f32 is the vector of line i of events.jsonl; vectors.ids.json is
[{"event_id","content_hash"}, ...] in the same order.
"""
import argparse
import hashlib
import json
import os
import re
import time
import xml.etree.ElementTree as ET
from datetime import datetime, timedelta, timezone
from pathlib import Path

import httpx
import numpy as np

HERE = Path(__file__).resolve().parent
MAX_TEXT = 2000
ARXIV_CATS = ["cs.LG", "cs.CL", "cs.DC"]
ARXIV_DELAY_S = 3.0
UA = {"User-Agent": "wavelength-lab/0.1 (research snapshot builder)"}


def event_id(source: str, source_id: str) -> str:
    return hashlib.sha256(f"{source}:{source_id}".encode()).hexdigest()[:16]


def content_hash(title: str, text: str) -> str:
    return hashlib.sha256((title + "\n" + text).encode()).hexdigest()


def clean(s: str) -> str:
    return re.sub(r"\s+", " ", s or "").strip()


def make_event(source: str, source_id: str, url: str, title: str, text: str, published_at: str) -> dict:
    title, text = clean(title), clean(text)[:MAX_TEXT]
    return {
        "event_id": event_id(source, source_id), "source": source, "source_id": source_id,
        "url": url, "title": title, "text": text, "published_at": published_at,
        "content_hash": content_hash(title, text), "trace": {},
    }


# ---------- parsers (pure) ----------
ATOM = {"a": "http://www.w3.org/2005/Atom"}


def parse_arxiv(xml_text: str) -> list[dict]:
    out = []
    for e in ET.fromstring(xml_text).findall("a:entry", ATOM):
        url = e.findtext("a:id", "", ATOM)
        sid = re.sub(r"v\d+$", "", url.rsplit("/abs/", 1)[-1])
        out.append(make_event("arxiv", sid, f"https://arxiv.org/abs/{sid}",
                              e.findtext("a:title", "", ATOM), e.findtext("a:summary", "", ATOM),
                              e.findtext("a:published", "", ATOM)))
    return out


def parse_hn(hits: list[dict]) -> list[dict]:
    out = []
    for h in hits:
        if not h.get("title") or not h.get("objectID"):
            continue
        oid = h["objectID"]
        # Link posts have no body; the story text (Ask/Show HN) is used when present.
        text = re.sub(r"<[^>]+>", " ", h.get("story_text") or "")
        url = h.get("url") or f"https://news.ycombinator.com/item?id={oid}"
        out.append(make_event("hn", oid, url, h["title"], text, h["created_at"].replace(".000Z", "Z")))
    return out


def parse_github_releases(repo: str, releases: list[dict]) -> list[dict]:
    out = []
    for r in releases:
        if r.get("draft") or not r.get("published_at"):
            continue
        name = r.get("name") or r.get("tag_name")
        out.append(make_event("github", f"{repo}@{r['tag_name']}", r["html_url"],
                              f"{repo} {name}", r.get("body") or "", r["published_at"]))
    return out


# ---------- fetchers ----------
def fetch_arxiv(client: httpx.Client, since: datetime, log=print) -> list[dict]:
    events, page = [], 200
    for cat in ARXIV_CATS:
        start = 0
        while True:
            r = client.get("https://export.arxiv.org/api/query", params={
                "search_query": f"cat:{cat}", "sortBy": "submittedDate", "sortOrder": "descending",
                "start": start, "max_results": page})
            r.raise_for_status()
            got = parse_arxiv(r.text)
            time.sleep(ARXIV_DELAY_S)
            events += [e for e in got if parse_ts(e["published_at"]) >= since]
            log(f"arxiv {cat} start={start} got={len(got)} kept_total={len(events)}")
            if not got or parse_ts(got[-1]["published_at"]) < since:
                break
            start += page
    return events


def fetch_hn(client: httpx.Client, since: datetime, min_points: int = 20, log=print) -> list[dict]:
    """Top and Show HN stories: stories with at least min_points, so the set is the ones that reached the front."""
    hits, ts = [], int(since.timestamp())
    for tag in ("story", "show_hn"):
        page = 0
        while True:
            r = client.get("https://hn.algolia.com/api/v1/search_by_date", params={
                "tags": tag, "numericFilters": f"created_at_i>{ts},points>={min_points}",
                "hitsPerPage": 1000, "page": page})
            r.raise_for_status()
            j = r.json()
            hits += j["hits"]
            log(f"hn {tag} page={page} hits={len(j['hits'])}")
            page += 1
            if page >= j["nbPages"]:
                break
    return parse_hn(hits)


def fetch_github(client: httpx.Client, repos: list[str], since: datetime, log=print) -> list[dict]:
    headers = dict(UA)
    if os.environ.get("GITHUB_TOKEN"):
        headers["Authorization"] = f"Bearer {os.environ['GITHUB_TOKEN']}"
    events = []
    for repo in repos:
        r = client.get(f"https://api.github.com/repos/{repo}/releases", params={"per_page": 30}, headers=headers)
        if r.status_code == 404:
            log(f"github {repo}: not found, skipped")
            continue
        if r.status_code in (403, 429):
            log(f"github rate limited at {repo}; set GITHUB_TOKEN. Stopping with {len(events)} events")
            break
        r.raise_for_status()
        got = [e for e in parse_github_releases(repo, r.json()) if parse_ts(e["published_at"]) >= since]
        events += got
        log(f"github {repo}: {len(got)}")
    return events


def parse_ts(s: str) -> datetime:
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


# ---------- assembly ----------
def dedupe_sort(events: list[dict]) -> list[dict]:
    seen, out = set(), []
    for e in sorted(events, key=lambda e: (parse_ts(e["published_at"]), e["event_id"])):
        if e["event_id"] in seen or e["content_hash"] in seen:
            continue
        seen.update((e["event_id"], e["content_hash"]))
        out.append(e)
    return out


def write_snapshot(events: list[dict], vectors: np.ndarray, out: Path) -> None:
    assert len(events) == len(vectors)
    out.mkdir(parents=True, exist_ok=True)
    with open(out / "events.jsonl", "w") as f:
        for e in events:
            f.write(json.dumps(e, ensure_ascii=False) + "\n")
    vectors.astype("<f4").tofile(out / "vectors.f32")
    (out / "vectors.ids.json").write_text(json.dumps(
        [{"event_id": e["event_id"], "content_hash": e["content_hash"]} for e in events]))


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--days", type=int, default=30)
    ap.add_argument("--out", type=Path, default=HERE.parent / "snapshot")
    ap.add_argument("--until", help="end of window, RFC3339 (default now)")
    ap.add_argument("--skip", default="", help="comma list of arxiv,hn,github to skip")
    args = ap.parse_args()
    until = parse_ts(args.until) if args.until else datetime.now(timezone.utc)
    since = until - timedelta(days=args.days)
    skip = set(args.skip.split(","))
    repos = [l.strip() for l in (HERE / "repos.txt").read_text().splitlines() if l.strip()]
    events = []
    with httpx.Client(timeout=60, headers=UA, follow_redirects=True) as c:
        if "arxiv" not in skip:
            events += fetch_arxiv(c, since)
        if "hn" not in skip:
            events += fetch_hn(c, since)
        if "github" not in skip:
            events += fetch_github(c, repos, since)
    events = [e for e in events if parse_ts(e["published_at"]) <= until]
    events = dedupe_sort(events)
    from embedder_model import encode
    vecs = encode([e["title"] + "\n" + e["text"] for e in events], batch_size=64)
    write_snapshot(events, vecs, args.out)
    by = {}
    for e in events:
        by[e["source"]] = by.get(e["source"], 0) + 1
    print(f"wrote {len(events)} events {by} from {since:%Y-%m-%d} to {until:%Y-%m-%d} to {args.out}")


if __name__ == "__main__":
    main()
