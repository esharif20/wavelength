"""In-memory stand-ins for the tailoring consumer's dependencies."""
import hashlib
import math
import re

import cvparse
from deps import LatexError
import tailoring
from llm import LLMError


class MemStore:
    def __init__(self):
        self.docs: dict[str, dict] = {}
        self.calls: dict[str, int] = {}
        self.months: dict[str, dict] = {}

    def get_profile(self, uid):
        return self.docs.get("profiles/" + uid)

    def get_tailoring(self, doc_id):
        return self.docs.get("tailorings/" + doc_id)

    def get_evidence(self, uid):
        return dict((self.docs.get("profile_evidence/" + uid) or {}).get("answers") or {})

    def put_tailoring(self, uid, doc_id, data):
        p = self.get_profile(uid)
        if p is None or p.get("status") == "deleting":
            return False
        from deps import COVER_FIELDS
        old = self.docs.get("tailorings/" + doc_id) or {}
        self.docs["tailorings/" + doc_id] = {**{k: v for k, v in old.items() if k.startswith(COVER_FIELDS)}, **data}
        return True

    def merge_tailoring(self, uid, doc_id, fields):
        p = self.get_profile(uid)
        if p is None or p.get("status") == "deleting":
            return False
        doc = self.docs.setdefault("tailorings/" + doc_id, {})
        for k, v in fields.items():  # Firestore's merge=True merges nested maps key by key
            doc[k] = {**doc[k], **v} if isinstance(v, dict) and isinstance(doc.get(k), dict) else v
        return True

    def update_bullets(self, uid, doc_id, fn):
        p = self.get_profile(uid)
        doc = self.docs.get("tailorings/" + doc_id)
        if p is None or p.get("status") == "deleting" or doc is None:
            return None
        doc["bullets"] = fn([dict(b) for b in doc.get("bullets") or []])
        return doc["bullets"]

    def claim_tailoring(self, uid, doc_id, data, now, lease):
        from deps import live_lease, next_attempt
        p = self.get_profile(uid)
        if p is None or p.get("status") == "deleting":
            return "no_profile"
        prev = self.get_tailoring(doc_id)
        if live_lease(prev, data, now):
            return "leased"
        from deps import COVER_FIELDS
        keep = {k: v for k, v in (prev or {}).items() if k.startswith(COVER_FIELDS)}
        self.docs["tailorings/" + doc_id] = {**keep, **data, "lease_until": now + lease,
                                             "attempts": next_attempt(prev, data)}
        return "ok"

    def set_application_state(self, doc_id, from_states, to):
        a = self.docs.get("applications/" + doc_id)
        if a and a.get("state") in from_states:
            a["state"] = to

    def calls_today(self, day_key):
        return self.calls.get(day_key, 0)

    def get_research(self, key):
        return self.docs.get("company_research/" + key)

    def put_research(self, key, data):
        self.docs["company_research/" + key] = dict(data)

    def take_letter(self, day_key, cap):
        if self.calls.get(day_key, 0) >= cap:
            return False
        self.calls[day_key] = self.calls.get(day_key, 0) + 1
        return True

    def give_back_letter(self, day_key):
        if self.calls.get(day_key, 0) > 0:
            self.calls[day_key] -= 1

    def reserve(self, day_key, cap, month_key, worst, ceiling, call_id):
        m = self.months.get(month_key, {"micro_usd": 0, "pending": {}})
        if day_key is not None and self.calls.get(day_key, 0) >= cap:
            return "daily"
        if m["micro_usd"] + worst > ceiling:
            return "month"
        if day_key is not None:
            self.calls[day_key] = self.calls.get(day_key, 0) + 1
        self.months[month_key] = {"micro_usd": m["micro_usd"] + worst,
                                  "pending": {**m["pending"], call_id: worst}}
        return "ok"

    def settle(self, month_key, call_id, actual):
        m = self.months.get(month_key)
        if not m or call_id not in m["pending"]:
            return
        worst = m["pending"].pop(call_id)
        m["micro_usd"] += actual - worst


