#!/usr/bin/env bash
# Checks every file under testdata/upstream against MANIFEST.sha256, and that nothing is there that the manifest does not list.
# build/verify-upstream.sh            verify
# build/verify-upstream.sh --update   rewrite the manifest after a deliberate refresh (see testdata/upstream/README.md)
set -euo pipefail
cd "$(dirname "$0")/../testdata/upstream"
list() { find . -type f ! -name MANIFEST.sha256 ! -name README.md | LC_ALL=C sort; }
if [ "${1:-}" = "--update" ]; then
  list | xargs -d '\n' sha256sum > MANIFEST.sha256
  echo "manifest rewritten: $(wc -l < MANIFEST.sha256) files"
  exit 0
fi
sha256sum --quiet -c MANIFEST.sha256
diff <(list) <(awk '{print $2}' MANIFEST.sha256 | LC_ALL=C sort) >/dev/null || { echo "testdata/upstream holds files the manifest does not list, or the reverse" >&2; exit 1; }
echo "upstream test inputs match their manifest: $(wc -l < MANIFEST.sha256) files"
