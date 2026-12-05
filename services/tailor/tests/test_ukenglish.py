"""Owner 03:50: generated text is UK English. The post-pass maps common US spellings by a word list (no model)."""
import letter
from ukenglish import PROMPT_RULE, uk


def test_ise_yse_our_re():
    assert uk("I specialized in analyzing color data at the center.") == \
        "I specialised in analysing colour data at the centre."
    assert uk("Organization, prioritized, optimizing, behavioral, favorite, modeled, catalog.") == \
        "Organisation, prioritised, optimising, behavioural, favourite, modelled, catalogue."


def test_case_and_hyphens_kept():
    assert uk("ORGANIZED and Utilized") == "ORGANISED and Utilised"
    assert uk("a well-organized, data-centered team") == "a well-organised, data-centred team"


def test_programme_only_for_schemes():
    assert uk("I joined the graduate program and wrote a program in Go.") == \
        "I joined the graduate programme and wrote a program in Go."
    assert uk("Two internship programs") == "Two internship programmes"


def test_left_alone():
    # Links, emails and code-like tokens; words already UK; words whose UK form depends on meaning; size/seize.
    for t in ("see github.com/acme/colorize", "me@color.io", "https://x.org/organize", "license", "practice",
              "size", "seize", "prize", "organise", "rigorous", "humorous", "Oxford comma: a, b, and c"):
        assert uk(t) == t


def test_cover_paths_use_it():
    # Every sentence the cover writes passes letter.clean (draft, spokes, endings, unslop); the prompt asks too.
    assert letter.clean("I specialized in automated staining — and summarized results.") == \
        "I specialised in automated staining, and summarised results."
    assert "-ise" in letter.STYLE and PROMPT_RULE in letter.STYLE
    assert "organize" not in letter.STYLE
