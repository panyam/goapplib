#!/usr/bin/env bash
# goapplib and its four npm packages (@panyam/tsappkit, -solid, -dock and -walk) share one version, the
# one in VERSION, and so do the nested Go modules. Fails when a package.json says otherwise, when a
# nested module requires another of this repo's modules at a different version, and, given a tag
# (v0.6.0), when the tag says otherwise too.
# CI runs it on every PR; publish.yml runs it with the tag before publishing.
#
#   scripts/check-versions.sh [tag]
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
want=$(tr -d '[:space:]' < "$root/VERSION")
[ -n "$want" ] || { echo "VERSION is empty" >&2; exit 1; }

bad=0
for dir in tsappkit tsappkit-solid tsappkit-dock tsappkit-walk; do
  got=$(node -p "require('$root/$dir/package.json').version")
  if [ "$got" != "$want" ]; then
    echo "$dir/package.json is $got; VERSION is $want" >&2
    bad=1
  fi
done
# A nested module that requires another of this repo's modules requires it at vVERSION, since a
# release tags them all on one commit. Until then a replace in its go.mod points at the copy here.
for m in $("$root/scripts/go-modules.sh"); do
  reqs=$(cd "$root/$m" && go mod edit -json | node -e '
    const j = JSON.parse(require("fs").readFileSync(0, "utf8"));
    for (const r of j.Require || []) if (r.Path === "github.com/panyam/goapplib" || r.Path.startsWith("github.com/panyam/goapplib/")) console.log(r.Path + " " + r.Version);
  ')
  while read -r dep ver; do
    [ -z "$dep" ] && continue
    if [ "$ver" != "v$want" ]; then
      echo "$m/go.mod requires $dep $ver; VERSION is $want" >&2
      bad=1
    fi
  done <<< "$reqs"
done
# make tag-next tags the modules .dagbump.yaml lists, so a nested module missing from it ships
# untagged (telemetry in v0.8.28).
untagged=$("$root/scripts/go-modules.sh" | python3 -I -c '
import fnmatch, re, sys
globs = []
for line in open(sys.argv[1]):
    m = re.match(r"\s*-?\s*modules:\s*\[(.*)\]", line)
    if m:
        globs += [g.strip() for g in m.group(1).split(",")]
for mod in sys.stdin.read().split():
    if not any(fnmatch.fnmatchcase(mod, g) for g in globs):
        print(mod)
' "$root/.dagbump.yaml")
if [ -n "$untagged" ]; then
  echo "no .dagbump.yaml unit lists $(echo $untagged | tr ' ' ','), so a release won't tag it" >&2
  bad=1
fi
if [ $# -gt 0 ] && [ "${1#v}" != "$want" ]; then
  echo "tag $1 doesn't match VERSION's $want" >&2
  bad=1
fi
[ $bad = 0 ] && echo "all at $want"
exit $bad
