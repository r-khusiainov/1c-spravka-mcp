// Расширение Claude Desktop: передаёт вызовы инструментов серверу 1c-spravka-mcp.
// Если задан адрес, сервер работает в сети; иначе запускается JAR из расширения.
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { Server } from "@modelcontextprotocol/sdk/server/index.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { CallToolRequestSchema, ListToolsRequestSchema } from "@modelcontextprotocol/sdk/types.js";
import MANIFEST from "../manifest.json" with { type: "json" };
import INSTRUCTIONS from "./instructions.txt";
import { findPlatform } from "./platform.js";
import TOOLS from "./tools.snapshot.json" with { type: "json" };

// Незаполненная настройка может прийти нераскрытой: ${user_config.server_url}
/* global EXTENSION_VERSION -- подставляет build.sh */
const setting = (name) => {
  const value = (process.env[name] || "").trim();
  return value.startsWith("${") ? "" : value;
};
const SERVER_URL = setting("SPRAVKA_SERVER_URL");
const PLATFORM = setting("SPRAVKA_PLATFORM_PATH");
const JAVA = setting("SPRAVKA_JAVA_PATH");
const JAR = path.join(path.dirname(fileURLToPath(import.meta.url)), "1c-spravka-mcp.jar");
const log = (...parts) => console.error("[1c-spravka]", ...parts); // stdout занят протоколом

let connection = null;

function remoteTransport() {
  let url;
  try {
    url = new URL(SERVER_URL);
  } catch {
    throw new Error(`адрес «${SERVER_URL}» неверен, нужен вид http://<сервер>:<порт>/mcp`);
  }
  if (!["http:", "https:"].includes(url.protocol)) throw new Error("адрес сервера должен начинаться с http:// или https://");
  return new StreamableHTTPClientTransport(url);
}

function localTransport() {
  const platform = findPlatform(PLATFORM);
  const command = JAVA || (process.env.JAVA_HOME ? path.join(process.env.JAVA_HOME, "bin", "java") : "java");
  log("запуск сервера, справка:", platform);
  const transport = new StdioClientTransport({
    command,
    args: ["-Xmx512m", "-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8", "-jar", JAR, "--mode", "stdio", "--platform-path", platform],
    env: { ...process.env, LOG_FILE: path.join(os.tmpdir(), "1c-spravka-mcp.log") },
    stderr: "pipe",
  });
  transport.errors = "";
  transport.stderr.on("data", (chunk) => { transport.errors = (transport.errors + chunk).slice(-4000); });
  return transport;
}

function explain(error, transport) {
  if (error?.code === "ENOENT") return new Error("Java не найдена. Установите Java 17 или новее либо укажите путь к ней в настройках расширения");
  if (transport?.errors?.includes("UnsupportedClassVersionError")) {
    return new Error("нужна Java 17 или новее. Установите её или укажите путь к ней в настройках расширения");
  }
  if (SERVER_URL && error?.message === "fetch failed") return new Error(`сервер ${SERVER_URL} не отвечает (${error.cause?.code || "нет соединения"})`);
  return error;
}

function connect() {
  if (connection) return connection;
  const attempt = (async () => {
    const transport = SERVER_URL ? remoteTransport() : localTransport();
    const client = new Client({ name: MANIFEST.name, version: EXTENSION_VERSION });
    client.onclose = () => { if (connection === attempt) connection = null; };
    client.onerror = (error) => log("ошибка соединения:", error?.message || error);
    try {
      await client.connect(transport);
    } catch (error) {
      throw explain(error, transport);
    }
    return client;
  })();
  connection = attempt;
  attempt.catch(() => { if (connection === attempt) connection = null; });
  return attempt;
}

async function disconnect() {
  const current = connection;
  connection = null;
  try { await (await current)?.close(); } catch { /* соединения уже нет */ }
}

// Повтор нужен, если готовое соединение оборвалось: сервер перезапустили или процесс завершился.
async function withServer(action) {
  const wasConnected = connection !== null;
  try {
    return await action(await connect());
  } catch (error) {
    if (!wasConnected) throw error;
    log("переподключение:", error?.message || error);
    await disconnect();
    return action(await connect());
  }
}

const server = new Server({ name: MANIFEST.name, title: MANIFEST.display_name, version: EXTENSION_VERSION }, { capabilities: { tools: {} }, instructions: INSTRUCTIONS.trim() });

// Список известен заранее: Claude Desktop не ждёт, пока сервер загрузит справку.
server.setRequestHandler(ListToolsRequestSchema, async () => ({ tools: TOOLS }));

server.setRequestHandler(CallToolRequestSchema, async ({ params }) => {
  try {
    return await withServer((client) => client.callTool(params, undefined, { timeout: 120_000 }));
  } catch (error) {
    return { isError: true, content: [{ type: "text", text: `❌ Справка 1С недоступна: ${error?.message || error}.` }] };
  }
});

const shutdown = async () => { await disconnect(); process.exit(0); };
process.on("SIGINT", shutdown);
process.on("SIGTERM", shutdown);
process.stdin.on("close", shutdown);

await server.connect(new StdioServerTransport());
connect().catch((error) => log(error?.message || error)); // загружаем справку до первого вопроса
