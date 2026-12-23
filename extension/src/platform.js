// Поиск каталога платформы 1С с файлом справки shcntx_ru.hbk.
import fs from "node:fs";
import path from "node:path";

const HELP_FILE = "shcntx_ru.hbk";
const VERSION = /^\d+\.\d+\.\d+\.\d+$/;

function installRoots() {
  if (process.platform === "win32") {
    return [process.env.ProgramFiles, process.env["ProgramFiles(x86)"]].filter(Boolean).map((dir) => path.join(dir, "1cv8"));
  }
  return ["/opt/1cv8/x86_64", "/opt/1cv8/i386", "/opt/1cv8"];
}

function versionsNewestFirst(dir) {
  let names;
  try {
    names = fs.readdirSync(dir);
  } catch {
    return [];
  }
  return names.filter((name) => VERSION.test(name)).sort((a, b) => b.localeCompare(a, undefined, { numeric: true }));
}

/** Подходят каталог bin, каталог версии и общий каталог 1cv8: из него берётся самая новая версия со справкой. */
export function findPlatform(chosen, roots = installRoots()) {
  for (const root of chosen ? [chosen] : roots) {
    const versions = versionsNewestFirst(root).map((name) => path.join(root, name));
    for (const dir of [root, ...versions]) {
      for (const candidate of [dir, path.join(dir, "bin")]) {
        if (fs.existsSync(path.join(candidate, HELP_FILE))) return candidate;
      }
    }
  }
  throw new Error(
    chosen
      ? `в каталоге «${chosen}» нет файла справки ${HELP_FILE}. Выберите каталог платформы, например C:\\Program Files\\1cv8`
      : `платформа 1С не найдена. Укажите её каталог или адрес сервера в настройках расширения`,
  );
}
