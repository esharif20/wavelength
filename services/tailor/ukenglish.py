"""UK English for generated text (owner 03:50: "English UK, Oxford grammar"; the brief asks for -ise/-yse, -our, -re).

A local post-pass with no model: common US spellings mapped to UK by a word list, case kept. Shared by the cover note
and Tailor (import `uk`). The prompt asks for UK spelling too (PROMPT_RULE); this pass catches what the model misses.

Not touched: words inside URLs, emails, code-like tokens (with digits, dots or slashes), and anything not listed. Some
US forms are also correct UK words in another sense, so they are left alone: "program" (UK keeps it for computer
programs), "practice"/"practise", "license"/"licence" (verb/noun), "check", "tire", "story".
"""
import re

PROMPT_RULE = ("British English spelling throughout: -ise and -yse (organise, recognise, specialise, analyse), -our "
               "(colour, behaviour), -re (centre), programme for a scheme or course (program only for software), "
               "licence as the noun. Keep the Oxford comma.")

# -ize / -ization stems written with -ise in UK English. Each stem takes the endings below.
_IZE = """
organ recogn special real util optim priorit summar minim maxim standard central visual categor character emphas
capital critic final familiar general harmon hospital industrial initial internal legal local material memor
modern monet normal popular random synchron synthes stabil steril custom personal author apolog modular
vector container product parallel serial token digit operational commercial global mobil revolution hypothes
item public neutral actual conceptual contextual theor sympath patron sanit fertil agon
""".split()
_IZE_ENDINGS = ("ize", "izes", "ized", "izing", "izer", "izers", "ization", "izations", "izable")

_YZE = "anal paral catal hydrol dial".split()  # analyze -> analyse, paralyze -> paralyse

# -or -> -our (the stem and its common forms).
_OR = "behavior color favor flavor honor humor labor neighbor rumor endeavor harbor vapor rigor savior".split()

_FIXED = {
    "center": "centre", "centers": "centres", "centered": "centred", "centering": "centring",
    "meter": "metre", "meters": "metres", "liter": "litre", "liters": "litres", "fiber": "fibre", "fibers": "fibres",
    "theater": "theatre", "theaters": "theatres",
    "catalog": "catalogue", "catalogs": "catalogues", "dialog": "dialogue", "dialogs": "dialogues",
    "analog": "analogue",
    "defense": "defence", "offense": "offence", "license": None,  # the noun/verb split needs a reading: left alone
    "traveled": "travelled", "traveling": "travelling", "traveler": "traveller", "travelers": "travellers",
    "modeled": "modelled", "modeling": "modelling", "labeled": "labelled", "labeling": "labelling",
    "canceled": "cancelled", "canceling": "cancelling", "fueled": "fuelled", "fueling": "fuelling",
    "signaled": "signalled", "signaling": "signalling", "leveled": "levelled", "leveling": "levelling",
    "enrollment": "enrolment", "enrollments": "enrolments", "fulfill": "fulfil", "fulfills": "fulfils",
    "fulfillment": "fulfilment", "skillful": "skilful", "willful": "wilful",
    "gray": "grey", "aluminum": "aluminium", "mold": "mould", "molded": "moulded",
    "judgment": "judgement", "acknowledgment": "acknowledgement", "aging": "ageing",
    "pediatric": "paediatric", "orthopedic": "orthopaedic", "anesthesia": "anaesthesia", "esthetic": "aesthetic",
    "maneuver": "manoeuvre", "maneuvers": "manoeuvres",
}


def _table() -> dict[str, str]:
    t: dict[str, str] = {}
    for stem in _IZE:
        for end in _IZE_ENDINGS:
            t[stem + end] = stem + end.replace("iz", "is")
    for stem in _YZE:
        for us, gb in (("yze", "yse"), ("yzes", "yses"), ("yzed", "ysed"), ("yzing", "ysing"), ("yzer", "yser")):
            t[stem + us] = stem + gb
    for w in _OR:
        gb = w[:-2] + "our"
        for us_end, gb_end in (("", ""), ("s", "s"), ("ed", "ed"), ("ing", "ing"), ("al", "al"), ("ful", "ful"),
                               ("able", "able"), ("ite", "ite"), ("ites", "ites")):
            t[w + us_end] = gb + gb_end
    t.update({k: v for k, v in _FIXED.items() if v})
    return t


TABLE = _table()
_TOKEN = re.compile(r"\S+")
_LINKISH = re.compile(r"/|@|www\.|\.(?:com|org|io|dev|net|co|uk|ai)\b", re.I)
_WORD = re.compile(r"[A-Za-z]+")
# "program" stays (UK uses it for software); only a scheme or course is a programme, named by the word before it.
_PROGRAMME = re.compile(r"\b(graduate|training|apprenticeship|degree|internship|mentoring|mentorship|rotational|"
                        r"accelerator|outreach|exchange|placement|leadership|academic|undergraduate|postgraduate|"
                        r"masters?|phd|study|bootcamp|volunteering|fellowship)\s+(program)(s?)\b", re.I)


def _case(src: str, dst: str) -> str:
    if src.isupper() and len(src) > 1:
        return dst.upper()
    if src[:1].isupper():
        return dst[:1].upper() + dst[1:]
    return dst


def uk(text: str) -> str:
    """`text` with common US spellings in UK English, case kept; nothing else changes."""
    if not text:
        return text
    def word(m: re.Match) -> str:
        w = m.group(0)
        gb = TABLE.get(w.lower())
        return _case(w, gb) if gb else w

    def token(m: re.Match) -> str:
        t = m.group(0)
        return t if _LINKISH.search(t) else _WORD.sub(word, t)

    out = _TOKEN.sub(token, text)
    return _PROGRAMME.sub(lambda m: f"{m.group(1)} {_case(m.group(2), 'programme')}{m.group(3)}", out)
