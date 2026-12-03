"""In-memory stand-ins for the tailoring consumer's dependencies."""
import hashlib
import math
import re

import cvparse
import tailoring
from llm import LLMError


class MemStore:
    def __init__(self):
        self.docs: dict[str, dict] = {}
        self.calls: dict[str, int] = {}

    def get_profile(self, uid):
        return self.docs.get("profiles/" + uid)

    def get_tailoring(self, doc_id):
        return self.docs.get("tailorings/" + doc_id)

    def put_tailoring(self, uid, doc_id, data):
        p = self.get_profile(uid)
        if p is None or p.get("status") == "deleting":
            return False
        self.docs["tailorings/" + doc_id] = data
        return True

    def merge_tailoring(self, uid, doc_id, fields):
        p = self.get_profile(uid)
        if p is None or p.get("status") == "deleting":
            return False
        doc = self.docs.setdefault("tailorings/" + doc_id, {})
        for k, v in fields.items():  # Firestore's merge=True merges nested maps key by key
            doc[k] = {**doc[k], **v} if isinstance(v, dict) and isinstance(doc.get(k), dict) else v
        return True

    def set_application_state(self, doc_id, from_states, to):
        a = self.docs.get("applications/" + doc_id)
        if a and a.get("state") in from_states:
            a["state"] = to

    def take_call(self, day, cap):
        if self.calls.get(day, 0) >= cap:
            return False
        self.calls[day] = self.calls.get(day, 0) + 1
        return True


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

    def measure(self, tex, bullet_ids):
        self.measured.append(tex)
        close, _ = cvparse.brace_pass(tex)
        lines = {}
        for m in re.finditer(r"\\wlbullet\{([0-9a-f]+)\}\{", tex):
            a = m.end() - 1
            text = cvparse.to_text(tex[a + 1:close[a]])
            lines[m.group(1)] = max(1, math.ceil(len(text) / self.WIDTH))
        return {"pages": 1, "lines": {k: v for k, v in lines.items() if k in bullet_ids}, "overflow": False}

    def compile(self, tex):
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
            return {"checks": [{"key": p["key"], "supported": p["key"] not in self.fail_claims,
                                "unsupported": ["x"] if p["key"] in self.fail_claims else []} for p in data]}
        if system == tailoring.SHORTEN_SYSTEM:
            self.calls.append("shorten")
            return {"items": [{"key": i["key"], "text": self.short.get(i["key"], i["text"][:i["max_chars"]])}
                              for i in data]}
        raise LLMError("unexpected prompt")
