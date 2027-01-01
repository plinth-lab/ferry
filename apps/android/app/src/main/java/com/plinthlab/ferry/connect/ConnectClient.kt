package com.plinthlab.ferry.connect

import android.content.ContentResolver
import android.net.Uri
import android.os.Build
import android.provider.OpenableColumns
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okio.BufferedSink
import okio.source
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.util.concurrent.TimeUnit

data class DesktopInfo(
    val hostId: String = "",
    val hostName: String,
    val hostIp: String,
    val proxyPort: Int,
    val proxyAllowLan: Boolean,
    val mitmPort: Int,
    val mitmRunning: Boolean,
    val mitmAllowLan: Boolean,
    val autoClipboard: Boolean,
    val deviceId: String = "",
    val deviceName: String,
    val groupId: String = "personal",
    val groupName: String = "我的设备",
    val isPersonal: Boolean = true,
    val clipboardEnabled: Boolean = false,
    val allowConfigSync: Boolean = true,
    val groupIds: List<String> = emptyList(),
    val groupNames: List<String> = emptyList(),
)

data class ChatMessageFileRef(
    val fileId: String = "",
    val name: String,
    val size: Long,
    val mimeType: String = "",
    val localPath: String = "",
    val existsOnDisk: Boolean = false,
)

data class ChatMessageFileBatch(
    val offerId: String = "",
    val encrypted: Boolean = false,
    val status: String = "downloaded",
    val direction: String = "",
    val files: List<ChatMessageFileRef> = emptyList(),
)

data class ChatMessageEntry(
    val id: String,
    val groupId: String,
    val kind: String, // "clipboard" | "text" | "file"
    val senderId: String,
    val senderName: String,
    val createdAt: Long,
    val text: String = "",
    val fileBatch: ChatMessageFileBatch? = null,
    val fromRemoteHost: Boolean = false,
)

data class ClipboardEntry(
    val id: String,
    val content: String,
    val fromDeviceId: String,
    val fromDeviceName: String,
    val createdAt: Long,
)

data class SharedFileEntry(
    val id: String,
    val name: String,
    val size: Long,
    val mimeType: String,
    val fromDeviceName: String,
    val direction: String,
    val createdAt: Long,
)

data class PairResult(
    val hostId: String,
    val hostName: String,
    val hostIp: String,
    val hostPort: Int,
    val deviceToken: String,
    val deviceName: String,
    val groupId: String = "personal",
    val groupName: String = "我的设备",
    val clipboardEnabled: Boolean = false,
)

data class OfferLocalItem(
    val name: String,
    val size: Long,
    val mimeType: String,
    val openStream: () -> java.io.InputStream,
)

class ConnectClient {
    private val http = OkHttpClient.Builder()
        .connectTimeout(6, TimeUnit.SECONDS)
        .readTimeout(25, TimeUnit.SECONDS)
        .writeTimeout(60, TimeUnit.SECONDS)
        .build()

