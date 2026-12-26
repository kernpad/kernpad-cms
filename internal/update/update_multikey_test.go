package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSplitPubkeysAndMultiKeyVerification(t *testing.T) {
	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k1 := base64.StdEncoding.EncodeToString(pub1)
	k2 := base64.StdEncoding.EncodeToString(pub2)
	keys := SplitPubkeys(k1+","+k2, " "+k1+"\n")
	if len(keys) != 2 {
		t.Fatalf("expected 2 deduped keys, got %d", len(keys))
	}
	m := Manifest{Version: "2.0.0", URL: "https://example.com/k", Sha256: "abc", Size: 10}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv2, m.signedPayload()))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	if _, newer, err := CheckURL(context.Background(), srv.Client(), srv.URL+"/latest.json", "1.0.0", k1+"\n"+k2); err != nil || !newer {
		t.Fatalf("expected update to verify with rotated key list, newer=%v err=%v", newer, err)
	}
	if _, _, err := CheckURL(context.Background(), srv.Client(), srv.URL+"/latest.json", "1.0.0", k1); err == nil {
		t.Fatal("expected signature failure when only the old key is trusted")
	}
}
