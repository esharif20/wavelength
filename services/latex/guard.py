"""Allowlist pre-filter for untrusted TeX.

This filter is the barrier against file reads: openin_any=p has no effect on TeX Live 2026,
so pdflatex will open absolute paths. A deny-list cannot work because TeX can assemble control
sequences at run time (\\csname, \\expandafter, \\lowercase, ^^ notation, \\scantokens), so we
tokenise like TeX does under default catcodes and accept only control words we know are inert.
Anything that could rebuild or redefine primitives (\\def, \\let, \\catcode, ...) is simply absent.
The container (no secrets, non-root, no egress) is the second barrier.
"""
import re

MAX_TEX_BYTES = 200 * 1024

_ALLOWED = set("""
documentclass usepackage begin end item
newcommand renewcommand
section subsection subsubsection paragraph subparagraph part chapter
textbf textit textsc textsf textrm texttt textsl textup textnormal emph underline
bfseries itshape scshape sffamily rmfamily ttfamily slshape upshape mdseries normalfont
tiny scriptsize footnotesize small normalsize large Large LARGE huge Huge
href url urlstyle nolinkurl
vspace hspace hfill vfill quad qquad enspace smallskip medskip bigskip noindent indent
newline linebreak nolinebreak pagebreak nopagebreak newpage clearpage par centering raggedright
raggedleft raggedbottom flushbottom
tabular tabularx hline cline multicolumn extracolsep arraystretch arraycolsep tabcolsep
setlength addtolength
pagestyle thispagestyle fancyhf fancyhead fancyfoot fancypagestyle headrulewidth footrulewidth
titleformat titlespacing titlerule
color textcolor definecolor colorbox
LaTeX TeX today ldots dots textbullet bullet textendash textemdash textbar textasciitilde
sim approx rightarrow leftarrow Rightarrow times leq geq pm cdot mu infty
textbackslash textless textgreater
setlist setitemize setenumerate
oddsidemargin evensidemargin topmargin textwidth textheight
hsize linewidth columnwidth
fill
hbox
phantom hphantom vphantom hrulefill dotfill
wlbullet resumeItem resumeItemListStart resumeItemListEnd resumeSubheading
resumeSubSubheading resumeSubItem resumeProjectHeading resumeSubHeadingListStart
resumeSubHeadingListEnd
Huge faPhone pdfgentounicode labelitemii vcenter
""".split())
# Control symbols are one non-letter after the backslash; only ordinary escapes are accepted.
_SYMBOLS = set("\\,&%$#_{}- '`\"^~.=;:!")
_TOKEN = re.compile(r"\\([A-Za-z]+)\s*|\\(.)|(%[^\n]*)", re.S)
_PKG_CMD = re.compile(r"\\(documentclass|usepackage|RequirePackage)\s*(?:\[[^\]]*\])?\s*\{([^}]*)\}")
_PKG_NAME = re.compile(r"[A-Za-z0-9-]+")
_BAD_PKGS = {"shellesc", "minted", "pythontex", "catchfile", "bashful", "write18", "filecontents",
             "verbatiminput", "readarray", "datatool", "csvsimple"}
# Resume templates (Overleaf, Jake's) load glyphtounicode, a TeX Live system file, so text in the
# PDF is copyable. It is the one \input allowed, by exact match.
_GLYPHTOUNICODE = re.compile(r"\\input\s*\{glyphtounicode\}")
_NEWCMD = re.compile(r"\\newcommand\*?\s*\{?\s*\\([A-Za-z]+)")


# \begin{NAME} runs \csname NAME\endcsname (and \end{NAME} runs \endNAME), so an environment
# name is a second path to any control sequence: \begin{input}{/etc/passwd} reads the file.
# Names are allowlisted like control words, and must be written literally in braces.
_ENVS = {"document", "center", "flushleft", "flushright", "itemize", "enumerate", "description",
         "tabular", "tabular*", "tabularx", "minipage", "multicols", "quote"}
_ENV_ARG = re.compile(r"\{([A-Za-z*]+)\}")
# A document may define fresh names with \newcommand, but never one of these: if LaTeX ever
# accepted the definition, every later use would pass the allowlist.
_NEVER_LOCAL = {"input", "include", "InputIfFileExists", "endinput", "openin", "openout", "read",
                "readline", "write", "immediate", "csname", "endcsname", "expandafter", "def",
                "edef", "gdef", "xdef", "let", "futurelet", "catcode", "scantokens", "lowercase",
                "uppercase", "directlua", "latelua", "luaescapestring", "special", "begin", "end",
                "newcommand", "renewcommand", "providecommand", "usepackage", "RequirePackage"}


class Rejected(ValueError):
    pass


def check(tex: str) -> None:
    if len(tex.encode("utf-8")) > MAX_TEX_BYTES:
        raise Rejected("tex is larger than 200 KB")
    # ^^ is TeX's hex notation and can spell any character, including a backslash.
    if "^^" in tex:
        raise Rejected("^^ notation is not allowed")
    if "filecontents" in tex.lower():
        raise Rejected("that package is not allowed")
    # A space, not "", so removing it cannot splice the text around it into a new control word.
    tex = _GLYPHTOUNICODE.sub(" ", tex)

    # Names a document introduces itself with \newcommand are fresh (LaTeX refuses to redefine
    # an existing one), and their bodies are checked token by token like everything else.
    local = {m.group(1) for m in _NEWCMD.finditer(tex)}
    if local & _NEVER_LOCAL:
        raise Rejected("that command cannot be redefined")
    for m in _TOKEN.finditer(tex):
        word, sym, comment = m.groups()
        if comment:
            continue
        if word is not None:
            if word not in _ALLOWED and word not in local:
                raise Rejected(f"\\{word} is not allowed")
            if word in ("begin", "end"):
                env = _ENV_ARG.match(tex, m.end())
                if not env or env.group(1) not in _ENVS:
                    raise Rejected("that environment is not allowed")
        elif sym not in _SYMBOLS:
            raise Rejected(f"\\{sym} is not allowed")

    for m in _PKG_CMD.finditer(tex):
        names = m.group(2).split(",")
        for raw in names:
            name = raw.strip()
            if not _PKG_NAME.fullmatch(name):
                raise Rejected("package names may only use letters, digits and hyphens")
            if name.lower() in _BAD_PKGS:
                raise Rejected("that package is not allowed")
