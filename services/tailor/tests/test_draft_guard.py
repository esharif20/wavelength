"""Owner 10:50: labels, notes about the draft and restatements of the ad never reach the letter. Fictional fixtures."""
import json

import pytest

import cover
import letter
from tests.test_cover import StreamLLM, run, run_mode
import deps
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

# A long bank-style ad for a fictional firm, as a job's text.
BANK_AD = (
    "Northgate Mutual focuses on designing secure lending platforms for retail customers across the region. "
    "The firm develops data products that help credit teams assess affordability in real time. "
    "You evaluate business requirements and translate them into technical designs for the lending platform. "
    "You partner with credit risk analysts to build models that explain every lending decision to regulators. "
    "The team builds retrieval tools over policy documents so advisers can answer customer questions quickly."
)


def use_job(env, text):
    raw = json.loads(env.blob.objs[f"archive/jobs/{EID}.json"])
    raw["text"] = text
    env.blob.objs[f"archive/jobs/{EID}.json"] = json.dumps(raw).encode()


@pytest.mark.parametrize("line,want", [
    ("Version 1", ""),
    ("Paragraph 2: Why this company", ""),
    ("Paragraph 2 (140 to 180 words): Why this company", ""),
    ("**Opening:**", ""),
    ("Why this company", ""),
    ("Option 3 - I built a parser.", "I built a parser."),
    ("1. Why I fit: I wrote the billing service.", "I wrote the billing service."),
    ("---", ""),
    ("Opening a new office in Leeds was my first project.", "Opening a new office in Leeds was my first project."),
    ("Closing thanks went to the team.", "Closing thanks went to the team."),
])
def test_unlabel_cuts_labels_and_keeps_prose(line, want):
    assert letter.unlabel(line).strip() == want


@pytest.mark.parametrize("s", [
    "The current draft repeats the company name and uses prohibited terms like robust.",
    "I will rewrite the entire paragraph to fix this.",
    "Here is the revised paragraph:",
    "As an AI, I cannot know the applicant's motives.",
    "Note: the second paragraph is short.",
    "This draft keeps every fact from the bullets.",
])
def test_notes_about_the_draft_are_meta(s):
    assert letter.is_meta(s)
    assert letter.problem(s, set()) == "meta"


@pytest.mark.parametrize("s", [
    "I will write clear runbooks for each service I own.",
    "I shipped the new version of the booking app in 2023.",
    "Thank you for your time.",
    "I would welcome a conversation about the role.",
    "I built a Kafka pipeline that cut settlement time by 40%.",
])
def test_letter_sentences_pass(s):
    assert letter.problem(s, set(letter.grams(BANK_AD))) is None


def test_second_person_and_ad_copies_are_rejected():
    ad = set(letter.grams(BANK_AD))
    assert "second person" in letter.problem("You evaluate business requirements and design systems.", ad)
    assert "second person" in letter.problem("In this role you will partner with analysts.", ad)
    copy = "The firm develops data products that help credit teams assess affordability in real time."
    assert letter.ad_overlap(copy, ad) >= letter.AD_OVERLAP
    assert "restates the job ad" in letter.problem(copy, ad)
    # Naming the role or one phrase of the ad is not a copy.
    assert letter.problem("I built retrieval tools over 4,000 policy documents at Fenwick Bank.", ad) is None


def test_repeated_sentences_are_rejected():
    s = "I built a Kafka pipeline that cut settlement time by 40%."
    assert letter.problem(s, set(), {letter.norm(s)}) == "repeat"


def test_versions_split_at_rules_and_version_headings():
    raw = "Version 1\nI built A.\n\nVersion 2: I built B.\n---\nOption 3\nI built C.\n---\n"
    assert letter.versions(raw) == ["I built A.", "I built B.", "I built C."]
    assert letter.versions("I built A.\n---\nI built B.") == ["I built A.", "I built B."]


def test_structure_names_no_paragraph_and_keeps_company_short():
    s = letter.structure(0.5)
    assert "Why this company" not in s and "Opening (" not in s
    assert "one or two of its sentences at most" in s and "never a restatement" in s
    assert "first person" in cover.SYSTEM and "second person" in cover.SYSTEM and "comments about the draft" in cover.SYSTEM


class RewriteLLM(StreamLLM):
    """The draft is the first stream; each later call (a one-sentence rewrite) answers from `fixes` in order."""

    def __init__(self, pieces, fixes=()):
        super().__init__(pieces)
        self.fixes = list(fixes)

    def stream(self, prompt, system="", max_output=1024):
        if self.prompts:
            self.prompts.append(prompt)
            fix = self.fixes.pop(0) if self.fixes else ""
            return iter([fix])
        return super().stream(prompt, system, max_output)


def text_of(ev):
    return next(d for n, d in ev if n == "done")["text"]


def shown_of(ev):
    return "".join(d["text"] for n, d in ev if n == "chunk")


def test_draft_drops_labels_meta_and_repeats_and_keeps_one_blank_line(env):
    draft = ("Version 1\n\nI rebuilt the card ledger in Go and cut p99 latency by 38%.\n\n\n"
             "Paragraph 2: Why this company\nI built retrieval tools over 4,000 policy documents. "
             "The current draft repeats the company name and uses prohibited terms like robust. "
             "I will rewrite the entire paragraph.\n\n"
             "I built retrieval tools over 4,000 policy documents.\n\n"
             "I would welcome a conversation.")
    llm = StreamLLM([draft[i:i + 17] for i in range(0, len(draft), 17)])
    ev = run(env, llm)
    want = ("I rebuilt the card ledger in Go and cut p99 latency by 38%.\n\n"
            "I built retrieval tools over 4,000 policy documents.\n\nI would welcome a conversation.")
    assert text_of(ev) == want
    shown = shown_of(ev)
    assert "Version" not in shown and "Paragraph 2" not in shown and "draft" not in shown and "\n\n\n" not in shown
    assert [d["para"] for n, d in ev if n == "check"] == [0, 1, 2]


