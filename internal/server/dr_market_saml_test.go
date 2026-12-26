package server

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kernpad/internal/db"
	"kernpad/internal/store"
)

func TestParseTargetTime(t *testing.T) {
	if _, err := parseTargetTime("2026-12-18 01:00:00"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := parseTargetTime("2026-12-18T01:00:00Z"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := parseTargetTime("not-a-time"); err == nil {
		t.Fatal("expected error for bad time")
	}
}

func testSelfSignedPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "kernpad-test-idp"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestSAMLMetadataAndAuthnRequest(t *testing.T) {
	pemCert := testSelfSignedPEM(t)
	cfg := samlConfig{
		IdPEntityID: "https://idp.example.com", IdPSSOURL: "https://idp.example.com/sso/saml",
		IdPCert: pemCert, SPEntityID: "https://site.example.com/api/v1/sso/saml/metadata",
		ACSURL: "https://site.example.com/api/v1/sso/saml/acs",
	}
	md := string(samlMetadataXML(cfg))
	if !strings.Contains(md, "EntityDescriptor") || !strings.Contains(md, cfg.ACSURL) {
		t.Fatalf("bad metadata: %s", md)
	}
	now := time.Now()
	reqID := "_" + "abc123"
	raw := samlAuthnRequestXML(cfg, reqID, now)
	b64 := samlMustDeflate(t, raw)
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	fr := flate.NewReader(bytes.NewReader(decoded))
	defer fr.Close()
	xmlData, err := io.ReadAll(fr)
	if err != nil {
		t.Fatal(err)
	}
	s := string(xmlData)
	if !strings.Contains(s, `ID="`+reqID+`"`) || !strings.Contains(s, cfg.ACSURL) || !strings.Contains(s, cfg.IdPSSOURL) {
		t.Fatalf("unexpected authn request: %s", s)
	}
}

func samlMustDeflate(t *testing.T, raw []byte) string {
	t.Helper()
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestMarketPayoutReconcileAndCSV(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(db.SQLite, filepath.Join(dir, "k.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	st := store.New(d)
	s := &Server{Store: st}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = d.Exec(`INSERT INTO kp_market_payouts (id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents, currency, status, note, created_at, updated_at, settled_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		"p1", "e1", "pub1", "2026-12", 1000, 100, 900, "CNY", "pending", "ok", now, now, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Exec(`INSERT INTO kp_market_payouts (id, entry_id, publisher_id, period, gross_cents, fee_cents, net_cents, currency, status, note, created_at, updated_at, settled_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		"p2", "e2", "pub1", "2026-12", 500, 50, 400, "CNY", "settled", "bad math", now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.apiMarketPayoutsReconcile(w, httptest.NewRequest("GET", "/api/v1/market/center/admin/payouts/reconcile?period=2026-12", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var res struct {
		OK         bool                   `json:"ok"`
		Checked    int                    `json:"checked"`
		TotalNet   int64                  `json:"total_net_cents"`
		SettledNet int64                  `json:"settled_net_cents"`
		Unsettled  int64                  `json:"unsettled_net_cents"`
		Anomalies  []payoutAnomaly        `json:"anomalies"`
		Groups     []payoutReconcileGroup `json:"groups"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Checked != 2 || len(res.Anomalies) != 1 {
		t.Fatalf("unexpected reconcile: %s", w.Body.String())
	}
	if res.TotalNet != 1300 || res.SettledNet != 400 || res.Unsettled != 900 || len(res.Groups) != 1 {
		t.Fatalf("unexpected totals: %s", w.Body.String())
	}
	w2 := httptest.NewRecorder()
	s.apiMarketPayoutsExportCSV(w2, httptest.NewRequest("GET", "/api/v1/market/center/admin/payouts/export.csv?period=2026-12", nil))
	if w2.Code != 200 || !strings.Contains(w2.Body.String(), "p1") || !strings.Contains(w2.Body.String(), "p2") {
		t.Fatalf("unexpected csv: code=%d body=%s", w2.Code, w2.Body.String())
	}
	if !strings.Contains(w2.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("content-type=%s", w2.Header().Get("Content-Type"))
	}
}