    private val sseHttp = OkHttpClient.Builder()
        .connectTimeout(6, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build()

    private val jsonType = "application/json; charset=utf-8".toMediaType()

    private fun baseUrl(ip: String, port: Int): String = "http://$ip:$port"

    private fun deviceModelName(): String {
        val m = Build.MODEL?.trim().orEmpty()
        val brand = Build.BRAND?.trim().orEmpty()
        return when {
            m.isBlank() -> "Android 手机"
            brand.isNotBlank() && !m.startsWith(brand, ignoreCase = true) -> "$brand $m"
            else -> m
        }
    }

    suspend fun pair(
        ip: String,
        port: Int,
        pin: String = "",
        token: String = "",
        customName: String = deviceModelName(),
        fingerprint: String = "",
    ): PairResult = withContext(Dispatchers.IO) {
        val body = JSONObject().apply {
            if (pin.isNotBlank()) put("pin", pin.trim())
            if (token.isNotBlank()) put("token", token.trim())
            if (customName.isNotBlank()) put("name", customName.trim())
            if (fingerprint.isNotBlank()) put("fingerprint", fingerprint.trim())
        }.toString().toRequestBody(jsonType)

        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/pair")
            .header("User-Agent", "FerryAndroid/0.2.0 (Android ${Build.VERSION.RELEASE}; ${Build.MODEL})")
            .post(body)
            .build()

        http.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            val obj = runCatching { JSONObject(raw) }.getOrNull()
            if (!resp.isSuccessful) {
                throw IOException(obj?.optString("error")?.ifBlank { "HTTP ${resp.code}" } ?: "配对失败 (HTTP ${resp.code})")
            }
            val dt = obj?.optString("device_token").orEmpty()
            if (dt.isBlank()) throw IOException("服务端未返回设备令牌")
            val devName = obj?.optJSONObject("device")?.optString("name").orEmpty().ifBlank { customName }
            val hId = obj?.optString("host_id").orEmpty().ifBlank { "${ip.trim()}:$port" }
            val hName = obj?.optString("host_name").orEmpty().ifBlank { ip.trim() }
            val gId = obj?.optString("group_id").orEmpty().ifBlank { "personal" }
            val gName = obj?.optString("group_name").orEmpty().ifBlank { "我的设备" }
            val clipOn = obj?.optBoolean("clipboard_enabled", false) ?: false
            PairResult(hId, hName, ip.trim(), port, dt, devName, gId, gName, clipOn)
        }
    }

