package com.plinthlab.ferry.connect

import java.io.InputStream
import java.io.OutputStream
import java.nio.ByteBuffer
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

object FerryCrypto {
    private val MAGIC = byteArrayOf('F'.code.toByte(), 'R'.code.toByte(), 'Y'.code.toByte(), '1'.code.toByte())
    private const val SALT_LEN = 16
    private const val NONCE_LEN = 12
    private const val CHUNK_SIZE = 64 * 1024
    private const val PBKDF2_ITERS = 60000
    private const val KEY_BITS = 256
    private const val GCM_TAG_BITS = 128
    private const val FLAG_DATA: Byte = 0
    private const val FLAG_FINAL: Byte = 1

    private val rng = SecureRandom()

    fun generatePasscode(digits: Int = 6): String {
        val d = digits.coerceIn(4, 8)
        val sb = StringBuilder(d)
        repeat(d) { sb.append(rng.nextInt(10)) }
        return sb.toString()
    }

    private fun deriveKey(passcode: String, salt: ByteArray): SecretKeySpec {
        val spec = PBEKeySpec(passcode.toCharArray(), salt, PBKDF2_ITERS, KEY_BITS)
        val factory = SecretKeyFactory.getInstance("PBKDF2WithHmacSHA256")
        val raw = factory.generateSecret(spec).encoded
        return SecretKeySpec(raw, "AES")
    }

    private fun chunkNonce(baseNonce: ByteArray, idx: Long): ByteArray {
        val nonce = baseNonce.copyOf()
        val idxBuf = ByteBuffer.allocate(8).putLong(idx).array()
        for (i in 0 until 8) {
            nonce[4 + i] = (nonce[4 + i].toInt() xor idxBuf[i].toInt()).toByte()
        }
        return nonce
    }

    private fun chunkAad(flag: Byte, idx: Long): ByteArray {
        val buf = ByteBuffer.allocate(13)
        buf.put(MAGIC)
        buf.put(flag)
        buf.putLong(idx)
        return buf.array()
    }

    /**
     * Encrypts [input] into [output] using FRY1 chunked AES-256-GCM matching Go internal/connect/crypto.go.
     */
    fun encryptStream(
        input: InputStream,
        output: OutputStream,
        passcode: String,
        onPlainBytesRead: ((Long) -> Unit)? = null,
    ) {
        require(passcode.isNotBlank()) { "加密传输需要提取码" }
        val salt = ByteArray(SALT_LEN).also { rng.nextBytes(it) }
        val baseNonce = ByteArray(NONCE_LEN).also { rng.nextBytes(it) }
        val key = deriveKey(passcode, salt)

        // 36-byte header: magic(4) + salt(16) + baseNonce(12) + chunkSize(4)
        val hdr = ByteBuffer.allocate(36)
        hdr.put(MAGIC)
        hdr.put(salt)
        hdr.put(baseNonce)
        hdr.putInt(CHUNK_SIZE)
        output.write(hdr.array())

        val buf = ByteArray(CHUNK_SIZE)
        var chunkIdx = 0L
        var totalPlain = 0L

        while (true) {
            var filled = 0
            var eof = false
            while (filled < CHUNK_SIZE) {
                val n = input.read(buf, filled, CHUNK_SIZE - filled)
                if (n < 0) {
                    eof = true
                    break
                }
                filled += n
            }
            if (filled > 0) {
                totalPlain += filled
                onPlainBytesRead?.invoke(totalPlain)
                val flag = if (eof) FLAG_FINAL else FLAG_DATA
                writeFrame(output, key, baseNonce, chunkIdx, flag, buf, filled)
                chunkIdx++
                if (eof) return
            } else {
                // Empty file or exact chunk boundary -> emit final authenticated empty frame
                writeFrame(output, key, baseNonce, chunkIdx, FLAG_FINAL, buf, 0)
                return
            }
        }
    }

    private fun writeFrame(
        output: OutputStream,
        key: SecretKeySpec,
        baseNonce: ByteArray,
        idx: Long,
        flag: Byte,
        plain: ByteArray,
        plainLen: Int,
    ) {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key, GCMParameterSpec(GCM_TAG_BITS, chunkNonce(baseNonce, idx)))
        cipher.updateAAD(chunkAad(flag, idx))
        val ct = if (plainLen > 0) cipher.doFinal(plain, 0, plainLen) else cipher.doFinal()
        val fh = ByteBuffer.allocate(5)
        fh.put(flag)
        fh.putInt(ct.size)
        output.write(fh.array())
        output.write(ct)
    }
}
