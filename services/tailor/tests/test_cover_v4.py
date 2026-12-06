"""Cover v4 root cause (tailor logs 2026-12-04): claim checks and a rewrite's research were counted against the
per-call daily cover cap, so once rewrites had spent it every sentence came back "not checked" with 14 of 15 letters
left. Checks now have their own daily count; a rewrite reads cached research only."""
import datetime as dt
import json

import cover
import deps
from tests.test_cover import NOTE, StreamLLM, run
from tests.test_tailoring import EID, UID, env  # noqa: F401  (fixture)

DAY = f"{dt.date.today():%Y-%m-%d}"
CALLS = f"cover_{UID}_{DAY}"
CHECKS = f"covercheck_{UID}_{DAY}"


def test_a_spent_call_cap_does_not_stop_the_claim_check(env):
    env.store.calls[CALLS] = 16
    llm = StreamLLM([], false={"Rust"})
    env.cover_llm = deps.Budgeted(llm, env.store, 16, name="cover")
    got = cover.check_letter(cover.Note(env, UID, EID, {}, ""), "I build Go services. I have ten years of Rust.")
    assert [c["supported"] for c in got] == [True, False]
    assert got[1]["unsupported"] == ["Rust"]
    assert env.store.calls[CALLS] == 16 and env.store.calls[CHECKS] == 1


def test_checks_have_their_own_daily_ceiling(env, monkeypatch):
    monkeypatch.setenv("COVER_DAILY_CHECKS", "2")
    env.store.calls[CHECKS] = 2
    env.cover_llm = deps.Budgeted(StreamLLM([]), env.store, 16, name="cover")
    try:
        cover.check_letter(cover.Note(env, UID, EID, {}, ""), "I build Go services.")
        raise AssertionError("a check past its own ceiling ran")
    except deps.BudgetExceeded:
        pass


def test_a_rewrite_past_the_knob_spends_no_call_on_research(env, monkeypatch):
    found = []
    monkeypatch.setattr(cover.research, "find", lambda *a, **k: found.append(a) or None)
    run(env, StreamLLM(NOTE), prefix="I build payment systems in Go. ")
    assert found == []


def _bytes(env, mode, prefix=""):
    return len(cover.Note(env, UID, EID, {}, prefix, mode=mode).prompt().encode())


def test_e1_a_rewrite_prompt_is_at_least_three_times_smaller(env, monkeypatch):
    # A long ad and a long example letter, as the owner's are: the rewrite sends neither in full.
    import json as _j
    job = _j.loads(env.blob.objs[f"archive/jobs/{EID}.json"])
    job["text"] = (job.get("text") or "") + "\n" + ("We build clinical tools for hospital teams across the region. " * 80)
    env.blob.objs[f"archive/jobs/{EID}.json"] = _j.dumps(job).encode()
    env.store.docs["profiles/" + UID]["cover"] = {"example": "Dear team, I write as someone who ships. " * 120}
    prefix = "I build payment systems in Go. "
    small = _bytes(env, "note", prefix)
    with monkeypatch.context() as m:
        m.setattr(cover.Note, "compact", property(lambda self: False))
        full = _bytes(env, "note", prefix)
    print(f"E1 rewrite prompt bytes: full {full}, compact {small}")
    assert small * 3 <= full, (small, full)
    # The opening bytes are the same for every rewrite of this letter (prompt cache).
    a = cover.Note(env, UID, EID, {}, "First kept text. ", mode="note").prompt()
    b = cover.Note(env, UID, EID, {}, "Other kept text here. ", mode="note").prompt()
    head = a.split("The note so far")[0]
    assert b.startswith(head) and len(head) > 200