    suspend fun fetchInfo(ip: String, port: Int, token: String): DesktopInfo = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/info")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (resp.code == 401) throw IOException("配对已失效，请重新扫码")
            if (!resp.isSuccessful) throw IOException("连接电脑失败 (HTTP ${resp.code})")
            val o = JSONObject(raw)
            DesktopInfo(
                hostId = o.optString("host_id", ""),
                hostName = o.optString("host_name", "Ferry 电脑端"),
                hostIp = o.optString("host_ip", ip).ifBlank { ip },
                proxyPort = o.optInt("proxy_port", 54121),
                proxyAllowLan = o.optBoolean("proxy_allow_lan", false),
                mitmPort = o.optInt("mitm_port", 18888),
                mitmRunning = o.optBoolean("mitm_running", false),
                mitmAllowLan = o.optBoolean("mitm_allow_lan", false),
                autoClipboard = o.optBoolean("auto_clipboard", false),
                deviceId = o.optJSONObject("device")?.optString("id").orEmpty(),
                deviceName = o.optJSONObject("device")?.optString("name").orEmpty(),
                groupId = o.optString("group_id", "personal"),
                groupName = o.optString("group_name", "我的设备"),
                isPersonal = o.optBoolean("is_personal", true),
                clipboardEnabled = o.optBoolean("clipboard_enabled", false),
                allowConfigSync = o.optBoolean("allow_config_sync", o.optBoolean("is_personal", true)),
                groupIds = buildList {
                    val arr = o.optJSONArray("group_ids")
                    if (arr != null) for (i in 0 until arr.length()) arr.optString(i).takeIf { it.isNotBlank() }?.let(::add)
                    if (isEmpty()) add(o.optString("group_id", "personal"))
                },
                groupNames = buildList {
                    val arr = o.optJSONArray("group_names")
                    if (arr != null) for (i in 0 until arr.length()) arr.optString(i).takeIf { it.isNotBlank() }?.let(::add)
                    if (isEmpty()) add(o.optString("group_name", "我的设备"))
                },
            )
        }
    }

    suspend fun fetchSyncBundle(ip: String, port: Int, token: String): String = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/sync-bundle")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) {
                val err = runCatching { JSONObject(raw).optString("error") }.getOrNull()
                throw IOException(err?.ifBlank { null } ?: "拉取电脑配置失败 (HTTP ${resp.code})")
            }
            raw
        }
    }

    suspend fun fetchClipboard(ip: String, port: Int, token: String): List<ClipboardEntry> = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/clipboard")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IOException("获取剪切板失败 (HTTP ${resp.code})")
            val arr = JSONObject(resp.body?.string().orEmpty()).optJSONArray("items") ?: JSONArray()
            buildList {
                for (i in 0 until arr.length()) {
                    val o = arr.getJSONObject(i)
                    add(
                        ClipboardEntry(
                            id = o.optString("id"),
                            content = o.optString("content"),
                            fromDeviceId = o.optString("from_device_id"),
                            fromDeviceName = o.optString("from_device_name", "设备"),
                            createdAt = o.optLong("created_at"),
                        )
                    )
                }
            }
        }
    }

    suspend fun pushClipboard(ip: String, port: Int, token: String, content: String) = withContext(Dispatchers.IO) {
        val body = JSONObject().put("content", content).toString().toRequestBody(jsonType)
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/clipboard")
            .header("X-Ferry-Device-Token", token)
            .post(body)
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val err = runCatching { JSONObject(resp.body?.string().orEmpty()).optString("error") }.getOrNull()
                throw IOException(err?.ifBlank { null } ?: "发送剪切板失败 (HTTP ${resp.code})")
            }
        }
    }

    suspend fun fetchMessages(ip: String, port: Int, token: String, groupId: String = ""): List<ChatMessageEntry> = withContext(Dispatchers.IO) {
        val qs = if (groupId.isNotBlank()) "?group_id=${java.net.URLEncoder.encode(groupId, "UTF-8")}" else ""
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/messages$qs")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) return@withContext emptyList()
            val arr = JSONObject(resp.body?.string().orEmpty()).optJSONArray("messages") ?: JSONArray()
            parseChatMessagesArray(arr, fromRemote = true)
        }
    }

    suspend fun sendChatMessage(
        ip: String,
        port: Int,
        token: String,
        groupId: String,
        text: String,
        syncClipboard: Boolean,
    ) = withContext(Dispatchers.IO) {
        val body = JSONObject().apply {
            put("group_id", groupId)
            put("text", text)
            put("sync_clipboard", syncClipboard)
        }.toString().toRequestBody(jsonType)
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/messages")
            .header("X-Ferry-Device-Token", token)
            .post(body)
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val err = runCatching { JSONObject(resp.body?.string().orEmpty()).optString("error") }.getOrNull()
                throw IOException(err?.ifBlank { null } ?: "发送消息失败 (HTTP ${resp.code})")
            }
        }
    }

    suspend fun fetchFiles(ip: String, port: Int, token: String): List<SharedFileEntry> = withContext(Dispatchers.IO) {
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/files")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IOException("获取文件列表失败 (HTTP ${resp.code})")
            val arr = JSONObject(resp.body?.string().orEmpty()).optJSONArray("files") ?: JSONArray()
            buildList {
                for (i in 0 until arr.length()) {
                    val o = arr.getJSONObject(i)
                    add(
                        SharedFileEntry(
                            id = o.optString("id"),
                            name = o.optString("name"),
                            size = o.optLong("size"),
                            mimeType = o.optString("mime_type"),
                            fromDeviceName = o.optString("from_device_name", "设备"),
                            direction = o.optString("direction"),
                            createdAt = o.optLong("created_at"),
                        )
                    )
                }
            }
        }
    }

    suspend fun uploadUri(
        ip: String,
        port: Int,
        token: String,
        resolver: ContentResolver,
        uri: Uri,
        onProgress: (Float) -> Unit = {},
    ) = withContext(Dispatchers.IO) {
        var displayName = "ferry-upload-${System.currentTimeMillis()}"
        var totalSize = -1L
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                val nIdx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                if (nIdx >= 0) c.getString(nIdx)?.takeIf { it.isNotBlank() }?.let { displayName = it }
                val sIdx = c.getColumnIndex(OpenableColumns.SIZE)
                if (sIdx >= 0) totalSize = c.getLong(sIdx)
            }
        }
        val mimeStr = resolver.getType(uri) ?: "application/octet-stream"
        val fileBody = object : RequestBody() {
            override fun contentType() = mimeStr.toMediaType()
            override fun contentLength() = totalSize
            override fun writeTo(sink: BufferedSink) {
                val stream = resolver.openInputStream(uri) ?: throw IOException("无法读取所选文件")
                stream.use { ins ->
                    val src = ins.source()
                    var written = 0L
                    val buf = okio.Buffer()
                    while (true) {
                        val read = src.read(buf, 64 * 1024L)
                        if (read == -1L) break
                        sink.write(buf, read)
                        written += read
                        if (totalSize > 0) onProgress((written.toFloat() / totalSize).coerceIn(0f, 1f))
                    }
                }
            }
        }
        val multipart = MultipartBody.Builder()
            .setType(MultipartBody.FORM)
            .addFormDataPart("file", displayName, fileBody)
            .build()
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/files")
            .header("X-Ferry-Device-Token", token)
            .post(multipart)
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val err = runCatching { JSONObject(resp.body?.string().orEmpty()).optString("error") }.getOrNull()
                throw IOException(err?.ifBlank { null } ?: "上传失败 (HTTP ${resp.code})")
            }
            onProgress(1f)
        }
    }

    suspend fun uploadLocalFile(
        ip: String,
        port: Int,
        token: String,
        file: File,
        displayName: String = file.name,
        mimeType: String = "application/octet-stream",
        onProgress: (Float) -> Unit = {},
    ) = withContext(Dispatchers.IO) {
        if (!file.exists() || !file.canRead()) throw IOException("无法读取文件: ${file.name}")
        val totalSize = file.length()
        val fileBody = object : RequestBody() {
            override fun contentType() = mimeType.toMediaType()
            override fun contentLength() = totalSize
            override fun writeTo(sink: BufferedSink) {
                file.inputStream().use { ins ->
                    val src = ins.source()
                    var written = 0L
                    val buf = okio.Buffer()
                    while (true) {
                        val read = src.read(buf, 64 * 1024L)
                        if (read == -1L) break
                        sink.write(buf, read)
                        written += read
                        if (totalSize > 0) onProgress((written.toFloat() / totalSize).coerceIn(0f, 1f))
                    }
                }
            }
        }
        val multipart = MultipartBody.Builder()
            .setType(MultipartBody.FORM)
            .addFormDataPart("file", displayName, fileBody)
            .build()
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/files")
            .header("X-Ferry-Device-Token", token)
            .post(multipart)
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) {
                val err = runCatching { JSONObject(resp.body?.string().orEmpty()).optString("error") }.getOrNull()
                throw IOException(err?.ifBlank { null } ?: "上传失败 (HTTP ${resp.code})")
            }
            onProgress(1f)
        }
    }

    suspend fun downloadFileTo(
        ip: String,
        port: Int,
        token: String,
        fileId: String,
        destFile: File,
        onProgress: (Float) -> Unit = {},
    ): File = withContext(Dispatchers.IO) {
        destFile.parentFile?.mkdirs()
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/files/$fileId/download")
            .header("X-Ferry-Device-Token", token)
            .get()
            .build()
        http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IOException("下载失败 (HTTP ${resp.code})")
            val body = resp.body ?: throw IOException("空响应体")
            val total = body.contentLength()
            body.byteStream().use { input ->
                FileOutputStream(destFile).use { out ->
                    val buf = ByteArray(64 * 1024)
                    var got = 0L
                    while (true) {
                        val n = input.read(buf)
                        if (n <= 0) break
                        out.write(buf, 0, n)
                        got += n
                        if (total > 0) onProgress((got.toFloat() / total).coerceIn(0f, 1f))
                    }
                }
            }
        }
        onProgress(1f)
        destFile
    }

    fun openEventStream(
        ip: String,
        port: Int,
        token: String,
        onEvent: (type: String, payload: JSONObject?) -> Unit,
        onClosed: () -> Unit,
    ): okhttp3.Call {
        val req = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/events")
            .header("X-Ferry-Device-Token", token)
            .header("Accept", "text/event-stream")
            .get()
            .build()
        val call = sseHttp.newCall(req)
        Thread {
            try {
                call.execute().use { resp ->
                    if (!resp.isSuccessful) return@use
                    val source = resp.body?.source() ?: return@use
                    while (!source.exhausted()) {
                        val line = source.readUtf8Line() ?: break
                        if (line.startsWith("data:")) {
                            val payload = line.removePrefix("data:").trim()
                            runCatching {
                                val obj = JSONObject(payload)
                                val type = obj.optString("type")
                                if (type.isNotBlank()) onEvent(type, obj.optJSONObject("payload"))
                            }
                        }
                    }
                }
            } catch (_: Exception) {
            } finally {
                onClosed()
            }
        }.apply { isDaemon = true }.start()
        return call
    }

    /**
     * Two-phase Batch Offer -> Long-poll Approval -> (Optional FRY1 AES-256-GCM) Stream Upload.
     * Works for both paired hosts (with deviceToken) and nearby LAN peers (without token).
     */
    suspend fun sendBatchOffer(
        ip: String,
        port: Int,
        deviceToken: String?,
        senderId: String,
        senderName: String,
        items: List<OfferLocalItem>,
        encrypted: Boolean = false,
        passcode: String = "",
        onStatus: (String) -> Unit = {},
        onProgress: (Float) -> Unit = {},
    ): Unit = withContext(Dispatchers.IO) {
        if (items.isEmpty()) throw IOException("未选择文件")
        if (encrypted && passcode.isBlank()) throw IOException("加密传输需设置提取码")

        // Phase 1: Create Batch Offer (0 file bytes sent yet)
        onStatus("正在请求对方确认...")
        val filesArr = JSONArray()
        items.forEachIndexed { idx, it ->
            filesArr.put(
                JSONObject().apply {
                    put("id", "f${idx + 1}")
                    put("name", it.name)
                    put("size", it.size)
                    put("mime_type", it.mimeType)
                }
            )
        }
        val offerPayload = JSONObject().apply {
            put("files", filesArr)
            put("sender_id", senderId)
            put("sender_name", senderName)
            put("platform", "Android")
            put("encrypted", encrypted)
        }.toString().toRequestBody(jsonType)

        val createReq = Request.Builder()
            .url("${baseUrl(ip, port)}/m/api/offers")
            .apply { if (!deviceToken.isNullOrBlank()) header("X-Ferry-Device-Token", deviceToken) }
            .post(offerPayload)
            .build()

        var offerId: String
        var status: String
        var uploadToken: String
        http.newCall(createReq).execute().use { resp ->
            val raw = resp.body?.string().orEmpty()
            val obj = runCatching { JSONObject(raw) }.getOrNull()
            if (!resp.isSuccessful) {
                throw IOException(obj?.optString("error")?.ifBlank { null } ?: "请求被拒绝 (HTTP ${resp.code})")
            }
            offerId = obj?.optString("offer_id").orEmpty()
            status = obj?.optString("status").orEmpty()
            uploadToken = obj?.optString("upload_token").orEmpty()
        }
        if (offerId.isBlank()) throw IOException("对方未返回传输会话 ID")

        // Long-poll approval up to 90s when pending
        val pollHttp = http.newBuilder().readTimeout(35, TimeUnit.SECONDS).build()
        val deadline = System.currentTimeMillis() + 92_000L
        while (status == "pending") {
            if (System.currentTimeMillis() > deadline) throw IOException("等待对方确认超时")
            onStatus(if (encrypted) "等待对方输入提取码 ($passcode)..." else "等待对方确认接收...")
            val pollReq = Request.Builder()
                .url("${baseUrl(ip, port)}/m/api/offers/$offerId/status?wait=25")
                .apply { if (!deviceToken.isNullOrBlank()) header("X-Ferry-Device-Token", deviceToken) }
                .get()
                .build()
            pollHttp.newCall(pollReq).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                val obj = runCatching { JSONObject(raw) }.getOrNull()
                if (!resp.isSuccessful) {
                    throw IOException(obj?.optString("error")?.ifBlank { null } ?: "查询确认状态失败")
                }
                status = obj?.optString("status").orEmpty()
                uploadToken = obj?.optString("upload_token").orEmpty()
            }
        }
        when (status) {
            "rejected" -> throw IOException("对方拒绝接收")
            "expired" -> throw IOException("对方超时未确认")
            "accepted" -> if (uploadToken.isBlank()) throw IOException("未获得上传授权令牌")
            else -> throw IOException("传输状态异常: $status")
        }

        // Phase 2: Stream each file with optional FRY1 AES-256-GCM encryption
        val uploadHttp = http.newBuilder().writeTimeout(5, TimeUnit.MINUTES).readTimeout(2, TimeUnit.MINUTES).build()
        items.forEachIndexed { idx, item ->
            onStatus(if (encrypted) "加密发送 (${idx + 1}/${items.size}) ${item.name}" else "发送 (${idx + 1}/${items.size}) ${item.name}")
            val body = object : RequestBody() {
                override fun contentType() = (if (encrypted) "application/octet-stream" else item.mimeType).toMediaType()
                override fun contentLength(): Long = if (!encrypted && item.size > 0) item.size else -1L
                override fun writeTo(sink: BufferedSink) {
                    item.openStream().use { ins ->
                        if (encrypted) {
                            FerryCrypto.encryptStream(ins, sink.outputStream(), passcode) { readPlain ->
                                if (item.size > 0) {
                                    onProgress(((idx + (readPlain.toFloat() / item.size.toFloat()).coerceIn(0f, 1f)) / items.size))
                                }
                            }
                        } else {
                            val buf = ByteArray(64 * 1024)
                            var sent = 0L
                            while (true) {
                                val n = ins.read(buf)
                                if (n <= 0) break
                                sink.write(buf, 0, n)
                                sent += n
                                if (item.size > 0) {
                                    onProgress(((idx + (sent.toFloat() / item.size.toFloat()).coerceIn(0f, 1f)) / items.size))
                                }
                            }
                        }
                    }
                }
            }
            val mp = MultipartBody.Builder()
                .setType(MultipartBody.FORM)
                .addFormDataPart("file", item.name, body)
                .build()
            val upReq = Request.Builder()
                .url("${baseUrl(ip, port)}/m/api/offers/$offerId/upload")
                .header("X-Ferry-Upload-Token", uploadToken)
                .post(mp)
                .build()
            uploadHttp.newCall(upReq).execute().use { resp ->
                val raw = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    val err = runCatching { JSONObject(raw).optString("error") }.getOrNull()
                    throw IOException(err?.ifBlank { null } ?: "上传 ${item.name} 失败 (HTTP ${resp.code})")
                }
            }
            onProgress((idx + 1f) / items.size)
        }
    }

}


