package com.bilidl.app

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.ClickableText
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private sealed class MdBlock {
    data class Heading(val level: Int, val text: String) : MdBlock()
    data class Paragraph(val text: String) : MdBlock()
    data class Code(val text: String) : MdBlock()
    data class Quote(val text: String) : MdBlock()
    data class ListItem(val ordered: Boolean, val marker: String, val text: String) : MdBlock()
    object Divider : MdBlock()
}

private val mdHeadingRe = Regex("^(#{1,6})\\s+(.*)$")
private val mdListRe = Regex("^\\s*([-*+]|\\d+\\.)\\s+(.*)$")
private val mdHrRe = Regex("^(?:-{3,}|\\*{3,}|_{3,})$")

private fun parseMarkdown(md: String): List<MdBlock> {
    val lines = md.replace("\r\n", "\n").replace('\r', '\n').split('\n')
    val blocks = ArrayList<MdBlock>()
    val para = StringBuilder()

    fun flushPara() {
        if (para.isEmpty()) return
        blocks.add(MdBlock.Paragraph(para.toString().trim()))
        para.setLength(0)
    }

    var i = 0
    while (i < lines.size) {
        val raw = lines[i]
        val trimmed = raw.trim()

        if (trimmed.isEmpty()) {
            flushPara()
            i++
            continue
        }

        if (trimmed.startsWith("```")) {
            flushPara()
            i++
            val code = StringBuilder()
            while (i < lines.size && !lines[i].trim().startsWith("```")) {
                if (code.isNotEmpty()) code.append('\n')
                code.append(lines[i])
                i++
            }
            if (i < lines.size) i++
            blocks.add(MdBlock.Code(code.toString()))
            continue
        }

        val heading = mdHeadingRe.matchEntire(trimmed)
        if (heading != null) {
            flushPara()
            val level = heading.groupValues[1].length
            val title = heading.groupValues[2].replace(Regex("\\s+#+\\s*$"), "")
            blocks.add(MdBlock.Heading(level, title))
            i++
            continue
        }

        if (mdHrRe.matches(trimmed)) {
            flushPara()
            blocks.add(MdBlock.Divider)
            i++
            continue
        }

        if (trimmed.startsWith(">")) {
            flushPara()
            val quote = StringBuilder()
            while (i < lines.size && lines[i].trim().startsWith(">")) {
                if (quote.isNotEmpty()) quote.append('\n')
                quote.append(lines[i].trim().removePrefix(">").trimStart())
                i++
            }
            blocks.add(MdBlock.Quote(quote.toString()))
            continue
        }

        val item = mdListRe.matchEntire(raw)
        if (item != null) {
            flushPara()
            val marker = item.groupValues[1]
            val ordered = marker.endsWith(".")
            blocks.add(MdBlock.ListItem(ordered, marker, item.groupValues[2].trim()))
            i++
            continue
        }

        if (para.isNotEmpty()) para.append('\n')
        para.append(trimmed)
        i++
    }
    flushPara()
    return blocks
}

private fun AnnotatedString.Builder.appendInline(
    text: String,
    baseStyle: SpanStyle,
    linkColor: Color,
    codeBg: Color,
) {
    fun appendPlain(chunk: String) {
        if (chunk.isEmpty()) return
        val start = length
        append(chunk)
        addStyle(baseStyle, start, length)
    }

    var i = 0
    while (i < text.length) {
        val ch = text[i]
        if (ch == '\\' && i + 1 < text.length) {
            appendPlain(text[i + 1].toString())
            i += 2
            continue
        }
        if (ch == '`') {
            val end = text.indexOf('`', i + 1)
            if (end > i) {
                val start = length
                append(text.substring(i + 1, end))
                addStyle(baseStyle.merge(SpanStyle(fontFamily = FontFamily.Monospace, background = codeBg)), start, length)
                i = end + 1
                continue
            }
        }
        if (text.startsWith("**", i)) {
            val end = text.indexOf("**", i + 2)
            if (end > i + 2) {
                appendInline(text.substring(i + 2, end), baseStyle.merge(SpanStyle(fontWeight = FontWeight.Bold)), linkColor, codeBg)
                i = end + 2
                continue
            }
        }
        if (text.startsWith("~~", i)) {
            val end = text.indexOf("~~", i + 2)
            if (end > i + 2) {
                appendInline(text.substring(i + 2, end), baseStyle.merge(SpanStyle(textDecoration = TextDecoration.LineThrough)), linkColor, codeBg)
                i = end + 2
                continue
            }
        }
        if (ch == '*') {
            val end = text.indexOf('*', i + 1)
            if (end > i + 1 && text[i + 1] != ' ' && text[end - 1] != ' ') {
                appendInline(text.substring(i + 1, end), baseStyle.merge(SpanStyle(fontStyle = FontStyle.Italic)), linkColor, codeBg)
                i = end + 1
                continue
            }
        }
        if (ch == '[') {
            val closeLabel = text.indexOf(']', i + 1)
            if (closeLabel > i + 1 && closeLabel + 1 < text.length && text[closeLabel + 1] == '(') {
                val closeUrl = text.indexOf(')', closeLabel + 2)
                if (closeUrl > closeLabel + 2) {
                    val label = text.substring(i + 1, closeLabel)
                    val url = text.substring(closeLabel + 2, closeUrl).trim().split(Regex("\\s+")).firstOrNull().orEmpty()
                    if (url.startsWith("http://") || url.startsWith("https://")) {
                        val start = length
                        appendInline(label, baseStyle.merge(SpanStyle(color = linkColor, textDecoration = TextDecoration.Underline)), linkColor, codeBg)
                        addStringAnnotation("URL", url, start, length)
                    } else {
                        appendInline(label, baseStyle, linkColor, codeBg)
                    }
                    i = closeUrl + 1
                    continue
                }
            }
        }
        if (ch == '<') {
            val rest = text.substring(i)
            val match = Regex("^<(https?://[^>\\s]+)>", RegexOption.IGNORE_CASE).find(rest)
            if (match != null) {
                val url = match.groupValues[1]
                val start = length
                append(url)
                addStyle(baseStyle.merge(SpanStyle(color = linkColor, textDecoration = TextDecoration.Underline)), start, length)
                addStringAnnotation("URL", url, start, length)
                i += match.value.length
                continue
            }
        }

        val nextSpecial = i + 1
        var j = nextSpecial
        while (j < text.length) {
            val c = text[j]
            if (c == '\\' || c == '`' || c == '*' || c == '~' || c == '[' || c == '<') break
            j++
        }
        appendPlain(text.substring(i, j))
        i = j
    }
}

