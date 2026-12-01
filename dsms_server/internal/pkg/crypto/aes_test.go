package crypto

import "testing"

// TestAESRoundTrip AES-256-GCM 加解密往返（含特殊字符/中文/空串）
func TestAESRoundTrip(t *testing.T) {
	key := DeriveAESKey("test-secret-material")
	if len(key) != 32 {
		t.Fatalf("derived key length = %d, want 32", len(key))
	}

	cases := []string{
		"simple-password",
		"",
		"p@$$w0rd!'\"quotes'",
		"中文密码测试",
	}
	for _, plaintext := range cases {
		enc, err := AESEncrypt(key, plaintext)
		if err != nil {
			t.Fatalf("encrypt %q failed: %v", plaintext, err)
		}
		dec, err := AESDecrypt(key, enc)
		if err != nil {
			t.Fatalf("decrypt failed: %v", err)
		}
		if dec != plaintext {
			t.Fatalf("roundtrip mismatch: got %q want %q", dec, plaintext)
		}
	}

	// 相同明文两次加密产生不同密文（随机 nonce）
	e1, _ := AESEncrypt(key, "same")
	e2, _ := AESEncrypt(key, "same")
	if e1 == e2 {
		t.Fatal("nonce reuse detected: identical ciphertexts")
	}

	// 错误密钥解密必须失败
	otherKey := DeriveAESKey("another-secret")
	if _, err := AESDecrypt(otherKey, e1); err == nil {
		t.Fatal("decrypt with wrong key should fail")
	}
}
