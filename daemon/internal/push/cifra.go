package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const recordSize = 4096

// encrypt cifra o corpo como mensagem Web Push aes128gcm (RFC 8291 + RFC 8188), um único registro.
// uaPub = chave p256dh do navegador (65 bytes); authSecret = 16 bytes. asPriv e salt nil = aleatórios (só o teste fixa).
func encrypt(plain, uaPub, authSecret []byte, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plain) > recordSize-18 {
		return nil, errors.New("corpo grande demais para um registro")
	}
	if len(authSecret) != 16 {
		return nil, errors.New("segredo de autenticação inválido")
	}
	ua, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, err
	}
	if asPriv == nil {
		if asPriv, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
			return nil, err
		}
	}
	if salt == nil {
		salt = make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
	}
	secret, err := asPriv.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := asPriv.PublicKey().Bytes()
	prkKey, err := hkdf.Extract(sha256.New, secret, authSecret)
	if err != nil {
		return nil, err
	}
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Expand(sha256.New, prkKey, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	rec := append(append([]byte{}, plain...), 0x02) // delimitador do último registro
	hdr := make([]byte, 0, 16+4+1+len(asPub))
	hdr = append(hdr, salt...)
	hdr = binary.BigEndian.AppendUint32(hdr, recordSize)
	hdr = append(hdr, byte(len(asPub)))
	hdr = append(hdr, asPub...)
	return gcm.Seal(hdr, nonce, rec, nil), nil
}

func ecdhP256(pub []byte) (*ecdh.PublicKey, error) { return ecdh.P256().NewPublicKey(pub) }
