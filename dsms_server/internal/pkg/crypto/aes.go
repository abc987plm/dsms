package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
)

// DeriveAESKey 由任意长度密钥材料派生 32 字节 AES-256 密钥（SHA-256 摘要）
func DeriveAESKey(material string) []byte {
	sum := sha256.Sum256([]byte(material))
	return sum[:]
}

// AESEncrypt AES-256-GCM 加密，输出 base64（随机 nonce 前置在密文中）
func AESEncrypt(key []byte, plaintext string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("AES-256 密钥长度必须为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	// nonce 前置：ciphertext = nonce || encrypted
	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// AESDecrypt AES-256-GCM 解密（输入为 AESEncrypt 输出的 base64 串）
func AESDecrypt(key []byte, ciphertextB64 string) (string, error) {
	if len(key) != 32 {
		return "", errors.New("AES-256 密钥长度必须为 32 字节")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return "", errors.New("密文长度非法")
	}
	nonce, ciphertext := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}
