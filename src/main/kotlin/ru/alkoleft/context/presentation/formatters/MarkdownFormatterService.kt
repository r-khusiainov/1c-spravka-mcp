/*
 * Copyright (c) 2024-2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.presentation.formatters

import ru.alkoleft.context.business.entities.ApiStatus
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.entities.Signature
import ru.alkoleft.context.business.entities.apiStatus
import ru.alkoleft.context.business.services.ResponseFormatterService
import ru.alkoleft.context.exceptions.DomainException
import ru.alkoleft.context.infrastructure.persistent.storage.GLOBAL_CONTEXT_TYPE

/**
 * Ответы для языковой модели: каждый знак ответа занимает её контекст, поэтому список — строка на элемент,
 * карточка — без повторов и пустой разметки, а размер списков ограничен.
 * Тексты справки в карточке не сокращаются.
 *
 * @param enumValues значения перечисления по имени типа; у остальных типов пусто
 */
class MarkdownFormatterService(
    private val enumValues: (String) -> List<PropertyDefinition> = { emptyList() },
) : ResponseFormatterService {
    override fun formatError(
        e: Throwable,
        suggestions: List<Definition>,
    ) = (if (e is DomainException) "❌ ${e.message}" else "❌ **Ошибка:** ${e.message}") + formatSuggestions(suggestions)

    override fun formatSearchResults(
        result: List<Definition>,
        limitReached: Boolean,
    ): String {
        if (result.isEmpty()) return "$NOT_FOUND. Попробуйте другие слова или имя типа; отсутствие в поиске не значит, что элемента нет в справке."
        // Единственный метод или свойство — сразу карточка; у типа и перечисления она может быть огромной
        result.singleOrNull()?.takeIf { it !is PlatformTypeDefinition }?.let { return formatCard(it, it.ownerName()) }
        return buildString {
            result.forEach { appendLine(formatLine(it)) }
            append("Подробно: getMember(тип, член), info(имя).")
            if (limitReached) append(" Показаны первые ${result.size}, больше — через limit.")
        }
    }

    override fun formatMember(
        definition: Definition?,
        ownerName: String?,
        suggestions: List<Definition>,
    ): String =
        when (definition) {
            is PlatformTypeDefinition -> formatType(definition)
            is PropertyDefinition -> formatProperty(definition, ownerName)
            is MethodDefinition -> formatMethod(definition, ownerName)
            null ->
                NOT_FOUND +
                    if (suggestions.isEmpty()) ". Общих модулей, БСП и объектов конфигурации в справке платформы нет." else formatSuggestions(suggestions)
        }

    override fun formatCard(
        definition: Definition,
        ownerName: String?,
        find: String?,
    ): String {
        val card = formatMember(definition, ownerName)
        val query = find?.trim().orEmpty()
        if (query.isNotEmpty()) return linesWith(card, query)
        if (definition is PlatformTypeDefinition || card.length <= CARD_LIMIT) return card
        val short = formatMember(definition.clipped(), ownerName)
        if (short.length > card.length / 2) return card // много небольших текстов: сокращение почти ничего не даёт
        return short +
            "\nКарточка сокращена (полная — ${card.length} знаков). Строки со словом из пропущенного: тот же запрос с find."
    }

    /** Заголовок карточки и строки с [query]; за найденной строкой идут вложенные в неё. */
    private fun linesWith(
        card: String,
        query: String,
    ): String {
        val lines = card.lines().filter { it.isNotBlank() }
        val result = StringBuilder(lines.first())
        var depth = -1
        var found = 0
        for (line in lines.drop(1)) {
            val indent = line.length - line.trimStart().length
            val matches = line.contains(query, ignoreCase = true)
            if (!matches && (depth < 0 || indent <= depth)) {
                depth = -1
                continue
            }
            if (matches) {
                found++
                if (depth < 0) depth = indent
            }
            if (result.length + line.length > FIND_LIMIT) return result.append("\nПоказаны не все совпадения, уточните find.").toString()
            result.append('\n').append(brief(line, CLIP_LIMIT, wholeLine = true))
        }
        return if (found == 0) "$result\n❌ В карточке нет строк с «$query»." else result.toString()
    }

    private fun Definition.clipped(): Definition =
        when (this) {
            is MethodDefinition ->
                copy(
                    description = clip(description),
                    returnDescription = clip(returnDescription),
                    note = clip(note),
                    signature = signature.map { s -> s.copy(description = clip(s.description), parameters = s.parameters.map { it.copy(description = clip(it.description)) }) },
                )
            is PropertyDefinition -> copy(description = clip(description), note = clip(note))
            is PlatformTypeDefinition -> this
        }

    /** Начало текста целыми строками и число пропущенных строк. */
    private fun clip(text: String): String {
        if (text.length <= CLIP_LIMIT) return text
        val lines = text.trim().lines()
        var size = 0
        val kept = lines.takeWhile { line -> (size == 0 || size + line.length <= CLIP_LIMIT).also { size += line.length + 1 } }
        val start = kept.joinToString("\n").let { if (it.length > CLIP_LIMIT) brief(it, CLIP_LIMIT, wholeLine = true) else it.trimEnd() }
        val skipped = lines.drop(kept.size).count { it.isNotBlank() }
        return if (skipped == 0) start else "$start\n…ещё строк: $skipped"
    }

    override fun formatTypeMembers(
        type: PlatformTypeDefinition,
        filter: String?,
        full: Boolean,
        extensions: List<Definition>,
    ): String {
        val all = type.methods + type.properties + type.events
        if (all.isEmpty()) return "Тип «${type.name}» есть в справке, но членов у него не описано."
        val query = filter?.trim()?.lowercase().orEmpty()
        val members = if (query.isEmpty()) all else all.filter { query in it.name.lowercase() || query in it.englishName().lowercase() }
        val more = if (extensions.isEmpty()) "" else extensions.joinToString("\n", "\nВ расширениях по виду элемента:\n") { formatLine(it) }
        if (members.isEmpty()) return "❌ У типа «${type.name}» нет членов с «$filter» в имени (всего членов: ${all.size})." + more
        return (if (full) formatFull(type, members) else "${type.name}: " + formatList(type, members)) + more
    }

    override fun formatConstructors(
        result: List<Signature>,
        typeName: String,
        typeAvailability: String?,
    ): String {
        if (result.isEmpty()) return "У типа «$typeName» конструкторов в справке нет."
        // Действующие конструкторы раньше устаревших
        // Доступность обычно одинакова у всех вариантов: тогда она выводится один раз в конце
        val common = result.map { it.status.availability }.distinct().singleOrNull()
        val variants = result.sortedBy { if (it.status.isDeprecated) 1 else 0 }.joinToString("\n\n") { signature ->
            buildString {
                appendLine("Новый $typeName(${signature.names()})")
                append(signature.name.trim())
                signature.description.trim().takeIf { it.isNotEmpty() }?.let { append(". $it") }
                appendLine()
                append(formatDeprecation(signature.status))
                append(formatParameters(signature))
                append(formatNote(signature.note))
                append(formatStatusDetails(if (common == null) signature.status else signature.status.copy(availability = null)))
            }.trimEnd()
        }
        // На страницах конструкторов доступности почти никогда нет: тогда приводится доступность самого типа
        val ofType = typeAvailability?.takeIf { result.all { it.status.availability == null } }?.let { "\nДоступность типа: ${it.contexts()}" }.orEmpty()
        return variants + common?.let { "\n" + formatStatusDetails(ApiStatus(availability = it)).trimEnd() }.orEmpty() + ofType + values(result.flatMap { it.types() })
    }

    private fun formatType(type: PlatformTypeDefinition): String =
        buildString {
            appendLine("${if (type.isEnum) "Перечисление" else "Тип"} ${type.name}")
            append(formatDeprecation(type.status))
            if (type.isThickOnly()) appendLine(THICK_ONLY)
            if (type.description.isNotBlank()) appendLine(type.description.trim())
            append(formatNote(type.note))
            append(formatStatusDetails(type.status))
            if (type.constructors.isNotEmpty()) {
                val current = type.constructors.filterNot { it.status.isDeprecated }.ifEmpty { type.constructors }
                appendLine("Конструкторы: " + current.joinToString("; ") { "Новый ${type.name}(${it.format(MAX_UNION)})" })
            }
            val members = type.methods + type.properties + type.events
            if (members.isNotEmpty()) append(formatList(type, members))
        }.trimEnd()

    /** Список членов: сигнатуры с описаниями → только сигнатуры → только имена, пока не уложится в предел. */
    private fun formatList(
        type: PlatformTypeDefinition,
        members: List<Definition>,
    ): String {
        val usual = members.mapNotNull { it.apiStatus.availability?.contexts() }.groupingBy { it }.eachCount().maxByOrNull { it.value }?.key
        val head = usual?.let { "Доступность членов, если не указано иное: $it\n" }.orEmpty()
        val detailed = head + sections(members) { memberLine(it, type, usual, withDescription = true) }
        if (detailed.length <= LIST_LIMIT) return detailed
        val hint = "Описания опущены; подробно: getMember или getMembers с filter.\n"
        val signatures = head + hint + sections(members) { memberLine(it, type, usual, withDescription = false) }
        if (signatures.length <= LIST_LIMIT) return signatures
        val names = "Показаны только имена (${members.size}); сигнатуры: getMembers с filter или getMember.\n"
        return names + sections(members, ", ") { (if (it.apiStatus.isDeprecated) "⚠️" else "") + it.name }
    }

    private fun sections(
        members: List<Definition>,
        separator: String = "\n",
        line: (Definition) -> String,
    ): String =
        members
            .groupBy {
                when {
                    it is MethodDefinition && it.isEvent -> "События" + it.module()
                    it is MethodDefinition -> "Методы"
                    it is PropertyDefinition && it.isEnumValue() -> "Значения"
                    else -> "Свойства"
                }
            }.entries
            .joinToString("\n") { (title, list) -> "$title:\n" + list.joinToString(separator) { line(it) } }

    /** Модуль глобального события: « (Модуль приложения)»; у событий обычных типов пусто. */
    private fun MethodDefinition.module() = ownerType?.takeIf { it.startsWith("$GLOBAL_CONTEXT_TYPE (") }?.removePrefix(GLOBAL_CONTEXT_TYPE).orEmpty()

    private fun memberLine(
        member: Definition,
        type: PlatformTypeDefinition,
        usual: String?,
        withDescription: Boolean,
    ): String =
        buildString {
            append(member.name).append(shape(member))
            append(shortDeprecation(member.apiStatus))
            val since = member.apiStatus.since?.version()
            if (since != null && since != type.status.since?.version() && since != "8.0") append(" [с $since]")
            val availability = member.apiStatus.availability?.contexts()
            if (availability != null && availability != usual) append(" [$availability]")
            if (withDescription) brief(member.description, 110).takeIf { it.isNotEmpty() }?.let { append(" — ").append(it) }
        }

    private fun formatFull(
        type: PlatformTypeDefinition,
        members: List<Definition>,
    ): String {
        val cards = StringBuilder()
        members.forEachIndexed { i, member ->
            val card = formatCard(member, type.name)
            if (i > 0 && cards.length + card.length > FULL_LIMIT) {
                cards.append("Показано $i из ${members.size}. Остальные: " + members.drop(i).joinToString(", ") { it.name } + ". Сузьте filter.")
                return cards.toString()
            }
            cards.append(card).append("\n\n")
        }
        return cards.trimEnd().toString()
    }

    /** Строка поиска: вид, полное имя с владельцем, сигнатура, пометки, первая фраза описания. */
    private fun formatLine(definition: Definition): String =
        buildString {
            append(
                when (definition) {
                    is MethodDefinition -> if (definition.isEvent) "событие " else "метод "
                    is PropertyDefinition -> "свойство "
                    is PlatformTypeDefinition -> if (definition.isEnum) "перечисление " else "тип "
                },
            )
            definition.ownerName()?.let { append(it).append('.') }
            append(definition.name).append(shape(definition))
            append(shortDeprecation(definition.apiStatus))
            if (definition.isThickOnly()) append(" ⚠️ Только толстый клиент")
            brief(definition.description, 140).takeIf { it.isNotEmpty() }?.let { append(" — ").append(it) }
        }

    /** Параметры и результат метода или тип свойства. */
    private fun shape(definition: Definition): String =
        when (definition) {
            is MethodDefinition -> {
                val variants = definition.signature.map { "(${it.format(MAX_UNION)})" }.ifEmpty { listOf("()") }
                variants.joinToString(" / ") + definition.returnType.takeIf { it.isNotBlank() }?.let { " → ${it.types(MAX_UNION)}" }.orEmpty()
            }
            is PropertyDefinition -> if (definition.isEnumValue()) "" else ": ${definition.propertyType.types(MAX_UNION)}" + if (definition.isReadOnly) " (чтение)" else ""
            is PlatformTypeDefinition -> ""
        }

    private fun formatMethod(
        method: MethodDefinition,
        ownerName: String?,
    ): String =
        buildString {
            val owner = (if (method.isEvent) method.ownerType ?: ownerName else ownerName)?.let { "$it." }.orEmpty()
            val prefix = (if (method.isEvent) "Событие " else "") + owner + method.name
            val result = method.returnType.takeIf { it.isNotBlank() }?.let { " → ${it.types()}" }.orEmpty()
            val single = method.signature.size <= 1
            appendLine(if (single) "$prefix(${method.signature.firstOrNull()?.names().orEmpty()})$result" else "$prefix$result")
            append(formatDeprecation(method.status))
            if (method.description.isNotBlank()) appendLine(method.description.trim())
            method.signature.forEach { signature ->
                if (!single) {
                    append("\nВариант «${signature.name}»: ${method.name}(${signature.names()})")
                    appendLine(signature.description.trim().takeIf { it.isNotEmpty() }?.let { " — $it" }.orEmpty())
                } else {
                    val variant = listOf(signature.name.trim().takeUnless { it == "Основная" }.orEmpty(), signature.description.trim())
                    variant.filter { it.isNotEmpty() }.takeIf { it.isNotEmpty() }?.let { appendLine("Вариант: " + it.joinToString(" — ")) }
                }
                append(formatParameters(signature))
            }
            method.returnDescription.trim().takeIf { it.isNotEmpty() }?.let { appendLine("Возвращает: $it") }
            append(formatNote(method.note))
            append(formatStatusDetails(method.status))
        }.trimEnd() + values(method.signature.flatMap { it.types() } + method.returnType.split(','))

    private fun formatProperty(
        property: PropertyDefinition,
        ownerName: String?,
    ): String =
        buildString {
            append(ownerName?.let { "$it." }.orEmpty()).append(property.name).append(": ").append(property.propertyType.types())
            appendLine(if (property.isReadOnly) " (только чтение)" else " (чтение и запись)")
            append(formatDeprecation(property.status))
            if (property.description.isNotBlank()) appendLine(property.description.trim())
            append(formatNote(property.note))
            append(formatStatusDetails(property.status))
        }.trimEnd() + if (property.isEnumValue()) "" else values(property.propertyType.split(','))

    private fun Signature.types() = parameters.flatMap { it.type.split(',') }

    /** Значения перечислений, упомянутых в карточке: иначе агент пишет их по памяти (ОриентацияСтраницы.Альбом вместо Ландшафт). */
    private fun values(types: List<String>): String =
        types
            .map { it.trim() }
            .distinct()
            .map { it to enumValues(it) }
            .filter { (_, values) -> values.size in 1..MAX_ENUM_VALUES }
            .take(MAX_ENUMS)
            .joinToString("") { (type, values) -> "\nЗначения $type: " + values.joinToString(", ") { (if (it.status.isDeprecated) "⚠️" else "") + it.name } }

    private fun formatParameters(signature: Signature): String =
        if (signature.parameters.isEmpty()) {
            ""
        } else {
            signature.parameters.joinToString("\n", "Параметры («?» — необязательный):\n", "\n") {
                "- ${it.name}${if (it.required) "" else "?"} (${it.type.types()}): ${it.description.trim()}"
            }
        }

    private fun formatSuggestions(suggestions: List<Definition>): String =
        if (suggestions.isEmpty()) "" else suggestions.joinToString("\n", "\nВозможно, нужно:\n") { formatLine(it) }

    private fun formatDeprecation(status: ApiStatus): String {
        if (!status.isDeprecated) return ""
        return "⚠️ ${status.deprecated}" +
            (status.replacements.takeIf { it.isNotEmpty() }?.joinToString(", ", " Рекомендуется использовать: ") { "`$it`" }.orEmpty()) + "\n"
    }

    private fun shortDeprecation(status: ApiStatus): String =
        if (!status.isDeprecated) {
            ""
        } else {
            " ⚠️ не рекомендуется" + status.replacements.takeIf { it.isNotEmpty() }?.joinToString(", ", ", замена: ").orEmpty()
        }

    private fun formatStatusDetails(status: ApiStatus): String =
        buildString {
            status.since?.let { appendLine("Версия: ${it.trim().removePrefix("Доступен, начиная ")}") }
            status.availability?.let { appendLine("Доступность: ${it.trim()}") }
        }

    private fun formatNote(note: String): String = if (note.isBlank()) "" else "Примечание: ${note.trim()}\n"

    private fun Definition.ownerName(): String? =
        when (this) {
            is MethodDefinition -> ownerType
            is PropertyDefinition -> ownerType
            is PlatformTypeDefinition -> null
        }

    private fun Definition.englishName(): String =
        when (this) {
            is MethodDefinition -> nameEn
            is PropertyDefinition -> nameEn
            is PlatformTypeDefinition -> nameEn
        }

    private fun Definition.isThickOnly() = apiStatus.isThickClientOnly

    private fun PropertyDefinition.isEnumValue() = ownerType != null && propertyType == ownerType && isReadOnly

    companion object {
        private const val NOT_FOUND = "❌ **Не найдено:** Ничего не найдено"
        private const val THICK_ONLY = "⚠️ Только толстый клиент (обычные формы / обычное приложение)"

        /** Сколько вариантов типа показывать в списках; в карточке — все. */
        private const val MAX_UNION = 4

        /** Предел списка членов, знаков (около 2,5 тысячи токенов). */
        private const val LIST_LIMIT = 8_000

        /** Предел ответа с полными карточками, знаков (меньше порога Claude Code в 10 тысяч токенов). */
        private const val FULL_LIMIT = 24_000

        /** Перечисления длиннее не раскрываются в карточке метода или свойства. */
        private const val MAX_ENUM_VALUES = 15
        private const val MAX_ENUMS = 5

        /** С какой длины карточка метода или свойства сокращается, знаков: описание форматной строки (15 тысяч) отдаётся целиком. */
        private const val CARD_LIMIT = 16_000

        /** Предел ответа с find, знаков. */
        private const val FIND_LIMIT = 8_000

        /** Сколько оставлять от одного текста сокращаемой карточки, знаков. */
        private const val CLIP_LIMIT = 2_000

        /** Первая фраза описания, не длиннее [limit]; при [wholeLine] — весь текст до предела. */
        internal fun brief(
            text: String,
            limit: Int,
            wholeLine: Boolean = false,
        ): String {
            val line = if (wholeLine) text.trimEnd() else text.lineSequence().firstOrNull { it.isNotBlank() }?.trim().orEmpty()
            val sentence = if (wholeLine) line else line.split(Regex("(?<=[.!?])\\s+(?=[А-ЯЁA-Z])"), limit = 2).first()
            if (sentence.length <= limit) return sentence
            return sentence.take(limit).substringBeforeLast(' ') + "…"
        }

        /** Первое предложение «Доступности» — перечень контекстов. */
        private fun String.contexts() = lineSequence().first().substringBefore('.').trim().lowercase()

        private fun String.version() = Regex("\\d+(\\.\\d+)+").find(this)?.value

        /** «Число,Строка» → «Число|Строка», чтобы варианты типа не путались со следующим параметром. */
        internal fun String.types(max: Int = Int.MAX_VALUE): String {
            val variants = split(',').map { it.trim() }
            return variants.take(max).joinToString("|") + if (variants.size > max) "|…ещё ${variants.size - max}" else ""
        }
    }

    /** Параметры с типами — для списков. */
    private fun Signature.format(maxTypes: Int) = parameters.joinToString(", ") { "${it.name}${if (it.required) "" else "?"}: ${it.type.types(maxTypes)}" }

    /** Только имена: типы и описания идут следом списком. */
    private fun Signature.names() = parameters.joinToString(", ") { it.name + if (it.required) "" else "?" }
}
