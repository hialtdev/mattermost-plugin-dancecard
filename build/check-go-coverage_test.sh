#!/bin/sh
set -eu
profile=$(mktemp)
trap 'rm -f "$profile"' EXIT HUP INT TERM
check() {
    expected=$1
    actual=0
    sh build/check-go-coverage.sh "$profile" >/dev/null 2>&1 || actual=$?
    if [ "$actual" -ne "$expected" ]; then
        echo "Coverage gate returned $actual, expected $expected" >&2
        cat "$profile" >&2
        exit 1
    fi
}
printf 'mode: atomic\nexample/a.go:1.1,2.1 80 1\nexample/a.go:3.1,4.1 20 0\n' > "$profile"
check 0
printf 'mode: atomic\nexample/a.go:1.1,2.1 7999 1\nexample/a.go:3.1,4.1 2001 0\n' > "$profile"
check 1
printf 'mode: atomic\nexample/a.go:1.1,2.1 1 3\n' > "$profile"
check 0
printf 'mode: atomic\n' > "$profile"
check 1
printf 'not a profile\n' > "$profile"
check 1
printf 'mode: atomic\nmalformed\n' > "$profile"
check 1
printf 'mode: atomic\nexample/a.go:1.1,2.1 10 NaN\n' > "$profile"
check 1
# -coverpkg can repeat blocks for different test binaries. Count each block once
# and union coverage, including a zero-count record after a covered one.
printf 'mode: atomic\nexample/a.go:1.1,2.1 80 1\nexample/a.go:1.1,2.1 80 0\nexample/a.go:3.1,4.1 20 0\n' > "$profile"
check 0
printf 'mode: atomic\nexample/a.go:1.1,2.1 80 1\nexample/a.go:1.1,2.1 90 0\n' > "$profile"
check 1
echo 'Go coverage gate checks passed'
