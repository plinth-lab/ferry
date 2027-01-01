package com.plinthlab.ferry.ui.screens

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.FlashOff
import androidx.compose.material.icons.rounded.FlashOn
import androidx.compose.material.icons.rounded.PhotoLibrary
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material3.Button
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.plinthlab.ferry.core.FerryRepository
import com.plinthlab.ferry.core.FerryUiState
import com.plinthlab.ferry.ui.theme.FerryCyan
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.EnumMap
import java.util.concurrent.Executors

@Composable
fun ScanScreen(
    state: FerryUiState,
    onPairedSuccess: () -> Unit,
    onToast: (String) -> Unit,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val scope = rememberCoroutineScope()

    var hasCameraPerm by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        )
    }
    val permLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        hasCameraPerm = granted
    }

    LaunchedEffect(Unit) {
        if (!hasCameraPerm) permLauncher.launch(Manifest.permission.CAMERA)
    }

    var cameraRef by remember { mutableStateOf<Camera?>(null) }
    var torchOn by remember { mutableStateOf(false) }
    var lastHandledText by remember { mutableStateOf("") }
    var lastHandledAt by remember { mutableLongStateOf(0L) }
    var nonUrlResult by remember { mutableStateOf<String?>(null) }

    fun handleQrPayload(raw: String) {
        val text = raw.trim()
        if (text.isBlank()) return
        val now = System.currentTimeMillis()
        if (text == lastHandledText && now - lastHandledAt < 2500L) return
        lastHandledText = text
        lastHandledAt = now

        // 1. Ferry desktop pairing QR (http://<lan-ip>:<port>/pair?token=xxx or ferry://pair?...)
        val parsedUri = runCatching { Uri.parse(text) }.getOrNull()
        val isFerryPair = parsedUri != null && (
            (parsedUri.scheme.equals("ferry", true) && parsedUri.host.equals("pair", true)) ||
                ((parsedUri.scheme.equals("http", true) || parsedUri.scheme.equals("https", true)) &&
                    parsedUri.path == "/pair" && !parsedUri.getQueryParameter("token").isNullOrBlank())
            )

        if (isFerryPair) {
            val ip = parsedUri!!.getQueryParameter("ip") ?: parsedUri.host.orEmpty()
            val port = parsedUri.getQueryParameter("port")?.toIntOrNull()
                ?: parsedUri.port.takeIf { it > 0 } ?: 19095
            val token = parsedUri.getQueryParameter("token").orEmpty()
            val pin = parsedUri.getQueryParameter("pin").orEmpty()
            onToast("正在配对电脑 $ip:$port ...")
            scope.launch {
                FerryRepository.pairWithDesktop(ip = ip, port = port, pin = pin, token = token)
                    .onSuccess { hostName ->
                        onToast("配对成功：$hostName")
                        onPairedSuccess()
                    }
                    .onFailure { onToast("配对失败: ${it.message}") }
            }
            return
        }

        // 2. Regular HTTP/HTTPS URL -> open DIRECTLY in system default browser with NO dialog!
        if (text.startsWith("http://", ignoreCase = true) || text.startsWith("https://", ignoreCase = true)) {
            val browserIntent = Intent(Intent.ACTION_VIEW, Uri.parse(text)).apply {
                addCategory(Intent.CATEGORY_BROWSABLE)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            runCatching {
                context.startActivity(browserIntent)
            }.onFailure {
                onToast("未找到系统浏览器，已复制链接")
                FerryRepository.copyToAndroidClipboard(text)
            }
            return
        }

        // 3. Plain text / Wi-Fi / custom scheme -> show compact action card
        nonUrlResult = text
    }

    // Gallery image QR picker
    val galleryLauncher = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri != null) {
            scope.launch {
                val decoded = decodeQrFromUri(context, uri)
                if (decoded != null) handleQrPayload(decoded)
                else onToast("未在所选图片中识别到二维码")
            }
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black),
    ) {
        if (hasCameraPerm) {
            val analysisExecutor = remember { Executors.newSingleThreadExecutor() }
            DisposableEffect(Unit) {
                onDispose { analysisExecutor.shutdown() }
            }

            AndroidView(
                modifier = Modifier.fillMaxSize(),
                factory = { ctx ->
                    val previewView = PreviewView(ctx).apply {
                        scaleType = PreviewView.ScaleType.FILL_CENTER
                    }
                    val future = ProcessCameraProvider.getInstance(ctx)
                    future.addListener({
                        runCatching {
                            val provider = future.get()
                            val preview = Preview.Builder().build().also {
                                it.surfaceProvider = previewView.surfaceProvider
                            }
                            val reader = buildQrReader()
                            val analyzer = ImageAnalysis.Builder()
                                .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                                .build()
                                .also { ia ->
                                    ia.setAnalyzer(analysisExecutor) { image ->
                                        val decoded = decodeImageProxy(reader, image)
                                        image.close()
                                        if (decoded != null) {
                                            previewView.post { handleQrPayload(decoded) }
                                        }
                                    }
                                }
                            provider.unbindAll()
                            cameraRef = provider.bindToLifecycle(
                                lifecycleOwner,
                                CameraSelector.DEFAULT_BACK_CAMERA,
                                preview,
                                analyzer,
                            )
                        }
                    }, ContextCompat.getMainExecutor(ctx))
                    previewView
                },
            )

            // Crisp corner reticle overlay
            Canvas(modifier = Modifier.fillMaxSize()) {
                val boxSize = size.minDimension * 0.64f
                val left = (size.width - boxSize) / 2f
                val top = (size.height - boxSize) / 2f - 40.dp.toPx()
                val right = left + boxSize
                val bottom = top + boxSize
                val corner = 26.dp.toPx()
                val stroke = 4.dp.toPx()

                // Dim outside lightly
                drawRect(Color.Black.copy(alpha = 0.42f), Offset.Zero, androidx.compose.ui.geometry.Size(size.width, top))
                drawRect(Color.Black.copy(alpha = 0.42f), Offset(0f, bottom), androidx.compose.ui.geometry.Size(size.width, size.height - bottom))
                drawRect(Color.Black.copy(alpha = 0.42f), Offset(0f, top), androidx.compose.ui.geometry.Size(left, boxSize))
                drawRect(Color.Black.copy(alpha = 0.42f), Offset(right, top), androidx.compose.ui.geometry.Size(size.width - right, boxSize))

                // 4 Cyan corner brackets
                val c = FerryCyan
                drawLine(c, Offset(left, top), Offset(left + corner, top), stroke, StrokeCap.Round)
                drawLine(c, Offset(left, top), Offset(left, top + corner), stroke, StrokeCap.Round)

                drawLine(c, Offset(right, top), Offset(right - corner, top), stroke, StrokeCap.Round)
                drawLine(c, Offset(right, top), Offset(right, top + corner), stroke, StrokeCap.Round)

                drawLine(c, Offset(left, bottom), Offset(left + corner, bottom), stroke, StrokeCap.Round)
                drawLine(c, Offset(left, bottom), Offset(left, bottom - corner), stroke, StrokeCap.Round)

                drawLine(c, Offset(right, bottom), Offset(right - corner, bottom), stroke, StrokeCap.Round)
                drawLine(c, Offset(right, bottom), Offset(right, bottom - corner), stroke, StrokeCap.Round)
            }

            // Top floating toolbar
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 14.dp)
                    .align(Alignment.TopCenter),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Surface(
                    shape = RoundedCornerShape(20.dp),
                    color = Color.Black.copy(alpha = 0.55f),
                ) {
                    Text(
                        text = "万能扫码",
                        color = Color.White,
                        style = MaterialTheme.typography.titleSmall,
                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 7.dp),
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    IconButton(
                        onClick = {
                            torchOn = !torchOn
                            cameraRef?.cameraControl?.enableTorch(torchOn)
                        },
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(Color.Black.copy(alpha = 0.55f)),
                    ) {
                        Icon(
                            if (torchOn) Icons.Rounded.FlashOn else Icons.Rounded.FlashOff,
                            "手电筒",
                            tint = if (torchOn) FerryCyan else Color.White,
                        )
                    }
                    IconButton(
                        onClick = { galleryLauncher.launch("image/*") },
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(Color.Black.copy(alpha = 0.55f)),
                    ) {
                        Icon(Icons.Rounded.PhotoLibrary, "相册选图", tint = Color.White)
                    }
                }
            }

            // Bottom hint or text result card
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .align(Alignment.BottomCenter)
                    .padding(16.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                val res = nonUrlResult
                if (res != null) {
                    Surface(
                        shape = RoundedCornerShape(18.dp),
                        color = MaterialTheme.colorScheme.surface,
                        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outline),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text("识别到文本内容", style = MaterialTheme.typography.titleSmall)
                                TextButton(onClick = { nonUrlResult = null }) { Text("关闭") }
                            }
                            Text(
                                text = res,
                                style = MaterialTheme.typography.bodyMedium,
                                maxLines = 4,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                FilledTonalButton(
                                    onClick = {
                                        FerryRepository.copyToAndroidClipboard(res)
                                        onToast("已复制到手机剪切板")
                                        nonUrlResult = null
                                    },
                                    modifier = Modifier.weight(1f),
                                ) {
                                    Icon(Icons.Rounded.ContentCopy, null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text("复制")
                                }
                                if (state.paired) {
                                    Button(
                                        onClick = {
                                            scope.launch {
                                                FerryRepository.pushClipboardToDesktop(res)
                                                    .onSuccess { onToast("已推送到设备剪切板") }
                                                    .onFailure { onToast("推送失败: ${it.message}") }
                                            }
                                            nonUrlResult = null
                                        },
                                        modifier = Modifier.weight(1f),
                                    ) {
                                        Icon(Icons.AutoMirrored.Rounded.Send, null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(4.dp))
                                        Text("推给设备")
                                    }
                                }
                            }
                        }
                    }
                } else {
                    Surface(
                        shape = RoundedCornerShape(14.dp),
                        color = Color.Black.copy(alpha = 0.58f),
                    ) {
                        Text(
                            text = "配对码秒连设备 · 网页直跳浏览器 · 文本一键复制",
                            color = Color.White.copy(alpha = 0.9f),
                            style = MaterialTheme.typography.labelSmall,
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
                        )
                    }
                }
            }
        } else {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .background(MaterialTheme.colorScheme.background)
                    .padding(24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Icon(Icons.Rounded.QrCodeScanner, null, modifier = Modifier.size(56.dp), tint = MaterialTheme.colorScheme.primary)
                Spacer(Modifier.height(12.dp))
                Text("需要相机权限以启用万能扫码", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(6.dp))
                Text(
                    text = "扫码识别网页将直接用系统默认浏览器打开，零广告跳转。",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Spacer(Modifier.height(16.dp))
                Button(onClick = { permLauncher.launch(Manifest.permission.CAMERA) }) {
                    Text("授予相机权限")
                }
            }
        }
    }
}

