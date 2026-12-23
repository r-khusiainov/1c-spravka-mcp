/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.infrastructure.search

import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.valueobjects.ApiType
import ru.alkoleft.context.business.valueobjects.SearchQuery
import ru.alkoleft.context.infrastructure.persistent.storage.PlatformContextStorage

interface SearchEngine {
    fun initialize(context: PlatformContextStorage)

    fun search(searchQuery: SearchQuery): List<Definition>

    fun findType(name: String): PlatformTypeDefinition?

    /** Тип-владелец члена: кроме имени типа понимает глобальное свойство и «Справочники.Номенклатура». */
    fun findOwner(name: String): PlatformTypeDefinition?

    /** Все типы, которые может означать запись: у «Справочник.Номенклатура» это менеджер, объект и ссылка. */
    fun findOwners(name: String): List<PlatformTypeDefinition>

    fun findProperty(name: String): PropertyDefinition?

    fun findMethod(name: String): MethodDefinition?

    fun findTypeMember(
        type: PlatformTypeDefinition,
        memberName: String,
    ): Definition?

    /** Элементы с похожим именем (для подсказки при опечатке). */
    fun findSimilar(
        name: String,
        type: ApiType? = null,
    ): List<Definition>

    /** Есть ли элемент ровно с таким именем. */
    fun isKnownName(name: String): Boolean

    /** Члены любых типов с точным именем [name]. */
    fun findMembers(name: String): List<Definition>

    /** Типы-расширения с членами, которые зависят от вида элемента: ПолеФормы → «Расширение поля формы для …». */
    fun findExtensions(type: PlatformTypeDefinition): List<PlatformTypeDefinition>
}
