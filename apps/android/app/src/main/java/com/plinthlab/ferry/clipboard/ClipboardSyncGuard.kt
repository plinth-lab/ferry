package com.plinthlab.ferry.clipboard

import java.nio.charset.StandardCharsets
import java.security.MessageDigest

/**
 * Pure, concurrency-safe deduplication & anti-echo state machine for bidirectional clipboard sync.
 *
 * Prevents infinite ping-pong loops between Android <-> Desktop / LAN Peers:
 * 1. Any remote clipboard written locally is registered in [suppressedHashes] for [suppressWindowMs]
 *    so the immediately resulting system onPrimaryClipChanged callback is ignored.
 * 2. Any local clipboard just uploaded is also remembered so stale SSE echoes from desktop or
 *    duplicate OS callbacks are suppressed.
 * 3. Temporary internal clipboard writes (e.g. FerryTextExpandService paste+restore) can call
 *    [markInternalWrite] / [suppressBriefly] to avoid leaking transient content.
 * 4. Sensitive items (Android 13+ EXTRA_IS_SENSITIVE passwords/OTPs) and >256 KiB payloads are skipped.
 */
class ClipboardSyncGuard(
    private val suppressWindowMs: Long = DEFAULT_SUPPRESS_WINDOW_MS,
    private val maxTextBytes: Int = MAX_TEXT_BYTES,
) {
    sealed class Decision {
        data class Accept(val hash: String, val text: String) : Decision()
        data class Skip(val reason: String) : Decision()
    }

    private val lock = Any()
    private val suppressedLocalHashes = LinkedHashMap<String, Long>()
    private val recentLocalUploadHashes = LinkedHashMap<String, Long>()
    private var lastLocalHash: String = ""
    private var lastRemoteHash: String = ""
    private var globalSuppressUntilMs: Long = 0L

    /**
     * Evaluate whether a locally observed clipboard change should be uploaded to paired peers.
     */
    fun shouldUploadLocal(
        rawText: String,
        isSensitive: Boolean = false,
        nowMs: Long = System.currentTimeMillis(),
    ): Decision = synchronized(lock) {
        if (isSensitive) {
            return Decision.Skip("sensitive")
        }
        val text = rawText
        if (text.isBlank()) {
            return Decision.Skip("blank")
        }
        if (text.toByteArray(StandardCharsets.UTF_8).size > maxTextBytes) {
            return Decision.Skip("too_large")
        }
        if (nowMs < globalSuppressUntilMs) {
            return Decision.Skip("internal_suppress_window")
        }

        pruneExpiredLocked(suppressedLocalHashes, nowMs)
        pruneExpiredLocked(recentLocalUploadHashes, nowMs)

        val hash = sha256Hex(text)
        if (suppressedLocalHashes.containsKey(hash)) {
            return Decision.Skip("remote_or_internal_echo")
        }
        if (hash == lastLocalHash) {
            return Decision.Skip("duplicate_consecutive_local")
        }

        lastLocalHash = hash
        putBoundedLocked(recentLocalUploadHashes, hash, nowMs + suppressWindowMs)
        Decision.Accept(hash = hash, text = text)
    }

    /**
     * Evaluate whether an incoming remote clipboard item should be written into Android's clipboard.
     * When accepted, automatically arms the anti-echo suppression entry for the upcoming local callback.
     */
    fun shouldApplyRemote(
        rawText: String,
        fromDeviceId: String,
        localDeviceIds: Set<String> = emptySet(),
        nowMs: Long = System.currentTimeMillis(),
    ): Decision = synchronized(lock) {
        val text = rawText
        if (text.isBlank()) {
            return Decision.Skip("blank")
        }
        if (text.toByteArray(StandardCharsets.UTF_8).size > maxTextBytes) {
            return Decision.Skip("too_large")
        }
        val sender = fromDeviceId.trim()
        if (sender.isNotEmpty() && localDeviceIds.any { it.equals(sender, ignoreCase = true) }) {
            return Decision.Skip("self_origin")
        }

        pruneExpiredLocked(suppressedLocalHashes, nowMs)
        pruneExpiredLocked(recentLocalUploadHashes, nowMs)

        val hash = sha256Hex(text)
        if (recentLocalUploadHashes.containsKey(hash)) {
            return Decision.Skip("recent_local_upload_echo")
        }
        if (hash == lastRemoteHash && suppressedLocalHashes.containsKey(hash)) {
            return Decision.Skip("duplicate_recent_remote")
        }

        lastRemoteHash = hash
        lastLocalHash = hash
        putBoundedLocked(suppressedLocalHashes, hash, nowMs + suppressWindowMs)
        Decision.Accept(hash = hash, text = text)
    }

    /**
     * Roll back an armed remote-apply suppression entry if writing to Android's clipboard failed,
     * so retries and subsequent user copies are not mistakenly suppressed.
     */
    fun revertRemoteApply(hash: String) = synchronized(lock) {
        if (hash.isBlank()) return@synchronized
        suppressedLocalHashes.remove(hash)
        if (lastRemoteHash == hash) {
            lastRemoteHash = ""
        }
        if (lastLocalHash == hash) {
            lastLocalHash = ""
        }
    }

    /**
     * Mark an internal clipboard write (such as FerryTextExpandService paste+restore or explicit UI copy
     * that shouldn't bounce back) so the subsequent OS clip callback is suppressed.
     */
    fun markInternalWrite(
        text: String,
        durationMs: Long = suppressWindowMs,
        nowMs: Long = System.currentTimeMillis(),
    ) = synchronized(lock) {
        if (text.isBlank()) return@synchronized
        val hash = sha256Hex(text)
        lastLocalHash = hash
        putBoundedLocked(suppressedLocalHashes, hash, nowMs + durationMs.coerceAtLeast(500L))
    }

    /**
     * Temporarily mute all local upload captures for [durationMs] (e.g. during accessibility paste+restore).
     */
    fun suppressBriefly(durationMs: Long, nowMs: Long = System.currentTimeMillis()) = synchronized(lock) {
        val until = nowMs + durationMs.coerceAtLeast(100L)
        if (until > globalSuppressUntilMs) {
            globalSuppressUntilMs = until
        }
    }

    /**
     * Seed current clipboard text at startup so pre-existing clipboard content isn't unexpectedly pushed.
     */
    fun seedInitialLocal(text: String) = synchronized(lock) {
        if (text.isNotBlank()) {
            lastLocalHash = sha256Hex(text)
        }
    }

    fun reset() = synchronized(lock) {
        suppressedLocalHashes.clear()
        recentLocalUploadHashes.clear()
        lastLocalHash = ""
        lastRemoteHash = ""
        globalSuppressUntilMs = 0L
    }

    private fun pruneExpiredLocked(map: LinkedHashMap<String, Long>, nowMs: Long) {
        val it = map.entries.iterator()
        while (it.hasNext()) {
            if (it.next().value <= nowMs) {
                it.remove()
            }
        }
    }

    private fun putBoundedLocked(map: LinkedHashMap<String, Long>, key: String, expireAtMs: Long) {
        map.remove(key)
        map[key] = expireAtMs
        while (map.size > MAX_TRACKED_HASHES) {
            val firstKey = map.entries.firstOrNull()?.key ?: break
            map.remove(firstKey)
        }
    }

    companion object {
        const val MAX_TEXT_BYTES = 256 * 1024
        const val DEFAULT_SUPPRESS_WINDOW_MS = 5_000L
        const val DEFAULT_DEBOUNCE_MS = 250L
        private const val MAX_TRACKED_HASHES = 64

        fun sha256Hex(text: String): String {
            val digest = MessageDigest.getInstance("SHA-256")
                .digest(text.toByteArray(StandardCharsets.UTF_8))
            val sb = StringBuilder(digest.size * 2)
            for (b in digest) {
                val v = b.toInt() and 0xFF
                sb.append(HEX_CHARS[v ushr 4])
                sb.append(HEX_CHARS[v and 0x0F])
            }
            return sb.toString()
        }

        private val HEX_CHARS = "0123456789abcdef".toCharArray()
    }
}
