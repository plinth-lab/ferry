package com.plinthlab.ferry.ui.theme

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat

val FerryNavy = Color(0xFF0B1B3B)
val FerryOcean = Color(0xFF0E4A8A)
val FerryBlue = Color(0xFF007AFF)
val FerryCyan = Color(0xFF06B6D4)
val FerryCyanLight = Color(0xFF38BDF8)
val FerryAmber = Color(0xFFF59E0B)
val FerryAmberDeep = Color(0xFFD97706)
val FerryGreen = Color(0xFF16A34A)
val FerryRed = Color(0xFFEF4444)

private val LightColors = lightColorScheme(
    primary = FerryBlue,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFE0F2FE),
    onPrimaryContainer = FerryNavy,
    secondary = FerryCyan,
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFCFFAFE),
    onSecondaryContainer = Color(0xFF083344),
    background = Color(0xFFF3F6FB),
    onBackground = Color(0xFF0F172A),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF0F172A),
    surfaceVariant = Color(0xFFEAF0F7),
    onSurfaceVariant = Color(0xFF475569),
    outline = Color(0x1F0F172A),
    outlineVariant = Color(0x140F172A),
)

private val DarkColors = darkColorScheme(
    primary = FerryCyanLight,
    onPrimary = Color(0xFF042235),
    primaryContainer = Color(0xFF0E3358),
    onPrimaryContainer = Color(0xFFE0F2FE),
    secondary = FerryCyan,
    onSecondary = Color(0xFF042235),
    secondaryContainer = Color(0xFF0B3B49),
    onSecondaryContainer = Color(0xFFCFFAFE),
    background = Color(0xFF0A1120),
    onBackground = Color(0xFFF1F5F9),
    surface = Color(0xFF121C30),
    onSurface = Color(0xFFF1F5F9),
    surfaceVariant = Color(0xFF1B2842),
    onSurfaceVariant = Color(0xFF94A3B8),
    outline = Color(0x24FFFFFF),
    outlineVariant = Color(0x14FFFFFF),
)

private val FerryTypography = Typography(
    headlineSmall = TextStyle(fontSize = 21.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.3).sp),
    titleMedium = TextStyle(fontSize = 15.5.sp, fontWeight = FontWeight.SemiBold),
    titleSmall = TextStyle(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
    bodyMedium = TextStyle(fontSize = 13.5.sp, lineHeight = 19.sp),
    bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 16.5.sp),
    labelMedium = TextStyle(fontSize = 12.sp, fontWeight = FontWeight.Medium),
    labelSmall = TextStyle(fontSize = 11.sp, fontWeight = FontWeight.Medium),
)

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
fun FerryTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    forceDarkStatusBar: Boolean = false,
    content: @Composable () -> Unit,
) {
    val view = LocalView.current
    if (!view.isInEditMode) {
        SideEffect {
            val window = view.context.findActivity()?.window ?: return@SideEffect
            val controller = WindowCompat.getInsetsController(window, view)
            controller.isAppearanceLightStatusBars = !darkTheme && !forceDarkStatusBar
            controller.isAppearanceLightNavigationBars = !darkTheme
        }
    }
    MaterialTheme(
        colorScheme = if (darkTheme) DarkColors else LightColors,
        typography = FerryTypography,
        content = content,
    )
}
