package store

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A Firestore error names the document, and the claim's id is the Gmail
// address: it must not reach a response or a log.
func TestClaimErrorsDropTheAddress(t *testing.T) {
	err := claimErr(status.Error(codes.Aborted, "contention on projects/p/databases/(default)/documents/email_addresses/alice.owner@gmail.com"))
	if err == nil || strings.Contains(err.Error(), "alice") {
		t.Fatalf("%v", err)
	}
	if claimErr(status.Error(codes.AlreadyExists, "x@y")) != ErrExists || claimErr(nil) != nil {
		t.Fatal("sentinels lost")
	}
}
