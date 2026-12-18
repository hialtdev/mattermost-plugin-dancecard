#!/bin/sh
# Include the license and notice files of all modules linked into server binaries.
set -eu

go_command=$1
output=$2
modules=$(mktemp)
trap 'rm -f "$modules"' EXIT HUP INT TERM

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
    CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} "$go_command" list -deps \
        -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./server >> "$modules"
done

append_notices() {
    module_name=$1
    module_dir=$2
    printf '\n--- %s ---\n' "$module_name"
    for notice_file in "$module_dir"/LICENSE* "$module_dir"/COPYING* "$module_dir"/NOTICE* "$module_dir"/PATENTS* "$module_dir"/license*; do
        if [ -f "$notice_file" ]; then
            printf '\n%s\n\n' "${notice_file##*/}"
            cat "$notice_file"
            printf '\n'
        fi
    done
}

{
    printf 'Third-party notices for Go code linked into Dancecard server binaries.\n'
    append_notices "Go standard library ($("$go_command" version))" "$("$go_command" env GOROOT)"
    sort -u "$modules" | while IFS='|' read -r module_name module_version module_dir; do
        if [ -n "$module_name" ]; then
            append_notices "$module_name $module_version" "$module_dir"
        fi
    done
} > "$output"
