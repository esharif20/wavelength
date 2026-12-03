package gconnect_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/api/cloudkms/v1"
	"google.golang.org/api/option"

	"github.com/esharif20/wavelength/services/api/internal/gconnect"
)

// The KMS sealer sends the token to Cloud KMS with the owner|account binding as additional data, and keeps only
// KMS's ciphertext; Open must present the same binding.
func TestKMSSealerBindsTheOwnerAndStoresOnlyCiphertext(t *testing.T) {
	const key = "projects/p/locations/europe-west1/keyRings/wavelength/cryptoKeys/oauth-tokens"
	var gotAAD []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		gotAAD = append(gotAAD, in["additionalAuthenticatedData"])
		if !strings.Contains(r.URL.Path, key) {
			t.Errorf("path %s", r.URL.Path)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, ":encrypt"):
			p, _ := base64.StdEncoding.DecodeString(in["plaintext"])
			_ = json.NewEncoder(w).Encode(map[string]string{"ciphertext": base64.StdEncoding.EncodeToString(append([]byte("CT:"), bytes.ToUpper(p)...))})
		case strings.HasSuffix(r.URL.Path, ":decrypt"):
			c, _ := base64.StdEncoding.DecodeString(in["ciphertext"])
			_ = json.NewEncoder(w).Encode(map[string]string{"plaintext": base64.StdEncoding.EncodeToString(bytes.ToLower(c[3:]))})
		}
	}))
	defer srv.Close()
	svc, err := cloudkms.NewService(context.Background(), option.WithEndpoint(srv.URL), option.WithoutAuthentication(), option.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	k := gconnect.KMS{Key: key, Svc: svc}
	sealed, err := k.Seal(context.Background(), []byte("1//synthetic-refresh"), []byte("owner-1|sub-1"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("1//synthetic-refresh")) || !bytes.HasPrefix(sealed, []byte("CT:")) {
		t.Fatalf("sealed = %q", sealed)
	}
	plain, err := k.Open(context.Background(), sealed, []byte("owner-1|sub-1"))
	if err != nil || string(plain) != "1//synthetic-refresh" {
		t.Fatalf("open = %q, %v", plain, err)
	}
	want := base64.StdEncoding.EncodeToString([]byte("owner-1|sub-1"))
	if len(gotAAD) != 2 || gotAAD[0] != want || gotAAD[1] != want {
		t.Fatalf("aad sent = %v", gotAAD)
	}
}
