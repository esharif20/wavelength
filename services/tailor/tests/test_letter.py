import datetime as dt
from pathlib import Path

import letter

JAKE = (Path(__file__).parent / "fixtures" / "jake.tex").read_text()


def test_header_comes_from_the_cv_source_and_the_job():
    job = {"title": "ML Platform Engineer", "company": {"name": "Ferrous Labs"},
           "location": {"city": "London", "country": "UK"}, "remote": "hybrid"}
    f = letter.frame(JAKE, job, dt.date(2026, 12, 3))
    assert f["header"][0] == "Alex Example"
    assert "07700 900000" in f["header"][1] and "alex@example.org" in f["header"][1] and "github.com/alex-example" in f["header"][1]
    assert "3 December 2026" in f["header"] and "Hiring Manager" in f["header"]
    assert "Ferrous Labs" in f["header"] and "London, UK (hybrid)" in f["header"]
    assert f["header"][-1] == "Subject: Application for ML Platform Engineer"
    assert f["salutation"] == "Dear Hiring Manager," and f["sign_off"] == ["Kind regards,", "Alex Example"]


def test_a_plain_header_still_gives_name_and_email():
    c = letter.contact("\\begin{document}\nSam Sample, sam@example.org\n\n\\section*{Work}\n")
    assert c["name"] == "Sam Sample" and c["email"] == "sam@example.org" and c["phone"] == ""


def test_clean_drops_dashes_semicolons_and_markdown():
    assert letter.clean("I built it \u2014 fast; then I shipped it.") == "I built it, fast. Then I shipped it."
    assert letter.clean("**Opening** in 2019 - 2021 and well-known.") == "Opening in 2019, 2021 and well-known."
    assert letter.clean("A pause\u2014then more.") == "A pause, then more."


def test_ranges_follow_the_length_dial():
    assert letter.ranges(0.5)[1] == ("Why this company", 140, 180)
    assert letter.ranges(0)[1][1] < 140 and letter.ranges(1)[1][2] > 180
    s = letter.structure(0.5)
    assert "140 to 180" in s and "400 to 500" in s and "-ise spelling" in s and "semicolons" in s


def test_lengths_flag_paragraphs_outside_their_range():
    body = "\n\n".join(" ".join(["w"] * n) for n in (70, 101, 70, 120, 50))
    got = letter.lengths(body, 0.5)
    assert [g["ok"] for g in got] == [True, False, True, True, True]
    assert got[1] == {"para": 1, "name": "Why this company", "words": 101, "min": 140, "max": 180, "ok": False}


def test_lint_names_stock_phrases():
    assert letter.lint("I want to delve into it. It is not just code, it's craft.") == ["delve", "not just X, it's Y", "jargon", "adverb"]


def test_cover_v4_slop_names_each_pattern_and_passes_plain_prose():
    assert letter.slop("I am writing to express my interest in the role.") == ["generic opener", "express interest"]
    assert letter.slop("I truly leverage robust systems \u2014 moreover.") == ["jargon", "adverb", "em dash"]
    assert letter.slop("Moreover, I like it.") == ["filler joiner"]
    assert letter.slop("At Kestrel I moved billing to queues and cut costs by a third.") == []


def test_frame_puts_padded_board_fields_on_one_line():
    # Live: a Workable job's company came as "\n      Validus Risk Management\n    ", which indented the header
    # line and added a blank one.
    job = {"title": "\n  Full Stack Engineer \n", "company": {"name": "\n      Fictional Risk Ltd\n    "},
           "location": {"city": " London\n", "country": ""}}
    head = letter.frame("", job, dt.date(2026, 12, 3))["header"]
    assert "Fictional Risk Ltd" in head and "London" in head
    assert "Subject: Application for Full Stack Engineer" in head
    assert all(line == line.strip() and "\n" not in line for line in head)
