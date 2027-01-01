package com.plinthlab.ferry.expand

import android.accessibilityservice.AccessibilityService
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.text.InputType
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import com.plinthlab.ferry.core.FerryRepository
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * Lightweight, privacy-first text expansion AccessibilityService (Texpand-style).
 * - Never touches password fields.
 * - Ignores Ferry's own package so editing trigger keywords never self-triggers.
 * - Prefers zero-clipboard ACTION_SET_TEXT; falls back cleanly to select+paste+restore for WebViews.
 */
class FerryTextExpandService : AccessibilityService() {
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val mainHandler = Handler(Looper.getMainLooper())
    @Volatile
    private var lastExpandElapsedMs: Long = 0L

    override fun onServiceConnected() {
        super.onServiceConnected()
        serviceScope.launch {
            runCatching {
                FerryRepository.ensureQuickPanelLoadedForExpand()
            }
        }
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {
        if (event == null || event.eventType != AccessibilityEvent.TYPE_VIEW_TEXT_CHANGED) return

        // Skip Ferry's own UI so editing keywords or searching Pinboards never self-expands
        val pkg = event.packageName?.toString().orEmpty()
        if (pkg == packageName) return

        val now = SystemClock.elapsedRealtime()
        if (now - lastExpandElapsedMs < 420L) return

        if (TextExpandEngine.ruleCount() == 0) return

        val source = event.source ?: return
        try {
            if (!source.isEditable || isPasswordNode(source)) return

            val currentText = source.text?.toString()
                ?: event.text.joinToString("")
            if (currentText.length < 2) return

            val match = TextExpandEngine.matchSuffix(currentText) ?: return

            val expanded = TextExpandEngine.expandVariables(match.rule.template) {
                TextExpandEngine.readClipboardSafely(this)
            }

            val prefix = currentText.substring(0, match.startIndex)
            val newText = prefix + expanded
            lastExpandElapsedMs = SystemClock.elapsedRealtime()

            // Primary path: direct ACTION_SET_TEXT (zero clipboard pollution)
            val setArgs = Bundle().apply {
                putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, newText)
            }
            val replaced = source.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, setArgs)
            if (replaced) {
                val selArgs = Bundle().apply {
                    putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, newText.length)
                    putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, newText.length)
                }
                source.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, selArgs)
                return
            }

            // Fallback path for WebViews / custom editors: select keyword -> paste -> restore clipboard
            val selKwArgs = Bundle().apply {
                putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, match.startIndex)
                putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, match.endIndex)
            }
            if (source.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, selKwArgs)) {
                pasteWithClipboardRestore(source, expanded)
            }
        } finally {
            @Suppress("DEPRECATION")
            runCatching { source.recycle() }
        }
    }

    override fun onInterrupt() {
        // No persistent speech or overlays to interrupt
    }

    override fun onDestroy() {
        super.onDestroy()
        serviceScope.cancel()
    }

    private fun isPasswordNode(node: AccessibilityNodeInfo): Boolean {
        if (node.isPassword) return true
        val inputType = node.inputType
        val cls = inputType and InputType.TYPE_MASK_CLASS
        val variation = inputType and InputType.TYPE_MASK_VARIATION
        if (cls == InputType.TYPE_CLASS_TEXT) {
            if (variation == InputType.TYPE_TEXT_VARIATION_PASSWORD ||
                variation == InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD ||
                variation == InputType.TYPE_TEXT_VARIATION_WEB_PASSWORD
            ) {
                return true
            }
        }
        if (cls == InputType.TYPE_CLASS_NUMBER && variation == InputType.TYPE_NUMBER_VARIATION_PASSWORD) {
            return true
        }
        return false
    }

    private fun pasteWithClipboardRestore(node: AccessibilityNodeInfo, expanded: String) {
        val cm = getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return
        val prevClip = runCatching { cm.primaryClip }.getOrNull()
        val prevText = runCatching {
            prevClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this)?.toString().orEmpty()
        }.getOrDefault("")
        runCatching {
            FerryRepository.suppressClipboardForInternalWrite(expanded, 2_000L)
            if (prevText.isNotBlank()) {
                FerryRepository.suppressClipboardForInternalWrite(prevText, 2_500L)
            }
            cm.setPrimaryClip(ClipData.newPlainText("Ferry Expand", expanded))
            node.performAction(AccessibilityNodeInfo.ACTION_PASTE)
        }
        if (prevClip != null) {
            mainHandler.postDelayed({
                runCatching { cm.setPrimaryClip(prevClip) }
            }, 220L)
        }
    }
}
