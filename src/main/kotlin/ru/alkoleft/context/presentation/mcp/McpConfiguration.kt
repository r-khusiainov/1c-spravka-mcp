/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.presentation.mcp

import com.fasterxml.jackson.databind.DeserializationFeature
import io.modelcontextprotocol.json.McpJsonMapper
import io.modelcontextprotocol.json.jackson.JacksonMcpJsonMapper
import org.springframework.boot.ApplicationRunner
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration
import ru.alkoleft.context.business.persistent.PlatformContextRepository

@Configuration
class McpConfiguration {
    init {
        // В режиме http SDK разбирает параметры запросов общим JSON-преобразователем, который отвергает незнакомые поля.
        // Клиенты новых версий протокола присылают их уже при подключении (Codex: capabilities.elicitation.form).
        (McpJsonMapper.getDefault() as JacksonMcpJsonMapper).objectMapper.disable(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES)
    }

    /** Справка загружается при запуске, а не при первом запросе. */
    @Bean
    fun warmUp(repository: PlatformContextRepository) = ApplicationRunner { runCatching { repository.findType("ГлобальныйКонтекст") } }
}
