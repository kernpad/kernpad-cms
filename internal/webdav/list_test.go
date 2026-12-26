package webdav

import (
	"testing"
	"time"
)

func TestParseMultiStatus(t *testing.T) {
	raw := []byte(`<?xml version="1.0"?>
<D:multistatus xmlns:D="DAV:">
  <D:response><D:href>/dav/kernpad/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>
  <D:response><D:href>/dav/kernpad/kernpad-20260101-100000.db</D:href><D:propstat><D:prop><D:getcontentlength>4096</D:getcontentlength><D:getlastmodified>Thu, 01 Jan 2026 10:00:00 GMT</D:getlastmodified><D:resourcetype/></D:prop></D:propstat></D:response>
  <D:response><D:href>/dav/kernpad/kernpad-20260102-100000.db.enc</D:href><D:propstat><D:prop><D:getcontentlength>2048</D:getcontentlength><D:resourcetype/></D:prop></D:propstat></D:response>
</D:multistatus>`)
	files, err := ParseMultiStatus(raw, "kernpad")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("want 2 files, got %d", len(files))
	}
	if files[0].Name != "kernpad-20260101-100000.db" || files[0].Size != 4096 {
		t.Fatalf("unexpected first file: %+v", files[0])
	}
	if files[0].ModTime.IsZero() {
		t.Fatal("expected modtime parsed")
	}
}

func TestPrune(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	files := []File{
		{Name: "kernpad-20261210-000000.db", ModTime: now.Add(-48 * time.Hour)},
		{Name: "kernpad-20261211-000000.db", ModTime: now.Add(-24 * time.Hour)},
		{Name: "kernpad-20261212-000000.db", ModTime: now},
		{Name: "notes.txt", ModTime: now},
	}
	got := Prune(files, 2, 0, now)
	if len(got) != 1 || got[0] != "kernpad-20261210-000000.db" {
		t.Fatalf("keep 2: %v", got)
	}
	got = Prune(files, 0, 1, now)
	if len(got) != 1 || got[0] != "kernpad-20261210-000000.db" {
		t.Fatalf("keep 1 day: %v", got)
	}
	got = Prune(files, 0, 0, now)
	if len(got) != 0 {
		t.Fatalf("keep all: %v", got)
	}
}
