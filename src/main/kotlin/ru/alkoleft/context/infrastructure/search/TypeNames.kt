package ru.alkoleft.context.infrastructure.search

import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition

class TypeNames(
    types: List<PlatformTypeDefinition>,
    globalProperties: List<PropertyDefinition> = emptyList(),
) {
    private val propertyTypes =
        globalProperties
            .flatMap { property -> listOf(property.name, property.nameEn).filter { it.isNotBlank() }.map { it.lowercase() to property.propertyType } }
            .toMap()
    private val exact = types.groupBy { it.name.lowercase() }
    private val aliases = mutableMapOf<String, MutableList<PlatformTypeDefinition>>()

    /** Запись коллекции или вида объекта («Справочники», «Catalogs», «Справочник», «Catalog») → типы, которые за ней стоят. */
    private val kinds = mutableMapOf<String, List<PlatformTypeDefinition>>()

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
        for ((collection, kind) in managers) {
            val manager = candidates(kind + "Менеджер")
            val english = globalProperties.firstOrNull { it.name.equals(collection, ignoreCase = true) }?.nameEn.orEmpty()
            for (name in listOf(collection, english)) kinds[name.lowercase()] = manager
            // «Справочник.Номенклатура» не говорит, нужен менеджер, объект или ссылка: решает имя члена
            val all = listOf("Менеджер", "Объект", "Ссылка").flatMap { candidates(kind + it) }
            val englishKind = manager.firstOrNull()?.nameEn?.substringBefore(".<")?.removeSuffix("Manager").orEmpty()
            for (name in listOf(kind, englishKind)) kinds[name.lowercase()] = all
        }
        kinds.remove("")
    }

    private fun addAlias(name: String, type: PlatformTypeDefinition) {
        val list = aliases.getOrPut(name.lowercase()) { mutableListOf() }
        if (list.none { it === type }) list.add(type)
    }

    /** Типы «Расширение поля формы для …», «Расширение таблицы формы для …» и подобные для типа элемента формы. */
    fun extensions(type: PlatformTypeDefinition): List<PlatformTypeDefinition> {
        val prefix = extended[type.name] ?: return emptyList()
        return exact.values.flatten().filter { it.name.startsWith(prefix) }
    }

    fun candidates(name: String): List<PlatformTypeDefinition> {
        val key = name.lowercase()
        return exact[key] ?: aliases[key] ?: concrete(name)
    }

    /**
     * Тип, у которого искать член по записи из кода: имя типа, глобальное свойство («ФоновыеЗадания» → МенеджерФоновыхЗаданий)
     * или объект конфигурации через менеджер («Справочники.Номенклатура» → СправочникМенеджер.<Имя справочника>).
     * По записи «Справочник.Номенклатура» возвращаются менеджер, объект и ссылка.
     */
    fun owners(name: String): List<PlatformTypeDefinition> =
        candidates(name)
            .ifEmpty { propertyTypes[name.lowercase()]?.split(',')?.flatMap { candidates(it.trim()) }.orEmpty() }
            .ifEmpty { managed(name) }

    private fun managed(name: String): List<PlatformTypeDefinition> {
        val parts = name.split('.')
        if (parts.size != 2 || parts[1].isBlank() || ' ' in name) return emptyList()
        return kinds[parts[0].lowercase()].orEmpty()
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
        val extended =
            mapOf(
                "ПолеФормы" to "Расширение поля формы для ", "ТаблицаФормы" to "Расширение таблицы формы для ",
                "ГруппаФормы" to "Расширение группы формы для ", "ДекорацияФормы" to "Расширение декорации формы для ",
                "ДополнениеЭлементаФормы" to "Расширение дополнения элемента формы для ",
                "ФормаКлиентскогоПриложения" to "Расширение формы клиентского приложения для ",
            )

        /** Глобальное свойство → начало имени типа менеджера одного объекта. */
        val managers =
            mapOf(
                "Справочники" to "Справочник", "Документы" to "Документ", "Перечисления" to "Перечисление", "Константы" to "Константа",
                "ЖурналыДокументов" to "ЖурналДокументов", "Отчеты" to "Отчет", "Обработки" to "Обработка",
                "ПланыВидовХарактеристик" to "ПланВидовХарактеристик", "ПланыСчетов" to "ПланСчетов", "ПланыВидовРасчета" to "ПланВидовРасчета",
                "ПланыОбмена" to "ПланОбмена", "РегистрыСведений" to "РегистрСведений", "РегистрыНакопления" to "РегистрНакопления",
                "РегистрыБухгалтерии" to "РегистрБухгалтерии", "РегистрыРасчета" to "РегистрРасчета", "БизнесПроцессы" to "БизнесПроцесс",
                "Задачи" to "Задача", "Последовательности" to "Последовательность", "КритерииОтбора" to "КритерийОтбора",
                "ХранилищаНастроек" to "ХранилищеНастроек",
            )

        val prefixes = listOf(
            "", "БизнесПроцесс", "ВнешнийОтчет", "ВнешняяОбработка", "Документ",
            "Задача", "Обработка", "Отчет", "ПланВидовРасчета", "ПланВидовХарактеристик",
            "ПланОбмена", "ПланСчетов", "Справочник",
        )
    }
}
