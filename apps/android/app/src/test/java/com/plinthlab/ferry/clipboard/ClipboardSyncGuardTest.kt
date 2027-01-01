package com.plinthlab.ferry.clipboard

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ClipboardSyncGuardTest {

    @Test
    fun localUploadDeduplicatesAndRejectsSensitiveOrOversize() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L, maxTextBytes = 64)

        val d1 = guard.shouldUploadLocal("hello ferry", isSensitive = false, nowMs = 1_000L)
        assertTrue(d1 is ClipboardSyncGuard.Decision.Accept)

        // Consecutive duplicate local change is skipped
        val d2 = guard.shouldUploadLocal("hello ferry", isSensitive = false, nowMs = 1_500L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("duplicate_consecutive_local"), d2)

        // Sensitive (password/OTP) clip is always skipped
        val dSens = guard.shouldUploadLocal("OTP-992811", isSensitive = true, nowMs = 2_000L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("sensitive"), dSens)

        // Blank clip is skipped
        val dBlank = guard.shouldUploadLocal("   \n\t ", isSensitive = false, nowMs = 2_100L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("blank"), dBlank)

        // Oversize clip (> 64 bytes) is skipped
        val dBig = guard.shouldUploadLocal("a".repeat(65), isSensitive = false, nowMs = 2_200L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("too_large"), dBig)
    }

    @Test
    fun remoteApplySuppressesImmediateLocalEchoLoop() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L)
        val localIds = setOf("and-11223344", "phone-self")

        // Remote text from Mac desktop is accepted
        val remote = guard.shouldApplyRemote(
            rawText = "from-mac-desktop",
            fromDeviceId = "host",
            localDeviceIds = localIds,
            nowMs = 10_000L,
        )
        assertTrue(remote is ClipboardSyncGuard.Decision.Accept)

        // OS fires onPrimaryClipChanged immediately after we write it locally -> MUST skip!
        val echo = guard.shouldUploadLocal("from-mac-desktop", isSensitive = false, nowMs = 10_150L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("remote_or_internal_echo"), echo)

        // Self-origin remote SSE event is rejected
        val selfEcho = guard.shouldApplyRemote(
            rawText = "new-self-text",
            fromDeviceId = "and-11223344",
            localDeviceIds = localIds,
            nowMs = 11_000L,
        )
        assertEquals(ClipboardSyncGuard.Decision.Skip("self_origin"), selfEcho)
    }

    @Test
    fun localUploadSuppressesReturningRemoteEchoWithinWindow() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L)

        // Local copy uploads to desktop
        val up = guard.shouldUploadLocal("phone-copied-link", nowMs = 20_000L)
        assertTrue(up is ClipboardSyncGuard.Decision.Accept)

        // Desktop broadcasts SSE clipboard event back with same content within 5s -> skip!
        val sseBounce = guard.shouldApplyRemote(
            rawText = "phone-copied-link",
            fromDeviceId = "host",
            localDeviceIds = setOf("and-aaa"),
            nowMs = 20_800L,
        )
        assertEquals(ClipboardSyncGuard.Decision.Skip("recent_local_upload_echo"), sseBounce)

        // After suppress window expires, a fresh remote push of the same text is accepted again
        val later = guard.shouldApplyRemote(
            rawText = "phone-copied-link",
            fromDeviceId = "host",
            localDeviceIds = setOf("and-aaa"),
            nowMs = 26_000L,
        )
        assertTrue(later is ClipboardSyncGuard.Decision.Accept)
    }

    @Test
    fun internalWriteAndBriefSuppressPreventTextExpandLeak() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L)
        guard.seedInitialLocal("original-user-clip")

        // Simulate FerryTextExpandService temporarily pasting expanded snippet then restoring original
        guard.suppressBriefly(durationMs = 1_500L, nowMs = 30_000L)
        guard.markInternalWrite("expanded-snippet", durationMs = 2_000L, nowMs = 30_000L)
        guard.markInternalWrite("original-user-clip", durationMs = 2_000L, nowMs = 30_220L)

        assertEquals(
            ClipboardSyncGuard.Decision.Skip("internal_suppress_window"),
            guard.shouldUploadLocal("expanded-snippet", nowMs = 30_050L),
        )
        assertEquals(
            ClipboardSyncGuard.Decision.Skip("remote_or_internal_echo"),
            guard.shouldUploadLocal("original-user-clip", nowMs = 31_600L),
        )

        // New user copy after window expires works normally
        val fresh = guard.shouldUploadLocal("brand-new-copy", nowMs = 32_500L)
        assertTrue(fresh is ClipboardSyncGuard.Decision.Accept)
    }

    @Test
    fun desktopHostCopyAcceptedOnAndroidAndDoesNotEchoBack() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L)
        // Remote SSE localDeviceIds MUST NOT contain "host" (desktop Mac publishes fromDeviceId="host")
        val remoteLocalIds = setOf("dev-android-01", "and-9f8e7d6c", "vivo V2057A")

        // 1. Desktop Mac copies text -> arrives via SSE with fromDeviceId="host" -> MUST accept!
        val apply = guard.shouldApplyRemote(
            rawText = "copied-on-mac-123",
            fromDeviceId = "host",
            localDeviceIds = remoteLocalIds,
            nowMs = 40_000L,
        )
        assertTrue(apply is ClipboardSyncGuard.Decision.Accept)

        // 2. Android writes it to system clipboard -> OS fires immediate callback -> MUST NOT echo back!
        val echo = guard.shouldUploadLocal("copied-on-mac-123", nowMs = 40_080L)
        assertEquals(ClipboardSyncGuard.Decision.Skip("remote_or_internal_echo"), echo)

        // 3. Same Android device's own pushed item echoed back with desktopAssignedId -> MUST skip as self_origin!
        val selfSse = guard.shouldApplyRemote(
            rawText = "from-phone-to-mac",
            fromDeviceId = "dev-android-01",
            localDeviceIds = remoteLocalIds,
            nowMs = 41_000L,
        )
        assertEquals(ClipboardSyncGuard.Decision.Skip("self_origin"), selfSse)
    }

    @Test
    fun revertRemoteApplyAllowsRetryAfterWriteFailure() {
        val guard = ClipboardSyncGuard(suppressWindowMs = 5_000L)
        val first = guard.shouldApplyRemote(
            rawText = "retry-me",
            fromDeviceId = "host",
            localDeviceIds = setOf("dev-android-01"),
            nowMs = 50_000L,
        )
        assertTrue(first is ClipboardSyncGuard.Decision.Accept)
        guard.revertRemoteApply((first as ClipboardSyncGuard.Decision.Accept).hash)

        // Retry immediately after failed clipboard write must be accepted again
        val retry = guard.shouldApplyRemote(
            rawText = "retry-me",
            fromDeviceId = "host",
            localDeviceIds = setOf("dev-android-01"),
            nowMs = 50_200L,
        )
        assertTrue(retry is ClipboardSyncGuard.Decision.Accept)
    }
}
