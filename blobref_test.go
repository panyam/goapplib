package goapplib

import (
	"testing"

	goapplibv1 "github.com/panyam/goapplib/gen/go/goapplib/v1"
	"google.golang.org/protobuf/proto"
)

// A BlobRef carries a blob's hash, size, type and encodings through the wire format unchanged (#298).
func TestBlobRefRoundTrips(t *testing.T) {
	in := &goapplibv1.BlobRef{
		Hash:      "sha256:" + "ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12",
		Size:      64 << 20,
		Type:      "application/x-layer",
		Encodings: []string{"br", "gzip"},
	}
	b, err := proto.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	out := &goapplibv1.BlobRef{}
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(in, out) {
		t.Errorf("round trip = %v, want %v", out, in)
	}
}
