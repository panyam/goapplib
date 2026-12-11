#!/usr/bin/env bash
# The otelhub image and the telemetry-hub Helm chart (#341).
#
#   scripts/otelhub-publish.sh check           build the image here, and package and render the chart; CI runs it
#   scripts/otelhub-publish.sh publish vX.Y.Z  push the image for amd64 and arm64, and the chart, to ghcr.io
#
# The chart in the checkout is version 0.0.0, and its image tag is "unreleased". Packaging stamps both with
# the release, so an app that depends on telemetry-hub 0.8.27 runs ghcr.io/panyam/goapplib-otelhub:v0.8.27.
# publish needs `docker login ghcr.io` and `helm registry login ghcr.io` first; otelhub.yml does both.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
image=ghcr.io/panyam/goapplib-otelhub
charts=oci://ghcr.io/panyam/charts

# package <version> <dir>: writes telemetry-hub-<version>.tgz into dir, its image tag set to v<version>.
package() {
  local ver=$1 out=$2 work
  work=$(mktemp -d)
  cp -R telemetry/charts/telemetry-hub "$work/"
  perl -pi -e "s/(define \"telemetry-hub.version\" -\}\})unreleased/\\1v$ver/" "$work/telemetry-hub/templates/_hub.tpl"
  grep -q "telemetry-hub.version\" -}}v$ver{{" "$work/telemetry-hub/templates/_hub.tpl" || { echo "didn't stamp v$ver into _hub.tpl" >&2; exit 1; }
  helm package "$work/telemetry-hub" --version "$ver" --destination "$out" >/dev/null
  rm -rf "$work"
}

case "${1:-}" in
  check)
    ver=$(tr -d '[:space:]' < VERSION)
    docker build -q -f telemetry/cmd/otelhub/Dockerfile -t goapplib-otelhub:check telemetry >/dev/null
    docker run --rm goapplib-otelhub:check --help 2>&1 | grep -q -- '-upstream' || { echo "the image's otelhub didn't print its flags" >&2; exit 1; }
    out=$(mktemp -d)
    package "$ver" "$out"
    # A stub app renders the packaged chart with no tag set, and must get the release's image.
    mkdir -p "$out/app/templates" "$out/app/charts"
    cp "$out/telemetry-hub-$ver.tgz" "$out/app/charts/"
    printf 'apiVersion: v2\nname: app\nversion: 0.1.0\ndependencies:\n  - name: telemetry-hub\n    version: %s\n' "$ver" > "$out/app/Chart.yaml"
    printf '{{ include "telemetry-hub.deployment" . }}\n' > "$out/app/templates/hub.yaml"
    helm template app "$out/app" | grep -q "image: \"$image:v$ver\"" || { echo "the packaged chart doesn't run $image:v$ver" >&2; exit 1; }
    rm -rf "$out"
    echo "otelhub image builds; telemetry-hub $ver packages and runs $image:v$ver"
    ;;
  publish)
    tag=${2:-}
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: $0 publish vX.Y.Z" >&2; exit 2; }
    scripts/check-versions.sh "$tag"
    ver=${tag#v}
    docker buildx build --platform linux/amd64,linux/arm64 -f telemetry/cmd/otelhub/Dockerfile \
      -t "$image:$tag" -t "$image:latest" --push telemetry
    out=$(mktemp -d)
    package "$ver" "$out"
    helm push "$out/telemetry-hub-$ver.tgz" "$charts"
    rm -rf "$out"
    ;;
  *) echo "usage: $0 check | publish vX.Y.Z" >&2; exit 2 ;;
esac
