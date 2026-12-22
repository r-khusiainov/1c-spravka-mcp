package ru.alkoleft.context.infrastructure.search

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.valueobjects.ApiType

class TextIndexTest {
    private fun method(
        name: String,
        en: String,
        description: String,
        owner: String? = null,
    ) = MethodDefinition(name, description, "", emptyList(), ownerType = owner, nameEn = en)

    private val replace = method("СтрЗаменить", "StrReplace", "Находит в строке все вхождения подстроки поиска и заменяет ее.")
    private val sort = method("Сортировать", "Sort", "Сортирует таблицу значений.", "ТаблицаЗначений")
    private val sortArray = method("Сортировать", "Sort", "Сортирует коллекцию.", "ДанныеФормыКоллекция")
    private val table = PlatformTypeDefinition("ТаблицаЗначений", "", listOf(sort), emptyList(), emptyList(), nameEn = "ValueTable")
    private val collection = PlatformTypeDefinition("ДанныеФормыКоллекция", "", listOf(sortArray), emptyList(), emptyList())
    private val pictures = PlatformTypeDefinition("БиблиотекаКартинок", "", emptyList(), emptyList(), emptyList(), isEnum = true)
    private val picturesProperty = PropertyDefinition("БиблиотекаКартинок", "", "БиблиотекаКартинок", true)
    private val index = TextIndex(listOf(table, collection, pictures), listOf(replace), listOf(picturesProperty))

    @Test
    fun `one name keeps all elements`() {
        assertEquals(listOf(sort, sortArray), index.exact("сортировать", null))
        assertEquals(setOf(pictures, picturesProperty), index.exact("БиблиотекаКартинок", null).toSet())
        assertEquals(listOf(picturesProperty), index.exact("БиблиотекаКартинок", ApiType.PROPERTY))
    }

    @Test
    fun `english names and typos`() {
        assertEquals(listOf(replace), index.exact("StrReplace", null))
        assertEquals(listOf(table), index.exact("valuetable", null))
        assertEquals(listOf(replace), index.similar("СтрЗаминить"))
        assertTrue(index.similar("СовсемДругоеИмя").isEmpty())
    }

    @Test
    fun `english type and member pair`() {
        val names = TypeNames(listOf(table, collection))
        val search = TypeMemberSearch(names::candidates)
        assertEquals(sort, search.search("valuetable sort").single().item)
        assertEquals("exact-type-member", search.search("ValueTable Sort").single().matchType)
        assertEquals(sort, search.search("таблицазначений sor", ApiType.METHOD).single().item)
        assertTrue(search.search("valuetable sort", ApiType.PROPERTY).isEmpty())
    }

    @Test
    fun `words ignore prepositions and endings`() {
        assertEquals(replace, index.text("заменить подстроку в строке", null).first())
        assertEquals(sort, index.text("сортировка таблицы значений", null).first())
        assertTrue(index.text("СортироватьНеизвестное", null).isEmpty())
    }

    @Test
    fun `configuration object name resolves to the family card`() {
        fun card(name: String) = PlatformTypeDefinition(name, "", emptyList(), emptyList(), emptyList())
        val document = card("ДокументОбъект.<Имя документа>")
        val cube = card("ВнешнийИсточникДанныхКубМенеджер.<Имя внешнего источника>.<Имя куба>")
        val section = card("Табличная часть")
        val names = TypeNames(listOf(document, cube, section))
        assertEquals(listOf(document), names.candidates("ДокументОбъект.ЗаказКлиента"))
        assertEquals(listOf(cube), names.candidates("ВнешнийИсточникДанныхКубМенеджер.Склад.Продажи"))
        assertEquals(listOf(section), names.candidates("ДокументТабличнаяЧасть.ЗаказКлиента.Товары"))
        for (wrong in listOf("ДокументОбъект.А.Б", "ДокументОбъект.", "Неизвестный.Имя")) {
            assertTrue(names.candidates(wrong).isEmpty(), wrong)
        }
    }
}
