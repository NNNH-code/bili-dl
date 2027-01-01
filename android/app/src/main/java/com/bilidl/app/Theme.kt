package com.bilidl.app

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private val LightColors = lightColorScheme(
    primary = Color(0xFFF25C8A),
    onPrimary = Color.White,
    primaryContainer = Color(0xFFFFE1EA),
    onPrimaryContainer = Color(0xFF4C051F),
    secondary = Color(0xFF0E9FD8),
    onSecondary = Color.White,
    secondaryContainer = Color(0xFFD6F1FC),
    onSecondaryContainer = Color(0xFF06364A),
    tertiary = Color(0xFF7A5AF8),
    onTertiary = Color.White,
    tertiaryContainer = Color(0xFFEAE3FF),
    onTertiaryContainer = Color(0xFF261466),
    background = Color(0xFFF6F7FB),
    onBackground = Color(0xFF171A20),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF171A20),
    surfaceVariant = Color(0xFFEEF1F6),
    onSurfaceVariant = Color(0xFF5D6472),
    outline = Color(0xFFBBC2CE),
    outlineVariant = Color(0xFFE1E5ED),
    error = Color(0xFFD3384A),
    onError = Color.White,
    errorContainer = Color(0xFFFFE3E6),
    onErrorContainer = Color(0xFF5B0712),
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFFFF86AB),
    onPrimary = Color(0xFF4B0620),
    primaryContainer = Color(0xFF6B1938),
    onPrimaryContainer = Color(0xFFFFD9E4),
    secondary = Color(0xFF63CBF0),
    onSecondary = Color(0xFF003544),
    secondaryContainer = Color(0xFF0D4A5E),
    onSecondaryContainer = Color(0xFFCDEFFB),
    tertiary = Color(0xFFB9A7FF),
    onTertiary = Color(0xFF2E1C75),
    tertiaryContainer = Color(0xFF45328F),
    onTertiaryContainer = Color(0xFFE8E0FF),
    background = Color(0xFF0F1115),
    onBackground = Color(0xFFF0F2F6),
    surface = Color(0xFF181B22),
    onSurface = Color(0xFFF0F2F6),
    surfaceVariant = Color(0xFF232834),
    onSurfaceVariant = Color(0xFFAEB6C6),
    outline = Color(0xFF6B7485),
    outlineVariant = Color(0xFF2C3341),
    error = Color(0xFFFF8090),
    onError = Color(0xFF5A0715),
    errorContainer = Color(0xFF5E1520),
    onErrorContainer = Color(0xFFFFD9DD),
)

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

private val AppTypography = Typography(
    titleLarge = TextStyle(fontSize = 22.sp, lineHeight = 28.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.2).sp),
    titleMedium = TextStyle(fontSize = 16.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold),
    titleSmall = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold),
    bodyMedium = TextStyle(fontSize = 14.sp, lineHeight = 21.sp),
    bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 17.sp),
    labelLarge = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold),
    labelMedium = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium),
    labelSmall = TextStyle(fontSize = 11.sp, lineHeight = 15.sp, fontWeight = FontWeight.Medium),
)

@Composable
fun BilidlTheme(themeMode: String = "system", content: @Composable () -> Unit) {
    val dark = when (themeMode) {
        "dark" -> true
        "light" -> false
        else -> isSystemInDarkTheme()
    }
    MaterialTheme(
        colorScheme = if (dark) DarkColors else LightColors,
        shapes = AppShapes,
        typography = AppTypography,
        content = content,
    )
}
