/*
 * Copyright (c) 2025 alkoleft. All rights reserved.
 * This file is part of the mcp-bsl-context project.
 *
 * Licensed under the MIT License. See LICENSE file in the project root for full license information.
 */

package ru.alkoleft.context.infrastructure.persistent.storage

import io.github.oshai.kotlinlogging.KotlinLogging
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.infrastructure.hbk.models.MethodInfo
import ru.alkoleft.context.infrastructure.hbk.models.PropertyInfo
import java.nio.file.Path
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.locks.ReentrantReadWriteLock
import kotlin.concurrent.read
import kotlin.concurrent.write

private val logger = KotlinLogging.logger {}

const val GLOBAL_CONTEXT_TYPE = "ГлобальныйКонтекст"

class PlatformContextStorage(
    private val loader: PlatformContextLoader,
    val platformPath: Path,
) {
    var methods: List<MethodDefinition> = emptyList()
    var properties: List<PropertyDefinition> = emptyList()
    var types: List<PlatformTypeDefinition> = emptyList()
    private var enums: Map<String, List<PropertyDefinition>> = emptyMap()
    private val indexInitialized = AtomicBoolean(false)
    private val lock = ReentrantReadWriteLock()

    /** Значения перечисления; у других типов пусто. */
    fun enumValues(typeName: String): List<PropertyDefinition> = enums[typeName].orEmpty()

    fun load() {
        logger.debug { "Вызвана загрузка платформенного контекста" }
        // Быстрая проверка с read lock
        lock.read {
            if (indexInitialized.get()) {
                logger.debug { "Контекст уже инициализирован (read lock)" }
                return
            }
        }

        // Инициализация с write lock
        return lock.write {
            // Двойная проверка в write lock
            if (indexInitialized.get()) {
                logger.debug { "Контекст уже инициализирован (write lock)" }
                return
            } else {
                logger.info { "Инициализация платформенного контекста..." }
                loadPlatformContext()
                logger.info { "Платформенный контекст успешно инициализирован" }
            }
        }
    }

    /**
     * «Рекомендуется использовать: ПодробноеПредставлениеОшибки» у одноимённого глобального метода означает метод другого объекта:
     * замена дополняется владельцем — «ОбработкаОшибок.ПодробноеПредставлениеОшибки».
     */
    private fun nameReplacementOwners() {
        fun String.full(own: String): String {
            if (!equals(own, ignoreCase = true)) return this
            val owners = types.filter { type -> type.name != GLOBAL_CONTEXT_TYPE && type.methods.any { it.name.equals(own, ignoreCase = true) && !it.status.isDeprecated } }
            val owner = owners.singleOrNull() ?: return this
            return "${properties.firstOrNull { it.propertyType == owner.name }?.name ?: owner.name}.$this"
        }
        methods = methods.map { method -> method.copy(status = method.status.copy(replacements = method.status.replacements.map { it.full(method.name) })) }
        types = types.map { if (it.name == GLOBAL_CONTEXT_TYPE) it.copy(methods = methods) else it }
    }

    private fun loadPlatformContext() {
        if (indexInitialized.get()) {
            logger.debug { "Контекст уже инициализирован (loadPlatformContext)" }
            return
        }
        logger.info { "Загрузка платформенного контекста..." }
        loader.loadPlatformContext(platformPath) {
            methods = globalMethods().map(MethodInfo::toEntity).toList()
            properties = globalProperties().map(PropertyInfo::toEntity).toList()
            val objectTypes = types().map { it.toEntity() }.toList()
            val enumTypes = enums().map { it.toEntity() }.toList()
            logger.info { "Загружено перечислений: ${enumTypes.size}" }
            val globalEvents = globalEvents().map { (module, event) -> event.toEventEntity("$GLOBAL_CONTEXT_TYPE ($module)") }
            logger.info { "Загружено глобальных событий: ${globalEvents.size}" }
            // Псевдотип «ГлобальныйКонтекст»: getMember/getMembers по глобальным методам, свойствам и событиям
            val globalContext =
                PlatformTypeDefinition(
                    name = GLOBAL_CONTEXT_TYPE,
                    description = "Глобальный контекст: глобальные методы, свойства и события модулей приложения, сеанса и внешнего соединения.",
                    methods = methods,
                    properties = properties,
                    constructors = emptyList(),
                    events = globalEvents,
                )
            types = disambiguateTypeNames(objectTypes + enumTypes).map { it.withOwners() } + globalContext
            val renamedCount = types.count { it.description.contains(RENAMED_TYPE_NOTE) }
            logger.info { "Одноимённых типов переименовано: $renamedCount" }
        }
        nameReplacementOwners()
        enums = types.filter { it.isEnum }.associate { it.name to it.properties }
        logger.info { "Загружено: методы=${methods.size}, свойства=${properties.size}, типы=${types.size}" }
        indexInitialized.set(true)
    }
}
