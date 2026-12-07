package ru.alkoleft.context.presentation.mcp

internal object StartupReference {
    private val preprocessorQueries =
        setOf(
            "инструкции препроцессора",
            "толстыйклиентуправляемоеприложение",
            "thickclientmanagedapplication",
            "толстыйклиентобычноеприложение",
            "thickclientordinaryapplication",
            "тонкийклиент",
            "thinclient",
            "вебклиент",
            "webclient",
        )

    fun isPreprocessorQuery(query: String): Boolean =
        query.trim().removePrefix("#").trim().lowercase() in preprocessorQueries

    val preprocessor =
        """

        ## Инструкции препроцессора BSL

        | Условие `#Если` | Английское имя | Файловый режим | Клиент-серверный режим |
        | --- | --- | --- | --- |
        | ТолстыйКлиентУправляемоеПриложение | ThickClientManagedApplication | Клиентская и серверная части толстого клиента в управляемом режиме | Клиентская часть толстого клиента в управляемом режиме |
        | ТолстыйКлиентОбычноеПриложение | ThickClientOrdinaryApplication | Клиентская и серверная части толстого клиента в обычном режиме | Клиентская часть толстого клиента в обычном режиме |
        | ТонкийКлиент | ThinClient | Клиентская часть тонкого клиента | Клиентская часть тонкого клиента |
        | ВебКлиент | WebClient | Клиентская часть веб-клиента | Клиентская часть веб-клиента |

        [Руководство разработчика 1С:Предприятия 8.3.27, раздел 4.8.1.2](https://1c-dn.com/library/tutorials/1c_enterprise_developer_guide_8_3_27/?sphrase_id=1808293)
        """.trimIndent().let { "\n\n$it" }

    fun forMember(owner: String, name: String): String =
        if (owner == "ГлобальныйКонтекст" && name == "ПередНачаломРаботыСистемы") {
            """

            ### Диалоги до открытия главного окна

            По данным ИТС на момент публикации статьи, в этом обработчике нельзя дождаться ответа в немодальном диалоге до открытия главного окна управляемого приложения.

            [Разработка конфигураций в режиме без использования модальности](https://its.1c.ru/docs/v8nonmodal/)
            """.trimIndent().let { "\n\n$it" }
        } else {
            ""
        }
}
