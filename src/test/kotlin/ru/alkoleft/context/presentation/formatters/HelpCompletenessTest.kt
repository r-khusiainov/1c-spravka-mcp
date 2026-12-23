package ru.alkoleft.context.presentation.formatters

import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import ru.alkoleft.context.PlatformHelp
import ru.alkoleft.context.business.entities.ApiStatus
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.entities.Signature
import ru.alkoleft.context.business.entities.apiStatus

/** Все типы и члены настоящей справки: карточки ничего не теряют, списки не разрастаются. */
class HelpCompletenessTest {
    private val formatter = MarkdownFormatterService(PlatformHelp.storage::enumValues)
    private val types get() = PlatformHelp.storage.types

    @Test
    fun `help is loaded completely`() {
        assertTrue(types.size > 2_000, "типов ${types.size}")
        assertTrue(PlatformHelp.storage.methods.size > 400 && PlatformHelp.storage.properties.size > 80)
        assertTrue(types.sumOf { it.members().size } > 15_000, "членов ${types.sumOf { it.members().size }}")
    }

    @Test
    fun `member cards keep every text of the help`() =
        check(types.asSequence().flatMap { type -> type.members().map { type to it } }) { (type, member) ->
            missing(formatter.formatMember(member, type.name), texts(member), "${type.name}.${member.name}")
        }

    @Test
    fun `long cards are shortened but keep signature and every parameter`() {
        val long = types.flatMap { type -> type.members().map { type to it } }.filter { (type, member) -> formatter.formatMember(member, type.name).length > 16_000 }
        assertTrue(long.isNotEmpty())
        check(long.asSequence()) { (type, member) ->
            val card = formatter.formatCard(member, type.name)
            val lost = (member as? MethodDefinition)?.signature.orEmpty().flatMap { it.parameters }.filterNot { "- ${it.name}" in card }
            when {
                lost.isNotEmpty() -> "${type.name}.${member.name}: нет параметров ${lost.map { it.name }}"
                card.length > LIST_LIMIT -> "${type.name}.${member.name}: ${card.length} знаков"
                else -> null
            }
        }
    }

    @Test
    fun `find returns only matching lines of a long card`() {
        val method = PlatformHelp.storage.methods.first { it.name == "ВыгрузитьЖурналРегистрации" }
        val found = formatter.formatCard(method, find = "МаксимальноеКоличество?")
        assertTrue("- МаксимальноеКоличество?" in found && found.length < 2_000, found)
        assertTrue("нет строк" in formatter.formatCard(method, find = "такого текста нет"))
    }

    @Test
    fun `enumerations have values`() {
        for ((type, value) in mapOf("СпособSMTPАутентификации" to "Login", "АлгоритмПодписиТокенаДоступа" to "HS256", "ВидДвиженияНакопления" to "Приход")) {
            assertTrue(types.first { it.name == type }.properties.any { it.name == value }, "$type.$value")
        }
        val empty = types.filter { it.isEnum && it.properties.isEmpty() }.map { it.name }
        assertTrue(empty.size <= 3, "перечисления без значений: $empty")
    }

    @Test
    fun `cards list values of the enumerations they mention`() {
        fun card(type: String, member: String) = types.first { it.name == type }.let { owner -> formatter.formatMember(owner.members().first { it.name == member }, type) }
        val values = card("ТабличныйДокумент", "ОриентацияСтраницы").lines().last()
        assertTrue(values.startsWith("Значения ОриентацияСтраницы: ") && "Ландшафт" in values, values)
        assertTrue("HS256" in card("ТокенДоступа", "Подписать"))
        assertTrue("Значения" !in card("ТаблицаЗначений", "Сортировать"))
    }

    @Test
    fun `constructors show availability of the type`() {
        val type = types.first { it.name == "HTTPСоединение" }
        assertTrue("Доступность типа: " in formatter.formatConstructors(type.constructors, type.name, type.status.availability))
    }

    @Test
    fun `replacement with the same name points to its owner`() {
        val method = PlatformHelp.storage.methods.first { it.name == "ПодробноеПредставлениеОшибки" }
        assertTrue("`ОбработкаОшибок.ПодробноеПредставлениеОшибки`" in formatter.formatMember(method))
    }

    @Test
    fun `constructor cards keep every text of the help`() =
        check(types.asSequence().filter { it.constructors.isNotEmpty() }) { type ->
            missing(formatter.formatConstructors(type.constructors, type.name), type.constructors.flatMap { texts(it) + it.name + it.note + texts(it.status) }, type.name)
        }

    @Test
    fun `lists name every member and stay within the limit`() =
        check(types.asSequence()) { type ->
            val list = formatter.formatTypeMembers(type)
            val lost = type.members().map { it.name }.filterNot { it in list }
            when {
                lost.isNotEmpty() -> "${type.name}: в списке нет ${lost.take(3)}"
                list.length > LIST_LIMIT -> "${type.name}: список ${list.length} знаков"
                else -> null
            }
        }

    @Test
    fun `type cards and full lists stay within the limit`() =
        check(types.asSequence()) { type ->
            val card = formatter.formatMember(type).length - type.description.length - type.note.length
            val full = formatter.formatTypeMembers(type, full = true).length
            if (card > LIST_LIMIT || full > FULL_LIMIT) "${type.name}: карточка $card, полный список $full знаков" else null
        }

    @Test
    fun `search never expands a type into its members`() =
        check(types.asSequence()) { type ->
            formatter.formatSearchResults(listOf(type)).length.takeIf { it > 700 }?.let { "${type.name}: $it знаков" }
        }

    private fun PlatformTypeDefinition.members(): List<Definition> = methods + properties + events

    private fun texts(member: Definition): List<String> =
        when (member) {
            is MethodDefinition ->
                member.signature.flatMap(::texts) + member.signature.map { it.name }.filterNot { it == "Основная" } +
                    member.returnType.split(',') + member.returnDescription + member.note
            is PropertyDefinition -> member.propertyType.split(',') + member.note
            is PlatformTypeDefinition -> emptyList()
        } + member.name + member.description + texts(member.apiStatus)

    private fun texts(signature: Signature): List<String> =
        signature.parameters.flatMap { it.type.split(',') + it.name + it.description } + signature.description

    private fun texts(status: ApiStatus): List<String> =
        listOfNotNull(status.deprecated, status.since?.removePrefix("Доступен, начиная "), status.availability) + status.replacements

    private fun missing(
        card: String,
        texts: List<String>,
        name: String,
    ): String? = texts.map { it.trim() }.firstOrNull { it.isNotEmpty() && it !in card }?.let { "$name: потеряно «${it.take(80)}»" }

    private fun <T> check(
        items: Sequence<T>,
        problem: (T) -> String?,
    ) {
        val problems = items.mapNotNull(problem).toList()
        assertTrue(problems.isEmpty(), problems.take(10).joinToString("\n", "Нарушений: ${problems.size}\n"))
    }

    private companion object {
        /** Около 7 тысяч токенов: столько занимает перечень имён глобального контекста. */
        const val LIST_LIMIT = 20_000

        /** Ниже 50 тысяч знаков, после которых Claude Code сохраняет ответ в файл. */
        const val FULL_LIMIT = 45_000
    }
}
