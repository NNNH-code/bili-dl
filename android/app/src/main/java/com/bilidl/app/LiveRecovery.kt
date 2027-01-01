package com.bilidl.app

import android.content.Context
import java.io.File
import java.util.Locale
import java.util.concurrent.TimeUnit

/**
 * Scans staging job folders for leftover live recording segments (.bilidl-tmp)
 * such as after the app was closed or killed mid-recording. Residues are never
 * auto-resumed; the user can remux them to MP4 or delete them.
 */
object LiveRecovery {
    private val recordRe = Regex("""^record(\d+)?\.(ts|flv)$""", RegexOption.IGNORE_CASE)

    private fun segmentIndex(name: String): Int {
        val m = recordRe.matchEntire(name) ?: return 0
        return m.groupValues[1].toIntOrNull() ?: 0
    }

    private fun outputBase(stem: String, recordName: String): String {
        val m = recordRe.matchEntire(recordName) ?: return stem
        val idx = m.groupValues[1]
        return if (idx.isEmpty()) stem else "${stem}_part$idx"
    }

    private fun uniqueRecovered(target: File): File {
        if (!target.exists()) return target
        val ext = target.extension
        val stem = target.name.removeSuffix(if (ext.isEmpty()) "" else ".$ext")
        var i = 1
        while (true) {
            val suffix = if (i == 1) "_recovered" else "_recovered_$i"
            val f = File(target.parentFile, "$stem$suffix${if (ext.isEmpty()) "" else ".$ext"}")
            if (!f.exists()) return f
            i++
        }
    }

    fun scan(context: Context): List<LiveResidue> {
        val staging = AppPaths.stagingRoot(context)
        val out = ArrayList<LiveResidue>()
        val roots = staging.listFiles()?.filter { it.isDirectory } ?: return emptyList()
        for (root in roots) {
            val tmpRoot = File(root, ".bilidl-tmp")
            if (!tmpRoot.isDirectory) continue
            val subs = tmpRoot.listFiles()?.filter { it.isDirectory } ?: continue
            for (dir in subs) {
                val files = dir.listFiles()?.filter { it.isFile && it.length() > 0 && recordRe.matches(it.name) }
                    ?.sortedBy { segmentIndex(it.name) } ?: continue
                if (files.isEmpty()) continue
                val size = files.sumOf { it.length() }
                val modified = files.maxOf { it.lastModified() }
                val name = dir.name
                val outputs = files.map { uniqueRecovered(File(root, outputBase(name, it.name) + ".mp4")).name }
                out.add(
                    LiveResidue(
                        id = dir.absolutePath,
                        name = name,
                        dir = dir.absolutePath,
                        root = root.absolutePath,
                        files = files.map { it.name },
                        size = size,
                        segments = files.size,
                        modified = modified,
                        outputs = outputs,
                    )
                )
            }
        }
        return out.sortedBy { it.name }
    }

    private fun cleanupEmptyTmp(root: File, dir: File) {
        runCatching { dir.delete() }
        val tmp = root
        if (tmp.name == ".bilidl-tmp" && (tmp.listFiles()?.isEmpty() == true)) runCatching { tmp.delete() }
    }

