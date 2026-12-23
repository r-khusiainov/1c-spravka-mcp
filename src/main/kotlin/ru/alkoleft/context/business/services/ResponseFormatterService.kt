/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.business.services

import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.Signature

interface ResponseFormatterService {
    fun formatError(
        e: Throwable,
        suggestions: List<Definition> = emptyList(),
    ): String

    /** Краткий список: одна строка на элемент. */
    fun formatSearchResults(
        result: List<Definition>,
        limitReached: Boolean = false,
    ): String

    /** Полная карточка метода, свойства или события; у типа — описание и список членов. */
    fun formatMember(
        definition: Definition?,
        ownerName: String? = null,
        suggestions: List<Definition> = emptyList(),
    ): String

    /**
     * Карточка для ответа агенту. У слишком длинной сокращаются отдельные тексты, сигнатура и все параметры остаются;
     * [find] возвращает из полной карточки только строки с этим текстом.
     */
    fun formatCard(
        definition: Definition,
        ownerName: String? = null,
        find: String? = null,
    ): String

    /**
     * Члены типа. [filter] — часть имени; [full] — полные карточки вместо списка.
     * Размер ответа ограничен: при нехватке места опускаются описания, затем сигнатуры, о чём сказано в ответе.
     * [extensions] — подходящие члены типов-расширений (у поля формы часть свойств зависит от вида поля).
     */
    fun formatTypeMembers(
        type: PlatformTypeDefinition,
        filter: String? = null,
        full: Boolean = false,
        extensions: List<Definition> = emptyList(),
    ): String

    fun formatConstructors(
        result: List<Signature>,
        typeName: String,
        typeAvailability: String? = null,
    ): String
}
