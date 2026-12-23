/*
 * Copyright (c) 2024-2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.presentation.mcp

import io.github.oshai.kotlinlogging.KotlinLogging
import io.modelcontextprotocol.spec.McpSchema.CallToolRequest
import io.modelcontextprotocol.spec.McpSchema.CallToolResult
import org.springaicommunity.mcp.annotation.McpTool
import org.springaicommunity.mcp.annotation.McpToolParam
import org.springframework.stereotype.Service
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.services.ContextSearchService
import ru.alkoleft.context.business.services.ResponseFormatterService
import ru.alkoleft.context.exceptions.DomainException
import ru.alkoleft.context.exceptions.InvalidSearchQueryException
import ru.alkoleft.context.exceptions.PlatformTypeNotFoundException
import ru.alkoleft.context.exceptions.TypeMemberNotFoundException

private val logger = KotlinLogging.logger {}

/**
 * Инструменты MCP. Все только читают справку.
 * McpTool отдаёт текст как есть; прежний Tool кодировал его строкой JSON.
 *
 * Обязательные параметры объявлены необязательными для Kotlin: иначе при пропуске агент видит внутреннюю ошибку Java.
 * Обязательность в схеме задаёт McpToolParam, проверяет [call]. CallToolRequest в схему не попадает.
 */
