package ru.alkoleft.context.infrastructure.search

import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import ru.alkoleft.context.PlatformHelp
import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.exceptions.AmbiguousTypeException

/**
 * Запросы, которые поиск обязан понимать, на настоящей справке. Ожидаемый элемент должен войти в первые [TOP].
 * Меняя поиск, дополняйте список, а не ослабляйте его. Элемент записан как «Тип.Член» или «Имя».
 */
class SearchQualityTest {
    private val expected =
        """
        # точные имена
        СтрЗаменить => СтрЗаменить
        HTTPСоединение => HTTPСоединение
        ВидДвиженияНакопления => ВидДвиженияНакопления
        ПриНачалеРаботыСистемы => ГлобальныйКонтекст (Модуль приложения).ПриНачалеРаботыСистемы
        # тип и член
        Запрос Выполнить => Запрос.Выполнить
        Запрос.Выполнить => Запрос.Выполнить
        ДокументТабличнаяЧасть Количество => Табличная часть.Количество
        Массив.ВГраница => Массив.ВГраница
        ТабличныйДокумент.Записать => ТабличныйДокумент.Записать
        Расширение поля формы HTML => Расширение поля формы для поля HTML-документа
        # запись как в коде
        ФоновыеЗадания.Выполнить => МенеджерФоновыхЗаданий.Выполнить
        ФоновыеЗадания Выполнить => МенеджерФоновыхЗаданий.Выполнить
        Метаданные.НайтиПоТипу => ОбъектМетаданныхКонфигурация.НайтиПоТипу
        Справочники.Номенклатура.НайтиПоКоду => СправочникМенеджер.НайтиПоКоду
        Документы.ЗаказКлиента.СоздатьДокумент => ДокументМенеджер.СоздатьДокумент
        РегистрыСведений.КурсыВалют.СрезПоследних => РегистрСведенийМенеджер.СрезПоследних
        Константы.ВалютаУчета.Получить => КонстантаМенеджер.Получить
        Справочник.Номенклатура.НайтиПоКоду => СправочникМенеджер.НайтиПоКоду
        Catalogs.Items.FindByCode => СправочникМенеджер.НайтиПоКоду
        Catalog.Items.FindByCode => СправочникМенеджер.НайтиПоКоду
        # значение перечисления и сокращение
        HS256 => АлгоритмПодписиТокенаДоступа.HS256
        JWT => ТокенДоступа
        # член без типа
        Сортировать => ТаблицаЗначений.Сортировать
        УстановитьПараметр => Запрос.УстановитьПараметр
        ПередЗаписью => ДокументОбъект.ПередЗаписью
        ОбработкаПроведения => ДокументОбъект.ОбработкаПроведения
        ПриОткрытии => ФормаКлиентскогоПриложения.ПриОткрытии
        # английские имена
        StrReplace => СтрЗаменить
        StrSplit => СтрРазделить
        ValueIsFilled => ЗначениеЗаполнено
        ValueTable => ТаблицаЗначений
        ValueTable.Sort => ТаблицаЗначений.Сортировать
        Query Execute => Запрос.Выполнить
        # опечатки
        СтрЗаминить => СтрЗаменить
        ТаблицаЗначенй => ТаблицаЗначений
        ПоказатьВопросс => ПоказатьВопрос
        БлокировкаДаных => БлокировкаДанных
        # описание словами
        заменить подстроку в строке => СтрЗаменить
        разделить строку на массив => СтрРазделить
        сортировка таблицы значений => ТаблицаЗначений.Сортировать
        выгрузить результат запроса в таблицу => РезультатЗапроса.Выгрузить
        прочитать JSON из строки => ПрочитатьJSON
        текущая дата сеанса => ТекущаяДатаСеанса
        подключить обработчик ожидания => ПодключитьОбработчикОжидания
        открыть форму => ОткрытьФорму
        начать транзакцию => НачатьТранзакцию
        поместить во временное хранилище => ПоместитьВоВременноеХранилище
        округлить число => Окр
        """.trimIndent().lines().filterNot { it.startsWith("#") }.map { line -> line.split(" => ").let { it[0] to it[1] } }

