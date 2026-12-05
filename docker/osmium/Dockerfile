FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends osmium-tool ca-certificates wget \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /work
