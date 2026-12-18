#!/usr/bin/env bash
# Jalankan Opini di Linux/Codespaces/container (jalur pengembangan, bukan jalur produksi Windows).
# Idempoten: tidak pernah menghapus volume/container data. Rahasia dibuat di $OPINI_DATA/secrets (gitignored).
# Pemakaian: scripts/dev-linux.sh            -> siapkan Postgres, build, migrate, serve --with-worker
#            OPINI_LISTEN=0.0.0.0:8080 ...   -> hanya bila port diteruskan oleh Codespaces/VM Anda
set -euo pipefail
cd "$(dirname "$0")/.."

export OPINI_DATA="${OPINI_DATA:-$HOME/opini-data}"
export CGO_ENABLED=0
BIN="$OPINI_DATA/bin"
SEC="$OPINI_DATA/secrets"
PG_NAME="${OPINI_PG_NAME:-opini-postgres}"
PG_VOL="${OPINI_PG_VOLUME:-opini-pgdata}"
TW_VERSION="v4.3.5"
TW_SHA256="e47695cee3f0d90623a91f3939b08bdee610eb5ad99340adff9d4145b284d6cc"

mkdir -p "$BIN" "$SEC" "$OPINI_DATA"/{logs,tmp,thumbs,models}
chmod 700 "$SEC"

# 1. Rahasia (sekali saja; nilai tidak dicetak)
if [ ! -f "$SEC/opini.env" ]; then
  pw="$(head -c 48 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 32)"
  key="$(head -c 32 /dev/urandom | base64)"
  ( umask 077; printf 'POSTGRES_PASSWORD=%s\nOPINI_INSTANCE_KEY=%s\n' "$pw" "$key" > "$SEC/opini.env" )
  echo "[OK] dibuat $SEC/opini.env (nilai tidak ditampilkan)"
fi
PGPW="$(sed -n 's/^POSTGRES_PASSWORD=//p' "$SEC/opini.env")"

# 2. Postgres 17 + pgvector (bind 127.0.0.1:5433, data di named volume)
if ! docker info >/dev/null 2>&1; then echo "Docker belum aktif." >&2; exit 1; fi
if ! docker ps -a --format '{{.Names}}' | grep -qx "$PG_NAME"; then
  docker run -d --name "$PG_NAME" --restart unless-stopped --shm-size=1g \
    -e POSTGRES_USER=opini -e POSTGRES_DB=opini -e "POSTGRES_PASSWORD=$PGPW" \
    -p 127.0.0.1:5433:5432 -v "$PG_VOL":/var/lib/postgresql/data pgvector/pgvector:pg17 >/dev/null
elif ! docker ps --format '{{.Names}}' | grep -qx "$PG_NAME"; then
  docker start "$PG_NAME" >/dev/null
fi
for _ in $(seq 1 60); do
  docker exec "$PG_NAME" pg_isready -U opini -d opini >/dev/null 2>&1 && break
  sleep 2
done
docker exec "$PG_NAME" pg_isready -U opini -d opini >/dev/null || { echo "Postgres belum siap (docker logs $PG_NAME)" >&2; exit 1; }
echo "[OK] $PG_NAME siap"

# 3. CSS (web/static/css/app.css di-gitignore) lewat Tailwind Linux yang di-pin
if [ ! -x "$BIN/tailwindcss" ]; then
  curl -fsSL -o "$BIN/tailwindcss.dl" "https://github.com/tailwindlabs/tailwindcss/releases/download/$TW_VERSION/tailwindcss-linux-x64"
  echo "$TW_SHA256  $BIN/tailwindcss.dl" | sha256sum -c - >/dev/null || { rm -f "$BIN/tailwindcss.dl"; echo "sha256 tailwindcss tidak cocok" >&2; exit 1; }
  chmod +x "$BIN/tailwindcss.dl"; mv "$BIN/tailwindcss.dl" "$BIN/tailwindcss"
fi
"$BIN/tailwindcss" -i web/styles/app.css -o web/static/css/app.css --minify >/dev/null 2>&1
echo "[OK] CSS dibangun"

# 4. Build, migrasi, serve
go build -o "$BIN/opini" ./cmd/opini
"$BIN/opini" migrate up
echo
echo "Opini jalan di http://127.0.0.1:8080  (buat admin di terminal lain: $BIN/opini user add --username admin --role admin)"
exec "$BIN/opini" serve --with-worker
