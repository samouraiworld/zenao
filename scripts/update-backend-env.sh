#!/bin/sh
# Usage: sh scripts/update-backend-env.sh TARGET_NAME SOURCE_NAME [TARGET_NAME SOURCE_NAME]...
# Sets each TARGET_NAME in backend.env to the value of the environment
# variable SOURCE_NAME, in one write: either every value is set or backend.env
# is left as it was. Run from the deployment checkout. Arguments are variable
# names only: no credential is accepted as an argument.
# Disable both shell trace modes before reading credential data.
set +vx
set -eu

if [ "$#" -eq 0 ] || [ $(($# % 2)) -ne 0 ]; then
    printf '%s\n' 'Usage: update-backend-env.sh TARGET_NAME SOURCE_NAME [TARGET_NAME SOURCE_NAME]...' >&2
    exit 1
fi
for name in "$@"; do
    case "$name" in
    '' | [0-9]* | *[!A-Za-z0-9_]*)
        printf '%s\n' 'Variable names must be shell identifiers' >&2
        exit 1
        ;;
    esac
done
# The names travel to awk as one space-separated list: TARGET SOURCE ...
UPDATE_NAMES=$*
export UPDATE_NAMES

if ! awk 'BEGIN {
    n = split(ENVIRON["UPDATE_NAMES"], names, " ")
    for (i = 2; i <= n; i += 2) {
        value = ENVIRON[names[i]]
        if (value == "" || index(value, "\r") || index(value, "\n")) {
            print names[i] " must be a nonempty single line" > "/dev/stderr"
            exit 1
        }
    }
}' </dev/null; then
    exit 1
fi

if [ -L backend.env ] || { [ -e backend.env ] && [ ! -f backend.env ]; }; then
    printf '%s\n' 'Refusing a non-regular backend.env' >&2
    exit 1
fi

umask 077
env_tmp=$(mktemp backend.env.tmp.XXXXXX)
trap 'rm -f "$env_tmp"' 0
trap 'exit 1' HUP INT TERM

# Retain the existing file's mode; a new environment file starts private.
env_input=/dev/null
if [ -f backend.env ]; then
    cp -p backend.env "$env_tmp"
    env_input=backend.env
fi

# Credential bytes stay data in ENVIRON, not shell source, sed syntax or argv.
if ! awk '
    BEGIN {
        n = split(ENVIRON["UPDATE_NAMES"], names, " ")
        for (i = 1; i < n; i += 2) value[names[i]] = ENVIRON[names[i + 1]]
    }
    {
        eq = index($0, "=")
        name = eq ? substr($0, 1, eq - 1) : ""
        if (name in value) {
            if (!(name in done)) print name "=" value[name]
            done[name] = 1
            next
        }
        print
    }
    END {
        for (i = 1; i < n; i += 2)
            if (!(names[i] in done)) print names[i] "=" value[names[i]]
    }
' "$env_input" >"$env_tmp"; then
    printf '%s\n' 'Unable to prepare backend.env update' >&2
    exit 1
fi

mv "$env_tmp" backend.env
