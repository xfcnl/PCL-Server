#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
if (($# == 0)); then set -- win-x64 win-arm64 linux-x64 linux-arm64 osx-x64 osx-arm64; fi
for rid in "$@"; do
  case "$rid" in
    win-x64|win-arm64|linux-x64|linux-arm64|osx-x64|osx-arm64) ;;
    *) echo "不支持的 RID: $rid" >&2; exit 2 ;;
  esac
done
for rid in "$@"; do
  for app in Desktop Web; do
    dest="artifacts/$rid/$app"
    mkdir -p "artifacts/$rid"
    stage=$(mktemp -d "artifacts/$rid/.publish.XXXXXX")
    trap 'rm -rf "$stage"' EXIT
    dotnet publish "PCL.Server.$app/PCL.Server.$app.csproj" -c Release -r "$rid" \
      --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true \
      -p:PublishTrimmed=false -p:DebugType=None -o "$stage"
    exe="PCL.Server.$app"
    if [[ $rid == win-* ]]; then exe+=.exe; fi
    test -s "$stage/$exe"
    if [[ $app == Web ]]; then test -s "$stage/wwwroot/index.html"; fi
    (
      cd "$stage"
      hash=(sha256sum)
      if ! command -v sha256sum >/dev/null; then hash=(shasum -a 256); fi
      find . -type f ! -name SHA256SUMS -print0 | xargs -0 "${hash[@]}" > SHA256SUMS
    )
    rm -rf "$dest"
    mv "$stage" "$dest"
    trap - EXIT
  done
done
