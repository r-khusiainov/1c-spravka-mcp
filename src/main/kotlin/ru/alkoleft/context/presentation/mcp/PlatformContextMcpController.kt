/*
 * Copyright (c) 2024-2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.presentation.mcp

import io.github.oshai.kotlinlogging.KotlinLogging
import org.springaicommunity.mcp.annotation.McpTool
import org.springaicommunity.mcp.annotation.McpToolParam
import org.springframework.stereotype.Service
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.services.ContextSearchService
import ru.alkoleft.context.business.services.ResponseFormatterService
import ru.alkoleft.context.exceptions.DomainException
import ru.alkoleft.context.exceptions.PlatformTypeNotFoundException
import ru.alkoleft.context.exceptions.TypeMemberNotFoundException

private val logger = KotlinLogging.logger {}

/**
 * Инструменты MCP. Все только читают справку.
 * McpTool отдаёт текст как есть; прежний Tool кодировал его строкой JSON.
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
        query: String,
        @McpToolParam(required = false, description = "method, property или type; по умолчанию всё")
        type: String? = null,
        @McpToolParam(required = false, description = "Сколько результатов, 1–50; по умолчанию 5")
        limit: Int? = null,
    ): String =
        call("search", "$query|$type|$limit") {
            if (searchService.getApiType(type) == null && StartupReference.isPreprocessorQuery(query)) {
                return@call StartupReference.preprocessor.trim()
            }
            val effectiveLimit = limit?.coerceIn(1, 50) ?: DEFAULT_LIMIT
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
        name: String,
        @McpToolParam(required = false, description = "method, property или type; без него вид определяется сам")
        type: String? = null,
    ): String =
        call("info", "$name|$type") {
            val kinds = if (searchService.getApiType(type) == null) listOf("method", "type", "property") else listOf(type!!)
            val found = kinds.mapNotNull { searchService.getInfo(name, it) }
            if (found.isEmpty()) {
                formatter.formatMember(null, suggestions = searchService.suggest(name))
            } else {
                found.joinToString("\n\n") { formatter.formatMember(it) }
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
        typeName: String,
        @McpToolParam(description = "Член: «Сортировать», «ПриОткрытии»")
        memberName: String,
    ): String =
        call("getMember", "$typeName|$memberName", { e ->
            when (e) {
                is PlatformTypeNotFoundException -> searchService.suggest(typeName)
                is TypeMemberNotFoundException -> searchService.suggestMembers(searchService.getOwner(typeName), memberName)
                else -> emptyList()
            }
        }) {
            val member = searchService.findMemberByTypeAndName(typeName, memberName)
            formatter.formatMember(member.definition, member.ownerName) + StartupReference.forMember(member.ownerName, member.definition.name)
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
        typeName: String,
        @McpToolParam(required = false, description = "Часть имени члена: «Строк», «При»")
        filter: String? = null,
        @McpToolParam(required = false, description = "brief (по умолчанию) или full")
        detail: String? = null,
    ): String =
        call("getMembers", "$typeName|$filter|$detail", { e -> if (e is PlatformTypeNotFoundException) searchService.suggest(typeName) else emptyList() }) {
            formatter.formatTypeMembers(searchService.getOwner(typeName), filter, detail.equals("full", ignoreCase = true))
        }

    @McpTool(
        name = "getConstructors",
        description = "Варианты «Новый Тип(...)» с описанием параметров; действующие раньше устаревших.",
        annotations = McpTool.McpAnnotations(title = "Конструкторы типа 1С", readOnlyHint = true, destructiveHint = false, idempotentHint = true, openWorldHint = false),
    )
    fun getConstructors(
        @McpToolParam(description = "Тип: «HTTPСоединение», «ТаблицаЗначений»")
        typeName: String,
    ): String =
        call("getConstructors", typeName, { e -> if (e is PlatformTypeNotFoundException) searchService.suggest(typeName) else emptyList() }) {
            val type = searchService.getType(typeName)
            formatter.formatConstructors(type.constructors, type.name)
        }

    /** Общая обработка ошибок и строка журнала: инструмент, аргументы, время, размер ответа. */
    private fun call(
        tool: String,
        arguments: String,
        suggest: (Exception) -> List<Definition> = { emptyList() },
        block: () -> String,
    ): String {
        val started = System.nanoTime()
        val response =
            try {
                block()
            } catch (e: DomainException) {
                formatter.formatError(e, suggest(e))
            } catch (e: Exception) {
                logger.error(e) { "Ошибка инструмента $tool($arguments)" }
                formatter.formatError(e)
            }
        logger.info { "$tool($arguments) ${(System.nanoTime() - started) / 1_000_000} мс, ${response.length} зн.${if (response.startsWith("❌")) ", не найдено" else ""}" }
        return response
    }

    private companion object {
        const val DEFAULT_LIMIT = 5
    }
}
