#!/usr/bin/env bash
# Сборка всех платформ в dist/: bash build.sh 2.0.0. Нужны Go 1.24 или новее и Python 3.
set -euo pipefail
cd "$(dirname "$0")"
version=${1:?Укажите версию}
go vet . && go test .
rm -rf dist && mkdir dist
for target in linux/amd64 linux/arm64 windows/amd64 darwin/arm64 darwin/amd64; do
  name="dist/1c-spravka-${target%/*}-${target#*/}"
  [[ $target == windows/* ]] && name="$name.exe"
  CGO_ENABLED=0 GOOS=${target%/*} GOARCH=${target#*/} go build -trimpath -ldflags "-s -w -X main.programVersion=$version" -o "$name" .
done
(cd dist && sha256sum * | tee SHA256SUMS)

# Расширение Claude Desktop для Windows: это архив ZIP с manifest.json и программой
python3 - "$version" <<'PY'
import json, sys, zipfile
version = sys.argv[1]
manifest = json.load(open("extension/manifest.json", encoding="utf-8"))
manifest["version"] = version
with zipfile.ZipFile(f"dist/1c-spravka-mcp-{version}.mcpb", "w", zipfile.ZIP_DEFLATED) as archive:
    archive.writestr("manifest.json", json.dumps(manifest, ensure_ascii=False, indent=2))
    archive.write("dist/1c-spravka-windows-amd64.exe", "server/1c-spravka.exe")
    archive.write("LICENSE", "LICENSE")
PY
