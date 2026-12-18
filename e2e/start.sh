#!/usr/bin/env bash
# Start a throwaway Mattermost with the Dancecard bundle and seed test data.
# Usage: start.sh <name> <image> <port> <bundle>
set -euo pipefail
name=$1 image=$2 port=$3 bundle=$4
dir=$(dirname "$0")
net="dancecard-$name"

docker network create "$net" >/dev/null
docker run -d --name "$name-db" --network "$net" -e POSTGRES_USER=mmuser -e POSTGRES_PASSWORD=mmuser-test \
  -e POSTGRES_DB=mattermost postgres:15-alpine >/dev/null
sleep 2
docker run -d --name "$name-mm" --network "$net" -p "127.0.0.1:$port:8065" \
  -e MM_SQLSETTINGS_DRIVERNAME=postgres \
  -e "MM_SQLSETTINGS_DATASOURCE=postgres://mmuser:mmuser-test@$name-db:5432/mattermost?sslmode=disable" \
  -e "MM_SERVICESETTINGS_SITEURL=http://localhost:$port" \
  -e MM_SERVICESETTINGS_ENABLELOCALMODE=true \
  -e MM_PLUGINSETTINGS_ENABLEUPLOADS=true \
  "$image" >/dev/null

for _ in $(seq 1 80); do curl -sf "http://127.0.0.1:$port/api/v4/system/ping" >/dev/null && break; sleep 3; done

m() { docker exec "$name-mm" mmctl --local "$@"; }
creds="$dir/$name-users.txt"
: > "$creds"; chmod 600 "$creds"
for user in tester alice bob; do
  pw="Cad-$(openssl rand -hex 8)"
  echo "$user $pw" >> "$creds"
  extra=(); [ "$user" = tester ] && extra=(--system-admin)
  m user create --email "$user@example.com" --username "$user" --password "$pw" "${extra[@]}" >/dev/null
done
m team create --name dancecard --display-name Dancecard >/dev/null
m team users add dancecard tester alice bob >/dev/null
m channel create --team dancecard --name planning --display-name Planning >/dev/null
m channel users add dancecard:planning tester alice bob >/dev/null
m channel create --team dancecard --name secret --display-name Secret --private >/dev/null
m channel users add dancecard:secret tester alice >/dev/null
m channel create --team dancecard --name oldnews --display-name "Old news" >/dev/null
m channel users add dancecard:oldnews tester alice bob >/dev/null
docker cp "$bundle" "$name-mm:/tmp/dancecard.tar.gz"
m plugin add /tmp/dancecard.tar.gz >/dev/null
m plugin enable dev.hialt.dancecard >/dev/null
echo "$name ready on http://localhost:$port ($(m version 2>/dev/null | head -1))"
