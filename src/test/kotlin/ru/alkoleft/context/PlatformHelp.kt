package ru.alkoleft.context

import ru.alkoleft.context.business.services.ContextSearchService
import ru.alkoleft.context.infrastructure.persistent.repositories.PlatformRepository
import ru.alkoleft.context.infrastructure.persistent.storage.PlatformContextLoader
import ru.alkoleft.context.infrastructure.persistent.storage.PlatformContextStorage
import ru.alkoleft.context.infrastructure.search.SimpleSearchEngine
import java.nio.file.Path

/** Настоящая справка из каталога platform.context.path; загружается один раз на все тесты. */
object PlatformHelp {
    val storage by lazy {
        val path = checkNotNull(System.getProperty("platform.context.path")) { "Укажите -PPLATFORM_PATH=<каталог с shcntx_ru.hbk>" }
        PlatformContextStorage(PlatformContextLoader(), Path.of(path)).also { it.load() }
    }
    val search by lazy {
        val engine = SimpleSearchEngine(storage).also { it.initialize(storage) }
        ContextSearchService(PlatformRepository(engine, storage))
    }
}
