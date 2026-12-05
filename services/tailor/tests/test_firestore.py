"""FirestoreStore against the emulator (FIRESTORE_EMULATOR_HOST); skipped without it."""
import os
import uuid

import pytest

pytestmark = pytest.mark.skipif(not os.environ.get("FIRESTORE_EMULATOR_HOST"), reason="no Firestore emulator")


@pytest.fixture
def fs():
    from google.cloud import firestore

    import deps
    return deps.FirestoreStore(firestore.Client(project="wavelength-local")), uuid.uuid4().hex[:8]


def test_no_tailoring_for_a_missing_or_deleting_profile(fs):
    s, uid = fs
    assert s.put_tailoring(uid, uid + "__e", {"status": "pending"}) is False
    s.db.collection("profiles").document(uid).set({"status": "deleting"})
    assert s.put_tailoring(uid, uid + "__e", {"status": "pending"}) is False
    s.db.collection("profiles").document(uid).set({"status": "ready"})
    assert s.put_tailoring(uid, uid + "__e", {"status": "pending"}) is True
    assert s.get_tailoring(uid + "__e") == {"status": "pending"}


def test_a_cv_tailoring_write_keeps_the_cover_fields(fs):
    s, uid = fs
    s.db.collection("profiles").document(uid).set({"status": "ready"})
    did = uid + "__e"
    assert s.merge_tailoring(uid, did, {"cover": {"text": "x"}, "cover_axes": {"version": 1, "themes": [{"vec": [0.1, 0.2]}]},
                                        "cover_checks": {"k": {"supported": True}}})
    assert s.put_tailoring(uid, did, {"status": "ready", "bullets": []})
    got = s.get_tailoring(did)
    assert got["status"] == "ready" and got["cover"] == {"text": "x"} and got["cover_axes"]["themes"][0]["vec"] == [0.1, 0.2]
    assert got["cover_checks"] == {"k": {"supported": True}}
    # The claim at a CV tailoring's start keeps them too.
    import datetime as dt
    now = dt.datetime.now(dt.timezone.utc)
    assert s.claim_tailoring(uid, did, {"status": "pending", "uid": uid}, now, dt.timedelta(minutes=5)) == "ok"
    got = s.get_tailoring(did)
    assert got["status"] == "pending" and got["cover"] == {"text": "x"} and got["cover_axes"]["themes"][0]["vec"] == [0.1, 0.2]


def test_daily_cap_counts_and_stops(fs):
    s, day = fs
    month = "m_" + day
    assert [s.reserve(day, 2, month, 1, 10**9, f"c{i}") for i in range(3)] == ["ok", "ok", "daily"]


def test_month_reserve_settle_and_ceiling(fs):
    s, key = fs
    day, month = "d_" + key, "gemini_month_" + key
    ref = s.db.collection("usage").document(month)
    assert s.reserve(day, 10, month, 5000, 9000, "c1") == "ok"
    assert ref.get().to_dict() == {"micro_usd": 5000, "pending": {"c1": 5000}}
    assert s.reserve(day, 10, month, 5000, 9000, "c2") == "month"  # 5000 reserved + 5000 > 9000
    s.settle(month, "c1", 1200)
    s.settle(month, "c1", 1200)  # retried: counted once
    assert ref.get().to_dict() == {"micro_usd": 1200, "pending": {}}
    assert s.reserve(day, 10, month, 5000, 9000, "c2") == "ok"
    assert s.db.collection("usage").document(day).get().to_dict() == {"calls": 2}


def test_application_state_moves_only_from_allowed_states(fs):
    s, uid = fs
    ref = s.db.collection("applications").document(uid + "__e")
    ref.set({"state": "applied"})
    s.set_application_state(uid + "__e", {"shortlist"}, "tailoring")
    assert ref.get().to_dict()["state"] == "applied"
    ref.set({"state": "shortlist"})
    s.set_application_state(uid + "__e", {"shortlist"}, "tailoring")
    assert ref.get().to_dict()["state"] == "tailoring"
    s.set_application_state(uid + "__missing", {"shortlist"}, "tailoring")
    assert not s.db.collection("applications").document(uid + "__missing").get().exists


def test_merge_tailoring_merges_nested_checks_and_respects_deleting(fs):
    s, uid = fs
    did = uid + "__e"
    s.db.collection("profiles").document(uid).set({"status": "ready"})
    s.db.collection("tailorings").document(did).set({"status": "ready", "bullets": [{"bullet_id": "b"}]})
    assert s.merge_tailoring(uid, did, {"cover_checks": {"k1": {"supported": True}}})
    assert s.merge_tailoring(uid, did, {"cover_checks": {"k2": {"supported": False}}})
    t = s.get_tailoring(did)
    assert set(t["cover_checks"]) == {"k1", "k2"} and t["bullets"] == [{"bullet_id": "b"}]
    s.db.collection("profiles").document(uid).set({"status": "deleting"})
    assert not s.merge_tailoring(uid, did, {"cover_checks": {"k3": {}}})


def test_claim_tailoring_lease(fs):
    import datetime as dt

    s, uid = fs
    did = uid + "__e"
    now = dt.datetime.now(dt.UTC)
    lease = dt.timedelta(seconds=300)
    data = {"status": "pending", "cv_hash": "c", "job_hash": "j"}
    assert s.claim_tailoring(uid, did, data, now, lease) == "no_profile"
    s.db.collection("profiles").document(uid).set({"status": "ready"})
    assert s.claim_tailoring(uid, did, data, now, lease) == "ok"
    assert s.claim_tailoring(uid, did, data, now + dt.timedelta(seconds=10), lease) == "leased"
    assert s.claim_tailoring(uid, did, {**data, "job_hash": "j2"}, now, lease) == "ok"  # new job text
    assert s.get_tailoring(did)["attempts"] == 1  # a different job starts a new count
    assert s.claim_tailoring(uid, did, {**data, "job_hash": "j2"}, now + 2 * lease, lease) == "ok"  # expired
    assert s.get_tailoring(did)["attempts"] == 2  # the same run, taken over: QA B3
