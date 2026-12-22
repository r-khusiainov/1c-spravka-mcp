package ru.alkoleft.context.infrastructure.configuration

import io.modelcontextprotocol.json.McpJsonMapper
import io.modelcontextprotocol.json.TypeRef
import io.modelcontextprotocol.server.transport.StdioServerTransportProvider
import io.modelcontextprotocol.spec.McpSchema
import io.modelcontextprotocol.spec.McpServerTransport
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import reactor.core.publisher.Mono
import java.time.Duration

class StdioTransportRetryTest {
    private val message = McpSchema.JSONRPCNotification("2.0", "test", null)

    private fun transport(send: () -> Mono<Void>) =
        object : McpServerTransport {
            override fun sendMessage(message: McpSchema.JSONRPCMessage): Mono<Void> = send()

            override fun closeGracefully(): Mono<Void> = Mono.empty()

            override fun <T> unmarshalFrom(
                data: Any,
                typeRef: TypeRef<T>,
            ): T = error("не используется")
        }

    @Test
    fun `ответ отправляется повторно, если транспорт был занят`() {
        var attempts = 0
        val busyTwice = transport { if (++attempts < 3) Mono.error(RuntimeException("Failed to enqueue message")) else Mono.empty() }

        RetryingTransport(busyTwice).sendMessage(message).block(Duration.ofSeconds(5))

        assertEquals(3, attempts)
    }

    @Test
    fun `другие ошибки не повторяются`() {
        var attempts = 0
        val broken =
            transport {
                attempts++
                Mono.error(IllegalStateException("закрыт"))
            }

        val result = runCatching { RetryingTransport(broken).sendMessage(message).block(Duration.ofSeconds(5)) }

        assertTrue(result.exceptionOrNull() is IllegalStateException)
        assertEquals(1, attempts)
    }

    @Test
    fun `стандартный транспорт stdio оборачивается`() {
        val provider = StdioServerTransportProvider(McpJsonMapper.getDefault())

        assertTrue(StdioTransportRetry().postProcessAfterInitialization(provider, "stdioServerTransport") is RetryingTransportProvider)
    }
}
