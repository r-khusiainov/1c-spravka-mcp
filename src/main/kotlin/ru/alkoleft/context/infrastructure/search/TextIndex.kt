package ru.alkoleft.context.infrastructure.search

import ru.alkoleft.context.business.entities.Definition
import ru.alkoleft.context.business.entities.MethodDefinition
import ru.alkoleft.context.business.entities.PlatformTypeDefinition
import ru.alkoleft.context.business.entities.PropertyDefinition
import ru.alkoleft.context.business.entities.apiStatus
import ru.alkoleft.context.business.valueobjects.ApiType
import kotlin.math.ln

/** Тип-владелец члена; у типов и глобальных элементов пусто. */
val Definition.owner: String?
    get() =
        when (this) {
            is MethodDefinition -> ownerType
            is PropertyDefinition -> ownerType
            is PlatformTypeDefinition -> null
        }

/** Английское имя из справки. */
internal val Definition.english: String
    get() =
        when (this) {
            is MethodDefinition -> nameEn
            is PropertyDefinition -> nameEn
            is PlatformTypeDefinition -> nameEn
        }

/**
 * Индекс всех элементов справки, включая члены типов: русские и английские имена (одно имя — много элементов),
 * слова имени и описания, похожие имена для опечаток.
 */
class TextIndex(
    types: List<PlatformTypeDefinition>,
    methods: List<MethodDefinition>,
    properties: List<PropertyDefinition>,
) {
    private val items: List<Definition> =
        buildList {
            addAll(methods)
            addAll(properties)
            for (type in types) {
                add(type)
                // Члены псевдотипа «ГлобальныйКонтекст» уже добавлены, кроме событий
                if (type.name != GLOBAL_CONTEXT) {
                    addAll(type.methods)
                    // Значения перечислений ищутся через само перечисление
                    if (!type.isEnum) addAll(type.properties)
                }
                addAll(type.events)
            }
        }

    private val byName = HashMap<String, MutableList<Definition>>()
    private val enumValues =
        types
            .filter { it.isEnum }
            .flatMap { it.properties }
            .flatMap { value -> setOf(value.name.lowercase(), value.nameEn.lowercase()).filter { it.isNotBlank() }.map { it to value } }
            .groupBy({ it.first }, { it.second })
    private val postings = HashMap<String, IntArray>()
    private val weights = HashMap<String, FloatArray>()

    init {
        val terms = HashMap<String, MutableList<Pair<Int, Float>>>()
        items.forEachIndexed { id, item ->
            for (name in setOf(item.name.lowercase(), item.english.lowercase(), item.name.substringBefore(".<").lowercase())) {
                if (name.isNotBlank()) byName.getOrPut(name) { ArrayList(1) }.add(item)
            }
            val scores = HashMap<String, Float>()
            stems(item.description.lineSequence().firstOrNull().orEmpty().take(DESCRIPTION_CHARS)).forEach { scores[it] = 1f }
            item.owner?.let { owner -> stems(owner).forEach { scores.merge(it, 1.5f, ::maxOf) } }
            val nameStems = stems(item.name)
            // Короткое имя, полностью покрытое запросом, ценнее длинного
            nameStems.forEach { scores[it] = 2f + 2f / nameStems.size }
            scores.forEach { (term, weight) -> terms.getOrPut(term) { ArrayList() }.add(id to weight) }
        }
        terms.forEach { (term, list) ->
            postings[term] = IntArray(list.size) { list[it].first }
            weights[term] = FloatArray(list.size) { list[it].second }
        }
    }

    fun exact(
        name: String,
        type: ApiType?,
    ): List<Definition> =
        byName[name.trim().lowercase()]
            .orEmpty()
            .filter { it.matches(type) }
            .sortedWith(compareBy({ if (it.owner == null) 0 else 1 }, { if (it.apiStatus.isThickClientOnly) 1 else 0 }, { popularity(it) }))

    /** Значения перечислений с точным именем. */
    fun enumValues(name: String): List<Definition> = enumValues[name.trim().lowercase()].orEmpty()

    /** Поиск по словам имени и описания; в ответе — элементы, где нашлась хотя бы половина слов запроса (для одного имени — все). */
    fun text(
        query: String,
        type: ApiType?,
        limit: Int = 50,
    ): List<Definition> {
        val words = stems(ABBREVIATIONS[query.trim().lowercase()] ?: query)
        if (words.isEmpty()) return emptyList()
        val score = HashMap<Int, Float>()
        val hits = HashMap<Int, Int>()
        for (word in words) {
            val ids = postings[word] ?: continue
            val idf = ln(1f + items.size.toFloat() / ids.size)
            val weight = weights.getValue(word)
            for (i in ids.indices) {
                score.merge(ids[i], idf * weight[i], Float::plus)
                hits.merge(ids[i], 1, Int::plus)
            }
        }
        // Одно СоставноеИмя — это имя, а не описание: частичное совпадение вводило бы в заблуждение
        val required = if (query.trim().none { it.isWhitespace() }) words.size else (words.size + 1) / 2
        return score.entries
            .asSequence()
            .filter { hits.getValue(it.key) >= required && items[it.key].matches(type) }
            .map { (id, value) ->
                val item = items[id]
                val coverage = hits.getValue(id).toFloat() / words.size
                val penalty = if (item.apiStatus.isThickClientOnly || item.apiStatus.isDeprecated) 0.6f else 1f
                // ОткрытьФорму для запроса «открыть форму» важнее, чем Форма.Открыть
                val named = if (stems(item.name).containsAll(words)) 1.6f else 1f
                item to value * coverage * coverage * penalty * named
            }.sortedWith(compareByDescending<Pair<Definition, Float>> { it.second }.thenBy { popularity(it.first) }.thenBy { it.first.name })
            .take(limit)
            .map { it.first }
            .toList()
    }

    /** Есть ли в справке элемент ровно с таким именем (русским или английским). */
    fun contains(name: String) = name.trim().lowercase().let { it in byName || it in enumValues }

    /** Имена на расстоянии одной-двух правок от [name]. */
    fun similar(
        name: String,
        type: ApiType? = null,
        limit: Int = 5,
    ): List<Definition> {
        val key = name.trim().lowercase()
        if (key.length < 4) return emptyList()
        val max = if (key.length < 7) 1 else 2
        return byName.keys
            .asSequence()
            .filter { kotlin.math.abs(it.length - key.length) <= max }
            .mapNotNull { candidate -> distance(key, candidate, max).takeIf { it <= max }?.let { candidate to it } }
            .sortedWith(compareBy({ it.second }, { it.first }))
            .flatMap { exact(it.first, type).take(2) }
            .distinctBy { it.owner to it.name }
            .take(limit)
            .toList()
    }

    private fun Definition.matches(type: ApiType?): Boolean =
        when (type) {
            ApiType.METHOD -> this is MethodDefinition && !isEvent
            ApiType.PROPERTY -> this is PropertyDefinition
            ApiType.TYPE -> this is PlatformTypeDefinition
            else -> true
        }

    companion object {
        private const val GLOBAL_CONTEXT = "ГлобальныйКонтекст"
        private const val DESCRIPTION_CHARS = 300

        /** Сокращения, которых в справке нет: там только полная запись. */
        private val ABBREVIATIONS = mapOf("jwt" to "JSON Web Token")
        private val STOP_WORDS =
            setOf("в", "во", "и", "или", "на", "по", "из", "с", "со", "к", "ко", "от", "до", "для", "о", "об", "у", "за", "при", "как", "не", "что", "это", "the", "a", "of", "in", "to", "for")
        private val SPLIT = Regex("(?<=[а-яёa-z0-9])(?=[А-ЯЁA-Z])|(?<=[A-Z])(?=[А-ЯЁ])|(?<=[А-ЯЁ])(?=[A-Z])|[^\\p{L}\\p{N}]+")
        private val ENDINGS =
            listOf(
                "иями", "ями", "ами", "ого", "его", "ому", "ему", "ыми", "ими", "ться", "ость", "ости", "ение", "ения", "ании", "ание", "ания",
                "ать", "ять", "ить", "еть", "ует", "ает", "яет", "ый", "ий", "ой", "ая", "яя", "ое", "ее", "ые", "ие", "ых", "их", "ым", "им",
                "ом", "ем", "ов", "ев", "ей", "ах", "ях", "ую", "юю", "ию", "ия", "ии", "ка", "ки", "ку", "ке", "а", "я", "о", "е", "ы", "и", "у", "ю", "ь", "й",
            )

        /** Чаще нужные типы идут раньше при равной оценке. */
        private val COMMON_OWNERS =
            listOf("Запрос", "ТаблицаЗначений", "Массив", "Структура", "Соответствие", "СписокЗначений", "ДокументОбъект", "СправочникОбъект", "ДокументСсылка", "СправочникСсылка", "ФормаКлиентскогоПриложения", "ТаблицаФормы")

        private fun popularity(item: Definition): Int {
            val owner = (item.owner ?: return -1).substringBefore(".<")
            return COMMON_OWNERS.indexOf(owner).let { if (it < 0) COMMON_OWNERS.size else it }
        }

        fun stems(text: String): Set<String> =
            text
                .split(SPLIT)
                .asSequence()
                .map { it.lowercase().replace('ё', 'е') }
                .filter { it.isNotBlank() && it !in STOP_WORDS }
                .map(::stem)
                .toSet()

        private fun stem(word: String): String {
            val ending = ENDINGS.firstOrNull { word.endsWith(it) && word.length - it.length >= 4 } ?: return word
            return word.dropLast(ending.length)
        }

        /** Расстояние Дамерау — Левенштейна с отсечением по [max]. */
        internal fun distance(
            a: String,
            b: String,
            max: Int,
        ): Int {
            var beforePrevious = IntArray(b.length + 1)
            var previous = IntArray(b.length + 1) { it }
            for (i in 1..a.length) {
                val current = IntArray(b.length + 1)
                current[0] = i
                var best = i
                for (j in 1..b.length) {
                    val cost = if (a[i - 1] == b[j - 1]) 0 else 1
                    var value = minOf(previous[j] + 1, current[j - 1] + 1, previous[j - 1] + cost)
                    if (i > 1 && j > 1 && a[i - 1] == b[j - 2] && a[i - 2] == b[j - 1]) value = minOf(value, beforePrevious[j - 2] + 1)
                    current[j] = value
                    best = minOf(best, value)
                }
                if (best > max) return max + 1
                beforePrevious = previous
                previous = current
            }
            return previous[b.length]
        }
    }
}