class MemBlob:
    def __init__(self):
        self.objs: dict[str, bytes] = {}

    def get(self, key):
        return self.objs.get(key)


class BagEmbedder:
    """Bag of words hashed into 64 dims: texts sharing words are close."""

    def embed(self, texts):
        out = []
        for t in texts:
            v = [0.0] * 64
            for w in re.findall(r"[a-z0-9+#]+", t.lower()):
                v[int(hashlib.md5(w.encode()).hexdigest(), 16) % 64] += 1
            n = math.sqrt(sum(x * x for x in v)) or 1
            out.append([x / n for x in v])
        return out


class FakeLatex:
    """One line per WIDTH characters of each \\wlbullet's text; always one page."""
    WIDTH = 100

    def __init__(self):
        self.measured: list[str] = []
        self.compiled: list[str] = []

    def _pdflatex(self, tex):
        # Like pdflatex's default UTF-8 input: Latin-1 letters, quotes and dashes are fine;
        # a symbol such as U+223C stops the run.
        bad = [c for c in tex if ord(c) > 0x2000 and c not in "\u2013\u2014\u2018\u2019\u201c\u201d\u2026"]
        if bad:
            raise LatexError("compile_failed")

    def measure(self, tex, bullet_ids):
        self._pdflatex(tex)
        self.measured.append(tex)
        close, _ = cvparse.brace_pass(tex)
        lines = {}
        for m in re.finditer(r"\\wlbullet\{([0-9a-f]+)\}\{", tex):
            a = m.end() - 1
            text = cvparse.to_text(tex[a + 1:close[a]])
            lines[m.group(1)] = max(1, math.ceil(len(text) / self.WIDTH))
        return {"pages": 1, "lines": {k: v for k, v in lines.items() if k in bullet_ids}, "overflow": False}

    def compile(self, tex):
        self._pdflatex(tex)
        self.compiled.append(tex)
        return b"%PDF-1.5 fake"


def stand_in_guard(source, rewrite, job_text):
    """Until the JR-9a guard lands: any number or capitalised word not in the source fails."""
    src = set(re.findall(r"[\w$%]+", source))
    new = [t for t in re.findall(r"[\w$%]+", rewrite)
           if t not in src and (any(c.isdigit() for c in t) or t[:1].isupper())]
    return {"ok": not new, "new_tokens": new, "reasons": ["new_token"] if new else []}


class ScriptedLLM:
    """Answers each of the consumer's three prompts. By default every step repeats the original
    (always truthful); tests set steps, failing claim keys, and shortened texts."""
    model = "fake-flash"

    def __init__(self):
        self.steps: dict[str, list[dict]] = {}
        self.fail_claims: set[str] = set()
        self.short: dict[str, str] = {}
        self.calls: list[str] = []
        self.error: Exception | None = None
        self.claim_reply = None

    def json(self, prompt, schema, system=""):
        import json as j
        if self.error:
            raise self.error
        data = j.loads(prompt.split("\n", 1)[1])
        if system == tailoring.LADDER_SYSTEM:
            self.calls.append("ladder")
            self.last_ladder_prompt = prompt
            return {"bullets": [{"id": b["id"], "steps": self.steps.get(b["id"]) or [
                {"text": b["text"], "why": "same", "adds_facts": False, "addresses": b["matches_requirements"]}
            ] * 4} for b in data["bullets"]]}
        if system == tailoring.CLAIM_SYSTEM:
            self.calls.append("claims")
            if self.claim_reply is not None:
                return self.claim_reply(data)
            return {"checks": [{"key": p["key"], "supported": p["key"] not in self.fail_claims,
                                "unsupported": ["x"] if p["key"] in self.fail_claims else []} for p in data]}
        if system == tailoring.SHORTEN_SYSTEM:
            self.calls.append("shorten")
            return {"items": [{"key": i["key"], "text": self.short.get(i["key"], i["text"][:i["max_chars"]])}
                              for i in data]}
        raise LLMError("unexpected prompt")