def test_a_restated_ad_is_rewritten_once_then_dropped(env):
    use_job(env, BANK_AD)
    para2 = " ".join(BANK_AD.split(". ")[:4]) + "."
    draft = "I rebuilt the card ledger in Go and cut p99 latency by 38%.\n\n" + para2 + "\n\nI would welcome a conversation."
    fixes = ["I turned lending requirements into a design for a loan service at Fenwick Bank.",
             "You evaluate requirements.", "", ""]
    llm = RewriteLLM([draft], fixes)
    ev = run(env, llm)
    text = text_of(ev)
    ad = set(letter.grams(BANK_AD))
    sents = [s for p in cover.sentences(text) for s in p]
    assert all(letter.problem(s, ad) is None for s in sents)
    assert "I turned lending requirements into a design for a loan service at Fenwick Bank." in text
    assert "second person" in llm.prompts[1] or "restates the job ad" in llm.prompts[1]
    assert len(llm.prompts) <= 1 + cover.AD_FIXES
    assert "\n\n\n" not in text


def test_a_half_sentence_at_the_end_is_never_sent(env):
    llm = StreamLLM(["I rebuilt the card ledger in Go. I would welcome a conver"])
    ev = run(env, llm)
    assert text_of(ev) == "I rebuilt the card ledger in Go."
    assert "conver" not in shown_of(ev)


def test_alts_parse_version_headings_and_drop_notes(env):
    para = "I rebuilt the card ledger in Go and cut p99 latency by 38%."
    raw = ("Version 1\nI cut p99 latency by 38% after rebuilding the card ledger in Go.\n\n"
           "Version 2: In Go, I rebuilt the card ledger. I will rewrite the entire paragraph.\n---\n"
           "Here is the revised paragraph:\n")
    llm = StreamLLM([raw])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    note = cover.Note(env, UID, EID, {}, "", mode="alts", after="")
    note.para = para
    ev = [json.loads(r.split("data: ", 1)[1]) for r in cover.stream(note)]
    alts = ev[-1]["alts"]
    assert alts == ["I cut p99 latency by 38% after rebuilding the card ledger in Go.", "In Go, I rebuilt the card ledger."]


def test_one_sentence_meta_reply_changes_nothing(env):
    llm = StreamLLM(["Here is the revised sentence: it is shorter."])
    ev = run_mode(env, llm, "sentence", prefix="I build payment systems in Go. ", after=" I would welcome a chat.")
    assert [n for n, _ in ev] == ["error"]


def test_one_sentence_label_is_cut(env):
    llm = StreamLLM(["Option 1: I cut ledger latency by 38% with Redis."])
    ev = run_mode(env, llm, "sentence", prefix="I build payment systems in Go. ", after=" I would welcome a chat.")
    assert shown_of(ev) == "I cut ledger latency by 38% with Redis."


def test_serve_saved_and_live_draft_have_the_same_gaps(env):
    llm = StreamLLM(["I rebuilt the ledger.\n\n\n\nI would welcome a chat."])
    live = text_of(run(env, llm))
    assert live == "I rebuilt the ledger.\n\nI would welcome a chat."
    assert cover._tidy("A.  \n \n\n \nB.") == "A.\n\nB."


def serve(env, text):
    from tailoring import doc_id
    env.store.docs.setdefault("tailorings/" + doc_id(UID, EID), {})["cover"] = {"text": text, "checks": []}
    return run(env, StreamLLM([]))


def test_a_saved_letter_is_served_without_labels_or_notes_and_a_restated_paragraph_is_flagged(env):
    use_job(env, BANK_AD)
    saved = ("Version 1\n\nI rebuilt the card ledger in Go and cut p99 latency by 38%.\n\n\n"
             "Paragraph 2: Why this company\n" + " ".join(BANK_AD.split(". ")[:4]) + ". "
             "The current draft repeats the company name and uses prohibited terms like robust.\n\n"
             "I would welcome a conversation.")
    ev = serve(env, saved)
    text = text_of(ev)
    assert "Version" not in text and "Paragraph 2" not in text and "current draft" not in text and "\n\n\n" not in text
    assert text.startswith("I rebuilt the card ledger") and "Northgate Mutual" in text  # flagged, not deleted
    flags = [d for n, d in ev if n == "flag"]
    assert flags == [{"para": 1, "kind": "restates_ad", "message": cover.RESTATED_NOTE}]
    assert next(d for n, d in ev if n == "done")["flags"] == flags
    assert shown_of(ev).strip() == text


def test_a_clean_saved_letter_has_no_flag(env):
    use_job(env, BANK_AD)
    ev = serve(env, "I rebuilt the card ledger in Go.\n\nI would welcome a conversation.")
    assert not [n for n, _ in ev if n == "flag"] and "flags" not in ev[-1][1]


def test_redrafting_a_restated_paragraph_asks_for_the_applicants_evidence(env):
    use_job(env, BANK_AD)
    para = " ".join(BANK_AD.split(". ")[:4]) + "."
    llm = StreamLLM(["I turned lending rules into a loan service design at Fenwick Bank.\n---\n" + para])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    note = cover.Note(env, UID, EID, {}, "", mode="alts", after="")
    note.para = para
    ev = [json.loads(r.split("data: ", 1)[1]) for r in cover.stream(note)]
    assert "restates the job ad" in llm.prompts[0] and "first person" in llm.prompts[0]
    assert ev[-1]["alts"] == ["I turned lending rules into a loan service design at Fenwick Bank."]
