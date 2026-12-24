FROM astral/uv:0.13.17-python3.14-alpine@sha256:cab54a0cebc90093b3b67c42a78b95f5ac1cc66432f1be96a59ae749029d6463

COPY --from=golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa /usr/local/go/ /usr/local/go/
ENV PATH="/usr/local/go/bin:${PATH}"

ADD . /app
WORKDIR /app

ENV UV_LINK_MODE=copy
RUN --mount=type=cache,target=/root/.cache/uv \
    uv sync --locked --compile-bytecode

# Ensure UV don't check dependencies or lock file, since we installed everything before
ENV UV_FROZEN=1

# Ensure the cache folder is present and writable by anyone
# (Some command run with limited privileges)
RUN mkdir -p /.cache/uv/ && chmod 777 /.cache/uv/

ENTRYPOINT ["uv", "run", "generate.py"]
