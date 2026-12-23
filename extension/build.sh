#!/usr/bin/env bash
# Сборка расширения Claude Desktop: bash extension/build.sh <сервер.jar> [версия]
set -euo pipefail
jar=$(realpath "${1:?Укажите JAR сервера}")
cd "$(dirname "$0")"
version=${2:-$(node -p 'require("./manifest.json").version')}
npm ci --no-audit --no-fund --silent
rm -rf dist && mkdir -p dist/server
node -e 'const fs = require("fs"), m = JSON.parse(fs.readFileSync("manifest.json")); m.version = process.argv[1]; fs.writeFileSync("dist/manifest.json", JSON.stringify(m, null, 2))' "$version"
npx esbuild src/index.js --bundle --platform=node --target=node18 --format=esm --loader:.txt=text --log-level=warning \
  --define:EXTENSION_VERSION="\"$version\"" --outfile=dist/server/index.mjs \
  --banner:js="import { createRequire as __cr } from 'module'; const require = __cr(import.meta.url);"
cp "$jar" dist/server/1c-spravka-mcp.jar
cp ../LICENSE dist/
npx mcpb validate dist/manifest.json
npx mcpb pack dist "1c-spravka-mcp-$version.mcpb"
