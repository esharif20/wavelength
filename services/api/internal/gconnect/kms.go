package gconnect

import (
	"context"
	"encoding/base64"

	"google.golang.org/api/cloudkms/v1"
)

// KMS seals refresh tokens with a Cloud KMS symmetric key (Key is the
// CryptoKey's resource name). The additional data binds a sealed token to
// its owner and Google account, so one copied to another record will not
// decrypt. Tokens are far under KMS's 64 KiB plaintext limit, so no data
// key is needed; the api's service account needs encrypterDecrypter on the
// key and nothing else does.
type KMS struct {
	Key string
	Svc *cloudkms.Service
}

func (k KMS) Seal(ctx context.Context, plain, aad []byte) ([]byte, error) {
	r, err := k.Svc.Projects.Locations.KeyRings.CryptoKeys.Encrypt(k.Key, &cloudkms.EncryptRequest{
		Plaintext: base64.StdEncoding.EncodeToString(plain), AdditionalAuthenticatedData: base64.StdEncoding.EncodeToString(aad),
	}).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Ciphertext)
}

func (k KMS) Open(ctx context.Context, sealed, aad []byte) ([]byte, error) {
	r, err := k.Svc.Projects.Locations.KeyRings.CryptoKeys.Decrypt(k.Key, &cloudkms.DecryptRequest{
		Ciphertext: base64.StdEncoding.EncodeToString(sealed), AdditionalAuthenticatedData: base64.StdEncoding.EncodeToString(aad),
	}).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Plaintext)
}
