package com.bilidl.app

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.Settings

/**
 * Android 11+ "All files access" helper.
 *
 * bili-dl only needs broad storage access for two optional conveniences:
 * verifying that a previously published Download/bilidl file still exists
 * before dedupe skips it, and marking deleted files in the download list.
 * Downloads and MediaStore publishing keep working without this permission.
 */
object StorageAccess {
    fun requiresAllFilesAccess(): Boolean = Build.VERSION.SDK_INT >= Build.VERSION_CODES.R

    fun hasAllFilesAccess(context: Context): Boolean {
        if (!requiresAllFilesAccess()) return false
        return runCatching { Environment.isExternalStorageManager() }.getOrDefault(false)
    }

    /**
     * True when the host can inspect published files via direct path.
     *
     * Android 10 (API 29) is already scoped storage and has no "all files" toggle;
     * calling File.exists() on public Download paths there silently returns false,
     * so it must fall back to MediaStore URI checks instead of trusting paths.
     */
    fun canVerifyPublishedPaths(context: Context): Boolean =
        canVerifyPathsForSdk(Build.VERSION.SDK_INT, hasAllFilesAccess(context))

    /** Pure SDK-level decision kept testable on the JVM. */
    internal fun canVerifyPathsForSdk(sdkInt: Int, allFilesAccess: Boolean): Boolean = when {
        sdkInt >= Build.VERSION_CODES.R -> allFilesAccess
        sdkInt >= Build.VERSION_CODES.Q -> false
        else -> true
    }

    fun openAllFilesAccessSettings(context: Context): Boolean {
        if (!requiresAllFilesAccess()) return false
        val pkgUri = Uri.parse("package:${context.packageName}")
        val attempts = listOf(
            Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, pkgUri),
            Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION),
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkgUri),
        )
        for (intent in attempts) {
            try {
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                context.startActivity(intent)
                return true
            } catch (_: ActivityNotFoundException) {
                // Try the next, broader settings entry.
            } catch (_: SecurityException) {
                // Some OEMs expose the activity but reject this specific URI.
            }
        }
        return false
    }
}