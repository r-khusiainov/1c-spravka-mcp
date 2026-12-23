import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { findPlatform } from "../src/platform.js";

function install(...files) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "1cv8-"));
  for (const file of files) {
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.writeFileSync(path.join(root, file), "");
  }
  return root;
}

test("из общего каталога берётся самая новая версия со справкой", () => {
  const root = install("8.3.9.2170/bin/shcntx_ru.hbk", "8.3.27.1606/bin/shcntx_ru.hbk", "8.5.1.100/bin/1cv8.exe", "common/1cestart.exe");
  assert.equal(findPlatform(root), path.join(root, "8.3.27.1606", "bin"));
  assert.equal(findPlatform("", ["/нет такого", root]), path.join(root, "8.3.27.1606", "bin"));
});

test("подходят каталог версии и каталог bin", () => {
  const root = install("8.3.27.1606/bin/shcntx_ru.hbk");
  const bin = path.join(root, "8.3.27.1606", "bin");
  assert.equal(findPlatform(path.dirname(bin)), bin);
  assert.equal(findPlatform(bin), bin);
});

test("без справки сообщение называет каталог и файл", () => {
  assert.throws(() => findPlatform("/нет такого"), /\/нет такого.*shcntx_ru\.hbk/);
  assert.throws(() => findPlatform("", []), /платформа 1С не найдена/);
});
