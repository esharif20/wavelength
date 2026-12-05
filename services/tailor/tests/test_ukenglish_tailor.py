import steer
import tailoring


def test_tailor_prompts_ask_for_uk_and_steer_text_is_uk():
    assert "British English" in steer.SYSTEM and "British English" in steer.SHORTEN_SYSTEM
    assert "British English" in tailoring.SHORTEN_SYSTEM
    assert tailoring.ukenglish.uk("Optimized the color of the center") == "Optimised the colour of the centre"
