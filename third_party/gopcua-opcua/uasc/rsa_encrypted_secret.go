// Added by HotLoop (see HOTLOOP_PATCH.txt): the RsaEncryptedSecret format of
// OPC 10000-4 7.40.2.3 and 7.40.2.4, which a client sends for a user name
// password over 64 bytes on an RSA based security policy (7.40.4).

package uasc

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"time"

	"github.com/gopcua/opcua/ua"
)

// rsaSecretLegacyLimit is the password length up to which the legacy token
// format is used (7.40.4).
const rsaSecretLegacyLimit = 64

// rsaSecretTypeID is ns=0;i=17545, the RsaEncryptedSecret DataType, in four byte NodeId form.
var rsaSecretTypeID = []byte{0x01, 0x00, 0x89, 0x44}

type rsaSecretPolicy struct {
	signKeyLen, encKeyLen, ivLen, sigLen int
	sha256mac, pkcs1, oaepSHA256         bool
}

func rsaSecretPolicyFor(uri string) (rsaSecretPolicy, bool) {
	switch uri {
	case ua.SecurityPolicyURIBasic128Rsa15:
		return rsaSecretPolicy{signKeyLen: 16, encKeyLen: 16, ivLen: 16, sigLen: 20, pkcs1: true}, true
	case ua.SecurityPolicyURIBasic256:
		return rsaSecretPolicy{signKeyLen: 24, encKeyLen: 32, ivLen: 16, sigLen: 20}, true
	case ua.SecurityPolicyURIBasic256Sha256:
		return rsaSecretPolicy{signKeyLen: 32, encKeyLen: 32, ivLen: 16, sigLen: 32, sha256mac: true}, true
	case ua.SecurityPolicyURIAes128Sha256RsaOaep:
		return rsaSecretPolicy{signKeyLen: 32, encKeyLen: 16, ivLen: 16, sigLen: 32, sha256mac: true}, true
	case ua.SecurityPolicyURIAes256Sha256RsaPss:
		return rsaSecretPolicy{signKeyLen: 32, encKeyLen: 32, ivLen: 16, sigLen: 32, sha256mac: true, oaepSHA256: true}, true
	}
	return rsaSecretPolicy{}, false
}

func (p rsaSecretPolicy) oaepHash() hash.Hash {
	if p.oaepSHA256 {
		return sha256.New()
	}
	return sha1.New()
}

func (p rsaSecretPolicy) encryptBlocks(pub *rsa.PublicKey, plain []byte) ([]byte, error) {
	step := pub.Size() - 11
	if !p.pkcs1 {
		step = pub.Size() - 2*p.oaepHash().Size() - 2
	}
	if step <= 0 {
		return nil, fmt.Errorf("uasc: RSA key too small for the security policy")
	}
	var out []byte
	for off := 0; off < len(plain); off += step {
		end := off + step
		if end > len(plain) {
			end = len(plain)
		}
		var blk []byte
		var err error
		if p.pkcs1 {
			blk, err = rsa.EncryptPKCS1v15(rand.Reader, pub, plain[off:end])
		} else {
			blk, err = rsa.EncryptOAEP(p.oaepHash(), rand.Reader, pub, plain[off:end], nil)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, blk...)
	}
	return out, nil
}

func appendByteString(b, v []byte) []byte {
	b = binary.LittleEndian.AppendUint32(b, uint32(len(v)))
	return append(b, v...)
}

// encodeRsaEncryptedSecret makes the RsaEncryptedSecret that carries secret and
// the server's last nonce for the server whose certificate is certDER.
func encodeRsaEncryptedSecret(policyURI string, certDER []byte, pub *rsa.PublicKey, secret, nonce []byte) ([]byte, error) {
	p, ok := rsaSecretPolicyFor(policyURI)
	if !ok {
		return nil, fmt.Errorf("uasc: no RsaEncryptedSecret for security policy %q", policyURI)
	}
	signKey, encKey, iv := make([]byte, p.signKeyLen), make([]byte, p.encKeyLen), make([]byte, p.ivLen)
	for _, b := range [][]byte{signKey, encKey, iv} {
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
	}
	var keyData []byte
	keyData = appendByteString(keyData, signKey)
	keyData = appendByteString(keyData, encKey)
	keyData = appendByteString(keyData, iv)
	encKeyData, err := p.encryptBlocks(pub, keyData)
	if err != nil {
		return nil, err
	}

	var payload []byte
	payload = appendByteString(payload, nonce)
	payload = appendByteString(payload, secret)
	pad := (p.ivLen - (len(payload)+2)%p.ivLen) % p.ivLen
	for i := 0; i < pad; i++ {
		payload = append(payload, byte(pad&0xFF))
	}
	payload = binary.LittleEndian.AppendUint16(payload, uint16(pad))
	blk, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	cipher.NewCBCEncrypter(blk, iv).CryptBlocks(payload, payload)

	out := append([]byte{}, rsaSecretTypeID...)
	out = append(out, 1) // binary encoded
	lenPos := len(out)
	out = append(out, 0, 0, 0, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(policyURI)))
	out = append(out, policyURI...)
	h := sha1.Sum(certDER)
	out = appendByteString(out, h[:])
	now := time.Now().UTC()
	out = binary.LittleEndian.AppendUint64(out, uint64((now.Unix()+11644473600)*10000000+int64(now.Nanosecond()/100)))
	out = binary.LittleEndian.AppendUint16(out, uint16(len(encKeyData)))
	out = append(out, encKeyData...)
	out = append(out, payload...)
	out = append(out, make([]byte, p.sigLen)...)
	binary.LittleEndian.PutUint32(out[lenPos:], uint32(len(out)-lenPos-4))
	var m hash.Hash
	if p.sha256mac {
		m = hmac.New(sha256.New, signKey)
	} else {
		m = hmac.New(sha1.New, signKey)
	}
	m.Write(out[:len(out)-p.sigLen])
	copy(out[len(out)-p.sigLen:], m.Sum(nil))
	return out, nil
}
