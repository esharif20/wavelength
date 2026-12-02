import hashlib
import json
from pathlib import Path

import numpy as np

import snapshot as S

ROOT = Path(__file__).resolve().parents[2]
ARXIV_XML = """<feed xmlns="http://www.w3.org/2005/Atom">
<entry><id>http://arxiv.org/abs/2612.01234v2</id><published>2026-12-01T10:00:00Z</published>
<title>A  Title
 with newline</title><summary>  Abstract   text. </summary></entry></feed>"""


def test_event_id_and_hash_follow_the_contract():
    assert S.event_id("hn", "42") == hashlib.sha256(b"hn:42").hexdigest()[:16]
    assert S.content_hash("t", "x") == hashlib.sha256(b"t\nx").hexdigest()


def test_parse_arxiv_strips_version_and_whitespace():
    [e] = S.parse_arxiv(ARXIV_XML)
    assert e["source_id"] == "2612.01234" and e["url"] == "https://arxiv.org/abs/2612.01234"
    assert e["title"] == "A Title with newline" and e["text"] == "Abstract text."
    assert e["event_id"] == S.event_id("arxiv", "2612.01234")


def test_parse_hn_uses_item_link_for_text_posts_and_skips_untitled():
    ev = S.parse_hn([
        {"objectID": "1", "title": "Show HN: x", "url": None, "story_text": "<p>hello</p>", "created_at": "2026-12-01T00:00:00.000Z"},
        {"objectID": "2", "title": None, "created_at": "2026-12-01T00:00:00.000Z"}])
    assert len(ev) == 1 and ev[0]["url"].endswith("item?id=1") and ev[0]["text"] == "hello"
    assert ev[0]["published_at"] == "2026-12-01T00:00:00Z"


def test_parse_github_skips_drafts_and_caps_text():
    ev = S.parse_github_releases("a/b", [
        {"tag_name": "v1", "name": "One", "html_url": "u", "body": "x" * 5000, "published_at": "2026-12-01T00:00:00Z"},
        {"tag_name": "v2", "draft": True, "html_url": "u", "published_at": "2026-12-01T00:00:00Z"}])
    assert len(ev) == 1 and len(ev[0]["text"]) == S.MAX_TEXT and ev[0]["title"] == "a/b One"


def test_dedupe_sort_orders_by_time_and_drops_duplicates():
    a = S.make_event("hn", "1", "u", "t", "x", "2026-12-02T00:00:00Z")
    b = S.make_event("hn", "2", "u", "s", "y", "2026-12-01T00:00:00Z")
    dup = dict(a)
    assert [e["source_id"] for e in S.dedupe_sort([a, b, dup])] == ["2", "1"]


def test_write_snapshot_row_order(tmp_path):
    evs = [S.make_event("hn", str(i), "u", f"t{i}", "x", "2026-12-01T00:00:00Z") for i in range(3)]
    vecs = np.arange(3 * 384, dtype=np.float32).reshape(3, 384)
    S.write_snapshot(evs, vecs, tmp_path)
    ids = json.loads((tmp_path / "vectors.ids.json").read_text())
    assert [i["event_id"] for i in ids] == [e["event_id"] for e in evs]
    assert np.array_equal(np.fromfile(tmp_path / "vectors.f32", dtype="<f4").reshape(-1, 384), vecs)


def test_committed_snapshot_is_consistent():
    """Checks whatever is committed in snapshot/: schema fields, row alignment, unit vectors, id and hash rules."""
    snap = ROOT / "snapshot"
    lines = (snap / "events.jsonl").read_text().splitlines()
    events = [json.loads(l) for l in lines]
    ids = json.loads((snap / "vectors.ids.json").read_text())
    vecs = np.fromfile(snap / "vectors.f32", dtype="<f4").reshape(-1, 384)
    assert len(events) == len(ids) == len(vecs) > 0
    assert np.allclose(np.linalg.norm(vecs, axis=1), 1, atol=1e-4)
    for e, i in zip(events, ids):
        assert e["event_id"] == i["event_id"] == S.event_id(e["source"], e["source_id"])
        assert e["content_hash"] == i["content_hash"] == S.content_hash(e["title"], e["text"])
        assert e["source"] in {"arxiv", "hn", "github"} and len(e["text"]) <= 2000
        assert e["title"] and e["url"].startswith("http")
    ts = [e["published_at"] for e in events]
    assert ts == sorted(ts, key=S.parse_ts)
    assert len({e["event_id"] for e in events}) == len(events)
