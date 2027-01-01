package com.plinthlab.ferry.clipboard

import android.annotation.SuppressLint
import android.content.ClipData
import android.content.ClipDescription
import android.content.Context
import android.os.Binder
import android.os.Build
import android.os.IBinder
import android.os.Parcel
import android.os.Process
import rikka.shizuku.ShizukuBinderWrapper
import java.lang.reflect.Method

data class ClipSnapshot(
    val text: String,
    val isSensitive: Boolean,
    val label: String = "",
)

/**
 * Low-level reflection + ShizukuBinderWrapper bridge to Android's system IClipboard service.
 *
 * Uses `com.android.shell` calling identity through Shizuku (ADB UID 2000) to bypass Android 10+
 * background clipboard read restrictions without Root. Handles API 29-35 parameter signature
 * variations dynamically via reflective overload matching.
 */
object ShizukuClipboardBridge {
    private const val SHELL_PACKAGE = "com.android.shell"
    private const val EXTRA_IS_SENSITIVE_KEY = "android.content.extra.IS_SENSITIVE"
    private const val ICLIPBOARD_STUB = "android.content.IClipboard\$Stub"
    private const val LISTENER_STUB = "android.content.IOnPrimaryClipChangedListener\$Stub"
    private const val LISTENER_DESCRIPTOR = "android.content.IOnPrimaryClipChangedListener"

    interface ListenerHandle {
        fun unregister()
    }

    @SuppressLint("PrivateApi")
    private fun getWrappedClipboardService(): Any? {
        return runCatching {
            val smClass = Class.forName("android.os.ServiceManager")
            val getService = smClass.getDeclaredMethod("getService", String::class.java)
            val rawBinder = getService.invoke(null, Context.CLIPBOARD_SERVICE) as? IBinder ?: return null
            val wrapped = ShizukuBinderWrapper(rawBinder)
            val stubClass = Class.forName(ICLIPBOARD_STUB)
            val asInterface = stubClass.getDeclaredMethod("asInterface", IBinder::class.java)
            asInterface.invoke(null, wrapped)
        }.getOrNull()
    }

    @SuppressLint("DiscouragedPrivateApi")
    private fun currentUserId(): Int {
        return runCatching {
            val uh = Process.myUserHandle()
            val getIdentifier = uh.javaClass.getDeclaredMethod("getIdentifier")
            (getIdentifier.invoke(uh) as? Int) ?: 0
        }.getOrDefault(0)
    }

    /**
     * Read current primary clipboard text via Shizuku privileged IClipboard service.
     */
    fun readPrimaryClip(context: Context): ClipSnapshot? {
        val svc = getWrappedClipboardService() ?: return null
        val userId = currentUserId()
        val methods = svc.javaClass.methods
            .filter { it.name == "getPrimaryClip" }
            .sortedBy { it.parameterTypes.size }

        for (m in methods) {
            val args = buildCallerArgs(m.parameterTypes, leadingArgs = emptyArray(), userId = userId) ?: continue
            val clip = runCatching { m.invoke(svc, *args) as? ClipData }.getOrNull() ?: continue
            return extractSnapshot(context, clip)
        }
        return null
    }

    /**
     * Write plain text to system clipboard via Shizuku IClipboard service.
     * Returns true on success.
     */
    fun writePrimaryClip(text: String, label: String = "Ferry"): Boolean {
        val svc = getWrappedClipboardService() ?: return false
        val userId = currentUserId()
        val clip = ClipData.newPlainText(label, text)
        val methods = svc.javaClass.methods
            .filter { it.name == "setPrimaryClip" }
            .sortedBy { it.parameterTypes.size }

        for (m in methods) {
            val pts = m.parameterTypes
            if (pts.isEmpty() || !ClipData::class.java.isAssignableFrom(pts[0])) continue
            val rest = pts.copyOfRange(1, pts.size)
            val tailArgs = buildCallerArgs(rest, leadingArgs = emptyArray(), userId = userId) ?: continue
            val allArgs = arrayOfNulls<Any?>(1 + tailArgs.size)
            allArgs[0] = clip
            System.arraycopy(tailArgs, 0, allArgs, 1, tailArgs.size)
            val ok = runCatching {
                m.invoke(svc, *allArgs)
                true
            }.getOrDefault(false)
            if (ok) return true
        }
        return false
    }