    /** Функции БСП и выдуманные имена: поиск не должен выдавать близкое за найденное. */
    private val absent = listOf("ЗначениеРеквизитаОбъекта", "НесуществующийМетод", "СообщитьПользователю")

    @Test
    fun `known queries lead to the expected element`() {
        val failures =
            expected.mapNotNull { (query, element) ->
                val found = PlatformHelp.search.searchAll(query, limit = TOP).map(::title)
                if (element in found) null else "«$query»: нет $element, найдено $found"
            }
        assertTrue(failures.isEmpty(), failures.joinToString("\n", "Не прошли ${failures.size} из ${expected.size}:\n"))
    }

    @Test
    fun `exact names come first`() {
        for (query in listOf("СтрЗаменить", "Запрос.Выполнить", "StrReplace", "ТаблицаЗначений", "ValueTable.Sort", "СтрЗаминить")) {
            val element = expected.toMap()[query] ?: query
            assertTrue(title(PlatformHelp.search.searchAll(query, limit = 1).single()) == element, query)
        }
    }

    @Test
    fun `every manager property leads to its object manager`() {
        val properties = PlatformHelp.storage.properties.map { it.name }.filter { PlatformHelp.search.runCatching { getOwner("$it.Имя") }.isSuccess }
        assertTrue(properties.size == 20, "свойств ${properties.size}: $properties")
        for (name in properties) assertTrue("Менеджер.<" in PlatformHelp.search.getOwner("$name.Имя").name, name)
    }

    @Test
    fun `member name chooses between manager, object and reference`() {
        val owners =
            mapOf(
                ("Справочник.Номенклатура" to "НайтиПоКоду") to "СправочникМенеджер",
                ("Catalog.Items" to "FindByCode") to "СправочникМенеджер",
                ("Документ.ЗаказКлиента" to "ПередЗаписью") to "ДокументОбъект",
                ("Документы.ЗаказКлиента" to "СоздатьДокумент") to "ДокументМенеджер",
            )
        for ((call, owner) in owners) {
            assertTrue(PlatformHelp.search.findMemberByTypeAndName(call.first, call.second).ownerName.startsWith("$owner.<"), "$call")
        }
        // Реквизит есть и у объекта, и у ссылки: сервер просит уточнить, а не выбирает сам
        val error = runCatching { PlatformHelp.search.findMemberByTypeAndName("Справочник.Номенклатура", "Наименование") }.exceptionOrNull()
        assertTrue(error is AmbiguousTypeException, "$error")
    }

    @Test
    fun `failed names lead to a hint`() {
        fun hint(name: String) = PlatformHelp.search.suggest(name).map(::title)
        assertTrue("Справочники" in hint("Справочнки.Номенклатура"), hint("Справочнки.Номенклатура").toString())
        assertTrue("Запрос.Выполнить" in hint("Запрос.Выполнить"), hint("Запрос.Выполнить").toString())
        assertTrue(title(PlatformHelp.search.suggestMembers("Справочники", "НайтиПоКоду").first()) == "СправочникМенеджер.НайтиПоКоду")
        assertTrue(title(PlatformHelp.search.suggestMembers("ПолеФормы", "ПодсказкаВвода").first()) == "Расширение поля формы для поля ввода.ПодсказкаВвода")
        assertTrue(PlatformHelp.search.findInExtensions("ТаблицаЗначений", "Строк").isEmpty())
    }

    @Test
    fun `absent names are reported as absent`() {
        for (name in absent) assertTrue(PlatformHelp.search.isUnknownName(name), name)
        for (name in listOf("СтрЗаменить", "StrReplace", "Сортировать", "ДокументОбъект")) assertTrue(!PlatformHelp.search.isUnknownName(name), name)
    }

    private fun title(item: Definition) = listOfNotNull(item.owner?.substringBefore(".<"), item.name.substringBefore(".<")).joinToString(".")

    private companion object {
        const val TOP = 5
    }
}
