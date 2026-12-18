#!/usr/bin/env bash
# Call a server's API as a test user.
# Usage: as.sh <name> <port> <user> <METHOD> <path> [json-body]
# Paths starting with /plugin go to the Dancecard API; others to /api/v4.
# Prints the HTTP status, then the body.
set -euo pipefail
name=$1 port=$2 user=$3 method=$4 path=$5 body=${6:-}
dir=$(dirname "$0")
base="http://127.0.0.1:$port"
tokfile="$dir/.$name-$user.token"
if [ ! -s "$tokfile" ]; then
  pw=$(awk -v u="$user" '$1 == u {print $2}' "$dir/$name-users.txt")
  curl -s -D - -o /dev/null -H 'Content-Type: application/json' \
    -d "{\"login_id\":\"$user\",\"password\":\"$pw\"}" "$base/api/v4/users/login" |
    awk 'tolower($1) == "token:" {print $2}' | tr -d '\r' > "$tokfile"
  chmod 600 "$tokfile"
fi
case $path in
  /plugin*) url="$base/plugins/dev.hialt.dancecard/api/v1${path#/plugin}" ;;
  *) url="$base/api/v4$path" ;;
esac
args=(-s -w '\n%{http_code}' -X "$method" -H "Authorization: Bearer $(cat "$tokfile")")
[ -n "$body" ] && args+=(-H 'Content-Type: application/json' -d "$body")
out=$(curl "${args[@]}" "$url")
echo "${out##*$'\n'}"
echo "${out%$'\n'*}"