    /**
     * Register a zero-polling Binder listener on system IClipboard via Shizuku.
     * Returns a [ListenerHandle] if supported by the current ROM, or null to trigger poll fallback.
     */
    @SuppressLint("PrivateApi")
    fun registerPrimaryClipListener(onChanged: () -> Unit): ListenerHandle? {
        val svc = getWrappedClipboardService() ?: return null
        val userId = currentUserId()
        val listenerProxy = runCatching {
            val binder = ClipChangedBinder(onChanged)
            val stubClass = Class.forName(LISTENER_STUB)
            val asInterface = stubClass.getDeclaredMethod("asInterface", IBinder::class.java)
            asInterface.invoke(null, binder)
        }.getOrNull() ?: return null

        val addMethods = svc.javaClass.methods
            .filter { it.name == "addPrimaryClipChangedListener" }
            .sortedBy { it.parameterTypes.size }

        for (m in addMethods) {
            val pts = m.parameterTypes
            if (pts.isEmpty() || !pts[0].isInstance(listenerProxy)) continue
            val rest = pts.copyOfRange(1, pts.size)
            val tailArgs = buildCallerArgs(rest, leadingArgs = emptyArray(), userId = userId) ?: continue
            val allArgs = arrayOfNulls<Any?>(1 + tailArgs.size)
            allArgs[0] = listenerProxy
            System.arraycopy(tailArgs, 0, allArgs, 1, tailArgs.size)
            val registered = runCatching {
                m.invoke(svc, *allArgs)
                true
            }.getOrDefault(false)
            if (registered) {
                return object : ListenerHandle {
                    override fun unregister() {
                        unregisterPrimaryClipListener(svc, listenerProxy, userId)
                    }
                }
            }
        }
        return null
    }

    private fun unregisterPrimaryClipListener(svc: Any, listenerProxy: Any, userId: Int) {
        val removeMethods = svc.javaClass.methods
            .filter { it.name == "removePrimaryClipChangedListener" }
            .sortedBy { it.parameterTypes.size }
        for (m in removeMethods) {
            val pts = m.parameterTypes
            if (pts.isEmpty() || !pts[0].isInstance(listenerProxy)) continue
            val rest = pts.copyOfRange(1, pts.size)
            val tailArgs = buildCallerArgs(rest, leadingArgs = emptyArray(), userId = userId) ?: continue
            val allArgs = arrayOfNulls<Any?>(1 + tailArgs.size)
            allArgs[0] = listenerProxy
            System.arraycopy(tailArgs, 0, allArgs, 1, tailArgs.size)
            val ok = runCatching {
                m.invoke(svc, *allArgs)
                true
            }.getOrDefault(false)
            if (ok) return
        }
    }

    /**
     * Maps Android 10-15 IClipboard caller-identity parameter tuples:
     * - API 29-30: (String pkg, int userId)
     * - API 31-33: (String pkg, String attributionTag, int userId)
     * - API 34:    (String pkg, String attributionTag, int userId, int deviceId)
     * - API 35:    (String pkg, String attributionTag, int userId, int deviceId, ...)
     */
    private fun buildCallerArgs(
        paramTypes: Array<Class<*>>,
        leadingArgs: Array<Any?>,
        userId: Int,
    ): Array<Any?>? {
        val out = arrayOfNulls<Any?>(leadingArgs.size + paramTypes.size)
        System.arraycopy(leadingArgs, 0, out, 0, leadingArgs.size)
        var stringIdx = 0
        var intIdx = 0
        for (i in paramTypes.indices) {
            val pt = paramTypes[i]
            val targetIdx = leadingArgs.size + i
            when {
                pt == String::class.java -> {
                    out[targetIdx] = if (stringIdx == 0) SHELL_PACKAGE else null
                    stringIdx++
                }
                pt == Int::class.javaPrimitiveType || pt == Integer::class.java -> {
                    out[targetIdx] = if (intIdx == 0) userId else 0
                    intIdx++
                }
                pt == Boolean::class.javaPrimitiveType || pt == java.lang.Boolean::class.java -> {
                    out[targetIdx] = false
                }
                else -> return null
            }
        }
        return out
    }

    fun extractSnapshot(context: Context, clip: ClipData): ClipSnapshot {
        val desc = clip.description
        val sensitive = isClipSensitive(desc)
        val label = desc?.label?.toString().orEmpty()
        if (sensitive || clip.itemCount <= 0) {
            return ClipSnapshot(text = "", isSensitive = sensitive, label = label)
        }
        val text = runCatching {
            clip.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()
        }.getOrDefault("")
        return ClipSnapshot(text = text, isSensitive = false, label = label)
    }

    private fun isClipSensitive(desc: ClipDescription?): Boolean {
        val extras = desc?.extras ?: return false
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (extras.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE, false)) return true
        }
        return extras.getBoolean(EXTRA_IS_SENSITIVE_KEY, false) ||
            extras.getBoolean("android.content.extra.IS_REMOTE_DEVICE", false)
    }

    private class ClipChangedBinder(private val onChanged: () -> Unit) : Binder() {
        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean {
            if (code == FIRST_CALL_TRANSACTION) {
                runCatching { data.enforceInterface(LISTENER_DESCRIPTOR) }
                runCatching { onChanged() }
                return true
            }
            return super.onTransact(code, data, reply, flags)
        }
    }
}