def test_e_each_fast_call_is_logged_by_mode(env, caplog):
    import logging

    class Gate:
        def stream(self, prompt, system, max_output, uid="", priority="live"):
            return iter(["My service ", "reconciled 2k payments."])

        def spare(self):
            return 10

    env.fast = Gate()
    with caplog.at_level(logging.INFO, logger=cover.log.name):
        run(env, StreamLLM(["unused"]), prefix="I build payment systems in Go. ")
    line = next(r.getMessage() for r in caplog.records if "cover fast call" in r.getMessage())
    assert "mode=note kind=steer" in line and "in_bytes=" in line and "out_bytes=" in line


def _aim(env, llm, before, span, after, evidence):
    import json as _j
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    out = []
    for raw in cover.stream(cover.Note(env, UID, EID, {}, before, mode="aim", after=after, para=span, evidence=evidence)):
        name, data = raw.split("\n", 1)
        out.append((name.removeprefix("event: "), _j.loads(data.removeprefix("data: "))))
    return out


def test_bar2_aim_rewrites_only_the_span_with_the_chosen_bullet(env):
    b = env.store.docs["profiles/" + UID]["bullets"][0]
    llm = StreamLLM(["built the payment ", "service in Go\n"])
    ev = _aim(env, llm, "Opening line. At Kestrel I ", "ran a team", " for two years.", f"bullet:{b['id']}")
    done = ev[-1][1]
    assert ev[-1][0] == "done" and done["text"] == "built the payment service in Go"
    assert len(llm.prompts) == 1 and json.dumps(b["text"], ensure_ascii=False) in llm.prompts[0]
    assert "SPAN:\nran a team\n\nAFTER:" in llm.prompts[0]
    # The sentence the span makes is what is checked.
    assert done["checks"][0]["text"] == "At Kestrel I built the payment service in Go for two years."


def test_bar2_aim_refuses_unknown_evidence_without_a_call(env):
    llm = StreamLLM(["x"])
    ev = _aim(env, llm, "A. ", "b", " c.", "bullet:nope")
    assert ev == [("done", {"refused": "no such evidence"})] and llm.prompts == []


class SeqLLM(StreamLLM):
    """Each stream call gets the next script; claim checks pass."""

    def __init__(self, *scripts):
        super().__init__(scripts[0])
        self.scripts = list(scripts)

    def stream(self, prompt, system="", max_output=1024):
        self.prompts.append(prompt)
        return iter(self.scripts[min(len(self.prompts), len(self.scripts)) - 1])


def test_f_a_slop_sentence_is_rewritten_once_alone_before_it_is_sent(env):
    llm = SeqLLM(["I am writing to express my interest in the role. I moved billing to queues at Kestrel.\n"],
                 ["At Kestrel I moved billing to queues, which is the work this role asks for."])
    ev = run(env, llm)
    text = "".join(d["text"] for n, d in ev if n == "chunk")
    assert "I am writing to" not in text and "At Kestrel I moved billing to queues, which is the work" in text
    assert len(llm.prompts) == 2 and "generic opener" in llm.prompts[1] and "I moved billing" not in llm.prompts[1]
    from letter import slop
    assert slop(ev[-1][1]["text"]) == []


def test_f_a_retry_that_is_no_better_keeps_the_sentence(env):
    s = "I truly moved billing to queues."
    llm = SeqLLM([s + "\n"], ["I really truly moved billing to queues."])
    ev = run(env, llm)
    assert s in "".join(d["text"] for n, d in ev if n == "chunk")


def test_bar6_the_letter_says_whose_style_it_is_in(env):
    assert run(env, StreamLLM(["I moved billing to queues.\n"]))[-1][1]["letter"]["style"] == "default"
    env.store.docs["profiles/" + UID]["cover"] = {"example": "Dear team, I ship things."}
    assert run(env, StreamLLM(["I moved billing to queues.\n"]))[-1][1]["letter"]["style"] == "example"


