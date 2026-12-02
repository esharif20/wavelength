"""Pre-filter for untrusted TeX.

This filter is the barrier against file reads: openin_any=p has no effect on TeX Live 2026,
so pdflatex will open absolute paths. The container (no secrets, non-root, no egress) is the
second barrier; the runner's flags only stop shell escape and writes outside the job dir.
"""
import re

MAX_TEX_BYTES = 200 * 1024

_DENY = [
    (re.compile(r"\\write\s*18"), "\\write18 is not allowed"),
    (re.compile(r"\\openout"), "\\openout is not allowed"),
    (re.compile(r"\\openin"), "\\openin is not allowed"),
    (re.compile(r"\\(?:directlua|latelua)"), "Lua is not allowed"),
    # openin_any=p is a no-op in TeX Live 2026, so block reads and the catcode/csname tricks that
    # could hide an \input from the patterns below.
    (re.compile(r"\\(?:read|readline|catcode|csname)(?![a-zA-Z])"), "that primitive is not allowed"),
    (re.compile(r"\\(?:usepackage|RequirePackage)\s*(?:\[[^\]]*\])?\s*\{[^}]*\b(?:shellesc|minted|pythontex)\b"),
     "that package is not allowed"),
]
# \input foo, \input{foo}, \include{foo}, \InputIfFileExists{foo}{..}{..}
_INCLUDE = re.compile(r"\\(?:input|include|InputIfFileExists)\s*\{?\s*([^}\s]*)")


class Rejected(ValueError):
    pass


def check(tex: str) -> None:
    if len(tex.encode("utf-8")) > MAX_TEX_BYTES:
        raise Rejected("tex is larger than 200 KB")
    for pat, msg in _DENY:
        if pat.search(tex):
            raise Rejected(msg)
    for m in _INCLUDE.finditer(tex):
        path = m.group(1)
        # Relative names are harmless: the job dir holds nothing but our own files.
        if path.startswith(("/", "~")) or ".." in path or "\\" in path or not path or re.match(r"[A-Za-z]:", path):
            raise Rejected("absolute or parent paths are not allowed in \\input/\\include")
