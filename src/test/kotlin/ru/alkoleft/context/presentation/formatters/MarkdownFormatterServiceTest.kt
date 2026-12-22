package ru.alkoleft.context.presentation.formatters

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import ru.alkoleft.context.business.entities.ApiStatus
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.ParameterDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.entities.Signature

class MarkdownFormatterServiceTest {
    private val formatter = MarkdownFormatterService()
    private val status = ApiStatus("Не рекомендуется использовать, начиная с версии 8.3.13.", listOf("Новый"), "Доступен, начиная с версии 8.0.", "Сервер, толстый клиент.\nОсобенность.")
    private val method =
        MethodDefinition(
            "Метод", "Первая фраза. Вторая фраза.\nТретья.", "Число,Строка",
            listOf(Signature("По индексу", listOf(ParameterDefinition("А", "Число", "Описание А.", true), ParameterDefinition("Б", "Т1,Т2,Т3,Т4,Т5,Т6", "Описание Б.")), "Описание варианта.")),
            status, "Описание результата.", ownerType = "Тип", note = "Примечание метода.",
        )

    @Test
    fun `card keeps every text of the help`() {
        val card = formatter.formatMember(method, "Тип")
        for (part in listOf("Тип.Метод(А, Б?) → Число|Строка", "Не рекомендуется использовать, начиная с версии 8.3.13.", "Рекомендуется использовать: `Новый`", "Вторая фраза.", "Третья.",
            "По индексу", "Описание варианта.", "- А (Число): Описание А.", "- Б? (Т1|Т2|Т3|Т4|Т5|Т6): Описание Б.", "Описание результата.", "Примечание метода.", "8.0", "Особенность.")) {
            assertTrue(part in card, part)
        }
    }

    @Test
    fun `search line is short and names the owner`() {
        val lines = formatter.formatSearchResults(listOf(method, method), limitReached = true).lines()
        assertEquals("метод Тип.Метод(А: Число, Б?: Т1|Т2|Т3|Т4|…ещё 2) → Число|Строка ⚠️ не рекомендуется, замена: Новый — Первая фраза.", lines[0])
        assertTrue("limit" in lines.last())
    }

    @Test
    fun `single enum in search does not list its values`() {
        val values = List(300) { PropertyDefinition("Значение$it", "Описание", "Перечень", true, ownerType = "Перечень") }
        val enum = PlatformTypeDefinition("Перечень", "Набор.", emptyList(), values, emptyList(), isEnum = true)
        assertTrue(formatter.formatSearchResults(listOf(enum)).length < 200)
        val card = formatter.formatMember(enum)
        assertTrue(card.length < 9_000 && "Значение299" in card)
    }

    @Test
    fun `large type lists every name within the limit and filter gives details`() {
        val type = PlatformTypeDefinition("Тип", "", List(400) { method.copy(name = "Метод$it") }, emptyList(), emptyList())
        val list = formatter.formatTypeMembers(type)
        assertTrue(list.length < 9_000 && "Метод399" in list && "filter" in list)
        assertTrue("А: Число" in formatter.formatTypeMembers(type, filter = "метод399"))
        val full = formatter.formatTypeMembers(type, full = true)
        assertTrue(full.length < 35_000 && "Остальные:" in full && "Метод399" in full)
    }

    @Test
    fun `global events are grouped by module in every list`() {
        fun event(module: String) = MethodDefinition("ПриНачалеРаботыСистемы", "Возникает.", "", emptyList(), isEvent = true, ownerType = "ГлобальныйКонтекст ($module)")
        val events = listOf(event("Модуль приложения"), event("Модуль внешнего соединения"))
        val global = PlatformTypeDefinition("ГлобальныйКонтекст", "", emptyList(), emptyList(), emptyList(), events = events)
        val big = global.copy(methods = List(900) { method.copy(name = "Метод$it", ownerType = null) })
        for (list in listOf(formatter.formatTypeMembers(global), formatter.formatTypeMembers(big), formatter.formatTypeMembers(big, filter = "ПриНачале"))) {
            assertTrue("События (Модуль приложения):\nПриНачалеРаботыСистемы" in list, list.takeLast(300))
            assertTrue("События (Модуль внешнего соединения):\nПриНачалеРаботыСистемы" in list)
        }
        val form = PlatformTypeDefinition("Форма", "", emptyList(), emptyList(), emptyList(), events = listOf(event("x").copy(ownerType = "Форма")))
        assertTrue("События:\n" in formatter.formatTypeMembers(form))
    }

    @Test
    fun `empty type differs from unknown one`() {
        val answer = formatter.formatTypeMembers(PlatformTypeDefinition("Пустой", "", emptyList(), emptyList(), emptyList()))
        assertTrue("есть в справке" in answer)
        assertFalse("❌" in answer)
    }
}
