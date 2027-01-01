#!/bin/sh
# Build Rally release binaries for all supported Unix targets and write checksums.txt.
# Verifies that all three harness plugin manifests match the root VERSION file.
#
# Usage: scripts/build-release.sh [output-dir]    (default: ./dist)
set -e

repo=$(cd "$(dirname "$0")/.." && pwd -P)
out="${1:-${repo}/dist}"
case "${out}" in
  /*) ;;
  *) out="$(pwd -P)/${out}" ;;
esac

version=$(tr -d ' \n\r\t' < "${repo}/VERSION")
if [ -z "${version}" ]; then
  echo "build-release: ${repo}/VERSION is empty" >&2
  exit 1
fi

for manifest in .claude-plugin/plugin.json .codex-plugin/plugin.json .antigravity-plugin/plugin.json; do
  if ! grep -q "\"version\": \"${version}\"" "${repo}/${manifest}"; then
    echo "build-release: ${manifest} version does not match VERSION (${version})" >&2
    exit 1
  fi
done

mkdir -p "${out}"
targets="darwin-arm64 darwin-amd64 linux-amd64 linux-arm64"
for target in ${targets}; do
  goos=${target%-*}
  goarch=${target#*-}
  (cd "${repo}" && CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X github.com/DoNotBugPlz/rally/internal/cli.Version=${version}" \
    -o "${out}/rally-${target}" ./cmd/rally)
  echo "${out}/rally-${target}"
done

if command -v sha256sum >/dev/null 2>&1; then
  (cd "${out}" && sha256sum rally-darwin-arm64 rally-darwin-amd64 rally-linux-amd64 rally-linux-arm64 > checksums.txt)
elif command -v shasum >/dev/null 2>&1; then
  (cd "${out}" && shasum -a 256 rally-darwin-arm64 rally-darwin-amd64 rally-linux-amd64 rally-linux-arm64 > checksums.txt)
else
  echo "build-release: neither sha256sum nor shasum found" >&2
  exit 1
fi

for legal in LICENSE THIRD_PARTY_LICENSES.txt; do
  if [ -f "${repo}/${legal}" ]; then
    cp "${repo}/${legal}" "${out}/${legal}"
  fi
done

echo "${out}/checksums.txt"
