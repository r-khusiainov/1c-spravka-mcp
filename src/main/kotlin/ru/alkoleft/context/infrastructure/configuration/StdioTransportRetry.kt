package ru.alkoleft.context.infrastructure.configuration

import io.modelcontextprotocol.server.transport.StdioServerTransportProvider
import io.modelcontextprotocol.spec.McpSchema
import io.modelcontextprotocol.spec.McpServerSession
import io.modelcontextprotocol.spec.McpServerTransport
import io.modelcontextprotocol.spec.McpServerTransportProvider
import org.springframework.beans.factory.config.BeanPostProcessor
import org.springframework.stereotype.Component
import reactor.core.publisher.Mono
import reactor.util.retry.Retry
import java.time.Duration

/**
 * Не теряет ответы в режиме stdio.
 *
 * MCP Java SDK отклоняет сообщение («Failed to enqueue message»), если в этот момент другой поток ещё пишет предыдущее.
 * Отклонённое сообщение не отправлено, поэтому его безопасно повторить; без повтора клиент ждёт ответа бесконечно.
 */
@Component
class StdioTransportRetry : BeanPostProcessor {
    override fun postProcessAfterInitialization(bean: Any, beanName: String): Any =
        if (bean is StdioServerTransportProvider) RetryingTransportProvider(bean) else bean
}

internal class RetryingTransportProvider(
    private val provider: McpServerTransportProvider,
) : McpServerTransportProvider by provider {
    override fun setSessionFactory(factory: McpServerSession.Factory) =
        provider.setSessionFactory { factory.create(RetryingTransport(it)) }

    override fun protocolVersions(): List<String> = provider.protocolVersions()

    override fun close() = provider.close()
}

internal class RetryingTransport(
    private val transport: McpServerTransport,
) : McpServerTransport by transport {
    override fun sendMessage(message: McpSchema.JSONRPCMessage): Mono<Void> =
        Mono
            .defer { transport.sendMessage(message) }
            .retryWhen(
                Retry
                    .fixedDelay(MAX_ATTEMPTS, Duration.ofMillis(1))
                    .filter { it.message == "Failed to enqueue message" },
            )

    override fun protocolVersions(): List<String> = transport.protocolVersions()

    override fun close() = transport.close()

    private companion object {
        const val MAX_ATTEMPTS = 5000L
    }
}