@Service
class PlatformContextMcpController(
    private val searchService: ContextSearchService,
    private val formatter: ResponseFormatterService,
) {
    @McpTool(
        name = "search",
        description =
            "Поиск в справке платформы 1С:Предприятие (синтакс-помощник), когда точное имя неизвестно. " +
                "Принимает имя, «Тип Член», «Тип.Член», английское имя или описание словами. Ответ — строка на элемент с сигнатурой.",
        annotations = McpTool.McpAnnotations(title = "Поиск в справке 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun search(
        @McpToolParam(description = "Что искать: «СтрЗаменить», «Запрос Выполнить», «заменить подстроку»")
        query: String?,
        @McpToolParam(required = false, description = "method, property или type; по умолчанию всё")
        type: String?,
        @McpToolParam(required = false, description = "Сколько результатов, 1–50; по умолчанию 5")
        limit: Int?,
        request: CallToolRequest,
    ): CallToolResult =
        call(request, listOf("query", "type", "limit"), required = 1) {
            query!!
            if (limit != null && limit < 1) throw InvalidSearchQueryException("limit — от 1 до 50, получено $limit")
            if (searchService.getApiType(type) == null && StartupReference.isPreprocessorQuery(query)) {
                return@call StartupReference.preprocessor.trim()
            }
            val effectiveLimit = limit?.coerceAtMost(50) ?: DEFAULT_LIMIT
            val result = searchService.searchAll(query, type, minOf(effectiveLimit + 1, 50))
            val found = formatter.formatSearchResults(result.take(effectiveLimit), result.size > effectiveLimit)
            if (result.isNotEmpty() && searchService.isUnknownName(query)) "Точного имени «${query.trim()}» в справке нет. Близкое:\n$found" else found
        }

    @McpTool(
        name = "info",
        description = "Карточка глобального метода, глобального свойства или типа (у типа — описание, конструкторы и список членов) по точному имени.",
        annotations = McpTool.McpAnnotations(title = "Карточка справки 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun getInfo(
        @McpToolParam(description = "Точное имя: «СтрЗаменить», «ТаблицаЗначений», «ВидДвиженияНакопления»")
        name: String?,
        @McpToolParam(required = false, description = "method, property или type; без него вид определяется сам")
        type: String?,
        @McpToolParam(required = false, description = "Только строки карточки с этим текстом — для длинных карточек")
        find: String?,
        request: CallToolRequest,
    ): CallToolResult =
        call(request, listOf("name", "type", "find"), required = 1) {
            name!!
            val kinds = if (searchService.getApiType(type) == null) listOf("method", "type", "property") else listOf(type!!)
            val found = kinds.mapNotNull { searchService.getInfo(name, it) }
            if (found.isEmpty()) {
                formatter.formatMember(null, suggestions = searchService.suggest(name))
            } else {
                found.joinToString("\n\n") { formatter.formatCard(it, find = find) }
            }
        }

    @McpTool(
        name = "getMember",
        description =
            "Полная карточка метода, свойства или события типа: сигнатура, параметры, результат, доступность, замена устаревшего. " +
                "Тип можно писать как в коде: «ДокументОбъект.ЗаказКлиента», «Справочники.Номенклатура», «ФоновыеЗадания»; объект конфигурации не проверяется. " +
                "Глобальные события — тип «ГлобальныйКонтекст».",
        annotations = McpTool.McpAnnotations(title = "Член типа 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun getMember(
        @McpToolParam(description = "Тип: «ТаблицаЗначений», «СправочникСсылка», «ФормаКлиентскогоПриложения»")
        typeName: String?,
        @McpToolParam(description = "Член: «Сортировать», «ПриОткрытии»")
        memberName: String?,
        @McpToolParam(required = false, description = "Только строки карточки с этим текстом — для длинных карточек")
        find: String?,
        request: CallToolRequest,
    ): CallToolResult =
        call(request, listOf("typeName", "memberName", "find"), required = 2, { e ->
            when (e) {
                is PlatformTypeNotFoundException -> searchService.suggest(typeName!!)
                is TypeMemberNotFoundException -> searchService.suggestMembers(typeName!!, memberName!!)
                else -> emptyList()
            }
        }) {
            val member = searchService.findMemberByTypeAndName(typeName!!, memberName!!)
            formatter.formatCard(member.definition, member.ownerName, find) + StartupReference.forMember(member.ownerName, member.definition.name)
        }

    @McpTool(
        name = "getMembers",
        description =
            "Список методов, свойств и событий типа с сигнатурами. У больших типов без filter — только имена. " +
                "Полные карточки нескольких членов сразу: detail=full вместе с filter.",
        annotations = McpTool.McpAnnotations(title = "Члены типа 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun getMembers(
        @McpToolParam(description = "Тип: «Запрос», «ТаблицаФормы», «ГлобальныйКонтекст»")
        typeName: String?,
        @McpToolParam(required = false, description = "Часть имени члена: «Строк», «При»")
        filter: String?,
        @McpToolParam(required = false, description = "brief (по умолчанию) или full")
        detail: String?,
        request: CallToolRequest,
    ): CallToolResult =
        call(request, listOf("typeName", "filter", "detail"), required = 1, { e -> if (e is PlatformTypeNotFoundException) searchService.suggest(typeName!!) else emptyList() }) {
            val full =
                when (detail?.trim()?.lowercase()) {
                    "full" -> true
                    null, "", "null", "brief" -> false
                    else -> throw InvalidSearchQueryException("detail — brief или full, получено «$detail»")
                }
            formatter.formatTypeMembers(searchService.getOwner(typeName!!), filter, full, searchService.findInExtensions(typeName, filter))
        }

    @McpTool(
        name = "getConstructors",
        description = "Варианты «Новый Тип(...)» с описанием параметров; действующие раньше устаревших.",
        annotations = McpTool.McpAnnotations(title = "Конструкторы типа 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun getConstructors(
        @McpToolParam(description = "Тип: «HTTPСоединение», «ТаблицаЗначений»")
        typeName: String?,
        request: CallToolRequest,
    ): CallToolResult =
        call(request, listOf("typeName"), required = 1, { e -> if (e is PlatformTypeNotFoundException) searchService.suggest(typeName!!) else emptyList() }) {
            val type = searchService.getType(typeName!!)
            formatter.formatConstructors(type.constructors, type.name, type.status.availability)
        }

    /**
     * Проверка параметров, обработка ошибок и строка журнала: инструмент, аргументы, время, размер ответа.
     * Первые [required] из [parameters] обязательны. Неизвестный параметр не мешает ответу, но назван в нём.
     * Ошибкой (isError) помечается неверный вызов или сбой; «не найдено» — обычный ответ.
     */
    private fun call(
        request: CallToolRequest,
        parameters: List<String>,
        required: Int,
        suggest: (Exception) -> List<Definition> = { emptyList() },
        block: () -> String,
    ): CallToolResult {
        val started = System.nanoTime()
        val arguments = request.arguments().orEmpty()
        val description = "${request.name()}(${parameters.joinToString("|") { arguments[it].toString() }})"
        var failed = false
        val response =
            try {
                parameters.take(required).filter { arguments[it] == null }.takeIf { it.isNotEmpty() }?.let { missing ->
                    throw InvalidSearchQueryException("не указан обязательный параметр ${missing.joinToString()}")
                }
                block()
            } catch (e: DomainException) {
                failed = e is InvalidSearchQueryException
                formatter.formatError(e, suggest(e))
            } catch (e: Exception) {
                failed = true
                logger.error(e) { "Ошибка инструмента $description" }
                formatter.formatError(e)
            }
        val unknown = arguments.keys - parameters.toSet()
        val note = if (unknown.isEmpty()) "" else "\n⚠️ Неизвестные параметры не учтены: ${unknown.joinToString()}. Есть: ${parameters.joinToString()}."
        logger.info { "$description ${(System.nanoTime() - started) / 1_000_000} мс, ${response.length} зн.${if (response.startsWith("❌")) ", не найдено" else ""}" }
        return CallToolResult.builder().addTextContent(response + note).isError(failed).build()
    }

    private companion object {
        const val DEFAULT_LIMIT = 5
    }
}