@Composable
private fun MarkdownRichText(
    text: String,
    style: TextStyle,
    modifier: Modifier = Modifier,
    color: Color = MaterialTheme.colorScheme.onSurface,
) {
    val linkColor = MaterialTheme.colorScheme.primary
    val codeBg = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.65f)
    val annotated = remember(text, linkColor, codeBg) {
        buildAnnotatedString {
            appendInline(text, SpanStyle(), linkColor, codeBg)
        }
    }
    val uriHandler = LocalUriHandler.current
    ClickableText(
        text = annotated,
        style = style.copy(color = color),
        modifier = modifier,
        onClick = { offset ->
            annotated.getStringAnnotations("URL", offset, offset).firstOrNull()?.let { link ->
                runCatching { uriHandler.openUri(link.item) }
            }
        },
    )
}

@Composable
fun MarkdownContent(markdown: String, modifier: Modifier = Modifier) {
    val blocks = remember(markdown) { parseMarkdown(markdown) }
    val typography = MaterialTheme.typography
    val colors = MaterialTheme.colorScheme

    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (block in blocks) {
            when (block) {
                is MdBlock.Heading -> {
                    val style = when (block.level) {
                        1 -> typography.titleLarge
                        2 -> typography.titleMedium
                        else -> typography.titleSmall
                    }
                    MarkdownRichText(
                        text = block.text,
                        style = style.copy(fontWeight = FontWeight.Bold),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                is MdBlock.Paragraph -> {
                    MarkdownRichText(
                        text = block.text,
                        style = typography.bodyMedium.copy(lineHeight = 22.sp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                is MdBlock.ListItem -> {
                    Row(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = if (block.ordered) block.marker else "•",
                            style = typography.bodyMedium,
                            color = colors.onSurfaceVariant,
                            modifier = Modifier.width(22.dp),
                        )
                        MarkdownRichText(
                            text = block.text,
                            style = typography.bodyMedium.copy(lineHeight = 22.sp),
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
                is MdBlock.Quote -> {
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = colors.surfaceVariant.copy(alpha = 0.45f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp)) {
                            Box(
                                modifier = Modifier
                                    .width(3.dp)
                                    .height(18.dp)
                                    .background(colors.primary, RoundedCornerShape(2.dp)),
                            )
                            MarkdownRichText(
                                text = block.text,
                                style = typography.bodySmall.copy(lineHeight = 20.sp),
                                modifier = Modifier
                                    .padding(start = 8.dp)
                                    .weight(1f),
                                color = colors.onSurfaceVariant,
                            )
                        }
                    }
                }
                is MdBlock.Code -> {
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = colors.surfaceVariant.copy(alpha = 0.55f),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = block.text,
                            modifier = Modifier.padding(10.dp),
                            fontFamily = FontFamily.Monospace,
                            fontSize = 12.sp,
                            lineHeight = 18.sp,
                            color = colors.onSurface,
                        )
                    }
                }
                MdBlock.Divider -> {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(colors.outlineVariant),
                    )
                }
            }
        }
    }
}