    /** Blocking: converts all record segments to MP4, publishes them, and removes the residue. */
    fun convert(context: Context, ffmpeg: String, residue: LiveResidue, subDir: String, conflict: String = "skip"): LiveResidueResult {
        val root = File(residue.root)
        val dir = File(residue.dir)
        if (!dir.isDirectory) return LiveResidueResult(residue.id, residue.name, false, error = "录制目录已不存在")
        val recordFiles = dir.listFiles()
            ?.filter { it.isFile && it.length() > 0 && recordRe.matches(it.name) }
            ?.sortedBy { segmentIndex(it.name) }
            ?: emptyList()
        if (recordFiles.isEmpty()) return LiveResidueResult(residue.id, residue.name, false, error = "目录中已没有可封装的录制文件")
        // Convert into an isolated work directory and leave the original
        // segments untouched until every conversion succeeds. A failure midway
        // removes only temporary outputs, so retrying never duplicates files.
        val workOut = File(dir, ".recover-out-${System.currentTimeMillis()}").apply { mkdirs() }
        val built = ArrayList<File>()
        fun fail(msg: String): LiveResidueResult {
            runCatching { workOut.deleteRecursively() }
            return LiveResidueResult(residue.id, residue.name, false, emptyList(), msg)
        }
        for (src in recordFiles) {
            val dst = uniqueRecovered(File(workOut, outputBase(residue.name, src.name) + ".mp4"))
            val partial = File(workOut, ".part-${dst.name}")
            val proc = try {
                ProcessBuilder(
                    ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
                    "-i", src.absolutePath, "-c", "copy", "-movflags", "+faststart", partial.absolutePath,
                ).redirectErrorStream(true).start()
            } catch (t: Throwable) {
                return fail("未找到 ffmpeg（${t.message ?: ffmpeg}），请检查高级设置中的 ffmpeg 路径")
            }
            val output = StringBuilder()
            val reader = Thread {
                runCatching {
                    proc.inputStream.bufferedReader().useLines { lines -> lines.forEach { output.append(it).append('\n') } }
                }
            }.apply { start() }
            val finished = proc.waitFor(30, TimeUnit.MINUTES)
            if (!finished) {
                runCatching { proc.destroyForcibly() }
                reader.join(1500)
                runCatching { partial.delete() }
                return fail("封装 ${src.name} 超时")
            }
            reader.join(1500)
            if (proc.exitValue() != 0 || !partial.exists() || partial.length() <= 0L) {
                runCatching { partial.delete() }
                val msg = output.toString().trim().takeLast(300).ifBlank { "ffmpeg 退出码 ${proc.exitValue()}" }
                return fail("封装 ${src.name} 失败: $msg")
            }
            if (!partial.renameTo(dst)) {
                runCatching { partial.delete() }
                return fail("保存封装文件失败：${dst.name}")
            }
            built.add(dst)
        }
        // Publish only the newly recovered files by moving them to a clean staging folder.
        val publishDir = File(root, "recovered-${System.currentTimeMillis()}").apply { mkdirs() }
        val moved = ArrayList<String>()
        for (src in built) {
            val dst = File(publishDir, src.name)
            if (runCatching { src.renameTo(dst) || run { src.copyTo(dst, overwrite = true); src.delete(); true } }.getOrDefault(false)) {
                moved.add(dst.name)
            }
        }
        if (moved.isEmpty()) {
            runCatching { workOut.deleteRecursively() }
            runCatching { publishDir.delete() }
            return LiveResidueResult(residue.id, residue.name, false, emptyList(), "封装完成但未找到可保存的文件")
        }
        return try {
            val pub = StoragePublisher.publishDirectory(context, publishDir, subDir, conflict)
            runCatching { publishDir.deleteRecursively() }
            runCatching { workOut.deleteRecursively() }
            runCatching { dir.deleteRecursively() }
            cleanupEmptyTmp(File(root, ".bilidl-tmp"), File(residue.root, ".bilidl-tmp"))
            if (root.listFiles()?.isEmpty() == true) runCatching { root.delete() }
            LiveResidueResult(residue.id, residue.name, true, pub.map { it.displayPath })
        } catch (t: Throwable) {
            runCatching { publishDir.deleteRecursively() }
            runCatching { workOut.deleteRecursively() }
            LiveResidueResult(residue.id, residue.name, false, emptyList(), "保存到系统 Download 失败：${t.message ?: "未知错误"}")
        }
    }

    fun delete(residue: LiveResidue): LiveResidueResult {
        val dir = File(residue.dir)
        return try {
            if (dir.exists()) dir.deleteRecursively()
            val root = File(residue.root)
            cleanupEmptyTmp(File(root, ".bilidl-tmp"), File(residue.root, ".bilidl-tmp"))
            if (root.exists() && root.listFiles()?.isEmpty() == true) runCatching { root.delete() }
            LiveResidueResult(residue.id, residue.name, true)
        } catch (t: Throwable) {
            LiveResidueResult(residue.id, residue.name, false, error = "清理失败：${t.message ?: "未知错误"}")
        }
    }
}