private fun buildQrReader(): MultiFormatReader = MultiFormatReader().apply {
    val hints = EnumMap<DecodeHintType, Any>(DecodeHintType::class.java)
    hints[DecodeHintType.POSSIBLE_FORMATS] = listOf(BarcodeFormat.QR_CODE)
    hints[DecodeHintType.TRY_HARDER] = true
    setHints(hints)
}

private fun decodeImageProxy(reader: MultiFormatReader, image: ImageProxy): String? {
    return try {
        val plane = image.planes.firstOrNull() ?: return null
        val buf = plane.buffer
        val bytes = ByteArray(buf.remaining())
        buf.get(bytes)
        val source = PlanarYUVLuminanceSource(
            bytes, image.width, image.height,
            0, 0, image.width, image.height, false,
        )
        val bmp = BinaryBitmap(HybridBinarizer(source))
        reader.decodeWithState(bmp).text
    } catch (_: Exception) {
        null
    } finally {
        reader.reset()
    }
}

private suspend fun decodeQrFromUri(context: android.content.Context, uri: Uri): String? =
    withContext(Dispatchers.IO) {
        runCatching {
            val bmp: Bitmap = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { decoder, _, _ ->
                    decoder.isMutableRequired = true
                }
            } else {
                @Suppress("DEPRECATION")
                MediaStore.Images.Media.getBitmap(context.contentResolver, uri)
            }
            val pixels = IntArray(bmp.width * bmp.height)
            bmp.getPixels(pixels, 0, bmp.width, 0, 0, bmp.width, bmp.height)
            val source = RGBLuminanceSource(bmp.width, bmp.height, pixels)
            buildQrReader().decodeWithState(BinaryBitmap(HybridBinarizer(source))).text
        }.getOrNull()
    }