def test_bar5_alts_are_three_versions_of_one_paragraph_in_one_call(env):
    llm = SeqLLM(["I built Go services at Kestrel.\n---\nAt Kestrel I built Go services.\n---\nGo services at Kestrel were mine to build.\n"])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    out = [r for r in cover.stream(cover.Note(env, UID, EID, {}, "Opening.\n\n", mode="alts", after="\n\nClose.", para="I built Go services."))]
    done = json.loads(out[-1].split("data: ", 1)[1])
    assert len(llm.prompts) == 1 and done["alts"][:2] == ["I built Go services at Kestrel.", "At Kestrel I built Go services."]
    assert len(done["alts"]) == 3


def test_bar7_a_first_draft_leads_with_the_bullets_chosen_before(env):
    b = env.store.docs["profiles/" + UID]["bullets"][1]
    llm = StreamLLM(["I moved billing to queues.\n"])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    list(cover.stream(cover.Note(env, UID, EID, {}, "", fresh=True, prefer=[b["id"], "nope"])))
    p = llm.prompts[0]
    assert "In earlier letters the applicant chose" in p and json.dumps([b["text"]], ensure_ascii=False) in p
    # A rewrite past the knob does not carry it (its prompt prefix stays the same bytes for the cache).
    llm2 = StreamLLM(["More.\n"])
    env.cover_llm = deps.Budgeted(llm2, env.store, 100, name="cover")
    list(cover.stream(cover.Note(env, UID, EID, {}, "Opening line.", prefer=[b["id"]])))
    assert all("In earlier letters" not in q for q in llm2.prompts)


# F emphasis (.tsf/research/emphasis-steering.md 3): gist, anchors, meter, THEMES block, copy check.
QUEUES = {"span": "moved billing to queues so payments never dropped", "gist": "reliable payment pipelines",
          "source": "cv", "weight": "thread"}


def _done(raws):
    return json.loads([r for r in raws][-1].split("data: ", 1)[1])


def test_f_gist_is_one_call_and_gives_the_meter_its_anchors(env):
    llm = SeqLLM(["Reliable payment pipelines\nI keep money moving when systems fail.\nPayments should never drop.\n"
                  "I care that billing survives an outage.\n"])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    got = _done(cover.stream(cover.Note(env, UID, EID, {}, "I build Go services.\n\nI enjoy clear docs.", mode="gist",
                                        para=QUEUES["span"])))
    assert len(llm.prompts) == 1 and got["gist"] == "Reliable payment pipelines"
    assert got["high"] > got["low"]


def test_f_the_meter_rises_where_the_letter_carries_the_theme_and_costs_no_call(env):
    llm = SeqLLM(["x"])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    note = cover.Note(env, UID, EID, {}, "")
    low, high = cover.anchors(note, QUEUES["span"], QUEUES["gist"], ["payments never drop when billing moves to queues"])
    t = {**QUEUES, "low": low, "high": high}
    got = _done(cover.stream(cover.Note(env, UID, EID, {}, "I enjoy clear docs and tidy code.\n\nAt Kestrel billing moved to "
                                        "queues so payments never dropped.", mode="meter", themes=[t])))
    assert llm.prompts == [] and len(got["meters"][0]) == 2 and got["meters"][0][1] > got["meters"][0][0]


def test_f_themes_block_names_weight_and_licence_and_never_quote():
    b = cover.themes_block([QUEUES, {"span": "carbon-aware scheduling", "gist": "greener compute", "source": "ad", "weight": "touch"}])
    assert "never quote them" in b and "[thread: the opening and one more paragraph] [fact]" in b
    assert '"greener compute"  [touch: one sentence somewhere] [angle only]' in b


def test_f_a_sentence_that_copies_a_theme_is_reworded_once(env):
    llm = SeqLLM(["I moved billing to queues so payments never dropped at Kestrel.\n"],
                 ["At Kestrel I made sure no payment was lost when systems failed."])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    raws = list(cover.stream(cover.Note(env, UID, EID, {}, "", fresh=True, themes=[QUEUES])))
    assert cover.copied("I moved billing to queues so payments never dropped.", [QUEUES])[0] == "moved billing to queues"
    assert "THEMES" in llm.prompts[0]
    text = "".join(json.loads(r.split("data: ", 1)[1]).get("text", "") for r in raws if r.startswith("event: chunk") or r.startswith("event: token"))
    assert "no payment was lost" in text and "billing to queues so" not in text


