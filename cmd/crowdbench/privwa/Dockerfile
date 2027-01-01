# PrivWa (https://github.com/SheIITear/PrivWa, AGPL-3.0), the private server
# crowdbench runs against, without its dashboard's styles and APK patcher:
#   docker build -t privwa-bench cmd/crowdbench/privwa
#   docker run --rm -p 127.0.0.1:17000:7000 -e WA_PUBLIC_HOST=127.0.0.1:17000 \
#     -e WA_API_PASSWORD=... -e SECRET_KEY_BASE=... privwa-bench
# The password can't be a simple one, and the key needs 64 characters.

FROM docker.io/library/debian:bookworm-slim AS source
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git
ARG PRIVWA=1f60503a5bd5b5374a1dfab40f2c282ac7735019
COPY receipts.patch /
RUN git init -q /src && cd /src \
 && git fetch -q --depth 1 https://github.com/SheIITear/PrivWa "$PRIVWA" \
 && git checkout -q FETCH_HEAD \
 && git apply /receipts.patch

FROM docker.io/library/debian:bookworm-slim AS codec
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl xz-utils build-essential libsodium-dev libssl-dev zlib1g-dev
RUN curl -fsSL https://nim-lang.org/download/nim-2.4.4-linux_x64.tar.xz -o /tmp/nim.tar.xz \
 && echo "8b6b8f7c633d2dd90051dbf22ab3b7cbac24a59d33dcf9a6426dceac2ac4ecd2  /tmp/nim.tar.xz" | sha256sum -c - \
 && tar -xJf /tmp/nim.tar.xz -C /opt
COPY --from=source /src/nim_codec /src/nim_client/src
COPY --from=source /src/codec_src /src/wa_server/codec_src
WORKDIR /src/wa_server
RUN /opt/nim-2.4.4/bin/nim c -d:release --mm:arc \
      --path:../nim_client/src/protocol --path:../nim_client/src/crypto \
      --passL:"-lsodium -lcrypto -lz" -o:/out/nim_codec codec_src/wa_codec.nim

FROM docker.io/hexpm/elixir:1.20.5-erlang-29.2.1-debian-bookworm-20261218 AS build
ENV MIX_ENV=prod
RUN apt-get update && apt-get install -y --no-install-recommends build-essential git ca-certificates
WORKDIR /app
COPY --from=source /src ./
COPY --from=codec /out/nim_codec ./priv/bin/nim_codec
RUN mix local.hex --force && mix local.rebar --force \
 && mix deps.get --only prod && mix compile && mix release

FROM docker.io/library/debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates curl libsodium23 libssl3 zlib1g libstdc++6 \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=build /app/_build/prod/rel/privwa ./
COPY --from=build /app/priv/certs ./certs
RUN mkdir data
ENV LANG=C.UTF-8 MIX_ENV=prod PHX_SERVER=true RELEASE_DISTRIBUTION=none \
    WA_DATA_DIR=/app/data WA_CERTS_DIR=/app/certs WA_BIND_IP=0.0.0.0 \
    WA_HTTP_PORT=4000 WA_HTTPS_PORT=4443 WA_MUX_PORT=7000
EXPOSE 7000
CMD ["/app/bin/privwa", "start"]
