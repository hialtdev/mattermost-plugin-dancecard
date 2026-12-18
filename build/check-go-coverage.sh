#!/bin/sh
# Compare raw statement counts, not the rounded percentage from go tool cover.
set -eu
if [ "$#" -ne 1 ]; then
    echo "Usage: sh build/check-go-coverage.sh COVERPROFILE" >&2
    exit 1
fi
awk '
    NR == 1 {
        if ($0 !~ /^mode: (set|count|atomic)$/) { invalid = 1; exit }
        next
    }
    NF != 3 || $1 !~ /:[0-9]+\.[0-9]+,[0-9]+\.[0-9]+$/ || $2 !~ /^[0-9]+$/ || $3 !~ /^[0-9]+$/ { invalid = 1; exit }
    {
        if ($1 in statements && statements[$1] != $2) { invalid = 1; exit }
        statements[$1] = $2
        if ($3 > 0) hit[$1] = 1
    }
    END {
        for (block in statements) {
            total += statements[block]
            if (hit[block]) covered += statements[block]
        }
        if (invalid || total == 0) {
            print "Invalid or empty Go coverage profile" > "/dev/stderr"
            exit 1
        }
        printf "Go statement coverage: %.2f%% (%d/%d); required: 80%%\n", 100 * covered / total, covered, total
        if (100 * covered < 80 * total) exit 1
    }
' "$1"