def test_bar5_a_version_that_echoes_the_prompt_or_the_next_paragraph_is_dropped(env):
    # Live 2026-12-04: the model returned the prompt's JSON tail, which put the next paragraph into this one.
    after = "\n\nSpeechmatics offers products like Ursa, a speech-to-text engine."
    llm = SeqLLM(['I wrote pytest suites for the fraud engine." , "after": "\\n\\nSpeechmatics offers products like Ursa\n---\n'
                  "I wrote pytest suites and then Speechmatics offers products like Ursa, a speech-to-text engine.\n---\n"
                  "Pytest suites for the fraud engine were mine.\n"])
    env.cover_llm = deps.Budgeted(llm, env.store, 100, name="cover")
    out = list(cover.stream(cover.Note(env, UID, EID, {}, "Opening.\n\n", mode="alts", after=after, para="I wrote pytest suites for the fraud engine.")))
    done = json.loads(out[-1].split("data: ", 1)[1])
    assert done["alts"] == ["Pytest suites for the fraud engine were mine."]
    assert "PARAGRAPH:" in llm.prompts[0] and '"paragraph"' not in llm.prompts[0]


def test_live_a_json_shaped_reply_gives_back_only_the_asked_field():
    # Live 2026-12-04 (fast model, aim and lean): replies came back as {"before": …, "span": …}, sometimes cut off.
    whole = json.dumps({"before": "Earlier text.\n\n", "span": "I built a Go service.", "after": ""})
    assert cover.unwrap(whole, "span") == "I built a Go service."
    cut = '{"before": "y to test.\\n\\n", "span": "I want to meet the team. I built a Go service'
    assert cover.unwrap(cut, "span") == "I want to meet the team. I built a Go service"
    assert cover.unwrap("Plain prose.", "span") == "Plain prose."
    assert cover.unwrap('{"before": "x"}', "paragraph") == ""


def test_live_aim_lean_sentence_and_endings_prompts_are_plain_labelled_text(env):
    b = env.store.docs["profiles/" + UID]["bullets"][0]
    assert b  # aim's prompt is checked in test_bar2_aim_rewrites_only_the_span_with_the_chosen_bullet
    for mode in ("sentence", "variants"):
        p = cover.Note(env, UID, EID, {}, "Opening line. ", mode=mode, after=" for two years.").prompt()
        assert "BEFORE:\n" in p and '{"before"' not in p and '"ending"' not in p


def test_live_a_letter_over_4000_bytes_is_kept_whole(env):
    # Live 2026-12-04: restore answered 400 for a 4.2 KB letter (the rewrite prefix's cap), so the edits were lost.
    from tests.test_cover import run_mode
    # Distinct sentences: a kept letter is stored without a sentence that repeats another (cover feel D).
    nouns = ["ledger", "harbour", "orchid", "falcon", "copper", "willow", "lantern", "glacier", "pebble"]
    text = "\n\n".join(" ".join(f"I built the {nouns[i]} service {6 * i + p} that reconciled {nouns[(i * 4 + p) % 9]} card "
                                  f"payments with exactly-once writes." for i in range(9)) for p in range(6)).strip()
    assert 4000 < len(text) <= cover.MAX_LETTER
    llm = StreamLLM(["never"])
    ev = run_mode(env, llm, "restore", prefix=text)
    assert llm.prompts == [] and ev[-1][1]["text"] == text
    assert cover.Note(env, UID, EID, {}, text, mode="sentence").prefix == text[:cover.MAX_PREFIX]
