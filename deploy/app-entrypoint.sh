#!/bin/sh
# Membuat kunci instans sekali saja di volume /data. Nilainya tidak pernah dicetak.
set -eu
umask 077
mkdir -p /data/secrets /data/logs /data/tmp /data/thumbs /data/models
f=/data/secrets/opini.env
if [ ! -s "$f" ]; then
  key="$(head -c 32 /dev/urandom | base64)"
  printf 'OPINI_INSTANCE_KEY=%s\n' "$key" > "$f.tmp"
  mv "$f.tmp" "$f"
fi
exec opini "$@"
