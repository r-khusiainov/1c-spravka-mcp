/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.business.services

import io.github.oshai.kotlinlogging.KotlinLogging
import org.springframework.stereotype.Service
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.Signature
import ru.alkoleft.context.business.persistent.PlatformContextRepository
import ru.alkoleft.context.business.valueobjects.ApiType
import ru.alkoleft.context.exceptions.AmbiguousTypeException
import ru.alkoleft.context.exceptions.InvalidSearchQueryException
import ru.alkoleft.context.exceptions.PlatformTypeNotFoundException
import ru.alkoleft.context.exceptions.TypeMemberNotFoundException

@Service
class ContextSearchService(
    private val repository: PlatformContextRepository,
) {
    private val logger = KotlinLogging.logger {}

    fun searchAll(
        query: String,
        type: String? = null,
        limit: Int? = null,
    ): List<Definition> {
        logger.debug { "searchAll called with query='$query', type='$type', limit='$limit'" }
        if (query.isBlank()) {
            logger.warn { "searchAll: query is blank" }
            throw InvalidSearchQueryException("Запрос не может быть пустым")
        }
        val effectiveLimit = limit?.coerceIn(1, 50) ?: 10
        val apiType = getApiType(type)
        val result = repository.search(query, effectiveLimit, apiType)
        if (apiType == null) {
            val event = repository.findType("ГлобальныйКонтекст")?.events
                ?.firstOrNull { it.name.equals(query.trim(), ignoreCase = true) }
            if (event != null) {
                return (listOf(event) + result.filterNot { it == event }).take(effectiveLimit)
            }
        }
        logger.debug { "searchAll result size: ${result.size}" }
        return result
    }

    fun getInfo(
        name: String,
        type: String,
    ): Definition? {
        logger.debug { "getInfo called with name='$name', type='$type'" }
        if (name.isBlank() || type.isBlank()) {
            logger.warn { "getInfo: name or type is blank" }
            throw InvalidSearchQueryException("Имя элемента и тип элемента не могут быть пустыми")
        }

        val apiType = getApiType(type)
        val result =
            when (apiType) {
                ApiType.TYPE -> repository.findType(name)
                ApiType.PROPERTY -> repository.findProperty(name)
                ApiType.METHOD -> repository.findMethod(name)
                else -> throw InvalidSearchQueryException("Получение информации для типа '$type' не поддерживается")
            }
        return result
    }

    /** Запрос похож на одно имя, но такого имени в справке нет. */
    fun isUnknownName(query: String) = query.isNotBlank() && query.trim().none { it.isWhitespace() || it == '.' } && !repository.isKnownName(query)

    /** Подсказка после неудачного точного запроса: члены типов с этим именем, затем похожие имена. */
    fun suggest(name: String): List<Definition> {
        val found = (repository.findMembers(name).take(5) + repository.findSimilar(name)).take(5)
        if (found.isNotEmpty() || '.' !in name) return found
        // «Запрос.Выполнить» вместо отдельных типа и члена; «Справочнки.Номенклатура» с опечаткой в первой части
        val member = name.substringAfterLast('.')
        return repository
            .findOwners(name.substringBeforeLast('.'))
            .mapNotNull { repository.findTypeMember(it, member) }
            .ifEmpty { repository.findSimilar(name.substringBefore('.')) }
    }

    fun getType(typeName: String): PlatformTypeDefinition {
        if (typeName.isBlank()) throw InvalidSearchQueryException("Имя типа не может быть пустым")
        return repository.findType(typeName) ?: throw PlatformTypeNotFoundException(typeName)
    }

    /** Тип, члены которого имеет в виду запись из кода: «ТаблицаЗначений», «ФоновыеЗадания», «Справочники.Номенклатура». */
    fun getOwner(name: String): PlatformTypeDefinition {
        if (name.isBlank()) throw InvalidSearchQueryException("Имя типа не может быть пустым")
        return repository.findOwner(name) ?: throw PlatformTypeNotFoundException(name)
    }

    /** Похожие члены типа (содержат запрос, входят в него или отличаются окончанием), иначе члены других типов с этим именем. */
    fun suggestMembers(
        typeName: String,
        memberName: String,
    ): List<Definition> {
        findInExtensions(typeName, memberName).filter { it.name.equals(memberName, ignoreCase = true) }.takeIf { it.isNotEmpty() }?.let { return it }
        val query = memberName.lowercase()
        val stem = query.take(maxOf(4, query.length * 2 / 3))
        return repository
            .findOwners(typeName)
            .flatMap { type -> type.methods + type.properties + type.events }
            .filter { it.name.lowercase().let { name -> query in name || name in query || name.startsWith(stem) } }
            .ifEmpty {
                // «Справочники» + НайтиПоКоду: метод есть у менеджера одного справочника
                (repository.findOwners("$typeName.Имя").mapNotNull { repository.findTypeMember(it, memberName) } + repository.findMembers(memberName)).distinct()
            }.take(5)
    }

    /** Члены типов-расширений, в имени которых есть [part]: ПодсказкаВвода описана не у ПолеФормы, а у «Расширение поля формы для поля ввода». */
    fun findInExtensions(
        typeName: String,
        part: String?,
    ): List<Definition> {
        val query = part?.trim()?.lowercase().orEmpty()
        if (query.isEmpty()) return emptyList()
        return repository
            .findOwners(typeName)
            .flatMap { repository.findExtensions(it) }
            // Поле ввода — самый частый вид поля
            .sortedBy { if (it.name.endsWith(" для поля ввода")) 0 else 1 }
            .flatMap { type -> (type.properties + type.methods + type.events).filter { query in it.name.lowercase() } }
            .sortedBy { if (it.name.equals(query, ignoreCase = true)) 0 else 1 }
            .take(5)
    }

    data class FoundMember(val ownerName: String, val definition: Definition)

    fun findMemberByTypeAndName(
        typeName: String,
        memberName: String,
    ): FoundMember {
        logger.debug { "findMemberByTypeAndName called with typeName='$typeName', memberName='$memberName'" }
        if (typeName.isBlank() || memberName.isBlank()) {
            logger.warn { "findMemberByTypeAndName: typeName or memberName is blank" }
            throw InvalidSearchQueryException("Имя типа и имя элемента не могут быть пустыми")
        }

        val types = repository.findOwners(typeName)
        if (types.isEmpty()) {
            logger.warn { "findMemberByTypeAndName: type '$typeName' not found" }
            throw PlatformTypeNotFoundException(typeName)
        }

        // Если запись означает несколько типов, выбирает имя члена: у «Справочник.Номенклатура» НайтиПоКоду есть только у менеджера
        val found = types.mapNotNull { type -> repository.findTypeMember(type, memberName)?.let { FoundMember(type.name, it) } }
        if (found.isEmpty()) throw TypeMemberNotFoundException(memberName, typeName)
        return found.singleOrNull() ?: throw AmbiguousTypeException(typeName, found.map { it.ownerName })
    }

    fun findTypeMembers(typeName: String): List<Definition> {
        logger.debug { "findTypeMembers called with typeName='$typeName'" }
        if (typeName.isBlank()) {
            logger.warn { "findTypeMembers: typeName is blank" }
            throw InvalidSearchQueryException("Имя типа не может быть пустым")
        }
        val type = repository.findType(typeName)

        return if (type != null) {
            val result = type.methods + type.properties + type.events
            logger.debug { "findTypeMembers result size: ${result.size}" }
            result
        } else {
            logger.warn { "findTypeMembers: type '$typeName' not found" }
            throw PlatformTypeNotFoundException(typeName)
        }
    }

    fun findConstructors(typeName: String): List<Signature> {
        logger.debug { "findConstructors called with typeName='$typeName'" }
        if (typeName.isBlank()) {
            logger.warn { "findConstructors: typeName is blank" }
            throw InvalidSearchQueryException("Имя типа не может быть пустым")
        }
        val type = repository.findType(typeName)

        val result =
            type?.constructors ?: run {
                logger.warn { "findConstructors: type '$typeName' not found" }
                throw PlatformTypeNotFoundException(typeName)
            }
        logger.debug { "findConstructors result size: ${result.size}" }
        return result
    }

    fun getApiType(type: String?): ApiType? {
        if (type.isNullOrBlank()) return null
        // Описание параметра говорит «null — все типы»; клиенты (в т.ч. LLM) передают это строкой.
        if (type.trim().lowercase() in ANY_TYPE_VALUES) return null
        return ApiType.getType(type) ?: throw InvalidSearchQueryException("Неизвестный тип '$type' искомого элемента")
    }

    private companion object {
        /** Значения параметра type, означающие поиск без фильтра по виду элемента. */
        val ANY_TYPE_VALUES = setOf("null", "all", "any", "все", "любой")
    }
}
