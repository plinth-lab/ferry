package com.plinthlab.ferry.expand

import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import com.plinthlab.ferry.core.QuickClipEntry
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.atomic.AtomicReference

data class ExpandRule(
    val id: String,
    val keyword: String,
    val template: String,
    val title: String,
)

data class ExpandMatch(
    val rule: ExpandRule,
    val startIndex: Int,
    val endIndex: Int,
)

/**
 * Lightweight, lock-free text expansion engine shared between Pinboards UI
 * and FerryTextExpandService. Supports longest-suffix matching and 3 practical
 * dynamic variables: {{date}}, {{time}}, {{clipboard}}.
 */
object TextExpandEngine {
    private val rulesRef = AtomicReference<List<ExpandRule>>(emptyList())

    fun updateFromClips(pinned: List<QuickClipEntry>) {
        val dedup = LinkedHashMap<String, ExpandRule>()
        for (item in pinned) {
            val kw = item.keyword.trim()
            if (kw.length < 2) continue
            if (item.text.isBlank()) continue
            if (!dedup.containsKey(kw)) {
                dedup[kw] = ExpandRule(
                    id = item.id,
                    keyword = kw,
                    template = item.text,
                    title = item.title,
                )
            }
        }
        // Sort by keyword length descending so longer specific triggers win first
        val sorted = dedup.values.sortedByDescending { it.keyword.length }
        rulesRef.set(sorted)
    }

    fun ruleCount(): Int = rulesRef.get().size

    fun currentRules(): List<ExpandRule> = rulesRef.get()

    fun matchSuffix(input: String): ExpandMatch? {
        if (input.length < 2) return null
        val rules = rulesRef.get()
        if (rules.isEmpty()) return null
        for (rule in rules) {
            val kw = rule.keyword
            if (input.length >= kw.length && input.endsWith(kw)) {
                val start = input.length - kw.length
                return ExpandMatch(rule = rule, startIndex = start, endIndex = input.length)
            }
        }
        return null
    }

    fun expandVariables(template: String, clipboardProvider: () -> String): String {
        var out = template
        if (out.contains("{{date}}")) {
            val dateStr = SimpleDateFormat("yyyy-MM-dd", Locale.getDefault()).format(Date())
            out = out.replace("{{date}}", dateStr)
        }
        if (out.contains("{{time}}")) {
            val timeStr = SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date())
            out = out.replace("{{time}}", timeStr)
        }
        if (out.contains("{{clipboard}}")) {
            val clip = runCatching { clipboardProvider() }.getOrDefault("")
            out = out.replace("{{clipboard}}", clip)
        }
        return out
    }

    fun readClipboardSafely(context: Context): String {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return ""
        val clip = cm.primaryClip ?: return ""
        if (clip.itemCount <= 0) return ""
        return clip.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
    }

    fun isServiceEnabled(context: Context): Boolean {
        val enabled = Settings.Secure.getString(
            context.contentResolver,
            Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES,
        ) ?: return false
        val expectedFull = ComponentName(context, FerryTextExpandService::class.java).flattenToString()
        val expectedShort = ComponentName(context, FerryTextExpandService::class.java).flattenToShortString()
        return enabled.split(':').any {
            it.equals(expectedFull, ignoreCase = true) || it.equals(expectedShort, ignoreCase = true)
        }
    }

    fun openAccessibilitySettings(context: Context) {
        val intent = Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching { context.startActivity(intent) }
    }

    fun openAppDetailsSettings(context: Context) {
        val intent = Intent(
            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
            Uri.fromParts("package", context.packageName, null),
        ).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching { context.startActivity(intent) }
    }
}
