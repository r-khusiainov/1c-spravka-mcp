package ru.alkoleft.context.infrastructure.search

import ru.alkoleft.context.business.entities.PlatformTypeDefinition

class TypeNames(types: List<PlatformTypeDefinition>) {
    private val exact = types.groupBy { it.name.lowercase() }
    private val aliases = mutableMapOf<String, MutableList<PlatformTypeDefinition>>()

    init {
        for (type in types) {
            val name = type.name
            if (".<" in name) addAlias(name.substringBefore(".<"), type)
            if (type.nameEn.isNotBlank()) addAlias(type.nameEn.substringBefore(".<"), type)
            val suffix = when {
                name.equals("Табличная часть", ignoreCase = true) -> "ТабличнаяЧасть"
                name.equals("Строка табличной части", ignoreCase = true) -> "ТабличнаяЧастьСтрока"
                else -> continue
            }
            for (prefix in prefixes) addAlias(prefix + suffix, type)
        }
    }

    private fun addAlias(name: String, type: PlatformTypeDefinition) {
        val list = aliases.getOrPut(name.lowercase()) { mutableListOf() }
        if (list.none { it === type }) list.add(type)
    }

    fun candidates(name: String): List<PlatformTypeDefinition> {
        val key = name.lowercase()
        return exact[key] ?: aliases[key] ?: concrete(name)
    }

    /**
     * Имя с конкретным объектом конфигурации: «ДокументОбъект.ЗаказКлиента» → «ДокументОбъект.<Имя документа>».
     * Число частей должно совпадать с заголовком справки; существование объекта сервер не проверяет.
     */
    private fun concrete(name: String): List<PlatformTypeDefinition> {
        val parts = name.split('.')
        if (parts.size < 2 || parts.any { it.isBlank() || it != it.trim() || ' ' in it }) return emptyList()
        return aliases[parts.first().lowercase()].orEmpty().filter { type ->
            val parameters = type.name.split(".<").size - 1
            when {
                parameters > 0 -> parameters == parts.size - 1
                type.name.equals("Табличная часть", ignoreCase = true) -> parts.size == 3
                type.name.equals("Строка табличной части", ignoreCase = true) -> parts.size == 3
                else -> false
            }
        }
    }

    private companion object {
        val prefixes = listOf(
            "", "БизнесПроцесс", "ВнешнийОтчет", "ВнешняяОбработка", "Документ",
            "Задача", "Обработка", "Отчет", "ПланВидовРасчета", "ПланВидовХарактеристик",
            "ПланОбмена", "ПланСчетов", "Справочник",
        )
    }
}
