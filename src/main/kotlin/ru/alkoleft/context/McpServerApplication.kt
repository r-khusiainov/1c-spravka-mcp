/*
 * Copyright (c) 2024-2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context

import kotlinx.cli.ArgParser
import kotlinx.cli.ArgType
import kotlinx.cli.default
import org.springframework.boot.autoconfigure.SpringBootApplication
import org.springframework.boot.runApplication
import ru.alkoleft.context.infrastructure.configuration.ExitOnEndOfInput

@SpringBootApplication
class McpServerApplication

fun main(args: Array<String>) {
    val parser = ArgParser("1c-spravka-mcp")

    val platformPath by parser.option(
        ArgType.String,
        shortName = "p",
        fullName = "platform-path",
        description = "Путь к каталогу платформы 1С",
    )
    val verbose by parser.option(
        ArgType.Boolean,
        shortName = "v",
        fullName = "verbose",
        description = "Включить отладочное логирование",
    )
    val mode by parser
        .option(
            ArgType.Choice(listOf("stdio", "http", "sse"), { it }),
            shortName = "m",
            fullName = "mode",
            description = "Режим работы: stdio (стандартный ввод/вывод), http (Streamable HTTP) или sse (прежний транспорт HTTP+SSE)",
        ).default("stdio")
    val host by parser
        .option(
            ArgType.String,
            fullName = "host",
            description = "Адрес для http и sse; 0.0.0.0 открывает сервер в сеть",
        ).default("127.0.0.1")
    val port by parser.option(
        ArgType.Int,
        fullName = "port",
        description = "Порт для http и sse (по умолчанию 8080)",
    )

    parser.parse(args)

    // Настройка пути к платформе
    if (!platformPath.isNullOrBlank()) {
        System.setProperty("platform.context.path", platformPath as String)
    }

    // Настройка логирования
    if (verbose ?: false) {
        System.setProperty("logging.level.root", "DEBUG")
    }

    if (mode == "stdio") {
        System.setIn(ExitOnEndOfInput(System.`in`))
    } else {
        System.setProperty("server.address", host)
        port?.let { System.setProperty("server.port", it.toString()) }
    }

    runApplication<McpServerApplication>(*args) {
        setDefaultProperties(mapOf("spring.profiles.active" to mode))
    }
}
