package ru.alkoleft.context.platform.mcp.integration

import com.fasterxml.jackson.databind.JsonNode
import com.fasterxml.jackson.databind.ObjectMapper
import org.junit.jupiter.api.AfterAll
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestInstance
import org.springframework.boot.builder.SpringApplicationBuilder
import ru.alkoleft.context.McpServerApplication
import java.net.URI
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse

/**
 * Договор с клиентами по HTTP: имена и параметры инструментов, пометка «только чтение», работа без сессии.
 * На него опираются клиенты MCP; изменение договора требует их обновления.
 */
@TestInstance(TestInstance.Lifecycle.PER_CLASS)
class McpHttpContractTest {
    private val application =
        SpringApplicationBuilder(McpServerApplication::class.java)
            .profiles("http")
            .run("--server.port=0", "--MCP_ALLOWED_ORIGINS=https://tools.example")
    private val url = URI("http://127.0.0.1:${application.environment.getProperty("local.server.port")}/mcp")
    private val http = HttpClient.newHttpClient()
    private val json = ObjectMapper()

    @AfterAll
    fun stop() = application.close()

    @Test
    fun `tools keep names and parameters`() {
        val tools = request("tools/list", emptyMap<String, Any>())["result"]["tools"].associateBy { it["name"].asText() }
        val contract =
            mapOf(
                "search" to (listOf("query") to listOf("type", "limit")),
                "info" to (listOf("name") to listOf("type", "find")),
                "getMember" to (listOf("typeName", "memberName") to listOf("find")),
                "getMembers" to (listOf("typeName") to listOf("filter", "detail")),
                "getConstructors" to (listOf("typeName") to emptyList()),
            )
        assertEquals(contract.keys, tools.keys)
        for ((name, parameters) in contract) {
            val tool = tools.getValue(name)
            val schema = tool["inputSchema"]
            assertEquals(parameters.first.toSet(), schema["required"].map { it.asText() }.toSet(), name)
            assertEquals((parameters.first + parameters.second).toSet(), schema["properties"].fieldNames().asSequence().toSet(), name)
            assertTrue(tool["annotations"]["readOnlyHint"].asBoolean(), name)
            assertFalse(tool["annotations"]["destructiveHint"].asBoolean(), name)
            // Предел Claude Code для описания инструмента, загруженного сразу
            assertTrue(tool["description"].asText().length in 20..4_096, name)
        }
    }

    @Test
    fun `initialize works and does not create a session`() {
        val parameters = mapOf("protocolVersion" to "2025-06-18", "capabilities" to emptyMap<String, Any>(), "clientInfo" to mapOf("name" to "test", "version" to "1"))
        val response = send("initialize", parameters)
        assertEquals(200, response.statusCode())
        assertTrue(response.headers().firstValue("Mcp-Session-Id").isEmpty)
    }

    @Test
    fun `clients of newer protocol versions can connect`() {
        val capabilities = mapOf("elicitation" to mapOf("form" to emptyMap<String, Any>(), "url" to emptyMap<String, Any>()), "future" to mapOf("a" to 1))
        val client = mapOf("name" to "test", "version" to "1", "future" to true)
        val answer = request("initialize", mapOf("protocolVersion" to "2025-11-25", "capabilities" to capabilities, "clientInfo" to client))
        assertTrue(answer.path("result").path("serverInfo").has("name"), answer.toString())
    }

    @Test
    fun `call without session returns plain text`() {
        val answer = call("getMember", mapOf("typeName" to "ДокументОбъект.ЗаказКлиента", "memberName" to "Записать"))
        assertTrue(answer.startsWith("ДокументОбъект.<Имя документа>.Записать("), answer.take(200))
        assertTrue("\n" in answer && "\\n" !in answer, "ответ закодирован строкой JSON")
    }

    @Test
    fun `calls of older clients still work`() {
        for (type in listOf("null", "all", "method")) {
            assertTrue("СтрЗаменить" in call("search", mapOf("query" to "СтрЗаменить", "type" to type, "limit" to 10)), type)
        }
        assertTrue("СтрЗаменить" in call("info", mapOf("name" to "СтрЗаменить", "type" to "method")))
    }

    @Test
    fun `mistake returns a hint instead of a failure`() {
        val answer = call("getMember", mapOf("typeName" to "ТаблицаЗначенй", "memberName" to "Сортировать"))
        assertTrue("❌" in answer && "ТаблицаЗначений" in answer, answer)
    }

    @Test
    fun `wrong call is an error with a clear text`() {
        val calls =
            listOf(
                Triple("search", emptyMap<String, Any>(), "не указан обязательный параметр query"),
                Triple("getMember", mapOf("typeName" to "Массив"), "не указан обязательный параметр memberName"),
                Triple("search", mapOf("query" to "Массив", "limit" to -1), "limit — от 1 до 50"),
                Triple("search", mapOf("query" to "Массив", "type" to "абв"), "Неизвестный тип 'абв'"),
                Triple("getMembers", mapOf("typeName" to "Массив", "detail" to "абв"), "detail — brief или full"),
            )
        for ((tool, arguments, text) in calls) {
            val result = result(tool, arguments)
            assertTrue(result["isError"].asBoolean(), "$tool$arguments")
            assertTrue(text in result["content"].single()["text"].asText(), result.toString())
        }
        // «Не найдено» — ответ справки, а не сбой
        assertFalse(result("getMembers", mapOf("typeName" to "Абракадабра"))["isError"].asBoolean())
    }

    @Test
    fun `unknown parameter is named in the answer`() {
        val answer = call("search", mapOf("query" to "Запрос", "limt" to 1))
        assertTrue("Неизвестные параметры не учтены: limt" in answer && "тип Запрос" in answer, answer)
    }

    @Test
    fun `foreign web page is rejected`() {
        val expected =
            mapOf(
                "https://evil.example" to 403,
                "http://localhost.evil.example" to 403,
                "null" to 403,
                "http://localhost:6274" to 200,
                "https://tools.example" to 200,
            )
        for ((origin, status) in expected) {
            assertEquals(status, send("tools/list", emptyMap<String, Any>(), origin).statusCode(), origin)
        }
    }

    private fun call(
        tool: String,
        arguments: Map<String, Any>,
    ): String = result(tool, arguments)["content"].single()["text"].asText()

    private fun result(
        tool: String,
        arguments: Map<String, Any>,
    ): JsonNode = request("tools/call", mapOf("name" to tool, "arguments" to arguments))["result"]

    private fun request(
        method: String,
        parameters: Any,
    ): JsonNode {
        val response = send(method, parameters)
        assertEquals(200, response.statusCode(), response.body())
        val body = response.body().lines().firstOrNull { it.startsWith("data:") }?.removePrefix("data:") ?: response.body()
        return json.readTree(body)
    }

    private fun send(
        method: String,
        parameters: Any,
        origin: String? = null,
    ): HttpResponse<String> {
        val body = json.writeValueAsString(mapOf("jsonrpc" to "2.0", "id" to 1, "method" to method, "params" to parameters))
        val request =
            HttpRequest
                .newBuilder(url)
                .header("Content-Type", "application/json")
                .header("Accept", "application/json, text/event-stream")
                .POST(HttpRequest.BodyPublishers.ofString(body))
                .apply { origin?.let { header("Origin", it) } }
                .build()
        return http.send(request, HttpResponse.BodyHandlers.ofString())
    }
}
