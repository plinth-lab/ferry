package com.plinthlab.ferry.core

import android.app.ActivityManager
import android.content.ComponentName
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.content.pm.Signature
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.drawable.BitmapDrawable
import android.graphics.drawable.Drawable
import android.util.LruCache
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.StatFs
import android.provider.MediaStore
import android.provider.Settings
import android.view.WindowManager
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.io.ByteArrayInputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.Socket
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.util.Locale
import java.util.concurrent.TimeUnit
import java.util.zip.CRC32
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

data class AppItemSummary(
    val packageName: String,
    val label: String,
    val versionName: String,
    val versionCode: Long,
    val isSystem: Boolean,
    val isSplit: Boolean,
    val splitCount: Int,
    val totalApkSize: Long,
    val firstInstallTime: Long,
    val lastUpdateTime: Long,
    val sourceDir: String,
    val splitSourceDirs: List<String>,
    val targetSdk: Int,
    val minSdk: Int,
    val installerPackage: String,
    val icon: Bitmap?,
)

data class AppPermissionItem(
    val name: String,
    val granted: Boolean,
)

data class AppComponentItem(
    val name: String,
    val shortName: String,
    val exported: Boolean,
)

data class AppFullDetail(
    val summary: AppItemSummary,
    val sha256: String,
    val sha1: String,
    val md5: String,
    val certSubject: String,
    val certIssuer: String,
    val apkMd5: String,
    val apkSha256: String,
    val dataDir: String,
    val nativeLibDir: String,
    val permissions: List<AppPermissionItem>,
    val activities: List<AppComponentItem>,
    val services: List<AppComponentItem>,
    val receivers: List<AppComponentItem>,
    val providers: List<AppComponentItem>,
)

data class ExportedApkResult(
    val cacheFile: File,
    val fileName: String,
    val savedDisplayPath: String,
    val sizeBytes: Long,
    val isBundle: Boolean,
)

data class LocalApkEntry(
    val file: File,
    val fileName: String,
    val dirLabel: String,
    val sizeBytes: Long,
    val modifiedAt: Long,
    val isBundle: Boolean,
    val appLabel: String,
    val packageName: String,
    val versionName: String,
    val icon: Bitmap?,
)

data class DeviceDiagnostics(
    val model: String,
    val manufacturer: String,
    val androidVersion: String,
    val sdkInt: Int,
    val abis: String,
    val screenResolution: String,
    val refreshRateHz: Int,
    val ramUsedBytes: Long,
    val ramTotalBytes: Long,
    val storageFreeBytes: Long,
    val storageTotalBytes: Long,
    val lanIps: List<String>,
    val dnsServers: List<String>,
)

data class EgressIpResult(
    val ip: String,
    val location: String,
    val isp: String,
    val latencyMs: Long,
    val source: String,
)

data class DualStackEgressIpResult(
    val ipv4: EgressIpResult?,
    val ipv6: EgressIpResult?,
)

data class NetworkProbeResult(
    val host: String,
    val port: Int,
    val resolvedIps: List<String>,
    val dnsMs: Long,
    val tcpMs: Long?,
    val tcpError: String?,
    val httpCode: Int?,
    val httpMs: Long?,
    val httpError: String?,
)

object AppInspector {
    private val iconCache = object : LruCache<String, Bitmap>(160) {}

    fun getCachedIcon(packageName: String): Bitmap? = iconCache.get(packageName)

    suspend fun loadAppIcon(context: Context, packageName: String): Bitmap? {
        iconCache.get(packageName)?.let { return it }
        return withContext(Dispatchers.IO) {
            iconCache.get(packageName)?.let { return@withContext it }
            val bmp = runCatching {
                val pm = context.packageManager
                val d = pm.getApplicationIcon(packageName)
                drawableToSmallBitmap(d, 96)
            }.getOrNull()
            if (bmp != null) iconCache.put(packageName, bmp)
            bmp
        }
    }

    private val probeHttp = OkHttpClient.Builder()
        .connectTimeout(6, TimeUnit.SECONDS)
        .readTimeout(6, TimeUnit.SECONDS)
        .followRedirects(false)
        .build()

