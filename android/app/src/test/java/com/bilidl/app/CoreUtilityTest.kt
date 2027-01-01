package com.bilidl.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CoreUtilityTest {
    @Test fun sanitizeSubDirStripsTraversalAndControlChars() {
        assertEquals("", StoragePublisher.sanitizeSubDir(""))
        assertEquals("", StoragePublisher.sanitizeSubDir("../.."))
        assertEquals("", StoragePublisher.sanitizeSubDir("a/../b\\c"))
        assertEquals("", StoragePublisher.sanitizeSubDir("a/b\u0000c"))
        assertEquals("", StoragePublisher.sanitizeSubDir("C:\\Users\\x"))
        assertEquals("a/b", StoragePublisher.sanitizeSubDir("download/bilidl/a/b/"))
        assertFalse(StoragePublisher.sanitizeSubDir("a/b").contains("\\"))
    }

    @Test fun downloadDisplayPathMapsUnderPublicDownloadRoot() {
        val root = "/storage/emulated/0/Download"
        assertEquals(
            "/storage/emulated/0/Download/bilidl/UP/视频.mp4",
            StoragePublisher.joinDownloadPath(root, "Download/bilidl/UP/视频.mp4"),
        )
        assertEquals(
            "/storage/emulated/0/Download/bilidl/sub/cover.jpg",
            StoragePublisher.joinDownloadPath(root, "download\\bilidl\\sub\\cover.jpg"),
        )
        assertEquals(root, StoragePublisher.joinDownloadPath(root, "Download"))
    }

    @Test fun normalizeShaAcceptsUpperAndWhitespace() {
        val sha = "A".repeat(64)
        assertEquals(sha.lowercase(), UpdateSupport.normalizeSha("  $sha\n"))
        assertEquals("", UpdateSupport.normalizeSha("not-a-sha"))
        assertEquals("", UpdateSupport.normalizeSha(""))
    }

    @Test fun canVerifyPathsMatchesAndroidStorageModel() {
        // Android 7-9: legacy storage, direct paths work.
        assertTrue(StorageAccess.canVerifyPathsForSdk(28, false))
        // Android 10 (API 29): scoped storage, no all-files toggle; must use MediaStore.
        assertFalse(StorageAccess.canVerifyPathsForSdk(29, false))
        assertFalse(StorageAccess.canVerifyPathsForSdk(29, true))
        // Android 11+: direct paths only after MANAGE_EXTERNAL_STORAGE is granted.
        assertFalse(StorageAccess.canVerifyPathsForSdk(30, false))
        assertTrue(StorageAccess.canVerifyPathsForSdk(30, true))
        assertTrue(StorageAccess.canVerifyPathsForSdk(33, true))
    }

    @Test fun publishConflictHonorsRequestOverwrite() {
        assertEquals("overwrite", StoragePublisher.effectiveConflict(true, "skip"))
        assertEquals("overwrite", StoragePublisher.effectiveConflict(true, "rename"))
        assertEquals("overwrite", StoragePublisher.effectiveConflict(false, "overwrite"))
        assertEquals("skip", StoragePublisher.effectiveConflict(false, "skip"))
        assertEquals("skip", StoragePublisher.effectiveConflict(false, "rename"))
        assertEquals("skip", StoragePublisher.effectiveConflict(false, null))
    }

    @Test fun mediaStoreReuseRequiresReadableExistingFile() {
        assertTrue(StoragePublisher.shouldReuseExisting(true, "skip", true))
        // Stale MediaStore row whose backing file is gone must not be reused.
        assertFalse(StoragePublisher.shouldReuseExisting(true, "skip", false))
        assertFalse(StoragePublisher.shouldReuseExisting(true, "overwrite", true))
        assertFalse(StoragePublisher.shouldReuseExisting(false, "skip", true))
    }

    @Test fun liveTempNameFilterOnlyExcludesCoreIntermediates() {
        assertTrue(StoragePublisher.isLiveTempFileName("record.ts"))
        assertTrue(StoragePublisher.isLiveTempFileName("record.flv"))
        assertTrue(StoragePublisher.isLiveTempFileName("record001.ts"))
        assertTrue(StoragePublisher.isLiveTempFileName("RECORD12.FLV"))
        assertFalse(StoragePublisher.isLiveTempFileName("recording.mp4"))
        assertFalse(StoragePublisher.isLiveTempFileName("records.ts"))
        assertFalse(StoragePublisher.isLiveTempFileName("record.ts.mp4"))
    }

    @Test fun updateUrlAllowlistRejectsUntrustedSchemesAndHosts() {
        assertTrue(UpdateSupport.isAllowedUpdateUrl("https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.5"))
        assertTrue(UpdateSupport.isAllowedUpdateUrl("https://github.com/NNNH-code/bili-dl/releases/download/v0.0.5/bilidl-android-arm64.apk"))
        assertTrue(UpdateSupport.isAllowedUpdateUrl("https://github.com/NNNH-code/bili-dl/releases/download/v0.0.5/bilidl-android-x86_64.apk"))
        assertTrue(UpdateSupport.isAllowedUpdateUrl("https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/download/v0.0.5/bilidl-android-arm64.apk"))
        assertTrue(UpdateSupport.isAllowedUpdateUrl("https://objects.githubusercontent.com/github-production-release-asset/x"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("http://github.com/NNNH-code/bili-dl/releases/tag/v0.0.5"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("javascript:alert(1)"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("file:///sdcard/evil.apk"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("intent://x#Intent;scheme=https;end"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("https://github.com/someone/other/releases/tag/v1"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("https://v4.gh-proxy.org/https://evil.example/payload.apk"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl("https://example.com/bilidl-android-arm64.apk"))
        assertFalse(UpdateSupport.isAllowedUpdateUrl(""))
    }

    @Test fun androidUpdateAssetFollowsDeviceAbi() {
        val info = UpdateInfo(
            assets = listOf(
                UpdateAsset(name = "bilidl-android-arm64.apk", url = "https://github.com/NNNH-code/bili-dl/releases/download/v0.0.10/bilidl-android-arm64.apk"),
                UpdateAsset(name = "bilidl-android-x86_64.apk", url = "https://github.com/NNNH-code/bili-dl/releases/download/v0.0.10/bilidl-android-x86_64.apk"),
            ),
        )
        assertEquals("bilidl-android-arm64.apk", UpdateSupport.selectAndroidAssetFor(info, listOf("arm64-v8a"))?.name)
        assertEquals("bilidl-android-x86_64.apk", UpdateSupport.selectAndroidAssetFor(info, listOf("x86_64"))?.name)
        // Only arm64 published: x86_64 devices still get the fallback asset rather than nothing.
        val armOnly = info.copy(assets = listOf(info.assets.first()))
        assertEquals("bilidl-android-arm64.apk", UpdateSupport.selectAndroidAssetFor(armOnly, listOf("x86_64"))?.name)
    }
}
