package ru.alkoleft.context.infrastructure.configuration

import java.io.FilterInputStream
import java.io.InputStream
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread
import kotlin.system.exitProcess

/**
 * Завершает сервер stdio, когда клиент закрыл поток ввода: иначе процесс остаётся в памяти без клиента.
 *
 * Пауза [graceMillis] даёт отправить ответы на уже принятые запросы.
 */
class ExitOnEndOfInput(
    input: InputStream,
    private val graceMillis: Long = 2_000,
    private val exit: () -> Unit = { exitProcess(0) },
) : FilterInputStream(input) {
    private val ended = AtomicBoolean()

    override fun read(): Int = super.read().also(::check)

    override fun read(
        buffer: ByteArray,
        offset: Int,
        length: Int,
    ): Int = super.read(buffer, offset, length).also(::check)

    private fun check(result: Int) {
        if (result == -1 && ended.compareAndSet(false, true)) {
            thread(isDaemon = true, name = "stdin-closed") {
                Thread.sleep(graceMillis)
                exit()
            }
        }
    }
}
