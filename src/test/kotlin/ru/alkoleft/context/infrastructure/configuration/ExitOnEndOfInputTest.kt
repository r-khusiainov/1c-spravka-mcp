package ru.alkoleft.context.infrastructure.configuration

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

class ExitOnEndOfInputTest {
    @Test
    fun `сервер завершается один раз и только в конце ввода`() {
        val exited = CountDownLatch(1)
        val input = ExitOnEndOfInput("запрос".byteInputStream(), graceMillis = 0) { exited.countDown() }

        val buffer = ByteArray(100)
        assertEquals("запрос", String(buffer, 0, input.read(buffer)))
        assertEquals(1L, exited.count)

        assertEquals(-1, input.read(buffer))
        assertTrue(exited.await(5, TimeUnit.SECONDS))
    }
}
