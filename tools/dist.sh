#!/bin/sh
# Release archives for every target (DEVOPS_RND §3): a static binary, LICENSE and the READMEs
# in a folder; tar.gz for Linux, zip for Windows; SHA256SUMS.txt next to them.
#
#   sh tools/dist.sh v0.1.0 dist
set -eu

ver="${1:?usage: tools/dist.sh VERSION OUTDIR}"
out="${2:-dist}"
targets="linux/amd64 linux/arm64 windows/amd64 windows/arm64"

rm -rf "$out" "$out.stage"
mkdir -p "$out" "$out.stage"
out="$(cd "$out" && pwd)"
stage="$(cd "$out.stage" && pwd)"

for t in $targets; do
  os="${t%/*}" arch="${t#*/}"
  name="bunshinjutsu-$ver-$os-$arch"
  exe="bunshinjutsu"
  [ "$os" = windows ] && exe="bunshinjutsu.exe"
  mkdir -p "$stage/$name"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -trimpath -ldflags "-s -w -X main.version=$ver" -o "$stage/$name/$exe" ./cmd/bunshinjutsu
  cp LICENSE README.md README_RU.md "$stage/$name/"
  if [ "$os" = windows ]; then
    if command -v zip >/dev/null 2>&1; then
      (cd "$stage" && zip -q -9 -r "$out/$name.zip" "$name")
    else # Windows' own bsdtar writes zip too
      (cd "$stage" && tar -a -cf "$out/$name.zip" "$name")
    fi
  else
    chmod +x "$stage/$name/$exe"
    (cd "$stage" && tar -czf "$out/$name.tar.gz" "$name")
  fi
  echo "$name"
done

rm -rf "$stage"
(cd "$out" && sha256sum *.tar.gz *.zip > SHA256SUMS.txt && ls -l)
