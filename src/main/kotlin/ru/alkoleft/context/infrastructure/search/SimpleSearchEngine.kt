/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.infrastructure.search

import io.github.oshai.kotlinlogging.KotlinLogging
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.apiStatus
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.valueobjects.ApiType
import ru.alkoleft.context.business.valueobjects.SearchQuery
import ru.alkoleft.context.exceptions.AmbiguousTypeException
import ru.alkoleft.context.infrastructure.persistent.storage.PlatformContextStorage
import ru.alkoleft.context.infrastructure.search.indexes.HashIndex
import ru.alkoleft.context.infrastructure.search.indexes.Indexes
import ru.alkoleft.context.infrastructure.search.indexes.StartWithIndex

private val logger = KotlinLogging.logger {}

class SimpleSearchEngine(
    val context: PlatformContextStorage,
) : SearchEngine {
    private val hashIndexes =
        Indexes(
            methods = HashIndex(),
            properties = HashIndex(),
            types = HashIndex(),
        )
    private val startWithIndexes =
        Indexes(
            methods = StartWithIndex(),
            properties = StartWithIndex(),
            types = StartWithIndex(),
        )

    private var typeNames = TypeNames(emptyList())
    private val compoundTypeSearch = CompoundTypeSearch(startWithIndexes)
    private val typeMemberSearch = TypeMemberSearch { typeNames.owners(it) }
    private val regularSearch = RegularSearch(startWithIndexes) { typeNames.candidates(it) }
    private var textIndex = TextIndex(emptyList(), emptyList(), emptyList())

    override fun initialize(context: PlatformContextStorage) {
        logger.info { "Инициализация поисковых индексов..." }

        try {
            context.load()
            typeNames = TypeNames(context.types, context.properties)
            textIndex = TextIndex(context.types, context.methods, context.properties)
            hashIndexes.load(context)
            startWithIndexes.load(context)

            logger.info {
                "Поисковые индексы успешно инициализированы: " +
                    "типы=${hashIndexes.types.size}, " +
                    "методы=${hashIndexes.methods.size}, " +
                    "свойства=${hashIndexes.properties.size}"
            }
        } catch (ex: Exception) {
            logger.error(ex) { "Ошибка при инициализации поисковых индексов" }
            throw RuntimeException("Не удалось инициализировать поисковые индексы", ex)
        }
    }

    fun <T> initializeIfNeed(block: () -> T): T {
        synchronized(this) {
            if (hashIndexes.types.isEmpty()) {
                initialize(context)
            }
        }
        return block()
    }

    override fun search(searchQuery: SearchQuery): List<Definition> =
        initializeIfNeed { search(searchQuery.query, searchQuery.maxResults, searchQuery.apiType) }

    override fun findType(name: String) = initializeIfNeed { single(name, typeNames.candidates(name)) }

    override fun findOwner(name: String) = initializeIfNeed { single(name, typeNames.owners(name)) }

    override fun findOwners(name: String) = initializeIfNeed { typeNames.owners(name) }

    private fun single(
        name: String,
        candidates: List<PlatformTypeDefinition>,
    ): PlatformTypeDefinition? {
        if (candidates.size > 1) {
            throw AmbiguousTypeException(name, candidates.map { it.name })
        }
        return candidates.singleOrNull()
    }

    override fun findProperty(name: String) = initializeIfNeed { hashIndexes.properties.get(name).firstOrNull() ?: global(name, ApiType.PROPERTY) }

    override fun findMethod(name: String) = initializeIfNeed { hashIndexes.methods.get(name).firstOrNull() ?: global(name, ApiType.METHOD) }

    override fun findSimilar(
        name: String,
        type: ApiType?,
    ) = initializeIfNeed { textIndex.similar(name, type) }

    override fun isKnownName(name: String) = initializeIfNeed { textIndex.contains(name) || typeNames.candidates(name).isNotEmpty() }

    override fun findMembers(name: String) = initializeIfNeed { textIndex.exact(name, null).filter { it.owner != null }.ifEmpty { textIndex.enumValues(name) } }

    override fun findExtensions(type: PlatformTypeDefinition) = initializeIfNeed { typeNames.extensions(type) }

    /** Глобальный элемент по английскому имени. */
    private inline fun <reified T : Definition> global(
        name: String,
        type: ApiType,
    ): T? = textIndex.exact(name, type).firstOrNull { it.owner == null } as? T

    override fun findTypeMember(
        type: PlatformTypeDefinition,
        memberName: String,
    ): Definition? {
        val memberName = memberName.lowercase()
        // Поиск среди методов
        return initializeIfNeed {
            type.methods
                .find { it.name.lowercase() == memberName || it.nameEn.lowercase() == memberName }
                ?: type.properties
                    .find { it.name.lowercase() == memberName || it.nameEn.lowercase() == memberName }
                ?: type.events
                    .find { it.name.lowercase() == memberName || it.nameEn.lowercase() == memberName }
        }
    }

    fun search(
        query: String,
        limit: Int?,
        type: ApiType? = null,
    ): List<Definition> {
        val effectiveLimit = limit ?: 10
        // Нормализация запроса
        val normalizedQuery = normalize(query)

        // Поиск в соответствующих индексах
        val searchResults = performIntelligentSearch(normalizedQuery, query, type)

        return searchResults.take(minOf(effectiveLimit, 50))
    }

    /** «Запрос.Выполнить» — то же, что «Запрос Выполнить»; имена типов с точкой не меняются. */
    private fun normalize(query: String): String {
        val trimmed = query.trim()
        if ('.' !in trimmed || typeNames.candidates(trimmed).isNotEmpty()) return trimmed.lowercase()
        val owner = trimmed.substringBeforeLast('.')
        val spaced = if (typeNames.owners(owner).isNotEmpty()) "$owner ${trimmed.substringAfterLast('.')}" else trimmed.replace('.', ' ')
        return spaced.trim().lowercase()
    }

    private fun performIntelligentSearch(
        query: String,
        original: String,
        type: ApiType?,
    ): List<Definition> {
        val words = query.split("\\s+".toRegex()).filter { it.isNotBlank() }

        if (words.isEmpty()) return emptyList()

        // Все возможные типы поиска с приоритетами
        val searchResults = mutableListOf<SearchResult>()

        // 1. Поиск составных типов (compound-type search) - приоритет 1
        if (words.size >= 2 && (type == null || type == ApiType.TYPE)) {
            searchResults.addAll(compoundTypeSearch.search(query))
        }

        // 2. Поиск "тип.элемент" (type-member search) - приоритет 2
        if (words.size >= 2) {
            searchResults.addAll(typeMemberSearch.search(query, type))
        }

        // 3. Обычный поиск (regular search) - приоритет 3
        searchResults.addAll(regularSearch.search(query, type))

        // Точное имя (русское или английское) у глобальных элементов и у членов любых типов
        searchResults.addAll(textIndex.exact(query, type).map { SearchResult(it, if (it.owner == null) 0 else 2, 0, "exact-name") })

        // Значение перечисления (HS256) — только если с таким именем больше ничего нет: «Авто» есть у десятков перечислений
        if (searchResults.isEmpty() && (type == null || type == ApiType.PROPERTY)) {
            searchResults.addAll(textIndex.enumValues(query).map { SearchResult(it, 2, 0, "enum-value") })
        }

        // 4. Поиск по словам имени и описания; регистр исходного запроса нужен, чтобы разбить СоставноеИмя
        // К точному или префиксному совпадению одного слова посторонние элементы не добавляются.
        if (words.size > 1 || searchResults.isEmpty()) {
            searchResults.addAll(textIndex.text(original, type).map { SearchResult(it, 4, 0, "text") })
        }

        // 5. Похожие имена — только когда остальное ничего не дало или совпали лишь слова описаний
        if (words.size == 1 && searchResults.none { it.priority < 4 }) {
            searchResults.addAll(textIndex.similar(query, type).map { SearchResult(it, 3, 0, "similar") })
        }

        // Удаление дубликатов и сортировка по приоритету.
        // Внутри одного вида совпадения элементы «только толстый клиент» (обычные формы и т.п.)
        // опускаются ниже: новая разработка ведётся на управляемых формах.
        return searchResults
            .sortedWith(
                compareBy<SearchResult> { it.priority }
                    .thenBy { if (it.priority < 4 && it.item.apiStatus.isThickClientOnly) 1 else 0 }
                    .thenByDescending { it.wordsMatched },
            )
            .distinctBy { Triple(it.item::class, it.item.owner, it.item.name) }
            .map { it.item }
    }

    /**
     * Результат поиска с метаданными для сортировки
     */
    data class SearchResult(
        val item: Definition,
        val priority: Int, // 1-4, где 1 - высший приоритет
        val wordsMatched: Int, // количество совпавших слов для приоритета
        val matchType: String, // тип совпадения
    )
}

fun Indexes.load(context: PlatformContextStorage) {
    properties.load(
        context.properties,
        PropertyDefinition::name,
    )
    methods.load(
        context.methods,
        MethodDefinition::name,
    )
    types.load(
        context.types,
        PlatformTypeDefinition::name,
    )
}
