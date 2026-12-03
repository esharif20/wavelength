from pathlib import Path

import cvparse
import texedit

JAKE = (Path(__file__).parent / "fixtures" / "jake.tex").read_text()


def test_locate_finds_every_parsed_bullet_in_the_original_source():
    bullets = cvparse.parse(JAKE).bullets
    spans = texedit.locate(JAKE)
    assert {b.id for b in bullets} <= set(spans)
    # The span holds the bullet's own LaTeX, e.g. the \textbf{Go} of the first one.
    a, b = spans[bullets[0].id]
    assert JAKE[a:b].startswith("Built a \\textbf{Go} service")


def test_substitute_changes_only_the_chosen_bullet():
    bullets = cvparse.parse(JAKE).bullets
    spans = texedit.locate(JAKE)
    new = "Cut ledger p99 by 38% with a Redis cache & read-through"
    out = texedit.substitute(JAKE, spans, {bullets[1].id: new})
    assert "Cut ledger p99 by 38\\% with a Redis cache \\& read-through" in out
    assert out.replace("Cut ledger p99 by 38\\% with a Redis cache \\& read-through", "X") == \
        JAKE[:spans[bullets[1].id][0]] + "X" + JAKE[spans[bullets[1].id][1]:]
    # Parsing the result finds the new text as a bullet, the others untouched.
    texts = [b.text for b in cvparse.parse(out).bullets]
    assert new in texts and bullets[0].text in texts and bullets[1].text not in texts


def test_model_text_cannot_become_a_command():
    out = texedit.escape("\\input{/etc/passwd} $x$ ~ ^ # _ {}")
    assert "\\input" not in out.replace("\\textbackslash{}input", "")
    assert out.count("\\textbackslash{}") == 1


def test_wrap_marks_bullets_for_measure():
    bullets = cvparse.parse(JAKE).bullets
    spans = texedit.locate(JAKE)
    out = texedit.substitute(JAKE, spans, {b.id: b.text for b in bullets}, wrap=True)
    assert out.count("\\wlbullet{") == len(bullets)
