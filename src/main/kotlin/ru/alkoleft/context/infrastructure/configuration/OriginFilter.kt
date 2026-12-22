package ru.alkoleft.context.infrastructure.configuration

import org.springframework.beans.factory.annotation.Value
import org.springframework.http.HttpStatus
import org.springframework.stereotype.Component
import org.springframework.web.server.ServerWebExchange
import org.springframework.web.server.WebFilter
import org.springframework.web.server.WebFilterChain
import reactor.core.publisher.Mono
import java.net.URI

/**
 * Не даёт чужим сайтам обращаться к серверу через браузер пользователя (DNS rebinding); проверки Origin требует спецификация MCP.
 *
 * Обычные клиенты MCP заголовок Origin не присылают. С этого же компьютера доступ открыт,
 * остальные адреса перечисляет переменная MCP_ALLOWED_ORIGINS через запятую.
 */
@Component
class OriginFilter(
    @Value("\${MCP_ALLOWED_ORIGINS:}") allowedOrigins: String,
) : WebFilter {
    private val allowed = allowedOrigins.split(",").map { it.trim().trimEnd('/').lowercase() }.filter { it.isNotEmpty() }.toSet()

    override fun filter(
        exchange: ServerWebExchange,
        chain: WebFilterChain,
    ): Mono<Void> {
        val origin = exchange.request.headers.origin
        if (origin == null || isAllowed(origin)) return chain.filter(exchange)
        exchange.response.statusCode = HttpStatus.FORBIDDEN
        return exchange.response.setComplete()
    }

    private fun isAllowed(origin: String): Boolean =
        origin.lowercase() in allowed || runCatching { URI(origin).host }.getOrNull()?.lowercase() in LOCAL_HOSTS

    private companion object {
        val LOCAL_HOSTS = setOf("localhost", "127.0.0.1", "[::1]")
    }
}