    @Suppress("DEPRECATION")
    suspend fun loadInstalledApps(context: Context): List<AppItemSummary> = withContext(Dispatchers.IO) {
        val pm = context.packageManager
        val pkgs = runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(0L))
            } else {
                pm.getInstalledPackages(0)
            }
        }.getOrDefault(emptyList())

        pkgs.mapNotNull { pi ->
            val app = pi.applicationInfo ?: return@mapNotNull null
            val src = app.sourceDir ?: return@mapNotNull null
            val splits = app.splitSourceDirs?.filter { it.isNotBlank() } ?: emptyList()
            var totalSize = runCatching { File(src).length() }.getOrDefault(0L)
            for (sp in splits) {
                totalSize += runCatching { File(sp).length() }.getOrDefault(0L)
            }
            val label = runCatching { pm.getApplicationLabel(app).toString() }.getOrDefault(pi.packageName)
            val isSys = (app.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
                (app.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
            val verCode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) pi.longVersionCode else pi.versionCode.toLong()
            val minSdk = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) app.minSdkVersion else 0
            val installer = runCatching {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    pm.getInstallSourceInfo(pi.packageName).installingPackageName.orEmpty()
                } else {
                    pm.getInstallerPackageName(pi.packageName).orEmpty()
                }
            }.getOrDefault("")
            val icon = iconCache.get(pi.packageName)

            AppItemSummary(
                packageName = pi.packageName,
                label = label.ifBlank { pi.packageName },
                versionName = pi.versionName.orEmpty().ifBlank { "-" },
                versionCode = verCode,
                isSystem = isSys,
                isSplit = splits.isNotEmpty(),
                splitCount = splits.size,
                totalApkSize = totalSize,
                firstInstallTime = pi.firstInstallTime,
                lastUpdateTime = pi.lastUpdateTime,
                sourceDir = src,
                splitSourceDirs = splits,
                targetSdk = app.targetSdkVersion,
                minSdk = minSdk,
                installerPackage = installer,
                icon = icon,
            )
        }.sortedByDescending { it.lastUpdateTime }
    }

    @Suppress("DEPRECATION")
    suspend fun loadAppDetail(context: Context, summary: AppItemSummary): AppFullDetail = withContext(Dispatchers.IO) {
        val pm = context.packageManager
        val flags = (
            PackageManager.GET_PERMISSIONS or
                PackageManager.GET_ACTIVITIES or
                PackageManager.GET_SERVICES or
                PackageManager.GET_RECEIVERS or
                PackageManager.GET_PROVIDERS or
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    PackageManager.GET_SIGNING_CERTIFICATES
                } else {
                    PackageManager.GET_SIGNATURES
                }
            )
        val pi: PackageInfo? = runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                pm.getPackageInfo(summary.packageName, PackageManager.PackageInfoFlags.of(flags.toLong()))
            } else {
                pm.getPackageInfo(summary.packageName, flags)
            }
        }.getOrNull()

        val sigBytes: ByteArray? = extractFirstSignatureBytes(pi)
        val sha256 = sigBytes?.let { digestHex(it, "SHA-256", colon = true) } ?: "--"
        val sha1 = sigBytes?.let { digestHex(it, "SHA-1", colon = true) } ?: "--"
        val md5 = sigBytes?.let { digestHex(it, "MD5", colon = true) } ?: "--"
        var certSubject = "--"
        var certIssuer = "--"
        if (sigBytes != null) {
            runCatching {
                val cf = CertificateFactory.getInstance("X.509")
                val x509 = cf.generateCertificate(ByteArrayInputStream(sigBytes)) as? X509Certificate
                if (x509 != null) {
                    certSubject = x509.subjectX500Principal?.name ?: "--"
                    certIssuer = x509.issuerX500Principal?.name ?: "--"
                }
            }
        }

        val (apkMd5, apkSha256) = computeFileHashes(File(summary.sourceDir))

        val reqPerms = pi?.requestedPermissions ?: emptyArray()
        val reqFlags = pi?.requestedPermissionsFlags ?: IntArray(0)
        val permList = reqPerms.mapIndexed { idx, perm ->
            val granted = idx < reqFlags.size && (reqFlags[idx] and PackageInfo.REQUESTED_PERMISSION_GRANTED) != 0
            AppPermissionItem(name = perm, granted = granted)
        }.sortedWith(compareByDescending<AppPermissionItem> { it.granted }.thenBy { it.name })

        fun shortOf(full: String): String {
            return if (full.startsWith(summary.packageName)) {
                full.removePrefix(summary.packageName)
            } else {
                full.substringAfterLast('.')
            }
        }

        val activities = (pi?.activities ?: emptyArray()).map {
            AppComponentItem(it.name, shortOf(it.name), it.exported)
        }.sortedWith(compareByDescending<AppComponentItem> { it.exported }.thenBy { it.shortName })

        val services = (pi?.services ?: emptyArray()).map {
            AppComponentItem(it.name, shortOf(it.name), it.exported)
        }.sortedWith(compareByDescending<AppComponentItem> { it.exported }.thenBy { it.shortName })

        val receivers = (pi?.receivers ?: emptyArray()).map {
            AppComponentItem(it.name, shortOf(it.name), it.exported)
        }.sortedWith(compareByDescending<AppComponentItem> { it.exported }.thenBy { it.shortName })

        val providers = (pi?.providers ?: emptyArray()).map {
            AppComponentItem(it.name, shortOf(it.name), it.exported)
        }.sortedWith(compareByDescending<AppComponentItem> { it.exported }.thenBy { it.shortName })

        val appInfo = pi?.applicationInfo
        AppFullDetail(
            summary = summary,
            sha256 = sha256,
            sha1 = sha1,
            md5 = md5,
            certSubject = certSubject,
            certIssuer = certIssuer,
            apkMd5 = apkMd5,
            apkSha256 = apkSha256,
            dataDir = appInfo?.dataDir.orEmpty().ifBlank { "--" },
            nativeLibDir = appInfo?.nativeLibraryDir.orEmpty().ifBlank { "--" },
            permissions = permList,
            activities = activities,
            services = services,
            receivers = receivers,
            providers = providers,
        )
    }

    suspend fun exportAppPackage(
        context: Context,
        summary: AppItemSummary,
        saveToPublicDownloads: Boolean = true,
    ): ExportedApkResult = withContext(Dispatchers.IO) {
        val exportDir = File(context.cacheDir, "exports").apply { mkdirs() }
        val safeLabel = sanitizeFileName("${summary.label}_${summary.versionName}").ifBlank { summary.packageName }
        val isBundle = summary.isSplit
        val fileName = if (isBundle) "$safeLabel.apks" else "$safeLabel.apk"
        val cacheFile = File(exportDir, fileName)
        if (cacheFile.exists()) cacheFile.delete()

        if (!isBundle) {
            File(summary.sourceDir).copyTo(cacheFile, overwrite = true)
        } else {
            val allFiles = listOf(File(summary.sourceDir)) + summary.splitSourceDirs.map { File(it) }
            ZipOutputStream(FileOutputStream(cacheFile).buffered(128 * 1024)).use { zos ->
                zos.setMethod(ZipOutputStream.STORED)
                for ((idx, apkFile) in allFiles.withIndex()) {
                    if (!apkFile.exists() || !apkFile.canRead()) continue
                    val entryName = if (idx == 0) "base.apk" else apkFile.name
                    val crc = computeFileCrc32(apkFile)
                    val entry = ZipEntry(entryName).apply {
                        method = ZipEntry.STORED
                        size = apkFile.length()
                        compressedSize = apkFile.length()
                        this.crc = crc
                    }
                    zos.putNextEntry(entry)
                    FileInputStream(apkFile).use { it.copyTo(zos, 128 * 1024) }
                    zos.closeEntry()
                }
            }
        }

        val displayPath = if (saveToPublicDownloads) {
            saveExportToDownloads(
                context = context,
                src = cacheFile,
                fileName = fileName,
                mime = if (isBundle) "application/zip" else "application/vnd.android.package-archive",
            )
        } else {
            cacheFile.name
        }

        ExportedApkResult(
            cacheFile = cacheFile,
            fileName = fileName,
            savedDisplayPath = displayPath,
            sizeBytes = cacheFile.length(),
            isBundle = isBundle,
        )
    }

    @Suppress("DEPRECATION")
    suspend fun scanLocalApkFiles(context: Context): List<LocalApkEntry> = withContext(Dispatchers.IO) {
        val pm = context.packageManager
        val candidates = linkedMapOf<String, Pair<File, String>>()

        fun scanDir(dir: File?, label: String, depth: Int = 2) {
            if (dir == null || !dir.exists() || !dir.isDirectory) return
            val children = dir.listFiles() ?: return
            for (f in children) {
                if (f.isDirectory && depth > 0 && !f.name.startsWith(".")) {
                    scanDir(f, "$label/${f.name}", depth - 1)
                } else if (f.isFile) {
                    val lower = f.name.lowercase(Locale.US)
                    if (lower.endsWith(".apk") || lower.endsWith(".apks") || lower.endsWith(".xapk")) {
                        candidates[f.absolutePath] = f to label
                    }
                }
            }
        }

        scanDir(File(context.cacheDir, "exports"), "Ferry 导出缓存", 1)
        scanDir(File(context.cacheDir, "downloads"), "Ferry 互联接收", 1)
        scanDir(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "Ferry 私有下载", 2)
        runCatching {
            val pubDl = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
            scanDir(File(pubDl, "Ferry"), "Download/Ferry", 2)
            scanDir(pubDl, "Download", 1)
        }

        candidates.values.map { (file, dirLabel) ->
            val lower = file.name.lowercase(Locale.US)
            val isBundle = lower.endsWith(".apks") || lower.endsWith(".xapk")
            var appLabel = file.nameWithoutExtension
            var pkgName = ""
            var verName = ""
            var icon: Bitmap? = null

            if (!isBundle) {
                runCatching {
                    val pi = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        pm.getPackageArchiveInfo(file.absolutePath, PackageManager.PackageInfoFlags.of(0L))
                    } else {
                        pm.getPackageArchiveInfo(file.absolutePath, 0)
                    }
                    if (pi != null) {
                        pkgName = pi.packageName.orEmpty()
                        verName = pi.versionName.orEmpty()
                        pi.applicationInfo?.let { ai ->
                            ai.sourceDir = file.absolutePath
                            ai.publicSourceDir = file.absolutePath
                            appLabel = runCatching { pm.getApplicationLabel(ai).toString() }.getOrDefault(appLabel)
                            icon = runCatching { drawableToSmallBitmap(pm.getApplicationIcon(ai), 80) }.getOrNull()
                        }
                    }
                }
            }

            LocalApkEntry(
                file = file,
                fileName = file.name,
                dirLabel = dirLabel,
                sizeBytes = file.length(),
                modifiedAt = file.lastModified(),
                isBundle = isBundle,
                appLabel = appLabel,
                packageName = pkgName,
                versionName = verName,
                icon = icon,
            )
        }.sortedByDescending { it.modifiedAt }
    }

    fun shareFileAsZipCopy(context: Context, file: File) {
        val dir = File(context.cacheDir, "apk_exports").apply { mkdirs() }
        val baseName = if (file.name.endsWith(".zip", ignoreCase = true)) file.name else "${file.name}.zip"
        val zipCopy = File(dir, baseName)
        if (zipCopy.absolutePath != file.absolutePath) {
            file.copyTo(zipCopy, overwrite = true)
        }
        shareFile(context, zipCopy, "application/zip")
    }

    fun shareFile(context: Context, file: File, mimeType: String = "application/vnd.android.package-archive") {
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
        val intent = Intent(Intent.ACTION_SEND).apply {
            type = mimeType
            putExtra(Intent.EXTRA_STREAM, uri)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        val chooser = Intent.createChooser(intent, "分享 ${file.name}").apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(chooser)
    }

    fun openFileWithSystem(context: Context, file: File, mimeType: String) {
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, mimeType.ifBlank { "*/*" })
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(Intent.createChooser(intent, "打开 ${file.name}").apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        })
    }

    fun installApk(context: Context, file: File) {
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", file)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }

    fun launchApp(context: Context, packageName: String): Boolean {
        val intent = context.packageManager.getLaunchIntentForPackage(packageName) ?: return false
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(intent)
        return true
    }

    fun openAppSettings(context: Context, packageName: String) {
        val intent = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
            data = Uri.parse("package:$packageName")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }

    fun uninstallApp(context: Context, packageName: String) {
        val intent = Intent(Intent.ACTION_DELETE).apply {
            data = Uri.parse("package:$packageName")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }

    fun launchExportedActivity(context: Context, packageName: String, activityName: String): Result<Unit> = runCatching {
        val intent = Intent().apply {
            component = ComponentName(packageName, activityName)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }

    fun openDeepLink(context: Context, rawUrl: String): Result<Unit> = runCatching {
        val trimmed = rawUrl.trim()
        require(trimmed.isNotEmpty()) { "请输入 Deep Link 或 URL Scheme" }
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(trimmed)).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
    }

    @Suppress("DEPRECATION")
    suspend fun loadDeviceDiagnostics(context: Context): DeviceDiagnostics = withContext(Dispatchers.IO) {
        val am = context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        val mi = ActivityManager.MemoryInfo()
        am.getMemoryInfo(mi)

        val stat = StatFs(Environment.getDataDirectory().path)
        val totalStorage = stat.blockCountLong * stat.blockSizeLong
        val freeStorage = stat.availableBlocksLong * stat.blockSizeLong

        val dm = context.resources.displayMetrics
        val refreshRate = runCatching {
            val wm = context.getSystemService(Context.WINDOW_SERVICE) as WindowManager
            wm.defaultDisplay?.refreshRate?.toInt() ?: 60
        }.getOrDefault(60)

        val lanIps = mutableListOf<String>()
        runCatching {
            val ifaces = NetworkInterface.getNetworkInterfaces()
            while (ifaces.hasMoreElements()) {
                val nif = ifaces.nextElement()
                if (!nif.isUp || nif.isLoopback) continue
                val addrs = nif.inetAddresses
                while (addrs.hasMoreElements()) {
                    val addr = addrs.nextElement()
                    if (addr is Inet4Address && !addr.isLoopbackAddress) {
                        val ip = addr.hostAddress ?: continue
                        if (ip.startsWith("192.168.") || ip.startsWith("10.") || ip.startsWith("172.")) {
                            lanIps.add("${nif.name}: $ip")
                        }
                    }
                }
            }
        }

        val dnsList = mutableListOf<String>()
        runCatching {
            val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
            val lp: LinkProperties? = cm.getLinkProperties(cm.activeNetwork)
            lp?.dnsServers?.forEach { d -> d.hostAddress?.let { dnsList.add(it) } }
        }

        DeviceDiagnostics(
            model = Build.MODEL,
            manufacturer = Build.MANUFACTURER,
            androidVersion = "Android ${Build.VERSION.RELEASE}",
            sdkInt = Build.VERSION.SDK_INT,
            abis = Build.SUPPORTED_ABIS.joinToString(", "),
            screenResolution = "${dm.widthPixels} × ${dm.heightPixels} (${dm.densityDpi} dpi)",
            refreshRateHz = refreshRate,
            ramUsedBytes = (mi.totalMem - mi.availMem).coerceAtLeast(0L),
            ramTotalBytes = mi.totalMem,
            storageFreeBytes = freeStorage,
            storageTotalBytes = totalStorage,
            lanIps = lanIps,
            dnsServers = dnsList,
        )
    }

    private fun probeSingleStack(endpoints: List<Pair<String, String>>, wantV6: Boolean): EgressIpResult? {
        for ((src, url) in endpoints) {
            try {
                val t0 = System.currentTimeMillis()
                val req = Request.Builder()
                    .url(url)
                    .header("User-Agent", "Ferry/0.2.0")
                    .get()
                    .build()
                probeHttp.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) return@use
                    val body = resp.body?.string().orEmpty()
                    val j = JSONObject(body)
                    val ms = System.currentTimeMillis() - t0
                    val ip = j.optString("ip").trim()
                    if (ip.isBlank()) return@use
                    val isV6 = ip.contains(":")
                    if (wantV6 != isV6) return@use
                    val country = j.optString("country").ifBlank { j.optString("country_code") }
                    val city = j.optString("city")
                    val loc = listOf(country, city).filter { it.isNotBlank() }.joinToString(" · ").ifBlank { "" }
                    val isp = j.optString("isp")
                        .ifBlank { j.optString("organization") }
                        .ifBlank { j.optJSONObject("connection")?.optString("isp").orEmpty() }
                        .ifBlank { "" }
                    return EgressIpResult(ip, loc.ifBlank { "公网出口" }, isp.ifBlank { "--" }, ms, src)
                }
            } catch (_: Exception) {
            }
        }
        return null
    }

    suspend fun probeDualStackEgressIp(): Result<DualStackEgressIpResult> = withContext(Dispatchers.IO) {
        coroutineScope {
            val v4Job = async {
                probeSingleStack(
                    listOf(
                        "ip.sb" to "https://api-ipv4.ip.sb/geoip",
                        "ipify" to "https://api.ipify.org?format=json",
                        "ipwho.is" to "https://ipwho.is/",
                    ),
                    wantV6 = false,
                )
            }
            val v6Job = async {
                probeSingleStack(
                    listOf(
                        "ip.sb" to "https://api-ipv6.ip.sb/geoip",
                        "ipify" to "https://api6.ipify.org?format=json",
                    ),
                    wantV6 = true,
                )
            }
            val v4 = v4Job.await()
            val v6 = v6Job.await()
            if (v4 == null && v6 == null) {
                Result.failure(IllegalStateException("IPv4 与 IPv6 出口检测均失败"))
            } else {
                Result.success(DualStackEgressIpResult(v4, v6))
            }
        }
    }

    /**
     * Accurately checks AndroidCAStore (user + system trusted CAs) by comparing SHA-256 fingerprint
     * of Ferry's local MITM root CA PEM.
     */
    suspend fun isLocalCACertInstalled(caPem: String): Boolean = withContext(Dispatchers.IO) {
        if (caPem.isBlank()) return@withContext false
        runCatching {
            val cf = CertificateFactory.getInstance("X.509")
            val targetCert = cf.generateCertificate(ByteArrayInputStream(caPem.toByteArray(Charsets.UTF_8))) as? X509Certificate
                ?: return@runCatching false
            val targetFp = MessageDigest.getInstance("SHA-256").digest(targetCert.encoded)
            val ks = KeyStore.getInstance("AndroidCAStore")
            ks.load(null)
            val aliases = ks.aliases()
            while (aliases.hasMoreElements()) {
                val alias = aliases.nextElement()
                val cert = ks.getCertificate(alias) as? X509Certificate ?: continue
                val fp = MessageDigest.getInstance("SHA-256").digest(cert.encoded)
                if (fp.contentEquals(targetFp)) return@runCatching true
            }
            false
        }.getOrDefault(false)
    }

    suspend fun probeNetworkHost(rawInput: String): Result<NetworkProbeResult> = withContext(Dispatchers.IO) {
        runCatching {
            val cleaned = rawInput.trim()
                .removePrefix("https://")
                .removePrefix("http://")
                .substringBefore("/")
            require(cleaned.isNotBlank()) { "请输入域名或 IP" }

            val parts = cleaned.split(":")
            val host = parts[0]
            val port = parts.getOrNull(1)?.toIntOrNull() ?: 443

            val dnsStart = System.currentTimeMillis()
            val addrs = InetAddress.getAllByName(host)
            val dnsMs = System.currentTimeMillis() - dnsStart
            val ipStrings = addrs.mapNotNull { it.hostAddress }.distinct()

            var tcpMs: Long? = null
            var tcpErr: String? = null
            val tcpStart = System.currentTimeMillis()
            try {
                Socket().use { s ->
                    s.connect(InetSocketAddress(addrs.first(), port), 4500)
                }
                tcpMs = System.currentTimeMillis() - tcpStart
            } catch (e: Exception) {
                tcpErr = e.message ?: "连接失败"
            }

            var httpCode: Int? = null
            var httpMs: Long? = null
            var httpErr: String? = null
            if (port == 443 || port == 80) {
                val scheme = if (port == 80) "http" else "https"
                val hStart = System.currentTimeMillis()
                try {
                    val req = Request.Builder()
                        .url("$scheme://$host/")
                        .head()
                        .header("User-Agent", "Ferry/0.2.0")
                        .build()
                    probeHttp.newCall(req).execute().use { resp ->
                        httpCode = resp.code
                        httpMs = System.currentTimeMillis() - hStart
                    }
                } catch (e: Exception) {
                    httpErr = e.message ?: "请求异常"
                }
            }

            NetworkProbeResult(
                host = host,
                port = port,
                resolvedIps = ipStrings,
                dnsMs = dnsMs,
                tcpMs = tcpMs,
                tcpError = tcpErr,
                httpCode = httpCode,
                httpMs = httpMs,
                httpError = httpErr,
            )
        }
    }

    // --- Internal Helpers ---

    @Suppress("DEPRECATION")
    private fun extractFirstSignatureBytes(pi: PackageInfo?): ByteArray? {
        if (pi == null) return null
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            val info = pi.signingInfo
            val sigs: Array<Signature>? = if (info != null) {
                if (info.hasMultipleSigners()) info.apkContentsSigners else info.signingCertificateHistory
            } else null
            return sigs?.firstOrNull()?.toByteArray()
        }
        return pi.signatures?.firstOrNull()?.toByteArray()
    }

    private fun digestHex(bytes: ByteArray, alg: String, colon: Boolean): String {
        val md = MessageDigest.getInstance(alg).digest(bytes)
        val sep = if (colon) ":" else ""
        return md.joinToString(sep) { "%02X".format(it) }
    }

    private fun computeFileHashes(file: File): Pair<String, String> {
        if (!file.exists() || !file.canRead()) return "--" to "--"
        return runCatching {
            val md5 = MessageDigest.getInstance("MD5")
            val sha = MessageDigest.getInstance("SHA-256")
            FileInputStream(file).use { ins ->
                val buf = ByteArray(128 * 1024)
                while (true) {
                    val n = ins.read(buf)
                    if (n <= 0) break
                    md5.update(buf, 0, n)
                    sha.update(buf, 0, n)
                }
            }
            val m = md5.digest().joinToString("") { "%02x".format(it) }
            val s = sha.digest().joinToString("") { "%02x".format(it) }
            m to s
        }.getOrDefault("--" to "--")
    }

    private fun computeFileCrc32(file: File): Long {
        val crc = CRC32()
        FileInputStream(file).use { ins ->
            val buf = ByteArray(128 * 1024)
            while (true) {
                val n = ins.read(buf)
                if (n <= 0) break
                crc.update(buf, 0, n)
            }
        }
        return crc.value
    }

    private fun saveExportToDownloads(context: Context, src: File, fileName: String, mime: String): String {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val cv = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, fileName)
                put(MediaStore.Downloads.MIME_TYPE, mime)
                put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/Ferry/APKs")
            }
            val uri = context.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, cv)
            if (uri != null) {
                context.contentResolver.openOutputStream(uri)?.use { out ->
                    src.inputStream().use { it.copyTo(out, 128 * 1024) }
                }
                return "Download/Ferry/APKs/$fileName"
            }
        }
        val dir = File(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "Ferry/APKs").apply { mkdirs() }
        val dst = File(dir, fileName)
        src.copyTo(dst, overwrite = true)
        return "Ferry/APKs/${dst.name}"
    }

    private fun sanitizeFileName(raw: String): String {
        return raw.replace(Regex("""[\\/:*?"<>|\s]+"""), "_").trim('_').take(80)
    }

    private fun drawableToSmallBitmap(drawable: Drawable, sizePx: Int): Bitmap {
        if (drawable is BitmapDrawable && drawable.bitmap != null) {
            val b = drawable.bitmap
            return if (b.width <= sizePx && b.height <= sizePx) b
            else Bitmap.createScaledBitmap(b, sizePx, sizePx, true)
        }
        val bmp = Bitmap.createBitmap(sizePx, sizePx, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)
        drawable.setBounds(0, 0, sizePx, sizePx)
        drawable.draw(canvas)
        return bmp
    }
}
