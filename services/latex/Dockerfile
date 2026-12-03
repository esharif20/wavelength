# Deploy requirements (enforced outside this image, by the Lead):
#  - Cloud Run ingress "internal" so only our own services can call it.
#  - A runtime service account with NO IAM roles.
#  - No network egress: VPC egress "all-traffic" into a network with no route out (or equivalent).
#  - The image carries an upstream TeX Live scheme-basic plus a pinned package list (not Debian's
#    texlive-* debs, which were 3.9 GB). marvosym and the CV fonts are in that list; add new ones there.
# This service compiles untrusted TeX, so nothing reachable from the container may be worth stealing.
# Upstream TeX Live in a throwaway stage: scheme-basic plus only the packages the CV templates need.
# This keeps the final image far smaller than apt's texlive-* debs (faster Cloud Run cold start).
FROM python:3.12-slim AS tex
RUN apt-get update \
    && apt-get install -y --no-install-recommends perl wget ca-certificates xz-utils \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /tmp/install-tl
RUN printf '%s\n' \
      'selected_scheme scheme-basic' \
      'TEXDIR /usr/local/texlive' \
      'tlpdbopt_install_docfiles 0' \
      'tlpdbopt_install_srcfiles 0' \
      'tlpdbopt_autobackup 0' \
      'instopt_adjustpath 0' > texlive.profile \
    && wget -q https://mirror.ctan.org/systems/texlive/tlnet/install-tl-unx.tar.gz \
    && tar xzf install-tl-unx.tar.gz --strip-components=1 \
    && perl install-tl --profile=texlive.profile --no-interaction
# The bin dir is named after the build arch (x86_64-linux on Cloud Run, aarch64-linux locally);
# a fixed symlink lets one PATH entry work for both.
RUN ln -s "$(ls -d /usr/local/texlive/bin/*/ | head -n1)" /usr/local/texlive/bin/current
RUN /usr/local/texlive/bin/current/tlmgr install \
       preprint titlesec marvosym xcolor graphics tools enumitem \
       hyperref url kvoptions kvsetkeys kvdefinekeys pdftexcmds infwarerr ltxcmds \
       etoolbox fancyhdr babel babel-english hyphen-english \
       fira roboto noto sourcesans cormorantgaramond charter psnfss \
       fontaxes mweights xkeyval fontspec iftex \
    && rm -rf /usr/local/texlive/texmf-var/web2c/tlmgr.log /usr/local/texlive/tlpkg/backups

FROM python:3.12-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
COPY --from=tex /usr/local/texlive /usr/local/texlive
ENV PATH=/usr/local/texlive/bin/current:$PATH
# Dedicated user: no login shell and no home, so there is no dotfile tree for TeX to read.
RUN useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin texrun
WORKDIR /app
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_NO_CACHE=1 PORT=8006
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
# Code and the venv stay root-owned (the default for COPY and RUN above) so a compromised
# process cannot rewrite them; texrun only needs to read and execute.
COPY *.py ./
RUN chmod -R go-w /app
USER texrun
EXPOSE 8006
CMD ["sh", "-c", "exec uv run --no-sync uvicorn app:app --host 0.0.0.0 --port ${PORT}"]