fun parseChatMessagesArray(arr: JSONArray, fromRemote: Boolean = false): List<ChatMessageEntry> = buildList {
    for (i in 0 until arr.length()) {
        val o = arr.optJSONObject(i) ?: continue
        val fbObj = o.optJSONObject("file_batch")
        val fb = fbObj?.let { b ->
            val fArr = b.optJSONArray("files") ?: JSONArray()
            val refs = buildList {
                for (j in 0 until fArr.length()) {
                    val f = fArr.optJSONObject(j) ?: continue
                    add(
                        ChatMessageFileRef(
                            fileId = f.optString("file_id"),
                            name = f.optString("name"),
                            size = f.optLong("size"),
                            mimeType = f.optString("mime_type"),
                            localPath = f.optString("local_path"),
                            existsOnDisk = f.optBoolean("exists_on_disk", false),
                        )
                    )
                }
            }
            ChatMessageFileBatch(
                offerId = b.optString("offer_id"),
                encrypted = b.optBoolean("encrypted", false),
                status = b.optString("status", "downloaded"),
                direction = b.optString("direction"),
                files = refs,
            )
        }
        add(
            ChatMessageEntry(
                id = o.optString("id"),
                groupId = o.optString("group_id", "personal"),
                kind = o.optString("kind", "text"),
                senderId = o.optString("sender_id"),
                senderName = o.optString("sender_name", "设备"),
                createdAt = o.optLong("created_at"),
                text = o.optString("text"),
                fileBatch = fb,
                fromRemoteHost = fromRemote,
            )
        )
    }
}
