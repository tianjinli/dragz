#!/usr/bin/env bash
# Core migration filenames are the version ledger.
#
# Each file is NNN_snake_name.sql. NNN is exactly three digits and is unique:
# a repeated prefix would collide in schema_migration and would make lexical
# order ambiguous for anyone keying on the number.
set -euo pipefail

cd "$(dirname "$0")/.."

shopt -s nullglob
files=(migrations/*.sql)
if [ "${#files[@]}" -eq 0 ]; then
  echo "check-migrations: no files in migrations/" >&2
  exit 1
fi

status=0
declare -A prefixes=()
for path in "${files[@]}"; do
  name="$(basename "$path")"
  if [[ ! "$name" =~ ^([0-9]{3})_([a-z0-9_]+)\.sql$ ]]; then
    echo "check-migrations: $name must match NNN_snake_name.sql" >&2
    status=1
    continue
  fi
  prefix="${BASH_REMATCH[1]}"
  if [ -n "${prefixes[$prefix]:-}" ]; then
    echo "check-migrations: prefix $prefix is used by ${prefixes[$prefix]} and $name" >&2
    status=1
    continue
  fi
  prefixes[$prefix]="$name"
done

if [ "$status" -ne 0 ]; then
  exit "$status"
fi
echo "check-migrations: ${#files[@]} files, prefixes unique"
