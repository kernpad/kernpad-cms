package storage

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{
		Driver:     "s3",
		Endpoint:   "https://oss-cn-hangzhou.aliyuncs.com",
		Region:     "cn-hangzhou",
		Bucket:     "kernpad-media",
		AccessKey:  "AKIDEXAMPLE",
		SecretKey:  "SECRET",
		PublicBase: "https://cdn.example.com/",
		PathPrefix: "media",
	}
}

func TestReadyRequiresPublicBase(t *testing.T) {
	c := testConfig()
	if !c.Ready() {
		t.Fatal("complete config should be ready")
	}
	c.PublicBase = ""
	if c.Ready() {
		t.Fatal("missing public base must not be ready")
	}
	c = testConfig()
	c.Driver = "local"
	if c.Ready() {
		t.Fatal("local driver must not sign")
	}
}

func TestKeyForBuildsPrefixAndDate(t *testing.T) {
	c := testConfig()
	now := time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)
	key := c.KeyFor("01ABC", "照片.PNG", now)
	if key != "media/2026/12/01ABC.png" {
		t.Fatalf("key = %q", key)
	}
}

func TestPresignPutStructure(t *testing.T) {
	c := testConfig()
	p, err := c.PresignPut("media/2026/12/a.png", "image/png", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "kernpad-media.oss-cn-hangzhou.aliyuncs.com" {
		t.Fatalf("host = %q", u.Host)
	}
	if u.Path != "/media/2026/12/a.png" {
		t.Fatalf("path = %q", u.Path)
	}
	q := u.Query()
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" {
		t.Fatal("missing algorithm")
	}
	if !strings.Contains(q.Get("X-Amz-Credential"), "/cn-hangzhou/s3/aws4_request") {
		t.Fatalf("credential scope = %q", q.Get("X-Amz-Credential"))
	}
	if q.Get("X-Amz-SignedHeaders") != "host" {
		t.Fatal("only host should be signed")
	}
	if len(q.Get("X-Amz-Signature")) != 64 {
		t.Fatalf("signature = %q", q.Get("X-Amz-Signature"))
	}
	if p.Method != "PUT" || p.Headers["Content-Type"] != "image/png" {
		t.Fatalf("presigned meta = %+v", p)
	}
	if p.PublicURL != "https://cdn.example.com/media/2026/12/a.png" {
		t.Fatalf("public url = %q", p.PublicURL)
	}
}

func TestPresignPathStyle(t *testing.T) {
	c := testConfig()
	c.Endpoint = "http://127.0.0.1:9099"
	c.ForcePathStyle = true
	p, err := c.PresignPut("media/a.png", "image/png", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(p.URL)
	if u.Host != "127.0.0.1:9099" || u.Path != "/kernpad-media/media/a.png" {
		t.Fatalf("path-style url = %s", p.URL)
	}
}

func TestPresignSignatureSensitiveToInputs(t *testing.T) {
	c := testConfig()
	now := time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)
	_, _, a, err := c.sign("PUT", "media/a.png", nil, time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, b, _ := c.sign("PUT", "media/a.png", nil, time.Minute, now)
	if a != b {
		t.Fatal("signature must be deterministic for identical inputs")
	}
	_, _, c2, _ := c.sign("PUT", "media/b.png", nil, time.Minute, now)
	if a == c2 {
		t.Fatal("different key must change signature")
	}
	_, _, d, _ := c.sign("PUT", "media/a.png", nil, 2*time.Minute, now)
	if a == d {
		t.Fatal("different expiry must change signature")
	}
}

func TestServerSigningUsesInternalEndpointWhileBrowserUsesPublic(t *testing.T) {
	c := testConfig()
	c.Endpoint = "https://kernpad.com:19443"
	c.InternalEndpoint = "http://minio:9000"
	c.ForcePathStyle = true
	c.Private = true
	pub, err := c.PresignPut("media/a.png", "image/png", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(pub.URL)
	if pu.Host != "kernpad.com:19443" {
		t.Fatalf("browser presign should use public endpoint, got %s", pub.URL)
	}
	internal, err := c.presignPutInternal("media/a.png", "image/png", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	iu, _ := url.Parse(internal.URL)
	if iu.Host != "minio:9000" {
		t.Fatalf("server side should use internal endpoint, got %s", internal.URL)
	}
	u, _ := url.Parse(pub.PublicURL)
	if u.Path != "/media/proxy/media/a.png" {
		t.Fatalf("private public url = %s", pub.PublicURL)
	}
}
